// Paquete vigencias: qué trabajos hace la red, con qué modelo y qué ejercicios, y desde qué turno.
//
// La vigencia 0 es la de red.json. Las demás (1, 2, 3…, sin huecos) las aprueban los puestos en el contrato Registro, con 7 DIA
// de aviso. Cada una es un fichero público fijado por su sha256. El trabajo de un turno se hace y se juzga siempre con la última
// que empieza en ese turno o antes: cambiar de modelo no toca nada de lo ya hecho.
package vigencias

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
)

const (
	// Antelacion, en DIA: una vigencia vale si se aprobó al menos este tiempo antes de su primer turno.
	Antelacion = 1

	maxTurno    = 1 << 40
	maxTrabajos = 16
	maxFactor   = 1_000_000
)

// EnUso dice si los puestos firman vigencias en la moneda definitiva: las que suman a la IA lo que ha aprendido la red, las que se lo quitan y las que la cambian por una aspirante que la ha superado. En las de
// prueba, siempre. Una aprobada no se puede borrar: solo se arregla con otra, y tarda más de dos semanas. Por eso se puso una lista de lo que había que ver antes, con la cadena de verdad, la IA grande y
// ordenadores distintos. Esto es lo que se ha visto y lo que no. Las máquinas de verdad eran todas nuestras o alquiladas por nosotros:
//
//  1. Una mejora entera: acaba una carrera, se aprueba su nota y, desde el turno que dice la vigencia, quien contesta, el árbitro y voluntarios de dos sistemas distintos siguen con lo nuevo sin que nadie toque
//     nada. VISTO el 31-12-2026 con seis RTX 3090 en cinco países, los nueve puestos en tres servidores y el ordenador de un vecino, con una copia de la cadena y días de 48 segundos: 19 minutos después de
//     aprobarla. NO VISTO: con la cadena de verdad, ni con voluntarios en Windows o Mac.
//  2. Que de verdad contestan con lo nuevo: a la misma pregunta, dos ordenadores distintos sacan las mismas cuentas con los umbrales de la ficha, y con la IA de antes no salen. VISTO el 31-12-2026, solo en una
//     máquina y con un modelo minúsculo (pruebas/aprendido_motor.py). NO VISTO entre ordenadores distintos con la IA grande.
//  3. Que nadie pierde monedas: la semana del cambio la rehacen igual «red comprobar» y pruebas/contable2.py, y se cobra también lo del último turno con la de antes. VISTO el 31-12-2026, solo en una máquina
//     y con modelos de mentira (pruebas/cambio_modelo.py). VISTO el 31-12-2026 en máquinas de verdad, en Linux y sin tarjeta: el que contesta se baja la nueva y cambia solo.
//  4. Que se puede volver atrás: otra vigencia que quita lo aprendido, con los mismos pasos. VISTO el 31-12-2026, solo en una máquina y con un modelo minúsculo (pruebas/aprendido_motor.py). NO VISTO en máquinas
//     de verdad.
//  5. Que no hace falta nada nuestro: con lo nuestro apagado, los demás puestos aprueban la nota y la mejora, y un ordenador nuevo consigue los ficheros en otra puerta. VISTO el 31-12-2026, solo en una
//     máquina (pruebas/mejora_semanal.py y pruebas/nota_sola.py). NO VISTO en máquinas de verdad.
//  6. Que las trampas no pasan. VISTO en tres servidores de verdad el 31-12-2026 con las del examen: 24 de 24 rechazadas (pruebas/trampas_examen.py). Las de una mejora amañada, solo en una máquina
//     (pruebas/mejora_semanal.py).
//  7. Que no empeora en lo demás. HECHO el 31-12-2026: el examen lleva 390 preguntas de lo que nunca se practica, comparadas siempre con el modelo tal como lo dejó quien lo hizo, y la nota es cero si baja
//     claramente. Solo se ve una bajada de unos cuatro puntos (calculado). VISTO en una máquina, con respuestas inventadas. NO VISTO con la IA grande y el examen entero.
//  8. Que no decide uno solo. NO SE CUMPLE: quien hace la mayoría del trabajo decide qué se aprende, y es quien más sale para examinar. Hoy solo enseñan ordenadores nuestros. Lo que hay es que tres puestos pueden
//     parar cada cambio en sus 7 DIA de aviso, y que a una aspirante la examinan tres y pasa delante la que más enseñaron los de siempre.
//
// Y para cambiar a otro modelo, y no solo sumarle algo: haberlo hecho entre dos modelos de verdad. VISTO el 31-12-2026, solo en una máquina, con dos modelos minúsculos que contestan ellos mismos el examen
// (pruebas/relevo.py): una aspirante superó a la de la red en 22,3 y en 28,7 puntos dos semanas seguidas, los puestos la pusieron solos, los que enseñaban a la de antes siguieron con ella y cobraron lo pendiente.
// NO VISTO ahí: que alguien cobre por enseñar a una aspirante antes de que gane.
// Entre el pequeño y el grande, VISTO en máquinas de verdad el 31-12-2026, con DIA de 102 segundos y 100 preguntas de examen.
var EnUso = true

