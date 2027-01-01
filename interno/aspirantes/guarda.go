package aspirantes

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

const (
	Tipo = "aspirante" // del sobre con el que se presenta

	adelanto      = 2 * time.Minute
	olvido        = 28  // DIA sin ninguna carrera
	maxGuardadas  = 200 // con 64 KB cada una, 13 MB
	porRed        = 4   // presentadas desde una misma red
	porPuerta     = 100 // copiadas de un mismo servidor
	copiasALaVez  = 6
	malasPorCopia = 8
	maxRespuesta  = 1 << 20
)

// cuerpo de una presentación. El orden de los campos es el acordado: se firma tal cual.
type cuerpo struct {
	V         int    `json:"v"`
	Red       string `json:"red"` // dirección del Liquidador, en minúsculas
	Aspirante string `json:"aspirante"`
	Ms        int64  `json:"ms"`
}

// Presentacion es lo que se manda a una puerta: el fichero y la firma de quien lo presenta.
type Presentacion struct {
	Sobre   tipos.Sobre `json:"sobre"`
	Fichero string      `json:"fichero"`
}

// EnLista es una de las que da GET /v1/aspirantes. Su fichero se pide aparte, por su nombre, como los demás.
type EnLista struct {
	ID     string      `json:"id"`
	Nombre string      `json:"nombre"`
	Cuenta string      `json:"cuenta"`
	Ms     int64       `json:"ms"`
	Usada  int64       `json:"usada,omitempty"` // cuándo supo esa puerta por última vez de una carrera suya, en milésimas
	Sobre  tipos.Sobre `json:"sobre"`
}

// Quien dice qué cuenta la presentó en esa red, si su firma lo prueba; si no, vacío. La lista la escribe quien lleva la puerta.
func (x EnLista) Quien(red perfil.Red) string {
	var c cuerpo
	s, err := sobre.AbrirEn(x.Sobre, Tipo, &c)
	if err != nil || c.Aspirante != x.ID || c.Red != strings.ToLower(red.Contratos.Liquidador) {
		return ""
	}
	return strings.ToLower(sobre.Dir(s.Quien))
}

// Respuesta de GET /v1/aspirantes.
type Respuesta struct {
	Aspirantes []EnLista `json:"aspirantes"`
}

// Error de una presentación que no se admite, con el código HTTP con el que se contesta.
type Error struct {
	Codigo, Texto string
	Estado        int
}

func (e *Error) Error() string { return e.Texto }

func no(estado int, codigo, f string, a ...any) error {
	return &Error{Codigo: codigo, Texto: fmt.Sprintf(f, a...), Estado: estado}
}

// Presentar escribe la presentación de una. firma pone la firma de su cuenta a un texto (sobre.FirmarTexto): así la clave puede estar en otro sitio.
func Presentar(red perfil.Red, a Aspirante, ahora time.Time, firma func(string) (string, error)) (Presentacion, error) {
	b, err := json.Marshal(cuerpo{1, strings.ToLower(red.Contratos.Liquidador), a.ID(), ahora.UnixMilli()})
	if err != nil {
		return Presentacion{}, err
	}
	f, err := firma(tipos.VersionProtocolo + Tipo + "\n" + sobre.ID(b))
	if err != nil {
		return Presentacion{}, err
	}
	p := Presentacion{tipos.Sobre{T: Tipo, C: sobre.B64.EncodeToString(b), F: f}, string(a.Fichero())}
	_, err = revisar(red, p, ahora)
	return p, err
}

// revisar comprueba una presentación entera. Lo hace igual quien la recibe, quien la copia y quien la lee de su disco.
func revisar(red perfil.Red, p Presentacion, ahora time.Time) (Presentada, error) {
	var c cuerpo
	s, err := sobre.AbrirEn(p.Sobre, Tipo, &c)
	if err != nil {
		return Presentada{}, no(http.StatusBadRequest, "mensaje", "La presentación no se entiende o no está bien firmada.")
	}
	b, err := json.Marshal(c)
	switch {
	case err != nil || !bytes.Equal(b, s.Cuerpo) || c.V != 1:
		return Presentada{}, no(http.StatusBadRequest, "forma", "La presentación no está escrita en la forma acordada.")
	case c.Red != strings.ToLower(red.Contratos.Liquidador):
		return Presentada{}, no(http.StatusConflict, "otra_red", "Esa presentación es de otra red.")
	case time.UnixMilli(c.Ms).After(ahora.Add(adelanto)):
		return Presentada{}, no(http.StatusConflict, "hora", "Esa presentación lleva una hora que todavía no ha llegado.")
	}
	a, err := Leer([]byte(p.Fichero))
	if err != nil {
		return Presentada{}, no(http.StatusUnprocessableEntity, "aspirante", "%s.", err)
	}
	if a.ID() != c.Aspirante {
		return Presentada{}, no(http.StatusUnprocessableEntity, "aspirante", "El fichero no es el de la aspirante que se presenta.")
	}
	return Presentada{ID: c.Aspirante, Aspirante: a, Cuenta: sobre.Dir(s.Quien), Ms: c.Ms}, nil
}

