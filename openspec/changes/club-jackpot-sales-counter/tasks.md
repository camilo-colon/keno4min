# Tasks

Las rutas y líneas se refieren al código anterior a este change. El detalle de cada decisión está en `design.md`. Este change no crea `internal/jackpots` ni mensajería hacia draw-engine.

## 1. Renombre a JackpotConfig

- [ ] 1.1 Renombrar el struct `Jackpot` a `JackpotConfig` y el campo `Node.Jackpot` a `Node.JackpotConfig` en `internal/nodes/node.go` (incluido el parámetro de `nodes.New`); actualizar los usos en `internal/nodes/usecase/create.go`, `internal/nodes/subscribers/node_created_subscriber.go` e `internal/nodes/adapters/dynamodb/item.go`, y en este último (línea 24) cambiar el tag a `dynamodbav:"jackpotConfig,omitempty"`. La clave JSON `jackpot` de `internal/nodes/events/node_created.go` no cambia. Verificar con `go build ./...`.
- [ ] 1.2 Actualizar `internal/nodes/adapters/dynamodb/item_test.go`: atributo `jackpotConfig`, tipo nuevo, `contributionBps` de ejemplo en 10, un caso que compruebe que un item con solo `jackpot` decodifica sin configuración, y quitar la referencia del comentario a `docs/data-model/node-access-patterns.md`, que ya no existe. Verificar con `go test ./internal/nodes/...`.

## 2. Registro de apuestas con el club

- [ ] 2.1 Cambiar `betsRecordSK` en `internal/tickets/adapters/dynamodb/bets_record.go` (líneas 28-30) a `AdminID#NodeID#ID`. Verificar con la tarea 2.2.
- [ ] 2.2 Actualizar las aserciones del SK en `bets_record_test.go` (línea 33; el fixture necesita `NodeID`) y en `repository_test.go` (líneas 58 y 96). Verificar con `go test ./internal/tickets/adapters/dynamodb/...`.

## 3. Contador de ventas por club

- [ ] 3.1 Hacer que `adminOf` (`internal/tickets/usecase/create.go:78-90`) devuelva también el `contributionBps` del nodo (0 sin `JackpotConfig`) y pasarlo a `Save`, cambiando la firma en `internal/tickets/ports/repository.go`, en `internal/tickets/adapters/dynamodb/repository.go:75` y en la llamada de `repository_test.go:46`, sin lecturas nuevas. Verificar con `go vet ./...` (compila también los tests) y un test del caso de uso: club con y sin configuración, una sola llamada a `FindById`. Cubrir además que repetir un tiquete pasa por la misma venta y suma al contador.
- [ ] 3.2 Agregar a la transacción de `Save` (`internal/tickets/adapters/dynamodb/repository.go:75-126`) el `Update` sobre `SALES#TIR#<tir>` / `NODE#<club>` con `ADD soldCents` y `SET contributionBps, #ttl` (usar el alias). Ampliar `capturedWrite` en `repository_test.go` con `Update` y verificar clave, expresión, nombres, valores y que la venta envía 5 operaciones. Cubrir que una transacción rechazada se propaga como error de `Save` (el servidor de prueba debe poder rechazarla).
- [ ] 3.3 Agregar a `Update` (`repository.go:128-160`), solo en la anulación, el `ADD soldCents` negativo con `SET #ttl`. Verificar en `repository_test.go` que la anulación envía 4 operaciones con el total negado y `ttl`, y que el pago no toca `SALES#`.

## 4. Tiquete con jackpot pagable

- [ ] 4.1 Añadir `JackpotCents int64` a `Ticket` en `internal/tickets/ticket.go`, cambiar el guard de `Pay` (líneas 133-136) a `PrizeCents + JackpotCents <= 0` y actualizar los comentarios de las líneas 118 y 133. Verificar con tests de dominio: solo jackpot, solo premio, ambos en cero y estados distintos de `winning`.
- [ ] 4.2 Mapear `jackpotCents` en `ticketItem`, `toItem` y `fromItem` (`internal/tickets/adapters/dynamodb/item.go`) en las dos direcciones. Verificar en `item_test.go` el viaje de ida y vuelta y un item sin el atributo. Cubrir que una venta nueva, incluida una repetición, queda sin jackpot.
- [ ] 4.3 Acreditar `PrizeCents + JackpotCents` en `paymentCredit` (`internal/tickets/usecase/pay.go:62-70`). Verificar con tests de `Pay` y `PayAll`: monto del crédito, ganador de solo jackpot y reversa por el mismo monto cuando falla `Update`.
- [ ] 4.4 Añadir `JackpotCents int64` (`json:"jackpotCents"`) a `internal/tickets/events/ticket_paid.go`, actualizar su comentario y llenarlo en `Pay` (`internal/tickets/ticket.go:141-147`) dejando `PrizeCents` con el premio normal. Verificar con un test de dominio: premio y jackpot, solo jackpot y sin jackpot, con ambos campos separados en el JSON.

## 5. Jackpot en las respuestas HTTP

