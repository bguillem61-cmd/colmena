package versiones

import (
	"context"
	"encoding/hex"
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

	"colmena/interno/cadena"
	"colmena/interno/descarga"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"
)

// Cadena es lo que una puerta lee de los contratos.
type Cadena interface {
	Registro
	Ahora(ctx context.Context) (int64, error)
	Acciones(ctx context.Context, desde int) ([]cadena.Anuncio, error)
}

// Puerta es la parte de una puerta que da ficheros por su sha256 (interno/puerta). DejarDeOfrecer solo quita lo que se ha dado aquí: los
// ficheros de la propia red van aparte.
type Puerta interface {
	OfrecerDeDisco(sha, ruta, nombre string)
	DejarDeOfrecer(sha string)
}

// ConfigCustodia de una puerta.
type ConfigCustodia struct {
	Red     perfil.Red
	Dir     string // carpeta propia, solo para esto
	Cadena  Cadena
	Puerta  Puerta
	HTTP    *http.Client // el que nunca visita direcciones internas
	Puertas func() []string
	// Permitidas son las que quiere aprobar el dueño de este servidor: se guardan antes de que nadie las anuncie.
	Permitidas func() []Aprobada
	Version    string // la de este programa: si aprueban otra más alta, se dice en el registro
	Registro   *slog.Logger
}

// Custodia hace que una puerta guarde y dé la última versión del programa que han aprobado los puestos. También las que están en sus 7 DIA
// de aviso: quien quiera mirarlas antes de que se aprueben, o pararlas, puede bajarlas de cualquier puerta. No hay que pedírselo a nadie
// ni depende de ningún sitio nuestro.
type Custodia struct {
	c         ConfigCustodia
	despierta chan struct{}

	pasadas int                  // acciones del principio de la lista que ya no pueden cambiar
	espera  map[string]time.Time // las que están en su aviso: no van todas las puertas a la vez a por ellas
	nueva   string               // la última de la que se ha avisado
	pagina  enPagina             // la que ofrece ahora la página

	mu        sync.Mutex // de aquí abajo: los puestos de este servidor preguntan mientras se baja
	ultima    Aprobada
	completas map[string]Ficha // por el sha256 de la ficha: con todos sus paquetes en el disco, comprobados
	dicho     string
}

// enPagina es lo que se vuelve a leer de descargas.json al arrancar.
type enPagina struct {
	Aprobada
	Version string
}

const (
	extFicha = ".ficha"
	// Descargas es el fichero con el que la página «Ayudar» sabe qué se puede bajar (web/API_LOCAL.md, apartado 11).
	Descargas = "descargas.json"
	maxAvisos = 3 // versiones en su aviso que se guardan a la vez, si caben
	// maxDisco es lo que ocupan como mucho todas juntas. Siempre caben dos: la que se da ahora y la siguiente.
	maxDisco = 2 * maxTotal
)

func NuevaCustodia(c ConfigCustodia) *Custodia {
	if c.Registro == nil {
		c.Registro = slog.New(slog.DiscardHandler)
	}
	return &Custodia{c: c, despierta: make(chan struct{}, 1), espera: map[string]time.Time{}, completas: map[string]Ficha{}}
}

func (q *Custodia) dia() time.Duration { return time.Duration(q.c.Red.Perfil.Dia) * time.Second }
func (q *Custodia) local() bool        { return q.c.Red.Perfil.Nombre == "local" }

// Correr las tiene al día hasta que se cancele ctx. Una versión tarda 7 DIA en aprobarse: hay tiempo de sobra.
func (q *Custodia) Correr(ctx context.Context) error {
	q.recordar(ctx)
	for ctx.Err() == nil {
		dice := ""
		if err := q.Vuelta(ctx); err != nil && ctx.Err() == nil {
			dice = err.Error()
			if dice != q.fallo() {
				q.c.Registro.Warn("no puedo guardar la última versión del programa; lo vuelvo a intentar", "error", err)
			}
		}
		q.mu.Lock()
		q.dicho = dice
		q.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-q.despierta:
		case <-time.After(min(max(q.dia()/24, time.Second), time.Hour)):
		}
	}
	return nil
}

