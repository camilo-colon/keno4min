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
- `Repository.Update` (`internal/tickets/adapters/dynamodb/repository.go:128`) reescribe el item completo del tiquete con un `Put` condicionado solo a `attribute_exists(PK)`. Lo usan el pago y la anulación.

## Goals / Non-Goals

**Goals:**

- Publicar en la tabla los datos que draw-engine necesita: ventas por club y sorteo, tasa de contribución y club de cada registro de apuestas.
- Hacer pagable un tiquete con jackpot sin cambiar la máquina de estados.
- Mostrar el acumulado real del club.
- Informar al cajero cuánto es premio y cuánto jackpot.

**Non-Goals:**

- Calcular el aporte, incrementar el acumulado, sortear, resetear o elegir el objetivo. Todo es de draw-engine.
- Crear un paquete `internal/jackpots`.
- Agregar mensajería entre los dos repos.
- Proteger las reescrituras del tiquete frente a cambios posteriores a su lectura (bloqueo optimista) y corregir la compensación de saldo en cobro y anulación. El bloqueo va en `ticket-write-concurrency`; la compensación queda abierta y aceptada, sin change asociado.
- Migrar `Update` de un `Put` del item completo a un `UpdateItem` parcial (seguimiento aparte).
- Migrar datos. Los 2 clubes de dev se corrigen a mano.
- Cambiar `cronos_core`, `keno4min-draw-engine` o el cajero.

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
      ttl              SET, 24h, en venta y anulación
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

Quedan en la misma partición para que **un solo `Query`** pueda traer configuración y estado juntos. El runtime de este repo lee el estado con un `GetItem` sobre `SK = JACKPOT` y solo si no existe lee la configuración (decisión 8).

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

Su ciclo de vida normal termina cuando draw-engine lo consume y lo borra. Además lleva un `ttl` de 24 horas (creación del tiquete + 24 h) como red de seguridad: entre el despliegue de este repo y el de draw-engine nadie borra contadores, y un club que cruza el objetivo pero no vuelve a vender dejaría el suyo huérfano para siempre. Lo fijan **las dos** escrituras, porque una anulación puede crear el item. La expresión debe usar el alias `#ttl`.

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
- `ticketItem`, `toItem` y `fromItem` (`internal/tickets/adapters/dynamodb/item.go`) deben llevar `jackpotCents`. `Update` reescribe el item **completo** con un `Put`; si el campo no hace el viaje de ida y vuelta, pagar un tiquete borra lo que escribió draw-engine. Esto conserva solo lo que se leyó; una asignación posterior a la lectura sigue expuesta (Risks).

### 8. `jp1` se lee a través del módulo `nodes`

El adaptador DynamoDB de `nodes` ya es el dueño del formato de la partición `NODE#<club>`, así que el puerto de `nodes` expone la lectura de `accumulatedCents` y `draws` depende de ese puerto, igual que `tickets` ya depende de `nodes/ports`. La lectura declara y proyecta solo `accumulatedCents`, de modo que `targetCents` ni siquiera entra en el proceso.

`GetRuntime.Execute` hoy no recibe club: el handler pasará el `NodeID` de `auth.FromContext` (el grupo `/keno4min` ya está detrás del middleware de auth). `Jp1` pasa a `int64`; el JSON no cambia. El nombre `jp1` es del cajero legado y hoy hay un solo jackpot por club.

**Decidido:** mientras el item no exista, `jp1` es el `seedCents` de `jackpotConfig` (leído con el `FindById` que ya existe), y `0` si no hay nodo o configuración. draw-engine crea el item en la primera ronda con ventas del club, partiendo de esa semilla más el aporte (D3 de su change `settle-club-jackpots`), así que el cajero no ve un salto desde 0. keno4min solo muestra la semilla: no crea el item ni elige el objetivo. La lectura de la configuración ocurre únicamente en ese caso. Un error en cualquiera de las dos lecturas se propaga como el resto de lecturas del runtime.

*Alternativa descartada:* crear el item `JACKPOT` al crear el nodo. Agrega un segundo escritor y obliga a keno4min a sortear el objetivo secreto. Crearlo sin objetivo tampoco sirve: el plan de draw-engine no contempla un registro así.

### 9. `TicketPaid` separa premio y jackpot

El evento lleva `PrizeCents` (premio normal) y `JackpotCents` en campos separados, nunca la suma. Ahora cuesta un campo; una vez que el evento fluya sería imposible desambiguar cuánto de un pago fue premio y cuánto jackpot, que es lo que la contabilidad necesitará. El comentario actual del tipo ("PrizeCents is the amount credited to the node") deja de ser cierto: lo acreditado es la suma.

