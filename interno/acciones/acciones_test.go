package acciones

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/descarga"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// mundo es una red con sus nueve puestos y una cadena de memoria. Lo que el contrato contesta al preguntarle por una acción se pone a
// mano: con los contratos de verdad se prueba en cmd/red y en interno/cadena.
type mundo struct {
	*cadena.Memoria
	t      *testing.T
	red    perfil.Red
	k      [9]*ecdsa.PrivateKey
	no     error              // lo que dice al preguntar si se puede anunciar
	falla  error              // lo que dice al probar qué haría
	fin    map[[32]byte]int64 // acciones terminadas: 0 vetada, 1 hecha
	leidas []int              // desde dónde se ha leído la lista cada vez
}

func (m *mundo) Acciones(ctx context.Context, desde int) ([]cadena.Anuncio, error) {
	m.leidas = append(m.leidas, desde)
	l, err := m.Memoria.Acciones(ctx, desde)
	for i := range l {
		if x, hay := m.fin[l[i].ID]; hay {
			l[i].Cuando = x
		}
	}
	return l, err
}
func (m *mundo) ResumenAccion(_ context.Context, a cadena.Accion) ([32]byte, error) {
	return cadena.ResumenDeAccion(m.red.CadenaID, common.HexToAddress(m.red.Contratos.Liquidador), a)
}
func (m *mundo) SePuedeAnunciar(context.Context, cadena.Accion) error { return m.no }
func (m *mundo) ProbarAccion(context.Context, cadena.Accion) error    { return m.falla }

func ok(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func dir(n byte) string { return "0x" + strings.Repeat(fmt.Sprintf("%02x", n), 20) }

func nuevoMundo(t *testing.T) *mundo {
	m := &mundo{t: t, fin: map[[32]byte]int64{}}
	m.red = perfil.Red{V: 1, Perfil: perfil.Perfiles["definitivo"], CadenaID: 42161,
		Contratos: perfil.Contratos{Liquidador: dir(0xa1), Moneda: dir(0xa2), Caja: dir(0xa3), Boveda: dir(0xa4), Fondo: dir(0xa5), Registro: dir(0xa6), Genesis: 1_800_000_000, AperturaMaxima: 1_800_000_000 + 86400}}
	m.red.Perfil.Ensenar = perfil.Ensenar{} // las que miran lo de enseñar dicen cuánto
	for i := range m.k {
		var err error
		m.k[i], err = crypto.GenerateKey()
		ok(t, err)
		m.red.Puestos = append(m.red.Puestos, perfil.Puesto{Dir: sobre.Dir(crypto.PubkeyToAddress(m.k[i].PublicKey))})
	}
	var err error
	m.Memoria, err = cadena.MemoriaDe(m.red, common.HexToAddress(dir(0xee)))
	ok(t, err)
	return m
}

func (m *mundo) ahora() int64 {
	h, err := m.Ahora(context.Background())
	ok(m.t, err)
	return h
}

func (m *mundo) mesa(i int, carpeta string) *Mesa {
	m.t.Helper()
	x, err := NuevaMesa(Config{Red: m.red, Clave: m.k[i], Dir: carpeta, Cadena: m, Traer: func(context.Context, string, string) ([]byte, error) { return nil, errors.New("no está") }})
	ok(m.t, err)
	return x
}

// puesto redacta un cambio del puesto n que se puede anunciar durante esos DIA.
func (m *mundo) puesto(n int, entra byte, dias int64) Accion {
	return Accion{V: 1, Red: m.red.Contratos.Liquidador, Puesto: &Puesto{n, m.red.Puestos[n-1].Dir, dir(entra)}, Motivo: "servidor nuevo",
		Caduca: time.Unix(m.ahora()+dias*m.red.Perfil.Dia, 0).UTC()}
}

func (m *mundo) pago(a byte, monedas, motivo string) Accion {
	return Accion{V: 1, Red: m.red.Contratos.Liquidador, Pago: &Pago{dir(a), monedas}, Motivo: motivo, Caduca: time.Unix(m.ahora()+3*m.red.Perfil.Dia, 0).UTC()}
}

func (m *mundo) id(a Accion) [32]byte {
	m.t.Helper()
	_, id, err := a.ParaElContrato(m.red)
	ok(m.t, err)
	return id
}

func (m *mundo) anunciar(a Accion) [32]byte {
	m.t.Helper()
	c, id, err := a.ParaElContrato(m.red)
	ok(m.t, err)
	ok(m.t, m.Anunciar(context.Background(), c))
	return id
}

func falla(t *testing.T, err error, dice string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), dice) {
		t.Fatalf("se esperaba «%s» y dice: %v", dice, err)
	}
}

