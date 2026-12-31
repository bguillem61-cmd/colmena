package mejoras

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/descarga"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// Cadena es lo que una puerta lee de los contratos.
type Cadena interface {
	Ahora(ctx context.Context) (int64, error)
	Acciones(ctx context.Context, desde int) ([]cadena.Anuncio, error)
}

// Puerta es la parte de una puerta que da ficheros por su sha256 (interno/puerta).
type Puerta interface {
	OfrecerDeDisco(sha, ruta, nombre string)
	DejarDeOfrecer(sha string)
}

// Donde está publicada una vigencia que todavía no vale: anunciada, o que se quiere aprobar.
type Donde struct{ Sha256, Direccion string }

// ConfigCustodia de una puerta.
type ConfigCustodia struct {
	Red     perfil.Red
	Dir     string // carpeta propia, solo para esto
	Cadena  Cadena
	Puerta  Puerta
	HTTP    *http.Client // el que nunca visita direcciones internas
	Puertas func() []string
	Traer   vigencias.Traer // los ficheros pequeños: vigencias, fichas y notas
	Lista   func() vigencias.Lista
	// Permitidas son las que quiere aprobar el dueño de este servidor. Nota es la última aprobada que dice que mejora lo de ahora: aún no lo usa nadie y ya se guarda.
	Permitidas func() []Donde
	Nota       func(ctx context.Context) (*notas.Aprobada, error)
	// De dónde se saca además lo aprendido: las mesas que se conocen y los ficheros, por su sha256, que han dejado las mesas de este mismo servidor.
	Mesas    func(ctx context.Context) []string
	Finales  func(ctx context.Context) map[string]string
	Registro *slog.Logger
}

// Custodia hace que una puerta guarde y dé lo que ha aprendido la red: el fichero que abre el motor, que hace falta para contestar y para trabajar, y lo mismo tal como
// salió de la carrera, que hace falta para seguir enseñando desde ahí. Es lo de las vigencias que valen, lo de las que están en su aviso o quiere aprobar alguien, y lo
// que tiene una nota buena y todavía no usa nadie. Así ni la red ni la carrera siguiente dependen del sitio donde se publicó, ni de ninguna mesa.
type Custodia struct {
	c         ConfigCustodia
	despierta chan struct{}

	pasadas int                  // acciones del principio de la lista que ya no pueden cambiar
	espera  map[string]time.Time // las que están en su aviso: no van todas las puertas a la vez a por ellas

	mu     sync.Mutex
	tengo  map[string]bool         // sha256 de lo que está aquí entero, comprobado y a la vista
	pide   map[string]peticion     // lo que ha preguntado un puesto de este servidor
	mirado map[[4]string]resultado // lo que ya se ha comprobado: los puestos de un servidor lo miran una vez entre todos
	dicho  string
}

type peticion struct {
	p     pieza
	hasta time.Time
}

type resultado struct {
	huella string
	err    error
}

// pieza es algo aprendido por la red y su fichero del motor.
type pieza struct {
	sabe, motor string // sha256; sin motor, todavía no hay ficha que lo nombre
	bytes       int64  // del motor
	fuentes     []string
	modelo      tipos.Manifiesto // de qué modelo es
	nota        *notas.Aprobada
}

func (p pieza) es() string { return p.sabe + p.motor }

const (
	// maxDisco es lo que ocupan como mucho todas juntas. Con el modelo grande, cada una son 116 MB: caben las de cuatro meses.
	maxDisco  = 2 << 30
	maxAvisos = 3  // vigencias en su aviso que se guardan a la vez
	diasDeMas = 40 // DIA que se guarda lo que ya no hace falta: lo que tarda de sobra una nota en aprobarse
	ritmo     = 32 << 10
	extSabe   = ".safetensors"
	extMotor  = ".gguf"
)

func NuevaCustodia(c ConfigCustodia) *Custodia {
	if c.Registro == nil {
		c.Registro = slog.New(slog.DiscardHandler)
	}
	return &Custodia{c: c, despierta: make(chan struct{}, 1), espera: map[string]time.Time{}, tengo: map[string]bool{}, pide: map[string]peticion{}, mirado: map[[4]string]resultado{}}
}

func (q *Custodia) dia() time.Duration { return time.Duration(q.c.Red.Perfil.Dia) * time.Second }

