package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/motor"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// IALocal es la Preparacion de verdad: motor oficial y modelo del manifiesto.
type IALocal struct {
	Datos   string
	Sha     string   // sha256 del manifiesto que pide la red; vacío = vale el incluido
	Dentro  [][]byte // manifiestos que viajan dentro del programa
	Puertas []string // de dónde bajar el manifiesto si no viaja dentro, y lo que ha aprendido si ya no está donde se publicó
	Local   bool     // pruebas en una sola máquina: valen las puertas de aquí
	Cerca   []string // carpetas de este ordenador donde otra pieza del programa puede tener ya lo que ha aprendido la red (la puerta de un servidor lo guarda para los demás)
	Carpeta string   // carpeta del motor; vacía = la del paquete o la bajada
	Hilos   int
	Aviso   func(string)

	mu   sync.Mutex
	man  *tipos.Manifiesto
	crud []byte
}

var reSha = regexp.MustCompile(`^[0-9a-f]{64}$`)

// LeerManifiesto interpreta un manifiesto y comprueba lo mínimo para poder usarlo.
func LeerManifiesto(b []byte) (tipos.Manifiesto, error) {
	var m tipos.Manifiesto
	if err := json.Unmarshal(b, &m); err != nil {
		return m, fmt.Errorf("el manifiesto del modelo no se entiende: %w", err)
	}
	if !reSha.MatchString(strings.ToLower(m.Modelo.Sha256)) || m.Modelo.Archivo == "" || m.Modelo.Bytes <= 0 {
		return m, errors.New("el manifiesto del modelo está incompleto")
	}
	return m, nil
}

func (i *IALocal) Manifiesto(ctx context.Context) (tipos.Manifiesto, []byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.man != nil {
		return *i.man, i.crud, nil
	}
	b, err := i.buscarManifiesto(ctx)
	if err != nil {
		return tipos.Manifiesto{}, nil, err
	}
	m, err := LeerManifiesto(b)
	if err != nil {
		return m, nil, err
	}
	i.man, i.crud = &m, b
	return m, b, nil
}

func (i *IALocal) Cambiar(manifiesto string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.Sha, i.man, i.crud = manifiesto, nil, nil
}

// Otra es para bajar la IA de otro manifiesto sin tocar la que hay.
func (i *IALocal) Otra(manifiesto string) Preparacion {
	i.mu.Lock()
	defer i.mu.Unlock()
	return &IALocal{Datos: i.Datos, Sha: manifiesto, Dentro: i.Dentro, Puertas: i.Puertas, Local: i.Local, Cerca: i.Cerca, Carpeta: i.Carpeta, Hilos: i.Hilos, Aviso: i.Aviso}
}

// PonerPuertas cambia de dónde se baja un manifiesto que no viaje dentro.
func (i *IALocal) PonerPuertas(l []string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.Puertas = l
}

func (i *IALocal) buscarManifiesto(ctx context.Context) ([]byte, error) {
	sha := strings.ToLower(i.Sha)
	if sha == "" {
		if len(i.Dentro) == 0 {
			return nil, errors.New("este programa no trae ningún modelo")
		}
		return i.Dentro[0], nil
	}
	if !reSha.MatchString(sha) {
		return nil, errors.New("la red pide un manifiesto con un resumen no válido")
	}
	for _, b := range i.Dentro {
		if sobre.ID(b) == sha {
			return b, nil
		}
	}
	b, err := FicheroPorResumen(ctx, i.Datos, i.Puertas, sha)
	if err != nil {
		return nil, fmt.Errorf("no consigo el manifiesto del modelo: %w", err)
	}
	return b, nil
}

