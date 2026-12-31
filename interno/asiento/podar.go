package asiento

import (
	"bytes"
	"context"
	"encoding/binary"

	"colmena/interno/tipos"

	bolt "go.etcd.io/bbolt"
)

const porPoda = 400 // objetos por transacción: así nadie espera mucho

// podar borra los mensajes de una época cerrada hace mucho. Se conservan siempre el resumen, la
// propuesta, las altas y los vales: con eso se demuestra lo pagado y se siguen haciendo cuentas.
func (a *Asiento) podar(ctx context.Context) error {
	ahora := a.ahora().Unix()
	actual, ok := a.r.EpocaEn(ahora)
	if !ok || ahora-a.podado < int64(a.t.Cuentas.Seconds()) {
		return nil
	}
	a.podado = ahora
	retener := a.t.Retener * a.c.Red.Perfil.Dia
	if a.t.Retener > 1 && a.c.PocoDisco() {
		// Lo ya pagado se guarda un mes para que cualquiera pueda rehacer las cuentas. Con el disco casi lleno, antes que dejar de guardar lo que está por pagar, se borra al día siguiente: lo tienen los
		// puestos con más sitio. El fichero de datos no encoge, pero deja de crecer.
		retener = a.c.Red.Perfil.Dia
		if !a.apurado {
			a.apurado = true
			a.reg.Warn("queda poco disco: borro los mensajes de las épocas ya pagadas sin esperar un mes")
		}
	}
	for e := uint32(0); e < actual; e++ {
		limite, solo := a.r.Madura(e)+retener, a.yo == SinPuesto
		if solo { // a quien solo arbitra no le sirve lo que ya está fuera de plazo
			limite = a.r.EntregaHasta(e) + a.c.Red.Perfil.Dia
		}
		if ahora < limite {
			return nil
		}
		s, _, err := a.alm.epoca(e)
		if err != nil {
			return err
		}
		if s.Borrada {
			continue
		}
		// Para cobrar basta el resumen, que no se borra: si falta dinero para las entregas, no se espera siempre.
		if !solo && (s.Estado == "" || s.Estado == ePublicada || s.Estado == ePagada && !s.entregada() && e+60 > actual) {
			return nil // todavía hacen falta
		}
		// El plazo cuenta desde que se cerró de verdad. Puede ser mucho después si la red estuvo parada o ha
		// cambiado de manos, y también entonces cualquiera debe poder rehacer las cuentas.
		if !solo && ahora < max(a.r.CuentasDesde(e), s.Ms/1000)+retener {
			return nil
		}
		n := 0
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			k, err := a.alm.podarParte(e, porPoda)
			if err != nil {
				return err
			}
			if n += k; k == 0 {
				break
			}
		}
		if err := a.alm.podarRondas(a.r.RondaTareas(func() uint64 { d, _ := a.r.Turnos(e); return d }())); err != nil {
			return err
		}
		if err := a.alm.cambiarEpoca(e, func(s *estadoEpoca) { s.Borrada = true }); err != nil {
			return err
		}
		a.reg.Info("mensajes antiguos borrados", "epoca", e, "cuantos", n)
		desde := a.altasDesde()
		a.altasMu.Lock()
		a.altas.Olvidar(desde)
		a.altasMu.Unlock()
	}
	return nil
}

// podarParte borra unos cuantos objetos de una época y dice cuántos. Las altas y los vales se quedan.
func (m *almacen) podarParte(e uint32, max int) (n int, err error) {
	err = m.db.Update(func(tx *bolt.Tx) error {
		n = 0
		p := n32(e)
		for _, cajon := range [][]byte{bFinales, bMios} {
			c := tx.Bucket(cajon).Cursor()
			var claves [][]byte
			for k, v := c.Seek(p); k != nil && bytes.HasPrefix(k, p) && n < max; k, v = c.Next() {
				id := bytes.Clone(v)
				var g registro
				hay, err := leerJSON(tx, bFichas, id, &g)
				if err != nil {
					return err
				}
				if hay && (g.O.Tipo == tipos.TNodo || g.O.Tipo == tipos.TVale) {
					continue
				}
				n++
				claves = append(claves, bytes.Clone(k))
				if !hay {
					continue
				}
				for _, x := range []struct{ cajon, clave []byte }{
					{bSobres, id}, {bFichas, id}, {bClaves, []byte(g.O.Clave)}, {bArbitro, id},
					{bTurnos, junta(n64(g.O.Turno), []byte{letraTipo[g.O.Tipo]}, id)},
				} {
					if err := tx.Bucket(x.cajon).Delete(x.clave); err != nil {
						return err
					}
				}
			}
			for _, k := range claves {
				if err := tx.Bucket(cajon).Delete(k); err != nil {
					return err
				}
			}
		}
		for _, cajon := range [][]byte{bDeNodo, bGastos} {
			c := tx.Bucket(cajon).Cursor()
			for k, _ := c.Seek(p); bytes.HasPrefix(k, p) && n < max; k, _ = c.Seek(p) {
				if err := c.Delete(); err != nil {
					return err
				}
				n++
			}
		}
		return nil
	})
	return n, err
}

// podarRondas borra el azar anterior a una ronda. Se puede volver a pedir cuando haga falta.
func (m *almacen) podarRondas(hasta uint64) error {
	return m.db.Update(func(tx *bolt.Tx) error {
		c := tx.Bucket(bAzar).Cursor()
		var l [][]byte
		for k, _ := c.First(); k != nil && binary.BigEndian.Uint64(k) < hasta && len(l) < 5000; k, _ = c.Next() {
			l = append(l, bytes.Clone(k))
		}
		for _, k := range l {
			if err := tx.Bucket(bAzar).Delete(k); err != nil {
				return err
			}
		}
		return nil
	})
}
