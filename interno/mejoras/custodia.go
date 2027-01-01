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
	// Bajar deja uno grande en el disco y dice dónde: así lo comparte con los puestos de este servidor. nil = lo baja ella.
	Bajar func(ctx context.Context, sha string, sitios []string) (string, error)
	Lista func() vigencias.Lista
	// Permitidas son las que quiere aprobar el dueño de este servidor. Nota es la última aprobada que dice que mejora lo de ahora: aún no lo usa nadie y ya se guarda.
	Permitidas func() []Donde
	Nota       func(ctx context.Context) (*notas.Aprobada, error)
	// Notas son las aprobadas de las semanas que todavía se miran, de la más nueva a la más vieja, se tenga o no su fichero. Las anunciadas las ve ella.
	Notas func(ctx context.Context) ([]Donde, error)
	// Examinan son los ficheros de los exámenes abiertos, por su sha256. Esos no se borran aunque no quepa todo: lo que aprende una aspirante lo pone cualquiera, y con mucha basura se iría lo de las demás.
	Examinan func() []string
	// Partidas es lo que ya sabían al empezar las aspirantes que se examinan, por su sha256, y dónde dice cada una que está lo suyo. Quien contesta lo necesita, y quien lo publicó puede quitarlo antes de que acabe el plazo.
	Partidas func() map[string][]string
	// De dónde se saca además lo aprendido: las mesas que se conocen y los ficheros, por su sha256, que han dejado las mesas de este mismo servidor.
	Mesas   func(ctx context.Context) []string
	Finales func(ctx context.Context) map[string]string
	// Sabe dice dónde más puede estar: ficheros de este disco y direcciones que ya trae el programa. La ficha solo nombra el del motor.
	Sabe     func(sha string) (ficheros, sitios []string)
	Registro *slog.Logger
}

// Custodia hace que una puerta guarde y dé lo que ha aprendido la red: el fichero que abre el motor, que hace falta para contestar y para trabajar, y lo mismo tal como
// salió de la carrera, que hace falta para seguir enseñando desde ahí. Es lo de las vigencias que valen, lo de las que están en su aviso o quiere aprobar alguien, y lo
// que tiene una nota buena y todavía no usa nadie. Y las propias notas de las semanas, desde que se anuncian, con su examen: sin ellas ningún puesto sabe cuánto se crea, y nadie puede
// repetir la cuenta. Así ni la red ni la carrera siguiente dependen del sitio donde se publicó, ni de ninguna mesa.
type Custodia struct {
	c         ConfigCustodia
	despierta chan struct{}

	pasadas int                  // acciones del principio de la lista que ya no pueden cambiar
	espera  map[string]time.Time // las que están en su aviso: no van todas las puertas a la vez a por ellas
	avisos  []Donde              // las notas de alguna semana que están en su aviso
	falta   map[string]time.Time // cuándo se dijo de cada nota que no se consigue, para no repetirlo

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
	// maxDisco es lo que ocupan como mucho todas juntas. Con el modelo grande, cada una son 116 MB, y con tres aspirantes son cuatro por semana: caben las de cuarenta DIA, con sus exámenes.
	maxDisco  = 4 << 30
	maxAvisos = 3  // vigencias en su aviso que se guardan a la vez
	diasDeMas = 40 // DIA que se guarda lo que ya no hace falta: lo que tarda de sobra una nota en aprobarse
	extSabe   = ".safetensors"
	extMotor  = ".gguf"
	extNota   = ".nota"
	extExamen = ".examen"
	// maxExamenes es lo que ocupan como mucho los exámenes de las notas: si no caben todos, faltan los más viejos. Las notas, que son medio KB, se guardan siempre.
	maxExamenes = 512 << 20
	// SemanasDeNota son las que se miran hacia atrás.
	SemanasDeNota = 60
)

func NuevaCustodia(c ConfigCustodia) *Custodia {
	if c.Registro == nil {
		c.Registro = slog.New(slog.DiscardHandler)
	}
	return &Custodia{c: c, despierta: make(chan struct{}, 1), espera: map[string]time.Time{}, falta: map[string]time.Time{}, tengo: map[string]bool{}, pide: map[string]peticion{}, mirado: map[[4]string]resultado{}}
}

func (q *Custodia) dia() time.Duration { return time.Duration(q.c.Red.Perfil.Dia) * time.Second }

