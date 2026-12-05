# Tasks

Las rutas y líneas se refieren al código actual de `develop`. El detalle de cada decisión está en `design.md`.

**Precondición:** este change se implementa sobre `club-jackpot-sales-counter`, con sus tareas 3.3 (`ADD` negativo del contador en la anulación), 4.2 (`jackpotCents` en el item) y 4.3 (crédito `prizeCents + jackpotCents`) ya hechas. Se despliega con aquel. La compensación de saldo no se toca aquí: queda abierta y aceptada por el dueño, sin change asociado (`design.md`, Risks).

## 1. Versión en el tiquete

- [x] 1.1 Añadir `Version int64` a `Ticket` (`internal/tickets/ticket.go`) y el atributo `version` a `ticketItem`, **sin** `omitempty`, mapeado en `toItem` y `fromItem` (`internal/tickets/adapters/dynamodb/item.go`). Una venta nueva sale con `Version = 0`. Verificar en `item_test.go` la ida y vuelta y que un item sin `version` se lee como `0`. Verificar también que `Save` escribe `version = 0`, con una aserción en `repository_test.go` sobre el `Put` del tiquete.
- [x] 1.2 Mover `Version int64` de `Ticket` a `common.AggregateRoot` (`internal/common/aggregate_root.go`), que `Ticket` embebe, para reutilizar el bloqueo en otros agregados (`design.md`, decisión 1). `fromItem` lo asigna como campo promovido (`Version: item.Version`, válido desde Go 1.27); `Update` y los tests siguen usando `ticket.Version`. Verificar con `go build ./...` y `go test ./internal/tickets/...`.

## 2. Escritura condicionada y conflicto tipado

- [x] 2.1 Cambiar el `Put` de `Repository.Update` (`internal/tickets/adapters/dynamodb/repository.go:137-141`) para escribir `version = ticket.Version + 1` con la condición de la decisión 1: `#version = :read` si la versión leída es mayor que 0, y `attribute_exists(PK) AND (attribute_not_exists(#version) OR #version = :zero)` si es 0. Actualizar `ticket.Version` solo si la transacción se confirma. Verificar en `repository_test.go`, ampliando `capturedTransaction` con `ConditionExpression`, nombres y valores:
  - ambas formas de la condición y la versión escrita;
  - que tras el éxito `ticket.Version` subió;
  - que la anulación sigue enviando el borrado de `BETS#`, el `ADD` del contador y el outbox.
- [x] 2.2 Declarar `ports.ErrTicketVersionConflict` en `internal/tickets/ports/repository.go` y, en `Update`, traducir a ese error un `TransactionCanceledException` cuyo `CancellationReasons[0]` sea `ConditionalCheckFailed`. Cualquier otra cancelación o error sigue siendo genérico. Verificar en `repository_test.go`, con el servidor de prueba devolviendo `TransactionCanceledException` con razones:
  - `ConditionalCheckFailed` en el índice 0 da el error tipado;
  - `TransactionConflict` en el índice 0, o `ConditionalCheckFailed` en otro índice, no lo dan;
  - en todos los casos `ticket.Version` no cambia.

## 3. Respuesta a un conflicto

- [x] 3.1 En `payTicket` (`internal/tickets/usecase/pay.go:47-60`) y `Cancel.Execute` (`internal/tickets/usecase/cancel.go:57-68`), ante `ErrTicketVersionConflict` y después de la reversa existente, que no cambia, releer con `GetByID` y elegir el error según la decisión 3. Si la operación ya no es válida sobre el tiquete releído, devolver el error de dominio de aplicarla; si sigue siendo válida o la relectura falla, `ErrTicketVersionConflict`. Ninguna operación se repite sobre el estado nuevo. Verificar con tests de caso de uso nuevos (`pay_test.go`, `cancel_test.go`), con un repositorio falso programable y una pasarela falsa, sobre los escenarios de la spec:
  - "Jackpot adjudicado entre la lectura y el cobro" y "Cobro rechazado por una adjudicación": `ErrTicketVersionConflict`, sin segundo intento de escritura;
  - "Dos cobros concurrentes": el perdedor recibe `ErrTicketAlreadyPaid`;
  - "Dos anulaciones concurrentes": el perdedor recibe `ErrTicketAlreadyCancelled`;
  - "Anulación atrasada frente a la liquidación": `ErrTicketNotCancellable`.

