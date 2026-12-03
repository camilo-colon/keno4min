# Proposal

## Why

keno4min va a ofrecer un jackpot progresivo por club: cada venta aporta un porcentaje al acumulado y, cuando este cruza un objetivo secreto, se sortea entre los tiquetes que jugaron la ronda. El motor de liquidación (`keno4min-draw-engine`) es el dueño del jackpot, pero hoy este repo no le entrega los datos que necesita (cuánto vendió cada club y de qué club es cada registro de apuestas), no puede pagar un tiquete que gane solo el jackpot y le muestra al cajero un acumulado fijo.

## What Changes

Las rutas y líneas se refieren al código anterior a este change.

1. **BREAKING (datos)** La configuración del jackpot del nodo pasa a llamarse `JackpotConfig` (`internal/nodes/node.go`) y su atributo DynamoDB pasa de `jackpot` a `jackpotConfig` (`internal/nodes/adapters/dynamodb/item.go:24`). La clave `jackpot` del evento `cronos.core.node.created` no cambia.
2. El acumulado y el objetivo secreto viven en un item propio, `PK = NODE#<club>` / `SK = JACKPOT`, que escribe draw-engine. Nunca se guardan en el item `META` del nodo (`internal/nodes/adapters/dynamodb/repository.go:60-76`).
3. **BREAKING (contrato de tabla)** El SK del registro de apuestas pasa de `<adminId>#<ticketId>` a `<adminId>#<nodeId>#<ticketId>` (`internal/tickets/adapters/dynamodb/bets_record.go:28-30`).
4. Nuevo contador de ventas por club y sorteo, `PK = SALES#TIR#<tir>` / `SK = NODE#<club>`: la venta suma el total del tiquete y fija `contributionBps`; la anulación resta el total. Ambas cosas ocurren en las transacciones que ya existen en `internal/tickets/adapters/dynamodb/repository.go` (`Save`, línea 75; `Update`, línea 128).
5. La venta obtiene `contributionBps` de la lectura del nodo que ya hace (`internal/tickets/usecase/create.go:78`, `adminOf`), sin lecturas adicionales.
6. El tiquete gana `jackpotCents`, que asigna draw-engine. Un tiquete `winning` se puede pagar cuando premio más jackpot es mayor que cero (`internal/tickets/ticket.go:119-136`), el pago acredita ambos montos (`internal/tickets/usecase/pay.go:65`) y este repo conserva `jackpotCents` al reescribir el tiquete.
7. `jp1` en el runtime de sorteos deja de ser un valor fijo (`internal/draws/usecase/get_runtime.go:65`) y pasa a ser el acumulado del club autenticado. El contrato JSON del cajero (`t2`, `idv`, `time_betoff`, `jp1`) no cambia y el objetivo secreto nunca se expone.
8. **Decisión pendiente, no se resuelve en este change:** el evento `cronos.keno4min.ticket.paid` (`internal/tickets/events/ticket_paid.go`) hoy lleva solo `prizeCents`. Si `cronos_core` necesita distinguir premio normal de jackpot para contabilidad, debe llevar ambos en campos separados. La misma pregunta aplica a `prizeCents` y `totalPrizeCents` en las respuestas HTTP de tiquetes y pagos. Ver `design.md`, Open Questions.

**Cambio de producto respecto del PRD §12.2:** la base del aporte es lo vendido no anulado, no la ganancia de la casa. Con la intención de conservar la tasa efectiva, `contributionBps` se recalibra de 100 a 10. Las razones están en `design.md`.

**Fuera de este repo (todo de draw-engine):** calcular e incrementar el acumulado, sortear el ganador, asignar `jackpotCents` y el estado `winning`, reiniciar a la semilla y elegir el nuevo objetivo secreto. No se crea un paquete `internal/jackpots`. Los dos repos se comunican solo por la tabla compartida; este change no agrega eventos, colas ni streams entre ellos.

## Capabilities

### New Capabilities

- `club-jackpot-configuration`: cómo se guarda la configuración del jackpot de un club y su separación del estado del jackpot.
- `draw-bets-record`: forma del registro de apuestas por sorteo que lee draw-engine.
- `club-sales-counter`: contador de lo vendido no anulado por club y sorteo.
- `jackpot-ticket-payment`: pago de tiquetes que llevan jackpot asignado.
- `club-jackpot-display`: acumulado del club que se expone al cajero.

### Modified Capabilities

Ninguna: `openspec/specs/` todavía no tiene capacidades.

## Impact

- **Código:** `internal/nodes` (dominio, adaptador DynamoDB, puerto, caso de uso de creación, suscriptor), `internal/tickets` (dominio, casos de uso de venta y pago, puerto, adaptador DynamoDB) e `internal/draws` (caso de uso y handler del runtime).
- **Tabla compartida (`cronos-<env>-keno4min`):** nuevo item `SALES#TIR#<tir>`, nuevo formato de SK en `BETS#<tir>`, atributo renombrado en `NODE#<club>/META`, atributo `jackpotCents` en `TICKET#<id>/META`, y lectura de `NODE#<club>/JACKPOT`.
- **API:** `GET /keno4min/draws/runtime` devuelve en `jp1` un valor por club. Los pagos acreditan también el jackpot.
- **keno4min-draw-engine:** debe escribir `NODE#<club>/JACKPOT` y `jackpotCents`, y consumir y borrar `SALES#TIR#<tir>`. Su lector actual de `BETS#<tir>` no necesita cambios.
- **cronos_core y datos:** los clubes nuevos deben llegar con `contributionBps = 10`. Los 2 clubes de dev con el atributo viejo los corrige a mano el dueño del producto; no hay plan de migración.
