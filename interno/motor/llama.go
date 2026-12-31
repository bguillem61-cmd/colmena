package motor

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"colmena/interno/descarga"
	"colmena/interno/tipos"
)

// VersionMotor es la única versión del motor oficial con la que se trabaja. Cambiarla cambia el
// ruido entre ordenadores: hay que volver a medir los umbrales.
const VersionMotor = descarga.VersionMotor

const (
	fichasContexto = 4096
	caidasMaximas  = 3
	plazoCaidas    = 10 * time.Minute
)

// plazoPaso es lo máximo que se espera por una ficha: si se agota, el motor está colgado. Es muy
// generoso, para ordenadores lentos que leen textos largos. Variable para poder probarlo.
var plazoPaso = func(nuevas int) time.Duration { return time.Minute + time.Duration(nuevas)*time.Second/4 }

// guardaCharla es lo que se conserva una conversación ya contestada, por si la misma persona sigue y no hay
// que leerla otra vez entera. Después se borra. Variable para poder probarlo.
var guardaCharla = 2 * time.Minute

// ErrCerrado: se pidió algo a un motor que ya se había cerrado.
var ErrCerrado = errors.New("el motor de IA está cerrado")

// ErrLarga: la entrada y la respuesta pedida no caben en la memoria de trabajo del modelo.
var ErrLarga = errors.New("el texto es demasiado largo para este modelo")

// CfgLlama dice cómo abrir el motor oficial. Solo Manifiesto es obligatorio si el programa se
// instaló con el motor al lado o si Datos ya contiene lo que baja descarga.Motor y descarga.Modelo.
type CfgLlama struct {
	Manifiesto  tipos.Manifiesto
	Datos       string       // carpeta de datos del programa (dentro: motor/ y modelos/)
	Carpeta     string       // carpeta que contiene llama-server; vacía = buscarla
	Modelo      string       // ruta del fichero del modelo; vacía = Datos/modelos/<archivo del manifiesto>
	Parche      string       // ruta del parche; vacía = Datos/modelos/<archivo del parche>
	Hilos       int          // 0 = núcleos físicos menos uno
	Dispositivo string       // vacío = procesador; Automatico = la tarjeta gráfica si el modelo cabe; "grafica" = la primera que haya (experimental); "procesador" = solo él
	SinRecuerdo bool         // olvidar cada conversación nada más contestarla, aunque la misma persona siga
	Aviso       func(string) // mensajes de estado para la persona; puede ser nil
}

// Llama maneja el programa oficial llama-server, sin modificar, como proceso hijo.
type Llama struct {
	base    Base
	cfg     CfgLlama
	carpeta string
	modelo  string
	parche  string
	letra   int32 // ficha de una letra normal; ver Siguientes

	turno    chan struct{}   // un trabajo a la vez
	arranque chan struct{}   // un arranque a la vez
	vida     context.Context // termina con Cerrar
	acabar   context.CancelFunc

	mu        sync.Mutex // protege lo que sigue; nunca se espera nada largo con él tomado
	info      Info
	aparato   string // tarjeta gráfica en uso; vacío = procesador
	fuera     bool   // con la tarjeta: los especialistas, en la memoria del ordenador
	cache     int64  // y cuántos MiB de tarjeta se dejan para los que más se usan
	proc      *proceso
	caidas    []time.Time
	causa     error // de la última caída
	reinicios int
	cerrado   bool

	// Solo lo toca quien tiene el turno.
	previas []int32          // fichas que el motor ya tiene en su memoria
	reusar  bool             // se puede aprovechar lo que recuerda el motor
	charla  []int32          // última conversación, pregunta y respuesta; vacía si no hay o ya se ha borrado
	leidas  int              // cuántas de esas fichas son de la pregunta
	vez     int              // trabajos empezados
	piezas  map[int32][]byte // bytes de cada ficha vista
}

