package puerta

import (
	"net/http"
	"net/netip"

	"colmena/interno/puerta/enlace"
)

// La memoria de las preguntas. Lo de los equipos de red.json solo tiene el tope de la puerta. Lo de los demás tiene los suyos, y al llegar a uno
// se tira lo más viejo de la conexión que más ocupe: quien llena la puerta se quita el sitio a sí mismo, no a los demás.
//
//   - Las respuestas sueltas, a preguntas que entraron por otra puerta, las puede inventar cualquiera sin que nadie pregunte nada. Tienen poco
//     sitio, y aparte: no le quitan nada a lo que entra por aquí.
//   - Lo que entra por aquí para equipos sin trabajo pagado no pasa de la mitad.
//   - Siempre queda algo para los de red.json.

const (
	extranasPorNuevo = 16 // respuestas sueltas a la vez de un equipo sin trabajo pagado
	extranasPorOtro  = 64 // de uno con trabajo pagado

	parteSueltas       = 8   // las sueltas, un octavo de la memoria
	parteSueltasPorRed = 128 // y las de una misma conexión, 2 MB en una puerta normal
	parteNuevos        = 2
	parteDeCasa        = 8 // lo que queda siempre para los de red.json
)

// peso son los bytes que ocupa algo, y de ellos cuántos cuentan para cada tope.
type peso struct{ todo, nuevos, sueltas int64 }

func (a peso) mas(b peso) peso {
	return peso{a.todo + b.todo, a.nuevos + b.nuevos, a.sueltas + b.sueltas}
}

func (q *pregunta) peso(n int64) peso {
	p := peso{todo: n}
	switch {
	case q.extrana:
		p.sueltas = n
	case !q.deFiar:
		p.nuevos = n
	}
	return p
}

func (q *pregunta) ocupa() int64 { return int64(len(q.enc)+len(q.ct)) + q.bytes }

// pesa apunta que una pregunta ocupa n bytes más, o menos. Con mu tomado, como todo lo de aquí.
func (c *correo) pesa(q *pregunta, n int64) {
	if c.bytes += n; q.deCasa {
		return
	}
	p := q.peso(n)
	c.deFuera = c.deFuera.mas(p)
	if x := c.porRed[q.dueno].mas(p); x == (peso{}) {
		delete(c.porRed, q.dueno)
	} else {
		c.porRed[q.dueno] = x
	}
}

// cabe dice si una pregunta puede ocupar n bytes más, después de tirar lo que haga falta para que quepan.
func (c *correo) cabe(q *pregunta, n int64) bool {
	m := c.p.l.MaxMemoria
	todo := func(p peso) int64 { return p.todo }
	if q.deCasa {
		return c.hueco(q, n, m, func() int64 { return c.bytes }, todo, nil)
	}
	if !c.hueco(q, n, m-m/parteDeCasa, func() int64 { return c.bytes }, todo, nil) {
		return false
	}
	switch {
	case q.extrana:
		f := func(p peso) int64 { return p.sueltas }
		return c.hueco(q, n, m/parteSueltasPorRed, func() int64 { return c.porRed[q.dueno].sueltas }, f, &q.dueno) &&
			c.hueco(q, n, m/parteSueltas, func() int64 { return c.deFuera.sueltas }, f, nil)
	case !q.deFiar:
		return c.hueco(q, n, m/parteNuevos, func() int64 { return c.deFuera.nuevos }, func(p peso) int64 { return p.nuevos }, nil)
	}
	return true
}

// hueco tira cosas hasta que quepan n bytes más bajo un tope: de una conexión o, si no se dice, de la que más ocupe en cada momento. Cuando hay
// que tirar deja libre un octavo de más: si no, con el sitio lleno habría que buscar qué tirar a cada trozo que llega.
func (c *correo) hueco(q *pregunta, n, tope int64, usa func() int64, cuenta func(peso) int64, solo *netip.Prefix) bool {
	if usa()+n <= tope {
		return true
	}
	for usa()+n > tope-tope/8 {
		de := c.quienMasOcupa(cuenta)
		if solo != nil {
			de = *solo
		}
		if !c.tirarUna(q, de, cuenta) {
			break
		}
	}
	return usa()+n <= tope
}

// quienMasOcupa es la conexión que más tiene de algo.
func (c *correo) quienMasOcupa(de func(peso) int64) (quien netip.Prefix) {
	var n int64
	for r, p := range c.porRed {
		if x := de(p); x > n {
			quien, n = r, x
		}
	}
	return quien
}

// tirarUna quita la más vieja de las que cuentan para ese tope en una conexión: antes las que nadie está leyendo y las que ya han acabado. Nunca
// menos. false si no hay ninguna.
func (c *correo) tirarUna(menos *pregunta, de netip.Prefix, cuenta func(peso) int64) bool {
	var sale *pregunta
	for _, q := range c.preguntas {
		if q != menos && !q.deCasa && q.dueno == de && cuenta(q.peso(q.ocupa())) > 0 && (sale == nil || q.antesQue(sale)) {
			sale = q
		}
	}
	if sale == nil {
		return false
	}
	c.echar(sale)
	return true
}

func (q *pregunta) antesQue(x *pregunta) bool {
	if a, b := q.oyentes > 0, x.oyentes > 0; a != b {
		return b
	}
	if a, b := q.situacion >= terminada, x.situacion >= terminada; a != b {
		return a
	}
	return q.creada.Before(x.creada)
}

// echar olvida una pregunta antes de tiempo. A quien la lea se le dice que ya no está, y sigue por otra puerta.
func (c *correo) echar(q *pregunta) {
	if q.situacion < terminada {
		c.p.pagos.soltar(q.paga, q.id) // sin respuesta entera no se debe nada
	}
	q.situacion, q.codigo = fallida, "caducada" // por si alguien la tiene en la mano y quiere devolverla a la cola
	q.avisar()
	c.olvidar(q)
}

// admiteSuelta dice si a un equipo le cabe otra respuesta a una pregunta que no entró por aquí. Si ya tiene todas las suyas, sale la más vieja de
// las que han acabado.
func (c *correo) admiteSuelta(q *pregunta) bool {
	if q.deCasa {
		return true
	}
	max, n := extranasPorNuevo, 0
	if q.deFiar {
		max = extranasPorOtro
	}
	var vieja *pregunta
	for _, x := range c.preguntas {
		if !x.extrana || x.nodo != q.nodo {
			continue
		}
		if n++; x.situacion >= terminada && (vieja == nil || x.antesQue(vieja)) {
			vieja = x
		}
	}
	if n < max {
		return true
	}
	if vieja != nil {
		c.echar(vieja)
	}
	return vieja != nil
}

// sinSitio es lo que se le dice a un equipo cuando su respuesta no cabe.
func sinSitio() error {
	return &enlace.Fallo{Estado: http.StatusServiceUnavailable, Codigo: "llena", Detalle: "A esta puerta no le queda sitio para esa respuesta."}
}