func (q *Custodia) hay(sha string) bool { q.mu.Lock(); defer q.mu.Unlock(); return q.tengo[sha] }

func (q *Custodia) ruta(sha, ext string) string { return filepath.Join(q.c.Dir, sha+ext) }

// Correr lo tiene al día hasta que se cancele ctx.
func (q *Custodia) Correr(ctx context.Context) error {
	q.recordar()
	for ctx.Err() == nil {
		dice := ""
		if err := q.Vuelta(ctx); err != nil && ctx.Err() == nil {
			if dice = err.Error(); dice != q.fallo() {
				q.c.Registro.Warn("no puedo guardar lo que ha aprendido la red; lo vuelvo a intentar", "error", err)
			}
		}
		q.mu.Lock()
		q.dicho = dice
		q.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-q.despierta:
		case <-time.After(min(max(q.dia()/24, time.Second), 10*time.Minute)):
		}
	}
	return nil
}

func (q *Custodia) fallo() string { q.mu.Lock(); defer q.mu.Unlock(); return q.dicho }

// recordar enseña lo que ya había en el disco, sin esperar a que conteste la cadena.
func (q *Custodia) recordar() {
	l, _ := os.ReadDir(q.c.Dir)
	for _, x := range l {
		sha, ext, _ := strings.Cut(x.Name(), ".")
		if ext = "." + ext; ext != extSabe && ext != extMotor {
			continue
		}
		if s, err := shaDe(filepath.Join(q.c.Dir, x.Name())); err == nil && s == sha {
			q.ofrecer(sha, ext)
		}
	}
}

