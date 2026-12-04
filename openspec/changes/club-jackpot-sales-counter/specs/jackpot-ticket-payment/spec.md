# Spec Delta

## Purpose

Permite pagar en el club los tiquetes a los que draw-engine asigna un jackpot, hayan ganado o no un premio normal en el sorteo.

## ADDED Requirements

### Requirement: Un tiquete ganador con jackpot es pagable
Un tiquete SHALL ser pagable cuando está en estado `winning` y `prizeCents + jackpotCents` es mayor que cero. Ningún otro estado MUST ser pagable. draw-engine pone `status = winning` al asignar `jackpotCents`. Referencia: `internal/tickets/ticket.go:119-136`.

#### Scenario: Solo jackpot
- **WHEN** se paga un tiquete `winning` con `prizeCents = 0` y `jackpotCents = 100000`
- **THEN** el tiquete pasa a `paid`

#### Scenario: Premio normal sin jackpot
- **WHEN** se paga un tiquete `winning` con `prizeCents` mayor que cero y sin `jackpotCents`
- **THEN** el tiquete pasa a `paid`

#### Scenario: Ganador sin ningún monto
- **WHEN** se intenta pagar un tiquete `winning` con `prizeCents = 0` y `jackpotCents = 0`
- **THEN** el pago se rechaza porque el tiquete no tiene premio

#### Scenario: Estado distinto de winning
- **WHEN** se intenta pagar un tiquete `pending`, `lost` o `cancelled` con `jackpotCents` mayor que cero
- **THEN** el pago se rechaza

### Requirement: El pago acredita premio y jackpot
Al pagar un tiquete, el sistema SHALL acreditar al saldo del club `prizeCents + jackpotCents`. Si el crédito se aplicó pero el tiquete no se pudo guardar, la reversa MUST ser por ese mismo monto. Referencia: `internal/tickets/usecase/pay.go:47-77`.

#### Scenario: Premio y jackpot juntos
- **WHEN** se paga un tiquete con `prizeCents = 2000` y `jackpotCents = 100000`
- **THEN** el crédito al club es de 102000 centavos

#### Scenario: Pago masivo
- **WHEN** el pago de todos los ganadores incluye un tiquete que solo ganó el jackpot
- **THEN** ese tiquete se paga y se acredita su `jackpotCents`

#### Scenario: Fallo al guardar el pago
- **WHEN** el crédito se aplica y la escritura del tiquete falla
- **THEN** la reversa debita el mismo monto que se acreditó

### Requirement: keno4min conserva el jackpot asignado
Toda reescritura de un tiquete hecha por keno4min SHALL conservar el `jackpotCents` que leyó de `TICKET#<id>` / `META`. Un tiquete sin el atributo MUST tratarse como jackpot cero. keno4min MUST NOT asignar ni calcular `jackpotCents`. Este requisito no cubre una asignación posterior a la lectura, ni una que el listado atrasado del pago masivo todavía no refleje: eso lo cubre `ticket-write-concurrency` y, hasta que esté desplegado, no se deben adjudicar jackpots.

#### Scenario: Pago de un tiquete con jackpot
- **WHEN** se paga un tiquete con `jackpotCents = 100000`
- **THEN** el item guardado en estado `paid` mantiene `jackpotCents = 100000`

#### Scenario: Tiquete sin jackpot
- **WHEN** se lee un tiquete cuyo item no tiene `jackpotCents`
- **THEN** se trata como un tiquete sin jackpot

#### Scenario: Venta nueva
- **WHEN** se vende un tiquete, incluida la repetición de uno que ganó el jackpot
- **THEN** el tiquete nuevo no tiene jackpot asignado

### Requirement: El evento de pago separa premio y jackpot
`cronos.keno4min.ticket.paid` SHALL llevar `prizeCents`, con el premio normal, y `jackpotCents`, con el jackpot, como campos separados. MUST NOT sumarlos en un solo campo. El monto acreditado al club es la suma de ambos. Referencia: `internal/tickets/events/ticket_paid.go`, `internal/tickets/ticket.go:141-147`.

#### Scenario: Premio y jackpot
- **WHEN** se paga un tiquete con `prizeCents = 2000` y `jackpotCents = 100000`
- **THEN** el evento lleva `prizeCents = 2000` y `jackpotCents = 100000`

#### Scenario: Solo jackpot
- **WHEN** se paga un tiquete con `prizeCents = 0` y `jackpotCents = 100000`
- **THEN** el evento lleva `prizeCents = 0` y `jackpotCents = 100000`

#### Scenario: Sin jackpot
- **WHEN** se paga un tiquete sin jackpot
- **THEN** el evento lleva `jackpotCents = 0`

### Requirement: Las respuestas de tiquetes y pagos informan el jackpot
Las respuestas de detalle, consulta por cupón, listado, consulta múltiple y pago de un tiquete SHALL incluir `jackpotCents`, con `0` si no tiene. El pago masivo SHALL incluir `jackpotCents` en cada tiquete pagado y `totalJackpotCents` con la suma. `prizeCents` y `totalPrizeCents` MUST seguir siendo solo el premio normal. Referencia: `internal/tickets/adapters/http/`.

#### Scenario: Consulta de un tiquete con premio y jackpot
- **WHEN** se consulta por detalle, cupón, listado o consulta múltiple un tiquete con `prizeCents = 2000` y `jackpotCents = 100000`
- **THEN** la respuesta lleva `prizeCents = 2000` y `jackpotCents = 100000`

#### Scenario: Tiquete sin jackpot
- **WHEN** se consulta un tiquete sin jackpot
- **THEN** la respuesta lleva `jackpotCents = 0`

#### Scenario: Pago de un tiquete que solo ganó el jackpot
- **WHEN** se paga un tiquete con `prizeCents = 0` y `jackpotCents = 100000`
- **THEN** la respuesta lleva `prizeCents = 0` y `jackpotCents = 100000`

#### Scenario: Pago masivo
- **WHEN** el pago masivo paga un tiquete con `prizeCents = 2000` sin jackpot y otro con `prizeCents = 0` y `jackpotCents = 100000`
- **THEN** cada tiquete lleva su `prizeCents` y su `jackpotCents`
- **AND** `totalPrizeCents = 2000` y `totalJackpotCents = 100000`
