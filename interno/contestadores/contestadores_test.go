//go:build pruebas

package contestadores

import (
	"colmena/interno/puerta/enlace"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"colmena/interno/cifrado"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func clave() *ecdsa.PrivateKey {
	k, err := crypto.GenerateKey()
	if err != nil {
		panic(err)
	}
	return k
}

func dir(k *ecdsa.PrivateKey) string { return sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) }

func claveX() string {
	k, _ := cifrado.NuevaClave()
	return sobre.B64.EncodeToString(k.PublicKey().Bytes())
}

func red() perfil.Red {
	r := perfil.Red{V: 1, Perfil: perfil.Perfiles["local"]}
	r.Contratos.Liquidador = "0x00000000000000000000000000000000000000AA"
	r.Contestadores = []perfil.Contestador{{Nodo: dir(clave()), ClaveX: claveX(), Responsable: "Pruebas, S.L.", Contacto: "pruebas@example.org", Pais: "ES"}}
	return r
}

func de(nombre string) tipos.Contestador {
	return tipos.Contestador{ClaveX: claveX(), Responsable: nombre, Contacto: "hola@example.org", Pais: "FR"}
}

func codigo(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Codigo
	}
	return fmt.Sprint(err)
}

func con(c tipos.Contestador, cuenta, nodo *ecdsa.PrivateKey) tipos.Contestador {
	c.Cuenta = dir(cuenta)
	c.FirmaCuenta, _ = sobre.FirmarTexto(cuenta, sobre.TextoCuenta(crypto.PubkeyToAddress(nodo.PublicKey)))
	return c
}

// Un anuncio solo vale si lo firma el equipo del que habla, es de esta red, no ha caducado y dice bien quién responde.
func TestAnuncio(t *testing.T) {
	r, ahora := red(), time.Now()
	yo, otro, cuenta := clave(), clave(), clave()
	s, err := Firmar(yo, r, con(de("Taller de Ana"), cuenta, yo), ahora)
	ok(t, err)
	a, err := Revisar(r, s, ahora.Add(Vale-time.Second))
	ok(t, err)
	if a.Nodo != dir(yo) || a.Quien() != dir(cuenta) || !a.Vigente(ahora.Add(Vale-time.Second)) || a.Vigente(ahora.Add(Vale)) {
		t.Fatalf("%+v", a)
	}
	// Los campos y su orden son del protocolo: otros programas los escriben igual.
	b, _ := sobre.B64.DecodeString(s.C)
	var campos []string
	for _, x := range strings.Split(string(b), `":`)[:10] {
		campos = append(campos, x[strings.LastIndex(x, `"`)+1:])
	}
	if fmt.Sprint(campos) != "[v red nodo cuenta firma_cuenta clave_x responsable contacto pais ms]" {
		t.Fatal(campos)
	}
	firmar := func(k *ecdsa.PrivateKey, cambiar func(*tipos.Contestador)) tipos.Sobre {
		c := con(de("Taller de Ana"), cuenta, yo)
		c.V, c.Red, c.Nodo, c.Ms = 1, strings.ToLower(r.Contratos.Liquidador), dir(yo), ahora.UnixMilli()
		cambiar(&c)
		s, _ := sobre.Cerrar(k, tipos.TContestador, c)
		return s
	}
	nada := func(*tipos.Contestador) {}
	de6 := firmar(yo, nada)
	de6.T = tipos.TSilla
	for nombre, x := range map[string]struct {
		s tipos.Sobre
		q string
	}{
		"suplantación: habla de otro equipo": {firmar(otro, nada), "firma"},
		"otro tipo de mensaje":               {de6, "mensaje"},
		"otra red":                           {firmar(yo, func(c *tipos.Contestador) { c.Red = dir(otro) }), "otra_red"},
		"caducado":                           {firmar(yo, func(c *tipos.Contestador) { c.Ms = ahora.Add(-Vale).UnixMilli() }), "caducado"},
		"de mañana":                          {firmar(yo, func(c *tipos.Contestador) { c.Ms = ahora.Add(time.Hour).UnixMilli() }), "hora"},
		"cuenta ajena":                       {firmar(yo, func(c *tipos.Contestador) { c.Cuenta = dir(otro) }), "cuenta"},
		"cuenta sin firma":                   {firmar(yo, func(c *tipos.Contestador) { c.FirmaCuenta = "" }), "cuenta"},
		"sin nombre":                         {firmar(yo, func(c *tipos.Contestador) { c.Responsable = " " }), "datos"},
		"sin contacto":                       {firmar(yo, func(c *tipos.Contestador) { c.Contacto = "" }), "datos"},
		"país mal escrito":                   {firmar(yo, func(c *tipos.Contestador) { c.Pais = "es" }), "datos"},
		"letras que no se ven":               {firmar(yo, func(c *tipos.Contestador) { c.Responsable = "Pruebas\u202e, S.L." }), "datos"},
		"letras de dos alfabetos":            {firmar(yo, func(c *tipos.Contestador) { c.Responsable = "Pru\u0435bas, S.L." }), "datos"},
		"clave corta":                        {firmar(yo, func(c *tipos.Contestador) { c.ClaveX = "AAAA" }), "clave_x"},
		"clave que no protege nada":          {firmar(yo, func(c *tipos.Contestador) { c.ClaveX = strings.Repeat("A", 43) }), "clave_x"},
		"puerta que no lo es":                {firmar(yo, func(c *tipos.Contestador) { c.Puertas = []string{"file:///etc/passwd"} }), "puertas"},
		"demasiadas puertas":                 {firmar(yo, func(c *tipos.Contestador) { c.Puertas = make([]string, MaxPuertas+1) }), "puertas"},
		"otra versión":                       {firmar(yo, func(c *tipos.Contestador) { c.V = 2 }), "forma"},
		"demasiado grande":                   {firmar(yo, func(c *tipos.Contestador) { c.Contacto = strings.Repeat("a", 5000) }), "tamano"},
		"la firma de otro mensaje del mismo equipo": {tipos.Sobre{T: tipos.TContestador, C: s.C, F: firmar(yo, func(c *tipos.Contestador) { c.Ms++ }).F}, "firma"},
	} {
		if _, err := Revisar(r, x.s, ahora); codigo(err) != x.q {
			t.Errorf("%s: %v (%s)", nombre, err, codigo(err))
		}
	}
	// Fuera de la red de pruebas local, una puerta tiene que ser de internet y con cifrado.
	r.Perfil = perfil.Perfiles["definitivo"]
	for _, u := range []string{"http://1.2.3.4", "https://127.0.0.1", "https://192.168.1.4", "https://casa.local"} {
		if _, err := Revisar(r, firmar(yo, func(c *tipos.Contestador) { c.Puertas = []string{u} }), ahora); codigo(err) != "puertas" {
			t.Errorf("%s: %v", u, err)
		}
	}
	if _, err := Revisar(r, firmar(yo, func(c *tipos.Contestador) { c.Puertas = []string{"https://puerta.ejemplo.org"} }), ahora); err != nil {
		t.Error(err)
	}
	// En una prueba cerrada, solo las cuentas de su lista.
	r.Perfil, r.CuentasAdmitidas = perfil.Perfiles["ensayo-cerrado"], []string{dir(otro)}
	if _, err := Revisar(r, firmar(yo, nada), ahora); codigo(err) != "cerrada" {
		t.Error(err)
	}
}

