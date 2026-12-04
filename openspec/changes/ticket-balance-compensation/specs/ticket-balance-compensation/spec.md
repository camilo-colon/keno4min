# Spec Delta

## Purpose

Define cómo mueven saldo en `cronos_core` el cobro y la anulación de un tiquete, para que el club reciba exactamente un crédito neto por cada tiquete que keno4min deja pagado o anulado, también ante fallos, reintentos y operaciones concurrentes. Se apoya en la versión del tiquete que define `ticket-write-concurrency`.

## ADDED Requirements

### Requirement: Las claves de idempotencia dependen de la versión leída
El crédito del cobro y el de la anulación, y la reversa de cada uno, SHALL usar una clave de idempotencia derivada del tiquete, de la operación y de la `version` leída. La misma operación sobre la misma versión MUST usar la misma clave, y sobre otra versión MUST usar otra. El monto de cada movimiento es el que define `club-jackpot-sales-counter`.

#### Scenario: Reintento sobre la misma versión
- **GIVEN** un cobro que acreditó el premio y no pudo guardar el tiquete, que sigue con la misma versión
- **WHEN** el cajero reintenta el cobro
- **THEN** el crédito se repite con la misma clave y core no mueve saldo otra vez
- **AND** al guardarse el tiquete el club tiene un solo crédito

#### Scenario: Monto distinto después de una adjudicación
- **GIVEN** un cobro rechazado por versión porque se adjudicó un jackpot después de la lectura
- **WHEN** el cajero cobra de nuevo, ahora con `prizeCents + jackpotCents`
- **THEN** el crédito usa una clave nueva y core lo acepta sin responder que la clave ya se usó con otro monto

#### Scenario: Dos operaciones sobre la misma versión
- **WHEN** dos cobros concurrentes leen la misma versión y acreditan
- **THEN** ambos usan la misma clave y el club recibe un solo crédito

### Requirement: La reversa solo se aplica si la versión avanzó sin consumir el crédito
Si la escritura del tiquete falla después del crédito, keno4min SHALL releerlo con lectura consistente. Si quedó en la versión leída más uno y en el estado destino (`paid` en el cobro, `cancelled` en la anulación), MUST NOT revertir. Si la versión es otra, MUST revertir con su clave. Si la relectura falla, MUST NOT revertir. Esto precisa cuándo aplica la reversa de "El pago acredita premio y jackpot".

#### Scenario: Otra operación consumió el crédito
- **GIVEN** dos cobros concurrentes que leyeron `version = 1` y acreditaron con la misma clave
- **WHEN** el segundo es rechazado y la relectura muestra el tiquete `paid` con `version = 2`
- **THEN** el segundo cobro no revierte y responde `409` como tiquete ya pagado
- **AND** el club conserva un crédito

#### Scenario: La versión avanzó por otro escritor
- **GIVEN** un cobro que leyó `version = 1` y acreditó el premio
- **WHEN** la escritura se rechaza y la relectura muestra el tiquete `winning` con `version = 2` y un jackpot adjudicado
- **THEN** el cobro revierte el crédito por el mismo monto, con la clave de reversa de la versión 1
- **AND** responde `409` como conflicto de versión

#### Scenario: Pagado más tarde sobre otra versión
- **WHEN** la relectura muestra el tiquete `paid`, pero con una versión distinta de la leída más uno
- **THEN** el crédito de la versión leída se revierte, porque el pago que quedó guardado usó otra clave

#### Scenario: Dos operaciones rechazadas por el mismo cambio
- **WHEN** dos cobros que leyeron la misma versión son rechazados por la misma adjudicación
- **THEN** ambos revierten con la misma clave y el club recibe una sola reversa

#### Scenario: Anulación atrasada
- **GIVEN** una anulación que leyó el tiquete `pending` y acreditó su total
- **WHEN** la escritura se rechaza porque la liquidación ya cambió la versión
- **THEN** la anulación revierte el reembolso y responde `409` como tiquete que ya no se puede anular

#### Scenario: Fallo al releer
- **WHEN** la escritura falla y la relectura del tiquete también falla
- **THEN** keno4min no revierte y responde con error

