# Spec Delta

## Purpose

Muestra al cajero el acumulado vigente del jackpot de su club a través del runtime de sorteos, sin revelar el objetivo secreto.

## ADDED Requirements

### Requirement: jp1 es el acumulado del club autenticado
`GET /keno4min/draws/runtime` SHALL devolver en `jp1`, en centavos, el `accumulatedCents` del item `PK = NODE#<club>` / `SK = JACKPOT` del club de la identidad autenticada. Mientras ese item no exista, `jp1` MUST ser el `seedCents` de `jackpotConfig` en `PK = NODE#<club>` / `SK = META`, o `0` si el club no tiene configuración. Mostrar la semilla MUST NOT crear el item. Referencia: `internal/draws/usecase/get_runtime.go:65`.

#### Scenario: Club con acumulado
- **WHEN** un cajero cuyo club tiene `accumulatedCents = 10250000` consulta el runtime
- **THEN** la respuesta trae `jp1 = 10250000`

#### Scenario: Dos clubes distintos
- **WHEN** cajeros de dos clubes con acumulados distintos consultan el runtime
- **THEN** cada uno recibe el acumulado de su propio club

#### Scenario: Club con configuración y sin item de jackpot
- **WHEN** un cajero de un club con `seedCents = 1000000`, que todavía no tiene item `JACKPOT`, consulta el runtime
- **THEN** la respuesta es exitosa con `jp1 = 1000000`
- **AND** el item `JACKPOT` sigue sin existir

#### Scenario: Club sin configuración ni item de jackpot
- **WHEN** un cajero de un club sin `jackpotConfig` y sin item `JACKPOT` consulta el runtime
- **THEN** la respuesta es exitosa con `jp1 = 0`

#### Scenario: Fallo al leer el acumulado
- **WHEN** falla la lectura del item `JACKPOT`, o la de la configuración cuando se necesita
- **THEN** la consulta responde con error interno y no inventa un valor

### Requirement: El contrato del cajero se conserva
La respuesta del runtime SHALL mantener los nombres y tipos JSON actuales, incluidos `t2`, `idv`, `time_betoff` y el entero `jp1`. Este change MUST NOT agregar ni renombrar campos de esa respuesta.

#### Scenario: Forma de la respuesta
- **WHEN** un cajero consulta el runtime después del change
- **THEN** recibe las mismas claves JSON que antes, con `jp1` como número entero

### Requirement: El objetivo secreto no se expone
El sistema MUST NOT incluir `targetCents` en ninguna respuesta, evento o log.

#### Scenario: Item con objetivo
- **WHEN** el item `JACKPOT` del club contiene `targetCents` y el cajero consulta el runtime
- **THEN** la respuesta no contiene el objetivo bajo ningún nombre
