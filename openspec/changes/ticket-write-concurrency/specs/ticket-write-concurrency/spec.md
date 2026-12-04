# Spec Delta

## Purpose

Impide que keno4min, al reescribir un tiquete que también escribe draw-engine, pise cambios hechos después de haberlo leído. Es la contraparte en keno4min de la spec `ticket-write-concurrency` del change `settle-club-jackpots` de draw-engine, y el bloqueo solo es efectivo si todos los escritores del tiquete participan.

## ADDED Requirements

### Requirement: El tiquete lleva su versión
El item `TICKET#<id>` / `META` SHALL tener un atributo numérico `version`. La venta MUST crearlo en `0`. Un item sin el atributo MUST tratarse como versión `0` y seguir siendo pagable y anulable según su estado. Toda lectura del tiquete que pueda terminar en una reescritura MUST conservar la versión leída.

#### Scenario: Venta nueva
- **WHEN** se vende un tiquete, incluida la repetición de uno anterior
- **THEN** su item queda con `version = 0`

#### Scenario: Tiquete sin versión
- **GIVEN** un tiquete `winning` cuyo item no tiene `version` y que nadie modifica después de leerlo
- **WHEN** se paga
- **THEN** el pago se guarda y el item queda con `version = 1`

#### Scenario: Ida y vuelta de la versión
- **WHEN** keno4min lee un item con `version = 3` y lo reescribe
- **THEN** la escritura exige `version = 3` y guarda `version = 4`

### Requirement: Una reescritura exige la versión leída
Toda reescritura de `TICKET#<id>` / `META` hecha por keno4min (cobro, anulación y pago masivo) SHALL aplicarse solo si la `version` almacenada sigue siendo la leída (ausente cuenta como `0`), y MUST dejarla en la leída más uno. Si no coincide, la transacción completa MUST rechazarse y ninguno de sus items, incluidos el outbox, el registro de apuestas y el contador de ventas, MUST cambiar.

#### Scenario: Jackpot adjudicado entre la lectura y el cobro
- **GIVEN** el cajero abre un tiquete `winning` con `prizeCents = 500`, sin `jackpotCents` y con `version = 1`
- **AND** `SettleJackpots` le adjudica `jackpotCents = 100000`, deja `version = 2` y reinicia el acumulado del club a la semilla
- **WHEN** el cajero cobra con el tiquete leído antes de la adjudicación
- **THEN** la escritura se rechaza y el cobro no se informa como exitoso
- **AND** el item conserva `status = winning`, `prizeCents = 500`, `jackpotCents = 100000` y `version = 2`

#### Scenario: Anulación atrasada frente a la liquidación
- **GIVEN** una anulación que leyó el tiquete `pending` con `version = 0`
- **WHEN** `update-tickets` lo liquida, dejando `version = 1`, y después la anulación intenta guardar
- **THEN** la escritura de la anulación se rechaza y la liquidación se conserva
- **AND** el contador de ventas del club y el registro de apuestas del tiquete no cambian

#### Scenario: Reescritura sin cambios ajenos
- **WHEN** se paga o anula un tiquete que nadie modificó desde su lectura
- **THEN** el item queda guardado con `version` incrementada en 1

### Requirement: Solo una de dos operaciones concurrentes tiene éxito
Cuando dos operaciones de keno4min leen la misma versión de un tiquete, a lo sumo una SHALL guardarse y responder éxito. La otra MUST responder `409`: como tiquete ya pagado o ya anulado si el tiquete quedó en ese estado, y como conflicto de versión en otro caso. Ninguna operación MUST repetirse automáticamente sobre el estado nuevo.

#### Scenario: Dos cobros concurrentes
- **WHEN** dos cajeros cobran a la vez el mismo tiquete `winning`, leído con la misma versión
- **THEN** un cobro responde éxito y el otro responde `409` como tiquete ya pagado
- **AND** se emite un solo `cronos.keno4min.ticket.paid`

#### Scenario: Dos anulaciones concurrentes
- **WHEN** dos anulaciones del mismo tiquete leen la misma versión y ambas intentan guardar
- **THEN** solo una se aplica y la otra responde `409` como tiquete ya anulado
- **AND** el contador de ventas resta el total del tiquete una sola vez

#### Scenario: Cobro rechazado por una adjudicación
- **WHEN** un cobro se rechaza porque draw-engine adjudicó un jackpot después de la lectura
- **THEN** el cobro responde `409` como conflicto de versión
- **AND** no vuelve a intentarse con el monto nuevo sin que el cajero lo pida otra vez

### Requirement: El pago masivo comprueba la versión del item base
El pago masivo SHALL usar el listado por club solo para elegir candidatos. Antes de pagar cada candidato, MUST releerlo con lectura consistente y pagar según esa relectura: su estado, su monto y su versión. Un candidato que la relectura no muestre `winning` MUST NOT informarse como pagado. Un conflicto en un tiquete MUST informarlo como fallido sin detener a los demás.

#### Scenario: Jackpot aún no propagado al listado
- **GIVEN** un tiquete al que draw-engine adjudicó `jackpotCents = 100000`, pero que el listado todavía muestra sin jackpot
- **WHEN** el pago masivo lo paga
- **THEN** el crédito y el tiquete guardado incluyen el `jackpotCents` adjudicado

#### Scenario: Candidato ya pagado
- **GIVEN** un tiquete que el listado muestra `winning`, pero que ya está `paid`
- **WHEN** corre el pago masivo
- **THEN** ese tiquete no se escribe ni se informa como pagado
- **AND** no se le acredita nada y figura entre los fallidos con motivo `already_paid`

#### Scenario: Conflicto durante el pago masivo
- **WHEN** la versión de un candidato cambia entre su relectura y su escritura
- **THEN** ese tiquete se informa como fallido
- **AND** el pago de los demás continúa

### Requirement: Todo escritor del tiquete incrementa la versión
Todo escritor de `TICKET#<id>` / `META` MUST incrementar `version` en 1 en la misma operación que cambia el tiquete, y una escritura rechazada MUST NOT cambiarla. `paid` y `cancelled` MUST ser terminales para todos ellos. Son cinco operaciones: cobro, anulación y pago masivo en keno4min; `update-tickets` y `SettleJackpots` en draw-engine. Si una sola no participa, el bloqueo no protege nada.

#### Scenario: Escritura de keno4min
- **WHEN** keno4min paga o anula un tiquete
- **THEN** el item guardado tiene `version` incrementada en 1

#### Scenario: Escritura de draw-engine
- **WHEN** `update-tickets` liquida un tiquete o `SettleJackpots` le adjudica un jackpot
- **THEN** el item queda con `version` incrementada en 1, según la spec `ticket-write-concurrency` de `settle-club-jackpots`

#### Scenario: Tiquete en estado terminal
- **WHEN** un tiquete está `paid` o `cancelled`
- **THEN** ningún escritor lo modifica ni cambia su `version`