// mundo con un reloj que mueve la prueba.
type mundo struct {
	r     perfil.Red
	ahora time.Time
	mu    sync.Mutex
	en    map[string]bool
	sem   map[string]uint32
	leido int
}

func (m *mundo) lista(t Topes) *Lista {
	return NuevaLista(Config{Red: m.r, Topes: &t, Ahora: func() time.Time { return m.ahora }, EnLinea: func(n string) bool { return m.en[n] },
		Semanas: func(_ context.Context, c common.Address) (uint32, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.leido++
			return m.sem[sobre.Dir(c)], nil
		}})
}

func (m *mundo) firmar(k *ecdsa.PrivateKey, c tipos.Contestador) tipos.Sobre {
	s, err := Firmar(k, m.r, c, m.ahora)
	if err != nil {
		panic(err)
	}
	return s
}

// El más nuevo sustituye al anterior, lo caducado deja de valer y nadie renueva por otro.
func TestListaRenuevaYCaduca(t *testing.T) {
	m := &mundo{r: red(), ahora: time.Now(), en: map[string]bool{}}
	l, k, ctx := m.lista(TopesNormales), clave(), context.Background()
	uno := m.firmar(k, de("Taller de Ana"))
	if n, err := l.Poner(ctx, uno, "red a"); err != nil || !n || !l.Esta(dir(k)) || l.DeFiar(dir(k)) {
		t.Fatal(n, err)
	}
	if n, err := l.Poner(ctx, uno, "red b"); err != nil || n {
		t.Fatal("repetirlo no cambia nada:", n, err)
	}
	m.ahora = m.ahora.Add(Renovar)
	dos := m.firmar(k, de("Taller de Ana y Luis"))
	if n, err := l.Poner(ctx, dos, "red a"); err != nil || !n {
		t.Fatal(n, err)
	}
	if _, err := l.Poner(ctx, uno, "red a"); codigo(err) != "viejo" {
		t.Fatal(err)
	}
	v := l.Ver(func(string) (bool, *int) { return false, nil }).Contestadores
	if len(v) != 2 || *v[0].Sobre != dos || v[0].Desde != m.ahora.Add(-Renovar).UnixMilli() || v[1].Sobre != nil || v[1].Nodo != m.r.Contestadores[0].Nodo {
		t.Fatalf("%+v", v)
	}
	m.ahora = m.ahora.Add(Vale)
	if l.Esta(dir(k)) || l.Numero() != 0 || len(l.Ver(func(string) (bool, *int) { return false, nil }).Contestadores) != 1 {
		t.Fatal("ya ha caducado")
	}
	if l.limpiar(); len(l.m) != 0 {
		t.Fatal("no se olvida")
	}
	if !l.Esta(m.r.Contestadores[0].Nodo) || !l.DeFiar(m.r.Contestadores[0].Nodo) {
		t.Fatal("a los de red.json no les hace falta anuncio")
	}
}