`cronos_core` **sí consume** los eventos de tiquete de keno4min, con patrones comodín: `cronos.*.ticket.created`, `.cancelled`, `.paid` y `.settled` (`src/Domain/Tickets/Events/`). Agregar el campo no rompe esa lectura: deserializa con Newtonsoft, que por defecto ignora miembros desconocidos, y `PayTicketOnTicketPaid` no usa `PrizeCents`. Lo que hoy falla es un ganador de solo jackpot: queda `Lost` en core, porque `ticket.settled` salió con `lost` y premio 0. Al pagarlo, `Ticket.Pay` de core exige `Winning` y devuelve `NotPayable`; el suscriptor lanza y el mensaje reintenta hasta su cola de errores. `Ticket.Settle` solo admite `Pending`, así que reenviar la liquidación tampoco lo corrige.

**Decidido:** `cronos_core` consume `cronos.keno4min.jackpot.awarded`, que draw-engine emite al adjudicar. Lo resuelve su change `consume-jackpot-awarded` (redactado, sin implementar): guarda el jackpot separado del premio, deriva el estado de los hechos recibidos en liquidación, adjudicación y pago, sin depender del orden, y `Ticket.Pay` deja de exigir `Winning` (solo rechaza un tiquete anulado). keno4min no consume ese evento.

### 10. Las respuestas HTTP separan premio y jackpot

El cajero necesita saber cuánto efectivo entregar. Se agrega `jackpotCents` (0 si no hay) a las respuestas de detalle y cupón (comparten `getTicketResponse`), listado, consulta múltiple y pago. El pago masivo lo agrega por tiquete y suma `totalJackpotCents`. `prizeCents` y `totalPrizeCents` conservan su significado, así que un cajero sin actualizar no ve un valor cambiado, aunque tampoco ve el jackpot.

*Alternativa descartada:* sumar el jackpot en `prizeCents`. Cambia el significado de un campo existente y borra la separación.

## Risks / Trade-offs

Abiertos hasta `ticket-write-concurrency` (bloqueo optimista), o abiertos y aceptados sin change asociado (compensación de saldo); cada riesgo indica en cuál de los dos casos está:

- [Un cobro atrasado borra un jackpot] `Update` reescribe el item completo sin comprobar cambios. Si draw-engine asigna `jackpotCents` entre la lectura y el cobro, el cobro lo borra y el acumulado ya se reinició: el dinero no se puede recuperar. → **No adjudicar** hasta `ticket-write-concurrency`.
- [Dos cobros o anulaciones concurrentes responden éxito] Ambas leen el mismo estado, core trata el segundo movimiento como repetición y los dos `Put` pueden aplicarse: dos respuestas correctas y dos eventos. En el cobro, el efectivo (premio y jackpot) se puede entregar dos veces. Ya ocurre hoy con el premio. → Lo cierra `ticket-write-concurrency`.
- [Dos anulaciones concurrentes restan dos veces] El `Delete` de `repository.go:142-147` no tiene `ConditionExpression`; si las dos transacciones se aplican, `soldCents` resta el total dos veces. El crédito no se duplica, porque la segunda repite la misma clave. → Se acepta hasta `ticket-write-concurrency`; draw-engine usa `max(soldCents, 0)`, que evita una base negativa pero no recupera lo restado de más: mientras tanto `soldCents` puede quedar por debajo de lo vendido no anulado.
- [Anulación atrasada pisa la liquidación] Una anulación que leyó `pending` y escribe después de `update-tickets` sobrescribe el resultado. Ya ocurre hoy; con adjudicación activa borraría además `jackpotCents`.
- [La compensación usa claves de idempotencia fijas por tiquete] El pago (`internal/tickets/usecase/pay.go:51-57`) y la anulación (`internal/tickets/usecase/cancel.go:60-67`) mueven saldo en core **antes** de `Update` y revierten si falla. `cronos_core` deduplica por origen y clave (`ApplyExternalBalanceMovementCommandHandler`): una repetición idéntica devuelve el movimiento anterior sin mover saldo. Por tanto: (a) si de dos operaciones concurrentes sobre el mismo tiquete una falla al guardar, su reversa anula el crédito de la otra; (b) un fallo de `Update` seguido de reintento deja el tiquete cerrado sin crédito; (c) si entre el fallo y el reintento cambia el monto (se asigna un jackpot), la misma clave con otro monto da `IdempotencyKeyReused` y el tiquete queda impagable. (a) y (b) ya ocurren hoy. → Los tres quedan **abiertos y aceptados, sin change asociado**: el dueño asume el riesgo por ahora.
- [Pago masivo sobre un índice eventual] `PayAll` paga lo que devuelve `ListByNode` sobre `GSI2` (`internal/tickets/usecase/pay_all.go:92`) sin releer. `GSI2` proyecta `ALL` (`c229aeb:docs/data-model/ticket-access-patterns.md`) y es eventualmente consistente: un listado atrasado se escribe encima del item actual, puede borrar un `jackpotCents` asignado antes de la consulta pero aún no propagado, o después de ella, y puede informar como pagado ahora un tiquete que ya lo estaba.

