# Tasks

Las rutas y líneas se refieren al código actual de `develop`. El detalle de cada decisión está en `design.md`.

**Precondición:** `ticket-write-concurrency` implementado (versión en el tiquete, `ErrTicketVersionConflict`, elección del error de respuesta tras un conflicto) y `club-jackpot-sales-counter` con su tarea 4.3 (crédito `prizeCents + jackpotCents`). **Antes de empezar**, el dueño decide entre la valla y un saga (`design.md`, Open Questions). Estas tareas describen la valla; si se elige un saga, el change se reescribe.

## 1. Valla en el repositorio

- [ ] 1.1 Agregar al puerto y al adaptador la valla de la decisión 3: un `UpdateItem` sobre `TICKET#<id>` / `META` con `ADD #version :uno`, condicionado a `#version = :v` (o a `attribute_not_exists(#version)` si `v = 0`), sin otros atributos ni outbox, que devuelve `ErrTicketVersionConflict` si la condición falla. Verificar en `repository_test.go` la clave, la expresión, la condición en ambas formas, la ausencia de outbox y la traducción del error.

## 2. Claves de idempotencia por versión

- [ ] 2.1 Cambiar `paymentCredit` y `paymentReversal` (`internal/tickets/usecase/pay.go:62-77`), y `cancellationCredit` y `cancellationReversal` (`internal/tickets/usecase/cancel.go:71-86`), a las claves de la decisión 1 (`ticket:<id>:<op>-credit:v<version>` y `…:reversal`), con la versión leída. El monto no cambia respecto de `club-jackpot-sales-counter`. Verificar con tests de caso de uso (`pay_test.go`, `cancel_test.go`) y una pasarela falsa que registra los movimientos: la clave incluye la versión, dos llamadas sobre la misma versión producen la misma clave y versiones distintas producen claves distintas.

## 3. Compensación por relectura y reintento acotado

- [ ] 3.1 Extraer en `internal/tickets/usecase` un paso común a `payTicket` y `Cancel.Execute` que, tras el crédito, escriba con `Update` y, ante cualquier fallo, relea con `GetByID` y aplique la tabla de la decisión 2. El paso:
  - reintenta mientras la versión no cambie (decisión 3: 3 intentos de escritura en total, con jitter de 50 a 200 ms inyectable para los tests);
  - al agotar los intentos, aplica la valla de la tarea 1.1 y revierte si se aplica;
  - reconoce la propia escritura por `paidBy` y `paidAt` (decisión 5);
  - ejecuta relectura, reintentos, valla y reversa con `context.WithoutCancel`, y reintenta la reversa con su clave hasta 3 veces (decisión 4);
  - registra en nivel error el tiquete, la versión, la clave y el monto cuando deja un crédito sin consumir ni revertir.

  Reemplazar la reversa incondicional (`pay.go:55-58`, `cancel.go:64-67`). Conservar la elección del error de respuesta que hizo `ticket-write-concurrency`.

  Verificar con tests de caso de uso, con un repositorio falso programable y la pasarela falsa, que cubran cada escenario de la spec `ticket-balance-compensation`:
  - reintento sobre la misma versión, monto distinto tras una adjudicación y dos operaciones sobre la misma versión;
  - otra operación que consumió el crédito, escritura propia con respuesta perdida, versión que avanzó por otro escritor, pagado más tarde sobre otra versión y dos operaciones rechazadas por el mismo cambio;
  - anulación atrasada y fallo al releer;
  - contención en el contador de ventas, reintentos agotados (valla aplicada y reversa), reintentos agotados sin poder asegurar la versión y adjudicación en curso durante los reintentos;
  - crédito que no obtiene respuesta, reversa rechazada por saldo insuficiente (`ErrInsufficientBalance`) y cajero que cierra la conexión (contexto cancelado a mitad del bucle).

  En cada caso, comprobar los movimientos enviados (clave, tipo y monto) y el error devuelto.
- [ ] 3.2 Actualizar el comentario de `PayAll` (`internal/tickets/usecase/pay_all.go:21-22`) para atribuir la garantía de no acreditar dos veces al bloqueo más la clave por versión. Documentar en `pay_ticket.go` y `cancel_ticket.go` que `balanceCents` es el saldo del movimiento original cuando core repite. Verificar con `go vet ./...`.

## 4. Integración

- [ ] 4.1 Ejecutar `go test ./...` y `go vet ./...` sin fallos.
- [ ] 4.2 En dev (prueba no determinista: repetirla varias veces), lanzar en paralelo dos cobros del mismo tiquete y, aparte, dos anulaciones de otro. Comprobar que core registra exactamente un crédito neto por tiquete (movimientos con esa `reference`), con la clave de la versión leída, y que no queda ninguna reversa que deje al club sin crédito.
- [ ] 4.3 En dev, cobrar un tiquete leído antes de una adjudicación escrita a mano que incremente `version`. El primer cobro responde `409` y su crédito se revierte. El segundo acredita `prizeCents + jackpotCents` con una clave nueva, sin `409 IdempotencyKeyReused` de core.

## Workflow follow-up

- **Decisión del dueño:** valla o saga (`design.md`, Open Questions). Con la valla, aceptar los créditos huérfanos residuales que quedan registrados para conciliar (`design.md`, Risks); la conciliación y su alarma son trabajo aparte.
- Desplegar después de `ticket-write-concurrency` (o con él), sin solapamiento de instancias viejas y nuevas de keno4min.
- Ajustar en `club-jackpot-sales-counter` el escenario "Fallo al guardar el pago" de "El pago acredita premio y jackpot" y la prueba de su tarea 4.3: con este change, la reversa solo aplica cuando la versión avanzó.
- Archivar el change una vez revisado e implementado.
