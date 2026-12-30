package motor

import (
	"context"
	"encoding/base64"
	"math"
	"math/bits"
	"sort"

	"colmena/interno/tipos"
)

// Claves públicas y fijas de la marca. Cualquiera puede buscarla, imitarla o quitarla.
const (
	claveA uint64 = 0x67c88665ad1b7f90
	claveB uint64 = 0x0fcdc375f8b20c90
)

func philox(c [4]uint32, k [2]uint32) [4]uint32 {
	for i := 0; i < 10; i++ {
		h0, l0 := bits.Mul32(0xD2511F53, c[0])
		h1, l1 := bits.Mul32(0xCD9E8D57, c[2])
		c = [4]uint32{h1 ^ c[1] ^ k[0], l1, h0 ^ c[3] ^ k[1], l0}
		k[0] += 0x9E3779B9
		k[1] += 0xBB67AE85
	}
	return c
}

func uClave(k uint64, c [4]int32, i int32) float64 {
	lo, hi := uint32(k), uint32(k>>32)
	s := philox([4]uint32{0x574D4358 ^ uint32(c[0]), 4 ^ uint32(c[1]), uint32(c[2]), uint32(c[3])}, [2]uint32{lo, hi})
	o := philox([4]uint32{uint32(i) >> 2, s[0], s[1], s[2]}, [2]uint32{lo ^ s[3], hi ^ 0x574D544B})
	return float64(float32((float64(o[i&3]>>8) + 1) / 16777217))
}

// gClave: ruido de la marca, depende de las 4 fichas anteriores.
func gClave(k uint64, c [4]int32, i int32) float64 { return -math.Log(-math.Log(uClave(k, c, i))) }

// gSemilla: ruido del trabajo, depende de la semilla pública, la posición y la ficha.
func gSemilla(sem int64, pos int, i int32) float64 {
	s := uint64(sem)
	var h uint32
	for _, k := range [4]uint32{uint32(s), uint32(s >> 32), uint32(pos), uint32(i)} {
		k *= 0xCC9E2D51
		k = bits.RotateLeft32(k, 15)
		k *= 0x1B873593
		h ^= k
		h = bits.RotateLeft32(h, 13)
		h = h*5 + 0xE6546B64
	}
	h ^= 16
	h ^= h >> 16
	h *= 0x85EBCA6B
	h ^= h >> 13
	h *= 0xC2B2AE35
	h ^= h >> 16
	u := float64(float32((float64(h) + 0.5) / 4294967296))
	return -math.Log(-math.Log1p(-u))
}

type contexto4 [4]int32

// ruido decide la fuente para una posición. vistos contiene los grupos de 4 fichas anteriores.
type ruido struct {
	m      Muestreo
	vistos map[contexto4]bool
	inicio int // fichas de la entrada
	n      int // fichas ya puestas (entrada + respuesta)
	ult    []int32
}

func nuevoRuido(m Muestreo, entrada []int32) *ruido {
	r := &ruido{m: m, vistos: map[contexto4]bool{}, inicio: len(entrada)}
	for _, f := range entrada {
		r.pon(f)
	}
	return r
}

// pon añade una ficha y recuerda el grupo de 4 que precedía a su posición.
func (r *ruido) pon(f int32) {
	if c, ok := r.contexto(); ok {
		r.vistos[c] = true
	}
	r.ult = append(r.ult, f)
	if len(r.ult) > 4 {
		r.ult = r.ult[1:]
	}
	r.n++
}

func (r *ruido) contexto() (contexto4, bool) {
	if len(r.ult) < 4 {
		return contexto4{}, false
	}
	return contexto4{r.ult[0], r.ult[1], r.ult[2], r.ult[3]}, true
}

func (r *ruido) fuente() (func(int32) float64, byte) {
	pos := r.n - 1
	c, ok := r.contexto()
	if !r.m.Marca || r.n-r.inicio < 4 || !ok || r.vistos[c] {
		return func(i int32) float64 { return gSemilla(r.m.Semilla, pos, i) }, 's'
	}
	k, l := claveA, byte('A')
	if math.Log(0.1)+gSemilla(r.m.Semilla, pos, 1) > math.Log(0.9)+gSemilla(r.m.Semilla, pos, 0) {
		k, l = claveB, 'B'
	}
	return func(i int32) float64 { return gClave(k, c, i) }, l
}

type candidato struct {
	id   int32
	z, g float64
}