func (q *Custodia) fallo() string { q.mu.Lock(); defer q.mu.Unlock(); return q.dicho }

func (q *Custodia) aprobada() Aprobada { q.mu.Lock(); defer q.mu.Unlock(); return q.ultima }

func (q *Custodia) completa(sha string) (f Ficha, hay bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	f, hay = q.completas[sha]
	return f, hay
}

// Entera dice si esta puerta tiene y da ya esa versión, con todos sus paquetes comprobados.
func (q *Custodia) Entera(sha string) bool { _, hay := q.completa(sha); return hay }

// Hay es lo que mira antes de firmar un puesto de este mismo servidor: que su puerta haya conseguido el paquete, entero y comprobado. Lo que
// permite su dueño lo baja ella sola.
func (q *Custodia) Hay(ctx context.Context, x Fichero, _ string) error {
	ruta := filepath.Join(q.c.Dir, x.Sha256)
	if descarga.Comprobar(ctx, ruta, x.Sha256, x.Bytes) == nil {
		return x.parece(ruta)
	}
	select {
	case q.despierta <- struct{}{}: // que no espere a que le toque
	default:
	}
	if f := q.fallo(); f != "" {
		return errors.New("la puerta de este servidor no lo consigue: " + f)
	}
	return errors.New("la puerta de este servidor todavía lo está bajando")
}

// Traer busca una ficha primero entre las de esta puerta. Sirve para comparar con la última aprobada aunque no conteste ninguna otra.
func (q *Custodia) Traer(otro vigencias.Traer) vigencias.Traer {
	return func(ctx context.Context, sha, donde string) ([]byte, error) {
		if donde == "" && reSha.MatchString(sha) {
			if b, err := os.ReadFile(filepath.Join(q.c.Dir, sha+extFicha)); err == nil && sobre.ID(b) == sha {
				return b, nil
			}
		}
		return otro(ctx, sha, donde)
	}
}

// recordar ofrece lo que ya había en el disco, sin esperar a que conteste la cadena.
func (q *Custodia) recordar(ctx context.Context) {
	var p struct {
		Numero         int
		Version, Ficha string
	}
	if b, err := os.ReadFile(filepath.Join(q.c.Dir, Descargas)); err == nil && json.Unmarshal(b, &p) == nil && reVersion.MatchString(p.Version) && reSha.MatchString(p.Ficha) {
		q.pagina = enPagina{Aprobada{N: p.Numero, Sha256: p.Ficha}, p.Version}
	}
	l, _ := filepath.Glob(filepath.Join(q.c.Dir, "*"+extFicha))
	for _, ruta := range l {
		b, err := os.ReadFile(ruta)
		sha := strings.TrimSuffix(filepath.Base(ruta), extFicha)
		if err != nil || sobre.ID(b) != sha {
			continue
		}
		if f, err := Leer(b); err == nil && q.enDisco(ctx, f) {
			q.ofrecer(sha, f)
		}
	}
}

func (q *Custodia) enDisco(ctx context.Context, f Ficha) bool {
	return !slices.ContainsFunc(f.Ficheros, func(x Fichero) bool {
		return descarga.Comprobar(ctx, filepath.Join(q.c.Dir, x.Sha256), x.Sha256, x.Bytes) != nil
	})
}

// ofrecer da una versión entera. La ficha solo se da cuando están todos sus paquetes: quien la encuentra en una puerta sabe que allí
// puede bajar también el suyo.
func (q *Custodia) ofrecer(sha string, f Ficha) {
	for _, x := range f.Ficheros {
		q.c.Puerta.OfrecerDeDisco(x.Sha256, filepath.Join(q.c.Dir, x.Sha256), x.Nombre)
	}
	q.c.Puerta.OfrecerDeDisco(sha, filepath.Join(q.c.Dir, sha+extFicha), "version.json")
	q.mu.Lock()
	q.completas[sha] = f
	q.mu.Unlock()
}