// Mil anuncios falsos, desde una red, desde una puerta tramposa y desde muchas redes: siempre queda sitio para quien contesta de verdad y para
// quien ya tiene trabajo pagado.
func TestMilAnunciosFalsos(t *testing.T) {
	m := &mundo{r: red(), ahora: time.Now(), en: map[string]bool{}, sem: map[string]uint32{}}
	topes := TopesNormales
	l, ctx := m.lista(topes), context.Background()
	viene := func(origen string, conCuenta bool) (string, error) {
		k := clave()
		c := de("Falso")
		if conCuenta {
			c = con(c, clave(), k)
		}
		_, err := l.Poner(ctx, m.firmar(k, c), origen)
		return dir(k), err
	}
	for range 1000 {
		viene("198.51.100.0/24", false)
	}
	if n := l.Numero(); n != topes.PorRed {
		t.Fatalf("desde una sola red han entrado %d", n)
	}
	for range 1000 {
		viene("puerta http://tramposa", false)
	}
	if n := l.Numero(); n != topes.PorRed+topes.PorPuerta {
		t.Fatalf("con una puerta tramposa hay %d", n)
	}
	honrado, err := viene("192.0.2.0/24", false)
	ok(t, err)
	m.en[honrado] = true
	for i := range 1000 { // muchas redes distintas
		viene(fmt.Sprintf("10.%d.%d.0/24", i/200, i%200), true)
	}
	if n := l.Numero(); n != topes.Nuevos {
		t.Fatalf("los nuevos ocupan %d sitios", n)
	}
	if !l.Esta(honrado) {
		t.Fatal("lo falso ha echado a quien está conectado")
	}
	if m.leido > lecturasSeguidas { // el reloj no se ha movido: no hay más
		t.Fatalf("mil cuentas inventadas han hecho leer la cadena %d veces", m.leido)
	}
	// Llega otro de verdad cuando está lleno: entra, y sale uno de los que no están conectados.
	m.ahora = m.ahora.Add(2 * tregua)
	otro, err := viene("203.0.113.0/24", false)
	ok(t, err)
	m.en[otro] = true
	if !l.Esta(otro) || !l.Esta(honrado) || l.Numero() != topes.Nuevos {
		t.Fatal(l.Numero())
	}
	if max := l.de("puerta http://tramposa", false); max > 2 {
		t.Fatal("la puerta tramposa conserva", max)
	}
	// Los últimos sitios son de quien tiene trabajo pagado, y tampoco una sola cuenta puede con todos.
	veterana := clave()
	m.sem[dir(veterana)] = 3
	m.ahora = m.ahora.Add(10 * time.Second)
	pone := func() error {
		m.ahora = m.ahora.Add(time.Second)
		k := clave()
		_, err := l.Poner(ctx, m.firmar(k, con(de("Veterana"), veterana, k)), "198.51.100.0/24")
		if err == nil && !l.DeFiar(dir(k)) {
			t.Fatal("tiene trabajo pagado y no consta")
		}
		return err
	}
	for i := range topes.PorCuenta {
		if err := pone(); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := pone(); codigo(err) != "por_cuenta" {
		t.Fatal(err)
	}
	if n := l.Numero(); n != topes.Nuevos+topes.PorCuenta {
		t.Fatal(n)
	}
	for l.Numero() < topes.Todos { // otras cuentas veteranas llenan lo demás
		c := clave()
		m.sem[dir(c)] = 1
		m.ahora = m.ahora.Add(10 * time.Second)
		k := clave()
		if _, err := l.Poner(ctx, m.firmar(k, con(de("Otra"), c, k)), "red de "+dir(c)); err != nil {
			t.Fatal(l.Numero(), err)
		}
	}
	if _, err := viene("192.0.78.0/24", false); err != nil { // sigue habiendo reparto entre los nuevos
		t.Fatal(err)
	}
	if n := l.Numero(); n != topes.Todos {
		t.Fatal(n)
	}
}

// Aunque alguien tenga conectados de verdad a todos los suyos, al llenarse pierde sitio quien más ocupa. Solo si ya hay uno de cada sitio se
// dice que no cabe nadie más.
func TestLlenaDeConectados(t *testing.T) {
	m := &mundo{r: red(), ahora: time.Now(), en: map[string]bool{}}
	l, ctx := m.lista(Topes{Nuevos: 10, Todos: 12, PorRed: 8, PorPuerta: 9, PorCuenta: 2}), context.Background()
	viene := func(origen string) error {
		k := clave()
		m.en[dir(k)] = true
		_, err := l.Poner(ctx, m.firmar(k, de("Alguien")), origen)
		return err
	}
	for range 12 {
		viene("puerta http://tramposa")
	}
	m.ahora = m.ahora.Add(2 * tregua)
	for i := range 9 {
		if err := viene(fmt.Sprintf("red %d", i)); err != nil {
			t.Fatal(i, err)
		}
		if n := l.de("puerta http://tramposa", false); n != min(9, 9-i) {
			t.Fatal(i, n)
		}
	}
	if err := viene("red 99"); codigo(err) != "lista_llena" || l.Numero() != 10 {
		t.Fatal(err, l.Numero())
	}
}

// Una cuenta con trabajo pagado y una sola conexión no llenan la lista anunciando equipos sin cuenta y renovándolos después con ella. Tampoco lo
// hace un servidor que enseña equipos y los trae luego él mismo. Aunque llenen la lista muchas cuentas con trabajo pagado, entra alguien que acaba
// de llegar y entra otra cuenta con trabajo.
func TestNadieLlenaLaListaConRodeos(t *testing.T) {
	m := &mundo{r: red(), ahora: time.Now(), en: map[string]bool{}, sem: map[string]uint32{}}
	l, ctx, topes := m.lista(TopesNormales), context.Background(), TopesNormales
	pasa := func() { m.ahora = m.ahora.Add(200 * time.Millisecond) }
	cuantos := func(cuenta string) (n int) { return l.deCuenta(cuenta, "") }
	honrado := clave()
	_, err := l.Poner(ctx, m.firmar(honrado, de("Taller de Ana")), "192.0.2.0/24")
	ok(t, err)
	m.en[dir(honrado)] = true
	mala := clave()
	m.sem[dir(mala)] = 1
	const una = "198.51.100.0/24"
	for i := range 700 {
		k, c := clave(), de("Falso")
		m.en[dir(k)] = true
		origen := una
		if i%2 == 1 { // o primero como copiado de su puerta, y después en persona
			origen = origenDePuerta + "malo.example"
		}
		pasa()
		l.Poner(ctx, m.firmar(k, c), origen)
		pasa()
		l.Poner(ctx, m.firmar(k, con(c, mala, k)), una)
	}
	if n := cuantos(dir(mala)); n != topes.PorCuenta {
		t.Fatalf("una cuenta tiene %d equipos y el tope es %d", n, topes.PorCuenta)
	}
	if n := l.Numero(); n > 1+topes.PorCuenta+topes.PorRed+topes.PorPuerta || l.de(una, false) > topes.PorRed || l.de(una, true) > topes.PorRedPago {
		t.Fatalf("entre un servidor y una conexión han metido %d: %d nuevos y %d con trabajo", n, l.de(una, false), l.de(una, true))
	}
	// Muchas cuentas con trabajo pagado, cada una con todos los equipos que puede, conectados y desde sitios distintos.
	for i := range 60 {
		k := clave()
		m.sem[dir(k)] = 1
		for range topes.PorCuenta {
			m.ahora = m.ahora.Add(2 * time.Second)
			n := clave()
			m.en[dir(n)] = true
			l.Poner(ctx, m.firmar(n, con(de("Otra"), k, n)), fmt.Sprintf("10.1.%d.0/24", i))
		}
	}
	for i := range 400 {
		k := clave()
		m.en[dir(k)] = true
		l.Poner(ctx, m.firmar(k, de("Falso")), fmt.Sprintf("10.2.%d.0/24", i%100))
	}
	if n, p := l.Numero(), l.Numero()-l.nuevos(); n != topes.Todos || p > topes.Todos-topes.Reserva {
		t.Fatalf("hay %d, y %d con trabajo pagado", n, p)
	}
	m.ahora = m.ahora.Add(2 * tregua)
	for i := range 40 { // honrados, cada uno desde su casa: la mitad nuevos y la mitad con trabajo pagado
		m.ahora = m.ahora.Add(2 * time.Second)
		k, c := clave(), de("Honrado")
		if i%2 == 0 {
			v := clave()
			m.sem[dir(v)] = 40
			c = con(c, v, k)
		}
		if _, err := l.Poner(ctx, m.firmar(k, c), fmt.Sprintf("10.3.%d.0/24", i)); err != nil || l.DeFiar(dir(k)) != (i%2 == 0) {
			t.Fatal(i, err)
		}
		m.en[dir(k)] = true
	}
	if !l.Esta(dir(honrado)) || l.Numero() != topes.Todos {
		t.Fatal("han echado a quien estaba conectado:", l.Numero())
	}
	// Cambiar de cuenta cuando la nueva ya no admite más deja el anuncio de antes.
	l = m.lista(TopesNormales)
	k := clave()
	uno, dos := clave(), clave()
	m.sem[dir(uno)], m.sem[dir(dos)] = 1, 1
	_, err = l.Poner(ctx, m.firmar(k, con(de("Casa"), uno, k)), "10.4.0.0/24")
	ok(t, err)
	for range topes.PorCuenta {
		pasa()
		n := clave()
		_, err = l.Poner(ctx, m.firmar(n, con(de("Lleno"), dos, n)), "10.5.0.0/24")
		ok(t, err)
	}
	pasa()
	if _, err := l.Poner(ctx, m.firmar(k, con(de("Casa"), dos, k)), "10.4.0.0/24"); codigo(err) != "por_cuenta" || l.m[dir(k)].a.Cuenta != dir(uno) || cuantos(dir(dos)) != topes.PorCuenta {
		t.Fatal(err, cuantos(dir(dos)))
	}
}

// A quien tiene trabajo pagado se le reconoce aunque otro mande anuncios con cuentas inventadas sin parar, aunque su anuncio llegara antes copiado
// de otra puerta y aunque al llegar no quedaran lecturas de la cadena.
func TestSeReconoceAQuienTieneTrabajo(t *testing.T) {
	m := &mundo{r: red(), ahora: time.Now(), en: map[string]bool{}, sem: map[string]uint32{}}
	l, ctx := m.lista(TopesNormales), context.Background()
	veterana := func(origen string) string {
		t.Helper()
		v, k := clave(), clave()
		m.sem[dir(v)] = 30
		_, err := l.Poner(ctx, m.firmar(k, con(de("Veterana"), v, k)), origen)
		ok(t, err)
		return dir(k)
	}
	for i := range 60 { // una hora: cada minuto llega una distinta y, entre medias, uno solo manda veinte falsos
		for range 20 {
			m.ahora = m.ahora.Add(3 * time.Second)
			k := clave()
			l.Poner(ctx, m.firmar(k, con(de("Falso"), clave(), k)), "198.51.100.0/24")
		}
		if n := veterana(fmt.Sprintf("10.0.%d.0/24", i)); !l.DeFiar(n) {
			t.Fatal("la toma por nueva:", i)
		}
	}
	if m.leido > 60+lecturasPorRed+12 {
		t.Fatal("un solo sitio ha hecho leer la cadena", m.leido-60, "veces")
	}
	// Copiada antes de otra puerta, y ahora la trae ella.
	v, k := clave(), clave()
	m.sem[dir(v)] = 30
	s := m.firmar(k, con(de("Veterana"), v, k))
	_, err := l.Poner(ctx, s, origenDePuerta+"otra.example")
	ok(t, err)
	if l.DeFiar(dir(k)) {
		t.Fatal("de los copiados no se mira al llegar")
	}
	if n, err := l.Poner(ctx, s, "192.0.2.0/24"); n || err != nil || !l.DeFiar(dir(k)) || l.m[dir(k)].origen != "192.0.2.0/24" {
		t.Fatal(n, err)
	}
	// Desde muchos sitios a la vez sí se gastan las lecturas de todos: entonces entra como nueva y se la reconoce un rato después.
	for i := range 200 {
		k := clave()
		l.Poner(ctx, m.firmar(k, con(de("Falso"), clave(), k)), fmt.Sprintf("10.7.%d.0/24", i))
	}
	n := veterana("192.0.77.0/24")
	if m.en[n] = true; l.DeFiar(n) {
		t.Fatal("no quedaban lecturas")
	}
	for i := 0; !l.DeFiar(n); i++ {
		if i > 30 {
			t.Fatal("no se la reconoce nunca")
		}
		m.ahora = m.ahora.Add(time.Minute)
		l.mirarPendientes(ctx)
	}
}

// Muchas direcciones de un mismo servidor cuentan como una. Con la lista de puertas llena entran las que llegan después, y a quien pregunta se le
// dicen unas cuantas al azar, nunca siempre las mismas.
func TestUnServidorNoTapaALasDemasPuertas(t *testing.T) {
	l := NuevaLista(Config{Red: red()})
	visitas := 0
	malo := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { visitas++ }))
	defer malo.Close()
	for i := range 20 {
		l.Presentada(fmt.Sprintf("%s/%d", malo.URL, i), "x")
		time.Sleep(5 * time.Millisecond)
	}
	if visitas != 0 {
		t.Fatal("se ha visitado una dirección con carpeta")
	}
	entran := 0
	for i := range 500 {
		if l.recordar(fmt.Sprintf("https://%03d.malo.example", i), "8.8.4.0/24") {
			entran++
		}
	}
	if entran != porServidor {
		t.Fatal("de un solo servidor entran", entran)
	}
	for i := range 2 * maxPuertas {
		if !l.recordar(fmt.Sprintf("https://puerta-%d.example", i), fmt.Sprintf("servidor %d", i)) {
			t.Fatal("no entra la", i)
		}
	}
	l.recordar("https://nueva.example", "nueva")
	malas := 0
	for u, x := range l.dichas {
		if x.servidor == "8.8.4.0/24" {
			malas++
		}
		if _, viva := l.vivas[u]; !viva {
			t.Fatal(u)
		}
	}
	if len(l.dichas) != maxPuertas || malas > 1 || l.dichas["https://nueva.example"] == nil {
		t.Fatalf("recuerda %d, %d del mismo servidor", len(l.dichas), malas)
	}
	vistas := map[string]bool{}
	for range 60 {
		us := l.Puertas()
		if len(us) != maxDecir {
			t.Fatal(len(us))
		}
		for _, u := range us {
			vistas[u] = true
		}
	}
	if len(vistas) != maxPuertas {
		t.Fatalf("en 60 veces se han dicho %d de %d", len(vistas), maxPuertas)
	}
}

