package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/perfil"
	"colmena/interno/versiones"
)

const cadaCuantoVersion = 6 * time.Hour

// avisosVersion: de dónde salen los avisos que firman las claves del programa. Se copia al crearlo.
type avisosVersion struct {
	claves, fuentes string
	plazo           time.Duration // para bajar una versión nueva
	local           bool          // se puede bajar de este mismo ordenador: solo en las pruebas
}

func avisosNormales(red *perfil.Red) avisosVersion {
	return avisosVersion{ClavesVersion, FuentesVersion, 30 * time.Minute, enPruebas(red)}
}

// enPruebas dice si es la red de pruebas de una sola máquina: solo ahí hay sitios en direcciones internas.
func enPruebas(r *perfil.Red) bool { return r != nil && r.Perfil.Nombre == "local" }

func clienteVersiones() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone() // conserva el proxy del sistema
	return &http.Client{Transport: t, Timeout: 30 * time.Second}
}

func traerCorto(ctx context.Context, c *http.Client, u string) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s contesta %s", u, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<10))
}

// buscarVersiones mira de vez en cuando si hay una versión nueva. Solo avisa: nunca instala.
func (a *App) buscarVersiones(ctx context.Context) {
	a.mu.Lock()
	sin := (a.avisos.claves == "" || a.avisos.fuentes == "") && a.cfg.VersionDePuestos == nil
	a.mu.Unlock()
	if sin {
		return
	}
	espera, cada, dicho := 20*time.Second, cadaCuantoVersion, "" // que arranque primero lo importante
	if enPruebas(a.cfg.Red) {                                    // allí siete días son unos segundos
		espera, cada = 2*time.Second, 5*time.Second
	}
	for {
		select {
		case <-time.After(espera):
		case <-ctx.Done():
			return
		}
		err := a.mirarVersion(ctx)
		if err == nil || ctx.Err() != nil {
			espera, dicho = cada, ""
			continue
		}
		espera = min(max(2*espera, time.Hour), cada) // si uno de los dos caminos ya no existe, no se insiste cada hora
		if err.Error() != dicho {
			dicho = err.Error()
			a.cfg.Registro.Printf("aviso: no he podido mirar del todo si hay versión nueva: %v", err)
		}
	}
}

// VersionAprobada es una que han aprobado los nueve puestos.
type VersionAprobada struct {
	versiones.Aprobada
	Ficha versiones.Ficha
	// DeCasa son los puestos que, cuando la firmaron, tenían todavía quienes puso quien hizo el programa (red.json). Con nueve de nueve, los
	// dos caminos son el mismo, y hay que decirlo. -1 = no se sabe.
	DeCasa int
}

// hallada es la última versión de la que responde alguien, sea o no más nueva que esta.
type hallada struct {
	versiones.Ficha
	direccion string // donde se publicó su ficha, si la han aprobado los puestos
	deCasa    *int   // VersionAprobada.DeCasa
}

// oferta es una versión más alta que esta, con el paquete de este ordenador y lo que ve la persona.
type oferta struct {
	hallada
	fich versiones.Fichero // vacío si no hay ninguno para este ordenador
	est  EstadoVersion
}

// aprobadaVista es la última versión aprobada por los nueve puestos que se ha visto en esa red: de ahí nunca se baja.
type aprobadaVista struct {
	Registro string `json:"registro"` // el contrato
	N        int    `json:"n"`
	Version  string `json:"version"`
}

// mirarVersion pregunta por los dos caminos. Cada uno lleva su cuenta de lo más alto que ha visto: quien robara las claves del programa
// podría anunciar la 99999, y eso no debe tapar lo que aprueben los puestos.
func (a *App) mirarVersion(ctx context.Context) error {
	a.mu.Lock()
	vista, de, sabida := a.g.VersionVista, a.avisos, a.g.Aprobada
	a.mu.Unlock()
	var fallos []error
	if de.claves != "" && de.fuentes != "" {
		f, err := DeClaves(ctx, de.claves, de.fuentes, vista, a.cfg.Ahora())
		if err == nil {
			err = a.hallar(versiones.Claves, hallada{Ficha: f}, func(g *guardado) { g.VersionVista = f.Version })
		}
		fallos = append(fallos, err)
	}
	if a.cfg.VersionDePuestos != nil {
		registro := ""
		if a.cfg.Red != nil {
			registro = strings.ToLower(a.cfg.Red.Contratos.Registro)
		}
		if sabida == nil || sabida.Registro != registro {
			sabida = &aprobadaVista{Registro: registro} // de otra red: no cuenta
		}
		u, err := a.cfg.VersionDePuestos(ctx, sabida.N)
		f := u.Ficha
		switch {
		case err != nil:
		case u.N < sabida.N:
			err = fmt.Errorf("la cadena dice que los puestos han aprobado %d versiones y ya eran %d: ese punto de acceso va atrasado", u.N, sabida.N)
		case u.N == 0: // todavía no han aprobado ninguna
		case sabida.Version != "" && versiones.MasAlta(sabida.Version, f.Version):
			err = fmt.Errorf("los puestos han aprobado la versión %s, más vieja que la %s que ya habían aprobado", f.Version, sabida.Version)
		default:
			h := hallada{Ficha: f, direccion: u.Direccion}
			if u.DeCasa >= 0 {
				h.deCasa = &u.DeCasa
			}
			err = a.hallar(versiones.Puestos, h, func(g *guardado) { g.Aprobada = &aprobadaVista{registro, u.N, f.Version} })
		}
		fallos = append(fallos, err)
	}
	return errors.Join(fallos...)
}

