package examenes

import (
	"bytes"
	"cmp"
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

	"colmena/interno/libro"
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

	acuerdos map[uint32]*Acuerdo // cómo va este servidor con los demás en qué se examina (acuerdo.go). Solo en la de la red

	// Los de cada aspirante van en su propia guarda, dentro de esta: así ninguna tapa ni borra los de otra. Lo que ocupa sitio en la memoria se cuenta entre todas.
	otras  map[string]*Guarda // por el nombre de la aspirante. Solo en la de la red
	dentro *Guarda            // la de la red, en las de las aspirantes
}

// Semana es lo que se sabe del examen de una semana.
type Semana struct {
	Encargo   Encargo     `json:"encargo"`
	Azar      string      `json:"azar"`      // el de su ronda
	Orden     []string    `json:"orden"`     // cuentas, por el orden del sorteo
	Conocidas int         `json:"conocidas"` // cuántas de ellas, de las primeras, van por tandas (Orden). Detrás, el relleno
	De        []string    `json:"de"`        // de qué fila salió cada una de las conocidas, o vacío (Orden)
	Tengo     []*Recibido `json:"tengo"`
	ConNota   bool        `json:"-"` // la cadena ya tiene su nota, aprobada o anunciada. Al arrancar se vuelve a mirar
}

// Recibido es un examen que está aquí.
type Recibido struct {
	Firmado
	Visto int64      `json:"visto"`           // cuándo llegó, en milésimas
	Nota  *Corregido `json:"nota,omitempty"`  // lo que sale de él, cuando se ha corregido
	Falla int        `json:"falla,omitempty"` // las veces que ha hecho fallar al programa que corrige
}

