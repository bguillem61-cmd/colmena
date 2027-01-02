package cuidador

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/simulacro"
)

// Config de un servidor. Vive en /etc/red/cuidador.json y no contiene ningún secreto.
type Config struct {
	ID       string   `json:"id"`
	Dir      string   `json:"dir"`     // /opt/red
	Datos    string   `json:"datos"`   // /var/lib/red
	Ordenes  []string `json:"ordenes"` // direcciones públicas donde mirar, por orden
	Llaves   Llaves   `json:"llaves"`
	Servicio string   `json:"servicio"` // nombre del servicio de systemd
	Salud    string   `json:"salud"`    // dirección local de salud
	Cada     int      `json:"cada"`     // segundos entre miradas
}

type estado struct {
	Num      int64  `json:"num"`
	Sha      string `json:"sha"`
	Anterior string `json:"anterior"`
	Mala     int64  `json:"mala"` // número de una orden que no arrancó: no se repite
}

type Cuidador struct {
	C    Config
	HTTP *http.Client
	Hora func() time.Time
	// GitHub y Raw son sus dos sitios: el que dice cuál es el último commit y el que da los ficheros. Solo cambian en las pruebas.
	GitHub, Raw string
	// Ejecutar permite probar sin systemd.
	Ejecutar    func(ctx context.Context, nombre string, args ...string) error
	EsperaSalud time.Duration
	hechos      map[string]bool
	obra        sync.Mutex // un cambio de versión y una avería a propósito nunca empiezan a la vez
}

func Nuevo(c Config) *Cuidador {
	if c.Cada <= 0 {
		c.Cada = 90
	}
	return &Cuidador{C: c, HTTP: &http.Client{Timeout: 10 * time.Minute, Transport: http.DefaultTransport.(*http.Transport).Clone()},
		Hora: time.Now, EsperaSalud: 90 * time.Second, hechos: map[string]bool{}, GitHub: "https://github.com/", Raw: "https://raw.githubusercontent.com/",
		Ejecutar: func(ctx context.Context, n string, a ...string) error {
			b, err := exec.CommandContext(ctx, n, a...).CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s: %v: %s", n, err, strings.TrimSpace(string(b)))
			}
			return nil
		}}
}

func (q *Cuidador) rutaEstado() string { return filepath.Join(q.C.Dir, "estado.json") }

func (q *Cuidador) leerEstado() estado {
	var e estado
	if b, err := os.ReadFile(q.rutaEstado()); err == nil {
		_ = json.Unmarshal(b, &e)
	}
	return e
}

