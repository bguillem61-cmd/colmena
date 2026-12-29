package motor

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"colmena/interno/tipos"
)

// Herramienta de calibración. Graba las opciones que da cada motor sobre las mismas respuestas y
// después, sin volver a calcular nada, compara cualquier par y cualquier trampa.
//
//	MOTOR_MEDIR=carpeta  dónde guardar y leer
//	MOTOR_PLAN="nombre=opción,opción;…"  qué hacer, por orden (ver TestRealMedir)

type secuencia struct {
	Nombre  string
	Entrada []int32
	M       Muestreo
	Max     int
	R       Respuesta
	Texto   string
}

type grabacion struct {
	Config string
	Info   Info
	Segs   float64
	Pasos  map[string][][]Paso // por secuencia y posición
}

var preguntasMedida = []string{
	"Escribe un cuento corto sobre una panadera que encuentra un mapa dentro de una barra de pan.",
	"Explica a una persona mayor cómo se hace una videollamada, paso a paso y sin palabras raras.",
	"Un tren sale a las 9:15 y tarda 2 horas y 50 minutos. Otro sale a las 10:05 y tarda 1 hora y 45 minutos. ¿Cuál llega antes y por cuánto? Razónalo.",
	"Dame ideas originales para aprovechar el pan duro y explica dos recetas.",
	"¿Por qué el cielo es azul de día y rojizo al atardecer?",
	"Escribe una carta al ayuntamiento para pedir más árboles en mi calle.",
	"Inventa el reglamento de una biblioteca donde los libros eligen a sus lectores.",
	"Compara vivir en un pueblo y vivir en una ciudad, con ventajas e inconvenientes.",
}