// candidatos aplica temperatura, fichas prohibidas, corte min_p y límite k.
func candidatos(ops []Paso, m Muestreo, prohibidas map[int32]bool, temp float64) ([]candidato, float64) {
	cs := make([]candidato, 0, len(ops))
	mx := math.Inf(-1)
	for _, o := range ops {
		if prohibidas[o.ID] || math.IsNaN(o.L) || math.IsInf(o.L, 0) {
			continue
		}
		z := o.L / temp
		cs = append(cs, candidato{id: o.ID, z: z})
		mx = math.Max(mx, z)
	}
	corte := mx + math.Log(float64(max(m.MinPMil, 1))/1000)
	if m.MinPMil == 0 {
		corte = math.Inf(-1)
	}
	d := cs[:0]
	for _, c := range cs {
		if c.z >= corte {
			d = append(d, c)
		}
	}
	sort.Slice(d, func(i, j int) bool { return d[i].z > d[j].z || d[i].z == d[j].z && d[i].id < d[j].id })
	if len(d) > m.K {
		d = d[:m.K]
	}
	return d, corte
}

const tempExamenMil = 250 // escala de medida cuando se elige siempre la opción más probable

// escalaMil es la temperatura con la que se mide, en milésimas.
func escalaMil(tMil int) int64 {
	if tMil == 0 {
		return tempExamenMil
	}
	return int64(tMil)
}

// evidencia de una ficha: 1 − Σp² entre las opciones que podían salir. Vale 0 si solo cabía una, porque
// acertar ahí no demuestra que se haya usado la IA. La suman igual quien escribe y quien repasa. total es
// la suma de pesos, contando 1 la opción más probable.
func evidencia(cs []candidato) (w, total float64) {
	var sq float64
	for _, c := range cs {
		q := math.Exp(c.z - cs[0].z)
		total += q
		sq += q * q
	}
	if total > 0 {
		w = 1 - sq/(total*total)
	}
	return w, total
}

// tramos suma la evidencia que cuenta para cobrar: por tramos, con un tope por posición en cada uno.
type tramos struct {
	Cerrados float64 `json:"cerrados"`
	Abierto  float64 `json:"abierto"`
	N        int     `json:"n"` // posiciones del tramo abierto
}

func (t *tramos) pon(w float64) {
	t.Abierto += w
	if t.N++; t.N == tipos.PosicionesTramo {
		*t = tramos{Cerrados: t.total()}
	}
}

func (t *tramos) total() float64 {
	return t.Cerrados + math.Min(t.Abierto, float64(t.N*tipos.TopePorPosicion)/1000)
}

// elegir da la siguiente ficha entre los candidatos, que vienen de más a menos probable.
func elegir(cs []candidato, m Muestreo, r *ruido) (int32, bool) {
	if len(cs) == 0 {
		return 0, false
	}
	if m.TMil == 0 {
		return cs[0].id, true
	}
	g, _ := r.fuente()
	mejor, mv := cs[0].id, math.Inf(-1)
	for _, c := range cs {
		if v := c.z + g(c.id); v > mv || v == mv && c.id < mejor {
			mejor, mv = c.id, v
		}
	}
	return mejor, true
}

// enBucle: lo último que se ha escrito es un bloque de hasta 24 fichas repetido hasta llenar al menos 96.
func enBucle(f []int32) bool {
	for b := 1; b <= 24; b++ {
		v := (95 + b) / b * b // las repeticiones enteras que hacen falta para llegar a 96
		if len(f) < v {
			continue
		}
		u, igual := f[len(f)-v:], true
		for i := b; i < v && igual; i++ {
			igual = u[i] == u[i-b]
		}
		if igual {
			return true
		}
	}
	return false
}

// Base une un modelo (Opciones) con el muestreo público. La usan el motor real y el falso.
type Base struct {
	Ops        Opciones
	Fin        map[int32]bool
	Prohibidas map[int32]bool
}

func conjunto(v []int32) map[int32]bool {
	m := make(map[int32]bool, len(v))
	for _, x := range v {
		m[x] = true
	}
	return m
}

func NuevaBase(o Opciones, fin, prohibidas []int32) Base {
	return Base{Ops: o, Fin: conjunto(fin), Prohibidas: conjunto(prohibidas)}
}

