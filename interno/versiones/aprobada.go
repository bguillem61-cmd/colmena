package versiones

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/descarga"
	"colmena/interno/puerta/enlace"
	"colmena/interno/vigencias"
)

// Clave es el nombre con el que se aprueba en el Registro la versión número n: 1, 2, 3…, sin huecos. No es el número que ve la gente,
// que está en la ficha.
func Clave(n int) [32]byte { return cadena.Version("rv1/version", n) }

// Registro es lo que hace falta leer de la cadena.
type Registro interface {
	Aprobado(ctx context.Context, que [32]byte) (cadena.Aprobacion, error)
}

// Aprobada es una versión que han aprobado los nueve puestos. N = 0: ninguna.
type Aprobada struct {
	N         int    `json:"numero"`
	Cuando    int64  `json:"cuando"` // hora de la cadena; 0 si todavía no lo está
	Sha256    string `json:"sha256"` // de su ficha
	Direccion string `json:"direccion"`
}

// Ultima es la que vale: la última a la que se llega contando desde la 1 sin saltos. desde es una que ya se sabe aprobada: lo aprobado no
// cambia nunca y así no hay que volver a leerlo todo. Si sale una menor que desde, ese punto de acceso a la cadena va atrasado.
func Ultima(ctx context.Context, r Registro, desde int) (u Aprobada, err error) {
	for n := max(desde, 1); ; n++ {
		if n > desde+1000 { // si no, una cadena que dijera a todo que sí no dejaría acabar
			return Aprobada{}, errors.New("la cadena dice que hay más de mil versiones nuevas aprobadas: no me lo creo")
		}
		a, err := r.Aprobado(ctx, Clave(n))
		if err != nil {
			return Aprobada{}, err
		}
		if a.Cuando == 0 {
			return u, nil
		}
		u = Aprobada{n, a.Cuando, hex.EncodeToString(a.SHA256[:]), a.URI}
	}
}

// Ficha la consigue de las puertas, por su sha256, o de donde la publicó quien la propuso.
func (a Aprobada) Ficha(ctx context.Context, traer vigencias.Traer) (Ficha, []byte, error) {
	b, err := vigencias.Pedir(ctx, traer, a.Sha256, "")
	if err != nil && a.Direccion != "" {
		var e error
		if b, e = vigencias.Pedir(ctx, traer, a.Sha256, a.Direccion); e == nil {
			err = nil
		} else {
			err = errors.Join(err, e)
		}
	}
	if err != nil {
		return Ficha{}, nil, fmt.Errorf("no consigo la ficha de la versión nº %d: %w", a.N, err)
	}
	f, err := Leer(b)
	return f, b, err
}

// DePuertas trae fichas: son pequeñas, así que se puede preguntar a muchas puertas a la vez.
func DePuertas(h *http.Client, puertas func() []string) vigencias.Traer {
	return vigencias.DePuertasCon(h, puertas, maxFicha, 15*time.Second, 16)
}

// conocidas son las primeras de una lista de puertas: quien la hace pone delante las de red.json, las que le han dicho y las que ya le han
// contestado otras veces, y detrás las que solo están apuntadas en el Registro.
const conocidas = 8

