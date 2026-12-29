package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"colmena/interno/descarga"
)

const cadaCuantoVersion = 6 * time.Hour

// avisosVersion: de dónde salen los avisos y quién puede firmarlos. Se copia al crear el programa.
type avisosVersion struct {
	claves, fuentes string
	plazo           time.Duration // para bajar una versión nueva
}

func avisosNormales() avisosVersion {
	return avisosVersion{ClavesVersion, FuentesVersion, 30 * time.Minute}
}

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
	sin := a.avisos.claves == "" || a.avisos.fuentes == ""
	a.mu.Unlock()
	if sin {
		return
	}
	espera := 20 * time.Second // que arranque primero lo importante
	for {
		select {
		case <-time.After(espera):
		case <-ctx.Done():
			return
		}
		espera = cadaCuantoVersion
		if err := a.mirarVersion(ctx); err != nil && ctx.Err() == nil {
			a.cfg.Registro.Printf("aviso: no he podido mirar si hay versión nueva: %v", err)
			espera = time.Hour
		}
	}
}

func (a *App) mirarVersion(ctx context.Context) error {
	a.mu.Lock()
	vista, de := a.g.VersionVista, a.avisos
	a.mu.Unlock()
	claves, err := LeerClaves(de.claves)
	if err != nil {
		return err
	}
	c := clienteVersiones()
	defer c.CloseIdleConnections()
	var fallos []error
	var mejor *VersionNueva
	// Se miran todas las fuentes: una parada en una versión vieja no tapa a las demás.
	for _, u := range strings.Split(de.fuentes, ",") {
		b, err := traerCorto(ctx, c, strings.TrimSpace(u))
		if err != nil {
			fallos = append(fallos, err)
			continue
		}
		v, err := ComprobarVersion(b, claves, vista, a.cfg.Ahora())
		if err != nil {
			fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
			continue
		}
		if mejor != nil {
			if n, _ := CompararVersiones(v.Version, mejor.Version); n <= 0 {
				continue
			}
		}
		mejor = &v
	}
	if mejor == nil {
		return errors.Join(fallos...)
	}
	return a.ofrecer(*mejor)
}

// ofrecer enseña una versión ya comprobada, si es más alta que esta.
func (a *App) ofrecer(v VersionNueva) error {
	n, err := CompararVersiones(v.Version, a.cfg.Version)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if v.Minima != "" {
		m, err := CompararVersiones(a.cfg.Version, v.Minima)
		a.vieja = err == nil && m < 0
	}
	if a.g.VersionVista != v.Version {
		a.g.VersionVista = v.Version
		if err := a.g.escribir(a.cfg.Dir); err != nil {
			return err
		}
	}
	if n <= 0 {
		return nil // ya se tiene
	}
	if a.estVer != nil && a.estVer.Version == v.Version && a.estVer.Estado != "error" {
		return nil // ya está ofrecida o bajándose
	}
	f, hay := v.Para(sistemaPaquete(), a.cfg.Clase)
	a.version, a.fichVer = &v, f
	a.estVer = &EstadoVersion{Version: v.Version, Bytes: f.Bytes, Notas: v.Notas, Estado: "disponible"}
	if !hay {
		a.estVer.Detalle = "Bájala de la página oficial."
	}
	return nil
}

var errSinVersion = errors.New("no hay ninguna versión nueva que instalar")

// Actualizar baja, comprueba e instala la versión ofrecida. Solo se llama cuando la persona pulsa.
func (a *App) Actualizar() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.version == nil || a.fichVer.Nombre == "" || !puedeInstalar(a.cfg.Clase) {
		return errSinVersion
	}
	if a.estVer.Estado == "bajando" || a.estVer.Estado == "lista" {
		return nil
	}
	e := *a.estVer
	e.Estado, e.Detalle = "bajando", ""
	a.estVer = &e
	v, f := *a.version, a.fichVer
	go func() {
		if err := a.instalarVersion(v, f); err != nil {
			a.cfg.Registro.Printf("fallo al actualizar: %v", err)
			a.mu.Lock()
			e := *a.estVer
			e.Estado, e.Detalle = "error", mayuscula(err.Error())
			a.estVer = &e
			a.mu.Unlock()
		}
	}()
	return nil
}

func (a *App) instalarVersion(v VersionNueva, f FicheroVersion) error {
	dir := filepath.Join(a.cfg.Dir, carpetaVersiones)
	a.mu.Lock()
	plazo := a.avisos.plazo
	a.mu.Unlock()
	ctx, fin := context.WithTimeout(a.ctx, plazo)
	defer fin()
	// descarga.Fichero solo acepta el contenido exacto del SHA-256 firmado.
	ruta, err := descarga.Fichero(ctx, dir, f.Nombre, f.Sha256, f.Bytes, f.Fuentes, nil)
	if err != nil {
		return fmt.Errorf("no puedo bajar la versión nueva: %w", err)
	}
	// Entre el clic y ahora puede haber caducado: se vuelve a mirar la fecha.
	if v.Caduca <= a.cfg.Ahora().Unix() {
		return errors.New("el aviso de versión ha caducado mientras se bajaba")
	}
	a.mu.Lock()
	e := *a.estVer
	e.Estado = "lista"
	a.estVer = &e
	a.mu.Unlock()
	if a.cfg.OtroDir {
		// El instalador de Windows abre la versión nueva sin opciones: con la carpeta de siempre se vería otra cartera.
		os.Setenv("RED_DATOS", a.cfg.Dir)
	}
	if err := instalar(a.ctx, ruta, a.cfg.Clase, paraReabrir(a.cfg.Argumentos)); err != nil {
		return err
	}
	a.salir() // el instalador o la copia nueva esperan a que este programa se cierre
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
	carpetaVersiones = "versiones" // dentro de la carpeta de datos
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