func TestElFicheroSoloSePuedeEscribirDeUnaForma(t *testing.T) {
	m := nuevoMundo(t)
	a := m.puesto(3, 0x77, 3)
	b := a.Fichero()
	if x, err := Leer(b); err != nil || string(x.Fichero()) != string(b) || m.id(x) != m.id(a) {
		t.Fatal(x, err)
	}
	if x, err := Leer(a.justa()); err != nil || m.id(x) != m.id(a) {
		t.Fatal("los espacios dan igual", x, err)
	}
	cambia := func(a, b string) string { return strings.Replace(string(a2(t, m)), a, b, 1) }
	for nombre, s := range map[string]string{
		"un campo de más":           cambia(`"v": 1,`, `"v": 1, "nota": "x",`),
		"un campo repetido":         cambia(`"motivo": "servidor nuevo"`, `"motivo": "otra cosa", "motivo": "servidor nuevo"`),
		"otro orden":                cambia(`"v": 1,`+"\n"+` "red"`, `"red"`),
		"mayúsculas en un nombre":   cambia(`"motivo"`, `"Motivo"`),
		"dos cosas a la vez":        cambia(` "motivo"`, ` "pago": {"a": "`+dir(9)+`", "monedas": "1"}, "motivo"`),
		"ninguna":                   `{"v":1,"red":"` + dir(0xa1) + `","motivo":"x","caduca":"2027-01-15T08:00:00Z"}`,
		"un puesto que no existe":   cambia(`"numero": 3`, `"numero": 10`),
		"entra nadie":               cambia(dir(0x77), dir(0)),
		"entra quien sale":          cambia(dir(0x77), m.red.Puestos[2].Dir),
		"una letra grande":          cambia(dir(0x77), "0x"+strings.Repeat("7A", 20)),
		"sin motivo":                cambia("servidor nuevo", ""),
		"motivo con salto de línea": cambia("servidor nuevo", `servidor\nnuevo`),
		"motivo con truco de texto": cambia("servidor nuevo", "servidor \u202eoveun"),
		"motivo larguísimo":         cambia("servidor nuevo", strings.Repeat("a", 301)),
		"fecha con otra zona":       cambia(`Z"`, `+01:00"`),
		"fecha con decimales":       cambia(`Z"`, `.5Z"`),
		"dos ficheros":              string(b) + string(b),
		"nada":                      "",
	} {
		if s == string(b) {
			t.Fatal("la prueba no cambia nada:", nombre)
		}
		if x, err := Leer([]byte(s)); err == nil {
			t.Errorf("%s: se ha admitido %+v", nombre, x)
		}
	}
	// Todo lo que lee una persona va en lo que se firma: también el motivo y la fecha.
	otra := a
	otra.Motivo = "servidor viejo"
	tarde := a
	tarde.Caduca = a.Caduca.Add(time.Second)
	if m.id(otra) == m.id(a) || m.id(tarde) == m.id(a) {
		t.Fatal("cambiar el motivo o la fecha debe dar otra acción")
	}
}

func a2(t *testing.T, m *mundo) []byte { t.Helper(); return m.puesto(3, 0x77, 3).Fichero() }

