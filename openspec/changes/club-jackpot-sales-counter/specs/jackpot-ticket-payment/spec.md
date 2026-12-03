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
Toda reescritura de un tiquete hecha por keno4min SHALL conservar el `jackpotCents` que leyó de `TICKET#<id>` / `META`. Un tiquete sin el atributo MUST tratarse como jackpot cero. keno4min MUST NOT asignar ni calcular `jackpotCents`.

#### Scenario: Pago de un tiquete con jackpot
- **WHEN** se paga un tiquete con `jackpotCents = 100000`
- **THEN** el item guardado en estado `paid` mantiene `jackpotCents = 100000`

#### Scenario: Tiquete sin jackpot
- **WHEN** se lee un tiquete cuyo item no tiene `jackpotCents`
- **THEN** se trata como un tiquete sin jackpot

#### Scenario: Venta nueva
- **WHEN** se vende un tiquete, incluida la repetición de uno que ganó el jackpot
- **THEN** el tiquete nuevo no tiene jackpot asignado
