# Design

## Context

Ver `proposal.md`, Why. Las rutas y líneas son las del código anterior a este change.

`keno4min` (API de venta y consulta) y `keno4min-draw-engine` (liquidación) comparten una sola tabla DynamoDB (`cronos-dev-keno4min` / `cronos-prod-keno4min`) y se comunican **únicamente** a través de ella. Para esta funcionalidad no hay evento, SQS ni Stream entre ambos, y cada forma de item tiene un escritor definido.

draw-engine es el **dueño del jackpot**: incremento, sorteo, reset a la semilla y objetivo secreto. La frontera no es arbitraria: draw-engine ya muta el agregado Ticket de este repo (`SET #status, #prizeCents, #balls` sobre `TICKET#<id>`) y es el único que tiene la tabla de pagos. Este repo solo aporta datos y lee el acumulado.

Estado actual relevante:

- `internal/nodes/node.go` tiene el struct `Jackpot`, que es solo configuración.
- La venta escribe en una transacción de 4 operaciones: ticket, cupón, registro de apuestas y outbox. La anulación usa 3: ticket, borrado del registro de apuestas y outbox.
- `adminOf` (`internal/tickets/usecase/create.go:78-90`) ya lee el nodo completo y descarta todo menos `ParentId`.
- `Pay` (`internal/tickets/ticket.go:119-136`) exige `StatusWinning` y `PrizeCents > 0`.
- `jp1` está fijo en `10000_00` (`internal/draws/usecase/get_runtime.go:65`).

## Goals / Non-Goals

**Goals:**

- Publicar en la tabla los datos que draw-engine necesita: ventas por club y sorteo, tasa de contribución y club de cada registro de apuestas.
- Hacer pagable un tiquete con jackpot sin cambiar la máquina de estados.
- Mostrar el acumulado real del club.

**Non-Goals:**

- Calcular el aporte, incrementar el acumulado, sortear, resetear o elegir el objetivo. Todo es de draw-engine.
- Crear un paquete `internal/jackpots`.
- Agregar mensajería entre los dos repos.
- Migrar datos. Los 2 clubes de dev se corrigen a mano.
- Cambiar la forma del evento `TicketPaid` o de las respuestas HTTP de tiquetes (ver Open Questions).

## Modelo de datos

```
PK = BETS#<tir>                                 (ya existe)
+-- SK = <adminId>#<nodeId>#<ticketId>          solo se agrega nodeId
      b (apuestas binarias), ttl 24h
      ESCRIBE/BORRA: keno4min   LEE: draw-video y la nueva SettleJackpots

PK = SALES#TIR#<tir>                            (nuevo)
+-- SK = NODE#<club>
      soldCents        ADD en venta / ADD negativo en anulación
      contributionBps  SET
      ESCRIBE: keno4min   LEE y BORRA: draw-engine

PK = NODE#<club>
+-- SK = META      jackpotConfig                renombre del atributo actual
+-- SK = JACKPOT   accumulatedCents, targetCents   nuevo, escribe draw-engine

PK = TICKET#<id>
+-- SK = META      jackpotCents                 campo nuevo, lo asigna draw-engine
```

## Decisions

### 1. `Jackpot` pasa a `JackpotConfig`

El struct es configuración; el acumulado es otra cosa y el nombre actual los confunde. Se renombran el tipo, el campo `Node.JackpotConfig` y el atributo, que queda como `dynamodbav:"jackpotConfig,omitempty"` (se conserva `omitempty` para que un nodo sin jackpot siga sin atributo). La clave JSON `jackpot` de `cronos.core.node.created` es contrato de `cronos_core` y **no** cambia; `internal/nodes/events/node_created.go` no referencia el tipo del dominio.

No hay lectura de compatibilidad del atributo viejo: solo hay 2 clubes de dev afectados y se corrigen a mano.

### 2. El estado del jackpot va en un item aparte