func (q *Custodia) hay(sha string) bool { q.mu.Lock(); defer q.mu.Unlock(); return q.tengo[sha] }

func (q *Custodia) ruta(sha, ext string) string { return filepath.Join(q.c.Dir, sha+ext) }

// Correr lo tiene al día hasta que se cancele ctx.
func (q *Custodia) Correr(ctx context.Context) error {
	q.recordar()
	for ctx.Err() == nil {
		dice, espera := "", min(max(q.dia()/24, time.Second), 10*time.Minute)
		if err := q.Vuelta(ctx); errors.Is(err, vigencias.ErrBajando) {
			q.c.Registro.Info("consiguiendo lo que ha aprendido la red", "como_va", err)
			dice, espera = err.Error(), min(espera, 30*time.Second)
		} else if err != nil && ctx.Err() == nil {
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
		case <-time.After(espera):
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
		if ext = "." + ext; ext != extSabe && ext != extMotor && ext != extNota && ext != extExamen {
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
	siguen := map[string]bool{}
	for _, p := range quiero {
		siguen[p.sabe] = true
	}
	q.guardarNotas(ctx, siguen)
	if len(quiero) == 0 && err != nil {
		return err // sin saber qué hay no se toca nada
	}
	fallos, ocupan, piezas := []error{err}, int64(0), 0
	for _, p := range quiero {
		delete(siguen, p.sabe) // ahora, las que caben
	}
	for _, p := range quiero {
		if ocupan += 3 * max(p.bytes, 1<<20); ocupan > maxDisco/2 && piezas >= 2 { // siempre caben dos; y la otra mitad, para lo que se examina
			break
		}
		piezas++
		siguen[p.sabe], siguen[p.motor] = true, true
		if err := q.guardar(ctx, p); err != nil {
			fallos = append(fallos, err)
		}
	}
	if q.c.Partidas != nil {
		for sha, sitios := range q.c.Partidas() {
			if siguen[sha] = true; q.hay(sha) || ctx.Err() != nil {
				continue
			}
			x := os.MkdirAll(q.c.Dir, 0o700)
			if x == nil {
				x = q.bajar(ctx, append(q.enPuertas(sha), sitios...), sha, q.ruta(sha, extSabe))
			}
			if x == nil {
				q.ofrecer(sha, extSabe)
			}
			q.decir(sha, "no consigo lo que ya sabía al empezar una aspirante que se examina", x)
		}
	}
	if err == nil {
		if q.c.Examinan != nil {
			for _, sha := range q.c.Examinan() {
				siguen[sha] = true
			}
		}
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

// guardarNotas consigue las notas anunciadas y aprobadas, y el examen de cada una, y las da como lo demás. Que falte una se dice y no para nada: lo aprendido se guarda igual.
func (q *Custodia) guardarNotas(ctx context.Context, siguen map[string]bool) {
	l := slices.Clone(q.avisos)
	if q.c.Notas != nil {
		mas, err := q.c.Notas(ctx)
		q.decir("notas", "no consigo saber qué notas hay aprobadas", err)
		l = append(l, mas...)
	}
	ocupan := int64(0)
	for _, d := range l {
		if ctx.Err() == nil && !siguen[d.Sha256] {
			siguen[d.Sha256] = true
			q.decir(d.Sha256, "no consigo la nota de una semana, o su examen", q.guardarNota(ctx, d, siguen, &ocupan))
		}
	}
	// Y la de lo que se usa, aunque sea de hace mucho.
	viejas, _ := filepath.Glob(filepath.Join(q.c.Dir, "*"+extNota))
	for _, f := range viejas {
		if b, err := os.ReadFile(f); err == nil {
			if n, err := notas.Leer(b); err == nil && siguen[n.Despues] {
				siguen[sobre.ID(b)], siguen[n.Examen] = true, true
			}
		}
	}
}

func (q *Custodia) guardarNota(ctx context.Context, d Donde, siguen map[string]bool, ocupan *int64) error {
	if err := os.MkdirAll(q.c.Dir, 0o700); err != nil {
		return err
	}
	b, err := os.ReadFile(q.ruta(d.Sha256, extNota))
	if err != nil || sobre.ID(b) != d.Sha256 {
		if b, err = vigencias.Pedir(ctx, q.c.Traer, d.Sha256, ""); err != nil && d.Direccion != "" {
			b, err = vigencias.Pedir(ctx, q.c.Traer, d.Sha256, d.Direccion)
		}
		if err == nil && sobre.ID(b) != d.Sha256 {
			err = errors.New("lo que dan es otra cosa")
		}
		if err == nil {
			err = escribir(q.ruta(d.Sha256, extNota), b)
		}
		if err != nil {
			return fmt.Errorf("la nota %.12s…: %w", d.Sha256, err)
		}
		q.c.Registro.Info("esta puerta ya da la nota de una semana", "sha256", d.Sha256)
	}
	if !q.hay(d.Sha256) {
		q.ofrecer(d.Sha256, extNota)
	}
	n, err := notas.Leer(b)
	if err != nil {
		return nil // no es una nota: nadie la va a pedir como tal
	}
	examen := q.ruta(n.Examen, extExamen)
	if !q.hay(n.Examen) {
		if *ocupan > maxExamenes {
			return nil
		}
		if err := q.bajar(ctx, slices.DeleteFunc(append(q.enPuertas(n.Examen), n.Donde), func(u string) bool { return u == "" }), n.Examen, examen); err != nil {
			return fmt.Errorf("el examen %.12s… de la semana %d: %w", n.Examen, n.Semana, err)
		}
		q.ofrecer(n.Examen, extExamen)
	}
	if i, err := os.Stat(examen); err == nil {
		*ocupan += i.Size()
	}
	if *ocupan <= maxExamenes {
		siguen[n.Examen] = true
	}
	return nil
}

// decir avisa de un fallo, y si sigue, otra vez cada DIA.
func (q *Custodia) decir(de, que string, err error) {
	if err == nil || errors.Is(err, vigencias.ErrBajando) || errors.Is(err, context.Canceled) {
		delete(q.falta, de)
		return
	}
	if time.Since(q.falta[de]) > max(q.dia(), 10*time.Minute) {
		q.falta[de] = time.Now()
		q.c.Registro.Warn(que+"; lo vuelvo a intentar, y lo demás sigue", "error", err)
	}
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
	if clave, d, ok := aprueba(red, a); ok {
		for n := 1; n <= 5000; n++ {
			if clave == vigencias.Clave(n) {
				return n, d, true
			}
		}
	}
	return 0, d, false
}

// aprueba dice qué nombre del Registro y qué fichero apunta una acción del Fondo, si es de las que aprueban algo.
func aprueba(red perfil.Red, a cadena.Accion) (clave [32]byte, d Donde, ok bool) {
	metodo, args, ok := cadena.LeerDatos("Registro", a.Datos)
	if !ok || metodo != "aprobar" || !strings.EqualFold(sobre.Dir(a.Destino), red.Contratos.Registro) {
		return clave, d, false
	}
	sha := args[1].([32]byte)
	return args[0].([32]byte), Donde{hex.EncodeToString(sha[:]), args[2].(string)}, true
}

// notaDeAccion dice si una acción aprobaría la nota de alguna de las últimas semanas.
func notaDeAccion(red perfil.Red, a cadena.Accion, ahora int64) (d Donde, es bool) {
	d, _, es = NotaDeAccion(red, a, ahora)
	return d, es
}

// NotaDeAccion dice además de qué semana. De cuál es, si no es de la IA de la red, lo dice su dirección (notas.AspiranteDe).
func NotaDeAccion(red perfil.Red, a cadena.Accion, ahora int64) (d Donde, semana uint32, es bool) {
	clave, d, ok := aprueba(red, a)
	aspirante := notas.AspiranteDe(d.Direccion)
	hoy := max(ahora-red.Contratos.Genesis, 0) / red.Perfil.Epoca()
	for e := hoy; ok && e >= 0 && e > hoy-SemanasDeNota; e-- {
		if clave == notas.ClaveDe(aspirante, uint32(e)) {
			return d, uint32(e), true
		}
	}
	return d, 0, false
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
	q.avisos = nil
	for _, a := range l {
		pie := a.EnPie(ahora, q.c.Red.Perfil.Dia)
		if seguidas = seguidas && !pie; seguidas {
			q.pasadas++ // terminada: no vuelve a cambiar
		}
		if !pie {
			continue
		}
		if d, es := notaDeAccion(q.c.Red, a.Accion, ahora); es {
			q.avisos = append(q.avisos, d)
			continue
		}
		if len(r) == maxAvisos {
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
	if p.motor == "" || q.hay(p.motor) || errors.Is(errSabe, vigencias.ErrBajando) { // en cuanto llegue, el del motor sale de ahí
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
	if q.c.Sabe != nil {
		cerca, mas := q.c.Sabe(p.sabe)
		for _, f := range cerca {
			if b, err := os.ReadFile(f); err == nil && sobre.ID(b) == p.sabe {
				return escribir(destino, b)
			}
		}
		sitios = append(sitios, mas...)
	}
	for _, u := range p.fuentes {
		sitios = append(sitios, vigencias.Junto(u, p.sabe))
	}
	if p.nota != nil {
		sitios = append(sitios, vigencias.Junto(p.nota.Donde, p.sabe))
	}
	sitios = slices.DeleteFunc(sitios, func(u string) bool { return u == "" })
	var fallos []error
	if err := q.bajar(ctx, sitios, p.sabe, destino); err == nil || ctx.Err() != nil || errors.Is(err, vigencias.ErrBajando) {
		return err
	} else {
		fallos = append(fallos, err)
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

// bajar deja en el disco lo que tenga ese sha256, lo dé quien lo dé. Si se corta, la vez siguiente sigue por donde iba.
func (q *Custodia) bajar(ctx context.Context, sitios []string, sha, destino string) error {
	if n, err := descarga.Libre(q.c.Dir); err == nil && n < aprendido.MaxBytes+512<<20 {
		return fmt.Errorf("al disco le quedan %s", descarga.Tamano(int64(min(n, 1<<62))))
	}
	if q.c.Bajar == nil {
		_, err := descarga.PorSha(ctx, q.c.HTTP, q.c.Dir, filepath.Base(destino), sha, aprendido.MaxBytes, sitios, nil)
		return err
	}
	ruta, err := q.c.Bajar(ctx, sha, sitios)
	if err != nil {
		return err
	}
	if os.Link(ruta, destino) == nil {
		return nil
	}
	b, err := os.ReadFile(ruta)
	if err == nil && sobre.ID(b) != sha {
		err = errors.New("lo que se ha bajado no es ese fichero")
	}
	if err != nil {
		return err
	}
	return escribir(destino, b)
}

// limpiar borra lo que lleva un tiempo sin hacer falta, y antes si no cabe todo: primero lo más viejo. Lo que se examina ahora es lo último que llega y todas las puertas tienen lo mismo: borrando por el nombre
// desaparecería de todas a la vez. Se espera por si solo es que ahora no se consigue saber.
func (q *Custodia) limpiar(siguen map[string]bool) error {
	l, err := os.ReadDir(q.c.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	fallos, ocupan, cuando := []error{err}, int64(0), map[string]time.Time{}
	for _, x := range l {
		if i, err := x.Info(); err == nil {
			ocupan, cuando[x.Name()] = ocupan+i.Size(), i.ModTime()
		}
	}
	slices.SortStableFunc(l, func(a, b os.DirEntry) int { return cuando[a.Name()].Compare(cuando[b.Name()]) })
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
func (q *Custodia) Conservar(sabe []byte) error { return q.conservar(sabe, extSabe) }

// ConservarNota hace lo mismo con la nota y con su examen: quien la publicó puede desaparecer justo después de anunciarla.
func (q *Custodia) ConservarNota(nota, examen []byte) error {
	return errors.Join(q.conservar(nota, extNota), q.conservar(examen, extExamen))
}

func (q *Custodia) conservar(b []byte, ext string) error {
	sha := sobre.ID(b)
	if len(b) == 0 || q.hay(sha) {
		return nil
	}
	if err := os.MkdirAll(q.c.Dir, 0o700); err != nil {
		return err
	}
	if err := escribir(q.ruta(sha, ext), b); err != nil {
		return err
	}
	q.ofrecer(sha, ext)
	return nil
}

// Leer da algo que ya esté en esta puerta.
func (q *Custodia) Leer(sha string) (b []byte, err error) {
	if !q.hay(sha) {
		return nil, errors.New("todavía no lo tengo")
	}
	for _, ext := range []string{extSabe, extExamen, extNota, extMotor} {
		if b, err = os.ReadFile(q.ruta(sha, ext)); err == nil {
			return b, nil
		}
	}
	return nil, err
}
