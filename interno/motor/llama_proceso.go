package motor

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// proceso es un llama-server en marcha. Nunca sobrevive al programa que lo arrancó:
//   - en los tres sistemas, el motor termina solo cuando se cierra su entrada estándar, y eso pasa
//     aunque nuestro programa muera de golpe (modo "hijo" del propio llama-server);
//   - en Linux, además, el núcleo lo mata si muere el padre;
//   - en Windows, además, está en un grupo que el sistema cierra con el padre.
type proceso struct {
	cmd         *exec.Cmd
	base        string // http://127.0.0.1:puerto
	clave       string
	entrada     io.WriteCloser
	fin         chan struct{} // cerrado cuando el proceso ya no existe
	errFin      error         // válido tras fin
	registro    registro
	causa       error // por qué lo hemos cerrado nosotros, si ha sido así; con registro.mu
	http        *http.Client
	atadura     atadura // propia de cada sistema
	vocabulario int     // fichas distintas que conoce el modelo
	contexto    int     // fichas que caben en su memoria de trabajo
}

// errorFijo: fallo que no se arregla volviendo a intentarlo.
type errorFijo struct{ texto string }

func (e *errorFijo) Error() string { return e.texto }

// registro guarda en memoria las últimas líneas del motor para explicar un fallo. Con el nivel de
// detalle elegido, el motor no escribe en ellas el texto de las personas.
type registro struct {
	mu sync.Mutex
	l  []string
}

func (r *registro) pon(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.l) >= 60 {
		r.l = r.l[1:]
	}
	r.l = append(r.l, s)
}

func (r *registro) todo() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.l, "\n")
}

var reEscucha = regexp.MustCompile(`listening on http://127\.0\.0\.1:(\d+)`)

const plazoArranque = 10 * time.Minute // discos lentos: el modelo ocupa más de 2 GB

// variablesPermitidas del entorno. El resto no pasa: una variable LLAMA_ARG_… cambiaría los
// ajustes y GGML_BACKEND_PATH o LD_PRELOAD cargarían código ajeno.
var variablesPermitidas = map[string]bool{
	"PATH": true, "HOME": true, "TMPDIR": true, "TEMP": true, "TMP": true, "LANG": true, "LC_ALL": true, "USER": true,
	"SYSTEMROOT": true, "WINDIR": true, "SYSTEMDRIVE": true, "COMSPEC": true, "USERPROFILE": true, "LOCALAPPDATA": true,
	"APPDATA": true, "PROGRAMDATA": true, "PROGRAMFILES": true, "NUMBER_OF_PROCESSORS": true, "PROCESSOR_ARCHITECTURE": true,
	"XDG_RUNTIME_DIR": true, "XDG_DATA_DIRS": true, "XDG_CACHE_HOME": true, "DISPLAY": true, "WAYLAND_DISPLAY": true,
	"VK_ICD_FILENAMES": true, "VK_DRIVER_FILES": true,
}

// vueltasEspera: lo que espera despierto un hilo del motor antes de dormirse. Ver entorno.
var vueltasEspera = "1000"

func entorno(carpeta string, extra ...string) []string {
	var e []string
	for _, v := range os.Environ() {
		n, _, ok := strings.Cut(v, "=")
		if ok && variablesPermitidas[strings.ToUpper(n)] {
			e = append(e, v)
		}
	}
	// Los hilos del motor se esperan unos a otros miles de veces por ficha. De fábrica lo hacen dando
	// vueltas sin soltar el procesador: si el ordenador está ocupado en otras cosas, el motor va cien
	// veces más lento y molesta a la persona. Así esperan un instante y luego se duermen. No cambia
	// ningún resultado.
	switch runtime.GOOS {
	case "linux":
		e = append(e, "LD_LIBRARY_PATH="+carpeta, "GOMP_SPINCOUNT="+vueltasEspera)
	case "windows":
		e = append(e, "KMP_BLOCKTIME=1")
	}
	return append(e, extra...)
}