- [ ] 5.1 Agregar `jackpotCents` (sin `omitempty`) a las respuestas de `internal/tickets/adapters/http/get_ticket.go` (`getTicketResponse`, que también usa el cupón), `list_tickets.go` y `lookup_tickets.go`. Verificar con tests de handler (nuevos, salvo el existente `get_ticket_by_coupon_test.go`): con jackpot, sin jackpot (`0`) y `prizeCents` sin cambios.
- [ ] 5.2 Agregar `JackpotCents` a `PayResult` (`internal/tickets/usecase/pay.go:31` y `:59`) y a `PaidTicket`, más un método `TotalJackpotCents()` (`internal/tickets/usecase/pay_all.go`); exponer `jackpotCents` en `pay_ticket.go` y `pay_all_tickets.go`, y `totalJackpotCents` en este último. Verificar con tests nuevos de caso de uso y handler: solo jackpot, premio y jackpot, y totales separados en el pago masivo.

## 6. Acumulado en el runtime

- [ ] 6.1 Exponer en `internal/nodes/ports/repository.go` y en `internal/nodes/adapters/dynamodb` la lectura de `accumulatedCents` de `NODE#<club>` / `SK = JACKPOT`, proyectando solo ese atributo (así `targetCents` no entra en el proceso ni puede llegar a logs) y distinguiendo un item ausente de un acumulado 0. Verificar con tests del adaptador: clave pedida, proyección, item presente, ausente y error.
- [ ] 6.2 Reemplazar `Jp1: 10000_00` (`internal/draws/usecase/get_runtime.go:65`): `Execute` recibe el club; `Jp1` es el acumulado y, solo si el item no existe, el `JackpotConfig.SeedCents` del nodo obtenido con `FindById` (0 sin nodo o sin configuración). El handler (`internal/draws/adapters/http/get_runtime.go`) toma `NodeID` de `auth.FromContext`. Verificar con tests de caso de uso y handler: `jp1` por club, acumulado presente sin leer el nodo, item ausente con y sin configuración, error en cada lectura, mismas claves JSON, 401 sin identidad y ausencia de `targetCents`.

## 7. Integración

- [ ] 7.1 Ejecutar `go test ./...` y `go vet ./...` sin fallos, y comprobar que la API arranca con el grafo de fx completo (`go run ./cmd/api` con la configuración local).
- [ ] 7.2 En dev, tras corregir a mano los 2 clubes (`jackpotConfig`, `contributionBps = 10`), vender, anular y pagar tiquetes y comprobar en la tabla el SK de `BETS#<tir>`, el item `SALES#TIR#<tir>` con `ttl` y el `jp1` del runtime: la semilla mientras no exista el item `JACKPOT` y el acumulado al escribirlo a mano (con `accumulatedCents` y `targetCents`, y borrarlo al terminar). Comprobar además la anulación sin contador previo. Comprobar también que un item `NODE#<club>` / `JACKPOT` puesto a mano no cambia tras vender, anular y pagar; la repetición del evento de nodo queda cubierta porque `Save` de nodos solo crea. Las expresiones solo se validan contra DynamoDB real: el servidor de los tests acepta cualquiera.
- [ ] 7.3 En dev, pagar dos tiquetes ya liquidados con `jackpotCents` escrito a mano: un ganador con premio mayor que cero (**premio más jackpot**) y un perdedor al que se le escribe además `status = winning`, con `prizeCents = 0` (**solo jackpot**). Verificar en los dos: el crédito al club es `prizeCents + jackpotCents`, el item queda `paid` y conserva `jackpotCents`, y la respuesta HTTP y `cronos.keno4min.ticket.paid` llevan ambos campos separados. **Secuencia:** ejecutar después de desplegar en `cronos_core` su change `consume-jackpot-awarded`; antes, el `ticket.paid` de solo jackpot termina en la cola de errores de core. Escribir el campo a mano no emite `jackpot.awarded`: core registrará los pagos sin el monto del jackpot y, en el de solo jackpot, una anomalía. La proyección completa en core se verifica con una adjudicación real (tarea 5.3 de ese change).

## Workflow follow-up

- **Antes de adjudicar jackpots** (las tres, desplegadas; ver Migration Plan de `design.md`):
  - `ticket-write-concurrency` en keno4min: bloqueo optimista del tiquete, coordinado con draw-engine. La compensación de saldo queda abierta y aceptada, sin change asociado, y no es condición.
  - `cronos_core`: change `consume-jackpot-awarded` (redactado, sin implementar). Consume `cronos.keno4min.jackpot.awarded`, guarda el jackpot separado del premio, deriva el estado en cualquier orden y deja de exigir `Winning` para registrar un pago. Requisito también de la tarea 7.3.
  - Change en el cajero: mostrar y entregar `jackpotCents`.
- Revisar en draw-engine su change `settle-club-jackpots`, que da por hecho el bloqueo optimista (lo implementa `ticket-write-concurrency`) y debe definir cómo mantiene apagada la adjudicación.
- Decidido: este change puede ir a producción sin corregir la compensación de saldo; el dueño acepta el riesgo (`design.md`, Open Questions).
- Change aparte: migrar `Update` de un `Put` del item completo a un `UpdateItem` con `SET` de solo los campos que cada caso de uso cambia.
- Desplegar keno4min **antes** que draw-engine.
- Confirmar con `cronos_core` que los clubes nuevos llegan con `contributionBps = 10`.
- Archivar el change una vez revisado.