// DeClaves da la versión más alta que firman las claves. Se miran todas las fuentes: una parada en una versión vieja no tapa a las demás.
func DeClaves(ctx context.Context, claves, fuentes, vista string, ahora time.Time) (mejor versiones.Ficha, err error) {
	k, err := LeerClaves(claves)
	if err != nil {
		return mejor, err
	}
	c := clienteVersiones()
	defer c.CloseIdleConnections()
	var fallos []error
	for _, u := range strings.Split(fuentes, ",") {
		b, err := traerCorto(ctx, c, strings.TrimSpace(u))
		if err != nil {
			fallos = append(fallos, err)
			continue
		}
		v, err := ComprobarVersion(b, k, vista, ahora)
		if err != nil {
			fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
			continue
		}
		if mejor.V == 0 || versiones.MasAlta(v.Version, mejor.Version) {
			mejor = v
		}
	}
	if mejor.V == 0 {
		return mejor, errors.Join(fallos...)
	}
	return mejor, nil
}

// hallar apunta una versión ya comprobada y pone al día lo que se ofrece. apuntar deja escrito hasta dónde se ha llegado.
func (a *App) hallar(quien string, h hallada, apuntar func(*guardado)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.guardar(apuntar); err != nil {
		return err
	}
	if a.halladas == nil {
		a.halladas = map[string]hallada{}
	}
	a.halladas[quien] = h
	if quien == versiones.Puestos {
		// Solo los puestos, que son quienes pagan el trabajo, pueden decir que una versión ya no sirve para trabajar. Si bastaran las claves de
		// quien hizo el programa, con ellas se podría parar a todo el mundo.
		a.vieja = versiones.MasAlta(h.Minima, a.cfg.Version)
	}
	a.ofrecer()
	return nil
}

// ofrecer prepara lo que se enseña: las versiones más altas que esta, y quién responde de cada una. Van primero las de los puestos, que
// se anuncian 7 días antes a la vista de todos. Si los dos caminos dan el mismo paquete, es una sola. Se llama con mu tomado.
func (a *App) ofrecer() {
	if slices.ContainsFunc(a.ofertas, func(o *oferta) bool { return o.est.Estado == "bajando" || o.est.Estado == "lista" }) {
		return // mientras se instala una no cambia nada
	}
	var l []*oferta
	for _, quien := range []string{versiones.Puestos, versiones.Claves} {
		h, hay := a.halladas[quien]
		if !hay || !versiones.MasAlta(h.Version, a.cfg.Version) {
			continue // ya se tiene
		}
		f, mia := h.Para(sistemaPaquete(), a.cfg.Clase)
		if len(l) == 1 && l[0].Version == h.Version && mia && l[0].fich.Sha256 == f.Sha256 {
			l[0].est.Aprueban = append(l[0].est.Aprueban, quien)
			continue
		}
		o := &oferta{h, f, EstadoVersion{Version: h.Version, Bytes: f.Bytes, Notas: h.Notas, Estado: "disponible", Aprueban: []string{quien}, DeCasa: h.deCasa, Sha256: f.Sha256}}
		switch {
		case mia:
		case slices.ContainsFunc(h.Ficheros, func(x versiones.Fichero) bool { return x.Sistema == sistemaPaquete() }):
			o.est.Detalle = "Esta copia no se puede actualizar sola. Bájala en «Ayudar», en la página de cualquier entrada a la red."
		default:
			o.est.Detalle = "Esta versión no trae ningún paquete para un ordenador como este: hace falta que alguien lo haga."
		}
		l = append(l, o)
	}
	a.ofertas = l
}

// ofrecida da lo que se enseña de la oferta i, o nada. Se llama con mu tomado.
func (a *App) ofrecida(i int) *EstadoVersion {
	if i >= len(a.ofertas) {
		return nil
	}
	e := a.ofertas[i].est
	return &e
}