// Vuelta mira qué hay aprobado y anunciado, borra lo que ya no hace falta y trae lo que falte.
func (q *Custodia) Vuelta(ctx context.Context) error {
	quiero, err := q.hacenFalta(ctx)
	if err != nil {
		return err // sin saber qué hay no se toca nada
	}
	tener, fallos := q.caben(ctx, quiero)
	fallos = append(fallos, q.limpiar(tener)) // antes de bajar nada, para no pasar nunca del tope
	for _, v := range tener {
		if !q.Entera(v.Sha256) {
			if err := q.guardar(ctx, v); err != nil {
				fallos = append(fallos, fmt.Errorf("versión nº %d: %w", v.N, err))
			}
		}
	}
	antes := q.pagina.Sha256
	fallos = append(fallos, q.ponerEnPagina())
	if antes != "" && antes != q.pagina.Sha256 { // la anterior ya no hace falta
		tener = slices.DeleteFunc(tener, func(v laFicha) bool { return v.Sha256 == antes && antes != q.aprobada().Sha256 })
		fallos = append(fallos, q.limpiar(tener))
	}
	return errors.Join(fallos...)
}

// hacenFalta son las versiones que debe tener esta puerta, primero las que más: la última aprobada, la que ofrece ahora la página (hasta
// tener entera otra más alta), las que quiere aprobar su dueño y las que están en su aviso. Las vetadas y las caducadas no salen.
func (q *Custodia) hacenFalta(ctx context.Context) (l []Aprobada, err error) {
	if err := q.mirar(ctx); err != nil {
		return nil, err
	}
	avisadas, err := q.enAviso(ctx)
	if err == nil {
		err = q.mirar(ctx) // otra vez: si se ha aprobado entre las dos lecturas, no parece que haya desaparecido
	}
	if err != nil {
		return nil, err
	}
	u := q.aprobada()
	poner := func(a Aprobada) {
		if a.Sha256 != "" && !slices.ContainsFunc(l, func(b Aprobada) bool { return b.Sha256 == a.Sha256 }) {
			l = append(l, a)
		}
	}
	poner(u)
	poner(q.pagina.Aprobada)
	if q.c.Permitidas != nil {
		for _, a := range q.c.Permitidas() {
			if a.N > u.N {
				poner(a)
			}
		}
	}
	for _, a := range avisadas {
		poner(a)
	}
	return l, nil
}

// laFicha es una versión con su ficha ya leída.
type laFicha struct {
	Aprobada
	f Ficha
}

// ficha la lee del disco o la consigue y la deja allí: si se corta la bajada, después se sabe de quién es cada trozo.
func (q *Custodia) ficha(ctx context.Context, a Aprobada) (Ficha, error) {
	ruta := filepath.Join(q.c.Dir, a.Sha256+extFicha)
	if b, err := os.ReadFile(ruta); err == nil && sobre.ID(b) == a.Sha256 {
		return Leer(b)
	}
	f, b, err := a.Ficha(ctx, DePuertas(q.c.HTTP, q.c.Puertas))
	if err == nil {
		err = errors.Join(os.MkdirAll(q.c.Dir, 0o700), escribir(ruta, b))
	}
	return f, err
}

// caben consigue las fichas y se queda, por orden, con las versiones que caben en el disco que se puede ocupar.
func (q *Custodia) caben(ctx context.Context, quiero []Aprobada) (l []laFicha, fallos []error) {
	paquetes, total := map[string]bool{}, int64(0)
	for _, a := range quiero {
		v := laFicha{Aprobada: a}
		var hay bool
		if v.f, hay = q.completa(a.Sha256); !hay {
			var err error
			if v.f, err = q.ficha(ctx, a); err != nil {
				fallos = append(fallos, err)
				continue
			}
		}
		suyo := int64(0)
		for _, x := range v.f.Ficheros {
			if !paquetes[x.Sha256] {
				suyo += x.Bytes
			}
		}
		if total+suyo > maxDisco {
			fallos = append(fallos, fmt.Errorf("versión nº %d: no cabe, porque esta puerta guarda como mucho %s entre todas", a.N, descarga.Tamano(maxDisco)))
			continue
		}
		total += suyo
		for _, x := range v.f.Ficheros {
			paquetes[x.Sha256] = true
		}
		l = append(l, v)
	}
	return l, fallos
}