func shaDe(ruta string) (string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

func (q *Custodia) ofrecer(sha, ext string) {
	q.c.Puerta.OfrecerDeDisco(sha, q.ruta(sha, ext), sha[:16]+ext)
	q.mu.Lock()
	q.tengo[sha] = true
	q.mu.Unlock()
}

// Vuelta mira qué hace falta, trae lo que falte y borra lo que ya no.
func (q *Custodia) Vuelta(ctx context.Context) error {
	quiero, err := q.hacenFalta(ctx)
	if len(quiero) == 0 && err != nil {
		return err // sin saber qué hay no se toca nada
	}
	fallos, siguen, ocupan := []error{err}, map[string]bool{}, int64(0)
	for _, p := range quiero {
		if ocupan += 3 * max(p.bytes, 1<<20); ocupan > maxDisco && len(siguen) >= 4 { // siempre caben dos
			break
		}
		siguen[p.sabe], siguen[p.motor] = true, true
		if err := q.guardar(ctx, p); err != nil {
			fallos = append(fallos, err)
		}
	}
	if err == nil {
		fallos = append(fallos, q.limpiar(siguen))
	}
	return errors.Join(fallos...)
}

// hacenFalta es lo que debe tener esta puerta, primero lo que más: lo de ahora y lo que viene, lo que se quiere aprobar, lo que ha preguntado un puesto, lo que tiene
// nota y, al final, lo de antes.
func (q *Custodia) hacenFalta(ctx context.Context) (l []pieza, err error) {
	var fallos []error
	poner := func(p pieza, err error) {
		if err != nil {
			fallos = append(fallos, err)
		} else if p.sabe != "" && !slices.ContainsFunc(l, func(x pieza) bool { return x.es() == p.es() }) {
			l = append(l, p)
		}
	}
	ahora := q.c.Lista()
	valen := ahora.Valen()
	ultima := valen[len(valen)-1]
	enUso, _ := ahora.LaDe(ahora.Turno(time.Now()))
	for _, v := range valen {
		if v.N >= enUso.N {
			poner(q.deVigencia(ctx, v))
		}
	}
	var otras []Donde
	if q.c.Permitidas != nil {
		otras = q.c.Permitidas()
	}
	avisadas, err := q.enAviso(ctx)
	if err != nil {
		fallos = append(fallos, err)
	}
	for _, d := range append(otras, avisadas...) {
		v, err := q.leer(ctx, d)
		if err != nil {
			fallos = append(fallos, err)
		} else if v.N > ultima.N {
			poner(q.deVigencia(ctx, v))
		}
	}
	q.mu.Lock()
	var pedidas []pieza
	for k, x := range q.pide {
		if time.Now().After(x.hasta) {
			delete(q.pide, k)
		} else {
			pedidas = append(pedidas, x.p)
		}
	}
	q.mu.Unlock()
	for _, p := range pedidas {
		poner(p, nil)
	}
	if q.c.Nota != nil {
		if n, err := q.c.Nota(ctx); err != nil {
			fallos = append(fallos, err)
		} else if n != nil {
			m, _, err := Ficha(ctx, q.c.Traer, ultima)
			poner(pieza{sabe: n.Despues, modelo: m, nota: n}, err)
		}
	}
	slices.Reverse(valen)
	for _, v := range valen {
		if v.N < enUso.N {
			poner(q.deVigencia(ctx, v))
		}
	}
	return l, errors.Join(fallos...)
}

func (q *Custodia) deVigencia(ctx context.Context, v vigencias.Vigencia) (p pieza, err error) {
	m, _, err := Ficha(ctx, q.c.Traer, v)
	if err != nil || m.Parche == nil {
		return p, err
	}
	return deFicha(m), nil
}

func deFicha(m tipos.Manifiesto) pieza {
	x := m.Parche
	return pieza{sabe: x.Sigue(), motor: strings.ToLower(x.Sha256), bytes: x.Bytes, fuentes: x.Fuentes, modelo: m}
}

func (q *Custodia) leer(ctx context.Context, d Donde) (v vigencias.Vigencia, err error) {
	b, err := vigencias.Pedir(ctx, q.c.Traer, d.Sha256, "")
	if err != nil {
		b, err = vigencias.Pedir(ctx, q.c.Traer, d.Sha256, d.Direccion)
	}
	if err != nil {
		return v, fmt.Errorf("no consigo una vigencia que se quiere aprobar: %w", err)
	}
	return vigencias.Leer(b)
}

// DeAccion dice qué vigencia aprobaría una acción del Fondo, si aprueba una.
func DeAccion(red perfil.Red, a cadena.Accion) (n int, d Donde, es bool) {
	metodo, args, ok := cadena.LeerDatos("Registro", a.Datos)
	if !ok || metodo != "aprobar" || !strings.EqualFold(sobre.Dir(a.Destino), red.Contratos.Registro) {
		return 0, d, false
	}
	for n := 1; n <= 5000; n++ {
		if args[0].([32]byte) == vigencias.Clave(n) {
			sha := args[1].([32]byte)
			return n, Donde{hex.EncodeToString(sha[:]), args[2].(string)}, true
		}
	}
	return 0, d, false
}

// enAviso son las que han anunciado los puestos y todavía se pueden parar o hacer.
func (q *Custodia) enAviso(ctx context.Context) (r []Donde, err error) {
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
		if !pie || len(r) == maxAvisos {
			continue
		}
		_, d, es := DeAccion(q.c.Red, a.Accion)
		if !es {
			continue
		}
		if _, ya := q.espera[d.Sha256]; !ya {
			q.espera[d.Sha256] = time.Now().Add(rand.N(min(q.dia(), time.Hour) + 1))
		}
		if time.Now().After(q.espera[d.Sha256]) {
			r = append(r, d)
		}
	}
	return r, nil
}

// guardar consigue una pieza entera. Con lo aprendido, el fichero del motor se hace aquí y sale el mismo: no hay que bajarlo. Y si lo aprendido no aparece, se baja al
// menos el del motor, que es lo que necesita quien contesta.
func (q *Custodia) guardar(ctx context.Context, p pieza) error {
	if err := os.MkdirAll(q.c.Dir, 0o700); err != nil {
		return err
	}
	var errSabe error
	if !q.hay(p.sabe) {
		if errSabe = q.traerSabe(ctx, p); errSabe == nil {
			q.ofrecer(p.sabe, extSabe)
			q.c.Registro.Info("esta puerta ya da lo aprendido en una carrera", "sha256", p.sabe)
		}
	}
	if p.motor == "" || q.hay(p.motor) {
		return errSabe
	}
	err := errSabe
	if err == nil {
		err = q.hacerMotor(p)
	}
	if err != nil {
		_, e := descarga.FicheroDe(ctx, q.c.HTTP, q.c.Dir, p.motor+extMotor, p.motor, p.bytes, append(slices.Clone(p.fuentes), q.enPuertas(p.motor)...), nil)
		if err = errors.Join(err, e); e != nil {
			return fmt.Errorf("lo aprendido %.12s…: %w", p.motor, err)
		}
	}
	q.ofrecer(p.motor, extMotor)
	q.c.Registro.Info("esta puerta ya da el fichero con lo que ha aprendido la red", "sha256", p.motor, "tamano", descarga.Tamano(p.bytes))
	return errSabe
}