func TestLoQueHaraCadaTipo(t *testing.T) {
	m := nuevoMundo(t)
	sha := strings.Repeat("c", 64)
	vig := Accion{V: 1, Red: m.red.Contratos.Liquidador, Vigencia: &Vigencia{12, sha, "https://red.ejemplo.org/vigencias/12/vigencia-12.json"}, Motivo: "modelo mejor", Caduca: time.Unix(m.ahora()+1000, 0).UTC()}
	ver := Accion{V: 1, Red: m.red.Contratos.Liquidador, Version: &Version{3, sha, "https://red.ejemplo.org/0.4.0/version.json"}, Motivo: "arregla un fallo", Caduca: time.Unix(m.ahora()+1000, 0).UTC()}
	not := Accion{V: 1, Red: m.red.Contratos.Liquidador, Nota: &Nota{0, sha, "https://red.ejemplo.org/notas/0/nota.json"}, Motivo: "el examen de la semana", Caduca: time.Unix(m.ahora()+1000, 0).UTC()}
	if c, _, _ := not.ParaElContrato(m.red); string(c.Datos) != string(cadena.DatosDeAprobar(crypto.Keccak256Hash([]byte("rv1/nota/0")), [32]byte(bytes.Repeat([]byte{0xcc}, 32)), not.Nota.Direccion)) {
		t.Fatal("no es lo que se aprueba en el Registro")
	}
	if x, err := Leer(ver.Fichero()); err != nil || m.id(x) != m.id(ver) || !strings.Contains(string(ver.justa()), `"version":{"numero":3,"sha256":"`+sha+`","direccion":"https://red.ejemplo.org/0.4.0/version.json"},"motivo"`) {
		t.Fatal(string(ver.justa()), err)
	}
	if c, _, _ := ver.ParaElContrato(m.red); string(c.Datos) != string(cadena.DatosDeAprobar(crypto.Keccak256Hash([]byte("rv1/version/3")), [32]byte(bytes.Repeat([]byte{0xcc}, 32)), ver.Version.Direccion)) {
		t.Fatal("no es lo que se aprueba en el Registro")
	}
	for _, x := range []struct {
		a       Accion
		destino string
		dice    []string
	}{
		{ver, m.red.Contratos.Registro, []string{"Aprueba la versión nº 3 del programa", "nadie la instala sin pulsar", "0.4.0/version.json", sha, "Motivo: arregla un fallo", "La firman 6 de los nueve", "3 puestos pueden pararla"}},
		{vig, m.red.Contratos.Registro, []string{"Aprueba la vigencia 12", "vigencia-12.json", sha, "Motivo: modelo mejor", "La firman 6 de los nueve", "anunciada 7 días", "3 puestos pueden pararla", "durante 28 días"}},
		{not, m.red.Contratos.Registro, []string{"Aprueba la nota de la semana 0", "cuánto ha mejorado el modelo", "notas/0/nota.json", sha, "Motivo: el examen de la semana", "La firman 6 de los nueve"}},
		{m.puesto(3, 0x77, 3), m.red.Contratos.Liquidador, []string{"Cambia a quien ocupa el puesto 3", "sale " + m.red.Puestos[2].Dir, "entra " + dir(0x77)}},
		{m.pago(0x55, "1200,5", "auditoría"), m.red.Contratos.Moneda, []string{"Paga 1200,5 monedas del fondo común a " + dir(0x55)}},
	} {
		c, _, err := x.a.ParaElContrato(m.red)
		ok(t, err)
		if sobre.Dir(c.Destino) != x.destino || c.Valor.Sign() != 0 || c.Firme || c.Caduca != x.a.Caduca.Unix() {
			t.Fatalf("%+v", c)
		}
		s, err := x.a.Explicar(m.red)
		ok(t, err)
		for _, d := range x.dice {
			if !strings.Contains(s, d) {
				t.Errorf("no dice «%s»:\n%s", d, s)
			}
		}
		x.a.TrasVeto = true
		if c, _, _ := x.a.ParaElContrato(m.red); !c.Firme {
			t.Error("tras un veto va en firme")
		}
		if s, _ := x.a.Explicar(m.red); !strings.Contains(s, "La firman 8") || !strings.Contains(s, "nadie la puede parar") {
			t.Error(s)
		}
	}
	for nombre, a := range map[string]Accion{
		"pagar a la Caja":    m.pago(0xa3, "1", "x"),
		"pagar nada":         m.pago(0x55, "0", "x"),
		"cantidad rara":      m.pago(0x55, "1.5", "x"),
		"cantidad con ceros": m.pago(0x55, "1,50", "x"),
		"cantidad negativa":  m.pago(0x55, "-1", "x"),
		"fichero en casa":    func() Accion { a := vig; a.Vigencia = &Vigencia{1, sha, "https://192.168.1.4/x"}; return a }(),
		"fichero sin cifrar": func() Accion { a := vig; a.Vigencia = &Vigencia{1, sha, "http://red.ejemplo.org/x"}; return a }(),
		"fichero con clave": func() Accion {
			a := vig
			a.Vigencia = &Vigencia{1, sha, "https://yo:clave@red.ejemplo.org/x"}
			return a
		}(),
		"de otra red":           func() Accion { a := vig; a.Red = dir(0xb1); return a }(),
		"vigencia sin fichero":  func() Accion { a := vig; a.Vigencia = &Vigencia{1, "", "https://red.ejemplo.org/x"}; return a }(),
		"vigencia de red.json":  func() Accion { a := vig; a.Vigencia = &Vigencia{0, sha, "https://red.ejemplo.org/x"}; return a }(),
		"vigencia sin contrato": func() Accion { a := vig; a.Vigencia = &Vigencia{1, sha, ""}; return a }(),
		"versión sin número":    func() Accion { a := ver; a.Version = &Version{0, sha, "https://red.ejemplo.org/x"}; return a }(),
		"versión sin huella":    func() Accion { a := ver; a.Version = &Version{1, "abc", "https://red.ejemplo.org/x"}; return a }(),
		"versión en casa":       func() Accion { a := ver; a.Version = &Version{1, sha, "https://127.0.0.1/x"}; return a }(),
		"versión y vigencia":    func() Accion { a := ver; a.Vigencia = vig.Vigencia; return a }(),
		"nota sin huella":       func() Accion { a := not; a.Nota = &Nota{1, "abc", "https://red.ejemplo.org/x"}; return a }(),
		"nota y versión":        func() Accion { a := not; a.Version = ver.Version; return a }(),
	} {
		if c, _, err := a.ParaElContrato(m.red); err == nil {
			t.Errorf("%s: se ha admitido %+v", nombre, c)
		}
	}
	// Lo que no es una de las cinco cosas se cuenta como lo que es.
	c, _, _ := m.puesto(1, 9, 1).ParaElContrato(m.red)
	c.Datos = append(c.Datos, 0)
	if s := Describir(m.red, c); !strings.Contains(s, "no entiende") {
		t.Error(s)
	}
}

func TestUnPuestoNoFirmaCosasContrarias(t *testing.T) {
	m, ctx := nuevoMundo(t), context.Background()
	dia := m.red.Perfil.Dia
	carpeta := t.TempDir()
	p := m.mesa(0, carpeta)
	a := m.puesto(3, 0x77, 3)
	f, err := p.Firmar(ctx, a)
	ok(t, err)
	c, id, _ := a.ParaElContrato(m.red)
	r, _ := m.ResumenAccion(ctx, c)
	b, _ := hex.DecodeString(f[2:])
	if q, err := cadena.QuienFirmo(r, b); err != nil || q != crypto.PubkeyToAddress(m.k[0].PublicKey) {
		t.Fatal(q, err)
	}
	// Repetirla da lo mismo, también después de apagarse.
	if g, err := m.mesa(0, carpeta).Firmar(ctx, a); err != nil || g != f {
		t.Fatal(g, err)
	}
	otra := m.puesto(3, 0x78, 14)
	_, err = p.Firmar(ctx, otra)
	falla(t, err, "ya ha firmado otra decisión sobre lo mismo")
	_, err = m.mesa(0, carpeta).Firmar(ctx, otra)
	falla(t, err, "ya ha firmado otra decisión sobre lo mismo")
	if _, err := p.Firmar(ctx, m.puesto(4, 0x78, 3)); err != nil {
		t.Fatal("otro puesto es otro tema:", err)
	}
	// Mientras la primera siga anunciada, tampoco; cuando la vetan, sí.
	m.anunciar(a)
	ok(t, m.Avanzar(4*dia))
	_, err = p.Firmar(ctx, otra)
	falla(t, err, "ya hay anunciada otra decisión sobre lo mismo")
	m.fin[id] = 0
	if _, err := p.Firmar(ctx, otra); err != nil {
		t.Fatal(err)
	}
	// Si caduca sin anunciarse, también se puede firmar otra.
	q := m.mesa(1, t.TempDir())
	uno, dos := m.puesto(5, 0x79, 2), m.puesto(5, 0x7a, 14)
	_, err = q.Firmar(ctx, uno)
	ok(t, err)
	ok(t, m.Avanzar(2*dia))
	_, err = q.Firmar(ctx, dos)
	falla(t, err, "todavía se puede anunciar")
	ok(t, m.Avanzar(1))
	_, err = q.Firmar(ctx, dos)
	ok(t, err)
}