// Fuentes dice de dónde se puede bajar un paquete: de donde lo publicaron, de al lado de la ficha y de cualquier puerta, por su sha256.
// Las puertas van en un orden distinto cada vez, una de las conocidas y una de las demás: así se reparten el trabajo, y ni llenar el Registro
// de puertas malas tapa a las buenas ni quedarse sin las de siempre impide encontrar otras. local admite esta misma máquina: en una red de
// verdad nadie debe hacer que un ordenador visite direcciones suyas.
func Fuentes(x Fichero, ficha string, puertas []string, local bool) (l []string) {
	l = append(l, x.Fuentes...)
	if u, err := url.Parse(ficha); err == nil && u.Host != "" {
		u.Path, u.RawPath, u.RawQuery, u.Fragment = path.Join(path.Dir(u.Path), x.Nombre), "", "", ""
		l = append(l, u.String())
	}
	n := min(len(puertas), conocidas)
	una, otra := rand.Perm(n), rand.Perm(len(puertas)-n)
	for i := range max(len(una), len(otra)) {
		if i < len(una) {
			l = append(l, strings.TrimRight(puertas[una[i]], "/")+"/v1/ficheros/"+x.Sha256)
		}
		if i < len(otra) {
			l = append(l, strings.TrimRight(puertas[n+otra[i]], "/")+"/v1/ficheros/"+x.Sha256)
		}
	}
	vistas := map[string]bool{}
	r := l[:0]
	for _, s := range l {
		if vistas[s] || !local && !deInternet(s) {
			continue
		}
		vistas[s] = true
		r = append(r, s)
	}
	return r
}

// deInternet mira una dirección. Si está en varias partes, separadas por «|», cada una.
func deInternet(s string) bool {
	for _, x := range strings.Split(s, "|") {
		if u, err := url.Parse(strings.TrimSpace(x)); err != nil || enlace.ComprobarURL(u) != nil {
			return false
		}
	}
	return true
}

// Vivas pregunta a las fuentes cuáles dan ahora mismo ese paquete, con su tamaño justo, y para en cuanto hay alguna: devuelve esas y, detrás, las
// que no ha llegado a preguntar. Mientras conteste el sitio donde se publicó no se molesta a las puertas; si no, se pregunta a muchas a la vez,
// porque cualquiera puede apuntar en el Registro cientos que no contestan. Si no vale ninguna, err es lo que ha dicho la última.
func Vivas(ctx context.Context, h *http.Client, x Fichero, fuentes []string) (l []string, err error) {
	var quiza []string // piden un pase, que sabe conseguir quien baja
	resto := fuentes
	for tanda := 2; len(resto) > 0 && len(l) == 0; tanda = 16 {
		n := min(len(resto), tanda)
		fallos := make([]error, n)
		var g sync.WaitGroup
		for i, u := range resto[:n] {
			g.Go(func() {
				t, e := tamano(ctx, h, u)
				if e == nil && t != x.Bytes {
					e = fmt.Errorf("%s tiene uno de %d bytes y debería ser de %d", u, t, x.Bytes)
				}
				fallos[i] = e
			})
		}
		g.Wait()
		for i, u := range resto[:n] {
			switch {
			case fallos[i] == nil:
				l = append(l, u)
			case errors.Is(fallos[i], errPase):
				quiza = append(quiza, u)
			default:
				err = fallos[i]
			}
		}
		resto = resto[n:]
	}
	if l = slices.Concat(l, quiza, resto); len(l) == 0 {
		return nil, err
	}
	return l, nil
}

// Bajar consigue un paquete y lo deja en dir con ese nombre. Solo vale el contenido exacto de su sha256: da igual quién lo dé. Las fuentes las
// pone cualquiera, así que, salvo en la red de pruebas (local), no visita direcciones internas: ni al empezar, ni tras una redirección.
func (x Fichero) Bajar(ctx context.Context, dir, nombre, ficha string, puertas []string, local bool) (string, error) {
	return x.bajar(ctx, enlace.NuevoHTTP(local), dir, nombre, ficha, puertas, local)
}

func (x Fichero) bajar(ctx context.Context, h *http.Client, dir, nombre, ficha string, puertas []string, local bool) (string, error) {
	if ruta, err := filepath.Abs(filepath.Join(dir, nombre)); err == nil && descarga.Comprobar(ctx, ruta, x.Sha256, x.Bytes) == nil {
		return ruta, nil
	}
	err := errors.New("no conozco ninguno")
	for vez := range 2 { // puede haber sido un corte de un momento
		if vez > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(otraVez):
			}
		}
		var l []string
		if l, err = Vivas(ctx, h, x, Fuentes(x, ficha, puertas, local)); len(l) > 0 {
			return descarga.FicheroDe(ctx, h, dir, nombre, x.Sha256, x.Bytes, l, nil)
		}
	}
	return "", fmt.Errorf("no se ha podido bajar %s: no lo da ningún sitio de los que conozco. El último: %w", x.Nombre, err)
}