// AbrirLlama comprueba los ficheros, arranca el motor y espera a que esté listo.
func AbrirLlama(cfg CfgLlama) (Motor, error) {
	m, err := AbrirLlamaCtx(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// AbrirLlamaCtx es AbrirLlama con posibilidad de cancelar mientras se comprueba o arranca.
func AbrirLlamaCtx(ctx context.Context, cfg CfgLlama) (*Llama, error) {
	m := &Llama{cfg: cfg, turno: make(chan struct{}, 1), arranque: make(chan struct{}, 1), piezas: map[int32][]byte{}}
	m.vida, m.acabar = context.WithCancel(context.Background())
	if err := m.abrir(ctx); err != nil {
		m.Cerrar()
		return nil, err
	}
	return m, nil
}

func (m *Llama) abrir(ctx context.Context) (err error) {
	cfg, man := m.cfg, m.cfg.Manifiesto
	if man.Modelo.Sha256 == "" || man.Modelo.Archivo == "" {
		return errors.New("falta el manifiesto del modelo")
	}
	if man.Motor != "" && man.Motor != VersionMotor {
		return fmt.Errorf("este programa trae el motor %s y el modelo pide el %s: hay que actualizar el programa", VersionMotor, man.Motor)
	}
	m.base = NuevaBase(m, man.Fin, man.Prohibidas)
	if m.carpeta, err = CarpetaPara(cfg.Carpeta, cfg.Datos, man); err != nil {
		return err
	}
	if cfg.Dispositivo == "" && man.Modelo.Especialistas > 0 {
		cfg.Dispositivo, m.cfg.Dispositivo = Automatico, Automatico
	}
	if m.modelo, err = rutaFichero(cfg.Modelo, cfg.Datos, man.Modelo.Archivo); err != nil {
		return err
	}
	m.aviso("Comprobando el modelo…")
	if err = descarga.Comprobar(ctx, m.modelo, man.Modelo.Sha256, man.Modelo.Bytes); err != nil {
		return fmt.Errorf("el fichero del modelo no es el acordado: %w", err)
	}
	m.info = Info{Motor: VersionMotor, Modelo: strings.ToLower(man.Modelo.Sha256), MaxCtx: fichasContexto, Clase: claseProcesador()}
	if p := man.Parche; p != nil {
		if p.Tipo != "lora" && p.Tipo != "vector" {
			return fmt.Errorf("el modelo usa un parche de tipo %q que este programa no conoce", p.Tipo)
		}
		if m.parche, err = rutaFichero(cfg.Parche, cfg.Datos, p.Archivo); err != nil {
			return err
		}
		if err = descarga.Comprobar(ctx, m.parche, p.Sha256, p.Bytes); err != nil {
			return fmt.Errorf("el fichero de la mejora no es el acordado: %w", err)
		}
		m.info.Parche = strings.ToLower(p.Sha256)
	}
	if cfg.Dispositivo != "" && cfg.Dispositivo != "procesador" {
		if err = m.elegirGrafica(ctx); err != nil {
			return err
		}
	}
	m.aviso("Arrancando el motor de IA…")
	if _, err = m.asegurar(ctx); err != nil {
		return err
	}
	return m.prepararLetra(ctx)
}

// Preparar baja lo que falte (motor, modelo y mejora) a la carpeta de datos, lo comprueba y devuelve
// lo necesario para abrirlo. avance puede ser nil; que dice qué se está bajando.
func Preparar(ctx context.Context, datos string, man tipos.Manifiesto, avance func(que string, hechos, total int64)) (CfgLlama, error) {
	de := func(que string) func(int64, int64) {
		return func(h, t int64) {
			if avance != nil {
				avance(que, h, t)
			}
		}
	}
	c := CfgLlama{Manifiesto: man, Datos: datos}
	if err := EsteEquipo().Apto(man); err != nil {
		return c, err
	}
	var err error
	if c.Carpeta, err = CarpetaPara("", "", man); err != nil { // si el instalador ya trajo el motor, no se baja
		if c.Carpeta, err = descarga.MotorVariante(ctx, datos, VarianteMotor(man), de("motor")); err != nil {
			return c, err
		}
	}
	if c.Modelo, err = descarga.Modelo(ctx, datos, man, de("modelo")); err != nil {
		return c, err
	}
	c.Parche, err = descarga.Parche(ctx, datos, man, de("mejora"))
	return c, err
}

// MuestreoTarea: así se escriben los trabajos que crean monedas. Sin marca.
func MuestreoTarea(man tipos.Manifiesto, semilla int64) Muestreo {
	return Muestreo{TMil: man.Muestreo.TMil, MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: semilla}
}

// MuestreoConversacion: así se escribe a las personas. Siempre con la marca pública y nunca con menos
// variedad de 0,5, porque la marca no se notaría. tMil = 0 usa lo que diga el manifiesto.
func MuestreoConversacion(man tipos.Manifiesto, tMil int, semilla int64) Muestreo {
	if tMil <= 0 {
		tMil = man.Muestreo.TMil
	}
	return Muestreo{TMil: min(max(tMil, 500), 1200), MinPMil: man.Muestreo.MinPMil, K: man.Muestreo.K, Semilla: semilla, Marca: true}
}

func (m *Llama) aviso(s string) {
	if m.cfg.Aviso != nil {
		m.cfg.Aviso(s)
	}
}

func (m *Llama) hilos() int {
	if m.cfg.Hilos > 0 {
		return m.cfg.Hilos
	}
	return max(1, NucleosFisicos()-1)
}

func ejecutable() string {
	if runtime.GOOS == "windows" {
		return "llama-server.exe"
	}
	return "llama-server"
}

func existe(ruta string) bool {
	i, err := os.Stat(ruta)
	return err == nil && i.Mode().IsRegular()
}

// BuscarCarpeta encuentra la carpeta del motor. Nunca mira en el PATH: podría haber otra versión.
func BuscarCarpeta(pedida, datos string) (string, error) {
	var sitios []string
	if pedida != "" {
		sitios = append(sitios, pedida)
	} else {
		if exe, err := os.Executable(); err == nil {
			if r, err := filepath.EvalSymlinks(exe); err == nil {
				exe = r
			}
			d := filepath.Dir(exe)
			sitios = append(sitios, filepath.Join(d, "motor"), filepath.Join(d, "llama-"+VersionMotor),
				filepath.Join(d, "..", "Resources", "motor"), filepath.Join(d, "..", "lib", "colmena", "motor"))
		}
		if datos != "" {
			sitios = append(sitios, descarga.CarpetaMotor(datos))
		}
	}
	for _, s := range sitios {
		for _, d := range []string{s, filepath.Join(s, "llama-"+VersionMotor)} {
			if existe(filepath.Join(d, ejecutable())) {
				return filepath.Abs(d)
			}
		}
	}
	if pedida != "" {
		return "", fmt.Errorf("en la carpeta %s falta %s. Si estaba antes, puede que el antivirus lo haya apartado", pedida, ejecutable())
	}
	return "", errors.New("no está el motor de IA en este ordenador: hay que descargarlo antes de empezar")
}

func rutaFichero(pedida, datos, nombre string) (string, error) {
	if pedida != "" {
		return filepath.Abs(pedida)
	}
	if datos == "" {
		return "", fmt.Errorf("no se ha dicho dónde está %s", nombre)
	}
	if nombre != filepath.Base(nombre) || nombre == "." || nombre == ".." || strings.ContainsAny(nombre, `/\:`) {
		return "", fmt.Errorf("nombre de fichero no permitido: %q", nombre)
	}
	return filepath.Abs(filepath.Join(descarga.CarpetaModelos(datos), nombre))
}

// argumentos fijos: con otros distintos cambiaría el ruido o se gastaría más memoria.
func (m *Llama) argumentos() ([]string, error) {
	n, lote := strconv.Itoa(m.hilos()), "256"
	d, fuera, cache := m.grafica()
	if d != "" && m.cfg.Manifiesto.Modelo.Especialistas > 0 {
		lote = "512"
	}
	a := []string{"-m", m.modelo, "--host", "127.0.0.1", "--port", "0", "-c", strconv.Itoa(fichasContexto), "-np", "1",
		"-b", lote, "-ub", lote, "-fa", "off", "-ctk", "f16", "-ctv", "f16", "-fit", "off", "--swa-full",
		"-ctxcp", "0", "-cram", "0", "-lzm", "on", "--no-mmproj", "--no-ui", "--no-slots", "--offline",
		"--cors-origins", "localhost", "--reasoning", "off", "-t", n, "-tb", n, "--prio", "-1", "--log-colors", "off", "-lv", "3"}
	if d == "" {
		a = append(a, "--device", "none", "--no-op-offload")
	} else {
		a = append(a, "--device", d, "-ngl", "all", "-sm", "none")
		if fuera {
			a = append(a, "-cmoe")
		}
		if fuera && cache >= cacheMinima { // medido en una RTX 3060 de 12 GB: con 7.000 MiB escribe a 33 fichas por segundo y lee a 528; sin esto, a 19 y a 152
			a = append(a, "-lm", "none", "--moe-cache-mib", strconv.FormatInt(cache, 10))
		}
	}
	if p := m.cfg.Manifiesto.Parche; p != nil {
		e := p.Escala
		if e == "" {
			e = "1"
		}
		if v, err := strconv.ParseFloat(e, 64); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("la escala de la mejora no es un número: %q", p.Escala)
		}
		r, err := rutaParaLista(m.carpeta, m.parche)
		if err != nil {
			return nil, err
		}
		op := "--lora-scaled"
		if p.Tipo == "vector" {
			op = "--control-vector-scaled"
		}
		a = append(a, op, entreComillas(r+":"+e))
	}
	return a, nil
}

// rutaParaLista: el motor separa "ruta:escala" por los dos puntos, así que la ruta no puede
// llevarlos (C:\ en Windows). Se da relativa a la carpeta del motor, que es donde arranca.
func rutaParaLista(carpeta, ruta string) (string, error) {
	if !strings.Contains(ruta, ":") {
		return ruta, nil
	}
	r, err := filepath.Rel(carpeta, ruta)
	if err != nil || strings.Contains(r, ":") {
		return "", fmt.Errorf("la mejora del modelo tiene que estar en el mismo disco que el motor y sin dos puntos en el nombre: %s", ruta)
	}
	return r, nil
}

func entreComillas(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func (m *Llama) Info() Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.info
}

// Reinicios dice cuántas veces ha habido que volver a arrancar el motor.
func (m *Llama) Reinicios() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reinicios
}