// puertaFalsa contesta lo que se le diga en /v1/contestadores.
type puertaFalsa struct {
	*httptest.Server
	mu    sync.Mutex
	r     Respuesta
	n     int
	mal   bool
	tarda time.Duration
}

func nuevaPuerta(t *testing.T) *puertaFalsa {
	p := &puertaFalsa{r: Respuesta{Contestadores: []Vista{}, Puertas: []string{}}}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(p.tarda)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.n++
		if p.mal || r.URL.Path != "/v1/contestadores" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		json.NewEncoder(w).Encode(p.r)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *puertaFalsa) enseña(vs ...Vista) { p.mu.Lock(); p.r.Contestadores = vs; p.mu.Unlock() }

func vista(s tipos.Sobre, en bool, desde time.Time) Vista {
	cero := 0
	return Vista{Sobre: &s, EnLinea: en, Espera: &cero, Desde: desde.UnixMilli()}
}

func nombres(l []Responsable) (r []string) {
	for _, x := range l {
		r = append(r, x.Nombre)
	}
	return r
}

// Una puerta puede callarse a un equipo, pero no inventarlo ni cambiarle la clave: basta con que otra lo enseñe.
func TestLaGuiaNoSeFiaDeLasPuertas(t *testing.T) {
	r, ahora, ana, luis := red(), time.Now(), clave(), clave()
	buena, tramposa := nuevaPuerta(t), nuevaPuerta(t)
	r.Puertas = []string{buena.URL, tramposa.URL}
	bueno := de("Taller de Ana")
	s, err := Firmar(ana, r, bueno, ahora)
	ok(t, err)
	// La tramposa enseña a Ana con la clave de la tramposa, firmado por la tramposa y sin firmar.
	falso := bueno
	falso.ClaveX, falso.V, falso.Red, falso.Nodo, falso.Ms = claveX(), 1, strings.ToLower(r.Contratos.Liquidador), dir(ana), ahora.UnixMilli()+5
	f, _ := sobre.Cerrar(luis, tipos.TContestador, falso)
	g := s
	g.C = f.C
	tramposa.enseña(vista(f, true, ahora.Add(-1000*time.Hour)), vista(g, true, ahora.Add(-1000*time.Hour)))
	buena.enseña(vista(s, true, ahora.Add(-time.Hour)))
	gu := NuevaGuia(ConfigGuia{Red: r})
	ok(t, gu.Mirar(context.Background()))
	l := gu.Responsables()
	if fmt.Sprint(nombres(l)) != "[Pruebas, S.L. Taller de Ana]" || !l[1].EnLinea || l[1].DeRed || l[0].EnLinea || l[1].equipos[0].ClaveX != bueno.ClaveX || l[1].Codigo() == "" || l[0].Codigo() != "" {
		t.Fatalf("%+v", l)
	}
	if !gu.Contesta(dir(ana)) || gu.Contesta(dir(luis)) || !gu.Contesta(strings.ToUpper(r.Contestadores[0].Nodo)) {
		t.Fatal("contesta quien se ha anunciado")
	}
}

