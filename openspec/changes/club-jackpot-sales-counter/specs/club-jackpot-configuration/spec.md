# Spec Delta

## Purpose

Define cómo guarda keno4min la configuración del jackpot de cada club y la mantiene separada del estado del jackpot, que pertenece a draw-engine.

## ADDED Requirements

### Requirement: La configuración del jackpot se guarda como jackpotConfig
El sistema SHALL guardar la configuración (`seedCents`, `minCents`, `maxCents`, `contributionBps` en puntos base) en el atributo `jackpotConfig` de `PK = NODE#<club>` / `SK = META`. Un nodo sin configuración MUST NOT tener el atributo. Referencia: `internal/nodes/node.go`, `internal/nodes/adapters/dynamodb/item.go:24`.

#### Scenario: Creación de un club con jackpot
- **WHEN** llega `cronos.core.node.created` de un club con el objeto `jackpot`
- **THEN** el item `NODE#<club>` / `META` guarda sus cuatro valores en `jackpotConfig`
- **AND** no escribe ningún atributo llamado `jackpot`

#### Scenario: Nodo sin jackpot
- **WHEN** se crea un nodo cuyo evento no trae `jackpot` o lo trae en `null`
- **THEN** el item `NODE#<club>` / `META` no tiene el atributo `jackpotConfig`

#### Scenario: Item con el atributo anterior
- **WHEN** se lee un item `NODE#<club>` / `META` que solo tiene el atributo `jackpot`
- **THEN** el nodo se considera sin configuración de jackpot

### Requirement: El estado del jackpot vive fuera del item del nodo
El estado (`accumulatedCents`, `targetCents`) SHALL residir en `PK = NODE#<club>` / `SK = JACKPOT`, en la misma partición que la configuración. keno4min MUST NOT escribir ni borrar ese item, ni copiar el estado al item `NODE#<club>` / `META`. Referencia: `internal/nodes/adapters/dynamodb/repository.go:60-76`.

#### Scenario: Replicación repetida del nodo
- **WHEN** `cronos.core.node.created` se procesa otra vez para un club que ya tiene un item `NODE#<club>` / `JACKPOT`
- **THEN** el item `NODE#<club>` / `JACKPOT` conserva `accumulatedCents` y `targetCents` sin cambios

#### Scenario: Ventas, anulaciones y pagos
- **WHEN** keno4min vende, anula o paga un tiquete
- **THEN** la operación no modifica ningún item `NODE#<club>` / `JACKPOT`