## 4. Pago masivo sobre el item base

- [x] 4.1 En `PayAll.Execute` (`internal/tickets/usecase/pay_all.go:76-86`), releer cada candidato con `GetByID`, descartarlo como no encontrado si ya no es del club y pasar el tiquete releído a `payTicket`. Verificar con un test nuevo, `pay_all_test.go`, que cubra los escenarios del requisito "El pago masivo comprueba la versión del item base":
  - un listado atrasado sin jackpot acredita y guarda el jackpot releído;
  - un candidato ya `paid` no se escribe, no recibe crédito y figura entre los fallidos con `already_paid`;
  - un conflicto en un tiquete lo informa como fallido y los demás se pagan.

## 5. HTTP

- [x] 5.1 Mapear `ports.ErrTicketVersionConflict` a `409` con `"ticket changed since it was read"` en `internal/tickets/adapters/http/pay_ticket.go` y `cancel_ticket.go`, y agregar `version_conflict` a `failureReason` en `pay_all_tickets.go`. Verificar con tests de handler nuevos:
  - un conflicto responde `409` con ese mensaje;
  - ya pagado y ya anulado conservan su `409` actual;
  - un pago masivo con un tiquete en conflicto informa `version_conflict`.

## 6. Integración

- [x] 6.1 Ejecutar `go test ./...` y `go vet ./...` sin fallos, y comprobar que la API arranca con el grafo de fx completo (`go run ./cmd/api` con la configuración local).
- [ ] 6.2 Validar las expresiones contra DynamoDB real, porque el servidor de los tests acepta cualquiera. Con un test etiquetado `integration` contra la tabla de dev:
  - leer un tiquete, incrementar a mano su `version`, llamar a `Update` y comprobar `ErrTicketVersionConflict`;
  - con un tiquete sin el atributo, llamar a `Update` y comprobar éxito con `version = 1`;
  - comprobar que una anulación rechazada por versión no cambia `SALES#TIR#<tir>` ni `BETS#<tir>`.
- [ ] 6.3 En dev, con `settle-club-jackpots` desplegado (D11), verificar que la invariante se cumple de punta a punta:
  - tras un sorteo, los tiquetes liquidados por `update-tickets` y el adjudicado por `SettleJackpots` tienen `version` incrementada en 1 por cada escritura;
  - un tiquete `paid` o `cancelled` no cambia de `version` después de un sorteo;
  - un cobro de un tiquete leído antes de la adjudicación responde `409` y deja el `jackpotCents` intacto.

  Si `update-tickets` o `SettleJackpots` no incrementan, el change no se da por terminado y se informa al dueño de draw-engine.
- [ ] 6.4 En dev (prueba no determinista: repetirla varias veces), lanzar en paralelo dos cobros del mismo tiquete y, aparte, dos anulaciones de otro. Comprobar en cada par:
  - una respuesta es `200` y la otra `409`;
  - se emite un solo `ticket.paid` o `ticket.cancelled`;
  - `soldCents` restó el total una sola vez.

  Anotar también los movimientos en core por `reference`. Sin corregir la compensación, es **esperable** que el perdedor haya revertido el crédito del ganador (`design.md`, Risks). No es un fallo de este change: es el residual abierto y aceptado, sin change asociado.

## Workflow follow-up

- **Orden de despliegue por entorno** (`design.md`, Migration Plan):
  1. keno4min, con este change y `club-jackpot-sales-counter` en el mismo despliegue;
  2. `cronos_core`, con `consume-jackpot-awarded`;
  3. draw-engine, con `settle-club-jackpots`, que enciende la adjudicación.

  La compensación de saldo queda abierta y aceptada, sin change asociado, y no condiciona la adjudicación.
- Archivar el change una vez revisado e implementado.