// Quien se pone el nombre de otro no recibe lo que era para él, y se avisa. Quien cambia de nombre o de contacto tiene que volver a ser
// elegido.
func TestElegirYSuplantar(t *testing.T) {
	r, ahora, ctx := red(), time.Now(), context.Background()
	p, q := nuevaPuerta(t), nuevaPuerta(t)
	r.Puertas = []string{p.URL, q.URL}
	cuenta, a1, a2, copia, ladron := clave(), clave(), clave(), clave(), clave()
	firmar := func(k *ecdsa.PrivateKey, c tipos.Contestador, t0 time.Time) tipos.Sobre {
		s, err := Firmar(k, r, c, t0)
		ok(t, err)
		return s
	}
	ana := de("Taller de Ana")
	vs := []Vista{vista(firmar(a1, con(ana, cuenta, a1), ahora), true, ahora.Add(-240*time.Hour)), vista(firmar(a2, con(ana, cuenta, a2), ahora), false, ahora.Add(-time.Hour)),
		vista(firmar(copia, de("TALLER  de Aná"[:7]+"de Aná"), ahora), true, ahora.Add(-time.Hour)), vista(firmar(ladron, de("Pruebas S.L"), ahora), true, ahora.Add(-300*time.Hour))}
	p.enseña(vs...)
	q.enseña(vs...)
	datos := t.TempDir()
	g := NuevaGuia(ConfigGuia{Red: r, Datos: datos})
	ok(t, g.Mirar(ctx))
	l := g.Responsables()
	por := map[string]Responsable{}
	for _, x := range l {
		por[x.Nombre] = x
	}
	// Se marcan los dos que se confunden, menos el que viene en red.json: desde aquí no se sabe cuál es el bueno.
	if len(l) != 4 || !por["Pruebas S.L"].Parecido || !por["TALLER de Aná"].Parecido || !por["Taller de Ana"].Parecido || por["Pruebas, S.L."].Parecido || por["Taller de Ana"].Equipos != 2 {
		t.Fatalf("%+v", l)
	}
	if _, si := g.Elegido(); si || g.HaElegido() != nil {
		t.Fatal("nadie ha elegido todavía")
	}
	if _, err := g.Elegir("0x00"); err == nil {
		t.Fatal("no existe")
	}
	el, err := g.Elegir(por["Taller de Ana"].ID)
	ok(t, err)
	if s := g.Suyos(el); len(s) != 2 || s[0].Nodo != dir(a1) {
		t.Fatalf("primero el que está conectado: %+v", s)
	}
	for _, x := range g.Responsables() { // a quien ya eligió, no: la persona sabe quién es
		if x.Parecido != (x.Nombre == "Pruebas S.L" || x.Nombre == "TALLER de Aná") {
			t.Fatalf("%+v", x)
		}
	}
	// Otro día, con todas las puertas apagadas, se sabe a quién se eligió y con qué clave.
	p.mal, q.mal = true, true
	g = NuevaGuia(ConfigGuia{Red: r, Datos: datos})
	if g.Mirar(ctx) == nil {
		t.Fatal("no contesta nadie")
	}
	if x, si := g.Elegido(); !si || x.ID != el.ID || len(g.Suyos(x)) != 2 {
		t.Fatalf("%v %+v", si, x)
	}
	// Con la misma cuenta y otro contacto ya no es lo que se aceptó.
	p.mal, q.mal = false, false
	ana.Contacto = "otro@example.org"
	vs[0], vs[1] = vista(firmar(a1, con(ana, cuenta, a1), ahora.Add(time.Second)), true, ahora), vista(firmar(a2, con(ana, cuenta, a2), ahora.Add(time.Second)), true, ahora)
	p.enseña(vs...)
	q.enseña(vs...)
	ok(t, g.Mirar(ctx))
	if x, si := g.Elegido(); si || g.HaElegido() == nil {
		t.Fatalf("ha cambiado de contacto y sigue elegido: %+v", x)
	}
	_, err = g.Elegir("")
	ok(t, err)
	if g.HaElegido() != nil {
		t.Fatal("se quería olvidar")
	}
}