func (q *Custodia) hacerMotor(p pieza) error {
	sabe, err := os.ReadFile(q.ruta(p.sabe, extSabe))
	if err != nil {
		return err
	}
	b, err := aSuMotor(sabe, p.modelo)
	if err == nil && sobre.ID(b) != p.motor {
		err = errors.New("de lo aprendido no sale ese fichero del motor")
	}
	if err != nil {
		return err
	}
	return escribir(q.ruta(p.motor, extMotor), b)
}

func escribir(ruta string, b []byte) error {
	if err := os.WriteFile(ruta+".tmp", b, 0o600); err != nil {
		return err
	}
	return os.Rename(ruta+".tmp", ruta)
}

func (q *Custodia) enPuertas(sha string) (l []string) {
	for _, u := range q.c.Puertas() {
		l = append(l, strings.TrimRight(u, "/")+"/v1/ficheros/"+sha)
	}
	return l
}

// traerSabe busca lo aprendido, tal como salió de la carrera, donde pueda estar. Da igual quién lo dé: solo vale el que tenga ese sha256.
func (q *Custodia) traerSabe(ctx context.Context, p pieza) error {
	destino := q.ruta(p.sabe, extSabe)
	if q.c.Finales != nil {
		if f := q.c.Finales(ctx)[p.sabe]; f != "" {
			if b, err := os.ReadFile(f); err == nil && sobre.ID(b) == p.sabe {
				return escribir(destino, b)
			}
		}
	}
	sitios := q.enPuertas(p.sabe)
	for _, u := range p.fuentes {
		sitios = append(sitios, vigencias.Junto(u, p.sabe))
	}
	if p.nota != nil {
		sitios = append(sitios, vigencias.Junto(p.nota.Donde, p.sabe))
	}
	var fallos []error
	for _, u := range sitios {
		if u == "" {
			continue
		}
		err := q.bajar(ctx, u, p.sabe, destino)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
	}
	if n := p.nota; n != nil && q.c.Mesas != nil {
		c := carreras.ClienteDeMesas(q.c.Red.Perfil.Nombre == "local")
		defer c.CloseIdleConnections()
		for _, u := range q.c.Mesas(ctx) {
			x, err := carreras.En(ctx, c, strings.TrimRight(u, "/"), n.Carrera, n.Apunte)
			var b []byte
			if err == nil {
				b, err = x.DeMesa(ctx, c, strings.TrimRight(u, "/"))
			}
			if err == nil && sobre.ID(b) != p.sabe {
				err = errors.New("es otra cosa")
			}
			if err == nil {
				return escribir(destino, b)
			}
			fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
		}
	}
	return fmt.Errorf("nadie da lo aprendido %.12s…: %w", p.sabe, errors.Join(fallos...))
}