`PK = NODE#<club>` / `SK = JACKPOT`, nunca dentro de `META`. La razón es dura: `internal/nodes/adapters/dynamodb/repository.go:60-76` implementa `Save` como un `PutItem` con `ConditionExpression: attribute_not_exists(PK)` que además se come el `ConditionalCheckFailedException` y devuelve `nil`. Es decir, el item del nodo nunca se actualiza; y si algún día se actualizara (un `PutItem` reemplaza el item completo), una replicación desde `cronos_core` podría borrar el acumulado. Separar los items hace imposible ese borrado.

Quedan en la misma partición para que **un solo `Query`** pueda traer configuración y estado juntos. El runtime de este repo solo necesita el estado, así que le basta un `GetItem` sobre `SK = JACKPOT`.

*Alternativas descartadas:* atributos dentro de `META` (por lo anterior, además de mezclar dos escritores en un item) y una partición propia (obliga a dos lecturas a quien necesite ambos).

### 3. El club entra en el SK del registro de apuestas

`betsRecordSK` (`internal/tickets/adapters/dynamodb/bets_record.go:28-30`) pasa de `AdminID#ID` a `AdminID#NodeID#ID`. El registro ya se escribe en la venta y ya se borra en la anulación (el `Delete` de `internal/tickets/adapters/dynamodb/repository.go:142-147`). Lo único que le faltaba era el club.

**draw-engine no necesita cambios por esto** (verificado en su código):

- `functions/draw-video/internal/bet/adapters/dynamodb/item.go` parsea el SK con `strings.Cut(item.SK, "#")`, que corta en el **primer** `#`, así que sigue obteniendo el `adminId`.
- Su `appendAdminBets` (`.../adapters/dynamodb/repository.go`) agrupa items consecutivos del mismo admin. Ese orden se preserva porque el `adminId` sigue siendo el primer segmento y los uuid son de largo fijo.

*Alternativa descartada:* un atributo `nodeId` aparte. El diseño acordado lo lleva en la clave.

### 4. Contador de ventas por club dentro de las transacciones existentes

- `Save` (`repository.go:75-126`): quinta operación, un `Update` sobre `SALES#TIR#<tir>` / `NODE#<club>` con `ADD soldCents :total` y `SET contributionBps = :bps`.
- `Update` (`repository.go:128-160`): cuando el estado es `cancelled`, cuarta operación con `ADD soldCents :negativoDelTotal`. No toca `contributionBps`: la anulación no lee el nodo.

Va dentro de la transacción para que el contador no pueda divergir de los tiquetes ante un fallo parcial.

La venta escribe el contador **siempre**, también para un nodo sin `jackpotConfig`, con `contributionBps = 0`. Como la anulación no lee el nodo, no puede saber si la venta se contó; omitir el contador en la venta dejaría anulaciones que restan lo que nunca se sumó. draw-engine debe tolerar `contributionBps = 0` y clubes sin configuración.

El item no lleva `ttl`: su ciclo de vida termina cuando draw-engine lo consume y lo borra.

### 5. La base del aporte es lo vendido no anulado (se desvía del PRD §12.2)

El PRD (`c229aeb:docs/product-requirements.md`) calcula el aporte sobre la ganancia de la casa. Se cambia **a propósito** a lo vendido no anulado (turnover):

- Desacopla el jackpot del algoritmo de selección de video y de la tabla de pagos, que viven en el otro repo.
- El acumulado crece de forma monótona.
- El cálculo es un `ADD` atómico en la venta, en vez de una resta que depende del resultado del sorteo.

Con la intención de que la tasa efectiva no cambie, `contributionBps` se recalibra de 100 a 10. La equivalencia depende del margen real de la casa, que no es un valor único, y este change no la garantiza. Es un cambio de dato (lo que envía `cronos_core` y lo que se corrige en dev), no una constante del código.

El aporte se calcula **después** del cierre de apuestas, nunca durante. Así un tiquete anulado no aporta: `soldCents` absorbe la reversión de forma invisible y el acumulado recibe un único `ADD`. Nunca se descuenta del acumulado por una anulación.