// Con dos programas abiertos en la misma carpeta (la consola y el puente, o la app), manda lo último que dijo la persona. Mirar las puertas o
// apuntar cuáles sirven no lo cambia nunca, y el otro programa se entera antes de cada pregunta aunque no conozca a quien se ha elegido.
func TestDosProgramasNoSePisanLoElegido(t *testing.T) {
	r, ahora, ctx := red(), time.Now(), context.Background()
	p := nuevaPuerta(t)
	r.Puertas = []string{p.URL}
	firmar := func(n string) Vista {
		s, err := Firmar(clave(), r, de(n), ahora)
		ok(t, err)
		return vista(s, true, ahora)
	}
	ana, luis := firmar("Taller de Ana"), firmar("Casa de Luis")
	p.enseña(ana)
	datos := t.TempDir()
	abrir := func() *Guia { return NuevaGuia(ConfigGuia{Red: r, Datos: datos}) }
	elegir := func(g *Guia, n string) {
		t.Helper()
		for _, x := range g.Responsables() {
			if x.Nombre == n {
				_, err := g.Elegir(x.ID)
				ok(t, err)
				return
			}
		}
		t.Fatal("no conoce a", n)
	}
	es := func(que string, g *Guia, n string) {
		t.Helper()
		h := g.HaElegido()
		if n == "" && h != nil || n != "" && (h == nil || h.Nombre != n) {
			t.Fatalf("%s: %+v, y era «%s»", que, h, n)
		}
	}
	puente, antes := abrir(), abrir() // antes: abierto cuando aún no había elegido a nadie
	ok(t, puente.Mirar(ctx))
	elegir(puente, "Taller de Ana")
	consola := abrir()
	p.enseña(ana, luis)
	ok(t, consola.Mirar(ctx))
	elegir(consola, "Casa de Luis")
	p.enseña(ana) // el puente no llega a ver a Luis en ninguna puerta
	ok(t, puente.Mirar(ctx))
	ok(t, antes.Mirar(ctx))
	antes.Sirvieron([]string{p.URL})
	es("en el disco", abrir(), "Casa de Luis")
	es("en el puente", puente, "Casa de Luis")
	es("en el que se abrió antes", antes, "Casa de Luis")
	if x, si := puente.Elegido(); !si || x.Nombre != "Casa de Luis" || len(puente.Suyos(x)) != 1 {
		t.Fatalf("el puente no sabe cómo llegar a Luis: %+v", x)
	}
	// Los dos escribiendo sin parar mientras la persona cambia: queda lo último que dijo.
	var g sync.WaitGroup
	for _, x := range []*Guia{puente, antes, abrir()} {
		g.Go(func() {
			for range 40 {
				x.Sirvieron([]string{p.URL})
			}
		})
	}
	elegir(consola, "Taller de Ana")
	elegir(consola, "Casa de Luis")
	_, err := consola.Elegir("")
	ok(t, err)
	g.Wait()
	es("tras olvidar", abrir(), "")
	es("tras olvidar, en el puente", puente, "")
}

// Lo que diga un solo servidor de cuánto hace que conoce a alguien no cuenta: hace falta más de la mitad de los que han contestado.
func TestDesdeCuando(t *testing.T) {
	e := &equipo{desde: map[string]int64{"a": 1}}
	if e.conocido(1) != 0 || e.conocido(6) != 0 {
		t.Fatal("solo hay uno que lo diga")
	}
	e.desde["b"], e.desde["c"] = 500, 600
	for n, es := range map[int]int64{3: 500, 4: 600, 5: 600, 6: 0} {
		if e.conocido(n) != es {
			t.Fatal(n, e.conocido(n))
		}
	}
}

// Un ladrón copia nombre, contacto y país. Su puerta enseña el suyo a quien pregunta, dice que lo conoce desde 2020 y se lo calla a las demás. No
// sale antes que la de verdad ni sin marca, y a ella no se le quita la antigüedad.
func TestElAvisoNoSeVuelveContraElBueno(t *testing.T) {
	r, ahora, ana, ladron := red(), time.Now(), clave(), clave()
	datos := de("Taller de Ana")
	s, err := Firmar(ana, r, datos, ahora)
	ok(t, err)
	datos.ClaveX = claveX()
	f, err := Firmar(ladron, r, datos, ahora)
	ok(t, err)
	hace := ahora.Add(-240 * time.Hour)
	for range 5 {
		p := nuevaPuerta(t)
		p.enseña(vista(s, true, hace))
		r.Puertas = append(r.Puertas, p.URL)
	}
	mala := nuevaPuerta(t)
	mala.enseña(vista(s, true, ahora), vista(f, true, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)))
	g := NuevaGuia(ConfigGuia{Red: r, Anunciadas: func(context.Context) ([]string, error) { return []string{mala.URL}, nil }})
	ok(t, g.Mirar(context.Background()))
	l := g.Responsables()
	if len(l) != 3 || l[1].quien != dir(ana) || l[2].quien != dir(ladron) || l[1].Desde != hace.UnixMilli() || l[2].Desde != 0 || !l[1].Parecido || !l[2].Parecido {
		t.Fatalf("%+v", l)
	}
	_, err = g.Elegir(l[1].ID)
	ok(t, err)
	if l = g.Responsables(); l[1].Parecido || !l[2].Parecido || l[1].quien != dir(ana) {
		t.Fatalf("%+v", l)
	}
}

