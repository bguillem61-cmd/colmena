// Package cuadernos guarda las soluciones buenas de cada carrera que la red ha comprobado, escritas en texto (mejora/enjambre/cuaderno_comun.py). Lo que aprende una IA solo le sirve a ella; esto lo puede estudiar
// cualquiera: si la red cambia de modelo, el siguiente no empieza de cero.
//
// Los hace cada servidor con los registros que tiene, antes de borrarlos, y las puertas se los copian unas a otras. Su nombre es el sha256 de su contenido. Que lo que dicen sea verdad no lo garantiza ninguna
// puerta: quien lo baja fabrica otra vez cada ejercicio y corrige cada solución («red cuaderno»).
package cuadernos

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
)

const (
	MaxFichero   = 8 << 20 // el de la carrera del 30 de diciembre, con 1.500 soluciones, son 4,9 MB, y 0,9 comprimido
	maxTodos     = 300 << 20
	maxGuardados = 1000
	porSemana    = 4  // de otras puertas: la de la IA de la red y las de las tres aspirantes que se examinan
	porVuelta    = 20 // los que se bajan de una vez
	maxRespuesta = 1 << 20
)

// Cuaderno es lo que se dice de uno.
type Cuaderno struct {
	Semana     uint32 `json:"semana"`
	Carrera    string `json:"carrera"`
	Aspirante  string `json:"aspirante,omitempty"` // a qué IA se enseñaba; vacío, la de siempre
	Modelo     string `json:"modelo"`              // quién escribió las soluciones
	Sha256     string `json:"sha256"`
	Soluciones int    `json:"soluciones"`
	Ejercicios int    `json:"ejercicios"`
	Bytes      int64  `json:"bytes"`
}

// Respuesta de GET /v1/cuadernos.
type Respuesta struct {
	Cuadernos []Cuaderno `json:"cuadernos"`
}

var reSha = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (c Cuaderno) mal(hoy uint32) error {
	if !reSha.MatchString(c.Sha256) || !reSha.MatchString(c.Carrera) || c.Aspirante != "" && !reSha.MatchString(c.Aspirante) || len(c.Modelo) > 200 || c.Bytes <= 0 || c.Bytes > MaxFichero || c.Soluciones <= 0 || c.Semana > hoy {
		return errors.New("lo que dice de un cuaderno no puede ser")
	}
	return nil
}

type guardado struct {
	Cuaderno
	Ocupa  int64 `json:"ocupa"`            // en el disco van comprimidos: así caben cinco veces más
	Propio bool  `json:"propio,omitempty"` // hecho aquí, con los registros de la carrera
}

// Guarda son los que tiene una puerta.
type Guarda struct {
	Dir      string // vacía: no se guarda ninguno
	HTTP     *http.Client
	Puertas  func() []string // de cuáles se copian
	Hoy      func() uint32   // la semana en la que se está
	Registro *slog.Logger

	mu   sync.Mutex
	m    map[string]guardado // por su sha256
	tope int64               // solo para pruebas; 0 = maxTodos
}

func (g *Guarda) hoy() uint32 {
	if g.Hoy == nil {
		return math.MaxUint32
	}
	return g.Hoy()
}

func (g *Guarda) ruta(sha string) string { return filepath.Join(g.Dir, sha+".jsonl.gz") }

// Abrir lee los que quedaron de otra vez.
func (g *Guarda) Abrir() error {
	g.m = map[string]guardado{}
	if g.Dir == "" {
		return nil
	}
	if err := os.MkdirAll(g.Dir, 0o755); err != nil {
		return err
	}
	l, _ := filepath.Glob(filepath.Join(g.Dir, "*.json"))
	for _, f := range l {
		var c guardado
		b, err := os.ReadFile(f)
		if err == nil {
			err = json.Unmarshal(b, &c)
		}
		if i, e := os.Stat(g.ruta(c.Sha256)); err != nil || filepath.Base(f) != c.Sha256+".json" || e != nil || i.Size() != c.Ocupa {
			os.Remove(f) // se cortó mientras se guardaba
			continue
		}
		g.m[c.Sha256] = c
	}
	return nil
}