// bajar deja en el disco lo que haya en una dirección, si es justo ese contenido. No se sabe cuánto ocupa: hay un tope, y quien va a gotas no cuenta.
func (q *Custodia) bajar(ctx context.Context, u, sha, destino string) error {
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	vigia := time.AfterFunc(time.Minute, fin)
	defer vigia.Stop()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	x, err := q.c.HTTP.Do(r)
	if err != nil {
		return err
	}
	defer x.Body.Close()
	if x.StatusCode != http.StatusOK {
		return fmt.Errorf("contesta %d", x.StatusCode)
	}
	if n, err := descarga.Libre(q.c.Dir); err == nil && n < aprendido.MaxBytes+512<<20 {
		return fmt.Errorf("al disco le quedan %s", descarga.Tamano(int64(min(n, 1<<62))))
	}
	f, err := os.Create(destino + ".tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	h, trozo, van, t0 := sha256.New(), make([]byte, 256<<10), int64(0), time.Now()
	for {
		n, err := x.Body.Read(trozo)
		if van += int64(n); van > aprendido.MaxBytes {
			return errors.New("contesta con demasiado")
		}
		h.Write(trozo[:n])
		if _, e := f.Write(trozo[:n]); e != nil {
			return e
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if time.Since(t0) > time.Minute+time.Duration(van/ritmo)*time.Second {
			return errors.New("va demasiado despacio")
		}
		vigia.Reset(time.Minute)
	}
	if hex.EncodeToString(h.Sum(nil)) != sha {
		return errors.New("lo que se recibe no es ese fichero: su sha256 es otro")
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), destino)
}

// limpiar borra lo que lleva un tiempo sin hacer falta, y antes si no cabe todo. Se espera por si solo es que ahora no se consigue saber.
func (q *Custodia) limpiar(siguen map[string]bool) error {
	l, err := os.ReadDir(q.c.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	fallos, ocupan := []error{err}, int64(0)
	for _, x := range l {
		if i, err := x.Info(); err == nil {
			ocupan += i.Size()
		}
	}
	for _, x := range l {
		sha, _, _ := strings.Cut(x.Name(), ".")
		i, err := x.Info()
		if siguen[sha] || err == nil && ocupan <= maxDisco && time.Since(i.ModTime()) < diasDeMas*q.dia() {
			continue
		}
		if err == nil {
			ocupan -= i.Size()
		}
		q.mu.Lock()
		if q.tengo[sha] {
			delete(q.tengo, sha)
			q.c.Puerta.DejarDeOfrecer(sha)
		}
		q.mu.Unlock()
		fallos = append(fallos, os.Remove(filepath.Join(q.c.Dir, x.Name())))
	}
	return errors.Join(fallos...)
}

// Comprobar es lo que mira antes de firmar un puesto de este mismo servidor: que el fichero del motor sea, byte a byte, el que sale de lo aprendido, y que su puerta tenga ya
// los dos. Lo que falte lo consigue ella sola: mientras, dice que todavía no. Da la huella de lo aprendido.
func (q *Custodia) Comprobar(_ context.Context, nuevo, antes tipos.Manifiesto) (string, error) {
	p, tapa := deFicha(nuevo), ""
	if antes.Parche != nil {
		tapa = antes.Parche.Archivo
	}
	b, _ := json.Marshal(nuevo.Parche)
	k := [4]string{p.sabe, p.motor, sobre.ID(b), tapa + "\n" + nuevo.Modelo.Origen}
	q.mu.Lock()
	r, ya := q.mirado[k]
	sabe, motor := q.tengo[p.sabe], q.tengo[p.motor]
	q.mu.Unlock()
	if !ya && sabe {
		b, err := os.ReadFile(q.ruta(p.sabe, extSabe))
		if err != nil {
			return "", err
		}
		if r.huella, r.err = aprendido.Huella(b); r.err == nil {
			r.err = Revisar(nuevo, antes, b)
		}
		q.mu.Lock()
		if len(q.mirado) > 100 {
			clear(q.mirado)
		}
		q.mirado[k], ya = r, true
		q.mu.Unlock()
	}
	if ya && (r.err != nil || sabe && motor) {
		return r.huella, r.err
	}
	q.mu.Lock()
	q.pide[p.es()] = peticion{p, time.Now().Add(max(q.dia(), time.Minute))}
	q.mu.Unlock()
	select {
	case q.despierta <- struct{}{}: // que no espere a que le toque
	default:
	}
	if f := q.fallo(); f != "" {
		return "", errors.New("la puerta de este servidor no consigue lo aprendido: " + f)
	}
	return "", errors.New("la puerta de este servidor todavía está consiguiendo lo aprendido")
}

// Conservar guarda lo que ha examinado una nota que le sale a este servidor, aunque todavía no esté aprobada: puede que después ya no se encuentre.
func (q *Custodia) Conservar(sabe []byte) error {
	sha := sobre.ID(sabe)
	if q.hay(sha) {
		return nil
	}
	if err := os.MkdirAll(q.c.Dir, 0o700); err != nil {
		return err
	}
	if err := escribir(q.ruta(sha, extSabe), sabe); err != nil {
		return err
	}
	q.ofrecer(sha, extSabe)
	return nil
}

// Leer da algo aprendido que ya esté en esta puerta.
func (q *Custodia) Leer(sha string) ([]byte, error) {
	if !q.hay(sha) {
		return nil, errors.New("todavía no lo tengo")
	}
	return os.ReadFile(q.ruta(sha, extSabe))
}
