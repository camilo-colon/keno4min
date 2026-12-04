# Design

## Context

Ver `proposal.md`, Why. Las rutas y líneas son las del código actual de `develop`. Este change se implementa **sobre** `club-jackpot-sales-counter` (crédito `prizeCents + jackpotCents`, su tarea 4.3) y **sobre** `ticket-write-concurrency` (atributo `version`, `ports.ErrTicketVersionConflict`, relectura del pago masivo).

Estado relevante:

- `payTicket` (`internal/tickets/usecase/pay.go:47-60`) y `Cancel.Execute` (`internal/tickets/usecase/cancel.go:57-68`) acreditan **antes** de escribir y, si `Update` falla por cualquier motivo, debitan una reversa. Las claves son fijas por tiquete: `ticket:<id>:pay-credit`, `ticket:<id>:pay-credit-reversal`, `ticket:<id>:cancel-credit` y `ticket:<id>:cancel-credit-reversal`.
- `cronos_core` (`ApplyExternalBalanceMovementCommandHandler`) deduplica por origen y clave. Una repetición idéntica (nodo, tipo, monto, razón y referencia) devuelve el movimiento original **sin mover saldo**, con `200` en lugar de `201`. La misma clave con otro monto devuelve `409 IdempotencyKeyReused`. El cliente de keno4min (`internal/tickets/adapters/core/client.go:109-121`) trata cualquier `2xx` como éxito, un `422` como `ErrInsufficientBalance` y un `409` como error genérico.
- Con `ticket-write-concurrency` desplegado, una escritura basada en una versión vieja se rechaza con `ErrTicketVersionConflict`, y `paid` y `cancelled` son terminales para los cinco escritores del tiquete.

## Goals / Non-Goals

**Goals:**

- Que el club reciba exactamente un crédito neto por tiquete cobrado o anulado, también con reintentos, concurrencia y adjudicaciones a mitad de camino.
- Cerrar los residuos de dinero que `ticket-write-concurrency` deja abiertos (su `design.md`, Risks).

**Non-Goals:**

- Cambiar `cronos_core` o su contrato de movimientos.
- Un proceso de conciliación de saldo. Solo se deja el registro que lo haría posible (Risks).
- Decidir aquí entre la valla y un saga: es la pregunta abierta de este change.

## Decisions

### 1. Clave de idempotencia por versión leída

```
ticket:<id>:pay-credit:v<version>              ticket:<id>:cancel-credit:v<version>
ticket:<id>:pay-credit:v<version>:reversal     ticket:<id>:cancel-credit:v<version>:reversal
```

Se probaron tres esquemas contra estos casos:

| Caso | Fija por tiquete (hoy) | Única por intento | **Por versión leída + relectura** |
|---|---|---|---|
| 1. Dos operaciones concurrentes sobre la misma versión | El perdedor revierte el crédito del ganador | Pasa | Pasa: comparten crédito; el perdedor ve que el ganador lo consumió |
| 2. Falla la escritura sin cambio de versión, y se reintenta | La reversa se aplica y el reintento se repite sin mover saldo: tiquete cerrado sin crédito | Pasa | Pasa: no se revierte y el reintento repite el crédito |
| 3. Adjudicación entre lectura y escritura, reintento con monto mayor | `409 IdempotencyKeyReused`: tiquete impagable | Pasa | Pasa: versión nueva, clave nueva |
| 4. El crédito no responde, pero core lo aplicó | Se autocorrige en el reintento | Crédito huérfano | Se autocorrige si el reintento ocurre en la misma versión |
| 5. El proceso muere entre crédito y escritura | Se autocorrige en el reintento | Crédito huérfano | Igual que 4 |
| 6. La reversa no se aplica (core caído, saldo insuficiente) | El reintento la repite | Crédito huérfano | Crédito huérfano: la versión ya avanzó y nadie repite esa reversa. Se registra para conciliar (decisión 4) |

Con la clave por versión, una misma clave lleva siempre el mismo monto: el monto sale del tiquete en esa versión, y todo cambio de monto incrementa la versión. **La clave y el bloqueo descansan en la misma invariante** (todo escritor incrementa `version`, de `ticket-write-concurrency`). Si un escritor cambiara el monto sin incrementarla, volvería el `409` de core.

*Alternativas descartadas:*

- **Clave única por intento.** Cierra 1–3, pero convierte 4 y 5 de autocorregibles en huérfanos seguros.
- **Escribir primero y acreditar después, con clave fija.** Cierra 1–3 sin reversa, pero contradice el requisito de `club-jackpot-sales-counter` ("la reversa MUST ser por ese mismo monto"). También deja un tiquete `paid`, con su `ticket.paid` ya emitido, sin crédito si core falla. Como `paid` es terminal y responder éxito a un segundo cobro entregaría el efectivo dos veces, el cajero no tendría cómo completarlo.

### 2. La reversa la decide la relectura

Tras un fallo de escritura posterior al crédito, el caso de uso relee el tiquete con `GetByID` (consistente) y decide así (`v` es la versión leída antes de acreditar):

