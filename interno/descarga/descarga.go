// Paquete descarga: baja ficheros grandes de varias fuentes y solo acepta el contenido exacto.
//
// Un fichero nunca se da por bueno por su nombre: siempre se comprueban su tamaño y su sha256.
// Las descargas a medias se guardan aparte y se continúan; el nombre final aparece de una vez,
// cuando el contenido ya está comprobado.
package descarga

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"colmena/interno/tipos"
)

// Errores que quien llama puede querer distinguir.
var (
	ErrContenido = errors.New("el contenido no es el esperado")
	ErrEspacio   = errors.New("no hay espacio suficiente en el disco")
)

const margenDisco = 200 << 20 // se deja siempre algo libre

// Plazos. Son variables para poder probar los fallos sin esperar minutos.
var (
	sinDatos    = 45 * time.Second // corte de una conexión que no avanza
	esperaCorta = 2 * time.Second  // primera espera entre reintentos
	reintentos  = 4                // seguidos y sin avanzar nada, por fuente
	ventana     = 15 * time.Second // cada cuánto se mira si una fuente da lo bastante
	buenPlazo   = 2 * time.Minute  // si al paso que va tardaría más en acabar, se prueba con otra
)

// Bytes por segundo. Con menos del primero, el mismo que exige una puerta a quien baja de ella, una fuente pierde el turno si queda otra por
// probar. También si, al paso que va, tardaría más que buenPlazo en acabar. Con menos de goteo no se espera a ninguna: a ese paso no acabaría nunca.
const (
	ritmoMinimo = 32 << 10
	goteo       = 1 << 10
)

// exige son los bytes por segundo que tiene que dar una fuente para que se siga con ella, según lo que falte por bajar.
type exige func(faltan int64) float64

func deSobra(faltan int64) float64 { return max(ritmoMinimo, float64(faltan)/buenPlazo.Seconds()) }

// comoOtra: que no dé mucho menos de lo que dio otra. Si se cambiara por poco, entre dos parecidas se estaría yendo y viniendo.
func comoOtra(r float64) exige { return func(int64) float64 { return max(goteo, r*2/3) } }

var reSha = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CarpetaMotor y CarpetaModelos: dónde guarda cada cosa el programa dentro de su carpeta de datos.
func CarpetaMotor(datos string) string   { return filepath.Join(datos, "motor") }
func CarpetaModelos(datos string) string { return filepath.Join(datos, "modelos") }

// Modelo baja el modelo del manifiesto, si no está ya, y devuelve su ruta comprobada.
func Modelo(ctx context.Context, datos string, man tipos.Manifiesto, avance func(hechos, total int64)) (string, error) {
	x := man.Modelo
	return Fichero(ctx, CarpetaModelos(datos), x.Archivo, x.Sha256, x.Bytes, x.Fuentes, avance)
}

// Libre dice cuántos bytes quedan libres en el disco de una carpeta.
func Libre(dir string) (uint64, error) { return espacioLibre(dir) }

// Total dice cuántos bytes tiene ese disco.
func Total(dir string) (uint64, error) { return tamanoDisco(dir) }

// Reserva es lo que los registros de lo que se enseña dejan siempre libre en ese disco: la octava parte, y entre 5 y 8 GB. Con menos de 4 libres un puesto ya no admite a gente nueva
// (asiento.Limites), y eso no puede pasar por culpa de lo que se guarda aquí.
func Reserva(dir string) int64 {
	const menos, mas = 5 << 30, 8 << 30
	if t, err := tamanoDisco(dir); err == nil && t > 0 {
		return int64(min(max(t/8, menos), mas))
	}
	return mas
}

// QuedaPoco dice si a ese disco le falta poco para llegar a la reserva: es hora de borrar antes lo que ya no hace falta aquí.
func QuedaPoco(dir string) bool {
	n, err := espacioLibre(dir)
	return err == nil && n < uint64(Reserva(dir)/2*3)
}

// Parche baja la mejora del manifiesto. Devuelve "" si el modelo no lleva ninguna.
func Parche(ctx context.Context, datos string, man tipos.Manifiesto, avance func(hechos, total int64)) (string, error) {
	return ParcheDe(ctx, nuevoHTTP(), datos, man, nil, avance)
}