// ponerEnPagina ofrece en la página la última aprobada, si está entera. Nunca una más vieja que la que ya ofrecía: quien descarga de ahí no
// sabe cuál había antes.
func (q *Custodia) ponerEnPagina() error {
	u := q.aprobada()
	f, hay := q.completa(u.Sha256)
	if u.N == 0 || !hay {
		return nil
	}
	nueva := f.Version != q.nueva
	q.nueva = f.Version
	if MasAlta(q.pagina.Version, f.Version) {
		if nueva {
			q.c.Registro.Warn("los nueve puestos han aprobado una versión del programa más vieja que la anterior: mi página sigue ofreciendo la más alta", "version", f.Version, "sigue", q.pagina.Version)
		}
		return nil
	}
	if err := q.escribirDescargas(u, f); err != nil {
		return err
	}
	q.pagina = enPagina{u, f.Version}
	if MasAlta(f.Version, q.c.Version) && nueva {
		q.c.Registro.Warn("los nueve puestos han aprobado una versión del programa más nueva que esta: red versiones --bajar CARPETA", "version", f.Version, "esta", q.c.Version)
	}
	return nil
}

func (q *Custodia) mirar(ctx context.Context) error {
	antes := q.aprobada()
	u, err := Ultima(ctx, q.c.Cadena, antes.N)
	if err == nil && u.N > antes.N {
		q.mu.Lock()
		q.ultima = u
		q.mu.Unlock()
	}
	return err
}

// enAviso son las que han anunciado los puestos y todavía se pueden parar o hacer.
func (q *Custodia) enAviso(ctx context.Context) (r []Aprobada, err error) {
	ahora, err := q.c.Cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	l, err := q.c.Cadena.Acciones(ctx, q.pasadas)
	if err != nil {
		return nil, err
	}
	seguidas := true
	for _, a := range l {
		pie := a.EnPie(ahora, q.c.Red.Perfil.Dia)
		if seguidas = seguidas && !pie; seguidas {
			q.pasadas++ // terminada: no vuelve a cambiar
		}
		x, es := DeAccion(q.c.Red, a.Accion)
		es = es && x.N == q.aprobada().N+1
		if !pie || !es || len(r) == maxAvisos {
			continue
		}
		if _, ya := q.espera[x.Sha256]; !ya {
			q.espera[x.Sha256] = time.Now().Add(rand.N(q.dia()/2 + 1))
		}
		if q.Entera(x.Sha256) || time.Now().After(q.espera[x.Sha256]) {
			r = append(r, x)
		}
	}
	return r, nil
}

// maxNumero de versión que se busca en una acción: uno por semana durante casi un siglo.
const maxNumero = 5000

// DeAccion dice qué versión del programa aprobaría una acción del Fondo, si aprueba una.
func DeAccion(red perfil.Red, a cadena.Accion) (Aprobada, bool) {
	metodo, args, ok := cadena.LeerDatos("Registro", a.Datos)
	if !ok || metodo != "aprobar" || !strings.EqualFold(sobre.Dir(a.Destino), red.Contratos.Registro) {
		return Aprobada{}, false
	}
	for n := 1; n <= maxNumero; n++ {
		if args[0].([32]byte) == Clave(n) {
			sha := args[1].([32]byte)
			return Aprobada{N: n, Sha256: hex.EncodeToString(sha[:]), Direccion: args[2].(string)}, true
		}
	}
	return Aprobada{}, false
}