// Trabajo es una de las cosas que hacen a la vez los ordenadores que ayudan. Cada tipo tiene sus reglas.
type Trabajo struct {
	Tipo       string `json:"tipo"`
	Campana    string `json:"campana"`    // sha256
	Manifiesto string `json:"manifiesto"` // sha256
	FactorMil  int64  `json:"factor_mil"` // pone los puntos de todos los tipos en la misma escala; 1000 = tal cual
	// Aspirante es a qué IA se enseña desde entonces, por su nombre (interno/aspirantes). Sin él, a la de red.json. Lo lleva solo el primer trabajo: la red no tiene más que una.
	Aspirante string `json:"aspirante,omitempty"`
}

// Intentos es el único tipo que hay hoy: resolver ejercicios varias veces cada uno.
const Intentos = "intentos"

// Vigencia dice qué se hace desde un turno hasta que empiece la siguiente.
type Vigencia struct {
	V        int       `json:"v"`
	Red      string    `json:"red"` // contrato Liquidador, en minúsculas
	N        int       `json:"n"`
	Desde    uint64    `json:"desde"` // su primer turno
	Trabajos []Trabajo `json:"trabajos"`
}

// Fichero son los bytes exactos que se aprueban y se publican.
func (v Vigencia) Fichero() []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // solo lleva textos y números
	}
	return b
}

var reTipo = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

// Leer entiende el fichero de una vigencia. Solo hay una forma de escribir cada una, sin espacios ni campos de más: así todos los
// programas, en el lenguaje que sea, admiten exactamente los mismos ficheros.
func Leer(b []byte) (Vigencia, error) {
	var v Vigencia
	if err := json.Unmarshal(b, &v); err != nil || !bytes.Equal(v.Fichero(), b) {
		return Vigencia{}, errors.New("la vigencia no está escrita en la forma acordada")
	}
	if v.V != 1 || !enlace.EsDir(v.Red) || v.N < 1 || v.Desde < 1 || v.Desde > maxTurno || len(v.Trabajos) < 1 || len(v.Trabajos) > maxTrabajos {
		return Vigencia{}, errors.New("a la vigencia le falta algo o lleva un número imposible")
	}
	vistas := map[string]bool{}
	for i, t := range v.Trabajos {
		if !reTipo.MatchString(t.Tipo) || !enlace.EsID(t.Campana) || !enlace.EsID(t.Manifiesto) || t.FactorMil < 1 || t.FactorMil > maxFactor ||
			t.Aspirante != "" && (i > 0 || !enlace.EsID(t.Aspirante)) {
			return Vigencia{}, fmt.Errorf("el trabajo %d de la vigencia está mal escrito", i+1)
		}
		if vistas[t.Campana] {
			return Vigencia{}, fmt.Errorf("el trabajo %d de la vigencia está repetido", i+1)
		}
		vistas[t.Campana] = true
	}
	return v, nil
}

// Aspirante es el nombre de la IA a la que se enseña con esta vigencia, si lo dice.
func (v Vigencia) Aspirante() string {
	if len(v.Trabajos) == 0 {
		return ""
	}
	return v.Trabajos[0].Aspirante
}

// Clave es el nombre con el que se aprueba en el Registro la vigencia n.
func Clave(n int) [32]byte { return cadena.Version("rv1/vigencia", n) }

// deRed es la vigencia 0.
func deRed(red perfil.Red) Vigencia {
	return Vigencia{V: 1, Red: strings.ToLower(red.Contratos.Liquidador), Trabajos: []Trabajo{
		{Tipo: Intentos, Campana: strings.ToLower(red.Campana), Manifiesto: strings.ToLower(red.Manifiesto), FactorMil: 1000, Aspirante: red.Aspirante}}}
}

// Registro es lo que hace falta leer de la cadena.
type Registro interface {
	Ahora(ctx context.Context) (int64, error)
	Aprobado(ctx context.Context, que [32]byte) (cadena.Aprobacion, error)
}

