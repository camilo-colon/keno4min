# Proposal

## Why

keno4min reescribe el tiquete con un `Put` del item completo condicionado solo a `attribute_exists(PK)` (`internal/tickets/adapters/dynamodb/repository.go:128-160`). Ese `Put` sobrescribe a ciegas cualquier cambio posterior a la lectura. Con el jackpot, draw-engine adjudica sobre el mismo item. Un cobro que leyó antes de la adjudicación y escribe después deja el tiquete `paid` sin `jackpotCents`, y para entonces el acumulado ya volvió a la semilla: ese dinero no se recupera de ningún lado.

El change `club-jackpot-sales-counter` aplazó este problema a otro requerimiento. El change `settle-club-jackpots` de draw-engine lo da por resuelto: su spec `ticket-write-concurrency` dice que el bloqueo solo será efectivo cuando keno4min participe. Este change es esa participación, y es condición para que la adjudicación pueda estar encendida.

## What Changes

Las rutas y líneas se refieren al código actual de `develop`, sin `club-jackpot-sales-counter` implementado.

1. **Bloqueo optimista del tiquete.** El item `TICKET#<id>` / `META` lleva un atributo `version`. La venta lo crea en `0` y un item sin el atributo vale `0`. `Repository.Update` guarda solo si la `version` almacenada sigue siendo la leída, y la deja incrementada en 1. Todo va en la misma transacción que el outbox y, en la anulación, que el borrado de `BETS#` y el `ADD` del contador. Si la versión cambió, la transacción entera se rechaza con un error tipado de conflicto, distinto de los demás fallos de la transacción.
2. **Invariante explícita entre repositorios:** todo escritor de `TICKET#<id>` / `META` incrementa `version`, y `paid` y `cancelled` son estados terminales para todos ellos. Son cinco operaciones: el cobro, la anulación y el pago masivo de este repo (las tres por `Repository.Update`), y en draw-engine la liquidación de `update-tickets` y la adjudicación de `SettleJackpots`.
3. **El pago masivo relee cada candidato.** `PayAll` usa el listado de `GSI2` solo para elegir candidatos. Cada uno se relee con lectura consistente (`GetByID`) antes de pagarlo, así que la versión que se comprueba y el monto que se acredita salen del item base, no del índice (`internal/tickets/usecase/pay_all.go:89-106`).
4. **Un conflicto se informa, no se reintenta.** El cobro y la anulación responden `409` cuando la versión cambió: como ya pagado o ya anulado si el tiquete quedó así, y como conflicto en otro caso. El pago masivo informa ese tiquete como fallido y sigue con los demás. Nadie repite automáticamente la operación sobre el estado nuevo: el cajero tiene que ver el tiquete actualizado, por ejemplo con el jackpot recién adjudicado.

**Lo que ya cubre `club-jackpot-sales-counter`, y aquí no se repite:** el mapeo de `jackpotCents` en el item (su tarea 4.2), el monto acreditado (tarea 4.3) y el `ADD` negativo del contador en la anulación (tarea 3.3).

**Abierto y aceptado, sin change asociado:** la compensación de saldo del cobro y la anulación (claves de idempotencia fijas y reversa incondicional). El dueño asume el riesgo por ahora. Este change no la toca; el residual que deja está descrito sin atenuantes en `design.md`, Risks.

**Condición para adjudicar jackpots:** este change, desplegado junto con `club-jackpot-sales-counter`, basta del lado de keno4min para que la adjudicación pueda estar encendida. No hay interruptor: la condición se cumple con el orden de despliegue (`design.md`, Migration Plan).

## Capabilities

### New Capabilities

- `ticket-write-concurrency`: la contraparte en keno4min del bloqueo optimista sobre `TICKET#<id>` / `META` (versión del tiquete, escritura condicionada, conflicto tipado, invariante entre todos los escritores). Lleva el mismo nombre que la spec espejo de `settle-club-jackpots` en draw-engine.

### Modified Capabilities

Ninguna: `openspec/specs/` todavía no tiene capacidades.

## Impact

- **Código:** `internal/tickets`:
  - dominio: `Version` en `common.AggregateRoot`, que `Ticket` embebe (`internal/common`);
  - adaptador DynamoDB: `version` en el item, condición en `Update` y clasificación de la cancelación de la transacción;
  - puerto: error de conflicto;
  - casos de uso `Pay`, `Cancel` y `PayAll`: relectura para elegir la respuesta y relectura del pago masivo;
  - HTTP: `409` al conflicto.

  No toca `internal/nodes` ni `internal/draws`, ni la compensación de saldo.
- **Tabla compartida (`cronos-<env>-keno4min`):** atributo `version` (número) en `TICKET#<id>` / `META`. No hay items nuevos.
- **API:** el cobro y la anulación pueden responder `409` cuando el tiquete cambió después de leerlo; el pago masivo informa esos tiquetes como fallidos.
- **`cronos_core`:** sin cambios.
- **keno4min-draw-engine:** sin cambios más allá de su change `settle-club-jackpots`, que ya incrementa `version` en `update-tickets` y `SettleJackpots` (su D11). Este change es la parte de keno4min que esa spec da por supuesta.
- **Despliegue:** sale junto con `club-jackpot-sales-counter`, en el mismo despliegue de keno4min, antes que core y draw-engine.