// FicheroPorResumen da un fichero público (manifiesto o campaña) fijado por su sha256: del disco si
// ya se tiene o de cualquier puerta. Da igual quién lo entregue: solo vale el contenido exacto.
func FicheroPorResumen(ctx context.Context, datos string, puertas []string, sha string) ([]byte, error) {
	sha = strings.ToLower(sha)
	if !reSha.MatchString(sha) {
		return nil, errors.New("resumen no válido")
	}
	ruta := filepath.Join(datos, "ficheros", sha+".json")
	if b, err := os.ReadFile(ruta); err == nil && sobre.ID(b) == sha {
		return b, nil
	}
	c := clienteVersiones()
	defer c.CloseIdleConnections()
	ctx, parar := context.WithCancel(ctx)
	defer parar()
	type dado struct {
		b   []byte
		err error
	}
	dan, quedan, pedidas := make(chan dado, len(puertas)), puertas, 0
	pedir := func() {
		if len(quedan) == 0 {
			return
		}
		p := quedan[0]
		quedan, pedidas = quedan[1:], pedidas+1
		go func() {
			b, err := traerCorto(ctx, c, strings.TrimSuffix(p, "/")+"/v1/ficheros/"+sha)
			if err == nil && sobre.ID(b) != sha {
				err = fmt.Errorf("%s ha dado un fichero que no es el acordado", p)
			}
			dan <- dado{b, err}
		}()
	}
	fallos := []error{errors.New("ninguna puerta da el fichero " + sha[:12])}
	otra := time.NewTicker(esperaPuerta)
	defer otra.Stop()
	for pedir(); pedidas > 0; {
		select {
		case x := <-dan:
			if x.err == nil {
				if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err == nil {
					_ = escribirEntero(ruta, x.b, 0o600) // solo ahorra bajarlo otra vez
				}
				return x.b, nil
			}
			fallos, pedidas = append(fallos, x.err), pedidas-1
			pedir()
		case <-otra.C:
			pedir()
		}
	}
	return nil, errors.Join(fallos...)
}

// esperaPuerta es lo que se espera a una puerta antes de preguntar también a la siguiente. Cualquiera pone la suya: una que acepta y no contesta nunca dejaba sin el fichero a quien tuviera prisa, aunque lo tuvieran todas las demás.
var esperaPuerta = 2 * time.Second

// TraerDePuertas pide algo público a las puertas, por orden, hasta que una conteste.
func TraerDePuertas(ctx context.Context, puertas []string, ruta string) ([]byte, error) {
	c := clienteVersiones()
	defer c.CloseIdleConnections()
	fallos := []error{errors.New("ninguna puerta contesta")}
	for _, p := range puertas {
		b, err := traerCorto(ctx, c, strings.TrimSuffix(p, "/")+ruta)
		if err == nil {
			return b, nil
		}
		fallos = append(fallos, err)
	}
	return nil, errors.Join(fallos...)
}

func (i *IALocal) conocido() *tipos.Manifiesto {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.man == nil {
		// Sin red: solo si ya está dentro o en el disco.
		c, fin := context.WithCancel(context.Background())
		fin()
		b, err := i.buscarManifiesto(c)
		if err != nil {
			return nil
		}
		m, err := LeerManifiesto(b)
		if err != nil {
			return nil
		}
		i.man, i.crud = &m, b
	}
	return i.man
}

// Listo mira que esté todo y con su tamaño. El contenido se comprueba entero al abrir.
func (i *IALocal) Listo() bool {
	m := i.conocido()
	if m == nil {
		return false
	}
	if _, err := motor.CarpetaPara(i.Carpeta, i.Datos, *m); err != nil {
		return false
	}
	return i.Faltan() == 0
}

// Faltan son los bytes de la IA que quedan por bajar: si el modelo ya está, una mejora suya es poca cosa.
func (i *IALocal) Faltan() (n int64) {
	m := i.conocido()
	if m == nil {
		return 0
	}
	mira := func(nombre string, bytes int64) {
		if f, err := os.Stat(filepath.Join(descarga.CarpetaModelos(i.Datos), nombre)); err != nil || f.Size() != bytes {
			n += bytes
		}
	}
	mira(m.Modelo.Archivo, m.Modelo.Bytes)
	if p := m.Parche; p != nil {
		mira(p.Archivo, p.Bytes)
	}
	return n
}

// EnDisco son los bytes del modelo si ya está entero, aunque falte algo más para contestar con él: puede haberlo bajado quien enseña.
func (i *IALocal) EnDisco() int64 {
	if m := i.conocido(); m != nil {
		if f, err := os.Stat(filepath.Join(descarga.CarpetaModelos(i.Datos), m.Modelo.Archivo)); err == nil && f.Size() == m.Modelo.Bytes {
			return m.Modelo.Bytes
		}
	}
	return 0
}