type guardada struct {
	Presentada
	p      Presentacion
	origen string
	usada  int64 // ms de la última vez que se supo de una carrera suya
}

// Guarda son las aspirantes que conoce una puerta. Las presenta cualquiera, sin pedir permiso, y las puertas se las copian unas a otras. Están también en el disco: quien presentó una puede no volver.
type Guarda struct {
	Red     perfil.Red
	HTTP    *http.Client
	Puertas func() []string // de cuáles se copian
	Ahora   func() time.Time
	Dir     string // dónde se dejan; vacía = solo en la memoria
	// EnUso dice de cuáles hay ahora una carrera, o las nombra una vigencia: esas no se olvidan. Puede ser nil.
	EnUso    func() []string
	Registro *slog.Logger

	mu    sync.Mutex
	m     map[string]*guardada
	malas map[string]time.Time // las que no se han admitido, para no bajarlas otra vez en cada vuelta
}

// Abrir lee lo que hubiera en el disco. Lo que no se entienda se queda donde está y no cuenta.
func (g *Guarda) Abrir() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.m, g.malas = map[string]*guardada{}, map[string]time.Time{}
	if g.Dir == "" {
		return nil
	}
	if err := os.MkdirAll(g.Dir, 0o700); err != nil {
		return err
	}
	fs, err := filepath.Glob(filepath.Join(g.Dir, "*.json"))
	if err != nil {
		return err
	}
	for _, f := range fs {
		b, err := os.ReadFile(f)
		var p Presentacion
		if err != nil || json.Unmarshal(b, &p) != nil {
			continue
		}
		i, err := os.Stat(f)
		if x, e := revisar(g.Red, p, g.Ahora()); err == nil && e == nil {
			g.m[x.ID] = &guardada{x, p, "", i.ModTime().UnixMilli()} // la fecha del fichero es la última vez que se usó
		}
	}
	return nil
}

func (g *Guarda) ruta(id string) string { return filepath.Join(g.Dir, id+".json") }

func (g *Guarda) dia() time.Duration { return time.Duration(g.Red.Perfil.Dia) * time.Second }

// Poner guarda una que llega desde origen. Dice si es nueva aquí.
func (g *Guarda) Poner(p Presentacion, origen string) (bool, error) { return g.poner(p, origen, 0) }

// copia es Poner una que enseña otra puerta. A una puerta nueva le hacen falta también las que se presentaron hace mucho y todavía tienen gente.
func (g *Guarda) copia(x EnLista, fichero []byte, origen string) error {
	_, err := g.poner(Presentacion{x.Sobre, string(fichero)}, origen, x.Usada)
	return err
}