func guardaJSON(t testing.TB, ruta string, v any) {
	b, err := json.Marshal(v)
	if err == nil {
		err = os.WriteFile(ruta, b, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func leeSecuencias(t testing.TB, ruta string) []secuencia {
	b, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatal(err)
	}
	var s []secuencia
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

type grabador struct {
	Opciones
	pasos [][]Paso
}

func (g *grabador) Siguientes(ctx context.Context, f []int32) ([]Paso, error) {
	o, err := g.Opciones.Siguientes(ctx, f)
	g.pasos = append(g.pasos, o)
	return o, err
}

// TestRealMedir ejecuta el plan. Cada tramo: nombre=clave:valor,clave:valor
//
//	motor:carpeta      otra carpeta del motor        modelo:ruta   otro fichero de modelo
//	hilos:n            otro número de hilos          primeras:n    solo las n primeras secuencias
//	escribe:fichero    crea secuencias nuevas        sobre:fichero graba sobre esas secuencias
//	fichas:n t:mil marca:1 desde:n                   para escribir
//	textos:fichero     en vez de escribir, copia los textos de otras secuencias
//	lotes:1            sin memoria: cada paso se calcula entero de una vez
//	previo:1           antes de cada una, otra conversación con el mismo principio
func TestRealMedir(t *testing.T) {
	dir, plan := os.Getenv("MOTOR_MEDIR"), os.Getenv("MOTOR_PLAN")
	if dir == "" || plan == "" {
		t.Skip("faltan MOTOR_MEDIR y MOTOR_PLAN")
	}
	base, _ := real(t)
	ctx := context.Background()
	for _, tramo := range strings.Split(plan, ";") {
		nombre, resto, ok := strings.Cut(strings.TrimSpace(tramo), "=")
		if !ok {
			continue
		}
		op := map[string]string{}
		for _, x := range strings.Split(resto, ",") {
			k, v, _ := strings.Cut(x, ":")
			op[k] = v
		}
		num := func(k string, d int) int {
			if op[k] != "" {
				fmt.Sscan(op[k], &d)
			}
			return d
		}
		cfg := base
		if op["motor"] != "" {
			cfg.Carpeta = op["motor"]
		}
		if op["modelo"] != "" {
			i, err := os.Stat(op["modelo"])
			if err != nil {
				t.Fatal(err)
			}
			cfg.Modelo, cfg.Manifiesto.Modelo.Bytes = op["modelo"], i.Size()
			cfg.Manifiesto.Modelo.Sha256 = strings.TrimSpace(leeTexto(op["modelo"] + ".sha256"))
		}
		cfg.Hilos = num("hilos", 0)
		m, err := AbrirLlamaCtx(ctx, cfg)
		if err != nil {
			t.Fatal(nombre, ": ", err)
		}
		ini := time.Now()
		g := grabacion{Config: nombre, Info: m.Info(), Pasos: map[string][][]Paso{}}
		n := 0
		if f := op["escribe"]; f != "" {
			var ss []secuencia
			var textos []secuencia
			if op["textos"] != "" { // textos escritos por otro modelo, pasados a fichas de este
				textos = leeSecuencias(t, filepath.Join(dir, op["textos"]))
			}
			for i, q := range preguntasMedida {
				if i < num("desde", 0) || i >= num("desde", 0)+num("primeras", 99) {
					continue
				}
				e, err := Entrada(ctx, m, cfg.Manifiesto, []Mensaje{{"usuario", q}})
				if err != nil {
					t.Fatal(err)
				}
				s := secuencia{Nombre: fmt.Sprintf("%s-%d", nombre, i), Entrada: e, Max: num("fichas", 200), M: muestreo(cfg.Manifiesto, int64(1000+i), op["marca"] == "1")}
				s.M.TMil = num("t", s.M.TMil)
				m.previas, m.reusar = m.previas[:0], false
				r := &grabador{Opciones: m}
				b := NuevaBase(r, cfg.Manifiesto.Fin, cfg.Manifiesto.Prohibidas)
				if textos == nil {
					s.R, err = b.Generar(ctx, Peticion{e, s.Max, s.M}, nil)
				} else if i < len(textos) {
					s.R.Fin = "eog"
					if s.R.Fichas, err = m.Fichas(ctx, textos[i].Texto); err == nil {
						_, err = b.Revisar(ctx, Peticion{e, 4000, s.M}, s.R)
					}
				} else {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				s.Texto, _ = m.Texto(ctx, s.R.Fichas)
				g.Pasos[s.Nombre] = r.pasos
				n += len(r.pasos)
				ss = append(ss, s)
			}
			guardaJSON(t, filepath.Join(dir, f), ss)
		}
		if f := op["sobre"]; f != "" {
			ss := leeSecuencias(t, filepath.Join(dir, f))
			for _, s := range ss[:min(len(ss), num("primeras", len(ss)))] {
				if op["corta"] != "" {
					s.R.Fichas, s.R.Fin = s.R.Fichas[:min(len(s.R.Fichas), num("corta", 0))], "largo"
				}
				var ops Opciones = m
				m.previas, m.reusar = m.previas[:0], false
				if op["previo"] == "1" {
					if _, err := m.Siguientes(ctx, append(slices.Clone(s.Entrada[:len(s.Entrada)-9]), 236746, 236746, 236746)); err != nil {
						t.Fatal(err)
					}
					m.previas, m.reusar = m.previas[:0], true
				}
				if op["lotes"] == "1" {
					ops = sinMemoria{m}
				}
				r := &grabador{Opciones: ops}
				b := NuevaBase(r, cfg.Manifiesto.Fin, cfg.Manifiesto.Prohibidas)
				if _, err := b.Revisar(ctx, Peticion{s.Entrada, s.Max, s.M}, s.R); err != nil {
					t.Fatal(err)
				}
				g.Pasos[s.Nombre] = r.pasos
				n += len(r.pasos)
			}
		}
		g.Segs = time.Since(ini).Seconds()
		w, err := os.Create(filepath.Join(dir, nombre+".gob"))
		if err != nil {
			t.Fatal(err)
		}
		if err := gob.NewEncoder(w).Encode(g); err != nil {
			t.Fatal(err)
		}
		w.Close()
		t.Logf("%s: %d posiciones en %.0f s (%.1f por segundo), memoria máxima %s", nombre, n, g.Segs, float64(n)/g.Segs, memoriaPico(m.proc.cmd.Process.Pid))
		m.Cerrar()
		fmt.Fprintf(os.Stderr, "%s %s hecho en %.0f s\n", time.Now().Format("15:04:05"), nombre, time.Since(ini).Seconds())
	}
}

// memoriaPico: lo más que ha ocupado un proceso, según Linux.
func memoriaPico(pid int) string {
	for _, l := range strings.Split(leeTexto(fmt.Sprintf("/proc/%d/status", pid)), "\n") {
		if v, ok := strings.CutPrefix(l, "VmHWM:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return "?"
}

func leeTexto(r string) string { b, _ := os.ReadFile(r); return string(b) }

// sinMemoria obliga a calcular toda la entrada de una vez en cada paso.
type sinMemoria struct{ m *Llama }

func (s sinMemoria) Siguientes(ctx context.Context, f []int32) ([]Paso, error) {
	s.m.previas = s.m.previas[:0]
	return s.m.Siguientes(ctx, f)
}

// --- análisis, sin motor ---

type grabadas struct {
	pasos [][]Paso
	ini   int
}

func (g grabadas) Siguientes(_ context.Context, f []int32) ([]Paso, error) {
	i := len(f) - g.ini
	if i >= len(g.pasos) {
		return nil, fmt.Errorf("posición %d sin grabar", i)
	}
	return g.pasos[i], nil
}

func rMil(v tipos.Revision, tMil int) float64 {
	if v.SumaW == 0 {
		return 0
	}
	t := float64(tMil) / 1000
	return t * t * float64(v.SumaM) / float64(v.SumaW) * 1000
}

func cuantil(x []float64, q float64) float64 {
	if len(x) == 0 {
		return math.NaN()
	}
	i := int(math.Ceil(q*float64(len(x)))) - 1
	return x[max(0, min(len(x)-1, i))]
}

func leeGrabaciones(t testing.TB, dir string) map[string]grabacion {
	l, _ := filepath.Glob(filepath.Join(dir, "*.gob"))
	r := map[string]grabacion{}
	for _, f := range l {
		w, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		var g grabacion
		if err := gob.NewDecoder(w).Decode(&g); err != nil {
			t.Fatal(f, err)
		}
		w.Close()
		r[g.Config] = g
	}
	return r
}

// posicion guarda lo que ven en un mismo punto quien escribe (a) y quien repasa (b).
type posicion struct {
	a, b     []candidato
	corte, w float64
	zb       map[int32]float64
}

func posiciones(a, b [][]Paso, ma, mb Muestreo, proh map[int32]bool) []posicion {
	r := make([]posicion, 0, len(a))
	tb := float64(mb.TMil) / 1000
	for i := range a {
		p := posicion{zb: map[int32]float64{}}
		p.a, _ = candidatos(slices.Clone(a[i]), ma, proh, float64(ma.TMil)/1000)
		p.b, p.corte = candidatos(slices.Clone(b[i]), mb, proh, tb)
		if len(p.a) == 0 || len(p.b) == 0 {
			continue
		}
		p.a, p.b = slices.Clone(p.a), slices.Clone(p.b)
		for _, o := range b[i] {
			p.zb[o.ID] = o.L / tb
		}
		var s, sq float64
		for _, c := range p.b {
			q := math.Exp(c.z - p.b[0].z)
			s += q
			sq += q * q
		}
		p.w = 1 - sq/(s*s)
		r = append(r, p)
	}
	return r
}

// simula una respuesta de n posiciones seguidas: el que escribe usa sus números y el que repasa los
// suyos. Devuelve la suma de márgenes, la evidencia y el mayor margen. Es la cuenta de Base.Revisar.
func simula(ps []posicion, mismaSemilla bool, n int, rnd *rand.Rand) (sm, sw, md float64) {
	d0 := rnd.IntN(len(ps))
	sem := rnd.Int64()
	sem2 := sem
	if !mismaSemilla {
		sem2 = rnd.Int64()
	}
	for k := range n {
		p := &ps[(d0+k)%len(ps)]
		el, mv := p.a[0].id, math.Inf(-1)
		for _, c := range p.a {
			if v := c.z + gSemilla(sem, k, c.id); v > mv {
				el, mv = c.id, v
			}
		}
		mejor, clara := math.Inf(-1), math.Inf(-1)
		for j, c := range p.b {
			v := c.z + gSemilla(sem2, k, c.id)
			if j == 0 || c.z >= p.corte+holguraSuma {
				mejor = math.Max(mejor, v)
			}
			if j == 0 || c.z >= p.corte+holguraSalto {
				clara = math.Max(clara, v)
			}
		}
		sw += p.w
		za, esta := p.zb[el]
		suya := math.Inf(-1)
		if esta {
			suya = za + gSemilla(sem2, k, el)
		}
		if !esta || za < p.corte-holguraSalto {
			sm++
		} else {
			sm += math.Min(1, hueco(mejor, suya))
		}
		md = math.Max(md, math.Min(1000, hueco(clara, suya)))
	}
	return sm, sw, md
}

func TestAnalizarMedidas(t *testing.T) {
	dir := os.Getenv("MOTOR_ANALIZAR")
	if dir == "" {
		t.Skip("falta MOTOR_ANALIZAR")
	}
	man := leerManifiesto(t, "gemma-4-e2b")
	proh := conjunto(man.Prohibidas)
	g := leeGrabaciones(t, dir)
	var nombres []string
	for n := range g {
		nombres = append(nombres, n)
	}
	sort.Strings(nombres)
	fichs, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	fmt.Println("=== respuestas de verdad, repasadas con cada configuración (R en milésimas)")
	for _, f := range fichs {
		for _, s := range leeSecuencias(t, f) {
			for _, n := range nombres {
				p, ok := g[n].Pasos[s.Nombre]
				if !ok {
					continue
				}
				r := s.R
				if len(p) < len(r.Fichas) {
					r = Respuesta{Fichas: r.Fichas[:len(p)], Fin: "largo", W: tipos.SinDicha}
				}
				b := NuevaBase(grabadas{p, len(s.Entrada)}, man.Fin, man.Prohibidas)
				ver := func(m Muestreo, r Respuesta) string {
					v, err := b.Revisar(context.Background(), Peticion{s.Entrada, s.Max, m}, r)
					if err != nil {
						return err.Error()
					}
					return fmt.Sprintf("R=%5.1f w=%4.1f maxd=%.2f %s/%s", rMil(v, m.TMil), float64(v.SumaW)/1000, float64(v.MaxD)/1000, Veredicto(v, m.TMil, man.Umbrales), v.Marca)
				}
				otra, t07 := s.M, s.M
				otra.Semilla += 77
				t07.TMil = 700
				corta := Respuesta{Fichas: r.Fichas[:len(r.Fichas)*6/10], Fin: "eog", W: tipos.SinDicha}
				cambio := Respuesta{Fichas: slices.Clone(r.Fichas), Fin: r.Fin, W: tipos.SinDicha}
				if len(cambio.Fichas) > 30 {
					i := len(cambio.Fichas) / 2
					for _, o := range p[i] { // la opción más probable que no es la escrita
						if o.ID != cambio.Fichas[i] && !proh[o.ID] {
							cambio.Fichas[i] = o.ID
							break
						}
					}
				}
				fmt.Printf("%-12s %-10s n=%3d %-5s | tal cual %s | otra semilla %s | dice T=0,7 %s | cortada %s | una cambiada %s\n",
					s.Nombre, n, len(r.Fichas), r.Fin, ver(s.M, r), ver(otra, r), ver(t07, r), ver(s.M, corta), ver(s.M, cambio))
			}
		}
	}
	fmt.Println("=== simulación sobre los números grabados: quien escribe → quien repasa")
	mu := Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K}
	rnd := rand.New(rand.NewPCG(1, 2))
	junta := func(a, b grabacion) (x, y [][]Paso) {
		for s, p := range a.Pasos {
			if q, ok := b.Pasos[s]; ok {
				n := min(len(p), len(q))
				x, y = append(x, p[:n]...), append(y, q[:n]...)
			}
		}
		return x, y
	}
	const veces = 3000
	fila := func(que string, a, b [][]Paso, ma, mb Muestreo) {
		if len(a) < 40 {
			return
		}
		var dif, prim float64
		for i := range a {
			if a[i][0].ID == b[i][0].ID {
				prim++
			}
			mp := map[int32]float64{}
			for _, o := range b[i] {
				mp[o.ID] = o.L
			}
			for _, o := range a[i] {
				if l, ok := mp[o.ID]; ok {
					dif += math.Exp(o.L) * math.Abs(o.L-l)
				}
			}
		}
		fmt.Printf("%-34s misma favorita %.1f %%, diferencia media %.4f\n", que, 100*prim/float64(len(a)), dif/float64(len(a)))
		ps := posiciones(a, b, ma, mb, proh)
		for _, n := range []int{100, 200, 512, 1600} {
			var rs, ds []float64
			bien, duda, mal := 0, 0, 0
			for range veces * 100 / n {
				sm, sw, md := simula(ps, ma.Semilla == mb.Semilla, n, rnd)
				v := tipos.Revision{SumaM: mil(sm), SumaW: mil(sw), MaxD: mil(md)}
				if md > 3 {
					v.Marca = "salto"
				}
				rs, ds = append(rs, rMil(v, mb.TMil)), append(ds, md)
				switch Veredicto(v, mb.TMil, man.Umbrales) {
				case "bien":
					bien++
				case "duda":
					duda++
				default:
					mal++
				}
			}
			sort.Float64s(rs)
			sort.Float64s(ds)
			c := float64(len(rs)) / 100
			fmt.Printf("   %4d fichas: R p1 %.1f, mediana %.1f, p99 %.1f, p99,9 %.1f, máx %.1f | margen p99 %.2f, máx %.2f | bien %.1f %% duda %.1f %% mal %.1f %%\n",
				n, cuantil(rs, .01), cuantil(rs, .5), cuantil(rs, .99), cuantil(rs, .999), rs[len(rs)-1], cuantil(ds, .99), ds[len(ds)-1], float64(bien)/c, float64(duda)/c, float64(mal)/c)
		}
	}
	ref, ok := g["base"]
	if !ok {
		t.Fatal("falta la grabación «base»")
	}
	for _, n := range nombres {
		if n != "base" {
			a, b := junta(g[n], ref)
			fila(n+" → base", a, b, mu, mu)
		}
	}
	if h, ok := g["haswell"]; ok {
		for _, n := range nombres {
			if n != "haswell" && n != "base" {
				a, b := junta(g[n], h)
				fila(n+" → haswell", a, b, mu, mu)
			}
		}
	}
	a, b := junta(ref, ref)
	otra, t07, t12 := mu, mu, mu
	otra.Semilla, t07.TMil, t12.TMil = 1, 700, 1200
	fila("otra semilla → base", a, b, otra, mu)
	fila("escribe con T 0,7 → base", a, b, t07, mu)
	fila("escribe con T 1,2 → base", a, b, t12, mu)
	// ¿Cuánta evidencia hace falta? Tramos cortados en cuanto la suman.
	pares := map[string][]posicion{"otra semilla": posiciones(a, b, mu, mu, proh)}
	for _, n := range nombres {
		if x, y := junta(g[n], ref); n != "base" && len(x) >= 300 {
			pares[n] = posiciones(x, y, mu, mu, proh)
		}
	}
	for _, n := range []string{"haswell", "unsloth", "dosbit", "otra semilla"} {
		ps := pares[n]
		if len(ps) == 0 {
			continue
		}
		for _, w := range []float64{3, 5, 8, 10, 15} {
			var rs []float64
			var largo int
			for range 20000 {
				d0, k, sm, sw := rnd.IntN(len(ps)), 0, 0.0, 0.0
				for ; sw < w; k++ {
					m, e, _ := simula(ps[(d0+k)%len(ps):(d0+k)%len(ps)+1], n != "otra semilla", 1, rnd)
					sm, sw = sm+m, sw+e
				}
				rs, largo = append(rs, 1000*sm/sw), largo+k
			}
			sort.Float64s(rs)
			fmt.Printf("evidencia %4.0f (unas %3d fichas) %-12s R p0,1 %.0f, p1 %.0f, mediana %.0f, p99 %.0f, p99,9 %.0f, máx %.0f; por encima de 200: %.2f %%\n",
				w, largo/20000, n, cuantil(rs, .001), cuantil(rs, .01), cuantil(rs, .5), cuantil(rs, .99), cuantil(rs, .999), rs[len(rs)-1], 100-float64(menores(rs, 200))/200)
		}
	}
	// Una sola ficha cambiada por la otra opción más probable: ¿qué margen deja?
	ps, d := pares["otra semilla"], []float64{}
	for range 20000 {
		p, sem, k := &ps[rnd.IntN(len(ps))], rnd.Int64(), rnd.IntN(4000)
		mejor, el := math.Inf(-1), int32(0)
		for _, c := range p.b {
			if v := c.z + gSemilla(sem, k, c.id); v > mejor {
				mejor, el = v, c.id
			}
		}
		if len(p.b) < 2 {
			d = append(d, 1000)
			continue
		}
		otra := p.b[0]
		if otra.id == el {
			otra = p.b[1]
		}
		d = append(d, mejor-(otra.z+gSemilla(sem, k, otra.id)))
	}
	sort.Float64s(d)
	fmt.Printf("una ficha cambiada por la siguiente más probable: margen mediano %.2f; mayor que 1: %.0f %%; que 2: %.0f %%; que 3: %.0f %%\n",
		cuantil(d, .5), 100-float64(menores(d, 1))/200, 100-float64(menores(d, 2))/200, 100-float64(menores(d, 3))/200)
}

// vuelta recorre los números grabados desde un sitio cualquiera, como si fueran los de una respuesta.
type vuelta struct {
	pasos   [][]Paso
	ini, d0 int
}

func (v vuelta) Siguientes(_ context.Context, f []int32) ([]Paso, error) {
	return v.pasos[(v.d0+len(f)-v.ini)%len(v.pasos)], nil
}

// TestHonradasGrabadas pasa por las reglas de verdad (Generar, Revisar y Veredicto) respuestas honradas:
// las escribe un ordenador con sus números grabados y las repasa otro con los suyos. Ninguna debería salir
// «mal» ni «duda». Además de contarlas dice lo que más se ha acercado cada una a los límites.
//
//	MOTOR_ANALIZAR=carpeta MOTOR_BASE=x64 go test ./interno/motor -run HonradasGrabadas -v
//
// MOTOR_BASE es la grabación con la que se comparan las demás; si no se dice, «base».
func TestHonradasGrabadas(t *testing.T) {
	dir := os.Getenv("MOTOR_ANALIZAR")
	if dir == "" {
		t.Skip("falta MOTOR_ANALIZAR")
	}
	nombre := os.Getenv("MOTOR_MANIFIESTO")
	if nombre == "" {
		nombre = "gemma-4-e2b"
	}
	base := os.Getenv("MOTOR_BASE")
	if base == "" {
		base = "base"
	}
	man := leerManifiesto(t, nombre)
	g := leeGrabaciones(t, dir)
	var configs []string
	for n, x := range g {
		if x.Info.Modelo == strings.ToLower(man.Modelo.Sha256) { // quien usa otro modelo no es honrado
			configs = append(configs, n)
		}
	}
	sort.Strings(configs)
	if !slices.Contains(configs, base) || len(configs) < 2 {
		t.Fatalf("hacen falta «%s» y otra grabación con el mismo modelo; hay %v", base, configs)
	}
	ctx := context.Background()
	dudas, malas, total := 0, 0, 0
	juzga := func(v tipos.Revision, tMil int) string {
		x := Veredicto(v, tMil, man.Umbrales)
		switch total++; x {
		case "duda":
			dudas++
		case "mal":
			malas++
		}
		return x
	}
	// Las respuestas que se escribieron de verdad, repasadas con cada configuración.
	fichs, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range fichs {
		for _, s := range leeSecuencias(t, f) {
			escribe, hay := g[base].Pasos[s.Nombre]
			if !hay || !strings.HasPrefix(s.Nombre, base) { // las escribió otro
				continue
			}
			for _, n := range configs {
				p, ok := g[n].Pasos[s.Nombre]
				if !ok {
					continue
				}
				r := s.R
				if len(p) < len(escribe) { // esa configuración solo grabó el principio
					r = Respuesta{Fichas: r.Fichas[:len(p)], Fin: "largo"}
				}
				pet := Peticion{s.Entrada, s.Max, s.M}
				suya, e1 := NuevaBase(grabadas{escribe, len(s.Entrada)}, man.Fin, man.Prohibidas).Revisar(ctx, pet, r)
				r.W = suya.SumaE
				v, e2 := NuevaBase(grabadas{p, len(s.Entrada)}, man.Fin, man.Prohibidas).Revisar(ctx, pet, r)
				if e1 != nil || e2 != nil {
					t.Fatal(e1, e2)
				}
				fmt.Printf("escrita de verdad %-8s repasa %-8s: %3d fichas, declara %6d, mide %6d, suma_m %4d, max_d %4d → %s\n", s.Nombre, n, v.N, r.W, v.SumaE, v.SumaM, v.MaxD, juzga(v, s.M.TMil))
			}
		}
	}
	rnd := rand.New(rand.NewPCG(11, 12))
	fmt.Println("simuladas con los números grabados; entre paréntesis, el límite que daría «duda»")
	for _, tMil := range []int{1000, 700, 0} {
		for _, par := range configs {
			var pa, pb [][]Paso
			for s, p := range g[par].Pasos {
				q := g[base].Pasos[s]
				n := min(len(p), len(q))
				pa, pb = append(pa, p[:n]...), append(pb, q[:n]...)
			}
			if slices.EqualFunc(pa, pb, slices.Equal) {
				if len(pa) > 0 && par != base && tMil == 1000 {
					fmt.Printf("%s da los mismos números que %s en %d posiciones: nada que comparar\n", par, base, len(pa))
				}
				continue
			}
			for _, vuelve := range []bool{false, true} {
				a, b, na, nb := pa, pb, par, base
				if vuelve {
					a, b, na, nb = pb, pa, nb, na
				}
				for _, largo := range []int{1, 3, 8, 20, 50, 120, 400} {
					cuenta, maxD, maxR, maxPoca, maxDicha, n := map[string]int{}, int64(0), int64(0), int64(0), int64(-1<<40), 90000/(largo+20)
					for range n {
						p := Peticion{Entrada: []int32{2, 5, 9}, MaxFichas: largo, Muestreo: Muestreo{TMil: tMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: rnd.Int64()}}
						d0 := rnd.IntN(len(a))
						r, e1 := NuevaBase(vuelta{a, 3, d0}, man.Fin, man.Prohibidas).Generar(ctx, p, nil)
						v, e2 := NuevaBase(vuelta{b, 3, d0}, man.Fin, man.Prohibidas).Revisar(ctx, p, r)
						if e1 != nil || e2 != nil {
							t.Fatal(e1, e2)
						}
						cuenta[juzga(v, tMil)]++
						e := escalaMil(tMil)
						if v.SumaW >= man.Umbrales.MinW {
							maxR = max(maxR, v.SumaM*1000/v.SumaW*e/1000*e/1000)
						} else {
							maxPoca = max(maxPoca, v.SumaM*e/1000*e/1000-v.SumaW*8/100)
						}
						maxD, maxDicha = max(maxD, v.MaxD), max(maxDicha, r.W-v.SumaE*105/100)
					}
					fmt.Printf("T %4d %-7s → %-7s %3d fichas: %5d respuestas, bien %5d, duda %4d, mal %d | max_d %4d (%d), R %2d (%d), total con poca evidencia %4d (500), declarado de más %6d (150)\n",
						tMil, na, nb, largo, n, cuenta["bien"], cuenta["duda"], cuenta["mal"], maxD, man.Umbrales.SaltoD, maxR, man.Umbrales.RBien, maxPoca, maxDicha)
				}
			}
		}
	}
	fmt.Printf("TOTAL: %d respuestas honradas: %d «duda» y %d «mal»\n", total, dudas, malas)
	if dudas+malas > 0 {
		t.Errorf("de %d respuestas honradas, %d salen «duda» y %d «mal»", total, dudas, malas)
	}
}

// TestDeteccionSimulada estima cuántas respuestas marcadas se detectan, con los números grabados.
func TestDeteccionSimulada(t *testing.T) {
	dir := os.Getenv("MOTOR_ANALIZAR")
	if dir == "" {
		t.Skip("falta MOTOR_ANALIZAR")
	}
	man := leerManifiesto(t, "gemma-4-e2b")
	proh := conjunto(man.Prohibidas)
	ref := leeGrabaciones(t, dir)["base"]
	var todos [][]Paso
	var ks []string
	for k := range ref.Pasos {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		todos = append(todos, ref.Pasos[k]...)
	}
	rnd := rand.New(rand.NewPCG(3, 4))
	for _, tm := range []int{500, 700, 1000} {
		cand := make([][]candidato, len(todos))
		for i, p := range todos {
			cand[i], _ = candidatos(slices.Clone(p), Muestreo{MinPMil: 100, K: 64}, proh, float64(tm)/1000)
		}
		for _, n := range []int{200, 400, 800} {
			const veces = 1000
			si := 0
			for range veces {
				var x float64
				d0 := rnd.IntN(len(todos))
				for k := range n {
					cs := cand[(d0+k)%len(todos)]
					c := contexto4{rnd.Int32(), rnd.Int32(), rnd.Int32(), rnd.Int32()}
					cl := claveA
					if rnd.Float64() < 0.1 {
						cl = claveB
					}
					el, mv := int32(0), math.Inf(-1)
					for _, o := range cs {
						if v := o.z + gClave(cl, c, o.id); v > mv {
							el, mv = o.id, v
						}
					}
					x += -0.9*math.Log1p(-uClave(claveA, c, el)) - 0.1*math.Log1p(-uClave(claveB, c, el))
				}
				if colaGamma(float64(n)/varianzaMarca, x/varianzaMarca) < maxAzarMarca {
					si++
				}
			}
			fmt.Printf("T=%.1f, %d fichas: se detecta el %.1f %%\n", float64(tm)/1000, n, 100*float64(si)/veces)
		}
	}
}

// TestFalsasAlarmas mide cuántos textos escritos por personas se dan por marcados. MOTOR_HUMANOS es
// una carpeta con ficheros .ids: listas de fichas hechas con el programa oficial llama-tokenize
// (--ids --no-bos --no-parse-special), que solo necesita el diccionario del modelo.
func TestFalsasAlarmas(t *testing.T) {
	dir := os.Getenv("MOTOR_HUMANOS")
	if dir == "" {
		t.Skip("falta MOTOR_HUMANOS")
	}
	l, _ := filepath.Glob(filepath.Join(dir, "*.ids"))
	total := map[int][]float64{}
	tam := []int{200, 400, 800}
	for _, f := range l {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var fi []int32
		if err := json.Unmarshal(b, &fi); err != nil {
			t.Fatal(f, err)
		}
		for _, n := range tam {
			var ps []float64
			for i := 0; i+n+4 <= len(fi); {
				fin := i + n + 4
				d := DetectarFichas(fi[i:fin])
				for d.Fichas < n && fin < len(fi) && fin-i < 2*n { // si hay repeticiones se alarga un poco
					fin = min(len(fi), fin+n-d.Fichas)
					d = DetectarFichas(fi[i:fin])
				}
				ps = append(ps, d.Azar)
				i = fin
			}
			total[n] = append(total[n], ps...)
			fmt.Printf("%-18s %d fichas: %5d textos; parecen marcados %d; azar < 0,01: %d; < 0,1: %d\n", strings.TrimSuffix(filepath.Base(f), ".ids"), n, len(ps), menores(ps, .001), menores(ps, .01), menores(ps, .1))
		}
	}
	for _, n := range tam {
		ps := total[n]
		c := 100 / float64(len(ps))
		fmt.Printf("TOTAL de personas, %d fichas: %d textos, falsas alarmas %d (%.3f %%); azar < 0,01: %.2f %%; < 0,1: %.2f %%\n", n, len(ps), menores(ps, .001), c*float64(menores(ps, .001)), c*float64(menores(ps, .01)), c*float64(menores(ps, .1)))
	}
}

// TestRealDetector busca la marca en respuestas marcadas de verdad (ficheros marca*.json de MOTOR_MEDIR).
func TestRealDetector(t *testing.T) {
	fs, _ := filepath.Glob(filepath.Join(os.Getenv("MOTOR_MEDIR"), "marca*.json"))
	if os.Getenv("MOTOR_MEDIR") == "" || len(fs) == 0 {
		t.Skip("faltan respuestas marcadas en MOTOR_MEDIR")
	}
	m, _ := abrirReal(t)
	for _, f := range fs {
		for _, s := range leeSecuencias(t, f) {
			de, err := Detectar(context.Background(), m, s.Texto)
			if err != nil {
				t.Fatal(err)
			}
			corto := DetectarFichas(s.R.Fichas[:min(204, len(s.R.Fichas))])
			fmt.Printf("%-12s T=%d %s %d fichas: desde el texto, %s (azar %.2g, cuentan %d); primeras 200, %s (azar %.2g, cuentan %d)\n", s.Nombre, s.M.TMil, s.R.Fin, len(s.R.Fichas), de.Respuesta, de.Azar, de.Fichas, corto.Respuesta, corto.Azar, corto.Fichas)
		}
	}
}

func menores(x []float64, l float64) (n int) {
	for _, v := range x {
		if v < l {
			n++
		}
	}
	return n
}
