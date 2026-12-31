package examenes

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"

	"github.com/ethereum/go-ethereum/common"
)

// Corregido es lo que sale de un examen: lo que mejora el modelo, en milésimas de punto, o por qué no vale.
type Corregido struct {
	NoVale  string  `json:"no_vale,omitempty"`
	Mejora  int64   `json:"mejora"`
	Antes   float64 `json:"antes"` // aciertos de cada cien
	Despues float64 `json:"despues"`
	// Lo mismo en lo que nadie practica, comparado con el modelo tal como lo dejó quien lo hizo; el de una aspirante, con la IA de la red. Si baja claramente, la mejora es cero.
	FueraAntes   float64 `json:"fuera_antes,omitempty"`
	FueraDespues float64 `json:"fuera_despues,omitempty"`
	Empeora      bool    `json:"empeora,omitempty"`
	// Supera es, de una aspirante, cuánto supera a la IA de la red, en milésimas de punto. Entonces Mejora es lo que ha mejorado desde aquello de lo que partió, sin pasar de ahí.
	Supera int64 `json:"supera,omitempty"`
}

// Guarda son los exámenes de las últimas semanas que tiene un servidor con puestos. La comparten todos los suyos.
//
// Entran pocos: solo los de quien ha salido en el sorteo y ya le ha tocado, uno por cuenta, firmado y del tamaño que toca. Los de los demás no se leen.
type Guarda struct {
	dir string
	red perfil.Red
	reg *slog.Logger

	abre    sync.Mutex // un examen abierto a la vez
	mu      sync.Mutex
	semanas map[uint32]*Semana
	envian  map[string]*envio // quién está mandando el suyo ahora mismo, o esperando a que se le abra

	// Los de cada aspirante van en su propia guarda, dentro de esta: así ninguna tapa ni borra los de otra. Lo que ocupa sitio en la memoria se cuenta entre todas.
	otras  map[string]*Guarda // por el nombre de la aspirante. Solo en la de la red
	dentro *Guarda            // la de la red, en las de las aspirantes
}

// Semana es lo que se sabe del examen de una semana.
type Semana struct {
	Encargo Encargo     `json:"encargo"`
	Azar    string      `json:"azar"`  // el de su ronda
	Orden   []string    `json:"orden"` // cuentas, por el orden del sorteo
	Tengo   []*Recibido `json:"tengo"`
}

// Recibido es un examen que está aquí.
type Recibido struct {
	Firmado
	Visto int64      `json:"visto"`          // cuándo llegó, en milésimas
	Nota  *Corregido `json:"nota,omitempty"` // lo que sale de él, cuando se ha corregido
}

const semanasGuardadas = 4

// NuevaGuarda abre la carpeta de un servidor.
func NuevaGuarda(dir string, red perfil.Red, reg *slog.Logger) *Guarda {
	g := &Guarda{dir: dir, red: red, reg: reg, semanas: map[uint32]*Semana{}, envian: map[string]*envio{}, otras: map[string]*Guarda{}}
	l, _ := os.ReadDir(filepath.Join(dir, deAspirantes))
	for _, x := range l {
		if enlace.EsID(x.Name()) {
			g.Para(x.Name())
		}
	}
	return g.leer()
}

const deAspirantes = "aspirantes"