func arrancar(ctx context.Context, carpeta string, args []string) (*proceso, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	p := &proceso{clave: hex.EncodeToString(b), fin: make(chan struct{})}
	p.cmd = exec.Command(filepath.Join(carpeta, ejecutable()), args...)
	// Carpeta de trabajo = la del motor: también busca ahí sus piezas y no queremos que mire en otra.
	p.cmd.Dir = carpeta
	// LLAMA_SERVER_ROUTER_PORT activa el modo "hijo": rechaza navegadores y termina si se cierra su entrada.
	p.cmd.Env = entorno(carpeta, "LLAMA_API_KEY="+p.clave, "LLAMA_SERVER_ROUTER_PORT=0")
	var err error
	if p.entrada, err = p.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	salida, err := p.cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	p.preparar()
	if err := p.lanzar(); err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			return nil, &errorFijo{fmt.Sprintf("el sistema no deja abrir el motor de IA (%s). Puede que lo haya bloqueado el antivirus", p.cmd.Path)}
		case errors.Is(err, os.ErrNotExist):
			return nil, &errorFijo{fmt.Sprintf("ha desaparecido el motor de IA (%s). Puede que lo haya apartado el antivirus", p.cmd.Path)}
		}
		return nil, fmt.Errorf("no se ha podido abrir el motor de IA: %w", err)
	}
	puerto := make(chan string, 1)
	leido := make(chan struct{})
	go func() {
		defer close(leido)
		s, visto := bufio.NewReaderSize(salida, 16<<10), false
		for {
			l, _, err := s.ReadLine()
			if err != nil {
				return
			}
			t := string(l)
			p.registro.pon(t)
			if visto {
				continue
			}
			if x := reEscucha.FindStringSubmatch(t); x != nil {
				visto = true
				puerto <- x[1]
			}
		}
	}()
	go func() {
		<-leido // Wait cierra la tubería: antes hay que leerla entera
		p.errFin = p.cmd.Wait()
		p.soltar()
		close(p.fin)
	}()
	t := time.NewTimer(plazoArranque)
	defer t.Stop()
	select {
	case n := <-puerto:
		p.base = "http://127.0.0.1:" + n
	case <-p.fin:
		return nil, p.porque(true)
	case <-ctx.Done():
		p.cerrar(0)
		return nil, ctx.Err()
	case <-t.C:
		p.cerrar(0)
		return nil, errors.New("el motor de IA tarda demasiado en arrancar")
	}
	// El motor corta las conexiones paradas a los 5 s: se sueltan antes para no usar una ya cortada.
	p.http = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, MaxIdleConnsPerHost: 4,
		IdleConnTimeout: 3 * time.Second, DisableCompression: true}}
	if err := p.conocer(ctx); err != nil {
		p.cerrar(0)
		return nil, err
	}
	return p, nil
}

