# Design

## Context

Ver `proposal.md`, Why. Las rutas y líneas son las del código actual de `develop`. Este change se implementa **sobre** `club-jackpot-sales-counter` y supone ya hechos su mapeo de `jackpotCents` (tarea 4.2), su crédito `prizeCents + jackpotCents` (tarea 4.3) y el `ADD` negativo del contador en la anulación (tarea 3.3).

Estado actual relevante:

- `Repository.Update` (`internal/tickets/adapters/dynamodb/repository.go:128-160`) hace un `TransactWriteItems` con un `Put` del item completo condicionado a `attribute_exists(PK)`, más el borrado de `BETS#` en la anulación y los items del outbox. `Save` (`:75-126`) crea el item con `attribute_not_exists(PK)`.
- `GetByID` y `GetByIDs` leen con `ConsistentRead`. `ListByNode` consulta `GSI2`, que proyecta `ALL` y es eventualmente consistente.
- `payTicket` (`internal/tickets/usecase/pay.go:47-60`) y `Cancel.Execute` (`internal/tickets/usecase/cancel.go:57-68`) acreditan **antes** de escribir y, si `Update` falla por cualquier motivo, debitan una reversa, con claves de idempotencia fijas por tiquete. `cronos_core` repite una clave idéntica sin mover saldo y rechaza con `409 IdempotencyKeyReused` la misma clave con otro monto. Este change **no** toca esa compensación, que queda abierta y aceptada por el dueño, sin change asociado.
- Escritores de `TICKET#<id>` / `META` verificados: en keno4min, `Save` (crea) y `Update` (reescribe; lo usan `Pay`, `PayAll` y `Cancel`). En draw-engine, hoy solo `functions/update-tickets` (`SET status, prizeCents, balls` condicionado a `#status = :pending`). `SettleJackpots` (planificado en `settle-club-jackpots`, D11) hace `SET jackpotCents, status = winning ADD version 1` condicionado a `status IN (lost, winning)`.

## Goals / Non-Goals

**Goals:**

- Que ninguna reescritura de keno4min se aplique sobre un tiquete que cambió después de leerlo.
- Ser la contraparte exacta de la spec `ticket-write-concurrency` de draw-engine, sin pedirle cambios.

**Non-Goals:**

- Corregir la compensación de saldo del cobro y la anulación: queda abierta y aceptada por el dueño, sin change asociado. Lo que deja abierto está en Risks.
- Migrar `Update` de `Put` a un `UpdateItem` parcial (seguimiento de `club-jackpot-sales-counter`). No sustituye al bloqueo: un `UpdateItem` que cobra con el monto leído antes de la adjudicación sigue decidiendo mal.
- Cambiar `cronos_core` o draw-engine. Tampoco el fallo de su R6, donde una anulación legítima que gana a `update-tickets` hace fallar su condición y detiene el flujo: es ajeno a este bloqueo.
- Reintentar automáticamente una operación sobre el estado nuevo después de un conflicto.

## Decisions

### 1. La versión vive en el agregado y la incrementa el adaptador

`Version int64` vive en `common.AggregateRoot` (`internal/common/aggregate_root.go`), que `Ticket` embebe, para que cualquier otro agregado tenga el mismo token de concurrencia sin declararlo. Como campo promovido se lee y escribe como `ticket.Version`, y desde Go 1.27 (el `go` de `go.mod`) también puede ser clave de un literal: `tickets.Ticket{Version: item.Version, ...}`. `fromItem` lo llena y `toItem` escribe en el atributo `version` **sin** `omitempty` (con `omitempty` la venta no escribiría el `0`). El adaptador es quien sabe que el tiquete está guardado con versiones: `Update` escribe `version = ticket.Version + 1` y, solo si la transacción se confirma, actualiza `ticket.Version`. El dominio no incrementa nada; solo transporta la versión leída.

La condición del `Put` en `Update`:

- versión leída `> 0`: `#version = :read`;
- versión leída `0`: `attribute_exists(PK) AND (attribute_not_exists(#version) OR #version = :zero)`, porque un item anterior a este change no tiene el atributo, y el `ADD` de draw-engine sobre un item sin `version` deja `1`, que ya no coincide.

Como `#version = :read` solo es verdadero si el atributo existe, cubre también `attribute_exists(PK)`.

*Alternativa descartada:* un campo `version` sin exportar en `AggregateRoot`, con `Version()` y `SetVersion()`. El adaptador vive en otro paquete y necesita escribirlo, así que el setter sería público: sin protección real y en contra del estilo de `Ticket`, que expone sus campos. El error de conflicto (`ports.ErrTicketVersionConflict`) y la condición del `Put` siguen siendo propios de tickets: se generalizan cuando un segundo agregado use el bloqueo.