// guardar trae todos los paquetes de una versión y la da. Lo bajado a medias se aprovecha la próxima vez.
func (q *Custodia) guardar(ctx context.Context, v laFicha) error {
	c, fin := context.WithTimeout(ctx, 6*time.Hour)
	defer fin()
	total := int64(0)
	for _, x := range v.f.Ficheros {
		if _, err := x.bajar(c, q.c.HTTP, q.c.Dir, x.Sha256, v.Direccion, q.c.Puertas(), q.local()); err != nil {
			return err
		}
		total += x.Bytes
	}
	q.ofrecer(v.Sha256, v.f)
	q.c.Registro.Info("esta puerta ya da una versión del programa", "numero", v.N, "version", v.f.Version, "aprobada", v.Cuando > 0, "ficheros", len(v.f.Ficheros), "tamano", descarga.Tamano(total))
	return nil
}

// limpiar deja solo esas versiones, enteras o a medio bajar.
func (q *Custodia) limpiar(tener []laFicha) error {
	siguen := map[string]bool{Descargas: true}
	for _, v := range tener {
		siguen[v.Sha256+extFicha] = true
		for _, x := range v.f.Ficheros {
			siguen[x.Sha256] = true
		}
	}
	q.mu.Lock()
	for sha, f := range q.completas {
		if siguen[sha+extFicha] {
			continue
		}
		q.c.Puerta.DejarDeOfrecer(sha)
		for _, x := range f.Ficheros {
			if !siguen[x.Sha256] {
				q.c.Puerta.DejarDeOfrecer(x.Sha256)
			}
		}
		delete(q.completas, sha)
	}
	q.mu.Unlock()
	l, err := os.ReadDir(q.c.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	fallos := []error{err}
	for _, x := range l {
		if entero, _, _ := strings.Cut(x.Name(), "."); !siguen[x.Name()] && !(siguen[entero] && strings.HasSuffix(x.Name(), ".parcial")) {
			fallos = append(fallos, os.Remove(filepath.Join(q.c.Dir, x.Name())))
		}
	}
	return errors.Join(fallos...)
}

// escribirDescargas deja la lista que lee la página «Ayudar»: la última aprobada, y cada paquete en esta misma puerta.
func (q *Custodia) escribirDescargas(a Aprobada, f Ficha) error {
	b := ParaLaPagina(a, f)
	ruta := filepath.Join(q.c.Dir, Descargas)
	if ya, err := os.ReadFile(ruta); err == nil && string(ya) == string(b) {
		return nil
	}
	return escribir(ruta, b)
}

// ParaLaPagina escribe descargas.json con una versión aprobada.
func ParaLaPagina(a Aprobada, f Ficha) []byte {
	type archivo struct {
		Sistema      string `json:"sistema"`
		Arquitectura string `json:"arquitectura"`
		Tipo         string `json:"tipo"`
		Nombre       string `json:"nombre"`
		URL          string `json:"url"`
		Bytes        int64  `json:"bytes"`
		Sha256       string `json:"sha256"`
		Firmado      bool   `json:"firmado"`
	}
	l := []archivo{}
	var codigo any
	for _, x := range f.Ficheros {
		if x.Sistema == Codigo {
			codigo = "v1/ficheros/" + x.Sha256
			continue
		}
		so, arq, _ := strings.Cut(x.Sistema, "-")
		tipo := map[string]string{"instalador": "instalador", "deb": "deb", "tgz": "tar"}[x.Clase]
		if tipo == "" {
			tipo = "zip"
		}
		if so == "darwin" {
			so = "mac"
		}
		if arq == "amd64" {
			arq = "x64"
		}
		l = append(l, archivo{so, arq, tipo, x.Nombre, "v1/ficheros/" + x.Sha256, x.Bytes, x.Sha256, false})
	}
	b, _ := json.MarshalIndent(map[string]any{"v": 1, "version": f.Version, "numero": a.N, "ficha": a.Sha256, "fecha": time.Unix(a.Cuando, 0).UTC().Format(time.DateOnly),
		"codigo": codigo, "aprueban": []string{Puestos}, "archivos": l}, "", " ")
	return append(b, '\n')
}

func escribir(ruta string, b []byte) error {
	if err := os.WriteFile(ruta+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(ruta+".tmp", ruta)
}