// Para una aspirante, su guarda; «» es la de la IA de la red.
func (g *Guarda) Para(aspirante string) *Guarda {
	if aspirante == "" {
		return g
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.otras[aspirante] == nil {
		x := &Guarda{dir: filepath.Join(g.dir, deAspirantes, aspirante), red: g.red, reg: g.reg.With("aspirante", aspirante[:min(12, len(aspirante))]), semanas: map[uint32]*Semana{}, dentro: g}
		g.otras[aspirante] = x.leer()
	}
	return g.otras[aspirante]
}

// La de una aspirante, si ya la hay. Lo que nombran otros se busca con esta: Para la abriría.
func (g *Guarda) La(aspirante string) (*Guarda, bool) {
	if aspirante == "" {
		return g, true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	x, hay := g.otras[aspirante]
	return x, hay
}

// Guardas son esta y las de las aspirantes, por orden de su nombre.
func (g *Guarda) Guardas() []*Guarda {
	g.mu.Lock()
	defer g.mu.Unlock()
	l := []*Guarda{g}
	for _, a := range slices.Sorted(maps.Keys(g.otras)) {
		l = append(l, g.otras[a])
	}
	return l
}

// Olvidar los exámenes de aspirantes de hace muchas semanas: de una que ya no se examina no llega ninguno nuevo que los quite.
func (g *Guarda) Olvidar(semana uint32) {
	for _, x := range g.Guardas()[1:] {
		x.mu.Lock()
		x.quitar(semana)
		x.mu.Unlock()
	}
}

// quitar los de las semanas que ya no se guardan. Con mu tomado.
func (g *Guarda) quitar(semana uint32) {
	for v := range g.semanas {
		if v+semanasGuardadas <= semana {
			delete(g.semanas, v)
			os.RemoveAll(g.carpeta(v))
		}
	}
}

// laDeTodas es la que lleva la cuenta de lo que se está abriendo y de lo que está llegando.
func (g *Guarda) laDeTodas() *Guarda {
	if g.dentro != nil {
		return g.dentro
	}
	return g
}

// leer lo que haya en su carpeta.
func (g *Guarda) leer() *Guarda {
	l, _ := filepath.Glob(filepath.Join(g.dir, "*", "semana.json"))
	for _, f := range l {
		var s Semana
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &s) != nil || s.Encargo.vale() != nil {
			continue // se vuelve a calcular, y los exámenes se le piden a los demás
		}
		s.Tengo = slices.DeleteFunc(s.Tengo, func(r *Recibido) bool { _, err := os.Stat(g.ruta(s.Encargo.Semana, r.Cuenta)); return err != nil })
		g.semanas[s.Encargo.Semana] = &s
	}
	return g
}

func (g *Guarda) carpeta(semana uint32) string {
	return filepath.Join(g.dir, strconv.FormatUint(uint64(semana), 10))
}
func (g *Guarda) ruta(semana uint32, cuenta string) string {
	return filepath.Join(g.carpeta(semana), cuenta+".jsonl.gz")
}

// guardar deja en el disco lo que se sabe de una semana. Con mu tomado.
func (g *Guarda) guardar(s *Semana) error {
	b, err := json.Marshal(s)
	if err == nil {
		err = os.MkdirAll(g.carpeta(s.Encargo.Semana), 0o700)
	}
	if err == nil {
		err = escribir(filepath.Join(g.carpeta(s.Encargo.Semana), "semana.json"), b)
	}
	return err
}

func escribir(ruta string, b []byte) error {
	err := os.WriteFile(ruta+".nuevo", b, 0o600)
	if err == nil {
		err = os.Rename(ruta+".nuevo", ruta)
	}
	return err
}

// Poner lo que se examina de una semana. Si ya estaba lo mismo, no hace nada. Si estaba otra cosa, es que faltaba alguna carrera cuando se miró, y los exámenes que hubiera de aquello se olvidan.
func (g *Guarda) Poner(e Encargo, az [32]byte, unidades map[common.Address]int64) error {
	if err := e.vale(); err != nil {
		return err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.semanas[e.Semana]; s != nil {
		if s.Encargo == e {
			return nil
		}
		delete(g.semanas, e.Semana)
		if err := os.RemoveAll(g.carpeta(e.Semana)); err != nil {
			return err
		}
	}
	s := &Semana{Encargo: e, Azar: hex.EncodeToString(az[:]), Orden: []string{}, Tengo: []*Recibido{}}
	for _, c := range Orden(az, e, unidades) {
		s.Orden = append(s.Orden, dir(c))
	}
	if err := g.guardar(s); err != nil {
		return err
	}
	g.semanas[e.Semana] = s
	g.quitar(e.Semana)
	return nil
}

// De una semana, una copia de lo que se sabe. ok es falso si aquí no está abierta.
func (g *Guarda) De(semana uint32) (s Semana, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.semanas[semana]
	if x == nil {
		return s, false
	}
	return x.copia(), true
}

func (s *Semana) copia() Semana {
	r := *s
	r.Tengo = make([]*Recibido, 0, len(s.Tengo))
	for _, x := range s.Tengo {
		y := *x
		r.Tengo = append(r.Tengo, &y)
	}
	return r
}

// Todas las semanas abiertas aquí, de la más nueva a la más vieja.
func (g *Guarda) Todas() (l []Semana) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, s := range g.semanas {
		l = append(l, s.copia())
	}
	slices.SortFunc(l, func(a, b Semana) int { return int(b.Encargo.Semana) - int(a.Encargo.Semana) })
	return l
}

// AzarDe la ronda de una semana.
func (s Semana) AzarDe() (az [32]byte) {
	hex.Decode(az[:], []byte(s.Azar))
	return az
}

// Lugar de una cuenta en el sorteo de esa semana, desde 0; -1 si no salió.
func (s Semana) Lugar(cuenta string) int { return slices.Index(s.Orden, strings.ToLower(cuenta)) }

// Vale dice si ese examen se ha corregido y vale.
func (r *Recibido) Vale() bool { return r.Nota != nil && r.Nota.NoVale == "" }

// Mejores son los exámenes buenos que hay, por el orden del sorteo.
func (s Semana) Mejores() (l []*Recibido) {
	for _, r := range s.Tengo {
		if r.Vale() {
			l = append(l, r)
		}
	}
	slices.SortFunc(l, func(a, b *Recibido) int { return s.Lugar(a.Cuenta) - s.Lugar(b.Cuenta) })
	return l
}

// Cierre dice qué exámenes entran en la nota de esa semana a una hora (Unix), o nada si todavía hay que esperar a alguno. Los tres primeros del sorteo, en cuanto estén. Pasado su plazo, los tres
// mejor puestos que haya. Y cuando ya no queda más tiempo, dos; a una aspirante, ni entonces.
func (s Semana) Cierre(p Plazos, ahora int64) []*Recibido {
	l := s.Mejores()
	primeros, minimo := min(PorTanda, len(s.Orden)), s.Encargo.Minimo()
	switch {
	case len(l) >= minimo && len(l) >= primeros && s.Lugar(l[primeros-1].Cuenta) == primeros-1: // con dos que enseñen, los dos
	case ahora >= p.Abre+p.Tanda && len(l) >= PorTanda:
	case ahora >= p.Cierra && len(l) >= minimo:
	default:
		return nil
	}
	return l[:min(len(l), PorTanda)]
}

// Faltan dice cuántos exámenes que valgan faltan para que haya nota, cuando ya se ha acabado el plazo de los primeros a los que se llamó. Antes, 0: es pronto para decirlo.
func (s Semana) Faltan(p Plazos, ahora int64) int {
	if ahora < p.Abre+p.Tanda {
		return 0
	}
	return max(s.Encargo.Minimo()-len(s.Mejores()), 0)
}

// Abiertos dice si ya se puede enseñar lo que contestó cada uno. Antes no: quien no ha acabado el suyo lo copiaría.
func (s Semana) Abiertos(p Plazos, ahora int64) bool {
	n := 0
	for _, r := range s.Tengo {
		if i := s.Lugar(r.Cuenta); i >= 0 && i < PorTanda {
			n++
		}
	}
	return ahora >= p.Abre+p.Tanda || n >= min(PorTanda, len(s.Orden))
}

// Rechazo es por qué no se admite un examen.
type Rechazo struct {
	Estado  int
	Codigo  string
	Detalle string
}

func (r *Rechazo) Error() string { return r.Detalle }

func no(estado int, codigo, detalle string) error { return &Rechazo{estado, codigo, detalle} }

// LeToca mira si a esa cuenta le toca examinar esa semana y todavía no lo ha hecho. holgura son los puestos de más que se admiten: otro servidor puede haber contado un repaso que aquí no está.
func (g *Guarda) LeToca(semana uint32, cuenta string, ahora int64, holgura int) (Encargo, error) {
	s, ok := g.De(semana)
	if !ok {
		return Encargo{}, no(http.StatusNotFound, "semana", "Aquí no hay ningún examen de esa semana.")
	}
	n := s.Encargo.Llamados(PlazosDe(g.red, semana), ahora)
	switch i := s.Lugar(cuenta); {
	case i < 0:
		return Encargo{}, no(http.StatusForbidden, "sorteo", "Esa cuenta no ha salido en el sorteo de quién examina esa semana.")
	case n == 0 || i >= n+holgura:
		return Encargo{}, no(http.StatusForbidden, "turno", "A esa cuenta todavía no le toca examinar, o ya es tarde.")
	case slices.ContainsFunc(s.Tengo, func(r *Recibido) bool { return r.Cuenta == strings.ToLower(cuenta) }):
		return Encargo{}, no(http.StatusConflict, "repetido", "Aquí ya está el examen de esa cuenta.")
	}
	return s.Encargo, nil
}

// Recibir guarda el examen de alguien a quien le toca. b va comprimido.
func (g *Guarda) Recibir(semana uint32, f Firmado, b []byte, ahora int64) error {
	f.Cuenta = strings.ToLower(f.Cuenta)
	e, err := g.LeToca(semana, f.Cuenta, ahora, PorTanda)
	if err != nil {
		return err
	}
	if err := f.Es(e); err != nil {
		return no(http.StatusForbidden, "firma", mayuscula(err.Error())+".")
	}
	abre := &g.laDeTodas().abre
	abre.Lock() // abiertos ocupan mucho: de uno en uno
	defer abre.Unlock()
	x, err := Abrir(b)
	if err == nil {
		err = Revisar(e, f, x)
	}
	if err != nil {
		return no(http.StatusUnprocessableEntity, "examen", mayuscula(err.Error())+".")
	}
	z := Comprimir(x) // comprimido aquí: lo que venga detrás no se guarda
	if len(z) > MaxComprimido {
		return no(http.StatusRequestEntityTooLarge, "tamano", "El examen ocupa demasiado: los demás puestos no lo podrían copiar.")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.semanas[semana]
	if s == nil || slices.ContainsFunc(s.Tengo, func(r *Recibido) bool { return r.Cuenta == f.Cuenta }) {
		return nil // ha llegado dos veces a la vez
	}
	if err := escribir(g.ruta(semana, f.Cuenta), z); err != nil {
		return err
	}
	s.Tengo = append(s.Tengo, &Recibido{Firmado: f, Visto: time.Now().UnixMilli()})
	if err := g.guardar(s); err != nil {
		return err
	}
	g.reg.Info("ha llegado un examen de la semana", "semana", semana, "cuenta", f.Cuenta, "lugar", s.Lugar(f.Cuenta)+1, "kb", len(b)>>10)
	return nil
}

func mayuscula(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// Leer da un examen que está aquí, abierto.
func (g *Guarda) Leer(semana uint32, cuenta string) ([]byte, error) {
	b, err := os.ReadFile(g.ruta(semana, strings.ToLower(cuenta)))
	if err != nil {
		return nil, err
	}
	return Abrir(b)
}

// Corregir pone nota a los que todavía no la tienen.
func (g *Guarda) Corregir(ctx context.Context, corregir func(ctx context.Context, az [32]byte, l [][]byte) ([]Corregido, error)) error {
	var fallos []error
	for _, s := range g.Todas() {
		var cuentas []string
		var l [][]byte
		for _, r := range s.Tengo {
			if r.Nota != nil || len(l) == PorTanda { // de tres en tres: cada uno puede ocupar muchos MB
				continue
			}
			b, err := g.Leer(s.Encargo.Semana, r.Cuenta)
			if err != nil {
				fallos = append(fallos, err)
				continue
			}
			cuentas, l = append(cuentas, r.Cuenta), append(l, b)
		}
		if len(l) == 0 {
			continue
		}
		cs, err := corregir(ctx, s.AzarDe(), l)
		if err != nil && len(l) > 1 && ctx.Err() == nil { // que uno malo no deje sin nota a los demás: de uno en uno
			for i := range l {
				if c, e := corregir(ctx, s.AzarDe(), l[i:i+1]); e == nil && len(c) == 1 {
					fallos = append(fallos, g.apuntar(s.Encargo.Semana, cuentas[i], c[0]))
				}
			}
		}
		if err != nil {
			fallos = append(fallos, fmt.Errorf("no puedo corregir los exámenes de la semana %d: %w", s.Encargo.Semana, err))
			continue
		}
		for i, c := range cs {
			fallos = append(fallos, g.apuntar(s.Encargo.Semana, cuentas[i], c))
		}
	}
	return errors.Join(fallos...)
}

// Corregida dice qué salió de un examen que ya se ha corregido aquí, por su sha256 y el azar de sus preguntas. También los de las aspirantes.
func (g *Guarda) Corregida(az [32]byte, sha string) (Corregido, bool) {
	for _, x := range g.Guardas() {
		if c, ya := x.corregida(az, sha); ya {
			return c, true
		}
	}
	return Corregido{}, false
}

func (g *Guarda) corregida(az [32]byte, sha string) (Corregido, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, s := range g.semanas {
		for _, r := range s.Tengo {
			if r.Sha256 == sha && r.Nota != nil && s.AzarDe() == az {
				return *r.Nota, true
			}
		}
	}
	return Corregido{}, false
}

func (g *Guarda) apuntar(semana uint32, cuenta string, c Corregido) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.semanas[semana]
	if s == nil {
		return nil
	}
	for _, r := range s.Tengo {
		if r.Cuenta == cuenta {
			r.Nota = &c
			if c.NoVale != "" {
				g.reg.Warn("un examen no vale", "semana", semana, "cuenta", cuenta, "porque", c.NoVale)
			} else {
				g.reg.Info("examen corregido", "semana", semana, "cuenta", cuenta, "antes", c.Antes, "despues", c.Despues, "mejora_milesimas", c.Mejora, "supera_milesimas", c.Supera, "fuera_antes", c.FueraAntes, "fuera_despues", c.FueraDespues)
			}
			if c.Empeora {
				g.reg.Warn("según un examen, con lo aprendido la IA contesta peor en lo que nadie practica: por eso su mejora es cero", "semana", semana, "cuenta", cuenta, "antes", c.FueraAntes, "ahora", c.FueraDespues)
			}
		}
	}
	return g.guardar(s)
}

// --- Por la puerta ---

// EnLista es lo que enseña un puesto del examen de una semana.
type EnLista struct {
	Encargo Encargo   `json:"encargo"`
	Azar    string    `json:"azar"`
	Orden   []string  `json:"orden"`
	Abre    int64     `json:"abre"`
	Tanda   int64     `json:"tanda"`
	Tope    int64     `json:"tope"`
	Tengo   []Firmado `json:"tengo"`
	Abierto bool      `json:"abierto"` // si ya se puede leer lo que contestó cada uno
}

// Lista es GET /v1/examenes.
type Lista struct {
	Examenes []EnLista `json:"examenes"`
}

// La que se pide: la de la red o, con «?aspirante=», la de una. Si no la hay, una vacía.
func (g *Guarda) laQuePide(r *http.Request) *Guarda {
	if x, hay := g.La(r.URL.Query().Get("aspirante")); hay {
		return x
	}
	return &Guarda{red: g.red, dentro: g}
}

// Rutas son las de un puesto. hora es la de la red.
func (g *Guarda) Rutas(m *http.ServeMux, hora func() int64) {
	m.HandleFunc("GET /v1/examenes", func(w http.ResponseWriter, _ *http.Request) {
		l := Lista{Examenes: []EnLista{}}
		var todas []Semana
		for _, x := range g.Guardas() {
			todas = append(todas, x.Todas()...)
		}
		for _, s := range todas {
			p := PlazosDe(g.red, s.Encargo.Semana)
			if hora() >= p.Tope {
				continue
			}
			x := EnLista{Encargo: s.Encargo, Azar: s.Azar, Orden: s.Orden, Abre: p.Abre, Tanda: p.Tanda, Tope: p.Tope, Tengo: []Firmado{}, Abierto: s.Abiertos(p, hora())}
			for _, r := range s.Tengo {
				f := r.Firmado
				if !x.Abierto { // con ella, cualquiera puede empezar una entrega a su nombre en otro puesto
					f.Firma = ""
				}
				x.Tengo = append(x.Tengo, f)
			}
			l.Examenes = append(l.Examenes, x)
		}
		responder(w, http.StatusOK, l)
	})
	m.HandleFunc("POST /v1/examenes/{semana}", func(w http.ResponseWriter, r *http.Request) {
		g := g.laQuePide(r)
		n, err := strconv.ParseUint(r.PathValue("semana"), 10, 32)
		if err != nil {
			fallar(w, no(http.StatusBadRequest, "semana", "Esa semana no se entiende."))
			return
		}
		q := r.URL.Query()
		f := Firmado{Cuenta: strings.ToLower(q.Get("cuenta")), Sha256: q.Get("sha256"), Firma: q.Get("firma")}
		e, err := g.LeToca(uint32(n), f.Cuenta, hora(), PorTanda) // antes de leer nada
		if err == nil {
			if fallo := f.Es(e); fallo != nil {
				err = no(http.StatusForbidden, "firma", mayuscula(fallo.Error())+".")
			}
		}
		if err != nil {
			fallar(w, err)
			return
		}
		este, hay := g.laDeTodas().mandando(f.Cuenta, http.NewResponseController(w))
		if !hay {
			fallar(w, no(http.StatusTooManyRequests, "espera", "Este puesto está abriendo otros exámenes. Prueba dentro de un rato."))
			return
		}
		defer g.laDeTodas().acaba(f.Cuenta, este)
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxComprimido))
		g.laDeTodas().entero(este)
		if err != nil {
			fallar(w, no(http.StatusRequestEntityTooLarge, "tamano", "El examen no ha llegado entero, u ocupa demasiado."))
			return
		}
		if err := g.Recibir(uint32(n), f, b, hora()); err != nil {
			fallar(w, err)
			return
		}
		responder(w, http.StatusOK, map[string]string{"sha256": f.Sha256})
	})
	m.HandleFunc("GET /v1/examenes/{semana}/{cuenta}", func(w http.ResponseWriter, r *http.Request) {
		g := g.laQuePide(r)
		n, _ := strconv.ParseUint(r.PathValue("semana"), 10, 32)
		s, ok := g.De(uint32(n))
		cuenta := strings.ToLower(r.PathValue("cuenta"))
		if !ok || !slices.ContainsFunc(s.Tengo, func(x *Recibido) bool { return x.Cuenta == cuenta }) {
			fallar(w, no(http.StatusNotFound, "no_esta", "Este puesto no tiene ese examen."))
			return
		}
		if !s.Abiertos(PlazosDe(g.red, uint32(n)), hora()) {
			fallar(w, no(http.StatusForbidden, "cerrado", "Todavía hay quien está contestando: se podrá leer cuando acaben los primeros."))
			return
		}
		// Del disco a la línea, sin pasar entero por la memoria: lo puede pedir cualquiera, y muchos a la vez.
		x, err := os.Open(g.ruta(uint32(n), cuenta))
		if err != nil {
			fallar(w, no(http.StatusNotFound, "no_esta", "Este puesto no tiene ese examen."))
			return
		}
		defer x.Close()
		i, err := x.Stat()
		if err != nil {
			fallar(w, err)
			return
		}
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30*time.Second + time.Duration(i.Size()/50_000)*time.Second))
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Length", strconv.FormatInt(i.Size(), 10))
		io.Copy(w, x)
	})
}