| Relectura | Significado | Acción | Respuesta |
|---|---|---|---|
| `version = v + 1` y estado destino (`paid` / `cancelled`) | Una operación basada en `v` se guardó y consumió el crédito compartido | No revertir | Éxito si es la propia escritura (decisión 5); si no, `409` ya pagado / ya anulado |
| `version > v`, cualquier otro caso | Nadie podrá ya escribir sobre `v`: el crédito de `v` quedó huérfano | Revertir con la clave de reversa de `v`, por el mismo monto | La que fija `ticket-write-concurrency` para el estado releído |
| `version = v` | La escritura no se aplicó y el crédito sigue siendo consumible | No revertir; reintentar (decisión 3) | — |
| La relectura falla, o devuelve un tiquete inexistente o una versión menor que `v` | Desconocido o imposible | No revertir; registrar | Error |

La ventana del sorteo de la anulación no se vuelve a comprobar en los reintentos. No hace falta: si el sorteo cerró y `update-tickets` liquidó, la versión avanzó y la tabla lleva a revertir.

Que `version = v + 1` con estado destino identifique sin ambigüedad una escritura basada en `v` depende de que `paid` y `cancelled` sean terminales para los cinco escritores, como exige `ticket-write-concurrency`.

Si dos operaciones rechazadas por el mismo cambio revierten, ambas usan la misma clave de reversa y core aplica una sola.

**Esto precisa el requisito "El pago acredita premio y jackpot" de `club-jackpot-sales-counter`:** su escenario "Fallo al guardar el pago" se lee como "revertir ante todo fallo de escritura". Aquí la reversa solo ocurre cuando la versión avanzó. El monto sigue siendo el de ese requisito.

### 3. Reintento acotado mientras la versión no cambie, y qué hacer al agotarlo

Si la relectura muestra `version = v`, el caso de uso reintenta `Update` con el mismo tiquete, hasta **3 intentos de escritura en total**, con una espera corta con jitter entre ellos. Después de cada fallo vuelve a releer y aplica la tabla de la decisión 2.

Una sola relectura no basta. Si la escritura se canceló por una transacción en curso de `SettleJackpots` sobre el mismo tiquete, la relectura todavía puede mostrar `v`. El reintento siguiente choca con la versión ya confirmada y lleva a la fila "versión avanzó", que revierte. Sin el bucle, el crédito de `v` quedaría sin revertir y el próximo cobro, ya en `v + 1`, acreditaría otra vez el premio más el jackpot.

El caso más frecuente es la anulación contra el contador `SALES#TIR#<tir>` / `NODE#<club>` caliente (Risks de `club-jackpot-sales-counter`, "Item caliente"). Allí el reintento casi siempre se guarda.

**Al agotar los reintentos: la decisión abierta.** La spec exige el resultado: revertir solo si ninguna escritura basada en `v` puede ya confirmarse; si no se puede asegurar, responder error sin revertir. Revertir sin esa garantía no sirve: el reintento del cajero sobre la misma versión repetiría el crédito sin mover saldo y cerraría el tiquete sin dinero, que es el fallo de hoy. No hacer nada tampoco: en la **anulación**, un cajero que recibe el error y no reintenta deja el reembolso hecho, y la versión **siempre** avanza después, porque `update-tickets` liquida al cierre. El club quedaría reembolsado con el tiquete vivo, que además puede ganar.

**Opción analizada: la valla.** Un `UpdateItem` sobre `TICKET#<id>` / `META` con `ADD #version :uno`, condicionado a `#version = :v` (o a su ausencia si `v = 0`), sin otro cambio y sin outbox.

- Si se aplica, ninguna escritura basada en `v` puede ya confirmarse: se revierte con su clave y se responde error. El próximo intento del cajero lee `v + 1` y usa una clave nueva.
- Si falla por la condición, otra escritura movió la versión: se relee y se aplica la tabla.
- Si falla por otro motivo (DynamoDB no disponible), se responde error **sin revertir** y se registra.

Ventajas: es una escritura de un solo item, fuera de la transacción, así que no compite por el contador `SALES#` caliente que suele causar los fallos. Cumple la invariante de `ticket-write-concurrency`, porque incrementa `version`, y no toca estados terminales, porque solo se aplica si el tiquete sigue en `v`. draw-engine no la nota, porque sus condiciones son de estado. Costo: una escritura sin cambio de negocio que mueve la versión. Puede hacer chocar a otro cajero que escribía sobre `v` en ese instante; el resultado es correcto, pero son dos errores. Sigue dependiendo de que DynamoDB responda.

**Alternativa que considera el dueño: un saga.** Por ejemplo, un estado intermedio del tiquete (reservado para cobro o anulación) escrito con el candado **antes** de mover saldo; después el movimiento, y por último la confirmación o la compensación explícita, con un paso de recuperación para los sagas que quedan a medias. Daría un registro durable de cada movimiento pendiente y eliminaría los huérfanos de los casos 4–6. A cambio, cambia la máquina de estados del tiquete, que comparte con draw-engine: `SettleJackpots` solo adjudica a `lost` o `winning`, y un tiquete reservado quedaría fuera. También exige un proceso de recuperación. Si se elige, reemplaza las decisiones 1–3 de este diseño y buena parte de la spec, y habría que coordinarlo con draw-engine y `cronos_core`.