### 6. `contributionBps` llega a la transacción por el puerto

`adminOf` devuelve además el `contributionBps` del nodo que ya leyó (0 si `JackpotConfig` es `nil`). `ports.Repository.Save` lo recibe como parámetro explícito junto al tiquete. `Repeat` pasa por `Create`, así que queda cubierto.

*Alternativa descartada:* guardarlo como campo del agregado `Ticket`. No es estado del tiquete: no se persistiría en su item y quedaría vacío al releerlo.

### 7. El jackpot hace pagable al tiquete sin tocar la máquina de estados

`Ticket` gana `JackpotCents int64`. draw-engine pone `status = winning` al asignar `jackpotCents`, de modo que solo `winning` sigue siendo pagable. El guard cambia de `PrizeCents <= 0` a `PrizeCents + JackpotCents <= 0`. La invariante comentada en la línea 133 ("un ticket winning siempre carga premio") se conserva y se amplía para incluir el jackpot; el comentario de la línea 118 ("the jackpot is not part of the prize yet") deja de ser cierto.

Dos consecuencias necesarias para que "pagable" signifique algo:

- El crédito (`internal/tickets/usecase/pay.go:62-70`, `paymentCredit`) pasa a `PrizeCents + JackpotCents`. Con solo cambiar el guard, un ganador de solo jackpot quedaría `paid` con un crédito de 0. `paymentReversal` se deriva de él y queda consistente.
- `ticketItem`, `toItem` y `fromItem` (`internal/tickets/adapters/dynamodb/item.go`) deben llevar `jackpotCents`. `Update` reescribe el item **completo** con un `Put`; si el campo no hace el viaje de ida y vuelta, pagar un tiquete borra lo que escribió draw-engine.

### 8. `jp1` se lee a través del módulo `nodes`

El adaptador DynamoDB de `nodes` ya es el dueño del formato de la partición `NODE#<club>`, así que el puerto de `nodes` expone la lectura de `accumulatedCents` y `draws` depende de ese puerto, igual que `tickets` ya depende de `nodes/ports`. La lectura declara y proyecta solo `accumulatedCents`, de modo que `targetCents` ni siquiera entra en el proceso.

`GetRuntime.Execute` hoy no recibe club: el handler pasará el `NodeID` de `auth.FromContext` (el grupo `/keno4min` ya está detrás del middleware de auth). `Jp1` pasa a `int64`; el JSON no cambia. El nombre `jp1` es del cajero legado y hoy hay un solo jackpot por club.

Si el item no existe, `jp1 = 0`: este repo no inicializa ni deduce el acumulado a partir de la semilla. Un error de lectura se propaga como el resto de lecturas del runtime.

## Risks / Trade-offs

Aceptados:

- [Deploy con un TIR en vuelo deja SKs mezclados] → draw-video sigue leyendo ambos formatos, pero el sorteo del jackpot de esa ronda no puede atribuir a un club los registros viejos. Además, anular tras el deploy un tiquete vendido antes borra una clave que no existe (el registro viejo queda hasta su `ttl`) y resta un total que nunca se sumó, por lo que `soldCents` puede quedar bajo o negativo. Afecta a lo sumo una ronda y el entorno es dev. Se acepta.

Detectados en el código. El diseño acordado no los cubre; Q2 y Q3 se deciden antes de implementar su parte (tareas 3.1 y 4.1):

