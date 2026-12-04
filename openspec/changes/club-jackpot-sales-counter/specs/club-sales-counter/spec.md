# Spec Delta

## Purpose

Mantiene, por sorteo y por club, el total vendido no anulado y la tasa de contribución que draw-engine usa como base del aporte al jackpot.

## ADDED Requirements

### Requirement: La venta suma al contador del club
La venta SHALL sumar de forma atómica el total del tiquete a `soldCents` en `PK = SALES#TIR#<tir>` / `SK = NODE#<club>` y fijar `contributionBps`, en la misma transacción que guarda el tiquete, el cupón, el registro de apuestas y el evento. Referencia: `internal/tickets/adapters/dynamodb/repository.go:75-126`.

#### Scenario: Primera venta del club en el sorteo
- **WHEN** un club con `contributionBps = 10` vende un tiquete de 500 centavos en el sorteo `4321` y no existe su contador
- **THEN** queda `SALES#TIR#4321` / `NODE#<club>` con `soldCents = 500` y `contributionBps = 10`

#### Scenario: Venta posterior en el mismo sorteo
- **WHEN** el mismo club vende otro tiquete de 300 centavos en ese sorteo
- **THEN** `soldCents` pasa a 800

#### Scenario: Transacción de venta rechazada
- **WHEN** la transacción de la venta falla
- **THEN** ni el tiquete ni el contador quedan modificados

### Requirement: La contribución sale de la configuración del club
El `contributionBps` del contador SHALL ser el de la configuración del club que vende, obtenido de la misma lectura del nodo que la venta ya hace para resolver el administrador, sin lecturas adicionales. Si el club no tiene configuración, MUST ser `0`. Referencia: `internal/tickets/usecase/create.go:78-90`.

#### Scenario: Club con configuración
- **WHEN** un club con configuración vende un tiquete
- **THEN** el contador recibe su `contributionBps`
- **AND** la venta lee el nodo una sola vez

#### Scenario: Club sin configuración
- **WHEN** un nodo sin `jackpotConfig` vende un tiquete
- **THEN** la venta se completa y el contador suma el total con `contributionBps = 0`

### Requirement: La anulación resta del contador
La anulación de un tiquete SHALL sumar el total negativo del tiquete a `soldCents` del contador de su sorteo y su club, en la misma transacción que la anulación. MUST NOT descontar nada del acumulado del jackpot. Un `soldCents` negativo es una condición conocida, no un error. Evitar que dos anulaciones concurrentes resten dos veces lo cubre `ticket-write-concurrency`. Referencia: `internal/tickets/adapters/dynamodb/repository.go:128-160`.

#### Scenario: Anulación de un tiquete
- **WHEN** se anula un tiquete de 300 centavos de un club cuyo `soldCents` es 800
- **THEN** `soldCents` pasa a 500

#### Scenario: Pago de un tiquete
- **WHEN** se paga un tiquete ganador
- **THEN** ningún contador de ventas cambia

#### Scenario: Anulación sin suma previa
- **WHEN** se anula un tiquete de 300 centavos vendido antes de que existiera el contador, y el contador de su sorteo y club no existe
- **THEN** la anulación se completa y `soldCents` queda en -300

### Requirement: El contador caduca a las 24 horas
Toda escritura del contador, en venta y en anulación, SHALL fijar `ttl` en la creación del tiquete más 24 horas, como red de seguridad para contadores que nadie borre.

#### Scenario: Venta
- **WHEN** se vende un tiquete
- **THEN** el contador queda con `ttl` 24 horas después de la creación del tiquete

#### Scenario: Contador creado por una anulación
- **WHEN** una anulación escribe un contador que no existía
- **THEN** el item creado también tiene `ttl`

### Requirement: El contador es la única base de aporte que publica keno4min
La base del aporte SHALL ser lo vendido no anulado, sin descontar premios. keno4min MUST NOT calcular el aporte, incrementar el acumulado ni borrar el contador: eso corresponde a draw-engine después del cierre de apuestas.

#### Scenario: Sorteo con premios mayores que lo vendido
- **WHEN** los premios de un club en un sorteo superan sus ventas
- **THEN** `soldCents` sigue siendo el total vendido no anulado

#### Scenario: Repetición de un tiquete
- **WHEN** un tiquete se repite en el sorteo actual
- **THEN** la nueva venta suma su total al contador de ese sorteo como cualquier venta