// Nombres que se leen igual: o no se admiten, o se marcan.
func TestNombresQueSeConfunden(t *testing.T) {
	for _, x := range [][2]string{{"Palsea", "PaIsea"}, {"Palsea", "PALSEA"}, {"Palsea", "Pa1sea"}, {"Palsea", "Pa|sea"}, {"Colmena", "Co\u13deMENA"}, {"Caja", "\u0421\u0430\u0458\u0430"}, {"Clínica", "Clínıca"},
		{"Marco", "rnarco"}, {"Wanda", "VVanda"}, {"Óscar", "0scar"}, {"Taller de Ana", "taller  DE-ana."[:6] + " DE-ana."}, {"\u0392\u0391\u03a1", "\u03b2\u03b1\u03c1"}} {
		a, b := Huellas(x[0]), Huellas(x[1])
		if err := Datos(x[1], "hola@example.org", "ES"); err != nil {
			t.Errorf("%q no se admite: %v", x[1], err)
		}
		if a[0] != b[0] && a[1] != b[1] {
			t.Errorf("%q no se confunde con %q: %q %q", x[1], x[0], a, b)
		}
	}
	for _, x := range [][2]string{{"Palsea", "Panacea"}, {"Taller de Ana", "Taller de Eva"}, {"Casa de Luis", "Casa de Luisa"}} {
		if a, b := Huellas(x[0]), Huellas(x[1]); a[0] == b[0] || a[1] == b[1] {
			t.Errorf("%q y %q no se parecen", x[0], x[1])
		}
	}
	for _, s := range []string{"Palsea\u3164", "\u1160Palsea", "Taller\uffa0de Ana", "Pal\ufe0fsea", "Pal\u034fsea", "\u2800Palsea", "Pal\u17b4sea", "Pal\u200bsea", "Pal\U000e0101sea"} {
		if Datos(s, "hola@example.org", "ES") == nil {
			t.Errorf("%q lleva letras que no se ven", s)
		}
	}
}

// Con doce puertas de nombre corriente caben el nombre, el contacto y la cuenta. Si no caben, se dicen menos puertas: no se queda sin anunciar.
func TestElAnuncioCabe(t *testing.T) {
	r := red()
	r.Perfil = perfil.Perfiles["definitivo"]
	k, cuenta := clave(), clave()
	c := con(tipos.Contestador{ClaveX: claveX(), Responsable: strings.Repeat("Asociación de vecinos ", 3)[:60], Contacto: strings.Repeat("a", 60) + "@example.org", Pais: "ES"}, cuenta, k)
	for i := range MaxPuertas {
		c.Puertas = append(c.Puertas, fmt.Sprintf("https://puerta-%02d.asociacion.example.org", i))
	}
	dice := func() int {
		s, err := Firmar(k, r, c, time.Now())
		ok(t, err)
		a, err := Revisar(r, s, time.Now())
		ok(t, err)
		return len(a.Puertas)
	}
	if n := dice(); n != MaxPuertas {
		t.Fatal("caben", n)
	}
	for i := range c.Puertas {
		c.Puertas[i] = fmt.Sprintf("https://%s.example.org", strings.Repeat(string(rune('a'+i)), 60)+"."+strings.Repeat("b", 60))
	}
	if n := dice(); n < 5 || n == MaxPuertas {
		t.Fatal("caben", n)
	}
}

// Si no queda ninguna puerta de red.json, se entra por las que ya sirvieron, por las que nombran las demás o por las del Registro.
func TestSinNingunaPuertaDeRedJson(t *testing.T) {
	r, ahora, ctx := red(), time.Now(), context.Background()
	muerta, primera, segunda, tercera, enCadena := nuevaPuerta(t), nuevaPuerta(t), nuevaPuerta(t), nuevaPuerta(t), nuevaPuerta(t)
	muerta.Close()
	r.Puertas = []string{muerta.URL}
	ana := de("Taller de Ana")
	ana.Puertas = []string{tercera.URL}
	s, err := Firmar(clave(), r, ana, ahora)
	ok(t, err)
	primera.r.Puertas = []string{segunda.URL, "file:///etc/passwd"}
	segunda.enseña(vista(s, false, ahora))
	datos := t.TempDir()
	leidas := 0
	g := NuevaGuia(ConfigGuia{Red: r, Datos: datos, Anunciadas: func(context.Context) ([]string, error) { leidas++; return []string{enCadena.URL}, nil }})
	g.Sirvieron([]string{primera.URL})
	ok(t, g.Mirar(ctx))
	l := g.Puertas()
	for _, u := range []string{primera.URL, segunda.URL, tercera.URL} {
		if !slices.Contains(l, u) {
			t.Fatalf("no conoce %s: %v", u, l)
		}
	}
	if len(g.Responsables()) != 2 {
		t.Fatalf("%+v", g.Responsables())
	}
	id := g.Responsables()[1]
	if q := g.PuertasDe(id.equipos[0].Nodo); fmt.Sprint(q) != fmt.Sprint([]string{tercera.URL}) {
		t.Fatal("manda lo que dice el equipo con su firma:", q)
	}
	if l[0] != primera.URL {
		t.Fatal("la primera que se prueba es la que ya sirvió:", l)
	}
	// Otro ordenador que solo tiene red.json, con su puerta apagada, y la cadena.
	enCadena.enseña(vista(s, true, ahora))
	g = NuevaGuia(ConfigGuia{Red: r, Anunciadas: func(context.Context) ([]string, error) { leidas++; return []string{enCadena.URL}, nil }})
	ok(t, g.Mirar(ctx))
	if len(g.Responsables()) != 2 || leidas == 0 {
		t.Fatalf("%+v", g.Responsables())
	}
	// Y sin nada de nada, se dice.
	if NuevaGuia(ConfigGuia{Red: r}).Mirar(ctx) == nil {
		t.Fatal("no contesta nadie")
	}
	if u := g.PuertasDe(r.Contestadores[0].Nodo); !slices.Contains(u, muerta.URL) {
		t.Fatal("un equipo de red.json que no dice nada se busca en las de red.json:", u)
	}
}