// envio es un examen que está llegando, o que ya ha llegado y espera a que se abra: todo ese rato ocupa memoria.
type envio struct {
	c      *http.ResponseController
	entero bool
}

// aLaVez son los que se admiten llegando o esperando, entre todas las cuentas: 16 MB cada uno.
const aLaVez = 4

// mandando le hace sitio a una cuenta. Cada una, uno cada vez hasta que se acaba con él: si todavía estaba llegando, lo de antes se corta; si ya se está abriendo, no se coge otro.
func (g *Guarda) mandando(cuenta string, c *http.ResponseController) (*envio, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	x := g.envian[cuenta]
	if x != nil && x.entero || x == nil && len(g.envian) >= aLaVez {
		return nil, false
	}
	if x != nil {
		x.c.SetReadDeadline(time.Now())
	}
	y := &envio{c: c}
	g.envian[cuenta] = y
	c.SetReadDeadline(time.Now().Add(15 * time.Minute)) // con una línea de casa, unos megas tardan
	return y, true
}

func (g *Guarda) entero(x *envio) { g.mu.Lock(); defer g.mu.Unlock(); x.entero = true }

func (g *Guarda) acaba(cuenta string, x *envio) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.envian[cuenta] == x {
		delete(g.envian, cuenta)
	}
}

func responder(w http.ResponseWriter, estado int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(estado)
	w.Write(b)
}

func fallar(w http.ResponseWriter, err error) {
	var r *Rechazo
	if !errors.As(err, &r) {
		r = &Rechazo{http.StatusInternalServerError, "fallo", "Este puesto no ha podido guardarlo."}
	}
	responder(w, r.Estado, map[string]string{"error": r.Codigo, "detalle": r.Detalle})
}