// Generar produce fichas hasta el final. La ficha de fin no se incluye en la respuesta, pero su evidencia
// sí cuenta: quien repasa también comprueba que tocaba terminar.
func (b Base) Generar(ctx context.Context, p Peticion, cada func(int32)) (Respuesta, error) {
	r := nuevoRuido(p.Muestreo, p.Entrada)
	temp := float64(escalaMil(p.Muestreo.TMil)) / 1000
	todas := append(make([]int32, 0, len(p.Entrada)+p.MaxFichas), p.Entrada...)
	ini := len(p.Entrada)
	var ev tramos
	acabar := func(fin string, err error) (Respuesta, error) {
		return Respuesta{Fichas: todas[ini:], Fin: fin, W: mil(ev.total())}, err
	}
	for len(todas)-ini < p.MaxFichas {
		if err := ctx.Err(); err != nil {
			return acabar("cancelado", err)
		}
		ops, err := b.Ops.Siguientes(ctx, todas)
		if err != nil {
			return acabar("cancelado", err)
		}
		cs, _ := candidatos(ops, p.Muestreo, b.Prohibidas, temp)
		w, _ := evidencia(cs)
		ev.pon(w)
		f, ok := elegir(cs, p.Muestreo, r)
		if !ok || b.Fin[f] {
			return acabar("eog", nil)
		}
		todas = append(todas, f)
		r.pon(f)
		if cada != nil {
			cada(f)
		}
		if enBucle(todas[ini:]) {
			return acabar("bucle", nil)
		}
	}
	return acabar("largo", nil)
}

func mil(x float64) int64 { return int64(math.Round(x * 1000)) }

// Una opción que para un ordenador queda justo dentro de la lista, para otro puede quedar justo fuera, y con el
// ruido a favor parecería que se ha saltado la mejor. Por eso la desviación solo se mide contra las que están
// algo dentro, y los saltos y los finales, contra las que lo están claramente. mejora/comun/muestreo.py hace lo mismo.
const (
	holguraSuma  = 0.5
	holguraSalto = 1.5
)

// hueco es lo que le falta a una elección para llegar a la mejor. Infinito si ni siquiera era una opción.
func hueco(mejor, suya float64) float64 {
	if math.IsInf(suya, -1) {
		return math.Inf(1)
	}
	return math.Max(0, mejor-suya)
}

// Avance es un repaso a medias: por dónde va y lo que lleva sumado. Con él se sigue otro rato, u otro día, y sale
// lo mismo que de una vez. Solo sirve para la misma petición y la misma respuesta.
type Avance struct {
	Hechas  int     `json:"hechas"` // posiciones ya miradas
	SumaM   float64 `json:"suma_m"`
	SumaW   float64 `json:"suma_w"`
	MaxD    float64 `json:"max_d"`
	Tramos  tramos  `json:"tramos"`
	Lp      []byte  `json:"lp,omitempty"`
	Marca   string  `json:"marca,omitempty"`
	Guardar func()  `json:"-"` // se llama cada PosicionesTramo posiciones; puede ser nil
}

func (v *Avance) hecha() {
	if v.Hechas++; v.Hechas%tipos.PosicionesTramo == 0 && v.Guardar != nil {
		v.Guardar()
	}
}