Aceptados y condiciones conocidas:

- [Deploy con un TIR en vuelo deja SKs mezclados] → draw-video sigue leyendo ambos formatos, pero el sorteo del jackpot de esa ronda no puede atribuir a un club los registros viejos, y anular tras el deploy un tiquete vendido antes borra una clave que no existe (el registro viejo queda hasta su `ttl`). Afecta a lo sumo una ronda y el entorno es dev. Se acepta.
- [`soldCents` negativo] Un tiquete vendido antes de que existiera el contador y anulado después aplica su `ADD` negativo sin el positivo. Es una condición conocida, no un bug: draw-engine usa `max(soldCents, 0)` como base. Un contador creado así no tiene `contributionBps`.
- [`contributionBps = 0` en clubes sin configuración] → draw-engine debe aceptar tasa cero.

Detectados en el código:

- [Ganador normal cobrado antes de la adjudicación] draw-engine solo adjudica a tiquetes `lost` o `winning` y corre después de `update-tickets` (su change `settle-club-jackpots`, D2 y D6). Quien cobre entre ambos pasos queda fuera del sorteo del jackpot. → Aceptado allá (su R5).
- [Escritura posterior al cierre] Venta y anulación comprueban la ventana del sorteo y **después** llaman a core antes de escribir; la transacción no vuelve a comprobarla. Un `ADD` posterior a que draw-engine borre el item `SALES` lo recrea huérfano, incluso negativo, hasta que caduque su `ttl`. → Mitigación posible: draw-engine deja un margen tras el cierre; la ventana ya existe hoy para `BETS#<tir>`.
- [Item caliente] Todas las ventas y anulaciones de un club en un sorteo escriben el mismo item dentro de transacciones. DynamoDB cancela con `TransactionCanceledException` una transacción que choca con otra en curso sobre el mismo item. En la venta se traduce en reembolso y error al cajero; en la anulación ejecuta la reversa descrita arriba, y el reintento cae en el caso (b). Este change aumenta la probabilidad de ese fallo **desde su primer despliegue**, con o sin jackpots. → Con pocos cajeros por club es baja. Queda **abierto y aceptado, sin change asociado**: el dueño decidió llevar este change a producción asumiendo el riesgo (Open Questions).

## Migration Plan

**keno4min se despliega primero.** draw-engine no puede leer el contador ni el nuevo SK de `BETS#<tir>` hasta que este repo los escriba.

1. El dueño del producto corrige a mano los 2 clubes de dev: atributo `jackpot` → `jackpotConfig` con `contributionBps = 10`. `Save` de nodos solo crea, así que reprocesar el evento no los corrige.
2. `cronos_core` envía `contributionBps = 10` para los clubes nuevos.
3. Desplegar keno4min, idealmente con las ventas detenidas para evitar la ronda mezclada. Hasta que llegue draw-engine nadie borra los contadores (caducan por `ttl`) y el cajero ve en `jp1` la semilla de su club (`0` si no tiene configuración) en lugar del valor fijo actual.
4. draw-engine va después y **sin adjudicar jackpots** mientras no se cumpla la condición de abajo. Su change vigente exige además el bloqueo optimista para desplegar el motor (su R1); lo implementa `ticket-write-concurrency`. Hay que revisar allá cómo se mantiene apagada la adjudicación.

**Condición para adjudicar** (las tres, desplegadas):

- `ticket-write-concurrency`: bloqueo optimista, con draw-engine participando en él. La compensación de saldo no es condición; queda abierta y aceptada, sin change asociado.
- `cronos_core` con su change `consume-jackpot-awarded`.
- El cajero mostrando y entregando `jackpotCents`.

Rollback: revertir draw-engine antes que keno4min. El keno4min anterior ignora los items nuevos, pero lee el atributo `jackpot` y reescribe los tiquetes sin `jackpotCents`: no revertirlo mientras haya jackpots asignados sin pagar.

## Open Questions

- **¿Este change puede ir a producción antes de corregir la compensación de saldo?** **Decidida: sí.** El contador puede provocar conflictos de transacción que, al anular, dejan al club sin la devolución (Risks, item caliente). Las opciones eran esperar a esa corrección o aceptar el riesgo. El dueño acepta el riesgo, y no hay change asociado que lo cierre.

El bloqueo optimista queda aplazado a `ticket-write-concurrency`. La compensación de saldo queda abierta y aceptada, sin change asociado.