// ParcheDe es lo mismo y, si no la da nadie de los que dice el manifiesto, la pide a unas puertas de la red por su sha256: la guardan mientras se usa. Así no depende de que
// siga en marcha el sitio donde se publicó. h no debe visitar direcciones internas: una puerta la pone cualquiera.
func ParcheDe(ctx context.Context, h *http.Client, datos string, man tipos.Manifiesto, puertas []string, avance func(hechos, total int64)) (string, error) {
	x := man.Parche
	if x == nil {
		return "", nil
	}
	l := slices.Clone(x.Fuentes)
	for _, p := range puertas {
		if u := strings.TrimRight(p, "/") + "/v1/ficheros/" + strings.ToLower(x.Sha256); !slices.Contains(l, u) {
			l = append(l, u)
		}
	}
	return FicheroDe(ctx, h, CarpetaModelos(datos), x.Archivo, x.Sha256, x.Bytes, l, avance)
}

// DeAqui deja en la carpeta de los modelos algo que otra pieza de este mismo programa ya tiene guardado con su sha256 por nombre, y dice si lo ha encontrado: así no se baja de internet lo que ya está
// aquí. Se compara entero antes de darlo por bueno.
func DeAqui(ctx context.Context, datos, nombre, sha string, bytes int64, carpetas ...string) bool {
	sha, ruta := strings.ToLower(sha), filepath.Join(CarpetaModelos(datos), nombre)
	if !NombreValido(nombre) || !reSha.MatchString(sha) || Comprobar(ctx, ruta, sha, bytes) == nil {
		return false // ya está, o no se puede
	}
	for _, d := range carpetas {
		for _, n := range []string{sha, sha + filepath.Ext(nombre)} {
			de := filepath.Join(d, n)
			if Comprobar(ctx, de, sha, bytes) != nil || os.MkdirAll(filepath.Dir(ruta), 0o755) != nil {
				continue
			}
			nueva := ruta + ".aqui"
			_ = os.Remove(nueva)
			if (os.Link(de, nueva) == nil || copiar(de, nueva) == nil) && Comprobar(ctx, nueva, sha, bytes) == nil && os.Rename(nueva, ruta) == nil {
				return true
			}
			_ = os.Remove(nueva)
		}
	}
	return false
}

func copiar(de, a string) (err error) {
	f, err := os.Open(de)
	if err != nil {
		return err
	}
	defer f.Close()
	g, err := os.Create(a)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, g.Close()) }()
	if _, err = io.Copy(g, f); err != nil {
		return err
	}
	return g.Sync()
}

// Quitar borra ficheros de modelos que ya no hacen falta. No es un error que no estén.
func Quitar(datos string, nombres ...string) error {
	var fallos []error
	for _, n := range nombres {
		if NombreValido(n) {
			if err := os.Remove(filepath.Join(CarpetaModelos(datos), n)); err != nil && !errors.Is(err, os.ErrNotExist) {
				fallos = append(fallos, err)
			}
		}
	}
	return errors.Join(fallos...)
}

type visto struct {
	bytes int64
	fecha time.Time
	sha   string
}

var (
	vistosMu sync.Mutex
	vistos   = map[string]visto{} // comprobados en esta ejecución, con su tamaño y fecha
)

// Comprobar verifica tamaño y sha256 de un fichero. Dentro de una misma ejecución no repite el
// cálculo si el fichero no ha cambiado.
func Comprobar(ctx context.Context, ruta, sha string, bytes int64) error {
	sha = strings.ToLower(sha)
	if !reSha.MatchString(sha) {
		return errors.New("falta el sha256 con el que comparar")
	}
	f, err := os.Open(ruta)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("no está el fichero %s", ruta)
		}
		return err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return err
	}
	if !i.Mode().IsRegular() {
		return fmt.Errorf("%s no es un fichero normal", ruta)
	}
	if bytes > 0 && i.Size() != bytes {
		return fmt.Errorf("%w: %s ocupa %d bytes y debería ocupar %d", ErrContenido, filepath.Base(ruta), i.Size(), bytes)
	}
	suyo, err := resumir(ctx, f, i)
	if err != nil {
		return err
	}
	if suyo != sha {
		return fmt.Errorf("%w: el sha256 de %s es %s y debería ser %s", ErrContenido, filepath.Base(ruta), suyo, sha)
	}
	return nil
}

// Sha256 de un fichero. Dentro de una misma ejecución no se repite la cuenta si no ha cambiado.
func Sha256(ctx context.Context, ruta string) (string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !i.Mode().IsRegular() {
		return "", fmt.Errorf("%s no es un fichero normal", ruta)
	}
	return resumir(ctx, f, i)
}