// Poner guarda uno. propio: lo ha hecho este servidor, y de esa carrera ya no se admite el de nadie más.
func (g *Guarda) Poner(c Cuaderno, b []byte, propio bool) error {
	c.Bytes = int64(len(b))
	if err := c.mal(g.hoy()); err != nil {
		return err
	}
	if sobre.ID(b) != c.Sha256 {
		return errors.New("no es ese cuaderno")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Dir == "" || !propio && !g.cabe(c) {
		return nil
	}
	z := enlace.Comprimir(b)
	x := guardado{c, int64(len(z)), propio}
	dice, err := json.Marshal(x)
	if err != nil {
		return err
	}
	// Lo que dice de él va detrás: si se corta en medio, al abrir no cuenta.
	if err := errors.Join(escribir(g.ruta(c.Sha256), z), escribir(filepath.Join(g.Dir, c.Sha256+".json"), dice)); err != nil {
		return err
	}
	g.m[c.Sha256] = x
	if propio {
		for sha, y := range g.m {
			if y.Carrera == c.Carrera && y.Semana == c.Semana && sha != c.Sha256 {
				g.quitar(sha)
			}
		}
	}
	g.hacerSitio()
	return nil
}

// cabe dice si se admite uno que ha dado otra puerta. Se llama con mu.
func (g *Guarda) cabe(c Cuaderno) bool {
	if _, ya := g.m[c.Sha256]; ya {
		return false
	}
	de, van := 0, c.Bytes
	for _, x := range g.m {
		if x.Propio || x.Semana >= c.Semana {
			van += x.Ocupa
		}
		if x.Semana == c.Semana {
			if x.Carrera == c.Carrera && x.Propio {
				return false
			}
			if !x.Propio {
				de++
			}
		}
	}
	return de < porSemana && van <= g.max() // si se fuera a tirar enseguida por viejo, se bajaría otra vez en cada vuelta
}

func (g *Guarda) max() int64 { return cmp.Or(g.tope, maxTodos) }

// hacerSitio tira los más viejos cuando ya no caben todos: antes los de otros que los de aquí, que son los que se sabe que son verdad. Se llama con mu.
func (g *Guarda) hacerSitio() {
	l := g.orden()
	slices.SortStableFunc(l, func(a, b guardado) int { return cmp.Compare(uno(b.Propio), uno(a.Propio)) })
	var van int64
	for i, x := range l {
		if van += x.Ocupa; van > g.max() || i >= maxGuardados {
			g.quitar(x.Sha256)
		}
	}
}

func uno(si bool) int {
	if si {
		return 1
	}
	return 0
}

func (g *Guarda) quitar(sha string) {
	delete(g.m, sha)
	os.Remove(filepath.Join(g.Dir, sha+".json"))
	os.Remove(g.ruta(sha))
}

// orden: el más nuevo, el primero. Se llama con mu.
func (g *Guarda) orden() []guardado {
	l := make([]guardado, 0, len(g.m))
	for _, x := range g.m {
		l = append(l, x)
	}
	slices.SortFunc(l, func(a, b guardado) int {
		return cmp.Or(cmp.Compare(b.Semana, a.Semana), strings.Compare(a.Sha256, b.Sha256))
	})
	return l
}

// Todos los que hay, el más nuevo el primero.
func (g *Guarda) Todos() []Cuaderno {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := []Cuaderno{}
	for _, x := range g.orden() {
		l = append(l, x.Cuaderno)
	}
	return l
}

// Fichero da uno por su sha256.
func (g *Guarda) Fichero(sha string) ([]byte, bool) {
	g.mu.Lock()
	_, hay := g.m[sha]
	g.mu.Unlock()
	if !hay {
		return nil, false
	}
	f, err := os.Open(g.ruta(sha))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := enlace.Descomprimir(f, MaxFichero)
	return b, err == nil
}

// Correr los copia de otras puertas hasta que se cancele ctx.
func (g *Guarda) Correr(ctx context.Context, cada time.Duration) {
	for ctx.Err() == nil {
		g.Copiar(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(cada/2 + rand.N(cada)):
		}
	}
}

// Copiar da una vuelta: pregunta a unas cuantas puertas y baja los que falten.
func (g *Guarda) Copiar(ctx context.Context) (n int) {
	if g.Dir == "" || g.Puertas == nil {
		return 0
	}
	puertas := slices.Clone(g.Puertas())
	rand.Shuffle(len(puertas), func(i, j int) { puertas[i], puertas[j] = puertas[j], puertas[i] })
	puertas = puertas[:min(len(puertas), 5)]
	for _, x := range De(ctx, g.HTTP, puertas) {
		g.mu.Lock()
		cabe := x.mal(g.hoy()) == nil && g.cabe(x.Cuaderno)
		g.mu.Unlock()
		if !cabe || n >= porVuelta || ctx.Err() != nil {
			continue
		}
		b, err := Bajar(ctx, g.HTTP, x.En, x.Sha256)
		if err == nil {
			err = g.Poner(x.Cuaderno, b, false)
		}
		if err != nil {
			g.Registro.Debug("no copio un cuaderno", "sha256", x.Sha256, "error", err)
			continue
		}
		n++
	}
	return n
}

// Visto es un cuaderno y en qué puertas está.
type Visto struct {
	Cuaderno
	En []string
}

// De junta los que dan unas cuantas puertas: primero los más nuevos y, de los de una semana, los que dan más. Una puerta que se los invente no puede hacer que se baje cualquier cantidad.
func De(ctx context.Context, h *http.Client, puertas []string) (r []Visto) {
	var mu sync.Mutex
	var w sync.WaitGroup
	m := map[Cuaderno]*Visto{}
	for _, u := range puertas[:min(len(puertas), 8)] {
		w.Go(func() {
			c, fin := context.WithTimeout(ctx, 20*time.Second)
			defer fin()
			var x Respuesta
			if _, err := enlace.Pedir(c, h, http.MethodGet, strings.TrimRight(u, "/")+"/v1/cuadernos", nil, &x, maxRespuesta); err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, y := range x.Cuadernos[:min(len(x.Cuadernos), maxGuardados)] {
				if y.mal(math.MaxUint32) != nil {
					continue
				}
				if m[y] == nil {
					m[y] = &Visto{Cuaderno: y}
				}
				m[y].En = append(m[y].En, u)
			}
		})
	}
	w.Wait()
	for _, v := range m {
		slices.Sort(v.En)
		r = append(r, *v)
	}
	slices.SortFunc(r, func(a, b Visto) int {
		return cmp.Or(cmp.Compare(b.Semana, a.Semana), cmp.Compare(len(b.En), len(a.En)), strings.Compare(a.Sha256, b.Sha256))
	})
	deUna, van := map[uint32]int{}, int64(0)
	return slices.DeleteFunc(r, func(v Visto) bool {
		deUna[v.Semana]++
		if deUna[v.Semana] > 2*porSemana || van+v.Bytes > maxTodos {
			return true
		}
		van += v.Bytes
		return false
	})
}

// Bajar pide uno a esas puertas, por orden, hasta que una dé el de verdad: el que tiene ese sha256.
func Bajar(ctx context.Context, h *http.Client, puertas []string, sha string) ([]byte, error) {
	err := errors.New("no lo tiene ninguna puerta")
	for _, u := range puertas {
		c, fin := context.WithTimeout(ctx, time.Minute)
		var b []byte
		_, e := enlace.Pedir(c, h, http.MethodGet, strings.TrimRight(u, "/")+"/v1/cuadernos/"+sha, nil, &b, MaxFichero+1)
		fin()
		if e == nil && sobre.ID(b) == sha {
			return b, nil
		}
		err = fmt.Errorf("%s: %w", u, cmp.Or(e, errors.New("no es ese cuaderno: su contenido ha cambiado")))
	}
	return nil, err
}

func escribir(ruta string, b []byte) error {
	if err := os.WriteFile(ruta+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(ruta+".tmp", ruta)
}