*Alternativa descartada:* una marca de tiempo (`updatedAt`) como versión. Dos escritores en el mismo milisegundo o con relojes distintos la anulan, y draw-engine ya acordó un contador.

### 2. El conflicto de versión es un error tipado

Un `TransactionCanceledException` cuyo `CancellationReasons[0]` (el `Put` del tiquete, siempre primero) tiene código `ConditionalCheckFailed` se traduce a `ports.ErrTicketVersionConflict`. Cualquier otra cancelación sigue siendo un error genérico de escritura: `TransactionConflict` por el contador `SALES#` caliente, una escritura en curso de draw-engine o un throttling.

### 3. La respuesta a un conflicto refleja el estado releído

Ante `ErrTicketVersionConflict`, el caso de uso primero ejecuta la reversa de hoy (este change no la toca). Después relee el tiquete con `GetByID` y aplica la operación al tiquete releído, solo para elegir el error:

- si ya no es válida, devuelve el error de dominio de aplicarla (`ErrTicketAlreadyPaid`, `ErrTicketNotPayable`, `ErrTicketAlreadyCancelled`, `ErrTicketNotCancellable`);
- si sigue siendo válida (por ejemplo, un cobro tras una adjudicación), devuelve `ErrTicketVersionConflict`.

Si la relectura falla, devuelve `ErrTicketVersionConflict`. En ningún caso repite la operación: el cajero tiene que ver el tiquete actualizado.

### 4. `PayAll` relee cada candidato

`winners` sigue paginando `GSI2` y filtrando `winning`, pero solo para elegir candidatos. Para cada uno, `PayAll` llama a `GetByID` (consistente), comprueba que siga siendo del club y pasa **el tiquete releído** a `payTicket`. Así:

- la versión comprobada y el monto acreditado son los del item base, también si una adjudicación todavía no llegó al índice;
- un candidato ya `paid` produce `ErrTicketAlreadyPaid` en `ticket.Pay`, antes de acreditar. No se informa como pagado y figura entre los fallidos con `already_paid`, como hoy;
- un tiquete que el índice todavía muestra `lost` aunque ya sea `winning` no entra en este lote; se paga en el siguiente o de forma individual.

El costo es un `GetItem` por ganador, frente a una llamada HTTP a core por ganador que ya existe.

*Alternativa descartada:* confiar solo en el bloqueo con la versión del listado. Funciona, porque el `Put` se rechaza, pero cada tiquete atrasado acreditaría y revertiría en core y se informaría como fallido sin necesidad.

### 5. HTTP

- `POST` de cobro y de anulación: `ErrTicketVersionConflict` → `409` con `"ticket changed since it was read"`. Los `409` existentes (ya pagado, sin premio, ya anulado, no anulable) no cambian.
- Pago masivo: `failureReason` agrega `version_conflict`.

## Risks / Trade-offs

- **[Residual de saldo, abierto y aceptado sin change asociado]** Sin corregir la compensación, toda escritura rechazada cae en la reversa incondicional de hoy, con claves de idempotencia fijas. Hay que verlo con sus dos caras.
  - **Lo que el candado gana:** convierte una sobrescritura silenciosa que destruye datos en un error visible. Un cobro atrasado ya no borra un `jackpotCents` adjudicado con el acumulado reiniciado, que era una pérdida irrecuperable. Dos cobros concurrentes ya no responden éxito los dos (efectivo entregado dos veces). Dos anulaciones ya no restan dos veces de `soldCents`. Una anulación atrasada ya no pisa la liquidación.
  - **Lo que no cierra, y en parte hace más frecuente:**
    - **Doble clic o dos cajeros.** El perdedor, que antes sobrescribía, ahora es rechazado y revierte con la clave fija el crédito que comparte con el ganador. Core aplica la reversa porque su clave es nueva. **El tiquete queda pagado (o anulado) y el club sin el crédito.** Antes del candado este caso respondía éxito dos veces; ahora es su resultado normal.
    - **Reintento tras un fallo de escritura.** La reversa se aplica y el reintento del cajero repite el crédito con la misma clave fija: core lo trata como repetición y no mueve saldo. **El tiquete se cierra sin acreditar al club.** El hueco ya existe hoy y no lo introduce el candado. Lo hace más frecuente el contador caliente de `club-jackpot-sales-counter` en la anulación. Además, el candado rechaza escrituras que antes pasaban, y a cada rechazo le sigue esta misma reversa.
    - **Cobro que choca con una adjudicación.** El cobro leído antes de la adjudicación es rechazado y revierte bien: el saldo neto es 0. Pero el reintento acredita `prizeCents + jackpotCents` con la **misma** clave fija y otro monto, y core responde `409 IdempotencyKeyReused`. **El ganador del jackpot queda impagable desde keno4min** hasta una intervención manual, y no hay ningún change que lo cierre. El jackpot no se pierde: sigue en el tiquete. Antes del candado, ese mismo cobro lo borraba sin dejar rastro.
  - → Queda **abierto y aceptado, sin change asociado**: el dueño asume el riesgo por ahora. Cada caso deja rastro: el `409` al cajero y los movimientos en core por `reference`.