func resumir(ctx context.Context, f *os.File, i os.FileInfo) (string, error) {
	vistosMu.Lock()
	v, ok := vistos[f.Name()]
	vistosMu.Unlock()
	if !ok || v.bytes != i.Size() || !v.fecha.Equal(i.ModTime()) {
		h := sha256.New()
		if _, err := io.CopyBuffer(h, lectorCtx{ctx, f}, make([]byte, 1<<20)); err != nil {
			return "", err
		}
		v = visto{i.Size(), i.ModTime(), hex.EncodeToString(h.Sum(nil))}
		vistosMu.Lock()
		vistos[f.Name()] = v
		vistosMu.Unlock()
	}
	return v.sha, nil
}

type lectorCtx struct {
	ctx context.Context
	r   io.Reader
}

func (l lectorCtx) Read(b []byte) (int, error) {
	if err := l.ctx.Err(); err != nil {
		return 0, err
	}
	return l.r.Read(b)
}

// NombreValido: un nombre simple, sin carpetas ni caracteres problemáticos en ningún sistema.
func NombreValido(n string) bool {
	if n == "" || len(n) > 200 || strings.HasPrefix(n, ".") || strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ") {
		return false
	}
	for _, c := range n {
		if c < 32 || c == 127 || strings.ContainsRune(`/\:*?"<>|`, c) {
			return false
		}
	}
	b, _, _ := strings.Cut(strings.ToUpper(n), ".")
	switch b {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	return len(b) != 4 || !(strings.HasPrefix(b, "COM") || strings.HasPrefix(b, "LPT")) || b[3] < '0' || b[3] > '9'
}

// Fichero deja en dir un fichero con ese nombre y exactamente ese contenido, y devuelve su ruta.
//
// Cada fuente es una dirección https. Si acaba en varias partes, se escriben seguidas y separadas
// por "|". También valen los registros de imágenes (Docker Hub, GitHub) que dan un pase anónimo.
// avance puede ser nil; se llama como mucho unas cinco veces por segundo.
func Fichero(ctx context.Context, dir, nombre, sha string, bytes int64, fuentes []string, avance func(hechos, total int64)) (string, error) {
	return FicheroDe(ctx, nuevoHTTP(), dir, nombre, sha, bytes, fuentes, avance)
}

