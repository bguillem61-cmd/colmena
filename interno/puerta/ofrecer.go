package puerta

import "colmena/interno/sobre"

// Ofrecer hace que esta puerta dé también ese fichero a quien lo pida por su sha256. Es para los de una vigencia que su dueño
// permite: tienen que poder bajarse antes de aprobarla.
func (p *Puerta) Ofrecer(b []byte) { p.fich.poner(sobre.ID(b), b) }