func (m *Llama) grafica() (aparato string, fuera bool, cache int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.aparato, m.fuera, m.cache
}

// enMarcha devuelve el motor si funciona. Si se ha caído lo apunta y dice si se puede arrancar otra
// vez (nil, nil) o si ya son demasiadas caídas.
func (m *Llama) enMarcha() (*proceso, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cerrado {
		return nil, ErrCerrado
	}
	if m.proc != nil {
		if m.proc.vivo() {
			return m.proc, nil
		}
		m.causa = m.proc.porque(false)
		m.caidas = append(m.caidas, time.Now())
		m.proc.cerrar(0)
		m.proc = nil
		m.reinicios++
	}
	for len(m.caidas) > 0 && time.Since(m.caidas[0]) > plazoCaidas {
		m.caidas = m.caidas[1:]
	}
	if len(m.caidas) < caidasMaximas {
		return nil, nil
	}
	if m.aparato == "" {
		return nil, fmt.Errorf("el motor de IA se ha cerrado solo %d veces en %d minutos. Prueba a reiniciar el ordenador; si sigue igual, este equipo no puede ayudar por ahora. Última vez: %w", len(m.caidas), int(plazoCaidas.Minutes()), m.causa)
	}
	m.aviso("La tarjeta gráfica falla con este modelo: se sigue solo con el procesador.")
	m.aparato, m.info.Clase, m.caidas = "", claseProcesador(), nil
	return nil, nil
}

