package acciones

import (
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// DiasParaFirmar es lo más que puede quedarle a una acción, en DIA, para que un puesto la firme. Unas firmas que valieran meses
// se podrían guardar para el peor momento.
const DiasParaFirmar = 14

// diasMadurez son los DIA que pasan desde que acaba una semana hasta que se pueden cerrar sus cuentas, como en el paquete libro y en el contrato.
const diasMadurez = 30

// diasDeSobra son los DIA que puede esperar, además de los obligados, una mejora que no ha pedido nadie.
const diasDeSobra = 3

// Cadena es lo que un puesto necesita leer de los contratos. La cumple *cadena.Cliente.
type Cadena interface {
	vigencias.Registro
	Asientos(ctx context.Context) ([9]cadena.Asiento, error)
	Moneda(ctx context.Context) (cadena.Moneda, error)
	Acciones(ctx context.Context, desde int) ([]cadena.Anuncio, error)
	ResumenAccion(ctx context.Context, a cadena.Accion) ([32]byte, error)
	SePuedeAnunciar(ctx context.Context, a cadena.Accion) error
	ProbarAccion(ctx context.Context, a cadena.Accion) error
}

// Config de la mesa de un puesto.
type Config struct {
	Red    perfil.Red
	Clave  *ecdsa.PrivateKey
	Dir    string // carpeta donde guarda lo que ha firmado; solo de este puesto
	Cadena Cadena
	Traer  vigencias.Traer // de las puertas: lo que un puesto comprueba es que lo puede bajar cualquiera
	Hay    versiones.Hay   // que se pueda bajar un paquete de una versión del programa y sea el que dice; nil = no se mira
	// Nota vuelve a hacer la cuenta de una nota, desde las preguntas y las respuestas publicadas. nil = este programa no puede, y entonces no la firma.
	Nota func(ctx context.Context, n notas.Nota) error
	// SinAnterior firma una versión aunque no se pueda comprobar que va después de la última aprobada. Lo pide una persona.
	SinAnterior bool
	// DeLaSemana da la nota aprobada de una semana, o nil. nil = se pregunta cada vez a la cadena.
	DeLaSemana func(ctx context.Context, semana uint32) (*notas.Aprobada, error)
	// DeAspirantes da las aprobadas de las aspirantes en una semana, por orden de su nombre. nil = se buscan cada vez en la cadena.
	DeAspirantes func(ctx context.Context, semana uint32) ([]notas.Aprobada, error)
	// Mejora consigue lo aprendido que nombra una ficha y mira que el fichero del motor sea, byte a byte, el que sale de ahí. Da su huella. nil = se baja cada vez.
	Mejora func(ctx context.Context, nuevo, antes tipos.Manifiesto) (huella string, err error)
	// Paso dice qué había aprendido una carrera al cerrar un paso. nil = no se mira.
	Paso func(ctx context.Context, carrera, apunte string) (carreras.Visto, error)
	// Solo: no lo ha permitido ninguna persona. Entonces de una mejora se exige todo: también que este puesto tenga comprobados los registros de su carrera y que no
	// cambie nada más.
	Solo bool
	// Anunciada es cuándo se anunció lo que se mira, si ya lo está. Entonces se juzga con las notas que había a esa hora: mientras corre el aviso siempre se aprueba alguna más. 0 = todavía no se ha anunciado.
	Anunciada int64
	// Paradas son las vigencias que ya vetaron tres puestos. Lo que sumaban al modelo no se vuelve a firmar con Solo, ni lo que se aprendió partiendo de ello: si alguien lo paró, que lo
	// permita alguien.
	Paradas []Vigencia
	// Suma dice qué le sumaba al modelo una vigencia: el sha256 del fichero y la huella de sus números, que es la misma aunque el fichero sea otro. Vacíos si nada. Lo recuerda: quien la publicó
	// puede quitar los ficheros. nil = se baja cada vez.
	Suma func(ctx context.Context, v Vigencia) (sabe, huella string, err error)
	// HuellaDe algo aprendido, por su sha256. nil = se baja cada vez.
	HuellaDe func(ctx context.Context, sabe string) (string, error)
	// Atras recorre las huellas por las que pasó lo que había aprendido una carrera en un apunte, de la última a la primera y también las de las carreras a las que sigue, hasta que f diga que
	// basta. nil = solo se mira de qué fichero partió esa.
	Atras func(ctx context.Context, carrera, apunte string, f func(huella string) (sigue bool)) error
	// NotaSola mira, además, si la nota que nadie ha permitido es la que le toca a esa semana según la regla: qué se examina, quién podía hacerlo y que no falte ningún examen que se conociera aquí.
	// ahora es cuando se propone; con ya, está anunciada desde entonces. nil = este programa no lo sabe, y no firma ninguna.
	NotaSola func(ctx context.Context, n notas.Nota, a Accion, ahora int64, ya bool) error
	// NoPuede dice por qué este puesto no va a poder comprobar una nota: no le caben los registros de su carrera. Entonces ni la firma ni la para: lo deciden los que sí pueden. nil = siempre puede.
	NoPuede func(n notas.Nota) error
	// Basta dice por qué la nota que sacó una semana la IA de la red no basta para que cambie sola lo que usa (ErrPocaGente), o nil. Se mira solo con Solo. nil = basta siempre.
	Basta func(ctx context.Context, semana uint32) error
	// NoFirma se llama cuando este puesto no puede firmar algo que tiene permitido, y otra vez si cambia el motivo. que lo describe para una persona. Puede faltar.
	NoFirma func(id, que string, porque error)
	// AunqueNoCumpla: la persona que lleva el puesto sabe que esa mejora no cumple lo que se les pide, y la quiere igual. Lo demás se comprueba.
	AunqueNoCumpla bool
}

// Apunte es lo que un puesto guarda y enseña de una acción.
type Apunte struct {
	ID     string  `json:"id"` // el del Fondo, en hexadecimal con 0x
	Accion *Accion `json:"accion,omitempty"`
	Firma  string  `json:"firma,omitempty"`
	Veto   string  `json:"veto,omitempty"`
	PorQue string  `json:"por_que,omitempty"` // por qué no la firma
}

// Respuesta de GET /v1/acciones de un puesto.
type Respuesta struct {
	Acciones []Apunte `json:"acciones"`
}

// Decisiones es lo que una orden firmada permite a los puestos de un servidor.
type Decisiones struct {
	Permitidas []json.RawMessage `json:"permitidas,omitempty"` // ficheros de acciones que pueden firmar
	Vetar      []string          `json:"vetar,omitempty"`      // identificadores de las que deben vetar
	// AunqueNoCumpla son las mejoras del modelo que permite sabiendo que no cumplen lo que se les pide (RevisarMejora): su identificador o el sha256 de su vigencia.
	AunqueNoCumpla []string `json:"aunque_no_cumpla,omitempty"`
	// Solas son las mejoras que nadie ha permitido y que los puestos firman si lo cumplen todo. No van en la orden: las busca el servidor, si tiene puesto ese ajuste.
	MejorasSolas bool     `json:"-"`
	NotasSolas   bool     `json:"-"` // y las notas de cada semana
	Solas        []Accion `json:"-"`
}

func esta(l []string, id string) bool {
	return slices.ContainsFunc(l, func(s string) bool { return strings.EqualFold(s, id) })
}

func (d Decisiones) veta(id string) bool { return esta(d.Vetar, id) }

// Mesa lleva las decisiones de un puesto: comprueba cada acción por su cuenta, la firma, guarda lo firmado y lo enseña.
type Mesa struct {
	c    Config
	yo   common.Address
	liq  common.Address
	obra sync.Mutex // una firma cada vez

	mu         sync.Mutex
	apuntes    map[string]*Apunte // lo firmado y lo vetado, que está en el disco, y por qué no se firma lo demás
	reintent   map[string]intento
	terminadas []cadena.Anuncio // las primeras de la cadena, hasta la que sigue en pie: ya no cambian
	vistas     map[string]int64 // desconocidas, y cuándo aparecieron aquí, en hora de la cadena
	cumplen    map[string]bool  // anunciadas sin que las conociera nadie de aquí, y que resultan ser mejoras que lo cumplen todo
}

type intento struct {
	otra   time.Time
	espera time.Duration
}

// NuevaMesa lee lo que ese puesto ya había firmado.
func NuevaMesa(c Config) (*Mesa, error) {
	m := &Mesa{c: c, yo: crypto.PubkeyToAddress(c.Clave.PublicKey), liq: common.HexToAddress(c.Red.Contratos.Liquidador),
		apuntes: map[string]*Apunte{}, reintent: map[string]intento{}, vistas: map[string]int64{}, cumplen: map[string]bool{}}
	return m, m.Recordar()
}

// Recordar vuelve a leer del disco lo firmado: otro programa de la misma persona puede haber añadido algo.
func (m *Mesa) Recordar() error {
	l, err := LeerCarpeta(m.c.Dir)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range l {
		m.apuntes[a.ID] = &a
	}
	return nil
}

// LeerCarpeta da lo que hay firmado en la de un puesto. Si algo está dañado, no se puede saber qué firmó: es un fallo.
func LeerCarpeta(dir string) ([]Apunte, error) {
	l, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r []Apunte
	for _, x := range l {
		id, es := strings.CutSuffix(x.Name(), ".json")
		if !es || strings.HasPrefix(id, ".") {
			continue
		}
		var a Apunte
		b, err := os.ReadFile(filepath.Join(dir, x.Name()))
		if err != nil {
			return nil, err
		}
		if json.Unmarshal(b, &a) != nil || a.ID != id {
			return nil, fmt.Errorf("%s está dañado. Ahí está lo que ha firmado un puesto: sin saberlo no debe firmar nada más", filepath.Join(dir, x.Name()))
		}
		r = append(r, a)
	}
	return r, nil
}

// guardar deja lo firmado en el disco antes de que nadie lo vea.
func (m *Mesa) guardar(a Apunte) error {
	b, err := json.MarshalIndent(a, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.c.Dir, 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(m.c.Dir, ".firma-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if err = errors.Join(err, t.Sync(), t.Close()); err != nil {
		return err
	}
	if err := os.Rename(t.Name(), filepath.Join(m.c.Dir, a.ID+".json")); err != nil {
		return err
	}
	m.mu.Lock()
	m.apuntes[a.ID] = &a
	m.mu.Unlock()
	return nil
}

// Texto es como se escribe el identificador de una acción.
func Texto(id [32]byte) string { return "0x" + hex.EncodeToString(id[:]) }

func (m *Mesa) apunte(id string) Apunte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a := m.apuntes[id]; a != nil {
		return *a
	}
	return Apunte{ID: id}
}

// Apuntes es lo que enseña este puesto, siempre en el mismo orden.
func (m *Mesa) Apuntes() []Apunte {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := make([]Apunte, 0, len(m.apuntes))
	for _, a := range m.apuntes {
		l = append(l, *a)
	}
	slices.SortFunc(l, func(a, b Apunte) int { return strings.Compare(a.ID, b.ID) })
	return l
}

// ServeHTTP contesta GET /v1/acciones. Todo lo que enseña un puesto es público.
func (m *Mesa) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	json.NewEncoder(w).Encode(Respuesta{m.Apuntes()})
}