// conocer comprueba que quien contesta es la versión esperada.
func (p *proceso) conocer(ctx context.Context) error {
	c, fin := context.WithTimeout(ctx, time.Minute)
	defer fin()
	var r struct {
		Build string `json:"build_info"`
		Gen   struct {
			Ctx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	if err := p.pedir(c, "/props", nil, &r); err != nil {
		return fmt.Errorf("el motor de IA ha arrancado pero no contesta: %w", err)
	}
	if !strings.Contains(r.Build, strings.TrimPrefix(VersionMotor, "b")) {
		return &errorFijo{fmt.Sprintf("el motor de esta carpeta es la versión %q y hace falta la %s", r.Build, VersionMotor)}
	}
	p.contexto = r.Gen.Ctx
	var mo struct {
		Data []struct {
			Meta struct {
				Vocab int `json:"n_vocab"`
			} `json:"meta"`
		} `json:"data"`
	}
	if err := p.pedir(c, "/v1/models", nil, &mo); err != nil {
		return fmt.Errorf("el motor de IA ha arrancado pero no contesta: %w", err)
	}
	if len(mo.Data) > 0 {
		p.vocabulario = mo.Data[0].Meta.Vocab
	}
	if p.vocabulario < 1 || p.contexto < 1 {
		return &errorFijo{"el motor de IA no dice lo que sabe hacer el modelo"}
	}
	return nil
}

func (p *proceso) vivo() bool {
	select {
	case <-p.fin:
		return false
	default:
		return true
	}
}

func (p *proceso) esperarFin(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-p.fin:
		return true
	case <-t.C:
		return false
	}
}

// cerrar pide al motor que termine y, si no lo hace a tiempo, lo mata con todo su grupo.
func (p *proceso) cerrar(paciencia time.Duration) {
	if p.http != nil {
		p.http.CloseIdleConnections()
	}
	if p.vivo() && paciencia > 0 {
		_, _ = io.WriteString(p.entrada, "cmd_router_to_child:exit\n")
		p.esperarFin(paciencia)
	}
	_ = p.entrada.Close()
	if p.vivo() {
		p.matar()
		p.esperarFin(5 * time.Second)
	}
}

// tirar corta un motor que ha dejado de servir. Cuenta como una caída.
func (p *proceso) tirar(causa error) {
	p.registro.mu.Lock()
	if p.causa == nil {
		p.causa = causa
	}
	p.registro.mu.Unlock()
	p.cerrar(0)
}

// porque traduce la muerte del motor a algo que una persona entienda.
func (p *proceso) porque(arrancando bool) error {
	r := p.registro.todo()
	p.registro.mu.Lock()
	causa := p.causa
	p.registro.mu.Unlock()
	if causa != nil {
		return causa
	}
	fijo := func(f string, a ...any) error { return &errorFijo{fmt.Sprintf(f, a...)} }
	codigo := 0
	var e *exec.ExitError
	if errors.As(p.errFin, &e) {
		codigo = e.ExitCode()
	}
	sinMemoria := strings.Contains(r, "failed to allocate") || strings.Contains(r, "bad_alloc") || strings.Contains(r, "unable to allocate") ||
		strings.Contains(fmt.Sprint(p.errFin), "signal: killed")
	switch {
	case sinMemoria:
		return errors.New("no hay memoria suficiente para el modelo. Cierra otros programas y vuelve a intentarlo")
	case !arrancando:
		return fmt.Errorf("el motor se ha parado de golpe (%v)", p.errFin)
	case strings.Contains(r, "error while loading shared libraries"):
		falta := r[strings.Index(r, "error while loading shared libraries"):]
		falta = strings.TrimSpace(strings.TrimPrefix(falta, "error while loading shared libraries:"))
		falta, _, _ = strings.Cut(falta, ":")
		return fijo("a este Linux le falta la pieza %s. En Ubuntu o Debian se instala con: sudo apt install libssl3 libgomp1 libstdc++6", falta)
	case strings.Contains(r, "GLIBC_") || strings.Contains(r, "GLIBCXX_"):
		return fijo("este Linux es demasiado antiguo para el motor de IA: hace falta Ubuntu 22.04 o uno más nuevo (24.04 en ordenadores ARM)")
	case uint32(codigo) == 0xC0000135 || uint32(codigo) == 0xC0000139:
		return fijo("a este Windows le falta una pieza de Microsoft (Visual C++). Vuelve a instalar el programa o instala «Microsoft Visual C++ Redistributable»")
	case uint32(codigo) == 0xC000001D || strings.Contains(fmt.Sprint(p.errFin), "illegal instruction"):
		return fijo("el procesador de este ordenador es demasiado antiguo para el motor de IA")
	case strings.Contains(r, "failed to load model") || strings.Contains(r, "error loading model"):
		return fijo("el motor no ha podido abrir el fichero del modelo. %s", ultimaPista(r))
	case strings.Contains(r, "adapter") || strings.Contains(r, "control vector"):
		return fijo("el motor no ha podido aplicar la mejora del modelo. %s", ultimaPista(r))
	}
	return fmt.Errorf("el motor de IA se ha cerrado al arrancar (%v). %s", p.errFin, ultimaPista(r))
}

func ultimaPista(r string) string {
	l := strings.Split(r, "\n")
	for i := len(l) - 1; i >= 0; i-- {
		if strings.Contains(l[i], " E ") || strings.Contains(l[i], "error") {
			return "Detalle técnico: " + strings.TrimSpace(l[i])
		}
	}
	if len(l) > 0 && l[len(l)-1] != "" {
		return "Detalle técnico: " + strings.TrimSpace(l[len(l)-1])
	}
	return ""
}