### 4. La compensación no depende de la conexión del cajero

La relectura, los reintentos, la valla (si se elige) y la reversa corren con `context.WithoutCancel`. Hoy solo la reversa lo hace (`pay.go:56`, `cancel.go:65`). Si el cajero cierra la conexión a mitad del bucle, una relectura cancelada caería en "relectura falla → no revertir" y dejaría un crédito huérfano.

La reversa se reintenta con su misma clave hasta 3 veces. Si no se aplica, porque core no está disponible o porque responde `422` (saldo insuficiente: el club ya gastó el crédito), se registra en nivel error con tiquete, versión, clave y monto, y se responde error. Ninguna operación posterior la repite: la versión ya avanzó y las claves nuevas son otras (caso 6).

### 5. Reconocer la propia escritura

Una escritura que DynamoDB confirmó pero cuya respuesta se perdió aparece en la relectura como `version = v + 1` y en estado destino, igual que la de una operación concurrente. Para no responderle "ya pagado" al cajero que sí pagó, el caso de uso compara `paidBy` y `paidAt` del item con los que puso su propio `ticket.Pay` o `ticket.Cancel` (ambos los fijan, `ticket.go:105-106` y `:139-140`). Si coinciden, la escritura es suya y responde éxito. `paidAt` tiene precisión de milisegundos y lo fija el proceso. **Riesgo aceptado:** dos peticiones del mismo usuario sobre el mismo tiquete en el mismo milisegundo responderían éxito las dos. Cerrarlo exigiría un atributo de token por escritura, que no compensa.

En una repetición, core devuelve el movimiento original, así que el `balanceCents` de la respuesta es el saldo de aquel momento, no el actual. Se acepta y se documenta en el handler.

## Risks / Trade-offs

- **[Crédito huérfano residual]** Con la valla, un crédito queda sin consumir ni revertir en tres casos: (a) la valla no se aplica porque DynamoDB no está disponible; (b) el crédito no responde (caso 4) o el proceso muere entre crédito y escritura (caso 5), y la versión avanza antes de que el cajero reintente; (c) la reversa no se aplica (caso 6). En el cobro, el club recibe un premio que nadie pagó; en la anulación, queda **reembolsado con el tiquete vivo**. → Cada caso se registra en nivel error con tiquete, versión, clave y monto, para conciliar contra los movimientos de core por `reference`. Con clave por intento, (b) ocurriría con certeza en cada crédito sin respuesta. Un saga cerraría (a) y (b) con su registro durable.
- **[Fallo correlacionado]** Una caída de DynamoDB durante un pago masivo hace fallar escritura y valla en cada tiquete, y deja un crédito pendiente por tiquete intentado. Si el cajero reintenta el lote con la tabla de vuelta, todos se repiten y se escriben. Si entre medio `SettleJackpots` mueve la versión de alguno, ese queda huérfano. → La alarma sobre el registro debe disparar por volumen; el lote ya informa `internal_error` en cada fallido.
- **[Relectura inconclusa]** Si la relectura falla, no se revierte. Inclina el error hacia un crédito de más, no de menos, y queda registrado igual.
- **[Latencia en la anulación con contención]** Hasta 3 intentos con espera. → Acotado; preferible a un club sin reembolso.
- **[Despliegue escalonado de keno4min]** Durante el relevo conviven instancias con claves fijas y reversa ante todo fallo, e instancias con este change. Un cobro que falla en una instancia nueva conserva su crédito `…:v<n>`; si el cajero reintenta en una vieja, esta acredita con la clave fija: dos créditos. El caso inverso es inocuo. → Desplegar sin solapamiento de versiones o con las ventas detenidas.
- **[Rollback]** Revertir este change devuelve las claves fijas y la reversa incondicional, es decir, los residuos que documenta `ticket-write-concurrency`. Las claves `…:v<n>` ya usadas en core no chocan con las fijas.

## Migration Plan

1. **Requisito previo:** `ticket-write-concurrency` desplegado en el entorno (o en el mismo despliegue que este change).
2. Desplegar keno4min con este change, sin solapamiento de instancias viejas y nuevas.

No condiciona la adjudicación de jackpots: con el candado, una adjudicación ya no se pierde, y lo que este change cierra son huecos de saldo. Mientras no se despliegue, rigen los residuos de `ticket-write-concurrency` (su `design.md`, Risks).

**Rollback:** redesplegar keno4min sin este change, conservando `ticket-write-concurrency`.

## Open Questions

- **Valla o saga** al agotar los reintentos (decisión 3). La spec fija el resultado, no el mecanismo, así que la valla la cumple. Un saga reemplazaría además las decisiones 1–2 y partes de la spec: si el dueño lo elige, este change se reescribe antes de implementarse.
- Número exacto de intentos y espera de la decisión 3: se fija en 3 intentos con jitter de 50 a 200 ms, ajustable en la implementación tras medir la contención en dev.