// usada: cuándo se supo por última vez de una carrera suya; 0 si no se sabe.
func (g *Guarda) poner(p Presentacion, origen string, usada int64) (bool, error) {
	if len(p.Fichero) > MaxFichero {
		return false, no(http.StatusRequestEntityTooLarge, "tamano", "Una aspirante ocupa como mucho %d KB.", MaxFichero>>10)
	}
	ahora := g.Ahora()
	x, err := revisar(g.Red, p, ahora)
	if err != nil {
		return false, err
	}
	if _, dentro := Dentro().De(x.ID); dentro {
		return false, no(http.StatusConflict, "dentro", "Esa ya viaja con el programa: no hace falta presentarla.")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.m[x.ID] != nil {
		return false, nil
	}
	g.limpiar(ahora)
	if usada > ahora.Add(adelanto).UnixMilli() {
		usada = 0
	}
	if ahora.Sub(time.UnixMilli(max(x.Ms, usada))) >= olvido*g.dia() {
		return false, no(http.StatusConflict, "caducada", "Esa presentación tiene más de %d días. Preséntala otra vez.", olvido)
	}
	de, tope := 0, porRed
	if strings.HasPrefix(origen, dePuerta) {
		tope = porPuerta
	}
	if g.Red.Perfil.Nombre == "local" {
		tope = maxGuardadas
	}
	for _, y := range g.m {
		if y.Cuenta == x.Cuenta && time.UnixMilli(max(x.Ms, y.Ms)).Sub(time.UnixMilli(min(x.Ms, y.Ms))) < g.dia() {
			return false, no(http.StatusTooManyRequests, "una_al_dia", "Esa cuenta ya ha presentado una hace menos de un día.")
		}
		if y.origen == origen {
			de++
		}
	}
	if de >= tope {
		return false, no(http.StatusTooManyRequests, "por_red", "Desde ahí ya se han presentado todas las que se admiten.")
	}
	if len(g.m) >= maxGuardadas && !g.hacerSitio(ahora) {
		return false, no(http.StatusTooManyRequests, "lista_llena", "Ya hay demasiadas aspirantes, y a todas les está enseñando alguien. Prueba más tarde.")
	}
	if g.Dir != "" {
		b, _ := json.Marshal(p)
		if err := errors.Join(os.WriteFile(g.ruta(x.ID)+".nueva", b, 0o600), os.Rename(g.ruta(x.ID)+".nueva", g.ruta(x.ID))); err != nil {
			return false, fmt.Errorf("no puedo guardar esa aspirante: %w", err)
		}
	}
	g.m[x.ID] = &guardada{x, p, origen, max(x.Ms, usada)}
	return true, nil
}

// limpiar apunta cuáles se usan y olvida las que llevan demasiado sin que nadie les enseñe.
func (g *Guarda) limpiar(ahora time.Time) {
	if g.EnUso != nil {
		for _, id := range g.EnUso() {
			if y := g.m[id]; y != nil {
				y.usada = ahora.UnixMilli()
				if g.Dir != "" {
					_ = os.Chtimes(g.ruta(id), ahora, ahora)
				}
			}
		}
	}
	for id, y := range g.m {
		if ahora.Sub(time.UnixMilli(max(y.usada, y.Ms))) >= olvido*g.dia() {
			g.quitar(id)
		}
	}
	for id, t := range g.malas {
		if ahora.Sub(t) > 10*time.Minute {
			delete(g.malas, id)
		}
	}
}

func (g *Guarda) quitar(id string) {
	delete(g.m, id)
	if g.Dir != "" {
		_ = os.Remove(g.ruta(id))
	}
}

// hacerSitio quita una de las que nadie enseña ahora: de quien más haya traído, la que lleva más tiempo así. Con eso, llenar la lista no echa a ninguna con gente, ni a la única que ha presentado alguien.
func (g *Guarda) hacerSitio(ahora time.Time) bool {
	trajo := map[string]int{}
	for _, y := range g.m {
		trajo[y.origen]++
	}
	var peor *guardada
	for _, y := range g.m {
		if y.usada < ahora.UnixMilli() && (peor == nil || cmp.Or(cmp.Compare(trajo[peor.origen], trajo[y.origen]), cmp.Compare(max(y.usada, y.Ms), max(peor.usada, peor.Ms)), cmp.Compare(y.ID, peor.ID)) < 0) {
			peor = y
		}
	}
	if peor == nil {
		return false
	}
	g.quitar(peor.ID)
	return true
}

// Todas las que se han presentado, por orden de su nombre.
func (g *Guarda) Todas() (r []Presentada) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, y := range g.m {
		r = append(r, y.Presentada)
	}
	slices.SortFunc(r, func(a, b Presentada) int { return cmp.Compare(a.ID, b.ID) })
	return r
}