// asegurar devuelve un motor en marcha y lo vuelve a arrancar si se cayó, con límite.
func (m *Llama) asegurar(ctx context.Context) (*proceso, error) {
	if p, err := m.enMarcha(); p != nil || err != nil {
		return p, err
	}
	select {
	case m.arranque <- struct{}{}:
		defer func() { <-m.arranque }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	c, fin := context.WithCancel(ctx)
	defer fin()
	defer context.AfterFunc(m.vida, fin)() // Cerrar también interrumpe un arranque
	for {
		if p, err := m.enMarcha(); p != nil || err != nil { // otro pudo arrancarlo mientras tanto
			return p, err
		}
		args, err := m.argumentos()
		if err != nil {
			return nil, err
		}
		p, err := arrancar(c, m.carpeta, args)
		if err == nil {
			m.mu.Lock()
			if m.cerrado {
				m.mu.Unlock()
				p.cerrar(0)
				return nil, ErrCerrado
			}
			m.proc = p
			m.info.MaxCtx = min(fichasContexto, p.contexto)
			m.mu.Unlock()
			return p, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if m.vida.Err() != nil {
			return nil, ErrCerrado
		}
		var fijo *errorFijo
		if errors.As(err, &fijo) {
			return nil, err // no se arregla repitiendo
		}
		m.mu.Lock()
		m.caidas, m.causa, m.cache = append(m.caidas, time.Now()), err, m.cache/2 // quizá no cabía
		rendirse := len(m.caidas) >= caidasMaximas && m.aparato == ""
		m.mu.Unlock()
		if rendirse {
			return nil, err
		}
	}
}

// pedir hace una petición al motor. Si el motor se ha caído, lo arranca y repite: todas las
// peticiones llevan dentro todo lo que hace falta, así que repetirlas no cambia nada.
func (m *Llama) pedir(ctx context.Context, ruta string, limite time.Duration, cuerpo, destino any) error {
	b, err := json.Marshal(cuerpo)
	if err != nil {
		return err
	}
	for intento := 0; ; intento++ {
		p, err := m.asegurar(ctx)
		if err != nil {
			return err
		}
		c, fin := context.WithTimeout(ctx, limite)
		err = p.pedir(c, ruta, b, destino)
		agotado := c.Err() != nil && ctx.Err() == nil
		fin()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var r *errorRespuesta
		switch {
		case errors.As(err, &r) && r.codigo < 500:
			return err // el motor contestó que no: repetir daría lo mismo
		case r != nil || errors.Is(err, errNumeros):
			p.tirar(err) // sigue en marcha pero ya no calcula: pasa con algunas tarjetas gráficas
		case agotado:
			p.tirar(errors.New("el motor se había quedado parado"))
		default:
			p.esperarFin(300 * time.Millisecond) // puede que esté terminando de caerse
		}
		if intento >= caidasMaximas {
			return fmt.Errorf("el motor de IA no contesta: %w", err)
		}
	}
}

var errNumeros = errors.New("el motor da números imposibles")

type opcionJSON struct {
	ID    int32    `json:"id"`
	LP    *float64 `json:"logprob"` // null si el cálculo ha dado algo que no es un número
	Bytes []int    `json:"bytes"`
}

type pasoJSON struct {
	P []struct {
		Top []opcionJSON `json:"top_logprobs"`
	} `json:"completion_probabilities"`
}

// sirve comprueba la respuesta de un paso antes de usarla.
func (r *pasoJSON) sirve() error {
	if len(r.P) == 0 || len(r.P[0].Top) == 0 {
		return errors.New("el motor de IA no ha dado las opciones de la siguiente ficha")
	}
	for _, o := range r.P[0].Top {
		if o.LP == nil || *o.LP > 0.001 {
			return errNumeros
		}
	}
	return nil
}

// Siguientes pide al motor las mejores opciones tras unas fichas. Lo llama Base, una vez por ficha.
//
// La opción logit_bias obliga al motor a escoger una letra normal. Su elección no se usa para nada,
// pero si fuera media letra (parte de un emoji, por ejemplo) no devolvería las opciones. El empujón
// no cambia los valores devueltos, que salen de los números originales del modelo.
func (m *Llama) Siguientes(ctx context.Context, fichas []int32) ([]Paso, error) {
	if len(fichas) == 0 {
		return nil, errors.New("entrada vacía")
	}
	if c := m.Info().MaxCtx; len(fichas) >= c {
		return nil, fmt.Errorf("%w: %d fichas de %d", ErrLarga, len(fichas), c)
	}
	seguida := len(m.previas) > 0 && len(fichas) == len(m.previas)+1 && iguales(m.previas, fichas)
	k := m.cfg.Manifiesto.Muestreo.K
	if k <= 0 {
		k = 64
	}
	if len(m.base.Prohibidas) > 0 {
		k += 16 // las prohibidas se quitan después
	}
	nuevas := len(fichas)
	if seguida {
		nuevas = 1
	}
	var r pasoJSON
	m.previas = m.previas[:0]
	err := m.pedir(ctx, "/completion", plazoPaso(nuevas), map[string]any{
		"prompt": fichas, "n_predict": 1, "n_probs": k, "samplers": []string{"top_k"}, "top_k": 1,
		"logit_bias": [][2]any{{m.letra, 1000}}, "cache_prompt": seguida || m.reusar, "stream": false,
		"response_fields": []string{"completion_probabilities"},
	}, &r)
	if err != nil {
		return nil, err
	}
	m.previas = append(m.previas, fichas...)
	if len(m.piezas) > 60000 {
		m.piezas = map[int32][]byte{}
	}
	o := make([]Paso, 0, len(r.P[0].Top))
	for _, t := range r.P[0].Top {
		if *t.LP < -1e30 { // probabilidad cero
			continue
		}
		o = append(o, Paso{t.ID, *t.LP})
		if _, ya := m.piezas[t.ID]; !ya {
			b := make([]byte, len(t.Bytes))
			for i, x := range t.Bytes {
				b[i] = byte(x)
			}
			m.piezas[t.ID] = b
		}
	}
	return o, nil
}

// iguales dice si b empieza por a. b no puede ser más corta.
func iguales(a, b []int32) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// prepararLetra busca una letra sencilla que sea una sola ficha.
func (m *Llama) prepararLetra(ctx context.Context) error {
	for _, l := range []string{"a", "e", "o", "s", "."} {
		f, err := m.Fichas(ctx, l)
		if err != nil {
			return err
		}
		if len(f) == 1 {
			m.letra = f[0]
			return nil
		}
	}
	return errors.New("este modelo parte las letras de una forma que el programa no entiende")
}

// Fichas convierte texto en números de ficha. Las fichas especiales escritas a mano por una persona
// se tratan como texto normal: nadie puede hacerse pasar por el sistema.
func (m *Llama) Fichas(ctx context.Context, texto string) ([]int32, error) {
	if texto == "" {
		return nil, nil
	}
	var r struct {
		Tokens []int32 `json:"tokens"`
	}
	err := m.pedir(ctx, "/tokenize", time.Minute, map[string]any{"content": texto, "add_special": false, "parse_special": false}, &r)
	return r.Tokens, err
}

// Texto une las fichas de una respuesta. Las especiales no son texto y no se escriben.
func (m *Llama) Texto(ctx context.Context, fichas []int32) (string, error) {
	p, err := m.asegurar(ctx)
	if err != nil {
		return "", err
	}
	n := make([]int32, 0, len(fichas))
	for _, f := range fichas {
		// Las que no existen tampoco se le pasan al motor: vienen de fuera y podrían hacerlo caer.
		if !m.base.Prohibidas[f] && !m.base.Fin[f] && f >= 0 && int(f) < p.vocabulario {
			n = append(n, f)
		}
	}
	if len(n) == 0 {
		return "", nil
	}
	var r struct {
		Content string `json:"content"`
	}
	err = m.pedir(ctx, "/detokenize", time.Minute, map[string]any{"tokens": n}, &r)
	return r.Content, err
}

func (m *Llama) tomarTurno(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case m.turno <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// completos dice cuántos bytes del principio forman letras enteras.
func completos(b []byte) int {
	for i := 1; i <= utf8.UTFMax && i <= len(b); i++ {
		if c := b[len(b)-i]; utf8.RuneStart(c) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return len(b) - i
			}
			break
		}
	}
	return len(b)
}

// cabe comprueba la petición antes de gastar nada en ella.
func (m *Llama) cabe(p Peticion) error {
	if len(p.Entrada) == 0 {
		return errors.New("entrada vacía")
	}
	if u := p.Muestreo; u.K < 1 || u.K > 64 || u.TMil < 0 || u.TMil > 2000 || u.MinPMil < 0 || u.MinPMil > 1000 {
		return fmt.Errorf("forma de elegir palabras no válida: %+v", u)
	}
	if p.MaxFichas < 1 {
		return errors.New("hay que pedir al menos una ficha")
	}
	if c := m.Info().MaxCtx; len(p.Entrada)+p.MaxFichas > c {
		return fmt.Errorf("%w: la pregunta ocupa %d fichas y la respuesta hasta %d, y caben %d en total", ErrLarga, len(p.Entrada), p.MaxFichas, c)
	}
	return nil
}

// Generar escribe una respuesta ficha a ficha. cada recibe solo letras completas.
func (m *Llama) Generar(ctx context.Context, p Peticion, cada func(int32, string)) (r Respuesta, err error) {
	if err := m.cabe(p); err != nil {
		return Respuesta{Fin: "cancelado"}, err
	}
	if err := m.tomarTurno(ctx); err != nil {
		return Respuesta{Fin: "cancelado"}, err
	}
	defer func() { <-m.turno }()
	// En los trabajos se empieza siempre de cero, para que quien repasa haga justo la misma cuenta. En una
	// conversación, también, salvo que sea la anterior que sigue.
	m.reusar = p.Muestreo.Marca && m.sigue(ctx, p.Entrada)
	m.soltarCharla()
	if p.Muestreo.Marca {
		defer m.guardarCharla(p.Entrada, &r)
	}
	var resto []byte
	return m.base.Generar(ctx, p, func(f int32) {
		if cada == nil {
			return
		}
		resto = append(resto, m.piezas[f]...)
		n := completos(resto)
		t := strings.ToValidUTF8(string(resto[:n]), "\uFFFD")
		resto = append(resto[:0], resto[n:]...)
		cada(f, t)
	})
}

// sigue dice si una conversación nueva contiene entera la anterior, pregunta y respuesta: es la misma persona
// que continúa. Que empiece igual no basta: lo que tarda en salir la primera palabra le diría a cualquiera si
// la persona anterior había escrito eso.
func (m *Llama) sigue(ctx context.Context, entrada []int32) bool {
	n := m.leidas
	if len(m.charla) <= n || len(entrada) <= n || !iguales(m.charla[:n], entrada) {
		return false
	}
	if len(entrada) > len(m.charla) && iguales(m.charla, entrada) {
		return true
	}
	// La respuesta vuelve como texto y puede partirse en otras fichas: se comparan las letras.
	antes, e1 := m.Texto(ctx, m.charla[n:])
	ahora, e2 := m.Texto(ctx, entrada[n:])
	antes = recortar(antes)
	return e1 == nil && e2 == nil && antes != "" && strings.HasPrefix(ahora, antes)
}

// soltarCharla quita de nuestra memoria lo que quede del trabajo anterior. Lo llama quien tiene el turno.
func (m *Llama) soltarCharla() {
	clear(m.charla)
	clear(m.previas[:cap(m.previas)])
	m.charla, m.previas, m.leidas = m.charla[:0], m.previas[:0], 0
	m.vez++
}

// guardarCharla recuerda una conversación recién contestada y programa su olvido.
func (m *Llama) guardarCharla(entrada []int32, r *Respuesta) {
	m.charla, m.leidas = slices.Concat(entrada, r.Fichas), len(entrada)
	espera, vez := guardaCharla, m.vez
	if m.cfg.SinRecuerdo {
		espera = 0
	}
	time.AfterFunc(espera, func() { m.olvidar(vez) })
}

// olvidar borra una conversación también de la memoria del motor, haciéndole leer otra cosa. Si después ha
// habido otro trabajo no hace falta: ya la ha pisado.
func (m *Llama) olvidar(vez int) {
	if m.tomarTurno(m.vida) != nil {
		return
	}
	defer func() { <-m.turno }()
	if m.vez != vez {
		return
	}
	m.soltarCharla()
	clear(m.piezas)
	m.mu.Lock()
	p := m.proc
	m.mu.Unlock()
	if p != nil && p.vivo() { // si no está en marcha, ya no recuerda nada
		m.reusar = false
		_, _ = m.Siguientes(m.vida, []int32{m.letra})
	}
}

// Revisar repite la cuenta de una respuesta ajena con el modelo propio.
func (m *Llama) Revisar(ctx context.Context, p Peticion, r Respuesta) (tipos.Revision, error) {
	if err := m.cabe(p); err != nil {
		return tipos.Revision{}, err
	}
	q, err := m.asegurar(ctx)
	if err != nil {
		return tipos.Revision{}, err
	}
	if marca := imposible(p, r, m.base.Fin, q.vocabulario); marca != "" {
		return revisionImposible(r, marca), nil
	}
	if err := m.tomarTurno(ctx); err != nil {
		return tipos.Revision{}, err
	}
	defer func() { <-m.turno }()
	m.soltarCharla()
	m.reusar = false
	return m.base.Revisar(ctx, p, r)
}

// imposible detecta respuestas que el programa honrado no puede escribir, sin gastar cálculo.
// Devuelve la marca que explica por qué, o "".
func imposible(p Peticion, r Respuesta, fin map[int32]bool, vocabulario int) string {
	for i, f := range r.Fichas {
		if f < 0 || int(f) >= vocabulario {
			return "prohibida"
		}
		if fin[f] { // siguió escribiendo (y cobrando) después de terminar
			return "fin"
		}
		if i < len(r.Fichas)-1 && enBucle(r.Fichas[:i+1]) { // debía parar por repetirse
			return "fin"
		}
	}
	switch r.Fin {
	case "eog": // con el máximo de fichas, el programa honrado siempre dice «largo»
		if len(r.Fichas) >= p.MaxFichas || enBucle(r.Fichas) {
			return "fin"
		}
	case "largo":
		if len(r.Fichas) != p.MaxFichas || enBucle(r.Fichas) {
			return "fin"
		}
	case "bucle":
		if len(r.Fichas) > p.MaxFichas || !enBucle(r.Fichas) {
			return "fin"
		}
	default:
		return "fin"
	}
	return ""
}

// revisionImposible: la evidencia es total y sale "mal" con cualquier temperatura permitida. Lleva,
// como todas, un número por ficha: aquí, cero.
func revisionImposible(r Respuesta, marca string) tipos.Revision {
	return tipos.Revision{N: len(r.Fichas), SumaM: 1_000_000_000, SumaW: 1_000_000, SumaE: 1_000_000, MaxD: 1_000_000,
		Lp: base64.RawURLEncoding.EncodeToString(make([]byte, len(r.Fichas))), Marca: marca, Dicha: r.W}
}

// Cerrar termina el motor, aunque esté arrancando o escribiendo. Se puede llamar más de una vez.
func (m *Llama) Cerrar() error {
	m.acabar()
	m.mu.Lock()
	p := m.proc
	m.proc, m.cerrado = nil, true
	m.mu.Unlock()
	if p != nil {
		p.cerrar(3 * time.Second)
	}
	return nil
}

// --- conversación con el proceso por HTTP local ---

// errorRespuesta: el motor funciona y ha contestado que no.
type errorRespuesta struct {
	codigo int
	texto  string
}

func (e *errorRespuesta) Error() string {
	return fmt.Sprintf("el motor de IA ha rechazado la petición (%d): %s", e.codigo, e.texto)
}

func (p *proceso) pedir(ctx context.Context, ruta string, cuerpo []byte, destino any) error {
	metodo, lector := http.MethodGet, io.Reader(nil)
	if cuerpo != nil {
		metodo, lector = http.MethodPost, bytes.NewReader(cuerpo)
	}
	q, err := http.NewRequestWithContext(ctx, metodo, p.base+ruta, lector)
	if err != nil {
		return err
	}
	q.Header.Set("Authorization", "Bearer "+p.clave)
	if cuerpo != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	r, err := p.http.Do(q)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
	if err != nil {
		return err
	}
	if r.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Error.Message == "" {
			e.Error.Message = http.StatusText(r.StatusCode)
		}
		return &errorRespuesta{r.StatusCode, e.Error.Message}
	}
	if r, ok := destino.(*pasoJSON); ok {
		*r = pasoJSON{} // al repetir una petición no puede quedar nada de la anterior
	}
	if err := json.Unmarshal(b, destino); err != nil {
		return fmt.Errorf("respuesta del motor de IA que no se entiende: %w", err)
	}
	if c, ok := destino.(interface{ sirve() error }); ok {
		return c.sirve()
	}
	return nil
}

// Piezas devuelve los bytes de las fichas vistas hasta ahora. Solo para pruebas y diagnóstico.
func (m *Llama) Piezas(ctx context.Context) (map[int32][]byte, error) {
	if err := m.tomarTurno(ctx); err != nil {
		return nil, err
	}
	defer func() { <-m.turno }()
	return maps.Clone(m.piezas), nil
}
