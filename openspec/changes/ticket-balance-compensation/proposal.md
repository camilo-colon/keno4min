# Proposal

## Why

El cobro y la anulación acreditan en `cronos_core` **antes** de escribir el tiquete y, si la escritura falla, revierten siempre, con claves de idempotencia fijas por tiquete (`internal/tickets/usecase/pay.go:62-77`, `internal/tickets/usecase/cancel.go:71-86`). Core repite una clave idéntica sin mover saldo y rechaza la misma clave con otro monto. Por eso hoy un reintento puede cerrar el tiquete sin que el dinero llegue al club, y un cobro cuyo monto cambió puede quedar impagable.

El change `ticket-write-concurrency` agrega el bloqueo optimista y deja estos huecos expresamente abiertos: el candado convierte las sobrescrituras silenciosas en rechazos visibles, y cada rechazo cae en esta compensación defectuosa. El dueño decidió tratar el saldo en este requerimiento propio, separado del jackpot, y está considerando un patrón saga. Este change recoge el análisis hecho y lo deja como propuesta a decidir, no como la única respuesta.

## What Changes

Las rutas y líneas se refieren al código actual de `develop`.

1. **Claves de idempotencia por versión leída.** El crédito y su reversa, en el cobro y en la anulación, dejan de usar una clave fija por tiquete y la derivan de la `version` leída (`ticket-write-concurrency`). Dos montos distintos para un mismo tiquete nunca comparten clave.
2. **La reversa la decide el estado guardado, no el error.** Si la escritura falla, keno4min relee el tiquete con lectura consistente. Solo revierte cuando la versión pasó de largo sin que una operación basada en la misma versión consumiera el crédito.
3. **Reintento acotado mientras la versión no cambie.** Agotados los reintentos, keno4min revierte solo si puede asegurar que la versión leída ya no admite escrituras. El mecanismo analizado es una "valla": un incremento de `version` condicionado a la leída. Es una decisión abierta frente a un saga (`design.md`).
4. **La compensación no depende de la conexión del cajero**, y una reversa que no se aplica queda registrada para conciliar.
5. **Una escritura propia confirmada se informa como éxito**, aunque su respuesta se haya perdido.

**Lo que ya cubre `club-jackpot-sales-counter`, y aquí no se repite:** el monto acreditado `prizeCents + jackpotCents` y la reversa por ese mismo monto (requisito "El pago acredita premio y jackpot", tarea 4.3). Este change reemplaza la *clave* de esos movimientos y la *condición* para revertirlos.

**Lo que cubre `ticket-write-concurrency`, y aquí no se repite:** el atributo `version`, la escritura condicionada, el conflicto tipado con su `409`, la relectura del pago masivo y la invariante entre los escritores del tiquete.

**Dependencia:** este change requiere `ticket-write-concurrency` desplegado. Sin la versión, ni las claves ni la regla de reversa tienen sentido.

## Capabilities

### New Capabilities

- `ticket-balance-compensation`: cómo mueven saldo el cobro y la anulación en `cronos_core` (claves de idempotencia, condición para revertir, reintentos y registro) para que el club reciba exactamente un crédito neto por tiquete cerrado.

### Modified Capabilities

Ninguna: `openspec/specs/` todavía no tiene capacidades. El requisito "El pago acredita premio y jackpot" de `club-jackpot-sales-counter` se cita por nombre: este change condiciona su reversa.

## Impact

- **Código:** `internal/tickets/usecase` (`Pay`, `Cancel`: claves, relectura, reintentos y, si se elige la valla, la llamada a ella) e `internal/tickets/adapters/dynamodb` y su puerto (la valla, si se elige).
- **Tabla compartida:** sin atributos nuevos. Si se elige la valla, keno4min hace además un `ADD version 1` sin otro cambio, que cumple la invariante de `ticket-write-concurrency`.
- **`cronos_core`:** sin cambios. Cambia el formato de la `Idempotency-Key` que keno4min envía; core la trata como texto opaco.
- **keno4min-draw-engine:** sin cambios.
- **Despliegue:** después de `ticket-write-concurrency`, o en el mismo despliegue. No condiciona la adjudicación de jackpots.