// Firmar comprueba una acción sin fiarse de quien la trae y, si está bien, la firma. Repetirlo da la misma firma.
func (m *Mesa) Firmar(ctx context.Context, a Accion) (string, error) { return m.firmar(ctx, m.c, a) }

func (m *Mesa) firmar(ctx context.Context, con Config, a Accion) (string, error) {
	m.obra.Lock()
	defer m.obra.Unlock()
	c, id, err := a.ParaElContrato(m.c.Red)
	if err != nil {
		return "", err
	}
	x := m.apunte(Texto(id))
	switch {
	case x.Veto != "":
		return "", errors.New("este puesto ya la ha vetado")
	case x.Firma != "":
		return x.Firma, nil
	}
	if err := m.puedeFirmar(ctx, con, a, c, id); err != nil {
		return "", err
	}
	r, err := m.c.Cadena.ResumenAccion(ctx, c)
	if err != nil {
		return "", err
	}
	f, err := cadena.FirmarResumen(m.c.Clave, r)
	if err != nil {
		return "", err
	}
	x.Accion, x.Firma, x.PorQue = &a, "0x"+hex.EncodeToString(f), ""
	return x.Firma, m.guardar(x)
}

// anunciadas lee lo que hay en la cadena y qué hora es allí. Lo que ha terminado no cambia: solo se vuelve a leer desde la primera
// que sigue en pie.
func (m *Mesa) anunciadas(ctx context.Context) (l []cadena.Anuncio, ahora int64, err error) {
	if ahora, err = m.c.Cadena.Ahora(ctx); err != nil {
		return nil, 0, err
	}
	m.mu.Lock()
	l = m.terminadas
	m.mu.Unlock()
	n := len(l)
	nuevas, err := m.c.Cadena.Acciones(ctx, n)
	if err != nil {
		return nil, 0, err
	}
	l = append(slices.Clip(l), nuevas...)
	for n < len(l) && !l[n].EnPie(ahora, m.c.Red.Perfil.Dia) {
		n++
	}
	m.mu.Lock()
	m.terminadas = l[:n]
	m.mu.Unlock()
	return l, ahora, nil
}