- **[El bloqueo es decorativo si un escritor no participa]** Un escritor de `TICKET#<id>` / `META` que no incremente `version` deja coincidir versiones viejas. → La invariante está en ambas specs; la tarea 6.3 verifica en dev que `update-tickets` y `SettleJackpots` incrementan antes de dar el change por terminado.
- **[`409` nuevo para el cajero]** Un cajero sin actualizar mostrará el error genérico de un `409`. → El mensaje es explícito; el ajuste del cajero va con el que ya pide `club-jackpot-sales-counter` para mostrar `jackpotCents`.
- **[Despliegue escalonado de keno4min]** Mientras conviven instancias viejas y nuevas, una vieja reescribe con un `Put` que borra `version` y pisa a ciegas. Como este paso ocurre antes de que draw-engine adjudique, no hay jackpot en juego. → Desplegar sin solapamiento o con las ventas detenidas, como ya sugiere `club-jackpot-sales-counter` para la ronda mezclada.
- **[Rollback de keno4min]** El keno4min anterior vuelve a ese `Put` que borra `version` y pisa a ciegas. → No revertir keno4min mientras draw-engine adjudique. Para revertir, primero se retira `SettleJackpots` del flujo, como dice el rollback de `settle-club-jackpots`.

## Migration Plan

Las dos afirmaciones que hoy chocan:

- `club-jackpot-sales-counter` (Risks y Migration Plan): "no adjudicar hasta ese requerimiento";
- `settle-club-jackpots`: no hay interruptor, las piezas se despliegan juntas y la adjudicación está siempre activa.

Se reconcilian así: **en lo que toca a la adjudicación, "ese requerimiento" es este change, y como no hay interruptor, la adjudicación se enciende al desplegar `SettleJackpots`.** "No adjudicar hasta X" equivale entonces a "no desplegar draw-engine con `SettleJackpots` en un entorno hasta que X esté desplegado ahí". El orden de despliegue es el control. No se propone ningún interruptor.

**El candado solo descarga el R1 de `settle-club-jackpots`:** un `Pay` atrasado deja de poder borrar `jackpotCents`, porque se rechaza. También descarga su R2: la anulación atrasada ya no pisa la liquidación. La adjudicación puede quedar encendida con este change desplegado, sin corregir la compensación de saldo, que no condiciona la adjudicación. Lo que queda abierto es de saldo, no de jackpot (Risks).

**Condición para adjudicar, en keno4min:** `club-jackpot-sales-counter` y este change, desplegados.

Orden, por entorno:

1. **keno4min**, con `club-jackpot-sales-counter` y este change en el **mismo** despliegue. El orden lo exigen draw-engine, que no puede leer el contador ni el SK nuevo antes de que existan, y este change, porque el bloqueo tiene que estar antes de la primera adjudicación. A partir de aquí, todo tiquete que keno4min reescribe tiene `version`. Los anteriores sin el atributo valen `0`.
2. **`cronos_core`**, con `consume-jackpot-awarded`, antes de la primera adjudicación.
3. **draw-engine**, con `settle-club-jackpots`: `SettleJackpots` y el `ADD version` en `update-tickets` en el mismo stack. **Este paso enciende la adjudicación** y solo se da con los pasos 1 y 2 hechos en ese entorno.

La compensación de saldo queda abierta y aceptada, sin change asociado. No es requisito de ninguno de los tres pasos.

En lo que toca al candado, este change y `club-jackpot-sales-counter` van juntos a producción. El riesgo de saldo del item caliente, que motivaba la Open Question de aquel change, queda abierto y aceptado por el dueño, sin change asociado; allí la pregunta figura como decidida.

Entre los pasos 1 y 3, el `update-tickets` vigente todavía no incrementa `version`. Una anulación atrasada sobre un tiquete recién liquidado puede seguir pisando la liquidación, como hoy, pero ningún jackpot está en juego, porque nadie adjudica. El intervalo debe ser corto.

**Rollback:** draw-engine primero (retirar `SettleJackpots`, conservando el incremento en `update-tickets`), después keno4min. No revertir keno4min mientras haya jackpots adjudicados sin pagar.