// Si todas las puertas de red.json se callan a un equipo y a las demás puertas, el contrato Registro da otras, y basta con una.
func TestSiSeCallanTodasLasDeRedJson(t *testing.T) {
	r, ahora := red(), time.Now()
	otra := nuevaPuerta(t)
	for range 12 {
		r.Puertas = append(r.Puertas, nuevaPuerta(t).URL)
	}
	s, err := Firmar(clave(), r, de("Taller de Ana"), ahora)
	ok(t, err)
	otra.enseña(vista(s, true, ahora))
	g := NuevaGuia(ConfigGuia{Red: r, Anunciadas: func(context.Context) ([]string, error) { return []string{otra.URL}, nil }})
	ok(t, g.Mirar(context.Background()))
	if fmt.Sprint(nombres(g.Responsables())) != "[Pruebas, S.L. Taller de Ana]" {
		t.Fatal(nombres(g.Responsables()))
	}
}

// Unas pocas puertas que enseñan cientos de equipos falsos solo se quitan el sitio a sí mismas: los que enseñan las demás se conocen igual y
// salen entre los primeros.
func TestLosFalsosNoTapanALosDemas(t *testing.T) {
	r, ahora, ctx := red(), time.Now(), context.Background()
	mil := []string{}
	for i := range 4 {
		p, vs := nuevaPuerta(t), []Vista{}
		for j := range 40 {
			s, err := Firmar(clave(), r, de(fmt.Sprintf("Equipo %d de %d", j, i)), ahora)
			ok(t, err)
			vs = append(vs, vista(s, true, ahora.Add(-2000*time.Hour)))
		}
		for j := range 400 {
			mil = append(mil, fmt.Sprintf("https://puerta-%d-%d.example", i, j))
		}
		p.enseña(vs...)
		p.r.Puertas = mil[len(mil)-400:]
		r.Puertas = append(r.Puertas, p.URL)
	}
	buena := nuevaPuerta(t)
	buena.tarda = 150 * time.Millisecond // contesta la última
	r.Puertas = append(r.Puertas, buena.URL)
	var suyos []Vista
	for _, n := range []string{"Taller de Ana", "Casa de Luis"} {
		s, err := Firmar(clave(), r, de(n), ahora)
		ok(t, err)
		suyos = append(suyos, vista(s, true, ahora.Add(-time.Hour)))
	}
	buena.enseña(suyos...)
	g := NuevaGuia(ConfigGuia{Red: r, Max: 100, Datos: t.TempDir()})
	donde := func(n string) int {
		return slices.IndexFunc(g.Responsables(), func(x Responsable) bool { return x.Nombre == n })
	}
	ok(t, g.Mirar(ctx))
	if a, l := donde("Taller de Ana"), donde("Casa de Luis"); a < 0 || l < 0 || max(a, l) >= Caben || len(g.equipos) != 100 {
		t.Fatal(a, l, len(g.equipos))
	}
	if n := len(g.Puertas()); n > 410 {
		t.Fatal("cuatro puertas han apuntado", n)
	}
	if n := g.conocer(dicha, []string{"https://a.malo.example", "https://b.malo.example", "https://c.malo.example:8443", "https://d.malo.example", "https://malo.example/5"}); n != porServidor {
		t.Fatal("de un solo servidor se han apuntado", n)
	}
	// A quien eligió la persona no se le olvida aunque ya no lo enseñe nadie y sigan llegando falsos.
	_, err := g.Elegir(g.Responsables()[donde("Taller de Ana")].ID)
	ok(t, err)
	buena.enseña()
	ok(t, g.Mirar(ctx))
	if x, hay := g.Elegido(); !hay || x.Nombre != "Taller de Ana" || g.equipos[x.equipos[0].Nodo].de != "" {
		t.Fatal(x, hay)
	}
	// Las del Registro entran aunque otras hayan llenado la lista de puertas con direcciones inventadas.
	for i := range maxConocidas {
		g.conocer(dicha, []string{fmt.Sprintf("https://otra-%d.example", i)})
	}
	if g.conocer(enCadena, []string{"https://registro.example.org"}) != 1 || g.conocer(dicha, []string{"https://una-mas.example.org"}) != 0 || len(g.Puertas()) != maxConocidas {
		t.Fatal(len(g.Puertas()))
	}
}

// Cualquiera puede decir que tiene una puerta, y a las que se conocen se les pregunta cada minuto. Una que conteste dos megas de ceros, cuatro KB por la línea, no puede hacer ocupar cientos de megas.
func TestUnaPuertaQueContestaCerosNoLlenaLaMemoria(t *testing.T) {
	for _, x := range []string{"0,", "{},", "null,"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"puertas":[],"contestadores":[`+strings.Repeat(x, (MaxRespuesta-100)/len(x))+`0]}`)
		}))
		l := NuevaLista(Config{Red: perfil.Red{Perfil: perfil.Perfiles["local"]}, HTTP: enlace.NuevoHTTP(true)})
		var antes, luego runtime.MemStats
		runtime.ReadMemStats(&antes)
		err := l.copiarDe(t.Context(), s.URL, "")
		runtime.ReadMemStats(&luego)
		s.Close()
		if pide := luego.TotalAlloc - antes.TotalAlloc; err == nil || pide > 40<<20 {
			t.Errorf("con %q pide %d MB: %v", x, pide>>20, err)
		}
	}
}