// Traer consigue un fichero público por su sha256: de las puertas de la red o, si se dice donde, de esa dirección.
type Traer func(ctx context.Context, sha, donde string) ([]byte, error)

const maxFichero = 256 << 20

// DePuertas trae de las puertas sin guardar nada. Da igual quién dé un fichero: solo vale el contenido exacto. Un programa que dure usa Bajadas, que sigue lo que se corta.
func DePuertas(h *http.Client, puertas func() []string) Traer {
	return (&Bajadas{HTTP: h, Puertas: puertas}).Traer
}

// impaciencia es lo que se espera a una puerta antes de pedírselo también a la siguiente. Es variable para probarlo sin esperar.
var impaciencia = 3 * time.Second

// DePuertasCon pide a cada puerta un fichero de hasta max bytes durante un plazo, que tiene que bastar para bajarlo entero.
func DePuertasCon(h *http.Client, puertas func() []string, max int64, plazo time.Duration, aLaVez int) Traer {
	return func(ctx context.Context, sha, donde string) ([]byte, error) {
		l := []string{donde}
		if donde == "" {
			l = EnPuertas(puertas(), sha)
		}
		return deVarios(ctx, h, l, sha, max, plazo, aLaVez, nil)
	}
}

// deVarios lo pide en esas direcciones, por orden. Si una tarda empieza también con la siguiente, y así hasta aLaVez: cualquiera puede apuntar en el Registro cientos de
// puertas que no contestan, y una detrás de otra no se acabaría nunca. grande se llama si alguna dice que ocupa más de max.
func deVarios(ctx context.Context, h *http.Client, l []string, sha string, max int64, plazo time.Duration, aLaVez int, grande func()) ([]byte, error) {
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	type dado struct {
		b   []byte
		err error
	}
	llega, van := make(chan dado), 0
	err := errors.New("no conozco ninguna puerta a la que pedírselo")
	for len(l) > 0 || van > 0 {
		var otra <-chan time.Time
		if van == 0 {
			otra = time.After(0)
		} else if len(l) > 0 && van < aLaVez {
			otra = time.After(impaciencia)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case x := <-llega:
			if x.err == nil {
				return x.b, nil
			}
			var g, antes errGrande
			if van--; !errors.As(err, &antes) || errors.As(x.err, &g) {
				err = x.err
			}
		case <-otra:
			u := l[0]
			l, van = l[1:], van+1
			go func() {
				c, fin := context.WithTimeout(ctx, plazo)
				defer fin()
				var x dado
				if x.b, x.err = pedir(c, h, u, max); x.err == nil && sobre.ID(x.b) != sha {
					x.err = errOtro
				}
				var g errGrande
				if errors.As(x.err, &g) && grande != nil {
					grande()
				}
				select {
				case llega <- x:
				case <-ctx.Done():
				}
			}()
		}
	}
	return nil, err
}

// pedir es una petición. Si lo que hay es más grande de lo que se admite no se baja.
func pedir(ctx context.Context, h *http.Client, u string, max int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	x, err := h.Do(r)
	if err != nil {
		return nil, err
	}
	defer x.Body.Close()
	if x.StatusCode >= 200 && x.StatusCode < 300 && x.ContentLength > max {
		return nil, errGrande{x.ContentLength}
	}
	b, err := io.ReadAll(io.LimitReader(x.Body, max+1))
	if err != nil {
		return nil, err
	}
	if x.StatusCode >= 200 && x.StatusCode < 300 && int64(len(b)) > max {
		return nil, errGrande{int64(len(b))}
	}
	var o []byte
	err = enlace.Interpretar(x.StatusCode, x.Header, b, &o)
	return o, err
}

var errOtro = errors.New("lo que se recibe no es ese fichero: su sha256 es otro")

// Pedir trae un fichero y comprueba que es ese.
func Pedir(ctx context.Context, traer Traer, sha, donde string) ([]byte, error) {
	b, err := traer(ctx, sha, donde)
	if err == nil && sobre.ID(b) != sha {
		err = errOtro
	}
	return b, err
}

// LaAspirante consigue una por su nombre: de las que trae el programa o, si no, de donde los demás ficheros.
func LaAspirante(ctx context.Context, traer Traer, nombre string) (aspirantes.Aspirante, error) {
	if a, dentro := aspirantes.Dentro().De(nombre); dentro {
		return a, nil
	}
	b, err := Pedir(ctx, traer, nombre, "")
	if err != nil {
		return aspirantes.Aspirante{}, fmt.Errorf("no consigo el fichero de la aspirante %.12s…: %w", nombre, err)
	}
	return aspirantes.Leer(b)
}