### Requirement: La escritura se reintenta mientras la versión no cambie
Si la escritura falla y la relectura muestra la versión leída, keno4min SHALL conservar el crédito y reintentar la escritura un número acotado de veces dentro de la misma petición. Si la versión cambia durante los reintentos, MUST aplicar la regla de reversa. Agotados los reintentos, MUST revertir solo después de asegurar que ninguna escritura basada en la versión leída pueda ya confirmarse; si no puede asegurarlo, MUST responder con error sin revertir.

#### Scenario: Contención en el contador de ventas
- **GIVEN** una anulación cuya transacción se cancela porque otra transacción del mismo club escribe a la vez su contador de ventas
- **WHEN** la relectura muestra el tiquete `pending` con la versión leída
- **THEN** la anulación reintenta la escritura sin revertir
- **AND** si el reintento se guarda, responde éxito con un solo reembolso

#### Scenario: Reintentos agotados
- **GIVEN** una anulación que leyó `version = 4` y cuyas escrituras fallan todas sin que la versión cambie
- **WHEN** se agotan los reintentos
- **THEN** el tiquete sigue `pending`, sin evento de anulación, y ninguna escritura basada en la versión 4 puede ya confirmarse
- **AND** el reembolso se revierte con la clave de reversa de la versión 4 y la operación responde con error
- **AND** un nuevo intento del cajero reembolsa con una clave distinta de la de la versión 4

#### Scenario: Reintentos agotados sin poder asegurar la versión
- **WHEN** se agotan los reintentos y keno4min no logra asegurar que la versión leída ya no admita escrituras, ni la relectura muestra que otra escritura la cambió
- **THEN** la operación responde con error sin revertir
- **AND** un nuevo intento del cajero sobre esa misma versión repite el crédito sin mover saldo y guarda el tiquete

#### Scenario: Adjudicación en curso durante los reintentos
- **GIVEN** un cobro cuya escritura se cancela por una transacción en curso de `SettleJackpots` sobre el mismo tiquete
- **WHEN** la adjudicación se confirma y el siguiente reintento se rechaza por versión
- **THEN** el cobro revierte su crédito y responde `409` como conflicto de versión

#### Scenario: El crédito no obtiene respuesta
- **WHEN** core no responde al crédito y keno4min no sabe si se aplicó
- **THEN** la operación responde con error sin revertir ni escribir el tiquete
- **AND** un nuevo intento sobre la misma versión no acredita dos veces

### Requirement: Una escritura propia confirmada se informa como éxito
Si la escritura falló sin respuesta pero la relectura muestra el tiquete en la versión leída más uno, en el estado destino y con el mismo autor y la misma hora de la operación que puso esta petición, keno4min SHALL tratarla como propia: MUST NOT revertir y MUST responder éxito.

#### Scenario: Escritura propia con respuesta perdida
- **GIVEN** un cobro cuya escritura se confirmó en la tabla, pero cuya respuesta no llegó a keno4min
- **WHEN** la relectura muestra el tiquete `paid` con la versión leída más uno y el mismo autor y la misma hora de pago que puso ese cobro
- **THEN** el cobro no revierte y responde éxito

### Requirement: Una reversa que no se aplica queda registrada
La reversa SHALL ejecutarse aunque el cliente HTTP se haya desconectado, y MUST reintentarse con su misma clave un número acotado de veces dentro de la petición. Si no se aplica, por indisponibilidad de core o por saldo insuficiente del club, keno4min MUST registrar en nivel error el tiquete, la versión, la clave y el monto, y responder con error. Ninguna operación posterior la reintenta.

#### Scenario: Core rechaza la reversa por saldo insuficiente
- **WHEN** la reversa de un crédito huérfano se rechaza porque el club ya gastó ese saldo
- **THEN** la operación responde con error y queda un registro con el tiquete, la versión, la clave y el monto para conciliar

#### Scenario: El cajero cierra la conexión durante los reintentos
- **WHEN** el cliente HTTP se desconecta mientras keno4min relee, reintenta o revierte
- **THEN** keno4min completa la relectura, los reintentos y la reversa que correspondan