func TestUnPuestoNoPagaDosVeces(t *testing.T) {
	m, ctx := nuevoMundo(t), context.Background()
	m.falla = errors.New("no se llega a probar")
	p := m.mesa(0, t.TempDir())
	_, err := p.Firmar(ctx, m.pago(0x55, "1", "auditoría"))
	falla(t, err, "solo hay 0 monedas")
	conFondo := &conDinero{mundo: m}
	p.c.Cadena = conFondo
	a := m.pago(0x55, "1", "auditoría")
	_, err = p.Firmar(ctx, a)
	ok(t, err) // cerrada todavía, pero se abre antes de que deje de valer
	m.fin[m.anunciar(a)] = 1
	repetido := m.pago(0x55, "1", "Auditoría")
	repetido.Caduca = repetido.Caduca.Add(time.Hour)
	_, err = p.Firmar(ctx, repetido)
	falla(t, err, "ese pago ya se hizo por el mismo motivo")
	if _, err := p.Firmar(ctx, m.pago(0x55, "1", "segunda auditoría")); err != nil {
		t.Fatal(err)
	}
	// Si la moneda se abre cuando el pago ya no valga, no tiene sentido firmarlo: 7 DIA de aviso y 28 para hacerlo.
	conFondo.apertura = m.ahora() + 35*m.red.Perfil.Dia
	_, err = p.Firmar(ctx, m.pago(0x56, "1", "justo a tiempo"))
	ok(t, err)
	conFondo.apertura++
	_, err = p.Firmar(ctx, m.pago(0x57, "1", "tarde"))
	falla(t, err, "seguirá cerrada")
}

// conDinero tiene monedas en el fondo. apertura cambia cuándo se abre la moneda.
type conDinero struct {
	*mundo
	apertura int64
}

func (c *conDinero) Moneda(ctx context.Context) (cadena.Moneda, error) {
	x, err := c.mundo.Moneda(ctx)
	x.Fondo, _ = x.Fondo.SetString("5000000000000000000", 10)
	if c.apertura != 0 {
		x.Apertura = c.apertura
	}
	return x, err
}