func (i *IALocal) Bajar(ctx context.Context, avance func(string, int64, int64)) error {
	m, _, err := i.Manifiesto(ctx)
	if err != nil {
		return err
	}
	paso := func(hechos, total int64) {
		if total > 0 && hechos >= total {
			avance("comprobando", hechos, total)
		} else {
			avance("bajando", hechos, total)
		}
	}
	if _, err := motor.CarpetaPara(i.Carpeta, i.Datos, m); err != nil {
		if i.Carpeta != "" {
			return &Averia{Motivo: "motor", Detalle: mayuscula(err.Error()), Causa: err}
		}
		if _, err := descarga.MotorVariante(ctx, i.Datos, motor.VarianteMotor(m), paso); err != nil {
			return averiaDescarga(err)
		}
	}
	if _, err := descarga.Modelo(ctx, i.Datos, m, paso); err != nil {
		return averiaDescarga(err)
	}
	if _, err := i.Parche(ctx, m, paso); err != nil {
		return averiaDescarga(err)
	}
	return nil
}

// Parche deja aquí lo aprendido que se le suma al modelo, y dice dónde: si ya lo tiene otra pieza de este programa, de ahí; si no, de donde se publicó o de cualquier puerta.
func (i *IALocal) Parche(ctx context.Context, m tipos.Manifiesto, avance func(hechos, total int64)) (string, error) {
	if p := m.Parche; p != nil && len(i.Cerca) > 0 {
		descarga.DeAqui(ctx, i.Datos, p.Archivo, p.Sha256, p.Bytes, i.Cerca...)
	}
	return descarga.ParcheDe(ctx, enlace.NuevoHTTP(i.Local), i.Datos, m, i.Puertas, avance)
}

func averiaDescarga(err error) error {
	if errors.Is(err, descarga.ErrEspacio) {
		return &Averia{Motivo: "disco", Detalle: mayuscula(err.Error()), Causa: err}
	}
	return &Averia{Motivo: "descarga", Detalle: mayuscula(err.Error()), Causa: err}
}

func (i *IALocal) Abrir(ctx context.Context) (motor.Motor, error) {
	m, _, err := i.Manifiesto(ctx)
	if err != nil {
		return nil, err
	}
	x, err := motor.AbrirLlamaCtx(ctx, motor.CfgLlama{Manifiesto: m, Datos: i.Datos, Carpeta: i.Carpeta, Hilos: i.Hilos, Aviso: i.Aviso})
	if errors.Is(err, descarga.ErrContenido) {
		i.quitarEstropeados(ctx, m)
		return nil, &Averia{Motivo: "motor", Detalle: "El fichero de la IA se había estropeado y lo he quitado. Hay que bajarlo otra vez.", Causa: err}
	}
	if err != nil {
		return nil, err
	}
	return x, nil
}

// quitarEstropeados quita lo bajado que mide lo que debe y no es lo que debe. Si se quedara, Listo lo daría por bueno, no
// se bajaría otra vez y además ocuparía el sitio del bueno.
func (i *IALocal) quitarEstropeados(ctx context.Context, m tipos.Manifiesto) {
	quita := func(nombre, sha string, bytes int64) {
		ruta := filepath.Join(descarga.CarpetaModelos(i.Datos), nombre)
		if descarga.NombreValido(nombre) && errors.Is(descarga.Comprobar(ctx, ruta, sha, bytes), descarga.ErrContenido) {
			_ = os.Remove(ruta)
		}
	}
	quita(m.Modelo.Archivo, m.Modelo.Sha256, m.Modelo.Bytes)
	if p := m.Parche; p != nil {
		quita(p.Archivo, p.Sha256, p.Bytes)
	}
}

// --- Autoprueba: el programa entero, por HTTP, como lo haría el navegador. ---

var reToken = regexp.MustCompile(`<script id="local" type="application/json">\{"token":"([0-9a-f]{64})"\}</script>`)

// ResultadoPrueba de una pregunta real a la IA de este ordenador.
type ResultadoPrueba struct {
	Respuesta string
	Fin       string
	Fichas    int
	Modelo    string
}

