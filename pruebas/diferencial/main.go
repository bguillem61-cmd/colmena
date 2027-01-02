// Programa diferencial: inventa épocas con todo tipo de casos raros, hace las cuentas con el paquete
// libro y escribe la entrada y el resultado en JSON. pruebas/diferencial.py las rehace con el segundo
// calculador y compara. Todo es de mentira: ni red, ni cadena, ni modelo.
package main

import (
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

type objeto struct {
	T      string        `json:"t"`
	S      tipos.Sobre   `json:"s"`
	Acuses []tipos.Sobre `json:"acuses"`
}

type caso struct {
	Semilla     string            `json:"semilla"`
	Red         perfil.Red        `json:"red"`
	Manifiesto  json.RawMessage   `json:"manifiesto"`
	Campana     json.RawMessage   `json:"campana"`
	Banco       []string          `json:"banco"`
	Epoca       uint32            `json:"epoca"`
	UAnterior   int64             `json:"u_anterior"`
	Presupuesto string            `json:"presupuesto"`
	Abierta     bool              `json:"abierta"` // si la moneda ya estaba abierta al terminar la época
	Cargado     map[string]string `json:"cargado"` // lo que dice la propuesta
	Gastado     map[string]string `json:"gastado"` // en épocas pagadas anteriores
	Objetos     []objeto          `json:"objetos"`
	Siguen      []vigencia        `json:"siguen"`   // con qué se trabaja después de lo de red.json
	Sillas      []cambio          `json:"sillas"`   // quién ha ocupado cada puesto y desde cuándo
	NoValen     int               `json:"no_valen"` // acuses de quien no ocupaba ese puesto a esa hora
	Azar        map[string]string `json:"azar"`     // ronda → valor
	Historia    trabajado         `json:"historia"`
	Ensenanza   *ensenanza        `json:"ensenanza"` // lo que se enseñó al modelo; null = nada que pagar
	Resumen     string            `json:"resumen"`
	Raiz        string            `json:"raiz"`
	Motivo      string            `json:"motivo"`
}

type ensenanza struct {
	Carrera  *string          `json:"carrera"`
	Ultimo   *string          `json:"ultimo"`
	Nota     *string          `json:"nota"`
	Puesto   *int             `json:"puesto"`          // cuál de los nueve abrió la carrera, de 1 a 9; null = ninguno, o no se dice
	Abrio    *abrio           `json:"abrio,omitempty"` // y si no se dice, de dónde sale: cada programa lo mira por su cuenta
	Mejora   int64            `json:"mejora"`
	Unidades map[string]int64 `json:"unidades"`
	// Aspirantes son las que superan a la IA de la red. Si no hubo carrera de la red, la carrera y el último apunte de arriba son null.
	Aspirantes []aspirante `json:"aspirantes,omitempty"`
	Historia   *[3]any     `json:"historia_e,omitempty"` // de qué semanas sale quién enseñaba ya, la más nueva y cuántas, y lo de cada cuenta
	Ya         int64       `json:"ya_pagado,omitempty"`  // los puntos por encima de la IA de la red que ya se habían pagado, antes de restar lo que mejora ella esta semana
}

// abrio es quién cerró el primer paso de una carrera y cuándo, en milésimas.
type abrio struct {
	Quien string `json:"quien"`
	Ms    int64  `json:"ms"`
}

type aspirante struct {
	ID       string           `json:"id"`
	Carrera  string           `json:"carrera"`
	Ultimo   string           `json:"ultimo"`
	Nota     string           `json:"nota"`
	Mejora   int64            `json:"mejora"` // ya sin lo que dijeron sus notas anteriores
	Supera   int64            `json:"supera"`
	Unidades map[string]int64 `json:"unidades"`
}

// comoSinAspirantes las quita: lo demás de cada época no puede cambiar.
var comoSinAspirantes bool

// aOtras inventa lo que se enseñó a las aspirantes: gente que ya enseñaba a la IA de la red, gente nueva o de las dos, y a veces no llegan. Unas veces hay una sola, y otras alguna es copia de la anterior, con
// más apoyo que ella o con menos.
func aOtras(z *rand.Rand, e uint32, nodos []*redfalsa.Nodo, semilla string) (xs []aspirante, h *[3]any, ks []libro.DeAspirante, antes *libro.Ensenaban) {
	if e < libro.EpocasHistoria || z.IntN(5) == 0 {
		return nil, nil, nil, nil
	}
	una := func(l ...int64) int64 { return l[z.IntN(len(l))] }
	var quienes []common.Address
	for _, n := range nodos {
		if n.Cuenta != nil {
			quienes = append(quienes, n.DirCuenta())
		}
	}
	for i := range 5 { // los de «ensenar», y otros
		quienes = append(quienes, redfalsa.Dir(redfalsa.Clave(fmt.Sprintf("%s/enseña/%d", semilla, i))), redfalsa.Dir(redfalsa.Clave(fmt.Sprintf("%s/enseña a otra/%d", semilla, i))))
	}
	antes = &libro.Ensenaban{Semana: uint32(z.IntN(int(e) - libro.EpocasHistoria + 1)), De: map[common.Address]int64{}}
	antes.Semanas = 1 + z.IntN(min(libro.SemanasDeHistoria, int(antes.Semana)+1))
	lo, tope := map[string]int64{}, una(1, 50, 5000, 5000, 1<<40)
	for _, d := range quienes {
		if z.IntN(3) == 0 && z.IntN(8) > 0 {
			antes.De[d] = 1 + z.Int64N(tope)
			lo[sobre.Dir(d)] = antes.De[d]
		}
	}
	for i := range una(1, 1, 2, 3) {
		de := func(que string) string { return sobre.ID(fmt.Appendf(nil, "%s/aspirante %d/%s", semilla, i, que)) }
		x := aspirante{ID: de("nombre"), Carrera: de("carrera"), Ultimo: de("último"), Nota: de("nota"), Unidades: map[string]int64{}}
		k := libro.DeAspirante{Aspirante: x.ID, Carrera: x.Carrera, Ultimo: x.Ultimo, Nota: x.Nota, Unidades: map[common.Address]int64{}}
		k.Supera = una(1, 300, 5000, 7200, 9999, 10_000, 10_001, 60_000, 1+z.Int64N(12_000))
		k.Mejora = min(una(0, 1, 3000, 6500, 10_000, 60_000, z.Int64N(12_000)), k.Supera)
		tope := una(1, 3, 50, 5000, 5000, 1<<40)
		for _, d := range quienes {
			if z.IntN(3) == 0 {
				k.Unidades[d] = z.Int64N(tope + 1)
			}
		}
		if i > 0 && z.IntN(2) == 0 { // una copia: sale igual, o por una décima, y a veces con la misma gente
			k.Supera, k.Mejora = ks[i-1].Supera+una(0, 0, 100, -100), ks[i-1].Mejora
			if z.IntN(3) == 0 {
				k.Unidades = maps.Clone(ks[i-1].Unidades)
			}
			k.Supera = max(k.Supera, 1)
		}
		for d, n := range k.Unidades {
			x.Unidades[sobre.Dir(d)] = n
		}
		x.Mejora, x.Supera = k.Mejora, k.Supera
		xs, ks = append(xs, x), append(ks, k)
	}
	antes.Ya = una(0, 0, 0, 1, 700, 3333, 6500, 10_000, 1<<40, z.Int64N(12_000), ks[0].Supera, ks[0].Supera-1)
	return xs, &[3]any{antes.Semana, antes.Semanas, lo}, ks, antes
}

// ensenar inventa lo que se enseñó al modelo: unas veces nada, otras lo hacen los mismos que trabajan, otras gente distinta, y a veces no llegan.
func ensenar(z *rand.Rand, nodos []*redfalsa.Nodo, semilla string) (*ensenanza, *libro.Ensenanza) {
	if z.IntN(6) == 0 {
		return nil, nil
	}
	una := func(l ...int64) int64 { return l[z.IntN(len(l))] }
	k := &libro.Ensenanza{Carrera: sobre.ID([]byte(semilla)), Ultimo: sobre.ID([]byte(semilla + "/último")), Unidades: map[common.Address]int64{}}
	x := &ensenanza{Carrera: &k.Carrera, Ultimo: &k.Ultimo, Unidades: map[string]int64{}}
	if z.IntN(3) > 0 {
		nota := sobre.ID([]byte(semilla + "/nota"))
		x.Nota, k.Nota = &nota, nota
		x.Mejora = una(-3000, 0, 1, 3333, 4210, 9999, 10_000, 10_001, 40_000, z.Int64N(10_001))
		k.Mejora = x.Mejora
	}
	tope := una(1, 3, 50, 5000, 5000, 1<<40)
	poner := func(d common.Address) {
		n := z.Int64N(tope + 1) // alguna, cero: es como si no hubiera enseñado
		x.Unidades[sobre.Dir(d)], k.Unidades[d] = n, n
	}
	for _, n := range nodos {
		if n.Cuenta != nil && z.IntN(2) == 0 {
			poner(n.DirCuenta())
		}
	}
	for i := range z.IntN(5) {
		poner(redfalsa.Dir(redfalsa.Clave(fmt.Sprintf("%s/enseña/%d", semilla, i))))
	}
	return x, k
}

// laAbre inventa quién abrió la carrera de una semana y cuándo: uno de los que han ocupado o van a ocupar un puesto, a veces justo cuando cambia de manos, o cualquiera. Sin nota solo se paga la que abrió quien entonces ocupaba uno.
func laAbre(z *rand.Rand, r *redfalsa.Red, e uint32, sillas [9][]titular, conNota bool) (x *abrio, puesto int) {
	for {
		l := sillas[z.IntN(9)]
		q := l[z.IntN(len(l))]
		quien, ms := redfalsa.Dir(q.k), 1000*r.Reglas.InicioEpoca(e)+z.Int64N(1000*r.Red.Perfil.Epoca())
		if t := []int64{q.desde, q.hasta}[z.IntN(2)]; t < libro.SinFin && z.IntN(3) == 0 {
			ms = 1000*t - z.Int64N(2)
		}
		if z.IntN(9) == 0 {
			quien = redfalsa.Dir(redfalsa.Clave(r.Semilla + "/la abre cualquiera"))
		}
		if i, si := r.Reglas.Sillas().De(quien, ms/1000); si || conNota {
			if si {
				puesto = i + 1
			}
			return &abrio{sobre.Dir(quien), ms}, puesto
		}
	}
}

type vigencia struct {
	Desde    uint64    `json:"desde"`
	Trabajos []trabajo `json:"trabajos"`
}

type trabajo struct {
	SHACampana    string          `json:"sha_campana"`
	SHAManifiesto string          `json:"sha_manifiesto"`
	Factor        int64           `json:"factor_mil"`
	Campana       json.RawMessage `json:"campana"`
	Manifiesto    json.RawMessage `json:"manifiesto"`
	Banco         []string        `json:"banco"`
}

// cambiar inventa cambios de modelo, de ejercicios y de límites en mitad de la época. A veces se hacen dos trabajos a la vez.
func cambiar(z *rand.Rand, r *redfalsa.Red, desde, hasta uint64) (l []vigencia) {
	var siguen []libro.Vigencia
	t := desde - 3
	for i := range z.IntN(4) {
		t += 1 + uint64(z.IntN(int(hasta-desde)/2+3))
		v, x := libro.Vigencia{Desde: t}, vigencia{Desde: t}
		for j := range 1 + z.IntN(2) {
			c, m := r.Campana, r.Manifiesto
			c.N, c.Intentos, c.MaxFichas, c.Tipo = 1+z.IntN(60), 1+z.IntN(3), 50+z.IntN(80), []string{"intentos", "intentos", "intentos", "examen"}[z.IntN(4)]
			m.Modelo.Nombre, m.Modelo.Sha256 = fmt.Sprint("otro ", i), sobre.ID([]byte{byte(i)})
			m.Muestreo.TMil, m.Umbrales.MinW = []int{1000, 700, 1200}[z.IntN(3)], []int64{10000, 4000, 1}[z.IntN(3)]
			m.Umbrales.RBien, m.Umbrales.RMal, m.Umbrales.SaltoD = 60+z.Int64N(40), 150+z.Int64N(100), 2000+z.Int64N(2000)
			w := redfalsa.HacerTrabajo(fmt.Sprintf("ej%d%d", i, j), []int64{1000, 1, 333, 500, 999, 1001, 2500, 1_000_000}[z.IntN(8)], c, m)
			v.Trabajos = append(v.Trabajos, w.Trabajo)
			y := trabajo{SHACampana: w.SHACampana, SHAManifiesto: w.SHAManifiesto, Factor: w.Factor, Campana: w.FCampana, Manifiesto: w.FManifiesto}
			for _, e := range w.Ejercicios() {
				y.Banco = append(y.Banco, e.ID)
			}
			x.Trabajos = append(x.Trabajos, y)
		}
		siguen, l = append(siguen, v), append(l, x)
	}
	r.Reglas.PonerVigencias(siguen)
	return l
}

// trabajado es de donde sale quién repasa: los puntos con los que cobró cada cuenta en la época ref; null = ninguna.
type trabajado struct {
	Ref     *uint32          `json:"ref"`
	Puntos  map[string]int64 `json:"puntos"`
	Perdida bool             `json:"perdida"` // nadie enseña las cuentas de esa época
	Inicial bool             `json:"inicial"` // no sale de ninguna época: es la historia con la que nació la red
}

type cambio struct {
	Silla int    `json:"silla"`
	Desde int64  `json:"desde"`
	Quien string `json:"quien"`
}

// titular de un puesto durante un tiempo.
type titular struct {
	k            *ecdsa.PrivateKey
	desde, hasta int64
}

// sentar inventa una historia de los puestos: en muchas redes, varios cambian de manos durante la época. A
// veces vuelve, a otro puesto, quien ya había dejado el suyo.
func sentar(z *rand.Rand, r *redfalsa.Red, e uint32) ([9][]titular, []libro.CambioSilla) {
	var s [9][]titular
	var l []libro.CambioSilla
	nace := r.Reglas.InicioEpoca(0) - 100
	poner := func(i int, k *ecdsa.PrivateKey, t int64) {
		if n := len(s[i]); n > 0 {
			s[i][n-1].hasta = t
		}
		s[i] = append(s[i], titular{k, t, libro.SinFin})
		l = append(l, libro.CambioSilla{Silla: i, Desde: t, Quien: redfalsa.Dir(k)})
	}
	for i, k := range r.Puestos {
		poner(i, k, nace)
	}
	if z.IntN(4) == 0 {
		return s, l
	}
	var fuera []*ecdsa.PrivateKey
	t := r.Reglas.InicioEpoca(e) - 40
	for j := range 1 + z.IntN(12) {
		t += int64(z.IntN(14))
		k := redfalsa.Clave(fmt.Sprintf("%s/silla/%d", r.Semilla, j))
		if len(fuera) > 0 && z.IntN(3) == 0 {
			m := z.IntN(len(fuera))
			k = fuera[m]
			fuera = append(fuera[:m], fuera[m+1:]...)
		}
		i := z.IntN(9)
		fuera = append(fuera, s[i][len(s[i])-1].k)
		poner(i, k, t)
	}
	return s, l
}

func main() {
	n, _ := strconv.Atoi(os.Args[1])
	base, _ := strconv.Atoi(os.Args[2])
	w := json.NewEncoder(os.Stdout)
	if slices.Contains(os.Args[3:], "turnos") { // semanas con varias carreras: … n base turnos
		for i := range n {
			if err := w.Encode(turnos(base + i)); err != nil {
				panic(err)
			}
		}
		return
	}
	if len(os.Args) > 4 { // n redes, con esas semanas seguidas cada una: … n base semanas seguidas
		cuantas, _ := strconv.Atoi(os.Args[3])
		for i := range n {
			for _, x := range seguidas(base+i, cuantas) {
				if err := w.Encode(x); err != nil {
					panic(err)
				}
			}
		}
		return
	}
	if len(os.Args) > 3 { // carreras en vez de épocas, en esa carpeta
		for i := range n {
			if err := w.Encode(carrera(base+i, os.Args[3])); err != nil {
				panic(err)
			}
		}
		return
	}
	for i := range n {
		c, _, _ := uno(base + i)
		if err := w.Encode(c); err != nil {
			panic(err)
		}
	}
}

// Cómo trabaja un ordenador inventado.
const (
	honrado    = iota // declara lo que hay
	hincha            // declara más evidencia de la que se mide
	inventa           // sus respuestas no salen de la IA
	desigual          // unas veces una cosa y otras otra, siempre cerca de algún límite
	repetitivo        // todos sus trabajos cobran lo mismo y casi nadie los mira: llega justo a nueve veces
)

// Cómo repasa.
const (
	serio      = iota
	vago       // siempre «bien» y probabilidad 1 en todas las fichas
	mentiroso  // dice lo contrario de lo que hay, con números que lo sostienen
	justo      // se aparta del árbitro lo que se perdona, o una milésima más
	callado    // no repasa
	exagerado  // dice un veredicto peor que el de sus números: solo vale si alguien pone mal el límite
	estropeado // sus dictámenes no valen por algún detalle
)

// comoAntes quita la parte de enseñar, para la prueba que mira que sin ella no cambia ni un byte.
var comoAntes bool

func uno(num int) (caso, *libro.Cuentas, []libro.Cerrado) {
	z := rand.New(rand.NewPCG(uint64(num), 7))
	una := func(l ...int64) int64 { return l[z.IntN(len(l))] }
	pf := perfil.Perfiles["local"]
	pf.MinNodosPago = 1 + z.IntN(4)
	pf.MetaFichas = int64(z.IntN(4000))
	largo := z.IntN(6) == 0
	if largo {
		pf.Dia = 12 // catorce turnos por época en vez de tres o cuatro
	}
	// Lo de enseñar, de un azar aparte: una de cada tres épocas es como las de antes de que se pagara.
	z3 := rand.New(rand.NewPCG(uint64(num), 9))
	if z3.IntN(3) > 0 && !comoAntes {
		pf.Ensenar = perfil.Ensenar{Parte: []int64{700, 700, 700, 1, 333, 999, 1000}[z3.IntN(7)], Meta: []int64{1, 7, 1000, 1000, 20_000, 1 << 50}[z3.IntN(6)]}
	}
	op := redfalsa.Opciones{Semilla: fmt.Sprintf("dif-%d", num), Perfil: &pf, Intentos: 1 + z.IntN(3), MaxFichas: 50 + z.IntN(80),
		TMil: int(una(1000, 1000, 700, 1200)), Examen: z.IntN(6) == 0, MinW: una(10000, 4000, 1), Arbitros: 1 + z.IntN(3)}
	if z.IntN(2) == 0 {
		op.Fin = 1 << 40
	}
	// Lo demás sale de otro azar: así las épocas de cada semilla siguen siendo las de siempre.
	z2 := rand.New(rand.NewPCG(uint64(num), 8))
	abierta := op.Fin == 0 && z2.IntN(3) > 0 // un ensayo no se abre nunca
	vacia := z2.IntN(12) == 0                // nadie trabaja, aunque alguien pregunte
	r := redfalsa.Nueva(op)
	rg := r.Reglas
	e := uint32(z.IntN(3))
	if z.IntN(5) > 0 {
		e = uint32(libro.EpocasHistoria + z.IntN(6))
	}
	desde, hasta := rg.Turnos(e)
	c := caso{Semilla: op.Semilla, Red: r.Red, Manifiesto: r.FManifiesto, Campana: r.FCampana, Epoca: e, Abierta: abierta, Cargado: map[string]string{}, Gastado: map[string]string{}}
	for _, x := range r.Ejercicios {
		c.Banco = append(c.Banco, x.ID)
	}
	c.Azar = map[string]string{}
	for t := desde - 2; t <= hasta+3; t++ {
		for _, ro := range []uint64{rg.RondaTareas(t), rg.RondaRepaso(t)} {
			a, _ := r.Azar(ro)
			c.Azar[fmt.Sprint(ro)] = hex.EncodeToString(a[:])
		}
	}
	sillas, historia := sentar(z, r, e)
	h, err := libro.NuevasSillas(historia, rg.Madura(e))
	if err != nil {
		panic(err)
	}
	rg.PonerSillas(h)
	c.Siguen = cambiar(z2, r, desde, hasta)
	for _, x := range historia {
		c.Sillas = append(c.Sillas, cambio{x.Silla, x.Desde, sobre.Dir(x.Quien)})
	}
	c.UAnterior = int64(z.IntN(6000))
	pres := new(big.Int).Mul(big.NewInt(int64(z.IntN(1<<30))), big.NewInt(int64(z.IntN(1<<30))))
	switch z2.IntN(20) {
	case 0, 1: // no llega para una unidad por punto, o no llega para nada
		pres.SetInt64(1 + z2.Int64N([]int64{2, 40, 4000}[z2.IntN(3)]))
	case 2: // ya no queda nada por crear
		pres.SetInt64(0)
	}
	c.Presupuesto = pres.String()
	cargado, gastado := map[common.Address]*big.Int{}, map[common.Address]*big.Int{}
	var finales []libro.Cerrado
	poner := func(s tipos.Sobre, ms int64) *libro.Objeto {
		o, malo := rg.Leer(s)
		if malo != nil {
			if !strings.Contains(malo.Error(), "un árbitro no repasa") {
				return nil // ningún puesto le habría dado acuse
			}
			b, _ := sobre.B64.DecodeString(s.C) // a este tampoco, pero así se ve que el segundo calculador no lo cuenta
			o = &libro.Objeto{ID: sobre.ID(b), Tipo: s.T}
		}
		cuantos := 6 + z.IntN(4)
		if z.IntN(12) == 0 {
			cuantos = 3 + z.IntN(3) // no llega a 6: no es final
		}
		puestos := z.Perm(9)[:cuantos]
		ob := objeto{T: s.T, S: s}
		for _, p := range puestos {
			tarde := int64(z.IntN(3000)) - 1000
			if z.IntN(20) == 0 {
				tarde += 9000 // fuera de plazo: ese acuse no cuenta
			}
			firmar := func(k *ecdsa.PrivateKey, ac tipos.Acuse) {
				a := redfalsa.Cerrar(k, tipos.TAcuse, ac)
				ob.Acuses = append(ob.Acuses, a)
				if _, err := rg.LeerAcuse(a); err != nil {
					c.NoValen++ // quien firma no ocupaba ningún puesto a esa hora, o está mal hecho
				}
			}
			acusar := func(k *ecdsa.PrivateKey, ms int64) {
				firmar(k, tipos.Acuse{V: 1, Red: r.Red.Contratos.Liquidador, T: s.T, ID: o.ID, Ms: ms})
			}
			l := sillas[p]
			k := l[0].k
			for _, x := range l { // quien lo ocupaba entonces
				if x.desde <= (ms+tarde)/1000 {
					k = x.k
				}
			}
			x := l[z.IntN(len(l))] // y otro que lo ocupó antes o lo ocupará después
			switch z.IntN(16) {
			case 3: // basura de quien sí lo ocupa: no cuenta y tampoco debe estorbar
				b := tipos.Acuse{V: 1, Red: r.Red.Contratos.Liquidador, T: s.T, ID: o.ID, Ms: ms + tarde}
				switch z.IntN(5) {
				case 0:
					b.T = tipos.TAcuse
				case 1:
					b.ID = fmt.Sprintf("%064x", z.Uint64())
				case 2:
					b.V = 2
				case 3:
					b.Ms = -b.Ms
				case 4:
					b.Red = sobre.Dir(common.Address{1})
				}
				firmar(k, b)
			case 4: // el mismo texto escrito de otra manera, o una firma estropeada
				raro, err := sobre.CerrarBytes(k, tipos.TAcuse, fmt.Appendf(nil, `{"v":1, "red":%q,"t":%q,"id":%q,"ms":%d}`, r.Red.Contratos.Liquidador, s.T, o.ID, ms+tarde))
				if err != nil {
					panic(err)
				}
				if z.IntN(2) == 0 {
					raro.F = "0x" + strings.Repeat("7", 130)
				}
				ob.Acuses = append(ob.Acuses, raro)
				c.NoValen++
			case 0: // firma fuera de su tiempo
				k = x.k
			case 1: // pone una hora de cuando lo ocupaba, aunque el objeto no existiera
				acusar(x.k, max(x.desde, rg.InicioEpoca(0)-100)*1000+int64(z.IntN(5000)))
			case 2: // firman los dos: es un solo puesto
				acusar(x.k, ms+tarde+int64(z.IntN(4000))-2000)
			}
			acusar(k, ms+tarde)
		}
		z.Shuffle(len(ob.Acuses), func(i, j int) { ob.Acuses[i], ob.Acuses[j] = ob.Acuses[j], ob.Acuses[i] })
		c.Objetos = append(c.Objetos, ob)
		if f, err := rg.Comprobar(libro.Pieza{Final: tipos.Final{ID: o.ID, T: o.Tipo, Acuses: ob.Acuses}, Sobre: s}); err == nil {
			finales = append(finales, f)
		}
		if malo != nil {
			return nil
		}
		return o
	}
	cuantos := 4 + z.IntN(9)
	if largo {
		cuantos = 3 + z.IntN(3)
	}
	var nodos []*redfalsa.Nodo
	trabaja, repasa := map[common.Address]int{}, map[common.Address]int{}
	for i := range cuantos {
		x := r.Nodo(fmt.Sprint(i))
		if i == 2 && z.IntN(4) == 0 { // un árbitro que además trabaja y quiere repasar como uno más
			x.K = r.Arbitro
		}
		switch {
		case i == 1: // un ordenador de la empresa
			x.Cuenta = r.Empresa
		case i == 3 || i > 4 && z.IntN(4) == 0: // varios ordenadores de la misma persona
			x.Cuenta = nodos[2*z.IntN(2)].Cuenta
		}
		nodos = append(nodos, x)
		trabaja[x.Dir()], repasa[x.Dir()] = int(una(honrado, honrado, honrado, hincha, inventa, desigual, desigual, repetitivo)), int(una(serio, serio, serio, serio, vago, mentiroso, justo, callado, exagerado, estropeado))
		if largo && i == 0 {
			trabaja[x.Dir()] = repetitivo
		}
		poner(x.Alta(desde-5, 2+z.IntN(3)), (rg.InicioTurno(desde-5)-20)*1000)
		if largo && i == 0 {
			continue
		}
		for range z.IntN(3) { // cambios y bajas en cualquier momento, a veces también de cuenta
			t, y := desde-3+uint64(z.IntN(int(hasta-desde)+5)), *x
			if z.IntN(4) == 0 {
				y.Cuenta = nodos[z.IntN(len(nodos))].Cuenta
			}
			poner(y.Alta(t, z.IntN(5)), (rg.InicioTurno(t)-20)*1000)
		}
	}
	altas := libro.NuevasAltas()
	for _, f := range finales {
		altas.Poner(f.O)
	}
	c.Historia = trabajado{Puntos: map[string]int64{}}
	var ref *libro.Referencia
	if e >= libro.EpocasHistoria && z.IntN(10) > 0 {
		ref = &libro.Referencia{Epoca: uint32(z.IntN(int(e) - libro.EpocasHistoria + 1)), Puntos: map[common.Address]int64{}}
		c.Historia.Ref = &ref.Epoca
		candidatas := []common.Address{redfalsa.Dir(r.Nodo("ya no está").Cuenta)}
		for _, x := range nodos { // también la de la empresa, por si antes no lo era: repasa, pero no cobra
			if x.Cuenta != r.Empresa || z.IntN(3) == 0 {
				candidatas = append(candidatas, x.DirCuenta())
			}
		}
		z.Shuffle(len(candidatas), func(i, j int) { candidatas[i], candidatas[j] = candidatas[j], candidatas[i] })
		hay := []int{0, 1, 2, len(candidatas), len(candidatas), len(candidatas), len(candidatas), len(candidatas)}[z.IntN(8)]
		peso := una(1, 1, 50, 1000, 1<<40)
		for _, d := range candidatas[:min(hay, len(candidatas))] {
			ref.Puntos[d] = 1 + z.Int64N(peso)
			c.Historia.Puntos[sobre.Dir(d)] = ref.Puntos[d]
		}
		if z.IntN(8) == 0 {
			ref.Perdida, ref.Puntos = true, nil
			c.Historia.Perdida, c.Historia.Puntos = true, map[string]int64{}
		}
	}
	// Donde no hay ninguna época de la que sacarla, casi todas las redes nacieron con una.
	if z4 := rand.New(rand.NewPCG(uint64(num), 10)); ref == nil && !comoAntes && z4.IntN(6) > 0 {
		ref = &libro.Referencia{Inicial: true, Puntos: map[common.Address]int64{}}
		c.Historia.Inicial = true
		for _, x := range nodos {
			if z4.IntN(6) > 0 {
				ref.Puntos[x.DirCuenta()] = 1 + z4.Int64N([]int64{1, 1000, 1 << 40}[z4.IntN(3)])
				c.Historia.Puntos[sobre.Dir(x.DirCuenta())] = ref.Puntos[x.DirCuenta()]
			}
		}
	}
	pesos := ref.Historia()
	mirones := []int{0, 0, 1, 2, 9}[z.IntN(5)] // cuánto miran los árbitros: con poco casi nada se comprueba, y a veces no hay ninguno
	hablan := []int{0, 0, 6, 7, 9}[z.IntN(5)]  // cuántos puestos arbitran; seis es lo justo para mandar
	despues := rg.InicioEpoca(e) + 45*pf.Dia   // y a veces, mucho después: solo vale si la red acaba de cambiar de manos
	if t6, si := h.CambioDeManos(rg.InicioEpoca(e)); si {
		despues = max(t6+una(0, 2, 5*pf.Dia, 10*pf.Dia-1, 10*pf.Dia, 10*pf.Dia+1), rg.CierreEntrega(e)-3)
	}

	// Evidencia que se declara por una respuesta de n fichas: casi siempre cerca de algún límite de las reglas.
	declara := func(n int) int64 {
		tope := tipos.MaxEvidencia(n)
		w := una(tope, tope, tope, tope, 0, 2000, 6000+una(-1, 0, 1, 124, 125, 126, 249, 250), tope-1, tope-125, z.Int64N(tope+1))
		return max(0, min(w, tope))
	}
	lpDe := func(v tipos.Revision) []byte { b, _ := sobre.B64.DecodeString(v.Lp); return b }
	var hace *libro.Trabajo // el del recibo que se mira
	sale := func(v tipos.Revision, w int64) string {
		return hace.Veredicto(&libro.Dictamen{N: v.N, SumaM: v.SumaM, SumaW: v.SumaW, SumaE: v.SumaE, MaxD: v.MaxD, Marca: v.Marca}, w)
	}
	// alBorde busca el primer valor en el que el veredicto empeora, y se queda en él o justo antes: es donde dos
	// calculadores que redondean distinto dejan de decir lo mismo.
	alBorde := func(v tipos.Revision, w int64, pon func(*tipos.Revision, int64)) tipos.Revision {
		mal := z.IntN(2) == 0
		n := sort.Search(1<<20, func(x int) bool {
			y := v
			pon(&y, int64(x))
			s := sale(y, w)
			return s == libro.Mal || !mal && s == libro.Duda
		})
		pon(&v, int64(max(0, n-z.IntN(2))))
		return v
	}
	// Lo que mide de verdad quien repasa una respuesta que declara w.
	mide := func(estilo, n int, w int64) tipos.Revision {
		v := redfalsa.Medida(n, w, libro.Bien)
		if z.IntN(3) == 0 { // la evidencia entera puede ser desde la misma hasta ocho veces la de los tramos
			v.SumaW = w + z.Int64N(7*w+1)
		}
		if estilo == desigual {
			estilo = int(una(honrado, hincha, inventa, desigual, desigual))
		}
		switch estilo {
		case hincha:
			if z.IntN(4) == 0 {
				v.SumaE = una(0, w/2)
			} else {
				v = alBorde(v, w, func(v *tipos.Revision, x int64) { v.SumaE = max(0, w-x) })
			}
			if z.IntN(4) == 0 {
				v.SumaW = max(0, v.SumaE-z.Int64N(3)) // el redondeo deja que sea una milésima menos; dos, no
			}
		case inventa:
			v = redfalsa.Medida(n, w, libro.Mal)
		case desigual:
			switch z.IntN(4) {
			case 0:
				v = alBorde(v, w, func(v *tipos.Revision, x int64) { v.MaxD = x })
			case 1, 2:
				v = alBorde(v, w, func(v *tipos.Revision, x int64) { v.SumaM = x })
			case 3:
				v.Marca = []string{"fin", "salto", "prohibida"}[z.IntN(3)]
			}
		}
		return v
	}
	peor := func(v string) string {
		if v == libro.Bien {
			return libro.Duda
		}
		return libro.Mal
	}
	alReves := func(v tipos.Revision, w int64) (string, tipos.Revision) {
		o := libro.Mal
		if sale(v, w) == libro.Mal {
			o = libro.Bien
		}
		m := redfalsa.Medida(v.N, w, o)
		m.Lp, m.SumaW = v.Lp, max(v.SumaW, m.SumaE)
		return o, m
	}
	for t := desde - 1; t <= hasta; t++ {
		activos := altas.PorCuenta(t + 1)
		for _, x := range nodos {
			estilo := trabaja[x.Dir()]
			for range 1 + z.IntN(9)/8 { // de vez en cuando, dos recibos del mismo turno
				if vacia || estilo != repetitivo && z.IntN(5) == 0 {
					continue
				}
				huecos := 1 + z.IntN(4)
				if estilo == repetitivo {
					huecos = 1
				}
				x.Cual = z2.IntN(2)
				hace = x.Hace(t)
				b := x.Trabajo(t, huecos, func(_ tipos.Ejercicio, j, a int) tipos.Intento {
					n, fin := min(r.Largo(x.Dir(), t, j, a), hace.Campana.MaxFichas), "eog"
					switch {
					case estilo == repetitivo:
						n = redfalsa.FichasPara(2)
					case z.IntN(8) == 0: // el modelo contestó vacío
						if z.IntN(2) == 0 {
							return tipos.Intento{F: []int32{}, X: "eog", W: una(0, 125, 70)}
						}
						return tipos.Intento{X: "eog", W: una(0, 125, 70)} // en JSON, null
					case n == hace.Campana.MaxFichas:
						fin = []string{"largo", "eog"}[z.IntN(2)]
					case z.IntN(10) == 0:
						fin = "bucle"
					}
					f := make([]int32, n)
					for i := range f {
						f[i] = int32(2 + (i*7+j*13+a*31+int(t%97))%900)
					}
					if estilo == repetitivo {
						return tipos.Intento{F: f, X: fin, W: redfalsa.Evidencia(n)}
					}
					return tipos.Intento{F: f, X: fin, W: declara(n)}
				})
				raro := z.IntN(40)
				if estilo == repetitivo {
					raro = 99
				}
				switch ult := &b.Tareas[len(b.Tareas)-1]; raro {
				case 0:
					b.Tareas[0].E = "ej-001"
				case 1:
					b.Tareas[0].R = b.Tareas[0].R[1:]
				case 2:
					b.Campana = b.Manifiesto
				case 3:
					ult.J = 63
				case 4, 5:
					b.Clase = "otra" // mismo trabajo, otro identificador
				case 6:
					b.Campana = strings.ToUpper(b.Campana)
				case 7:
					b.Manifiesto = strings.ToUpper(b.Manifiesto)
				case 8: // un salto en las tareas, con el ejercicio que tocaba
					az, _ := r.Azar(rg.RondaTareas(t))
					ult.J++
					_, ult.E = hace.Ejercicio(rg.Liquidador, t, az, x.Dir(), ult.J)
				case 9:
					b.Tareas[0], *ult = *ult, b.Tareas[0]
				case 10:
					ult.R[0].W = tipos.MaxEvidencia(len(ult.R[0].F)) + 1
				case 11:
					ult.R[0].W = -1
				case 12:
					ult.R[0] = tipos.Intento{F: []int32{}, X: []string{"bucle", "largo"}[z.IntN(2)]}
				case 13:
					ult.R[0].X = "largo"
				}
				if l := rg.Vigencias(); z2.IntN(12) == 0 { // lo de otra vigencia, entero o a medias
					w := l[z2.IntN(len(l))].Trabajos[0]
					if b.Campana = w.SHACampana; z2.IntN(2) == 0 {
						b.Manifiesto = w.SHAManifiesto
					}
				}
				o := poner(redfalsa.Cerrar(x.K, tipos.TRecibo, b), (rg.InicioTurno(t+1)-1)*1000)
				if o == nil || rg.Defecto(o) != "" {
					continue
				}
				hace = rg.Trabajo(t, b.Campana)
				az, _ := r.Azar(rg.RondaRepaso(t))
				var cuenta common.Address
				if a := altas.En(x.Dir(), t); a != nil {
					cuenta = a.Alta.Cuenta
				}
				q, hay := rg.Toca(az, o, cuenta)
				if !hay { // no cobra: nadie debería repasarlo, pero alguno lo hace
					q = libro.Tocado{J: z.IntN(len(o.Recibo.Tareas)), A: z.IntN(hace.Campana.Intentos)}
				}
				otro := libro.Tocado{J: z.IntN(len(o.Recibo.Tareas)), A: z.IntN(hace.Campana.Intentos)}
				medidas := map[libro.Tocado]tipos.Revision{} // cada intento es como es, lo mire quien lo mire
				mira := func(q libro.Tocado) (tipos.Revision, int64) {
					q.Puntos = 0
					i := o.Recibo.Tareas[q.J]
					v, ya := medidas[q]
					if !ya {
						v = mide(estilo, int(i.N[q.A]), i.W[q.A])
						medidas[q] = v
					}
					return v, i.W[q.A]
				}
				solo := estilo == repetitivo && t > desde && z.IntN(20) > 0 // a este no lo mira casi nadie
				quien := rg.Repasan(az, o, cuenta, pesos, activos)
				if z.IntN(4) == 0 {
					quien = append(quien, nodos[z.IntN(len(nodos))].Dir()) // y otro al que quizá no le tocaba, o el mismo otra vez
				}
				for _, d := range quien {
					if solo || z.IntN(6) == 0 {
						continue
					}
					for _, y := range nodos {
						if y.Dir() != d {
							continue
						}
						v, w := mira(q)
						donde, dice := q, sale(v, w)
						lp := lpDe(v)
						switch repasa[d] {
						case callado:
							continue
						case vago:
							for i := range lp {
								lp[i] = 255
							}
							v = redfalsa.Medida(v.N, w, libro.Bien)
							v.Lp, dice = sobre.B64.EncodeToString(lp), sale(v, w)
						case mentiroso:
							dice, v = alReves(v, w)
						case exagerado:
							dice = peor(dice)
						case justo:
							falta := 15*len(lp) + 255 + z.IntN(2)
							for i := range lp {
								k := min(falta, int(lp[i]))
								lp[i], falta = lp[i]-byte(k), falta-k
							}
							v.Lp = sobre.B64.EncodeToString(lp)
						case estropeado:
							switch z.IntN(7) {
							case 6: // la evidencia entera, por debajo de la de los tramos
								v.SumaW = max(0, v.SumaE-2)
							case 0:
								donde = otro
							case 1:
								dice = libro.SinDatos
							case 2:
								dice = []string{libro.Bien, libro.Duda, libro.Mal}[z.IntN(3)]
							case 3:
								v.N, v.Lp = v.N+1, sobre.B64.EncodeToString(append(lp, 200))
							case 4:
								v.SumaE = v.SumaE * 3 / 5
							case 5:
								for i := range lp {
									lp[i] = byte(z.IntN(256))
								}
								v.Lp = sobre.B64.EncodeToString(lp)
							}
						default: // dos ordenadores honrados no miden exactamente lo mismo
							for i := range lp {
								lp[i] += byte(z.IntN(5))
							}
							v.Lp = sobre.B64.EncodeToString(lp)
						}
						poner(r.Repasar(y.K, tipos.TDictamen, o, donde.J, donde.A, dice, v), rg.InicioTurno(t+2)*1000)
					}
				}
				for i, k := range r.Arbitros {
					if solo || z.IntN(6) < 2+i+mirones {
						continue
					}
					for _, donde := range [][]libro.Tocado{{q}, {q}, {q}, {q}, {otro}, {q, otro}, {q, q}}[z.IntN(7)] {
						v, w := mira(donde)
						dice := sale(v, w)
						switch z.IntN(12) {
						case 0, 1:
							dice, v = alReves(v, w)
						case 2:
							dice = []string{libro.Bien, libro.Duda, libro.Mal, libro.SinDatos}[z.IntN(4)]
						case 3:
							v.SumaM += int64(z.IntN(3))
						case 4, 5, 6:
							dice = peor(dice)
						}
						poner(r.Repasar(k, tipos.TArbitraje, o, donde.J, donde.A, dice, v), rg.InicioTurno(t+3)*1000)
					}
				}
				// Los puestos: casi siempre dicen lo mismo, y alguno no. Firma quien lo ocupaba a esa hora, el de antes o el de después.
				if solo || z.IntN(4) == 0 {
					continue
				}
				donde := []libro.Tocado{q, q, q, otro}[z.IntN(4)]
				v, w := mira(donde)
				dice := sale(v, w)
				if z.IntN(4) == 0 {
					dice, v = alReves(v, w)
				}
				ms := rg.InicioTurno(t+3) * 1000
				if z.IntN(3) == 0 {
					ms = despues * 1000
				}
				for _, p := range z.Perm(9)[:hablan] {
					d, u := dice, v
					switch z.IntN(24) {
					case 0:
						d, u = alReves(v, w)
					case 1:
						d = peor(dice)
					case 2:
						u.SumaM += int64(z.IntN(3))
					}
					l := sillas[p]
					k := l[0].k
					for _, x := range l {
						if x.desde <= ms/1000 {
							k = x.k
						}
					}
					if z.IntN(12) == 0 {
						k = l[z.IntN(len(l))].k
					}
					n := p + 1
					if z.IntN(30) == 0 {
						n = 1 + z.IntN(9)
					}
					poner(r.ArbitrarDe(k, n, o, donde.J, donde.A, d, u), ms)
				}
			}
		}
		// Preguntas pagadas.
		if z.IntN(2) == 0 {
			x, y := nodos[z.IntN(len(nodos))], nodos[z.IntN(len(nodos))]
			d := x.DirCuenta()
			if cargado[d] == nil {
				cargado[d], gastado[d] = new(big.Int).Mul(big.NewInt(int64(z.IntN(3000))), big.NewInt(1e14)), new(big.Int)
				if z.IntN(3) == 0 { // a veces ya había gastado parte; alguna vez, más de lo que dice la propuesta
					gastado[d].Mul(cargado[d], big.NewInt(int64(z.IntN(130)))).Quo(gastado[d], big.NewInt(100))
				}
				c.Cargado[sobre.Dir(d)], c.Gastado[sobre.Dir(d)] = cargado[d].String(), gastado[d].String()
			}
			var q [32]byte
			q[0] = byte(z.IntN(3))
			poner(redfalsa.Cerrar(x.Cuenta, tipos.TVale, tipos.Vale{V: 1, Red: r.Red.Contratos.Liquidador, Turno: t, Cuenta: sobre.Dir(d), Nodo: sobre.Dir(y.Dir()),
				Pregunta: hex.EncodeToString(q[:]), Fichas: int64(1 + z.IntN(900))}), (rg.InicioTurno(t+uint64(z.IntN(4)))+int64(z.IntN(3)))*1000)
		}
	}
	z.Shuffle(len(finales), func(i, j int) { finales[i], finales[j] = finales[j], finales[i] })
	var ensena *libro.Ensenanza
	if c.Ensenanza, ensena = ensenar(z3, nodos, op.Semilla); pf.Ensenar.Parte == 0 && z3.IntN(2) == 0 {
		c.Ensenanza, ensena = nil, nil // y si esa parte no existe, da igual que haya carrera
	}
	if ensena != nil {
		c.Ensenanza.Abrio, ensena.Puesto = laAbre(rand.New(rand.NewPCG(uint64(num), 13)), r, e, sillas, ensena.Nota != "")
	}
	if xs, h, ks, antes := aOtras(rand.New(rand.NewPCG(uint64(num), 11)), e, nodos, op.Semilla); len(xs) > 0 && !comoSinAspirantes {
		if ensena == nil {
			c.Ensenanza, ensena = &ensenanza{Unidades: map[string]int64{}}, &libro.Ensenanza{}
		}
		c.Ensenanza.Aspirantes, c.Ensenanza.Historia, c.Ensenanza.Ya, ensena.Aspirantes, ensena.Antes = xs, h, antes.Ya, ks, antes
	}
	k, err := rg.Cerrar(libro.Entrada{Ensenanza: ensena, Epoca: e, Finales: finales, Azar: r.Azar, Referencia: ref, UAnterior: c.UAnterior, Presupuesto: pres, Abierta: abierta,
		Cargado: func(d common.Address) *big.Int { return cargado[d] },
		Credito: func(d common.Address) *big.Int {
			if cargado[d] == nil {
				return nil
			}
			return new(big.Int).Sub(cargado[d], gastado[d])
		}})
	if err != nil {
		panic(err)
	}
	c.Resumen, c.Raiz, c.Motivo = string(k.Resumen), "0x"+hex.EncodeToString(k.Raiz[:]), k.Motivo
	return c, k, finales
}