// HayAnunciada dice si en la cadena hay una acción de esa clase que se vaya a hacer, o que se pueda hacer ya.
func (m *Mesa) HayAnunciada(ctx context.Context, es func(cadena.Accion) bool) (bool, error) {
	l, ahora, err := m.anunciadas(ctx)
	return slices.ContainsFunc(l, func(x cadena.Anuncio) bool { return x.EnPie(ahora, m.c.Red.Perfil.Dia) && es(x.Accion) }), err
}

// puedeFirmar mira lo que solo sabe este puesto (si lo es, y qué ha firmado antes) y lo que sabe cualquiera.
func (m *Mesa) puedeFirmar(ctx context.Context, con Config, a Accion, c cadena.Accion, id [32]byte) error {
	if err := m.ocupa(ctx); err != nil {
		return err
	}
	l, ahora, err := m.anunciadas(ctx)
	if err != nil {
		return err
	}
	como := map[string]string{}
	for _, x := range l {
		como[Texto(x.ID)] = x.Estado(ahora, m.c.Red.Perfil.Dia)
		if x.EnPie(ahora, m.c.Red.Perfil.Dia) && mismoTema(x.Accion, c) && x.ID != id {
			return fmt.Errorf("ya hay anunciada otra decisión sobre lo mismo (%s) y se pisarían: antes hay que vetarla o esperar a que termine", Texto(x.ID))
		}
	}
	// Nunca dos cosas contrarias: lo que firmó antes puede anunciarlo cualquiera mientras no caduque.
	for _, x := range m.Apuntes() {
		if x.Firma == "" || x.Accion == nil || x.ID == Texto(id) {
			continue
		}
		y, _, err := x.Accion.ParaElContrato(m.c.Red)
		if err != nil || !mismoTema(y, c) {
			continue
		}
		if como[x.ID] == "" && ahora <= y.Caduca {
			return fmt.Errorf("este puesto ya ha firmado otra decisión sobre lo mismo (%s) y todavía se puede anunciar, hasta el %s", x.ID, Fecha(y.Caduca))
		}
		if a.Pago != nil && como[x.ID] == cadena.AccionHecha && strings.EqualFold(x.Accion.Motivo, a.Motivo) {
			return fmt.Errorf("ese pago ya se hizo por el mismo motivo (%s)", x.ID)
		}
	}
	return revisar(ctx, con, a)
}