// De busca una por su nombre: primero entre las que trae el programa y después entre las presentadas.
func (g *Guarda) De(id string) (Aspirante, bool) {
	if a, hay := Dentro().De(id); hay {
		return a, true
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if y := g.m[id]; y != nil {
		return y.Aspirante, true
	}
	return Aspirante{}, false
}

// Fichero da los bytes de una, para quien la pida por su nombre.
func (g *Guarda) Fichero(id string) ([]byte, bool) {
	a, hay := g.De(id)
	if !hay {
		return nil, false
	}
	return a.Fichero(), true
}

// Ver es lo que contesta GET /v1/aspirantes.
func (g *Guarda) Ver() Respuesta {
	r := Respuesta{Aspirantes: []EnLista{}}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, y := range g.m {
		r.Aspirantes = append(r.Aspirantes, EnLista{y.ID, y.Nombre, y.Cuenta, y.Ms, y.usada, y.p.Sobre})
	}
	slices.SortFunc(r.Aspirantes, func(a, b EnLista) int { return cmp.Compare(a.ID, b.ID) })
	return r
}

const dePuerta = "puerta "

// Correr copia de otras puertas hasta que se cancele ctx.
func (g *Guarda) Correr(ctx context.Context) {
	cada := time.Minute
	if g.Red.Perfil.Nombre == "local" {
		cada = 2 * time.Second
	}
	for ctx.Err() == nil {
		g.mu.Lock()
		g.limpiar(g.Ahora())
		g.mu.Unlock()
		g.Copiar(ctx)
		t := time.NewTimer(cada*3/4 + rand.N(cada/2))
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// Copiar pide a unas cuantas puertas al azar las que aquí no están. Cada una se comprueba como si la presentara alguien.
func (g *Guarda) Copiar(ctx context.Context) {
	if g.Puertas == nil {
		return
	}
	us := slices.Clone(g.Puertas())
	rand.Shuffle(len(us), func(i, j int) { us[i], us[j] = us[j], us[i] })
	var w sync.WaitGroup
	for _, u := range us[:min(len(us), copiasALaVez)] {
		w.Go(func() {
			c, fin := context.WithTimeout(ctx, 30*time.Second)
			defer fin()
			con, dir := enlace.VerDireccion(c, u)
			l, err := Lista(con, g.HTTP, u)
			if err != nil {
				return
			}
			origen, malas := dePuerta+enlace.Servidor(u, dir()), 0
			for _, x := range l {
				if !enlace.EsID(x.ID) || g.sobra(x.ID) {
					continue
				}
				b, err := Bajar(c, g.HTTP, u, x.ID)
				if err == nil {
					err = g.copia(x, b, origen)
				}
				if err == nil {
					continue
				}
				g.mu.Lock()
				g.malas[x.ID] = g.Ahora()
				g.mu.Unlock()
				var e *Error
				if !errors.As(err, &e) || e.Estado != http.StatusTooManyRequests && e.Codigo != "caducada" {
					if malas++; malas >= malasPorCopia {
						return // enseña cosas que no valen
					}
				}
			}
		})
	}
	w.Wait()
}

// sobra dice si no hace falta bajar una: ya está, o hace poco no se admitió.
func (g *Guarda) sobra(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, mala := g.malas[id]
	return mala || g.m[id] != nil
}

// Lista pide a una puerta las que conoce.
func Lista(ctx context.Context, h *http.Client, puerta string) ([]EnLista, error) {
	var r Respuesta
	if _, err := enlace.Pedir(ctx, h, http.MethodGet, strings.TrimRight(puerta, "/")+"/v1/aspirantes", nil, &r, maxRespuesta); err != nil {
		return nil, err
	}
	return r.Aspirantes[:min(len(r.Aspirantes), maxGuardadas)], nil
}

// Bajar pide a una puerta el fichero de una. Solo vale el que tiene ese nombre.
func Bajar(ctx context.Context, h *http.Client, puerta, id string) (b []byte, err error) {
	if _, err = enlace.Pedir(ctx, h, http.MethodGet, strings.TrimRight(puerta, "/")+"/v1/ficheros/"+id, nil, &b, MaxFichero+1); err == nil && sobre.ID(b) != id {
		err = errors.New("no es ese fichero")
	}
	return b, err
}

// Mandar entrega una presentación a unas cuantas puertas. Dice en cuántas ha entrado y, si no ha entrado en ninguna, por qué.
func Mandar(ctx context.Context, h *http.Client, puertas []string, p Presentacion) (n int, err error) {
	var mu sync.Mutex
	var w sync.WaitGroup
	for _, u := range puertas[:min(len(puertas), 8)] {
		w.Go(func() {
			c, fin := context.WithTimeout(ctx, 20*time.Second)
			defer fin()
			_, e := enlace.Pedir(c, h, http.MethodPost, strings.TrimRight(u, "/")+"/v1/aspirantes", p, nil, 64<<10)
			mu.Lock()
			defer mu.Unlock()
			if e == nil {
				n++
			} else {
				err = e
			}
		})
	}
	w.Wait()
	if n > 0 {
		err = nil
	}
	return n, err
}
