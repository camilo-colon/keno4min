# Tasks

Las rutas y líneas se refieren al código anterior a este change. El detalle de cada decisión está en `design.md`. Este change no crea `internal/jackpots` ni mensajería hacia draw-engine.

## 1. Renombre a JackpotConfig

- [ ] 1.1 Renombrar el struct `Jackpot` a `JackpotConfig` y el campo `Node.Jackpot` a `Node.JackpotConfig` en `internal/nodes/node.go` (incluido el parámetro de `nodes.New`); actualizar los usos en `internal/nodes/usecase/create.go`, `internal/nodes/subscribers/node_created_subscriber.go` e `internal/nodes/adapters/dynamodb/item.go`, y en este último (línea 24) cambiar el tag a `dynamodbav:"jackpotConfig,omitempty"`. La clave JSON `jackpot` de `internal/nodes/events/node_created.go` no cambia. Verificar con `go build ./...`.
- [ ] 1.2 Actualizar `internal/nodes/adapters/dynamodb/item_test.go`: atributo `jackpotConfig`, tipo nuevo, `contributionBps` de ejemplo en 10, un caso que compruebe que un item con solo `jackpot` decodifica sin configuración, y quitar la referencia del comentario a `docs/data-model/node-access-patterns.md`, que ya no existe. Verificar con `go test ./internal/nodes/...`.

## 2. Registro de apuestas con el club

- [ ] 2.1 Cambiar `betsRecordSK` en `internal/tickets/adapters/dynamodb/bets_record.go` (líneas 28-30) a `AdminID#NodeID#ID`. Verificar con la tarea 2.2.
- [ ] 2.2 Actualizar las aserciones del SK en `bets_record_test.go` (línea 33; el fixture necesita `NodeID`) y en `repository_test.go` (líneas 58 y 96). Verificar con `go test ./internal/tickets/adapters/dynamodb/...`.

## 3. Contador de ventas por club

- [ ] 3.1 Obtener la decisión de Q2 (idempotencia de la anulación) y registrarla en `design.md` y, si cambia el comportamiento, en la spec `club-sales-counter`. Verificar que Q2 ya no figure como abierta.
- [ ] 3.2 Hacer que `adminOf` (`internal/tickets/usecase/create.go:78-90`) devuelva también el `contributionBps` del nodo (0 sin `JackpotConfig`) y pasarlo a `Save`, cambiando la firma en `internal/tickets/ports/repository.go`, en `internal/tickets/adapters/dynamodb/repository.go:75` y en la llamada de `repository_test.go:46`, sin lecturas nuevas. Verificar con `go vet ./...` (compila también los tests) y un test del caso de uso: club con y sin configuración, una sola llamada a `FindById`.
- [ ] 3.3 Agregar a la transacción de `Save` (`internal/tickets/adapters/dynamodb/repository.go:75-126`) el `Update` sobre `SALES#TIR#<tir>` / `NODE#<club>` con `ADD soldCents` y `SET contributionBps`. Ampliar `capturedWrite` en `repository_test.go` con `Update` y verificar clave, expresión, valores y que la venta envía 5 operaciones.
- [ ] 3.4 Agregar a `Update` (`repository.go:128-160`), solo en la anulación y aplicando la decisión de 3.1, el `ADD soldCents` negativo. Verificar en `repository_test.go` que la anulación envía 4 operaciones con el total negado y que el pago no toca `SALES#`.

## 4. Tiquete con jackpot pagable

- [ ] 4.1 Obtener la decisión de Q3 (orden entre pago y `SettleJackpots`) junto con draw-engine y registrarla en `design.md` y, si cambia el comportamiento, en la spec `jackpot-ticket-payment`. Verificar que Q3 ya no figure como abierta.
- [ ] 4.2 Añadir `JackpotCents int64` a `Ticket` en `internal/tickets/ticket.go`, cambiar el guard de `Pay` (líneas 133-136) a `PrizeCents + JackpotCents <= 0` y actualizar los comentarios de las líneas 118 y 133. Verificar con tests de dominio: solo jackpot, solo premio, ambos en cero y estados distintos de `winning`.
- [ ] 4.3 Llevar `jackpotCents` en `ticketItem`, `toItem` y `fromItem` (`internal/tickets/adapters/dynamodb/item.go`), aplicando la decisión de 4.1 en `Update`. Verificar en `item_test.go` el viaje de ida y vuelta y un item sin el atributo.
- [ ] 4.4 Acreditar `PrizeCents + JackpotCents` en `paymentCredit` (`internal/tickets/usecase/pay.go:62-70`). Verificar con tests de `Pay` y `PayAll`: monto del crédito, ganador de solo jackpot y reversa por el mismo monto cuando falla `Update`.

## 5. Acumulado en el runtime

- [ ] 5.1 Exponer en `internal/nodes/ports/repository.go` y en `internal/nodes/adapters/dynamodb` la lectura de `accumulatedCents` de `NODE#<club>` / `SK = JACKPOT`, proyectando solo ese atributo (así `targetCents` no entra en el proceso ni puede llegar a logs) y devolviendo 0 si el item no existe. Verificar con tests del adaptador: clave pedida, proyección, item presente, ausente y error.
- [ ] 5.2 Reemplazar `Jp1: 10000_00` (`internal/draws/usecase/get_runtime.go:65`): `Execute` recibe el club, `Jp1` es el acumulado y el handler (`internal/draws/adapters/http/get_runtime.go`) toma `NodeID` de `auth.FromContext`. Verificar con tests del handler: `jp1` por club, mismas claves JSON, 401 sin identidad, error de lectura y ausencia de `targetCents`.

## 6. Integración

- [ ] 6.1 Ejecutar `go test ./...` y `go vet ./...` sin fallos, y comprobar que la API arranca con el grafo de fx completo (`go run ./cmd/api` con la configuración local).
- [ ] 6.2 En dev, tras corregir a mano los 2 clubes (`jackpotConfig`, `contributionBps = 10`), vender y anular un tiquete y comprobar en la tabla el SK de `BETS#<tir>`, el item `SALES#TIR#<tir>` y el `jp1` del runtime.

## Workflow follow-up

- Plantear Q1 (`TicketPaid` y respuestas HTTP) a producto y `cronos_core` antes de habilitar pagos con jackpot. No se resuelve en este change; si cambia contratos, va en un change propio.
- Coordinar el despliegue con draw-engine según el Migration Plan de `design.md`.
- Confirmar con `cronos_core` que los clubes nuevos llegan con `contributionBps = 10`.
- Archivar el change una vez revisado.
