# Proposal

## Why

keno4min va a ofrecer un jackpot progresivo por club: cada venta aporta un porcentaje al acumulado y, cuando este cruza un objetivo secreto, se sortea entre los tiquetes que jugaron la ronda. El motor de liquidación (`keno4min-draw-engine`) es el dueño del jackpot, pero hoy este repo no le entrega los datos que necesita (cuánto vendió cada club y de qué club es cada registro de apuestas), no puede pagar un tiquete que gane solo el jackpot y le muestra al cajero un acumulado fijo.

## What Changes

Las rutas y líneas se refieren al código anterior a este change.

1. **BREAKING (datos)** La configuración del jackpot del nodo pasa a llamarse `JackpotConfig` (`internal/nodes/node.go`) y su atributo DynamoDB pasa de `jackpot` a `jackpotConfig` (`internal/nodes/adapters/dynamodb/item.go:24`). La clave `jackpot` del evento `cronos.core.node.created` no cambia.
2. El acumulado y el objetivo secreto viven en un item propio, `PK = NODE#<club>` / `SK = JACKPOT`, que escribe draw-engine. Nunca se guardan en el item `META` del nodo (`internal/nodes/adapters/dynamodb/repository.go:60-76`).
3. **BREAKING (contrato de tabla)** El SK del registro de apuestas pasa de `<adminId>#<ticketId>` a `<adminId>#<nodeId>#<ticketId>` (`internal/tickets/adapters/dynamodb/bets_record.go:28-30`).
4. Nuevo contador de ventas por club y sorteo, `PK = SALES#TIR#<tir>` / `SK = NODE#<club>`: la venta suma el total del tiquete y fija `contributionBps`; la anulación resta el total; ambas fijan un `ttl` de 24 horas. Ocurren en las transacciones que ya existen en `internal/tickets/adapters/dynamodb/repository.go` (`Save`, línea 75; `Update`, línea 128).
5. La venta obtiene `contributionBps` de la lectura del nodo que ya hace (`internal/tickets/usecase/create.go:78`, `adminOf`), sin lecturas adicionales.
6. El tiquete gana `jackpotCents`, que asigna draw-engine. Un tiquete `winning` se puede pagar cuando premio más jackpot es mayor que cero (`internal/tickets/ticket.go:119-136`), el pago acredita ambos montos (`internal/tickets/usecase/pay.go:65`) y este repo conserva `jackpotCents` al reescribir el tiquete.
7. `jp1` en el runtime de sorteos deja de ser un valor fijo (`internal/draws/usecase/get_runtime.go:65`) y pasa a ser el acumulado del club autenticado; mientras draw-engine no haya creado ese registro, es la semilla (`seedCents`) de su configuración, y `0` si no tiene. El contrato JSON del cajero (`t2`, `idv`, `time_betoff`, `jp1`) no cambia y el objetivo secreto nunca se expone.
8. El evento `cronos.keno4min.ticket.paid` (`internal/tickets/events/ticket_paid.go`) pasa a llevar `prizeCents` y `jackpotCents` como campos **separados**, no la suma: una vez que el evento empiece a fluir sería imposible desambiguar cuánto de un pago fue premio y cuánto jackpot.
9. Las respuestas HTTP de detalle, cupón, listado, consulta múltiple y pago de tiquetes llevan `jackpotCents` como campo aparte; el pago masivo lo lleva por tiquete y agrega `totalJackpotCents`. `prizeCents` y `totalPrizeCents` siguen siendo solo el premio normal.

**Aplazado a `ticket-write-concurrency`:** proteger las reescrituras del tiquete frente a cambios posteriores a su lectura (bloqueo optimista). **Abierto y aceptado, sin change asociado:** corregir la compensación de saldo en cobro y anulación; el dueño asume el riesgo por ahora. Los riesgos que quedan abiertos están en `design.md`.

**Condición para adjudicar jackpots:** este change se puede implementar y probar en dev solo (producción: `design.md`, Open Questions), pero draw-engine **no debe adjudicar** hasta que estén desplegados `ticket-write-concurrency` (el bloqueo; la compensación no es condición), el cambio en `cronos_core` y el cambio en el cajero (`design.md`, Migration Plan).

**Orden de despliegue:** keno4min va primero (`design.md`, Migration Plan).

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

- **Código:** `internal/nodes` (dominio, adaptador DynamoDB, puerto, caso de uso de creación, suscriptor), `internal/tickets` (dominio, evento de pago, casos de uso de venta y pago, puerto, adaptadores DynamoDB y HTTP) e `internal/draws` (caso de uso y handler del runtime).
- **Tabla compartida (`cronos-<env>-keno4min`):** nuevo item `SALES#TIR#<tir>`, nuevo formato de SK en `BETS#<tir>`, atributo renombrado en `NODE#<club>/META`, atributo `jackpotCents` en `TICKET#<id>/META`, y lectura de `NODE#<club>/JACKPOT` (de `jackpotConfig` mientras ese item no exista).
- **API:** `GET /keno4min/draws/runtime` devuelve en `jp1` un valor por club. Los pagos acreditan también el jackpot y las respuestas de tiquetes y pagos informan `jackpotCents` (el pago masivo, además, `totalJackpotCents`).
- **keno4min-draw-engine:** debe escribir `NODE#<club>/JACKPOT` y `jackpotCents`, y consumir y borrar `SALES#TIR#<tir>`. Su lector actual de `BETS#<tir>` no necesita cambios. Su change `settle-club-jackpots` supone el bloqueo optimista, que en este repo implementa `ticket-write-concurrency`.
- **cronos_core:** consume `cronos.*.ticket.paid`; el campo nuevo no rompe su deserialización. Hoy su proyección no admite pagar un ganador de solo jackpot; lo resuelve su change `consume-jackpot-awarded` (redactado, sin implementar).
- **Cajero:** debe mostrar y entregar `jackpotCents` además del premio (change aparte).
- **Datos:** los clubes nuevos deben llegar con `contributionBps = 10`. Los 2 clubes de dev con el atributo viejo los corrige a mano el dueño del producto; no hay plan de migración.