// FicheroDe es como Fichero con otro cliente HTTP. Si las fuentes las puede poner cualquiera, tiene que ser uno que no visite direcciones
// internas, tampoco tras una redirección (enlace.NuevoHTTP).
func FicheroDe(ctx context.Context, h *http.Client, dir, nombre, sha string, bytes int64, fuentes []string, avance func(hechos, total int64)) (string, error) {
	sha = strings.ToLower(sha)
	switch {
	case !NombreValido(nombre):
		return "", fmt.Errorf("nombre de fichero no permitido: %q", nombre)
	case !reSha.MatchString(sha):
		return "", fmt.Errorf("no se puede bajar %s sin saber su sha256", nombre)
	case bytes <= 0:
		return "", fmt.Errorf("no se puede bajar %s sin saber su tamaño", nombre)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	ruta, err := filepath.Abs(filepath.Join(dir, nombre))
	if err != nil {
		return "", err
	}
	if Comprobar(ctx, ruta, sha, bytes) == nil {
		if avance != nil {
			avance(bytes, bytes)
		}
		return ruta, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	d := &bajada{http: h, ruta: ruta, sha: sha, bytes: bytes, avance: avance}
	d.parcial = parcialDe(ruta, sha)
	if err := d.abrir(ctx); err != nil {
		return "", err
	}
	defer d.dejar()
	// Otro programa pudo terminar la misma descarga mientras se esperaba el turno.
	if Comprobar(ctx, ruta, sha, bytes) == nil {
		d.borrar()
		return ruta, nil
	}
	if len(fuentes) == 0 {
		return "", fmt.Errorf("no hay ninguna dirección de donde bajar %s", nombre)
	}
	if libre, err := espacioLibre(dir); err == nil && libre < uint64(bytes-d.hechos+margenDisco) {
		return "", fmt.Errorf("%w: faltan por bajar %s y solo quedan %s libres en %s", ErrEspacio, Tamano(bytes-d.hechos), Tamano(int64(libre)), dir)
	}
	if err := d.traer(ctx, fuentes); err != nil {
		return "", err
	}
	return ruta, nil
}

func parcialDe(ruta, sha string) string { return ruta + "." + sha[:12] + ".parcial" }

// AMedias dice cuántos bytes del modelo ya ocupan sitio en el disco, de una bajada que se cortó.
func AMedias(datos string, man tipos.Manifiesto) int64 {
	sha := strings.ToLower(man.Modelo.Sha256)
	if !reSha.MatchString(sha) {
		return 0
	}
	i, err := os.Stat(parcialDe(filepath.Join(CarpetaModelos(datos), man.Modelo.Archivo), sha))
	if err != nil {
		return 0
	}
	return min(i.Size(), man.Modelo.Bytes)
}

// EspacioLibre dice cuántos bytes quedan en el disco donde está, o estará, una carpeta. 0 si no se sabe.
func EspacioLibre(dir string) uint64 {
	for {
		if n, err := espacioLibre(dir); err == nil {
			return n
		}
		arriba := filepath.Dir(dir)
		if arriba == dir {
			return 0
		}
		dir = arriba
	}
}

// Tamano escribe una cantidad de bytes para una persona.
func Tamano(b int64) string {
	switch {
	case b >= 1e9:
		return strings.Replace(fmt.Sprintf("%.1f GB", float64(b)/1e9), ".", ",", 1)
	case b >= 1e6:
		return fmt.Sprintf("%d MB", b/1e6)
	}
	return fmt.Sprintf("%d KB", (b+999)/1000)
}

type bajada struct {
	http               *http.Client
	ruta, parcial, sha string
	bytes, hechos      int64
	llega              atomic.Int64 // todo lo recibido, para medir a cada fuente
	conecta            bool         // ha contestado alguna, aunque sea que no: lo que falla no es la conexión de aquí
	avance             func(int64, int64)
	ultimo             time.Time
	f                  *os.File
	h                  hash.Hash
}

// abrir toma el fichero a medias, solo para este programa, y repasa lo que ya tenía.
func (d *bajada) abrir(ctx context.Context) error {
	f, err := os.OpenFile(d.parcial, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	for {
		ok, err := bloquear(f)
		if err != nil {
			f.Close()
			return err
		}
		if ok {
			break
		}
		if err := dormir(ctx, time.Second); err != nil { // otro programa lo está bajando
			f.Close()
			return err
		}
	}
	d.f, d.h = f, sha256.New()
	n, err := io.CopyBuffer(d.h, lectorCtx{ctx, f}, make([]byte, 1<<20))
	if err != nil {
		f.Close()
		return err
	}
	d.hechos = n
	if n > d.bytes {
		if err := d.vaciar(); err != nil {
			f.Close()
			return err
		}
	}
	d.contar(true)
	return nil
}

func (d *bajada) vaciar() error {
	if err := d.f.Truncate(0); err != nil {
		return err
	}
	if _, err := d.f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	d.h.Reset()
	d.hechos = 0
	return nil
}

func (d *bajada) dejar() {
	if d.f != nil {
		d.f.Close()
		d.f = nil
	}
}

func (d *bajada) borrar() {
	d.dejar()
	_ = os.Remove(d.parcial)
}

func (d *bajada) contar(ya bool) {
	if d.avance != nil && (ya || time.Since(d.ultimo) > 200*time.Millisecond) {
		d.ultimo = time.Now()
		d.avance(d.hechos, d.bytes)
	}
}

func dormir(ctx context.Context, t time.Duration) error {
	r := time.NewTimer(t)
	defer r.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-r.C:
		return nil
	}
}

// errorFuente: esta fuente no sirve para este fichero; insistir no lo arregla.
type errorFuente struct{ error }

func (d *bajada) completo() bool {
	return d.hechos == d.bytes && hex.EncodeToString(d.h.Sum(nil)) == d.sha
}

// marca es un punto al que se puede volver.
type marca struct {
	hechos int64
	h      hash.Hash
}

func (d *bajada) marcar() marca {
	if c, sabe := d.h.(hash.Cloner); sabe {
		if h, err := c.Clone(); err == nil {
			return marca{d.hechos, h}
		}
	}
	return marca{}
}

// volver tira lo que se ha recibido desde un punto.
func (d *bajada) volver(m marca) error {
	if m.h == nil || d.hechos == m.hechos {
		return nil
	}
	if err := d.f.Truncate(m.hechos); err != nil {
		return err
	}
	if _, err := d.f.Seek(m.hechos, io.SeekStart); err != nil {
		return err
	}
	d.hechos, d.h = m.hechos, m.h
	return nil
}

// traer prueba las fuentes por orden, dos vueltas. Cada una sigue donde se quedó la anterior. Cualquiera puede apuntar en el Registro puertas
// que dicen que lo tienen y después gotean: la que da muy poco pierde el turno, y no se vuelve a ella mientras quede otra.
func (d *bajada) traer(ctx context.Context, fuentes []string) error {
	var fallos []string
	malas, lentas := map[int]bool{}, map[int]float64{} // las que no sirven para este fichero, y las que van despacio, con su ritmo
	dieron := map[int]bool{}
	quedan := func(menos int) bool {
		for i := range fuentes {
			if _, lenta := lentas[i]; i != menos && !malas[i] && !lenta {
				return true
			}
		}
		return false
	}
	// una sigue con una fuente. err: no se puede seguir con ninguna.
	una := func(i int, minimo exige, cada time.Duration, veces int) (hecho bool, err error) {
		for !malas[i] {
			antes := d.marcar()
			desde, llega := d.hechos, d.llega.Load()
			err := d.fuente(ctx, fuentes[i], minimo, cada, veces)
			dieron[i] = dieron[i] || d.llega.Load() > llega
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			var ed errorDisco
			if errors.Is(err, ErrEspacio) || errors.As(err, &ed) {
				return false, err
			}
			if err != nil {
				fallos = append(fallos, fmt.Sprintf("%s: %v", servidor(fuentes[i]), err))
				var ef errorFuente
				var l errLenta
				malas[i] = errors.As(err, &ef)
				if errors.As(err, &l) {
					lentas[i] = float64(l)
				} else {
					delete(lentas, i) // no es que vaya despacio: ha dejado de dar
				}
				if l > 0 && l < goteo && d.hechos-desde < 1<<20 { // lo que da una así puede no ser bueno, y no se pierde nada por tirarlo
					return false, d.volver(antes)
				}
				return false, nil // la siguiente fuente continúa
			}
			if d.completo() {
				return true, d.terminar(ctx)
			}
			// El contenido no coincide. Si todo venía de esta fuente, es ella la que está mal. Si
			// había trozos de otra, no se sabe: se empieza de cero solo con esta.
			if err := d.vaciar(); err != nil {
				return false, err
			}
			fallos = append(fallos, fmt.Sprintf("%s: %v", servidor(fuentes[i]), ErrContenido))
			malas[i] = desde == 0
		}
		return false, nil
	}
	for vuelta := range 2 {
		for i := range fuentes {
			if _, lenta := lentas[i]; malas[i] || lenta {
				continue
			}
			minimo, cada, veces := exige(deSobra), ventana, 1
			if !quedan(i) { // es la última: basta con que no vaya peor que la mejor de las que ya se han probado
				if minimo = comoOtra(mejorDe(lentas, i)); len(lentas) == 0 {
					cada = 6 * ventana
				}
			}
			// Con una que no contesta se insiste solo si es la única, si antes sí daba o si no contesta nadie, que será cosa de esta conexión.
			if len(fuentes) == 1 || dieron[i] && !quedan(i) || vuelta > 0 && !d.conecta {
				veces = reintentos
			}
			if len(fuentes) == 1 { // no hay donde elegir: se aguanta un corte de varios minutos
				cada = 30 * ventana
			}
			if hecho, err := una(i, minimo, cada, veces); hecho || err != nil {
				return err
			}
		}
	}
	// Quizá lo lento sea la conexión de aquí: se sigue con la que más daba, y se cambia solo si pasa a dar menos de lo que dio otra. Mientras llegue algo no se deja de bajar.
	for {
		maps.DeleteFunc(lentas, func(i int, r float64) bool { return malas[i] || r < goteo })
		mejores := slices.SortedFunc(maps.Keys(lentas), func(i, j int) int { return cmp.Or(cmp.Compare(lentas[j], lentas[i]), i-j) })
		if len(mejores) == 0 {
			break
		}
		i := mejores[0]
		if hecho, err := una(i, comoOtra(mejorDe(lentas, i)), 2*ventana, reintentos); hecho || err != nil {
			return err
		}
	}
	if n := len(fallos); n > 8 {
		fallos = append(fallos[:8:8], fmt.Sprintf("y %d fallos más", n-8))
	}
	return fmt.Errorf("no se ha podido bajar %s. Comprueba la conexión a internet y vuelve a intentarlo: lo ya bajado se aprovecha. Detalle: %s", filepath.Base(d.ruta), strings.Join(fallos, "; "))
}

// mejorDe es lo que más ha dado alguna de esas fuentes, sin contar una.
func mejorDe(ritmos map[int]float64, menos int) (r float64) {
	for i, x := range ritmos {
		if i != menos {
			r = max(r, x)
		}
	}
	return r
}

// terminar asegura los datos en el disco y pone el nombre final de una sola vez.
func (d *bajada) terminar(ctx context.Context) error {
	if err := d.f.Sync(); err != nil {
		return err
	}
	d.dejar()
	// En Windows no se puede poner el nombre mientras otro programa tiene abierto el fichero, por ejemplo
	// porque está comprobando el mismo que acaba de bajar él. Suele durar muy poco: se insiste un rato.
	for fin := time.Now().Add(10 * time.Second); ; {
		err := os.Rename(d.parcial, d.ruta)
		if err == nil {
			break
		}
		if Comprobar(ctx, d.ruta, d.sha, d.bytes) == nil {
			os.Remove(d.parcial)
			return nil // otro programa llegó antes con lo mismo
		}
		if ctx.Err() != nil || time.Now().After(fin) {
			return fmt.Errorf("el fichero se ha bajado bien pero no se ha podido guardar con su nombre (¿lo está usando otro programa?): %w", err)
		}
		time.Sleep(150 * time.Millisecond)
	}
	if i, err := os.Stat(d.ruta); err == nil {
		vistosMu.Lock()
		vistos[d.ruta] = visto{i.Size(), i.ModTime(), d.sha}
		vistosMu.Unlock()
	}
	d.contar(true)
	return nil
}

// mover cambia un nombre de una vez. En Windows el antivirus retiene unos segundos lo recién escrito,
// sobre todo si son programas: se insiste un poco antes de darse por vencido.
func mover(de, a string) error {
	for i := 0; ; i++ {
		err := os.Rename(de, a)
		var n syscall.Errno
		retenido := runtime.GOOS == "windows" && errors.As(err, &n) && (n == 5 || n == 32) // acceso denegado, en uso
		if err == nil || !retenido || i >= 20 {
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func servidor(u string) string {
	if p, err := url.Parse(strings.Split(u, "|")[0]); err == nil && p.Host != "" {
		return p.Host
	}
	return u
}

// errLenta: da tantos bytes por segundo, y son muy pocos.
type errLenta float64

func (e errLenta) Error() string {
	return fmt.Sprintf("va demasiado despacio, a %s por segundo", Tamano(int64(e)))
}

// vigilar corta una fuente si en alguna ventana da menos de lo que se le exige. Cuenta todo su tiempo, también las esperas entre
// reintentos: si no, bastaría con dar un byte y cortar, una y otra vez. faltan son los bytes que faltaban al empezar con ella.
func (d *bajada) vigilar(ctx context.Context, cortar context.CancelCauseFunc, minimo exige, faltan int64, cada time.Duration) {
	t := time.NewTicker(cada)
	defer t.Stop()
	empezo := d.llega.Load()
	for antes := empezo; ; {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			ya := d.llega.Load()
			if r := float64(ya-antes) / cada.Seconds(); r < minimo(faltan-(ya-empezo)) {
				cortar(errLenta(r))
				return
			}
			antes = ya
		}
	}
}

// fuente sigue bajando de una fuente hasta completar el tamaño, con reintentos.
func (d *bajada) fuente(ctx context.Context, u string, minimo exige, cada time.Duration, reintentos int) (err error) {
	partes := strings.Split(u, "|")
	for i := range partes {
		partes[i] = strings.TrimSpace(partes[i])
		if err := direccionValida(partes[i], sinCertificado(d.http)); err != nil {
			return errorFuente{err}
		}
	}
	ctx, cortar := context.WithCancelCause(ctx)
	defer cortar(nil)
	var ultimo error
	defer func() {
		var l errLenta
		if err != nil && errors.As(context.Cause(ctx), &l) {
			if err = l; l == 0 && ultimo != nil { // no es que vaya despacio: es que no contesta
				err = ultimo
			}
		}
	}()
	go d.vigilar(ctx, cortar, minimo, d.bytes-d.hechos, cada)
	c := &cliente{http: d.http, contesta: &d.conecta}
	defer c.http.CloseIdleConnections()
	var tam []int64
	seguidos := 0
	for d.hechos < d.bytes {
		antes := d.hechos
		err := func() error {
			if tam == nil {
				t, err := c.tamanos(ctx, partes, d.bytes)
				if err != nil {
					return err
				}
				tam = t
			}
			return d.tramo(ctx, c, partes, tam)
		}()
		if err == nil {
			continue
		}
		var ef errorFuente
		var ed errorDisco
		if ctx.Err() != nil || errors.As(err, &ef) || errors.As(err, &ed) || errors.Is(err, ErrEspacio) {
			return err
		}
		ultimo = err
		if d.hechos > antes {
			seguidos = 0
		}
		if seguidos++; seguidos > reintentos {
			return err
		}
		if err := dormir(ctx, esperaCorta<<(seguidos-1)); err != nil {
			return err
		}
	}
	return nil
}

// tramo baja lo que falta de la parte en la que se quedó.
func (d *bajada) tramo(ctx context.Context, c *cliente, partes []string, tam []int64) error {
	i, ini := 0, int64(0)
	for i < len(tam)-1 && d.hechos >= ini+tam[i] {
		ini += tam[i]
		i++
	}
	en, quedan := d.hechos-ini, tam[i]-(d.hechos-ini)
	ctx, cortar := context.WithCancel(ctx)
	defer cortar()
	vigia := time.AfterFunc(sinDatos, cortar)
	defer vigia.Stop()
	r, err := c.abrir(ctx, partes[i], en, tam[i])
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusOK && en > 0 {
		// La fuente no sabe continuar: se saltan los bytes que ya se tienen.
		for salto := en; salto > 0; {
			vigia.Reset(sinDatos)
			n, err := io.CopyN(io.Discard, r.Body, min(salto, 1<<20))
			d.llega.Add(n)
			if err != nil {
				return fmt.Errorf("conexión cortada: %w", err)
			}
			salto -= n
		}
	}
	b := make([]byte, 256<<10)
	for quedan > 0 {
		vigia.Reset(sinDatos)
		n, err := r.Body.Read(b[:min(int64(len(b)), quedan)])
		if n > 0 {
			if _, e := d.f.Write(b[:n]); e != nil {
				if libre, x := espacioLibre(filepath.Dir(d.ruta)); x == nil && libre < 16<<20 {
					return fmt.Errorf("%w: %v", ErrEspacio, e)
				}
				return errorDisco{e}
			}
			d.h.Write(b[:n])
			d.llega.Add(int64(n))
			d.hechos += int64(n)
			quedan -= int64(n)
			d.contar(false)
		}
		if err != nil && quedan > 0 {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			return fmt.Errorf("conexión cortada: %w", err)
		}
	}
	return nil
}

type errorDisco struct{ error }

// sinCertificado dice si es el cliente de una red de prueba, donde las puertas pueden no tener certificado.
func sinCertificado(h *http.Client) bool {
	if h == nil {
		return false
	}
	x, sabe := h.Transport.(interface{ SinCertificado() bool })
	return sabe && x.SinCertificado()
}

// direccionValida: solo https, menos hacia este mismo ordenador. En una red de prueba vale también http hacia fuera: lo que se baja se compara siempre con su sha256, así que nadie puede cambiarlo por
// el camino. Lo que se perdería es que nadie vea qué se baja, y en la red definitiva eso se mantiene.
func direccionValida(u string, prueba bool) error {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return fmt.Errorf("dirección no válida: %q", u)
	}
	if p.Scheme == "https" || prueba && p.Scheme == "http" {
		return nil
	}
	ip := net.ParseIP(p.Hostname())
	if p.Scheme == "http" && (p.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil // pruebas en el mismo ordenador
	}
	return fmt.Errorf("solo se admiten direcciones https: %q", u)
}

// --- peticiones ---

type cliente struct {
	http     *http.Client
	contesta *bool             // se pone en cuanto llega una respuesta
	pases    map[string]string // pase anónimo por servidor
}

func nuevoHTTP() *http.Client {
	t := &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 20 * time.Second,
		ResponseHeaderTimeout: time.Minute, IdleConnTimeout: 30 * time.Second, DisableCompression: true,
		DialContext: (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext}
	return &http.Client{Transport: t, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 10 {
			return errors.New("demasiados saltos de una dirección a otra")
		}
		return direccionValida(r.URL.String(), false)
	}}
}

func (c *cliente) hacer(ctx context.Context, u, rango string) (*http.Response, error) {
	for vez := 0; ; vez++ {
		q, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, errorFuente{err}
		}
		q.Header.Set("User-Agent", "descarga/1")
		q.Header.Set("Range", rango)
		if p := c.pases[q.URL.Host]; p != "" {
			q.Header.Set("Authorization", "Bearer "+p)
		}
		r, err := c.http.Do(q)
		if err != nil {
			return nil, err
		}
		*c.contesta = true
		if r.StatusCode == http.StatusUnauthorized && vez == 0 {
			reto := r.Header.Get("WWW-Authenticate")
			r.Body.Close()
			if err := c.pase(ctx, q.URL.Host, reto); err != nil {
				return nil, err
			}
			continue
		}
		return r, nil
	}
}

var reReto = regexp.MustCompile(`(\w+)="([^"]*)"`)

// pase pide el permiso anónimo de los registros de imágenes (norma OCI).
func (c *cliente) pase(ctx context.Context, host, reto string) error {
	if !strings.HasPrefix(strings.ToLower(reto), "bearer ") {
		return errorFuente{errors.New("la fuente pide identificarse")}
	}
	v, realm := url.Values{}, ""
	for _, x := range reReto.FindAllStringSubmatch(reto, -1) {
		if x[1] == "realm" {
			realm = x[2]
		} else if x[1] == "service" || x[1] == "scope" {
			v.Set(x[1], x[2])
		}
	}
	if err := direccionValida(realm, false); err != nil {
		return errorFuente{err}
	}
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, realm+"?"+v.Encode(), nil)
	if err != nil {
		return errorFuente{err}
	}
	r, err := c.http.Do(q)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	var t struct {
		Token  string `json:"token"`
		Token2 string `json:"access_token"`
	}
	if r.StatusCode != http.StatusOK {
		return estado(r)
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&t); err != nil {
		return err
	}
	if t.Token == "" {
		t.Token = t.Token2
	}
	if t.Token == "" {
		return errorFuente{errors.New("la fuente no ha dado un pase")}
	}
	if c.pases == nil {
		c.pases = map[string]string{}
	}
	c.pases[host] = t.Token
	return nil
}