// otraVez es lo que se espera antes de volver a preguntar a todos. Es variable para probarlo sin esperar.
var otraVez = 3 * time.Second

// principios de cada clase de paquete.
var principios = map[string]string{"exe": "MZ", "zip": "PK\x03\x04", "deb": "!<arch>\n", "gz": "\x1f\x8b"}

// parece mira que un paquete ya bajado sea de lo que dice su nombre, y no, por ejemplo, un fichero de la propia red.
func (x Fichero) parece(ruta string) error {
	p := principios[strings.TrimPrefix(path.Ext(x.Nombre), ".")]
	f, err := os.Open(ruta)
	if err != nil {
		return err
	}
	defer f.Close()
	b := make([]byte, len(p))
	if _, err := io.ReadFull(f, b); err != nil || string(b) != p {
		return fmt.Errorf("no es un %s: nadie podría abrirlo", path.Ext(x.Nombre))
	}
	return nil
}

// Hay mira que cualquiera pueda conseguir un paquete, y que sea el de la ficha.
type Hay func(ctx context.Context, x Fichero, ficha string) error

// EnInternet baja el paquete entero y lo comprueba. Con mirar que alguien tenga uno de ese tamaño no basta: si se vuelve a subir otra
// construcción igual de larga, se aprobaría una versión que nadie puede instalar. No deja nada en el disco.
func EnInternet(puertas func() []string, local bool) Hay { return BajandoEn("", puertas, local) }

