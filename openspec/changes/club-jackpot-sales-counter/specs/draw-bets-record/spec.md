# Spec Delta

## Purpose

Define el registro de apuestas por sorteo que keno4min publica en la tabla compartida para que draw-engine liquide el sorteo y el jackpot de cada club.

## ADDED Requirements

### Requirement: El registro de apuestas identifica el club
La venta SHALL escribir, junto con el tiquete, un registro `PK = BETS#<tir>` / `SK = <adminId>#<nodeId>#<ticketId>` con las apuestas codificadas en `b` y un `ttl` de 24 horas. El `adminId` MUST ser el primer segmento del SK. Referencia: `internal/tickets/adapters/dynamodb/bets_record.go:28-30`.

#### Scenario: Venta de un tiquete
- **WHEN** un club vende un tiquete en el sorteo `4321`
- **THEN** existe un registro con `PK = BETS#4321` y `SK = <adminId>#<nodeId del club>#<ticketId>`
- **AND** su contenido `b` y su `ttl` conservan el formato actual

#### Scenario: Orden de los registros de un administrador
- **WHEN** se consulta la partición de un sorteo con tiquetes de varios administradores y clubes
- **THEN** los registros de un mismo `adminId` quedan contiguos

### Requirement: La anulación elimina el registro de apuestas
La anulación de un tiquete SHALL eliminar, en la misma transacción que la anulación, el registro cuyo SK es `<adminId>#<nodeId>#<ticketId>`. Un pago MUST NOT eliminarlo. Referencia: `internal/tickets/adapters/dynamodb/repository.go:142-147`.

#### Scenario: Tiquete anulado
- **WHEN** se anula un tiquete pendiente del sorteo abierto
- **THEN** el registro de apuestas de ese tiquete deja de existir

#### Scenario: Tiquete pagado
- **WHEN** se paga un tiquete ganador
- **THEN** la transacción del pago no elimina el registro de apuestas