func estado(r *http.Response) error {
	err := fmt.Errorf("la fuente ha contestado %d", r.StatusCode)
	switch r.StatusCode {
	case http.StatusRequestTimeout, http.StatusTooManyRequests:
		return err
	}
	if r.StatusCode >= 500 {
		return err
	}
	return errorFuente{err}
}

// total lee el tamaño completo que anuncia una respuesta, o -1.
func total(r *http.Response) int64 {
	if r.StatusCode == http.StatusPartialContent {
		_, t, ok := strings.Cut(r.Header.Get("Content-Range"), "/")
		if n, err := strconv.ParseInt(t, 10, 64); ok && err == nil {
			return n
		}
		return -1
	}
	return r.ContentLength
}

// tamanos averigua cuánto ocupa cada parte y comprueba que suman lo esperado antes de bajar nada.
func (c *cliente) tamanos(ctx context.Context, partes []string, bytes int64) ([]int64, error) {
	if len(partes) == 1 {
		return []int64{bytes}, nil // se comprueba al abrir
	}
	t, suma := make([]int64, len(partes)), int64(0)
	for i, u := range partes {
		ctx, fin := context.WithTimeout(ctx, 2*time.Minute)
		r, err := c.hacer(ctx, u, "bytes=0-0")
		if err != nil {
			fin()
			return nil, err
		}
		n := total(r)
		r.Body.Close()
		fin()
		if r.StatusCode != http.StatusOK && r.StatusCode != http.StatusPartialContent {
			return nil, estado(r)
		}
		if n <= 0 {
			return nil, errorFuente{errors.New("la fuente no dice cuánto ocupa el fichero")}
		}
		t[i] = n
		suma += n
	}
	if suma != bytes {
		return nil, errorFuente{fmt.Errorf("las partes suman %d bytes y deberían sumar %d", suma, bytes)}
	}
	return t, nil
}

// abrir pide un fichero desde un punto. Si la fuente anuncia otro tamaño, no se baja nada de ella.
func (c *cliente) abrir(ctx context.Context, u string, desde, bytes int64) (*http.Response, error) {
	r, err := c.hacer(ctx, u, fmt.Sprintf("bytes=%d-", desde))
	if err != nil {
		return nil, err
	}
	malo := func(err error) (*http.Response, error) { r.Body.Close(); return nil, err }
	switch r.StatusCode {
	case http.StatusOK, http.StatusPartialContent:
	default:
		return malo(estado(r))
	}
	if n := total(r); n >= 0 && n != bytes {
		return malo(errorFuente{fmt.Errorf("la fuente tiene un fichero de %d bytes y se esperaban %d", n, bytes)})
	}
	if r.StatusCode == http.StatusPartialContent && !strings.HasPrefix(r.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", desde)) {
		return malo(errorFuente{errors.New("la fuente no ha dado el trozo que se le pidió")})
	}
	return r, nil
}