var errSinVersion = errors.New("no hay ninguna versión nueva que instalar")

// Actualizar baja, comprueba e instala una versión ofrecida: la del paquete con ese sha256 o, sin él, la primera. Solo se llama cuando la
// persona pulsa, y se instala justo lo que tenía delante.
func (a *App) Actualizar(sha string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	i := slices.IndexFunc(a.ofertas, func(o *oferta) bool { return o.fich.Nombre != "" && (sha == "" || o.fich.Sha256 == sha) })
	if i < 0 || !puedeInstalar(a.cfg.Clase) {
		return errSinVersion
	}
	if slices.ContainsFunc(a.ofertas, func(o *oferta) bool { return o.est.Estado == "bajando" || o.est.Estado == "lista" }) {
		return nil
	}
	o := a.ofertas[i]
	o.est.Estado, o.est.Detalle = "bajando", ""
	go func() {
		if err := a.instalarVersion(o); err != nil {
			a.cfg.Registro.Printf("fallo al actualizar: %v", err)
			a.mu.Lock()
			o.est.Estado, o.est.Detalle = "error", mayuscula(err.Error())
			a.mu.Unlock()
		}
	}()
	return nil
}

// instalarla es instalar. Las pruebas ponen otra: la de verdad cambiaría el programa que las está pasando.
var instalarla = instalar

func (a *App) instalarVersion(o *oferta) error {
	dir := filepath.Join(a.cfg.Dir, carpetaVersiones)
	a.mu.Lock()
	plazo, local, aprueban := a.avisos.plazo, a.avisos.local, slices.Clone(o.est.Aprueban)
	a.mu.Unlock()
	ctx, fin := context.WithTimeout(a.ctx, plazo)
	defer fin()
	var puertas []string
	if a.cfg.Puertas != nil {
		puertas = a.cfg.Puertas(ctx)
	}
	ruta, err := o.fich.Bajar(ctx, dir, o.fich.Nombre, o.direccion, puertas, local) // nadie puede hacer que se visite la red de la persona
	if err != nil {
		return fmt.Errorf("no puedo bajar la versión nueva: %w", err)
	}
	// Entre el clic y ahora puede haber caducado: se vuelve a mirar la fecha. Lo que aprueban los puestos no caduca.
	if !slices.Contains(aprueban, versiones.Puestos) && o.Caduca <= a.cfg.Ahora().Unix() {
		return errors.New("el aviso de versión ha caducado mientras se bajaba")
	}
	a.mu.Lock()
	o.est.Estado = "lista"
	a.mu.Unlock()
	if a.cfg.OtroDir {
		// El instalador de Windows abre la versión nueva sin opciones: con la carpeta de siempre se vería otra cartera.
		os.Setenv("RED_DATOS", a.cfg.Dir)
	}
	if err := instalarla(a.ctx, ruta, a.cfg.Clase, paraReabrir(a.cfg.Argumentos)); err != nil {
		return err
	}
	a.salirPara(versiones.ErrSeActualiza) // el instalador o la copia nueva esperan a que este programa se cierre
	return nil
}

// paraReabrir da las opciones con las que abrir la versión nueva: las mismas de ahora (carpeta de datos,
// red, puerto…), esperando a que esta se cierre y enseñando la página, que es lo que mira la persona.
func paraReabrir(args []string) []string {
	r := []string{"app"}
	for _, x := range args {
		n, _, _ := strings.Cut(strings.TrimLeft(x, "-"), "=")
		if strings.HasPrefix(x, "-") && (n == "oculto" || n == "esperar") {
			continue
		}
		r = append(r, x)
	}
	return append(r, "--esperar")
}

// limpiarVersiones borra los restos de una actualización anterior. Solo lo hace el programa que tiene el cerrojo: otra
// copia recién abierta le quitaría la versión que está bajando.
func (a *App) limpiarVersiones() {
	_ = os.RemoveAll(filepath.Join(a.cfg.Dir, carpetaVersiones))
	if a.cfg.Clase != "tgz" && a.cfg.Clase != "app" {
		return // las demás no apartan nada: una carpeta con ese nombre sería de la persona
	}
	if c, err := carpetaPrograma(); err == nil {
		_ = os.RemoveAll(c + sufijoViejo)
		_ = os.RemoveAll(carpetaNueva(c))
	}
}

const (
	carpetaVersiones = "bajando-version-nueva" // dentro de la carpeta de datos, y se borra entera: un nombre que no tenga ya ahí la persona
	ficheroClase     = "paquete.txt"
	sufijoViejo      = ".anterior"
)