// Autoprueba entra en la página del programa ya abierto en dir, baja la IA si falta y le pregunta.
func Autoprueba(ctx context.Context, dir, pregunta string, contar func(string)) (ResultadoPrueba, error) {
	var nada ResultadoPrueba
	entrada, err := avisarAlAbierto(ctx, dir)
	if err != nil {
		return nada, err
	}
	p, err := entrarComoNavegador(ctx, entrada)
	if err != nil {
		return nada, err
	}
	var e Estado
	if err := p.json(ctx, http.MethodGet, "/local/estado", "", &e); err != nil {
		return nada, err
	}
	pedida, visto := false, ""
	for e.Modelo == nil || !e.Modelo.Listo {
		if !pedida && e.Modelo != nil {
			if err := p.json(ctx, http.MethodPost, "/local/modelo/bajar", "{}", nil); err != nil {
				return nada, err
			}
			pedida = true
		}
		if err := esperarUnPoco(ctx); err != nil {
			return nada, err
		}
		if err := p.json(ctx, http.MethodGet, "/local/estado", "", &e); err != nil {
			return nada, err
		}
		if pedida && e.Fase == "error" {
			return nada, errors.New(Frase(e))
		}
		if f := Frase(e); f != visto {
			visto = f
			contar(f)
		}
	}
	contar("Pregunto: " + pregunta)
	return p.preguntar(ctx, pregunta)
}

func esperarUnPoco(ctx context.Context) error {
	select {
	case <-time.After(500 * time.Millisecond):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type pagina struct {
	c      *http.Client
	base   string
	camino string
	token  string
}

var reSigue = regexp.MustCompile(`<a href="(/[0-9a-f]{32}/)">`)

func entrarComoNavegador(ctx context.Context, entrada string) (*pagina, error) {
	base, _, _ := strings.Cut(entrada, "/entrar?")
	p := &pagina{base: base, c: &http.Client{Transport: &http.Transport{Proxy: nil}}}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, entrada, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.c.Do(r)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	sigue := reSigue.FindSubmatch(b)
	if sigue == nil {
		return nil, fmt.Errorf("la página no abre bien (%s)", resp.Status)
	}
	p.camino = string(sigue[1])
	r, err = http.NewRequestWithContext(ctx, http.MethodGet, base+p.camino, nil)
	if err != nil {
		return nil, err
	}
	for _, c := range resp.Cookies() {
		r.AddCookie(c)
	}
	resp, err = p.c.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	m := reToken.FindSubmatch(b)
	if resp.StatusCode != http.StatusOK || m == nil {
		return nil, fmt.Errorf("la página no abre bien (%s)", resp.Status)
	}
	p.token = string(m[1])
	return p, nil
}

func (p *pagina) pedir(ctx context.Context, metodo, ruta, cuerpo string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, metodo, p.base+ruta, strings.NewReader(cuerpo))
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Token", p.token)
	r.Header.Set("Origin", p.base)
	resp, err := p.c.Do(r)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e struct {
			Detalle string `json:"detalle"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		_ = json.Unmarshal(b, &e)
		return nil, fmt.Errorf("%s: %s %s", ruta, resp.Status, e.Detalle)
	}
	return resp, nil
}

func (p *pagina) json(ctx context.Context, metodo, ruta, cuerpo string, destino any) error {
	resp, err := p.pedir(ctx, metodo, ruta, cuerpo)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if destino == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(destino)
}

func (p *pagina) preguntar(ctx context.Context, pregunta string) (ResultadoPrueba, error) {
	var r ResultadoPrueba
	resp, err := p.pedir(ctx, http.MethodPost, "/local/chat", string(jsonDe(map[string]any{
		"mensajes": []motor.Mensaje{{Rol: "usuario", Texto: pregunta}}, "max_fichas": 200, "t_mil": tMinimaPersonas})))
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return r, err
	}
	for _, ev := range strings.Split(string(b), "\n\n") {
		nombre, datos := "", ""
		for _, l := range strings.Split(ev, "\n") {
			if x, ok := strings.CutPrefix(l, "event: "); ok {
				nombre = x
			}
			if x, ok := strings.CutPrefix(l, "data: "); ok {
				datos = x
			}
		}
		var d struct {
			T       string `json:"t"`
			Fin     string `json:"fin"`
			Modelo  string `json:"modelo"`
			Fichas  int    `json:"fichas"`
			Detalle string `json:"detalle"`
		}
		_ = json.Unmarshal([]byte(datos), &d)
		switch nombre {
		case "trozo":
			r.Respuesta += d.T
		case "error":
			return r, errors.New(d.Detalle)
		case "fin":
			r.Fin, r.Fichas, r.Modelo = d.Fin, d.Fichas, d.Modelo
		}
	}
	if r.Fin == "" || strings.TrimSpace(r.Respuesta) == "" {
		return r, errors.New("la IA no ha contestado nada")
	}
	return r, nil
}