// Un puesto mira el fichero de una vigencia y todo lo que nombra, y que lo pueda bajar cualquiera de los dos sitios.
func TestUnPuestoCompruebaLaVigencia(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	puertas, fuera := map[string][]byte{}, map[string][]byte{}
	poner := func(v any) string {
		b, es := v.([]byte)
		if !es {
			b, _ = json.Marshal(v)
		}
		puertas[sobre.ID(b)] = b
		return sobre.ID(b)
	}
	man := tipos.Manifiesto{V: 1, Fin: []int32{1, 106}, Prohibidas: []int32{0, 2, 105}, Motor: descarga.VersionMotor,
		Plantilla: tipos.Plantilla{Inicio: []int32{2}, AbreTurno: []int32{105}, CierraTurno: []int32{106}, Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"}}
	man.Modelo.Licencia, man.Modelo.Sha256, man.Modelo.Fuentes = "MIT", strings.Repeat("0", 64), []string{"https://ejemplo.invalid/m.gguf"}
	idMan := poner(man)
	m.red.Manifiesto = idMan // solo cambian los ejercicios
	camp := poner(tipos.Campana{V: 1, Nombre: "otra", Tipo: "intentos", N: 1, Intentos: 4, MaxFichas: 512, Manifiesto: idMan, Banco: poner([]byte(`{"id":"a","enunciado":"1+1"}` + "\n"))})
	caduca := m.ahora() + 3*m.red.Perfil.Dia
	l, err := vigencias.Cargar(ctx, m.red, m, nil)
	ok(t, err)
	buena := vigencias.Vigencia{V: 1, Red: m.red.Contratos.Liquidador, N: 1, Desde: l.PrimerTurno(caduca), Trabajos: []vigencias.Trabajo{{Tipo: vigencias.Intentos, Campana: camp, Manifiesto: idMan, FactorMil: 1000}}}
	const url = "https://red.ejemplo.org/vigencias/1/vigencia-1.json"
	for i, x := range []struct {
		dice   string
		cambia func(v *vigencias.Vigencia)
		quita  func(sha string)
	}{
		{"todavía no aprueban cambios de modelo", nil, nil},
		{"", nil, nil},
		{"es de la vigencia 2 y la acción aprueba la 1", func(v *vigencias.Vigencia) { v.N = 2 }, nil},
		{"empieza demasiado pronto", func(v *vigencias.Vigencia) { v.Desde-- }, nil},
		{"no se puede bajar de su dirección", nil, func(string) { fuera[url] = []byte("otra cosa") }},
		{"no se puede bajar de las puertas", nil, func(sha string) { delete(puertas, sha) }},
		{"no consigo el fichero", nil, func(string) { delete(puertas, camp) }}, // la última: ya no vuelve
	} {
		m.red.Perfil.Nombre = "ensayo-cerrado" // en las de prueba se puede; en la definitiva, todavía no
		if i == 0 {
			m.red.Perfil.Nombre = "definitivo"
		}
		v := buena
		if x.cambia != nil {
			x.cambia(&v)
		}
		sha := poner(v.Fichero())
		fuera[url] = v.Fichero()
		if x.quita != nil {
			x.quita(sha)
		}
		p := m.mesa(0, t.TempDir())
		p.c.Traer = func(_ context.Context, sha, donde string) ([]byte, error) {
			b, hay := puertas[sha]
			if donde != "" {
				b, hay = fuera[donde]
			}
			if !hay {
				return nil, errors.New("no está")
			}
			return b, nil
		}
		_, err := p.Firmar(ctx, Accion{V: 1, Red: m.red.Contratos.Liquidador, Vigencia: &Vigencia{1, sha, url}, Motivo: "otro modelo", Caduca: time.Unix(caduca, 0).UTC()})
		if x.dice == "" {
			ok(t, err)
		} else {
			falla(t, err, x.dice)
		}
	}
}

// Un puesto no aprueba una versión del programa que nadie podría instalar, ni dos distintas con el mismo número.
func TestUnPuestoCompruebaLaVersion(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	f := versiones.Ficha{V: 1, Version: "0.2.0", Ficheros: []versiones.Fichero{{Sistema: "linux-amd64", Clase: "tgz", Nombre: "red-0.2.0-linux-x64.tar.gz", Bytes: 9, Sha256: strings.Repeat("a", 64), Fuentes: []string{"https://red.ejemplo.org/red.tgz"}},
		{Sistema: versiones.Codigo, Clase: versiones.Codigo, Nombre: "red-0.2.0-codigo.tar.gz", Bytes: 9, Sha256: strings.Repeat("b", 64), Fuentes: []string{"https://red.ejemplo.org/codigo.tgz"}}}}
	const url = "https://red.ejemplo.org/version.json"
	accion := func(n int, f versiones.Ficha) Accion {
		return Accion{V: 1, Red: m.red.Contratos.Liquidador, Version: &Version{n, sobre.ID(f.Escrita()), url}, Motivo: "la nueva", Caduca: time.Unix(m.ahora()+3*m.red.Perfil.Dia, 0).UTC()}
	}
	var hay error
	mesa := func(i int) *Mesa {
		p := m.mesa(i, t.TempDir())
		p.c.Traer = func(_ context.Context, _, donde string) ([]byte, error) {
			if donde != url {
				return nil, errors.New("no está")
			}
			return f.Escrita(), nil
		}
		p.c.Hay = func(context.Context, versiones.Fichero, string) error { return hay }
		return p
	}
	uno := accion(1, f)
	hay = errors.New("no contesta")
	_, err := mesa(0).Firmar(ctx, uno)
	falla(t, err, "no puedo dar por bueno el paquete red-0.2.0-linux-x64.tar.gz: no contesta")
	hay = nil
	p := mesa(1)
	_, err = p.Firmar(ctx, uno)
	ok(t, err)
	_, err = p.Firmar(ctx, accion(2, f))
	falla(t, err, "antes de la versión nº 2 hay que aprobar la 1")
	f.Notas = "otra"
	_, err = p.Firmar(ctx, accion(1, f))
	falla(t, err, "ya ha firmado otra decisión sobre lo mismo")
	_, err = mesa(2).Firmar(ctx, uno)
	falla(t, err, "su sha256 es otro")
}

// La nota de una semana: ni antes de que acabe, ni tan tarde que ya no cuente, ni dos veces, ni sin repetir la cuenta.
func TestUnPuestoCompruebaLaNota(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	m.red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000, Receta: strings.Repeat("a", 64)}
	s, dia := func(c string) string { return strings.Repeat(c, 64) }, m.red.Perfil.Dia
	n := notas.Nota{V: 1, Red: m.red.Contratos.Liquidador, Semana: 1, Carrera: s("1"), Apunte: s("2"), Despues: s("3"), Ronda: 9, Examen: s("4"), Donde: "https://red.ejemplo.org/examen.tar.gz", Mejora: 4210}
	const url = "https://red.ejemplo.org/nota.json"
	accion := func(semana uint32, n notas.Nota) Accion {
		return Accion{V: 1, Red: m.red.Contratos.Liquidador, Nota: &Nota{semana, sobre.ID(n.Fichero()), url}, Motivo: "el examen", Caduca: time.Unix(m.ahora()+3*dia, 0).UTC()}
	}
	var sale error
	var vistas []notas.Nota
	da := n
	mesa := func(i int) *Mesa {
		p, err := NuevaMesa(Config{Red: m.red, Clave: m.k[i], Dir: t.TempDir(), Cadena: m, Traer: func(_ context.Context, _, donde string) ([]byte, error) {
			if donde != url {
				return nil, errors.New("no está")
			}
			return da.Fichero(), nil
		}, Nota: func(_ context.Context, n notas.Nota) error { vistas = append(vistas, n); return sale }})
		ok(t, err)
		return p
	}
	fin := m.red.Contratos.Genesis + 2*m.red.Perfil.Epoca() // el de la semana 1
	ok(t, m.PonerHora(fin-dia))
	_, err := mesa(0).Firmar(ctx, accion(1, n))
	falla(t, err, "la semana 1 no ha acabado")
	ok(t, m.PonerHora(fin+dia))
	sale = fmt.Errorf("%w: salen 0 milésimas", carreras.ErrNota)
	_, err = mesa(0).Firmar(ctx, accion(1, n))
	falla(t, err, "la nota no sale al repetir la cuenta: la nota no vale: salen 0 milésimas")
	sale = nil
	sin := mesa(1)
	sin.c.Nota = nil
	_, err = sin.Firmar(ctx, accion(1, n))
	falla(t, err, "este programa no puede repetir la cuenta")
	p := mesa(2)
	if _, err = p.Firmar(ctx, accion(1, n)); err != nil || len(vistas) != 2 || vistas[1] != n {
		t.Fatal(err, vistas)
	}
	da.Mejora++ // en esa dirección hay ahora otra
	_, err = mesa(3).Firmar(ctx, accion(1, n))
	falla(t, err, "su sha256 es otro")
	_, err = p.Firmar(ctx, accion(1, da))
	falla(t, err, "ya ha firmado otra decisión sobre lo mismo")
	da.Semana = 0
	_, err = mesa(3).Firmar(ctx, accion(1, da))
	falla(t, err, "de otra red o de otra semana")
	da = n
	ok(t, m.Aprobar(ctx, notas.Clave(1), [32]byte{1}, url))
	_, err = mesa(4).Firmar(ctx, accion(1, n))
	falla(t, err, "la semana 1 ya tiene nota")
	ok(t, m.PonerHora(fin+(30-8-3)*dia+1)) // 30 DIA menos los 7 de aviso, el de margen y los 3 de firmas
	_, err = mesa(5).Firmar(ctx, accion(1, n))
	falla(t, err, "llega tarde")
	m.red.Perfil.Ensenar = perfil.Ensenar{}
	_, err = mesa(6).Firmar(ctx, accion(1, n))
	falla(t, err, "no se paga por enseñar")
}

func TestUnPuestoCompruebaPorSuCuenta(t *testing.T) {
	m, ctx := nuevoMundo(t), context.Background()
	p := m.mesa(0, t.TempDir())
	_, err := p.Firmar(ctx, m.puesto(3, 0x77, 15))
	falla(t, err, "caduca demasiado tarde")
	_, err = p.Firmar(ctx, m.puesto(3, 0x77, 14))
	ok(t, err)
	m.no = errors.New("FirmasCaducadas")
	_, err = p.Firmar(ctx, m.puesto(4, 0x77, 1))
	falla(t, err, "FirmasCaducadas")
	m.no, m.falla = nil, errors.New("SinConsentimiento")
	_, err = p.Firmar(ctx, m.puesto(4, 0x77, 1))
	falla(t, err, "SinConsentimiento")
	m.falla = nil
	_, err = p.Firmar(ctx, Accion{V: 1, Red: m.red.Contratos.Liquidador, Vigencia: &Vigencia{1, strings.Repeat("c", 64), "https://red.ejemplo.org/x"}, Motivo: "x", Caduca: time.Unix(m.ahora()+100, 0).UTC()})
	falla(t, err, "no se puede bajar de su dirección")
	// Quien deja el puesto deja de firmar y de vetar.
	id := m.anunciar(m.puesto(6, 0x71, 1))
	ok(t, m.Sentar(ctx, 0, common.HexToAddress(dir(0x99))))
	_, err = p.Firmar(ctx, m.puesto(4, 0x77, 1))
	falla(t, err, "no ocupa ninguno de los nueve puestos")
	_, err = p.Vetar(ctx, id)
	falla(t, err, "no ocupa ninguno de los nueve puestos")
	if l := p.Apuntes(); len(l) != 1 || l[0].Firma == "" {
		t.Fatalf("%+v", l)
	}
}

func TestSiLoFirmadoEstaDanadoNoFirmaNada(t *testing.T) {
	m, carpeta := nuevoMundo(t), t.TempDir()
	p := m.mesa(0, carpeta)
	_, err := p.Firmar(t.Context(), m.puesto(3, 0x77, 3))
	ok(t, err)
	l, _ := filepath.Glob(filepath.Join(carpeta, "*.json"))
	if len(l) != 1 {
		t.Fatal(l)
	}
	ok(t, os.WriteFile(l[0], []byte("{"), 0o600))
	if _, err := p.Vuelta(t.Context(), Decisiones{}, false); err == nil {
		t.Fatal("sigue como si nada")
	}
	_, err = NuevaMesa(p.c)
	falla(t, err, "está dañado")
}

func crudas(l ...Accion) (r []json.RawMessage) {
	for _, a := range l {
		r = append(r, a.Fichero())
	}
	return r
}

func TestVueltaFirmaLoPermitidoYCuentaLoDemas(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	dia := m.red.Perfil.Dia
	p := m.mesa(0, t.TempDir())
	vuelta := func(d Decisiones, vetar bool) Repaso {
		t.Helper()
		r, err := p.Vuelta(ctx, d, vetar)
		ok(t, err)
		return r
	}
	mia, ajena := m.puesto(3, 0x77, 3), m.puesto(4, 0x66, 3)
	d := Decisiones{Permitidas: crudas(mia)}
	if r := vuelta(d, false); len(r.Avisos) != 0 || p.apunte(Texto(m.id(mia))).Firma == "" {
		t.Fatalf("%+v %+v", r, p.Apuntes())
	}
	idMia, idAjena := m.anunciar(mia), m.anunciar(ajena)
	r := vuelta(d, false)
	if len(r.Avisos) != 1 || !strings.Contains(r.Avisos[0], "que no conozco") || !strings.Contains(r.Avisos[0], "Cambia a quien ocupa el puesto 4") || !strings.Contains(r.Avisos[0], Texto(idAjena)) || len(r.Vetadas)+len(r.Listas) != 0 {
		t.Fatalf("%+v", r)
	}
	// Lo que conoce, cuando acaba su aviso, se puede hacer. Lo que no conoce, no lo hace él.
	ok(t, m.Avanzar(7*dia))
	if r := vuelta(d, false); len(r.Listas) != 1 || r.Listas[0].Caduca != mia.Caduca.Unix() || len(r.Avisos) != 1 {
		t.Fatalf("%+v", r)
	}
	// Con lo firmado basta para conocerla, aunque la orden ya no la traiga.
	if r := vuelta(Decisiones{}, true); len(r.Listas) != 1 {
		t.Fatalf("%+v", r)
	}
	m.fin[idMia], m.fin[idAjena] = 1, 0
	if r := vuelta(d, true); len(r.Avisos)+len(r.Listas)+len(r.Vetadas) != 0 {
		t.Fatalf("%+v", r)
	}
	// Lo terminado ya no se vuelve a leer.
	if n := m.leidas[len(m.leidas)-1]; n != 0 {
		t.Fatal(n)
	}
	vuelta(d, true)
	if n := m.leidas[len(m.leidas)-1]; n != 2 {
		t.Fatal("la lista se lee otra vez desde", n)
	}
}

func TestVetarLoQueNadiePermitio(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	dia := m.red.Perfil.Dia
	p := m.mesa(0, t.TempDir())
	vetada := func(p *Mesa, d Decisiones, vetar bool, id [32]byte) bool {
		t.Helper()
		r, err := p.Vuelta(ctx, d, vetar)
		ok(t, err)
		if esta := p.apunte(Texto(id)).Veto != ""; esta != (len(r.Vetadas) == 1) {
			t.Fatalf("%+v", r)
		}
		return len(r.Vetadas) == 1
	}
	id := m.anunciar(m.puesto(4, 0x66, 3))
	if vetada(p, Decisiones{}, true, id) {
		t.Fatal("no espera ni un día")
	}
	ok(t, m.Avanzar(dia-1))
	if vetada(p, Decisiones{}, true, id) {
		t.Fatal("un segundo antes del día")
	}
	ok(t, m.Avanzar(1))
	if vetada(p, Decisiones{}, false, id) {
		t.Fatal("sin pedirlo no veta")
	}
	if !vetada(p, Decisiones{}, true, id) {
		t.Fatal("no la ha vetado")
	}
	f, _ := hex.DecodeString(p.apunte(Texto(id)).Veto[2:])
	if q, err := cadena.QuienFirmo(cadena.ResumenDeVeto(m.red.CadenaID, common.HexToAddress(m.red.Contratos.Liquidador), id), f); err != nil || q != p.yo {
		t.Fatal(q, err)
	}

	// Un servidor que vuelve tarde no veta nada más llegar: puede que la orden que la permite no haya llegado todavía.
	tarde := m.mesa(1, t.TempDir())
	ok(t, m.Avanzar(3*dia))
	if vetada(tarde, Decisiones{}, true, id) {
		t.Fatal("ha vetado nada más encenderse")
	}
	ok(t, m.Avanzar(dia))
	if !vetada(tarde, Decisiones{}, true, id) {
		t.Fatal("ya la ha visto un día entero")
	}
	// Y si vuelve en el último día, espera una hora.
	ultimo := m.mesa(2, t.TempDir())
	ok(t, m.Avanzar(dia+dia/2))
	if vetada(ultimo, Decisiones{}, true, id) {
		t.Fatal("ha vetado nada más encenderse")
	}
	ok(t, m.Avanzar(dia/24))
	if !vetada(ultimo, Decisiones{}, true, id) {
		t.Fatal("se le ha pasado el plazo")
	}

	// Lo que manda vetar su dueño se veta ya, aunque antes lo hubiera firmado, y no se vuelve a firmar.
	mia := m.puesto(5, 0x65, 3)
	d := Decisiones{Permitidas: crudas(mia)}
	_, err := p.Vuelta(ctx, d, false)
	ok(t, err)
	m.fin[id] = 0
	idMia := m.anunciar(mia)
	d.Vetar = []string{strings.ToUpper(Texto(idMia))}
	if !vetada(p, d, false, idMia) {
		t.Fatal("no obedece a su dueño")
	}
	_, err = p.Firmar(ctx, mia)
	falla(t, err, "ya la ha vetado")

	// Lo permitido no se veta, aunque se anunciara sin su firma porque estaba apagado: se hace cuando acabe su aviso.
	sin := m.mesa(4, t.TempDir())
	conocida := m.puesto(6, 0x64, 3)
	idConocida := m.anunciar(conocida)
	for dias := range 8 {
		r, err := sin.Vuelta(ctx, Decisiones{Permitidas: crudas(conocida)}, true)
		ok(t, err)
		if sin.apunte(Texto(idConocida)) != (Apunte{ID: Texto(idConocida)}) || len(r.Listas) != dias/7 {
			t.Fatalf("a los %d días: %+v %+v", dias, sin.Apuntes(), r)
		}
		ok(t, m.Avanzar(dia))
	}
	m.fin[idConocida] = 1

	// La que lleva 8 firmas tras un veto no se puede parar: se avisa y no se firma un veto que no valdría.
	firme := m.puesto(7, 0x63, 3)
	firme.TrasVeto = true
	idFirme := m.anunciar(firme)
	_, err = p.Vetar(ctx, idFirme)
	falla(t, err, "ya no se puede parar")
	for range 2 {
		r, err := p.Vuelta(ctx, d, true)
		ok(t, err)
		if p.apunte(Texto(idFirme)).Veto != "" || !strings.Contains(strings.Join(r.Avisos, " "), "ya no se puede parar") {
			t.Fatalf("%+v", r)
		}
		ok(t, m.Avanzar(2*dia))
	}

	// Si no entiende una orden, no veta: lo que no conoce podría ser justo eso.
	q := m.mesa(3, t.TempDir())
	raro := Decisiones{Permitidas: []json.RawMessage{json.RawMessage(`{"v":2}`)}}
	for range 2 {
		r, err := q.Vuelta(ctx, raro, true)
		if err != nil || len(r.Vetadas) != 0 || !strings.Contains(strings.Join(r.Avisos, " "), "no entiendo") {
			t.Fatalf("%+v %v", r, err)
		}
		ok(t, m.Avanzar(2*dia))
	}

	// Pero un permiso que se quedó de una red anterior no puede ser nada de lo anunciado en esta: no apaga el veto.
	vieja := m.puesto(8, 0x62, 3)
	vieja.Red = dir(0xb1)
	idOtra := m.anunciar(m.puesto(9, 0x61, 3))
	s := m.mesa(5, t.TempDir())
	for dias := range 2 {
		r, err := s.Vuelta(ctx, Decisiones{Permitidas: crudas(vieja)}, true)
		ok(t, err)
		if veta := s.apunte(Texto(idOtra)).Veto != ""; veta != (dias == 1) || !strings.Contains(strings.Join(r.Avisos, " "), "otra red") {
			t.Fatalf("a los %d días: %v %+v", dias, veta, r)
		}
		ok(t, m.Avanzar(dia))
	}
}

// Solo cuentan las firmas de quien ocupa ahora cada puesto, sobre esa acción exacta y una vez cada una.
func TestSoloCuentanLasFirmasBuenas(t *testing.T) {
	m, ctx := nuevoMundo(t), t.Context()
	a, otra := m.puesto(3, 0x77, 3), m.puesto(3, 0x78, 3)
	c, id, _ := a.ParaElContrato(m.red)
	resumen, _ := m.ResumenAccion(ctx, c)
	firma := func(k *ecdsa.PrivateKey, a Accion) string {
		c, _, err := a.ParaElContrato(m.red)
		ok(t, err)
		r, err := m.ResumenAccion(ctx, c)
		ok(t, err)
		f, err := cadena.FirmarResumen(k, r)
		ok(t, err)
		return "0x" + hex.EncodeToString(f)
	}
	ajena, _ := crypto.GenerateKey()
	apunte := func(f string) Visto { return Visto{Respuesta: Respuesta{[]Apunte{{ID: Texto(id), Firma: f}}}} }
	v := [tipos.NumPuestos]Visto{
		0: apunte(firma(m.k[0], a)),
		1: apunte(firma(m.k[0], a)),    // la del 1, repetida
		2: apunte(firma(ajena, a)),     // de quien no es puesto
		3: apunte(firma(m.k[3], otra)), // de una acción cambiada
		4: apunte("0x1234"),
		5: {Err: errors.New("está\napagado")},
		6: {}, // no sabe nada
		7: {Respuesta: Respuesta{[]Apunte{{ID: Texto(id), PorQue: "no me fío"}}}},
		8: apunte(firma(m.k[8], a)),
	}
	l, err := m.Asientos(ctx)
	ok(t, err)
	f := Buscar(v, nil, l, id, resumen, false)
	if f.Cuantas() != 2 || fmt.Sprint(f.Puestos()) != "[1 9]" {
		t.Fatalf("%v %q", f.Puestos(), f.PorQue)
	}
	for i, dice := range map[int]string{1: "no es de quien ocupa", 2: "no es de quien ocupa", 3: "no es de quien ocupa", 4: "no es de quien ocupa", 5: "no contesta: está apagado", 6: "no sabe nada", 7: "no me fío"} {
		if !strings.Contains(f.PorQue[i], dice) {
			t.Errorf("puesto %d: %s", i+1, f.PorQue[i])
		}
	}
	// Lo firmado en este ordenador también cuenta, y un relevo deja sin valor la firma del anterior.
	aqui := []Apunte{{ID: Texto(id), Firma: firma(m.k[4], a)}, {ID: Texto(id), Firma: firma(ajena, a)}}
	if f := Buscar(v, aqui, l, id, resumen, false); fmt.Sprint(f.Puestos()) != "[1 5 9]" {
		t.Fatal(f.Puestos())
	}
	ok(t, m.Sentar(ctx, 8, crypto.PubkeyToAddress(ajena.PublicKey)))
	l, err = m.Asientos(ctx)
	ok(t, err)
	if f := Buscar(v, nil, l, id, resumen, false); fmt.Sprint(f.Puestos()) != "[1]" {
		t.Fatal(f.Puestos())
	}
	// Una firma no es un veto.
	if f := Buscar(v, nil, l, id, cadena.ResumenDeVeto(m.red.CadenaID, common.HexToAddress(m.red.Contratos.Liquidador), id), true); f.Cuantas() != 0 {
		t.Fatal(f.Puestos())
	}
}