// BajandoEn es como EnInternet, y mientras tanto lo guarda en esa carpeta.
func BajandoEn(dir string, puertas func() []string, local bool) Hay {
	return func(ctx context.Context, x Fichero, ficha string) error {
		d, err := os.MkdirTemp(dir, "comprobar-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(d)
		ruta, err := x.Bajar(ctx, d, x.Nombre, ficha, puertas(), local)
		if err == nil {
			err = x.parece(ruta)
		}
		return err
	}
}

var errPase = errors.New("pide un pase")

// ErrSeActualiza es la causa con la que se cierra el programa cuando enseguida se abre la versión nueva. Para quien no la distinga es un cierre como otro.
var ErrSeActualiza = fmt.Errorf("el programa se cierra para abrir la versión nueva: %w", context.Canceled)

// tamano de lo que da una fuente. Si está en varias partes, separadas por «|», el de todas juntas.
func tamano(ctx context.Context, h *http.Client, fuente string) (total int64, err error) {
	ctx, fin := context.WithTimeout(ctx, 8*time.Second)
	defer fin()
	for _, u := range strings.Split(fuente, "|") {
		n, err := tamanoDe(ctx, h, strings.TrimSpace(u))
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

func tamanoDe(ctx context.Context, h *http.Client, u string) (int64, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	r.Header.Set("Range", "bytes=0-0")
	resp, err := h.Do(r)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return resp.ContentLength, nil
	case http.StatusPartialContent:
		_, t, _ := strings.Cut(resp.Header.Get("Content-Range"), "/")
		return strconv.ParseInt(t, 10, 64)
	case http.StatusUnauthorized:
		return 0, errPase
	}
	return 0, fmt.Errorf("%s contesta %s", u, resp.Status)
}

// ErrSinAnterior: no se puede saber si la nueva va después de la que ya está aprobada.
var ErrSinAnterior = errors.New("no encuentro la ficha de la última versión aprobada y no puedo comprobar que esta no vuelva a una más vieja")

// primerNumero es lo más alto que puede empezar la cuenta: 99.0.0. Después, el primer número sube de uno en uno. No cabe ninguna mayor que la
// 99999.99999.99999, y quien la aprobara de golpe cerraría este camino para siempre.
const primerNumero = 99

// sigue mira que una versión pueda ir después de otra. antes es nil si no hay otra, o no se sabe cuál.
func (f Ficha) sigue(antes *Ficha) error {
	tope, otros := primerNumero, []Fichero(nil)
	if antes != nil {
		if !MasAlta(f.Version, antes.Version) {
			return fmt.Errorf("es la versión %s y ya está aprobada la %s: la nueva tiene que llevar un número más alto", f.Version, antes.Version)
		}
		tope, otros = primero(antes.Version)+1, antes.Ficheros
	}
	if primero(f.Version) > tope {
		return fmt.Errorf("es la versión %s y como mucho puede ser una %d: con un salto así se acabarían los números y no se podría aprobar ninguna más", f.Version, tope)
	}
	if faltan := f.Faltan(otros); f.Minima != "" && len(faltan) > 0 {
		return fmt.Errorf("pide la %s como mínima y no trae paquete para %s: quien lo tenga dejaría de trabajar sin poder actualizarse", f.Minima, strings.Join(faltan, " ni para "))
	}
	return nil
}

func primero(version string) int {
	n, _ := strconv.Atoi(reVersion.FindStringSubmatch(version)[1])
	return n
}

// Examen es lo que mira cada puesto, por su cuenta, antes de firmar la aprobación de una versión. Que el programa haga lo que dice su código
// no se puede mirar aquí: para eso está construirlo y comparar las huellas (red silla accion firmar --construida).
type Examen struct {
	Registro Registro
	Traer    vigencias.Traer
	Hay      Hay // nil = no se miran los paquetes
	// SinAnterior la firma aunque no se encuentre la ficha de la última aprobada. Lo pide una persona: si se ha perdido en todas partes, de
	// otro modo nadie podría aprobar nunca otra.
	SinAnterior bool
}

// Revisar es el examen de siempre.
func Revisar(ctx context.Context, r Registro, traer vigencias.Traer, hay Hay, a Aprobada) (Ficha, error) {
	return Examen{Registro: r, Traer: traer, Hay: hay}.Revisar(ctx, a)
}

func (e Examen) Revisar(ctx context.Context, a Aprobada) (Ficha, error) {
	u, err := Ultima(ctx, e.Registro, 0)
	switch {
	case err != nil:
		return Ficha{}, err
	case a.N <= u.N:
		return Ficha{}, fmt.Errorf("la versión nº %d ya está aprobada: la siguiente es la %d", a.N, u.N+1)
	case a.N > u.N+1:
		return Ficha{}, fmt.Errorf("antes de la versión nº %d hay que aprobar la %d", a.N, u.N+1)
	}
	b, err := vigencias.Pedir(ctx, e.Traer, a.Sha256, a.Direccion)
	if err != nil {
		return Ficha{}, fmt.Errorf("la ficha de la versión no se puede bajar de su dirección: %w", err)
	}
	f, err := Leer(b)
	if err != nil {
		return Ficha{}, err
	}
	if _, hay := f.Para(Codigo, Codigo); !hay || len(f.Ficheros) < 2 {
		return f, errors.New("la ficha de la versión tiene que traer algún paquete y el código con el que se ha hecho: sin él nadie podría comprobarla ni hacer la siguiente")
	}
	var antes *Ficha
	if u.N > 0 {
		if x, _, err := u.Ficha(ctx, e.Traer); err == nil {
			antes = &x
		} else if !e.SinAnterior {
			return f, fmt.Errorf("%w (%w)", ErrSinAnterior, err)
		}
	}
	if err := f.sigue(antes); err != nil {
		return f, err
	}
	if e.Hay != nil {
		for _, x := range f.Ficheros {
			if err := e.Hay(ctx, x, a.Direccion); err != nil {
				return f, fmt.Errorf("no puedo dar por bueno el paquete %s: %w", x.Nombre, err)
			}
		}
	}
	return f, nil
}