func miPrograma() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// LeerClase dice cómo se instaló este programa: instalador, zip, deb, tgz, app o "" si no se sabe.
func LeerClase() string {
	exe, err := miPrograma()
	if err != nil {
		return ""
	}
	d := filepath.Dir(exe)
	for _, p := range []string{filepath.Join(d, ficheroClase), filepath.Join(d, "..", "Resources", ficheroClase)} {
		if b, err := os.ReadFile(p); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

// carpetaPrograma es la carpeta donde está el programa (en macOS, la .app).
func carpetaPrograma() (string, error) {
	exe, err := miPrograma()
	if err != nil {
		return "", err
	}
	d := filepath.Dir(exe)
	if c := filepath.Dir(d); filepath.Base(d) == "MacOS" && filepath.Base(c) == "Contents" && strings.HasSuffix(filepath.Dir(c), ".app") {
		return filepath.Dir(c), nil
	}
	return d, nil
}

// carpetaNueva es donde se abre el paquete, al lado del programa. Siempre la misma: si se corta, se borra al volver a abrir.
func carpetaNueva(programa string) string {
	return filepath.Join(filepath.Dir(programa), ".version-nueva-"+filepath.Base(programa))
}

// pieza es algo del programa que se cambia de una vez: un fichero o una carpeta.
type pieza struct{ de, a string }

// cambiarPrograma extrae el paquete al lado de la carpeta actual y cambia las piezas del programa, nada más: la
// persona puede guardar otras cosas en esa carpeta, incluso sus datos y su cartera. Si algo falla, la versión de
// siempre sigue en su sitio.
func cambiarPrograma(ctx context.Context, paquete string) (carpeta string, err error) {
	vieja, err := carpetaPrograma()
	if err != nil {
		return "", err
	}
	tmp := carpetaNueva(vieja)
	if err := errors.Join(os.RemoveAll(tmp), os.Mkdir(tmp, 0o755)); err != nil {
		return "", fmt.Errorf("no puedo escribir donde está el programa: %w", err)
	}
	defer os.RemoveAll(tmp)
	abierta := filepath.Join(tmp, "abierta")
	if err := descarga.Extraer(ctx, paquete, abierta); err != nil {
		return "", err
	}
	nueva, err := unicaCarpeta(abierta)
	if err != nil {
		return "", err
	}
	l := []pieza{{nueva, vieja}} // en macOS, la .app entera
	if !strings.HasSuffix(vieja, ".app") {
		fs, err := os.ReadDir(nueva)
		if err != nil {
			return "", err
		}
		l = nil
		for _, f := range fs {
			l = append(l, pieza{filepath.Join(nueva, f.Name()), filepath.Join(vieja, f.Name())})
		}
	}
	return vieja, cambiarPiezas(l, vieja+sufijoViejo)
}

// cambiarPiezas pone cada pieza nueva en su sitio y guarda la vieja en aparte. Si una falla, vuelven las de antes.
func cambiarPiezas(l []pieza, aparte string) error {
	if err := os.RemoveAll(aparte); err != nil {
		return err
	}
	if err := os.Mkdir(aparte, 0o755); err != nil {
		return err
	}
	// Sin «.app» en el nombre: si no, el Mac creería que hay dos programas.
	guardada := func(p pieza) string { return filepath.Join(aparte, strings.TrimSuffix(filepath.Base(p.a), ".app")) }
	vuelve := func(p pieza) error {
		if err := os.Rename(guardada(p), p.a); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil // antes no la había
	}
	for i, p := range l {
		// Un fichero se guarda con un segundo nombre y el nuevo se pone encima: si se va la luz, nunca falta el programa.
		// Con una carpeta, o en un disco que no sabe hacerlo, se aparta.
		err := os.Link(p.a, guardada(p))
		if err != nil {
			err = os.Rename(p.a, guardada(p))
		}
		if err == nil || errors.Is(err, os.ErrNotExist) {
			if err = os.Rename(p.de, p.a); err == nil {
				continue
			}
			err = errors.Join(err, vuelve(p))
		}
		for _, q := range l[:i] {
			err = errors.Join(err, os.Rename(q.a, q.de), vuelve(q))
		}
		return fmt.Errorf("no puedo cambiar el programa por el nuevo: %w", err)
	}
	return nil
}

// unicaCarpeta: los paquetes traen todo dentro de una sola carpeta.
func unicaCarpeta(dir string) (string, error) {
	fs, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	r := ""
	for _, f := range fs {
		if !f.IsDir() {
			continue
		}
		if r != "" {
			return "", errors.New("el paquete trae más de una carpeta")
		}
		r = filepath.Join(dir, f.Name())
	}
	if r == "" {
		return "", errors.New("el paquete está vacío")
	}
	return r, nil
}