- [Dos anulaciones concurrentes del mismo tiquete restan dos veces] El `Delete` de `repository.go:143-146` **no tiene `ConditionExpression`** (solo se agrega condicionalmente, línea 142) y el `Put` del tiquete solo exige `attribute_exists(PK)`. Hoy es casi inocuo; con un `ADD` negativo deja de ser idempotente. → Ver Open Questions, Q2.
- [Pago concurrente con la asignación del jackpot] Entre `GetByID` y el `Put` completo del pago, un `SET jackpotCents` de draw-engine se pierde. Y si un tiquete con premio normal se paga antes de que draw-engine le asigne el jackpot, volver a ponerlo `winning` lo hace pagable otra vez con la misma clave de idempotencia `ticket:<id>:pay-credit`, con lo que core puede no acreditar el jackpot. → Ver Open Questions, Q3.
- [Escritura posterior al cierre] Venta y anulación comprueban la ventana del sorteo y **después** llaman a core antes de escribir; la transacción no vuelve a comprobarla. Un `ADD` posterior a que draw-engine borre el item `SALES` lo recrea huérfano (sin `ttl`), incluso negativo. → Mitigación posible: draw-engine deja un margen tras el cierre; la ventana ya existe hoy para `BETS#<tir>`.
- [Item caliente] Todas las ventas y anulaciones de un club en un sorteo escriben el mismo item dentro de transacciones. DynamoDB cancela con `TransactionCanceledException` una transacción que choca con otra en curso sobre el mismo item. En la venta se traduce en reembolso y error al cajero. En la anulación se ejecuta la reversa del crédito, y como las claves de idempotencia de anulación son fijas por tiquete, un reintento podría no volver a acreditar si core deduplica por clave. → Con pocos cajeros por club la probabilidad es baja; medir y, si aparece, reintentar la transacción antes de compensar.
- [`soldCents` negativo o `contributionBps = 0`] → draw-engine debe tratar la base como `max(soldCents, 0)` y aceptar tasa cero.

## Migration Plan

1. El dueño del producto corrige a mano los 2 clubes de dev: atributo `jackpot` → `jackpotConfig` con `contributionBps = 10`. `Save` de nodos solo crea, así que reprocesar el evento no los corrige.
2. `cronos_core` envía `contributionBps = 10` para los clubes nuevos.
3. Desplegar keno4min y draw-engine, idealmente con las ventas detenidas para evitar la ronda mezclada. Si keno4min sale antes, los items `SALES` se acumulan sin consumidor (no tienen `ttl`) y `jp1` es 0 hasta que exista `JACKPOT`.
4. Rollback: revertir el despliegue. El código anterior ignora los items nuevos, pero lee el atributo `jackpot` y reescribe los tiquetes sin `jackpotCents`: no revertir mientras haya jackpots asignados sin pagar.

## Open Questions

- **Q1 — `TicketPaid` y respuestas HTTP (pendiente de producto y `cronos_core`; registrada, no resuelta).** El evento (`internal/tickets/events/ticket_paid.go`) hoy lleva `PrizeCents`, documentado como "el monto acreditado al nodo", y `ticket.go:146` lo llena con el premio normal. Con jackpot, el crédito es mayor: un ganador de solo jackpot emitiría `prizeCents = 0`. Si `cronos_core` necesita distinguirlos para contabilidad, deben ir dos campos separados. La misma decisión afecta a `prizeCents` en el pago, `totalPrizeCents` del pago masivo y las consultas de tiquetes, que hoy no muestran el jackpot: el cajero necesita saber cuánto efectivo entregar. Este change no altera esos contratos; conviene decidirlo antes de habilitar pagos con jackpot.
- **Q2 — Idempotencia de la anulación.** ¿Se condiciona la transacción (por ejemplo, `attribute_exists(PK)` en el `Delete`, o que el estado almacenado siga siendo `pending`) para que el contador reste una sola vez? Decidir antes de implementar la resta.
- **Q3 — Orden entre pago y `SettleJackpots`.** Requiere acuerdo con draw-engine: qué hace con un tiquete ya `paid`, y si keno4min debe condicionar el `Put` del pago a que el estado y el `jackpotCents` leídos no hayan cambiado. También el orden respecto de la liquidación normal: draw-engine liquida cada tiquete con la condición `#status = :pending` (`functions/update-tickets/internal/ticket/adapters/dynamodb/repository.go:70`), así que si `SettleJackpots` pusiera `winning` antes, la liquidación normal de ese ganador sería rechazada.