// Revisar repite la cuenta de cada ficha con el modelo propio y mide cuánto se aleja. Si la respuesta trae un avance,
// sigue desde ahí y lo va poniendo al día: aunque se corte, lo hecho queda en él.
func (b Base) Revisar(ctx context.Context, p Peticion, resp Respuesta) (tipos.Revision, error) {
	m := p.Muestreo
	temp := float64(escalaMil(m.TMil)) / 1000
	r := nuevoRuido(m, p.Entrada)
	todas := append(append(make([]int32, 0, len(p.Entrada)+len(resp.Fichas)+1), p.Entrada...), resp.Fichas...)
	ini := len(p.Entrada)
	fichas := resp.Fichas
	pasos := len(fichas)
	if resp.Fin == "eog" {
		pasos++ // también se comprueba que tocaba terminar
	}
	v := resp.Avance
	if v == nil {
		v = &Avance{}
	}
	if v.Hechas < 0 || v.Hechas > pasos || len(v.Lp) != min(v.Hechas, len(fichas)) { // no es de esta respuesta
		*v = Avance{Guardar: v.Guardar}
	}
	for _, f := range fichas[:min(v.Hechas, len(fichas))] {
		r.pon(f)
	}
	for ; v.Hechas < pasos; v.hecha() {
		t := v.Hechas
		ops, err := b.Ops.Siguientes(ctx, todas[:ini+t])
		if err != nil {
			return tipos.Revision{}, err
		}
		cs, corte := candidatos(ops, m, b.Prohibidas, temp)
		var g func(int32) float64
		if m.TMil == 0 {
			g = func(int32) float64 { return 0 }
		} else {
			g, _ = r.fuente()
		}
		w, suma := evidencia(cs)
		v.SumaW += w
		v.Tramos.pon(w)
		mejor := math.Inf(-1)                  // de las que están algo dentro
		clara, cual := math.Inf(-1), int32(-1) // de las que están claramente dentro
		for i, c := range cs {
			if i > 0 && c.z < corte+holguraSuma {
				break // vienen de más a menos probable
			}
			v := c.z + g(c.id)
			mejor = math.Max(mejor, v)
			if v > clara && (i == 0 || c.z >= corte+holguraSalto) {
				clara, cual = v, c.id
			}
		}
		if t == len(fichas) {
			// Dijo que terminaba aquí: el fin debía ser la elección, con tolerancia.
			suya := math.Inf(-1)
			for _, o := range ops {
				if b.Fin[o.ID] {
					suya = math.Max(suya, o.L/temp+g(o.ID))
				}
			}
			salto := hueco(clara, suya)
			if salto > 1 {
				v.Marca = "fin"
			}
			v.SumaM += math.Min(1, hueco(mejor, suya))
			v.MaxD = math.Max(v.MaxD, math.Min(salto, 1000))
			continue
		}
		a := fichas[t]
		za, suya := math.Inf(-1), math.Inf(-1)
		for _, o := range ops {
			if o.ID == a {
				za = o.L / temp
				suya = za + g(a)
				break
			}
		}
		salto := hueco(clara, suya)
		mm := math.Min(1, hueco(mejor, suya))
		if b.Prohibidas[a] || za < corte-holguraSalto {
			mm = 1
			if b.Prohibidas[a] {
				v.Marca = "prohibida"
			}
		}
		if b.Fin[cual] && salto > 1 && v.Marca == "" {
			v.Marca = "fin" // debía terminar y siguió
		}
		v.SumaM += mm
		v.MaxD = math.Max(v.MaxD, math.Min(salto, 1000))
		pr := 0.0
		if suma > 0 {
			pr = math.Min(1, math.Exp(za-cs[0].z)/suma)
		}
		v.Lp = append(v.Lp, byte(math.Round(255*pr)))
		r.pon(a)
	}
	marca := v.Marca
	if marca == "" && v.MaxD > 3 {
		marca = "salto"
	}
	return tipos.Revision{N: len(fichas), SumaM: mil(v.SumaM), SumaW: mil(v.SumaW), SumaE: mil(v.Tramos.total()), MaxD: mil(v.MaxD),
		Lp: base64.RawURLEncoding.EncodeToString(v.Lp), Marca: marca, Dicha: resp.W}, nil
}

// saltoImposible, en milésimas: quien elige entre sus propias opciones no se aleja tanto de las de otro
// ordenador. Entre dos honrados, lo más que se ha medido es 4,17, una vez en 26.459 fichas; lo siguiente, 0,43.
const saltoImposible = 8000

// Veredicto aplica la tabla de spec/MOTOR.md (sección 6). Solo usa enteros: con los mismos números, todos
// llegan al mismo. Vale la primera línea que se cumple. Con poca evidencia no hay desviación media que
// medir, y se mira el total.
func Veredicto(v tipos.Revision, tMil int, u tipos.Umbrales) string {
	t := escalaMil(tMil)
	m, w, d := v.SumaM, v.SumaW, v.MaxD
	e, dicha := v.SumaE, v.Dicha // sin nada declarado, dicha es negativa y no acusa
	total, r := m*t/1000*t/1000, int64(0)
	if w > 0 {
		r = m * 1000 / w * t / 1000 * t / 1000
	}
	mucha := w >= u.MinW
	switch {
	case d*t/1000 > saltoImposible, mucha && r > u.RMal, !mucha && total > 2000+w/5, dicha > e*5/4+500:
		return "mal"
	case mucha && r > u.RBien, !mucha && total > 500+w*8/100, d > u.SaltoD, v.Marca != "", dicha > e*105/100+300:
		return "duda"
	}
	return "bien"
}