// Lista son las vigencias que valen, tal como estaba el Registro en un momento.
type Lista struct {
	red       perfil.Red
	valen     []Vigencia          // por orden; la primera es la de red.json
	aprobadas []cadena.Aprobacion // todas, valgan o no
	leida     int64               // hora de la cadena
}

// Cargar lee del Registro todas las aprobadas y descarta las que no valen: las que llegaron tarde, las que no empiezan después
// de la anterior y las que no son una vigencia de esta red. Eso depende solo de lo que hay en la cadena y del propio fichero,
// así que a todos los programas les sale la misma lista. Si no se consigue el fichero de alguna, no hay lista: quien la pide
// debe seguir con la que tenía.
func Cargar(ctx context.Context, red perfil.Red, reg Registro, traer Traer) (Lista, error) {
	return cargar(ctx, red, reg, traer, nil)
}

// cargar sigue desde lo que ya se sabía: lo aprobado no cambia nunca.
func cargar(ctx context.Context, red perfil.Red, reg Registro, traer Traer, antes *Lista) (Lista, error) {
	al, err := reg.Ahora(ctx) // primero la hora: así es seguro que hasta entonces no falta ninguna
	if err != nil {
		return Lista{}, err
	}
	l := Lista{red: red, valen: []Vigencia{deRed(red)}, leida: al}
	if antes != nil {
		l.valen, l.aprobadas, l.leida = antes.Valen(), antes.aprobadas, max(al, antes.leida)
	}
	for n := l.Siguiente(); ; n++ {
		a, err := reg.Aprobado(ctx, Clave(n))
		if err != nil {
			return Lista{}, err
		}
		if a.Cuando == 0 {
			return l, nil
		}
		sha := hex.EncodeToString(a.SHA256[:])
		b, err := Pedir(ctx, traer, sha, "")
		if err != nil && a.URI != "" {
			b, err = Pedir(ctx, traer, sha, a.URI)
		}
		if err != nil {
			return Lista{}, fmt.Errorf("la vigencia %d está aprobada y no consigo su fichero: %w", n, err)
		}
		l.aprobadas = append(l.aprobadas[:n-1:n-1], a)
		if v, err := Leer(b); err == nil && v.Red == l.valen[0].Red && v.N == n && v.Desde > l.Ultima().Desde && a.Cuando+Antelacion*red.Perfil.Dia <= l.Inicio(v.Desde) {
			l.valen = append(l.valen, v)
		}
	}
}

// Inicio es la hora a la que empieza un turno.
func (l Lista) Inicio(turno uint64) int64 { return sorteo.InicioTurno(turno, l.red.Perfil.RondasTurno) }

// Turno que corre en un momento.
func (l Lista) Turno(t time.Time) uint64 {
	return sorteo.TurnoDe(azar.Ronda(t.Unix()), l.red.Perfil.RondasTurno)
}

// LaDe da la vigencia con la que se hace y se juzga el trabajo de un turno. segura es falso si todavía se podría aprobar otra
// que lo cambie: antes de decidir nada que no tenga vuelta atrás hay que volver a cargar la lista.
func (l Lista) LaDe(turno uint64) (v Vigencia, segura bool) {
	for _, x := range l.valen {
		if x.Desde <= turno {
			v = x
		}
	}
	return v, l.Inicio(turno) < l.leida+Antelacion*l.red.Perfil.Dia
}

// Ultima es la que valdrá cuando hayan empezado todas.
func (l Lista) Ultima() Vigencia { return l.valen[len(l.valen)-1] }

// Antes de una hora (Unix) es la última que ya estaba aprobada entonces, haya empezado o no.
func (l Lista) Antes(unix int64) Vigencia {
	for _, v := range slices.Backward(l.valen[1:]) {
		if l.aprobadas[v.N-1].Cuando < unix {
			return v
		}
	}
	return l.valen[0]
}

// Siguiente es el número de la próxima que se puede aprobar.
func (l Lista) Siguiente() int { return len(l.aprobadas) + 1 }

// Valen son todas las que valen, por orden, desde la de red.json.
func (l Lista) Valen() []Vigencia { return append([]Vigencia(nil), l.valen...) }

// Junto da la dirección de otro fichero de la misma carpeta de internet: lo que se aprueba se publica así, cada cosa con su sha256 por nombre.
func Junto(direccion, nombre string) string {
	u, err := url.Parse(direccion)
	if err != nil {
		return ""
	}
	u.Path, u.RawPath, u.RawQuery = path.Join(path.Dir(u.Path), nombre), "", ""
	return u.String()
}