func escribirAtomico(ruta string, b []byte, modo os.FileMode) error {
	t, err := os.CreateTemp(filepath.Dir(ruta), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	if _, err := t.Write(b); err != nil {
		t.Close()
		return err
	}
	if err := t.Sync(); err != nil {
		t.Close()
		return err
	}
	if err := t.Close(); err != nil {
		return err
	}
	if err := os.Chmod(t.Name(), modo); err != nil {
		return err
	}
	return os.Rename(t.Name(), ruta)
}

func (q *Cuidador) guardarEstado(e estado) error {
	b, _ := json.Marshal(e)
	if err := escribirAtomico(q.rutaEstado(), b, 0o644); err != nil {
		return err
	}
	// Desde fuera se mira aquí si el servidor ha hecho caso a una orden o si le ha fallado.
	b, _ = json.Marshal(map[string]int64{"num": e.Num, "mala": e.Mala})
	if err := escribirAtomico(filepath.Join(q.C.Datos, FicheroOrden), b, 0o644); err != nil {
		log.Printf("cuidador: no puedo enseñar por qué orden voy: %v", err)
	}
	return nil
}

const (
	// FicheroOrden lo enseña el servidor en /orden.json: la última orden aplicada y la última que no arrancó.
	FicheroOrden = "orden.json"
	// FicheroDecisiones es donde lee el servidor qué permite firmar su dueño a sus puestos, sin tener que reiniciarse.
	FicheroDecisiones = "decisiones.json"
)

// dejarDecisiones pone las de la orden vigente. Si no trae ninguna, no queda ninguna.
func (q *Cuidador) dejarDecisiones(b []byte) error {
	ruta := filepath.Join(q.C.Datos, FicheroDecisiones)
	ya, err := os.ReadFile(ruta)
	switch {
	case err == nil && len(b) == 0:
		return os.Remove(ruta)
	case len(b) == 0 || err == nil && bytes.Equal(ya, b):
		return nil
	}
	return escribirAtomico(ruta, b, 0o644)
}

func (q *Cuidador) bajar(ctx context.Context, u string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	r, err := q.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("%s respondió %d", u, r.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err == nil && int64(len(b)) > max {
		err = errors.New("fichero más grande de lo permitido")
	}
	return b, err
}

// fichero descarga y comprueba tamaño y resumen antes de tocar nada.
func (q *Cuidador) fichero(ctx context.Context, f Fichero) ([]byte, error) {
	b, err := q.bajar(ctx, f.URL, 300<<20)
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != strings.ToLower(f.Sha256) || f.Bytes > 0 && int64(len(b)) != f.Bytes {
		return nil, errors.New("el fichero descargado no es el anunciado")
	}
	return b, nil
}

// alDia cambia la dirección de un fichero de una rama de GitHub por la de su último commit. Con el nombre de la rama, GitHub sigue dando el de antes
// hasta cinco minutos. El número del último commit no lo guarda nadie. Si no se puede saber, vacío: queda la dirección de siempre.
func (q *Cuidador) alDia(ctx context.Context, u string) string {
	x, es := strings.CutPrefix(u, q.Raw)
	p := strings.SplitN(x, "/", 4) // cuenta, repositorio, rama y fichero
	if !es || len(p) != 4 {
		return ""
	}
	ctx, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	b, err := q.bajar(ctx, q.GitHub+p[0]+"/"+p[1]+"/info/refs?service=git-upload-pack", 4<<20)
	if err != nil {
		return ""
	}
	for l := range strings.Lines(string(b)) { // «0047», el número del commit, un espacio y la rama
		l, _, _ = strings.Cut(strings.TrimSpace(l), "\x00")
		if c, es := strings.CutSuffix(l, " refs/heads/"+p[2]); es && len(c) == 44 {
			if _, err := hex.DecodeString(c[4:]); err == nil {
				return q.Raw + p[0] + "/" + p[1] + "/" + c[4:] + "/" + p[3]
			}
		}
	}
	return ""
}

// Mirar lee la orden vigente y la aplica si es nueva.
func (q *Cuidador) Mirar(ctx context.Context) (string, error) {
	// Antes que nada, y sin necesitar la red: acabar lo que quedó a medias si el cuidador o la máquina se pararon.
	if err := q.terminarAverias(ctx); err != nil {
		log.Printf("cuidador: %v; lo vuelvo a intentar", err)
	}
	aMedias, noVuelve := q.deshacer(ctx)
	if noVuelve != nil {
		noVuelve = fmt.Errorf("no puedo volver a como estaba antes de la orden %d: %w", aMedias, noVuelve)
	}
	e := q.leerEstado()
	var o Orden
	err := errors.New("ninguna dirección de órdenes configurada")
	var donde []string
	for _, u := range q.C.Ordenes {
		if x := q.alDia(ctx, u); x != "" {
			donde = append(donde, x)
		}
		donde = append(donde, u)
	}
	for _, u := range donde {
		sep := "?"
		if strings.Contains(u, "?") {
			sep = "&"
		}
		var b []byte
		if b, err = q.bajar(ctx, u+sep+"t="+strconv.FormatInt(q.Hora().Unix()/60, 10), 1<<20); err != nil {
			continue
		}
		if o, err = Comprobar(b, q.C.Llaves, e.Num, q.Hora()); err == nil {
			break
		}
	}
	if err != nil {
		return "", err
	}
	q.simulacro(o)
	if len(o.Solo) > 0 && !contiene(o.Solo, q.C.ID) {
		return "no es para este servidor", nil
	}
	if err := q.dejarDecisiones(o.Decisiones); err != nil {
		log.Printf("cuidador: no puedo dejar las decisiones de los puestos: %v; lo vuelvo a intentar", err)
	}
	if o.Num == e.Num {
		return "al día", nil
	}
	if o.Num == e.Mala {
		return "orden que ya falló; se mantiene la versión anterior", nil
	}
	if noVuelve != nil && o.Num == aMedias {
		return "", noVuelve // primero hay que dejarlo como estaba. Una orden posterior sí pasa: es la forma de arreglarlo
	}
	if err := q.aplicar(ctx, o, e); err != nil {
		// Solo se descarta una orden que llegó a ponerse en marcha y falló. Un corte al descargar se reintenta.
		if errors.Is(err, errNoArranca) {
			e.Mala = o.Num
			_ = q.guardarEstado(e)
		}
		return "", err
	}
	return fmt.Sprintf("aplicada la orden %d", o.Num), nil
}

var errNoArranca = errors.New("la versión nueva no arrancó bien y se ha vuelto a la anterior")

func contiene(v []string, s string) bool {
	for _, x := range v {
		if x == s {
			return true
		}
	}
	return false
}

// aplicar pone la versión de una orden. Primero baja y comprueba todo, y solo entonces toca algo.
func (q *Cuidador) aplicar(ctx context.Context, o Orden, e estado) error {
	sha := strings.ToLower(o.Programa.Sha256)
	if len(sha) != 64 {
		return errors.New("la orden no dice bien qué programa es")
	}
	verDir := filepath.Join(q.C.Dir, "versiones", sha[:16])
	if prog, err := q.siFalta(ctx, o.Programa, filepath.Join(verDir, "red")); err != nil {
		return fmt.Errorf("programa: %w", err)
	} else if prog != nil { // en su propia carpeta: todavía no lo usa nadie
		if err := os.MkdirAll(verDir, 0o755); err != nil {
			return err
		}
		if err := escribirAtomico(filepath.Join(verDir, "red"), prog, 0o755); err != nil {
			return err
		}
	}
	nuevos := map[string][]byte{} // lo que cambia en la carpeta de datos
	for n, f := range o.Extras {
		if n != filepath.Base(n) || strings.HasPrefix(n, ".") {
			return errors.New("nombre de fichero no permitido en la orden")
		}
		b, err := q.siFalta(ctx, f, filepath.Join(q.C.Datos, n))
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		if b != nil {
			nuevos[n] = b
		}
	}
	if o.Red.URL != "" {
		b, err := q.siFalta(ctx, o.Red, filepath.Join(q.C.Datos, "red.json"))
		if err != nil {
			return fmt.Errorf("red.json: %w", err)
		}
		if b != nil {
			nuevos["red.json"] = b
		}
	}
	if a, ok := o.Args[q.C.ID]; ok {
		b := []byte(strings.Join(a, "\n") + "\n")
		if ya, err := os.ReadFile(filepath.Join(q.C.Datos, "args")); err != nil || !bytes.Equal(ya, b) {
			nuevos["args"] = b
		}
	}
	hecho := estado{Num: o.Num, Sha: sha[:16], Anterior: e.Sha}
	if d, _ := os.Readlink(filepath.Join(q.C.Dir, "actual")); d == verDir && len(nuevos) == 0 {
		return q.guardarEstado(hecho) // aquí no cambia nada: no se reinicia
	}

	q.obra.Lock()
	defer q.obra.Unlock()
	if q.parado() {
		return errors.New("hay una avería a propósito en marcha: la orden espera a que termine")
	}
	if err := q.guardarVuelta(vuelta{Num: o.Num, Sha: e.Sha}, nuevos); err != nil {
		return err
	}
	err := q.poner(nuevos, verDir)
	if err == nil {
		err = q.Ejecutar(ctx, "systemctl", "restart", q.C.Servicio)
	}
	mala := false
	if err == nil {
		err = q.sano(ctx)
		mala = err != nil
	}
	if err == nil {
		if err = q.guardarEstado(hecho); err == nil {
			return os.Remove(q.rutaVuelta())
		}
	}
	if ctx.Err() != nil {
		// Se está apagando la máquina o el cuidador: eso no dice nada de la versión. Al volver se deshace y se repite.
		return ctx.Err()
	}
	if _, e := q.deshacer(ctx); e != nil {
		err = fmt.Errorf("%w; tampoco puedo volver a la anterior: %w", err, e)
	}
	if !mala {
		return fmt.Errorf("no he podido poner la versión nueva: %w", err)
	}
	return fmt.Errorf("%w: %v", errNoArranca, err)
}

// siFalta baja y comprueba un fichero, salvo que el que hay en ruta ya sea ese: entonces devuelve nil.
func (q *Cuidador) siFalta(ctx context.Context, f Fichero, ruta string) ([]byte, error) {
	if b, err := os.ReadFile(ruta); err == nil {
		if h := sha256.Sum256(b); hex.EncodeToString(h[:]) == strings.ToLower(f.Sha256) {
			return nil, nil
		}
	}
	return q.fichero(ctx, f)
}

func (q *Cuidador) poner(nuevos map[string][]byte, verDir string) error {
	for n, b := range nuevos {
		if err := escribirAtomico(filepath.Join(q.C.Datos, n), b, 0o644); err != nil {
			return err
		}
	}
	return enlazar(verDir, filepath.Join(q.C.Dir, "actual"))
}

// vuelta dice cómo estaba todo antes de aplicar una orden. Existe solo mientras no se sabe si la versión nueva va
// bien: si la máquina se apaga a mitad, al volver se encuentra y se deshace el cambio.
type vuelta struct {
	Num      int64           `json:"num"`
	Sha      string          `json:"sha"`      // programa que había
	Ficheros map[string]bool `json:"ficheros"` // los que cambian; falso = antes no existía
}

func (q *Cuidador) rutaVuelta() string        { return filepath.Join(q.C.Dir, "vuelta.json") }
func (q *Cuidador) rutaCopia(n string) string { return filepath.Join(q.C.Dir, "vuelta", n) }

func (q *Cuidador) guardarVuelta(v vuelta, nuevos map[string][]byte) error {
	if err := os.MkdirAll(filepath.Join(q.C.Dir, "vuelta"), 0o700); err != nil {
		return err
	}
	v.Ficheros = map[string]bool{}
	for n := range nuevos {
		ruta := filepath.Join(q.C.Datos, n)
		// Esa carpeta es del servicio y esto lo hace el administrador: un enlace podría llevar a un fichero que no es suyo.
		if i, err := os.Lstat(ruta); errors.Is(err, os.ErrNotExist) || err == nil && !i.Mode().IsRegular() {
			v.Ficheros[n] = false
			continue
		}
		b, err := os.ReadFile(ruta)
		if err == nil {
			err = escribirAtomico(q.rutaCopia(n), b, 0o600)
		}
		if err != nil {
			return err
		}
		v.Ficheros[n] = true
	}
	b, _ := json.Marshal(v)
	return escribirAtomico(q.rutaVuelta(), b, 0o600)
}

// deshacer vuelve a dejar programa, red.json, opciones y demás ficheros como estaban. Se puede repetir sin daño y
// no hace nada si no hay ningún cambio a medias. num es la orden que quedó a medias.
func (q *Cuidador) deshacer(ctx context.Context) (num int64, err error) {
	b, err := os.ReadFile(q.rutaVuelta())
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	var v vuelta
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		return 0, err
	}
	if q.leerEstado().Num != v.Num { // si coinciden, el cambio terminó bien y solo faltaba borrar la copia
		log.Printf("cuidador: vuelvo a dejar todo como antes de la orden %d", v.Num)
		for n, habia := range v.Ficheros {
			ruta := filepath.Join(q.C.Datos, n)
			if !habia {
				if err := os.Remove(ruta); err != nil && !errors.Is(err, os.ErrNotExist) {
					return v.Num, err
				}
				continue
			}
			c, err := os.ReadFile(q.rutaCopia(n))
			if err == nil {
				err = escribirAtomico(ruta, c, 0o644)
			}
			if err != nil {
				return v.Num, err
			}
		}
		if v.Sha != "" {
			if err := enlazar(filepath.Join(q.C.Dir, "versiones", v.Sha), filepath.Join(q.C.Dir, "actual")); err != nil {
				return v.Num, err
			}
		}
		if err := q.Ejecutar(ctx, "systemctl", "restart", q.C.Servicio); err != nil {
			return v.Num, err
		}
	}
	return v.Num, os.Remove(q.rutaVuelta())
}

func enlazar(destino, enlace string) error {
	tmp := enlace + ".nuevo"
	os.Remove(tmp)
	if err := os.Symlink(destino, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, enlace)
}

func (q *Cuidador) sano(ctx context.Context) error {
	c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
	fin := time.Now().Add(q.EsperaSalud)
	var ult error = errors.New("sin respuesta")
	seguidas := 0
	for time.Now().Before(fin) {
		r, err := c.Get(q.C.Salud)
		if err == nil {
			io.Copy(io.Discard, io.LimitReader(r.Body, 1024))
			r.Body.Close()
			if r.StatusCode == 200 {
				if seguidas++; seguidas >= 3 {
					return nil
				}
			} else {
				seguidas, ult = 0, fmt.Errorf("salud respondió %d", r.StatusCode)
			}
		} else {
			seguidas, ult = 0, err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return ult
}

// simulacro solo entiende averías reversibles con duración, y cada una se hace una vez. La hora a la que termina
// queda escrita en el disco: si el cuidador o la máquina se paran a mitad, terminarAverias la cumple al volver.
func (q *Cuidador) simulacro(o Orden) {
	s, ok := o.Simulacro[q.C.ID]
	if !ok || s.Segundos <= 0 || s.Segundos > 3600 {
		return
	}
	id := fmt.Sprintf("%d-%s-%d", o.Num, s.Tipo, s.Desde)
	fin := s.Desde + s.Segundos
	if q.hechos[id] || q.Hora().Unix() >= fin {
		return
	}
	q.hechos[id] = true
	go func() {
		ctx := context.Background()
		time.Sleep(time.Until(time.Unix(s.Desde, 0)))
		q.obra.Lock() // si se está cambiando de versión, espera a que acabe
		if q.Hora().Unix() >= fin {
			q.obra.Unlock()
			return
		}
		log.Printf("simulacro %s durante %d s", s.Tipo, s.Segundos)
		var err error
		switch s.Tipo {
		case "parar":
			if err = escribirAtomico(q.rutaParado(), []byte(simulacro.Texto(s.Tipo, fin)), 0o644); err == nil {
				err = q.Ejecutar(ctx, "systemctl", "stop", q.C.Servicio)
			}
		default: // el propio servicio lee este fichero y se aísla de la cadena o del azar
			err = escribirAtomico(q.rutaSimulacro(), []byte(simulacro.Texto(s.Tipo, fin)), 0o644)
		}
		q.obra.Unlock()
		if err != nil {
			log.Printf("simulacro %s: %v", s.Tipo, err)
		}
		time.Sleep(time.Until(time.Unix(fin, 0)))
		if err := q.terminarAverias(ctx); err != nil {
			log.Printf("cuidador: %v; lo vuelvo a intentar", err)
		}
		log.Printf("simulacro %s terminado", s.Tipo)
	}()
}

func (q *Cuidador) rutaSimulacro() string { return filepath.Join(q.C.Datos, "simulacro") }
func (q *Cuidador) rutaParado() string    { return filepath.Join(q.C.Dir, "parado") }

// parado dice si el servicio está parado a propósito y todavía no toca arrancarlo.
func (q *Cuidador) parado() bool {
	b, _ := os.ReadFile(q.rutaParado())
	return simulacro.Vigente(string(b), q.Hora()) != ""
}

// terminarAverias quita las averías cuya hora de fin ya ha pasado, las empezara quien las empezara.
func (q *Cuidador) terminarAverias(ctx context.Context) error {
	if b, err := os.ReadFile(q.rutaSimulacro()); err == nil && simulacro.Vigente(string(b), q.Hora()) == "" {
		if err := os.Remove(q.rutaSimulacro()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if _, err := os.Stat(q.rutaParado()); err != nil || q.parado() {
		return nil
	}
	if err := q.Ejecutar(ctx, "systemctl", "start", q.C.Servicio); err != nil {
		return fmt.Errorf("no puedo arrancar el servicio tras una avería a propósito: %w", err)
	}
	if err := os.Remove(q.rutaParado()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Correr mira para siempre. Un fallo se anota y se reintenta.
func (q *Cuidador) Correr(ctx context.Context) error {
	for {
		m, err := q.Mirar(ctx)
		if err != nil {
			log.Printf("cuidador: %v", err)
		} else if m != "al día" {
			log.Printf("cuidador: %s", m)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(time.Duration(q.C.Cada) * time.Second):
		}
	}
}

// ErrLaLlevaOtro: el ordenador tiene internet, pero su dirección pública la lleva otro aparato, el router de una casa o el de algunos proveedores.
var ErrLaLlevaOtro = errors.New("esta máquina no tiene una dirección pública propia")

// IPPublica es la dirección con la que esta máquina sale a internet. No envía nada.
func IPPublica() (string, error) {
	c, err := net.Dial("udp4", "1.1.1.1:53")
	if err != nil {
		return "", err
	}
	defer c.Close()
	ip := c.LocalAddr().(*net.UDPAddr).IP
	if ip.IsPrivate() || ip.IsLoopback() {
		return "", ErrLaLlevaOtro
	}
	return ip.String(), nil
}

// NombreIP da un nombre con certificado posible para una IP: 1-2-3-4.sslip.io.
func NombreIP(ip string) string { return strings.ReplaceAll(ip, ".", "-") + ".sslip.io" }

// NombresIP añade un segundo servicio gratuito de nombres: si uno cae, el servidor sigue teniendo nombre.
func NombresIP(ip string) []string {
	return []string{NombreIP(ip), strings.ReplaceAll(ip, ".", "-") + ".nip.io"}
}