// maxFallos son las veces que se intenta corregir uno que hace fallar al programa. Después no vale: las notas esperan a que se corrija el que va antes, y con mandar uno así esperarían para siempre.
const maxFallos = 3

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
		if err != nil || json.Unmarshal(b, &s) != nil || s.Encargo.vale() != nil || s.Conocidas == 0 && len(s.Orden) > 0 || s.De == nil {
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

// Poner es Abrir con el sorteo de esa gente.
func (g *Guarda) Poner(e Encargo, az [32]byte, conocida []libro.DePuesto, esaSemana map[common.Address]int64) error {
	return g.Abrir(Sortea(e, az, conocida, esaSemana))
}

// Abrir el examen que se ha acordado de una semana. Si ya estaba lo mismo, no hace nada. Si estaba otra cosa, los exámenes que hubiera de aquello se olvidan: lo que ya se ha examinado de otra cosa no cuenta. Si lo que se examina es lo mismo y a quien le toca
// son otros, se cambia el sorteo, y de los exámenes se quedan los de quien sigue en él.
func (g *Guarda) Abrir(f Fijado) error {
	e := f.Encargo
	if err := e.vale(); err != nil {
		return err
	}
	n := &Semana{Encargo: e, Azar: f.Azar, Orden: append([]string{}, f.Orden...), Conocidas: f.Conocidas, De: append([]string{}, f.De...), Tengo: []*Recibido{}}
	g.mu.Lock()
	defer g.mu.Unlock()
	var sobran []*Recibido
	switch s := g.semanas[e.Semana]; {
	case s == nil:
	case s.Encargo != e || s.Azar != n.Azar:
		delete(g.semanas, e.Semana)
		if err := os.RemoveAll(g.carpeta(e.Semana)); err != nil {
			return err
		}
	case s.Es(e, n.Orden, n.Conocidas) && slices.Equal(s.De, n.De):
		return nil
	default:
		for _, r := range s.Tengo {
			if n.Lugar(r.Cuenta) >= 0 {
				n.Tengo = append(n.Tengo, r)
			} else {
				sobran = append(sobran, r)
			}
		}
	}
	if err := g.guardar(n); err != nil {
		return err
	}
	g.semanas[e.Semana] = n
	for _, r := range sobran {
		os.Remove(g.ruta(e.Semana, r.Cuenta))
	}
	g.quitar(e.Semana)
	return nil
}

// ConNota apunta si una semana ya tiene nota en la cadena, aprobada o anunciada. Mientras la tenga, este puesto no le dice a nadie más que le toca: son horas de tarjeta, y ya no cambiarían nada. Al que esté contestando se le coge igual. Si tres puestos
// paran la que se había anunciado, se vuelve a llamar a los que tocan a esa hora.
func (g *Guarda) ConNota(semana uint32, si bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.semanas[semana]; s != nil {
		s.ConNota = si
	}
}

// Es dice si de esa semana se examina lo mismo y se les pide a los mismos, por el mismo orden. Es lo que tiene que ser igual en todos los puestos.
func (s Semana) Es(e Encargo, orden []string, conocidas int) bool {
	return s.Encargo == e && s.Conocidas == conocidas && slices.Equal(s.Orden, orden)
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

// mejores son los exámenes buenos que pueden entrar en la nota, por el orden del sorteo, y cuántos son de los que van por tandas: los primeros. De cada puesto cuenta uno, el mejor puesto en el sorteo. En dos vueltas salen dos de cada uno, y cuando se ha
// ido casi toda la gente de los demás, los dos del puesto malo, que contestan siempre, eran dos de los tres.
func (s Semana) mejores() (l []*Recibido, conocidos int) {
	var hay []*Recibido
	for _, r := range s.Tengo {
		if r.Vale() && s.Lugar(r.Cuenta) >= 0 {
			hay = append(hay, r)
		}
	}
	slices.SortFunc(hay, func(a, b *Recibido) int { return s.Lugar(a.Cuenta) - s.Lugar(b.Cuenta) })
	ya := map[string]bool{}
	for _, r := range hay {
		i := s.Lugar(r.Cuenta)
		if i < len(s.De) {
			if ya[s.De[i]] {
				continue
			}
			ya[s.De[i]] = true
		}
		if l = append(l, r); i < s.Conocidas {
			conocidos++
		}
	}
	return l, conocidos
}

// Cierre dice qué exámenes entran en la nota de esa semana a una hora (Unix), o nada si todavía hay que esperar a alguno. Por orden:
//   - los tres primeros del sorteo, en cuanto estén. Si solo se conoce a dos, los dos;
//   - al acabarse el plazo de cada tanda, los tres mejor puestos de las que ya han acabado. Uno que llega antes de que le toque no se pone por delante de nadie: quien se inventa las respuestas contesta en el acto;
//   - cuando ya no queda más tiempo, los que haya de gente conocida, de la tanda que sean, aunque solo sean dos. A una aspirante, ni entonces;
//   - y solo si no llegan, también el relleno, detrás de ellos. El de una semana puede ser entero de quien abrió la carrera, que apunta a cuentas suyas el trabajo que quiere.
func (s Semana) Cierre(p Plazos, ahora int64) []*Recibido {
	l, conocidos := s.mejores()
	minimo, primeros := s.Encargo.Minimo(), min(PorTanda, s.Conocidas)
	if primeros >= minimo && conocidos >= primeros && s.Lugar(l[primeros-1].Cuenta) == primeros-1 {
		return l[:primeros]
	}
	if ahora >= p.Cierra {
		if conocidos += min(len(l)-conocidos, s.rellenan(conocidos)); conocidos < minimo {
			return nil
		}
		return l[:min(conocidos, PorTanda)]
	}
	if conocidos >= PorTanda && ahora >= s.Encargo.vence(p, s.Lugar(l[PorTanda-1].Cuenta)) {
		return l[:PorTanda]
	}
	return nil
}

// rellenan dice cuántos del relleno pueden entrar, con los que hay de gente conocida. Si bastan esos, ninguno. Si solo hay uno, otro más, y vale el menor de los dos: cuando entraban dos, al puesto que abría la carrera le convenía que su cuenta conocida callara. Con otro honrado
// eran dos, y mandaba el menor; callándose, entraban dos de los suyos y la nota la ponía él.
func (s Semana) rellenan(conocidos int) int {
	switch {
	case conocidos >= s.Encargo.Minimo():
		return 0
	case conocidos == 1:
		return 1
	}
	return s.Encargo.relleno()
}

// Sobran son las cuentas que todavía no han contestado y ya no pueden entrar en la nota: las del relleno, si han contestado bastantes de gente conocida, y las que salieron de un puesto detrás de otra que ya ha contestado. No se las llama: son casi dos horas de tarjeta.
func (s Semana) Sobran() (l []string) {
	_, conocidos := s.mejores()
	ya := map[string]int{} // de cada fila, el lugar de la mejor puesta que ha contestado
	for _, r := range s.Tengo {
		if i := s.Lugar(r.Cuenta); r.Vale() && i >= 0 && i < len(s.De) {
			if j, hay := ya[s.De[i]]; !hay || i < j {
				ya[s.De[i]] = i
			}
		}
	}
	for i, c := range s.Orden {
		j, hay := 0, false
		if i < len(s.De) {
			j, hay = ya[s.De[i]]
		}
		if (i >= s.Conocidas && conocidos >= s.Encargo.Minimo() || hay && j < i) && !slices.ContainsFunc(s.Tengo, func(r *Recibido) bool { return r.Cuenta == c }) {
			l = append(l, c)
		}
	}
	return l
}

// Hay dice cuántos exámenes que valgan hay ya de los que pueden entrar en la nota.
func (s Semana) Hay() int {
	l, conocidos := s.mejores()
	return min(len(l), conocidos+s.rellenan(conocidos))
}

// Faltan dice cuántos faltan para que haya nota, cuando ya se ha acabado el plazo de los primeros a los que se llamó. Antes, 0: es pronto para decirlo.
func (s Semana) Faltan(p Plazos, ahora int64) int {
	if ahora < p.Cuenta+p.Tanda {
		return 0
	}
	return max(s.Encargo.Minimo()-s.Hay(), 0)
}

// Abiertos dice si ya se puede enseñar lo que contestó cada uno. Antes no: quien no ha acabado el suyo lo copiaría. Uno que no vale no cuenta: como se puede cambiar por otro (Cambiar), con mandarlo se verían los de los demás antes de contestar de verdad. Los de una aspirante, hasta que
// se acaba la segunda tanda: donde los DIA son más cortos, contestarla entera cuesta más que lo que dura una, y los tres primeros valen aunque lleguen después.
func (s Semana) Abiertos(p Plazos, ahora int64) bool {
	n, primeros, acaba := 0, min(PorTanda, s.Conocidas), p.Cuenta+p.Tanda
	if s.Encargo.Aspirante != "" {
		acaba += p.Tanda
	}
	for _, r := range s.Tengo {
		if i := s.Lugar(r.Cuenta); i >= 0 && i < primeros && r.Vale() {
			n++
		}
	}
	return ahora >= acaba || n >= primeros
}

// Admite dice si a esa hora vale el examen de quien ha salido en ese lugar. De los que van por tandas vale también el de los tres siguientes a los llamados: otro servidor puede haber contado un repaso que aquí no está. Al relleno se le llama
// entero, y no le hace falta.
func (s Semana) Admite(p Plazos, lugar int, ahora int64) bool {
	if 0 <= lugar && lugar < s.Conocidas {
		lugar = max(lugar-PorTanda, 0)
	}
	return s.Encargo.Toca(p, s.Conocidas, lugar, ahora)
}

// Rechazo es por qué no se admite un examen.
type Rechazo struct {
	Estado  int
	Codigo  string
	Detalle string
}

func (r *Rechazo) Error() string { return r.Detalle }

func no(estado int, codigo, detalle string) error { return &Rechazo{estado, codigo, detalle} }

// LeToca mira si se admite el examen de esa cuenta, y todavía no está aquí.
func (g *Guarda) LeToca(semana uint32, cuenta string, ahora int64) (Encargo, error) {
	s, ok := g.De(semana)
	if !ok {
		return Encargo{}, no(http.StatusNotFound, "semana", "Aquí no hay ningún examen de esa semana.")
	}
	switch i := s.Lugar(cuenta); {
	case i < 0:
		return Encargo{}, no(http.StatusForbidden, "sorteo", "Esa cuenta no ha salido en el sorteo de quién examina esa semana.")
	case !s.Admite(PlazosDe(g.red, semana), i, ahora):
		return Encargo{}, no(http.StatusForbidden, "turno", "A esa cuenta todavía no le toca examinar, o ya es tarde.")
	case slices.ContainsFunc(s.Tengo, func(r *Recibido) bool { return r.Cuenta == strings.ToLower(cuenta) }):
		return Encargo{}, no(http.StatusConflict, "repetido", "Aquí ya está el examen de esa cuenta.")
	}
	return s.Encargo, nil
}

// Recibir guarda el examen de alguien a quien le toca. b va comprimido.
func (g *Guarda) Recibir(semana uint32, f Firmado, b []byte, ahora int64) error {
	f.Cuenta = strings.ToLower(f.Cuenta)
	e, err := g.LeToca(semana, f.Cuenta, ahora)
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

// Otro dice si ese examen es distinto del que hay aquí de la misma cuenta, y este ya se ha corregido: entonces hay que ver cuál cuenta (Cambiar).
func (g *Guarda) Otro(semana uint32, f Firmado) bool {
	s, _ := g.De(semana)
	return slices.ContainsFunc(s.Tengo, func(r *Recibido) bool { return r.Cuenta == f.Cuenta && r.Sha256 != f.Sha256 && r.Nota != nil })
}

// CuentaAntes dice de dos exámenes de la misma cuenta, los dos ya corregidos, cuál cuenta: el que vale y, si valen los dos, el que dice que ha mejorado menos. Así a los nueve puestos les queda el mismo, y quien da uno a cada uno no gana nada: con el menor solo habría
// sacado lo mismo.
func CuentaAntes(a, b Firmado, deA, deB Corregido) bool {
	if deA.NoVale != "" || deB.NoVale != "" {
		return deA.NoVale == "" && deB.NoVale != ""
	}
	return cmp.Or(cmp.Compare(deA.Supera, deB.Supera), cmp.Compare(deA.Mejora, deB.Mejora), cmp.Compare(a.Sha256, b.Sha256)) < 0
}

// Cambiar el examen de una cuenta por otro que ha firmado ella y que tiene otro puesto, si es el que cuenta. b va sin comprimir, y nota es lo que sale de él. El primero que llegaba se quedaba el sitio para siempre, valiera o no: una cuenta que diera a unos servidores uno que vale y a
// otros uno que no los dejaba pidiendo notas distintas, y nunca había seis firmas.
func (g *Guarda) Cambiar(semana uint32, f Firmado, b []byte, nota Corregido) (bool, error) {
	z := Comprimir(b)
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.semanas[semana]
	if s == nil || len(z) > MaxComprimido || Revisar(s.Encargo, f, b) != nil {
		return false, nil
	}
	i := slices.IndexFunc(s.Tengo, func(r *Recibido) bool { return r.Cuenta == f.Cuenta })
	if i < 0 || s.Tengo[i].Nota == nil || !CuentaAntes(f, s.Tengo[i].Firmado, nota, *s.Tengo[i].Nota) {
		return false, nil
	}
	if err := escribir(g.ruta(semana, f.Cuenta), z); err != nil {
		return false, err
	}
	g.reg.Warn("una cuenta ha dado a cada puesto un examen distinto: me quedo con el que cuenta", "semana", semana, "cuenta", f.Cuenta, "no_valia", s.Tengo[i].Nota.NoVale, "mejora_milesimas", nota.Mejora)
	s.Tengo[i] = &Recibido{Firmado: f, Visto: time.Now().UnixMilli(), Nota: &nota}
	return true, g.guardar(s)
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
		if err != nil && ctx.Err() == nil { // que uno malo no deje sin nota a los demás: de uno en uno
			for i, b := range l {
				c, falla := cs, err
				if len(l) > 1 {
					c, falla = corregir(ctx, s.AzarDe(), l[i:i+1])
				}
				if falla == nil && len(c) == 1 {
					fallos = append(fallos, g.apuntar(s.Encargo.Semana, cuentas[i], &c[0]))
				} else if _, falla = corregir(ctx, s.AzarDe(), [][]byte{b[:bytes.IndexByte(b, '\n')+1]}); falla == nil { // con su cabecera sola el programa funciona: falla por lo que contesta, y no por este ordenador
					fallos = append(fallos, g.apuntar(s.Encargo.Semana, cuentas[i], nil))
				}
			}
		}
		if err != nil {
			fallos = append(fallos, fmt.Errorf("no puedo corregir los exámenes de la semana %d: %w", s.Encargo.Semana, err))
			continue
		}
		for i, c := range cs {
			fallos = append(fallos, g.apuntar(s.Encargo.Semana, cuentas[i], &c))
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

// apuntar lo que sale de un examen; nil, que ha hecho fallar al programa que corrige.
func (g *Guarda) apuntar(semana uint32, cuenta string, c *Corregido) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.semanas[semana]
	if s == nil {
		return nil
	}
	for _, r := range s.Tengo {
		if r.Cuenta == cuenta {
			if c == nil {
				if r.Falla++; r.Falla < maxFallos {
					break
				}
				c = &Corregido{NoVale: "hace fallar al programa que lo corrige"}
			}
			r.Nota = c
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
	Encargo   Encargo   `json:"encargo"`
	Azar      string    `json:"azar"`
	Orden     []string  `json:"orden"`
	Conocidas int       `json:"conocidas"` // cuántas de Orden, las primeras, van por tandas. A las demás se las llama en Relleno
	De        []string  `json:"de"`        // de qué fila salió cada una de las conocidas, o vacío
	Abre      int64     `json:"abre"`      // los plazos (Plazos)
	Cuenta    int64     `json:"cuenta"`
	Tanda     int64     `json:"tanda"`
	Relleno   int64     `json:"relleno"`
	Cierra    int64     `json:"cierra"`
	Tope      int64     `json:"tope"`
	Tengo     []Firmado `json:"tengo"`
	Abierto   bool      `json:"abierto"`            // si ya se puede leer lo que contestó cada uno
	ConNota   bool      `json:"con_nota,omitempty"` // ya tiene nota en la cadena: a quien no haya empezado, no le toca
	Sobran    []string  `json:"sobran,omitempty"`   // a estas, tampoco: ya no pueden entrar en la nota (Semana.Sobran)
}

// Fijado es lo que tiene que ser igual en los nueve.
func (x EnLista) Fijado() Fijado {
	return Semana{Encargo: x.Encargo, Azar: x.Azar, Orden: x.Orden, Conocidas: x.Conocidas, De: x.De}.Fijado()
}

// Lista es GET /v1/examenes. En Examenes están los que ya se han acordado, que son los que se contestan; en Fijan, lo que dice este puesto para que los nueve acaben en lo mismo. Lo que quiere decir la huella de uno que ya está en Examenes no se repite en Fijan: los servidores se piden esto cada
// minuto, y pesaba el doble.
type Lista struct {
	Examenes []EnLista `json:"examenes"`
	Fijan    []Fija    `json:"fijan"`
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
		l := Lista{Examenes: []EnLista{}, Fijan: g.fijan(hora())}
		var todas []Semana
		for _, x := range g.Guardas() {
			todas = append(todas, x.Todas()...)
		}
		for _, s := range todas {
			p := PlazosDe(g.red, s.Encargo.Semana)
			if hora() >= p.Tope {
				continue
			}
			x := EnLista{Encargo: s.Encargo, Azar: s.Azar, Orden: s.Orden, Conocidas: s.Conocidas, De: s.De, Abre: p.Abre, Cuenta: p.Cuenta, Tanda: p.Tanda, Relleno: p.Relleno, Cierra: p.Cierra, Tope: p.Tope, Tengo: []Firmado{}, Abierto: s.Abiertos(p, hora()), ConNota: s.ConNota, Sobran: s.Sobran()}
			for _, r := range s.Tengo {
				f := r.Firmado
				if !x.Abierto { // con ella, cualquiera puede empezar una entrega a su nombre en otro puesto
					f.Firma = ""
				}
				x.Tengo = append(x.Tengo, f)
			}
			l.Examenes = append(l.Examenes, x)
		}
		for _, x := range l.Examenes {
			h := x.Fijado().Huella()
			for i, f := range l.Fijan {
				if _, hay := f.Que[h]; hay {
					l.Fijan[i].Que = maps.Clone(f.Que) // el otro lo está leyendo quien lleva el acuerdo
					delete(l.Fijan[i].Que, h)
				}
			}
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
		e, err := g.LeToca(uint32(n), f.Cuenta, hora()) // antes de leer nada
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