// ocupa dice si la cuenta de esta mesa ocupa ahora uno de los nueve puestos: si no, su firma no vale.
func (m *Mesa) ocupa(ctx context.Context) error {
	l, err := m.c.Cadena.Asientos(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(l[:], func(s cadena.Asiento) bool { return s.Quien == m.yo }) {
		return fmt.Errorf("la cuenta %s no ocupa ninguno de los nueve puestos: su firma no vale", sobre.Dir(m.yo))
	}
	return nil
}

// Revisar mira si una acción se podría anunciar ahora y si iría bien. Es lo mismo para todos los puestos. Sin traer no se miran los
// ficheros de una vigencia.
func Revisar(ctx context.Context, red perfil.Red, k Cadena, traer vigencias.Traer, hay versiones.Hay, a Accion) error {
	return revisar(ctx, Config{Red: red, Cadena: k, Traer: traer, Hay: hay}, a)
}

// RevisarCon es lo mismo con todo lo que puede tener a mano un puesto. No hace falta clave.
func RevisarCon(ctx context.Context, c Config, a Accion) error { return revisar(ctx, c, a) }

func revisar(ctx context.Context, con Config, a Accion) error {
	red, k, traer := con.Red, con.Cadena, con.Traer
	c, _, err := a.ParaElContrato(red)
	if err != nil {
		return err
	}
	ahora, err := k.Ahora(ctx)
	if err != nil {
		return err
	}
	if con.Solo && a.TrasVeto {
		return errors.New("confirmar algo que ya se vetó lo tiene que permitir una persona")
	}
	if c.Caduca > ahora+DiasParaFirmar*red.Perfil.Dia {
		return fmt.Errorf("caduca demasiado tarde: una firma no debe valer más de %s", Dias(red.Perfil, DiasParaFirmar))
	}
	if err := k.SePuedeAnunciar(ctx, c); err != nil {
		return err
	}
	switch {
	case a.Vigencia != nil:
		return revisarVigencia(ctx, con, *a.Vigencia, c.Caduca)
	case a.Version != nil:
		_, err := versiones.Examen{Registro: k, Traer: traer, Hay: con.Hay, SinAnterior: con.SinAnterior}.Revisar(ctx, a.Version.Aprobada())
		return err
	case a.Pago != nil:
		return revisarPago(ctx, red, k, a, c, ahora)
	case a.Nota != nil:
		return revisarNota(ctx, con, a, c.Caduca, ahora)
	}
	err = k.ProbarAccion(ctx, c)
	if r, si := cadena.EsRechazo(err); si && r.Nombre == "DemasiadoPronto" {
		return nil // entre dos cambios deben pasar 7 DIA, y el aviso de este ya dura eso
	}
	return err
}

func revisarVigencia(ctx context.Context, con Config, a Vigencia, caduca int64) error {
	traer := con.Traer
	l, err := vigencias.Cargar(ctx, con.Red, con.Cadena, traer)
	if err != nil {
		return err
	}
	// La dirección se queda para siempre en la cadena: si algún día no hay puertas, será el único sitio donde buscarlo.
	b, err := vigencias.Pedir(ctx, traer, a.Sha256, a.Direccion)
	if err != nil {
		return fmt.Errorf("el fichero de la vigencia no se puede bajar de su dirección: %w", err)
	}
	if _, err := vigencias.Pedir(ctx, traer, a.Sha256, ""); err != nil {
		return fmt.Errorf("el fichero de la vigencia no se puede bajar de las puertas: %w", err)
	}
	v, err := vigencias.Leer(b)
	if err != nil {
		return err
	}
	if v.N != a.Numero {
		return fmt.Errorf("el fichero es de la vigencia %d y la acción aprueba la %d", v.N, a.Numero)
	}
	x, err := l.Revisar(ctx, v, caduca, traer)
	if err != nil {
		return err
	}
	if con.AunqueNoCumpla {
		return nil
	}
	// Con la fecha lejos no se podría cambiar nada hasta entonces.
	tope := l.TurnoDesde(l.Inicio(l.PrimerTurno(caduca)) + diasDeSobra*con.Red.Perfil.Dia)
	if l.IA(v) != l.IA(l.Ultima()) { // a otra IA solo se pasa al empezar una semana
		tope = l.PrimeroDeSemana(l.PrimerTurno(caduca))
	}
	if con.Solo && v.Desde > tope {
		return fmt.Errorf("sin que lo pida nadie, tiene que empezar en cuanto se pueda: como muy tarde, en el turno %d", tope)
	}
	return RevisarMejora(ctx, con, l, v, x[0].Manifiesto) // todos los trabajos de una vigencia usan el mismo modelo
}

// revisarNota mira que la nota sea de una semana que ya ha acabado, que llegue a tiempo de contar y que la cuenta salga igual al repetirla.
func revisarNota(ctx context.Context, con Config, entera Accion, caduca, ahora int64) error {
	red, a := con.Red, *entera.Nota
	fin := red.Contratos.Genesis + (int64(a.Semana)+1)*red.Perfil.Epoca()
	madura := fin + diasMadurez*red.Perfil.Dia
	switch {
	case red.Perfil.Ensenar.Parte == 0:
		return errors.New("en esta red no se paga por enseñar: no hay notas que aprobar")
	case ahora < fin:
		return fmt.Errorf("la semana %d no ha acabado: su nota se aprueba después, desde el %s", a.Semana, Fecha(fin))
	case caduca+(cadena.DiasAviso+1)*red.Perfil.Dia > madura:
		return fmt.Errorf("llega tarde: para contar tiene que estar aprobada antes del %s, y desde que se anuncia pasan %s", Fecha(madura), Dias(red.Perfil, cadena.DiasAviso))
	}
	if x, err := con.Cadena.Aprobado(ctx, notas.ClaveDe(a.Aspirante(), a.Semana)); err != nil {
		return err
	} else if x.Cuando != 0 {
		return fmt.Errorf("la semana %d ya tiene nota, y solo puede haber una", a.Semana)
	}
	n, err := repetirla(ctx, con, a)
	if err != nil || !con.Solo {
		return err
	}
	if con.NotaSola == nil {
		return errors.New("este programa no sabe si es la nota que le toca a esa semana: la tiene que permitir una persona")
	}
	return con.NotaSola(ctx, n, entera, ahora, false)
}

// repetirla baja la nota y vuelve a hacer su cuenta.
func repetirla(ctx context.Context, con Config, a Nota) (n notas.Nota, err error) {
	// La dirección se queda para siempre en la cadena. Y los puestos la pedirán a las puertas al cerrar las cuentas.
	b, err := vigencias.Pedir(ctx, con.Traer, a.Sha256, a.Direccion)
	if err != nil {
		return n, AunNo(fmt.Errorf("la nota no se puede bajar de su dirección: %w", err))
	}
	n, err = notas.Leer(b)
	switch {
	case err != nil:
		return n, err
	case n.Red != strings.ToLower(con.Red.Contratos.Liquidador) || n.Semana != a.Semana:
		return n, errors.New("esa nota es de otra red o de otra semana")
	case n.Aspirante != a.Aspirante():
		return n, errors.New("esa nota es de otra IA: su dirección tiene que decir de qué aspirante es")
	case con.Nota == nil:
		return n, errors.New("este programa no puede repetir la cuenta de una nota: para eso hace falta el de un servidor con puestos")
	}
	if err := con.Nota(ctx, n); errors.Is(err, carreras.ErrNota) {
		return n, fmt.Errorf("la nota no sale al repetir la cuenta: %w", err)
	} else if err != nil {
		return n, AunNo(fmt.Errorf("no consigo repetir la cuenta de la nota: %w", err))
	}
	return n, nil
}

// ErrAunNo: a este puesto le falta algo para comprobar una nota. No quiere decir que la nota esté mal.
var ErrAunNo = errors.New("este puesto todavía no puede comprobarla")

type aunNo struct{ error }

func (aunNo) Is(e error) bool { return e == ErrAunNo }
func (a aunNo) Unwrap() error { return a.error }

// AunNo marca un error de esos.
func AunNo(err error) error { return aunNo{err} }

// NotaDeAccion dice de qué semana y de cuál es la nota que aprobaría una acción del Fondo, entre las que se pueden aprobar ahora.
func NotaDeAccion(red perfil.Red, a cadena.Accion, ahora int64) (n Nota, es bool) {
	d, semana, es := mejoras.NotaDeAccion(red, a, ahora)
	return Nota{semana, d.Sha256, d.Direccion}, es
}

func revisarPago(ctx context.Context, red perfil.Red, k Cadena, a Accion, c cadena.Accion, ahora int64) error {
	x, err := k.Moneda(ctx)
	switch {
	case err != nil:
		return err
	case x.Fin != 0:
		return cadena.ErrEnsayoSinEnvios
	case x.Fondo.Cmp(a.Pago.cantidad()) < 0:
		return fmt.Errorf("en el fondo común solo hay %s monedas", cadena.Unidades(x.Fondo, 4))
	case !x.Abierta && x.Apertura > ahora+(cadena.DiasAviso+cadena.DiasHacerla)*red.Perfil.Dia:
		return fmt.Errorf("la moneda seguirá cerrada hasta el %s y el pago dejaría de valer antes", Fecha(x.Apertura))
	case !x.Abierta:
		return nil // se podrá hacer en cuanto se abra
	}
	return k.ProbarAccion(ctx, c)
}

// Vetar firma el veto de una acción anunciada.
func (m *Mesa) Vetar(ctx context.Context, id [32]byte) (string, error) {
	m.obra.Lock()
	defer m.obra.Unlock()
	x := m.apunte(Texto(id))
	if x.Veto != "" {
		return x.Veto, nil
	}
	if err := m.ocupa(ctx); err != nil {
		return "", err
	}
	l, ahora, err := m.anunciadas(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(l, func(a cadena.Anuncio) bool { return a.ID == id })
	switch {
	case i < 0:
		return "", errors.New("esa acción no está anunciada")
	case !l[i].EnPie(ahora, m.c.Red.Perfil.Dia):
		return "", fmt.Errorf("esa acción ya no se puede parar: está %s", l[i].Estado(ahora, m.c.Red.Perfil.Dia))
	case l[i].Firme:
		return "", errors.New("esa acción lleva 8 firmas después de un veto: ya no se puede parar")
	}
	f, err := cadena.FirmarResumen(m.c.Clave, cadena.ResumenDeVeto(m.c.Red.CadenaID, m.liq, id))
	if err != nil {
		return "", err
	}
	x.Veto, x.PorQue = "0x"+hex.EncodeToString(f), ""
	return x.Veto, m.guardar(x)
}

// Repaso es lo que sale de una vuelta.
type Repaso struct {
	Avisos  []string        // lo que tiene que saber su dueño
	Vetadas [][32]byte      // las que ha vetado este puesto y siguen en pie: faltan los vetos de otros
	Listas  []cadena.Accion // las que conoce este puesto y ya se pueden hacer
}

// Vuelta firma lo que permite su dueño, veta lo que manda y mira lo que hay anunciado. Con vetar, veta también lo que siga sin
// conocer pasado un DIA.
func (m *Mesa) Vuelta(ctx context.Context, d Decisiones, vetar bool) (r Repaso, err error) {
	if err := m.Recordar(); err != nil {
		return r, err
	}
	anunciadas, ahora, err := m.anunciadas(ctx)
	if err != nil {
		return r, err
	}
	conocidas := map[string]bool{}
	for _, b := range d.Permitidas {
		a, c, id, err := m.entender(b)
		if err != nil {
			r.Avisos = append(r.Avisos, "mi dueño permite una acción que no entiendo: "+err.Error())
			vetar = vetar && errors.Is(err, errOtraRed) // la que no conozco podría ser esa, salvo que sea de otra red
			continue
		}
		k := Texto(id)
		conocidas[k] = true
		if ahora > c.Caduca || d.veta(k) || slices.ContainsFunc(anunciadas, func(x cadena.Anuncio) bool { return x.ID == id }) || !m.toca(k) {
			continue // ya no hace falta mi firma, o acabo de probar
		}
		con := m.c
		con.AunqueNoCumpla = con.AunqueNoCumpla || esta(d.AunqueNoCumpla, k) || a.Vigencia != nil && esta(d.AunqueNoCumpla, a.Vigencia.Sha256)
		_, err = m.firmar(ctx, con, a)
		m.apuntarIntento(k, a, err)
	}
	solo := m.c
	solo.Solo, solo.AunqueNoCumpla = true, false
	for _, a := range anunciadas {
		if a.Estado(ahora, m.c.Red.Perfil.Dia) == cadena.AccionVetada {
			if n, donde, es := mejoras.DeAccion(m.c.Red, a.Accion); es {
				solo.Paradas = append(solo.Paradas, Vigencia{n, donde.Sha256, donde.Direccion})
			}
		} else if m.c.Suma != nil && a.EnPie(ahora, m.c.Red.Perfil.Dia) {
			if n, donde, es := mejoras.DeAccion(m.c.Red, a.Accion); es { // que lo recuerde ahora: si la vetan, puede que después ya no se encuentre
				m.c.Suma(ctx, Vigencia{n, donde.Sha256, donde.Direccion})
			}
		}
	}
	for _, a := range d.Solas {
		c, id, err := a.ParaElContrato(m.c.Red)
		// Con otra anunciada sobre lo mismo no la podría firmar: que no se apunte, o sale en la lista de decisiones como si le faltaran firmas.
		if k := Texto(id); err != nil || a.Vigencia == nil && a.Nota == nil || conocidas[k] || ahora > c.Caduca || d.veta(k) || slices.ContainsFunc(anunciadas, func(x cadena.Anuncio) bool {
			return x.ID == id || x.EnPie(ahora, m.c.Red.Perfil.Dia) && mismoTema(x.Accion, c)
		}) || !m.toca(k) {
			continue
		}
		_, err = m.firmar(ctx, solo, a)
		m.apuntarIntento(Texto(id), a, err)
	}
	for _, a := range anunciadas {
		if !a.EnPie(ahora, m.c.Red.Perfil.Dia) {
			continue
		}
		k := Texto(a.ID)
		x := m.apunte(k)
		if d.MejorasSolas && !conocidas[k] && x.Firma == "" && !m.cumplen[k] {
			// La han anunciado otros puestos y nadie de aquí la ha visto antes. Si es una mejora que lo cumple todo, no hay nada que vetar.
			if n, donde, es := mejoras.DeAccion(m.c.Red, a.Accion); es {
				con := solo
				con.Anunciada = a.Cuando - cadena.DiasAviso*m.c.Red.Perfil.Dia
				m.cumplen[k] = revisarVigencia(ctx, con, Vigencia{n, donde.Sha256, donde.Direccion}, a.Caduca) == nil
			}
		}
		aun, nunca := false, error(nil)
		if d.NotasSolas && solo.NotaSola != nil && !conocidas[k] && x.Firma == "" && !m.cumplen[k] {
			if q, es := NotaDeAccion(m.c.Red, a.Accion, ahora); es { // lo mismo con la nota de una semana
				n, err := repetirla(ctx, solo, q)
				if err == nil { // si la cuenta no sale es falsa, y para saberlo no hacen falta los registros de su carrera
					if err = solo.NotaSola(ctx, n, Accion{Nota: &q}, a.Cuando-cadena.DiasAviso*m.c.Red.Perfil.Dia, true); err != nil && solo.NoPuede != nil {
						nunca = solo.NoPuede(n)
					}
				}
				m.cumplen[k], aun = err == nil, errors.Is(err, ErrAunNo)
			}
		}
		conocidas[k] = conocidas[k] || m.cumplen[k]
		if x.Veto == "" && !d.veta(k) && (conocidas[k] || x.Firma != "") {
			if a.Estado(ahora, m.c.Red.Perfil.Dia) == cadena.AccionLista {
				r.Listas = append(r.Listas, a.Accion)
			}
			continue
		}
		if nunca != nil && x.Veto == "" && !d.veta(k) {
			r.Avisos = append(r.Avisos, fmt.Sprintf("hay anunciada una nota que este puesto no puede comprobar, así que ni la firma ni la para: %v. %s", nunca, Describir(m.c.Red, a.Accion)))
			continue
		}
		espera := m.esperaVeto(a, ahora)
		if aun { // que aquí falte algo no es que esté mal: se vuelve a mirar hasta el último DIA de aviso
			espera = max(espera, a.Cuando-m.c.Red.Perfil.Dia)
		}
		if x.Veto == "" && (d.veta(k) || vetar && !a.Firme && ahora >= espera) {
			if x.Veto, err = m.Vetar(ctx, a.ID); err != nil {
				r.Avisos = append(r.Avisos, fmt.Sprintf("no puedo vetar la acción %s: %v", k, err))
				continue
			}
		}
		t := fmt.Sprintf("%s Se podrá hacer desde el %s. Su identificador es %s", Describir(m.c.Red, a.Accion), Fecha(a.Cuando), k)
		switch {
		case x.Veto != "":
			r.Vetadas = append(r.Vetadas, a.ID)
			t = fmt.Sprintf("este puesto ha vetado una acción del Fondo, que se para cuando lo hagan %d. %s", tipos.Veto, t)
		case a.Firme:
			t = "hay anunciada una acción que no conozco y que ya no se puede parar: lleva 8 firmas después de un veto. " + t
		case vetar:
			t = fmt.Sprintf("hay anunciada una acción que no conozco. Este puesto la vetará desde el %s. %s", Fecha(espera), t)
		default:
			t = "hay anunciada una acción que no conozco. Si nadie la reconoce, hay que pararla antes de que se haga (red silla accion vetar). " + t
		}
		r.Avisos = append(r.Avisos, t)
	}
	return r, nil
}

func (m *Mesa) entender(b []byte) (a Accion, c cadena.Accion, id [32]byte, err error) {
	if a, err = Leer(b); err == nil {
		c, id, err = a.ParaElContrato(m.c.Red)
	}
	return a, c, id, err
}

// esperaVeto dice desde cuándo se veta una acción que este puesto no conoce: un DIA después de verla aquí por primera vez, y no
// después de anunciarse. Un servidor que vuelve de estar apagado puede no haber leído todavía la orden que la permite, y sus puestos
// bastarían para pararla. Si no queda tanto, espera al último DIA de aviso, y como poco la parte 24 de uno.
func (m *Mesa) esperaVeto(a cadena.Anuncio, ahora int64) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := Texto(a.ID)
	if _, ya := m.vistas[k]; !ya {
		m.vistas[k] = ahora
	}
	dia := m.c.Red.Perfil.Dia
	return min(m.vistas[k]+dia, max(a.Cuando-dia, m.vistas[k]+dia/24))
}

// toca dice si hay que volver a intentar firmar algo que antes no se pudo. Cada vez se espera el doble, hasta 10 minutos.
func (m *Mesa) toca(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.apuntes[id]
	return (a == nil || a.Firma == "" && a.Veto == "") && !time.Now().Before(m.reintent[id].otra)
}

func (m *Mesa) apuntarIntento(id string, a Accion, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		delete(m.reintent, id)
		return
	}
	if antes := m.apuntes[id]; m.c.NoFirma != nil && (antes == nil || antes.PorQue != err.Error()) {
		que := id
		if c, _, e := a.ParaElContrato(m.c.Red); e == nil {
			que = Describir(m.c.Red, c)
		}
		m.c.NoFirma(id, que, err)
	}
	m.apuntes[id] = &Apunte{ID: id, Accion: &a, PorQue: err.Error()}
	e := min(max(2*m.reintent[id].espera, 2*time.Second), 10*time.Minute)
	if errors.Is(err, vigencias.ErrBajando) { // no es un fallo: en cuanto llegue se mira
		e = 20 * time.Second
	}
	m.reintent[id] = intento{time.Now().Add(e), e}
}

// --- Las firmas de los demás ---

// Firmas son las que de verdad hizo quien ocupa cada puesto y, de los demás, por qué no están.
type Firmas struct {
	De     [tipos.NumPuestos][]byte
	PorQue [tipos.NumPuestos]string
}

// Cuantas hay.
func (f Firmas) Cuantas() (n int) {
	for _, x := range f.De {
		if len(x) > 0 {
			n++
		}
	}
	return n
}

// Puestos que han firmado, de 1 a 9.
func (f Firmas) Puestos() (l []int) {
	for i, x := range f.De {
		if len(x) > 0 {
			l = append(l, i+1)
		}
	}
	return l
}

// Buscar saca las firmas de una acción, o sus vetos, de lo que enseñan los nueve puestos y de lo que hay aquí. Cada una se comprueba:
// tiene que ser sobre ese resumen y de quien ocupa ahora ese puesto. Una sola mala haría fallar el envío entero.
func Buscar(vistos [tipos.NumPuestos]Visto, aqui []Apunte, titulares [9]cadena.Asiento, id, resumen [32]byte, veto bool) Firmas {
	// de da la firma que lleva un apunte y quién la hizo.
	de := func(a Apunte) (f []byte, q common.Address, err error) {
		s := a.Firma
		if veto {
			s = a.Veto
		}
		if s == "" {
			return nil, q, nil
		}
		if f, err = hex.DecodeString(strings.TrimPrefix(s, "0x")); err == nil {
			q, err = cadena.QuienFirmo(resumen, f)
		}
		return f, q, err
	}
	es := func(a Apunte) bool { return strings.EqualFold(a.ID, Texto(id)) }
	var r Firmas
	for i, v := range vistos {
		k := slices.IndexFunc(v.Acciones, es)
		switch {
		case v.Err != nil:
			r.PorQue[i] = "no contesta: " + unaLinea(v.Err.Error())
			continue
		case k < 0:
			r.PorQue[i] = "no sabe nada de ella"
			continue
		}
		f, q, err := de(v.Acciones[k])
		switch {
		case err != nil || f != nil && q != titulares[i].Quien:
			r.PorQue[i] = "enseña una firma que no es de quien ocupa ese puesto, o que es de otra cosa"
		case f != nil:
			r.De[i] = f
		case veto:
			r.PorQue[i] = "no la ha vetado"
		case v.Acciones[k].PorQue != "":
			r.PorQue[i] = "no la firma: " + unaLinea(v.Acciones[k].PorQue)
		default:
			r.PorQue[i] = "no la ha firmado"
		}
	}
	for _, a := range aqui {
		if !es(a) {
			continue
		}
		if f, q, err := de(a); err == nil && f != nil {
			if i := slices.IndexFunc(titulares[:], func(t cadena.Asiento) bool { return t.Quien == q }); i >= 0 {
				r.De[i], r.PorQue[i] = f, ""
			}
		}
	}
	return r
}

// Visto es lo que enseña un puesto, o por qué no se sabe.
type Visto struct {
	Respuesta
	Err error
}

// maxRespuesta de un puesto. Con esto caben cientos de decisiones.
const maxRespuesta = 1 << 20

// Preguntar pide a los nueve puestos a la vez lo que tienen firmado. donde da la dirección de cada uno; vacía si no se sabe.
func Preguntar(ctx context.Context, h *http.Client, donde func(i int) string) [tipos.NumPuestos]Visto {
	var r [tipos.NumPuestos]Visto
	var g sync.WaitGroup
	for i := range r {
		g.Go(func() {
			c, fin := context.WithTimeout(ctx, 15*time.Second)
			defer fin()
			u := donde(i)
			if u == "" {
				r[i].Err = errors.New("no ha dicho en qué dirección está")
				return
			}
			_, r[i].Err = enlace.Pedir(c, h, http.MethodGet, u+"/v1/acciones", nil, &r[i].Respuesta, maxRespuesta)
		})
	}
	g.Wait()
	return r
}
