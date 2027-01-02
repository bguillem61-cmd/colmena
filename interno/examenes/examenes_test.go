package examenes

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func ok(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func clave(n string) *ecdsa.PrivateKey {
	h := sha256.Sum256([]byte(n))
	k, err := crypto.ToECDSA(h[:])
	if err != nil {
		panic(err)
	}
	return k
}
func cuenta(n string) string { return dir(crypto.PubkeyToAddress(clave(n).PublicKey)) }

func laRed(dia int64) perfil.Red {
	r := perfil.Red{Perfil: perfil.Perfiles["local"], Contratos: perfil.Contratos{Liquidador: "0x" + strings.Repeat("a1", 20), Genesis: 1_800_000_000}}
	r.Perfil.Dia = dia
	return r
}

func encargo() Encargo {
	x := func(c string) string { return strings.Repeat(c, 64) }
	return Encargo{V: 1, Red: "0x" + strings.Repeat("a1", 20), Semana: 3, Carrera: x("c"), Apunte: x("d"), Huella: x("e"), Antes: x("1"), Despues: x("2"), Ronda: 77, Preguntas: 40}
}

// hecho es el examen de alguien, firmado.
func hecho(t testing.TB, e Encargo, quien, dice string) (Firmado, []byte) {
	b := append(Cabeza{e, cuenta(quien)}.Linea(), "\n"+contestado(e, dice)...)
	return firmado(t, e, quien, b), b
}

// contestado son las líneas de un examen en el que a todo se contesta lo mismo.
func contestado(e Encargo, dice string) string {
	j, _ := json.Marshal(dice)
	r := fmt.Sprintf(`{"fichas":9,"final":"fin","texto":%s}`, j)
	var b strings.Builder
	for i := range e.Preguntas {
		fmt.Fprintf(&b, `{"antes":%s,"despues":%s,"id":"%032d"}`+"\n", r, r, i)
	}
	return b.String()
}

func firmado(t testing.TB, e Encargo, quien string, b []byte) Firmado {
	f := Firmado{Cuenta: cuenta(quien), Sha256: sobre.ID(b)}
	var err error
	f.Firma, err = sobre.FirmarTexto(clave(quien), TextoAFirmar(e, f.Sha256))
	ok(t, err)
	return f
}

// Los plazos caben en la red definitiva y en una de prueba con días de 48 segundos: se examina, sobra para llamar a otros, y la nota caduca a tiempo de contar. A los del relleno, que solo cuentan al final, les da tiempo a contestar antes.
func TestLosPlazosCaben(t *testing.T) {
	for _, dia := range []int64{48, 60, 86400} {
		r := laRed(dia)
		p, fin := PlazosDe(r, 3), r.Contratos.Genesis+4*7*dia
		if p.Abre != fin+dia || p.Cuenta != fin+4*dia || p.Tope != fin+22*dia || p.Cierra != fin+18*dia {
			t.Errorf("con un DIA de %d s: %+v", dia, p)
		}
		if p.Tanda < min(420, 9*dia) || p.Cuenta+p.Tanda >= p.Cierra {
			t.Errorf("con un DIA de %d s cada tanda tiene %d s", dia, p.Tanda)
		}
		if p.Relleno < p.Cuenta || p.Cierra-p.Relleno > 2*p.Tanda || p.Cierra-p.Relleno < min(4*dia, 600) {
			t.Errorf("con un DIA de %d s el relleno tiene %d s", dia, p.Cierra-p.Relleno)
		}
		if i := azar.Instante(p.Ronda()); i <= p.Cuenta || i > p.Cuenta+azar.Periodo {
			t.Error("la ronda no es la primera de después de fijarlo todo: ", i-p.Cuenta)
		}
	}
}

// A quién se llama en cada momento. A los tres primeros, cuando ya se ha fijado qué se examina y ha salido el azar; antes, a nadie. Al relleno, todo a la vez, y no antes.
func TestAQuienSeLlama(t *testing.T) {
	p, de, ella := PlazosDe(laRed(86400), 3), encargo(), deElla(encargo(), "5")
	toca := func(e Encargo, conocidas int, ahora int64) (l []int) {
		for i := -1; i < maxOrden; i++ {
			if e.Toca(p, conocidas, i, ahora) {
				l = append(l, i)
			}
		}
		return l
	}
	van := func(desde, hasta int) (l []int) {
		for i := desde; i < hasta; i++ {
			l = append(l, i)
		}
		return l
	}
	for _, x := range []struct {
		que       string
		e         Encargo
		conocidas int
		ahora     int64
		quiero    []int
	}{
		{"antes de fijar qué se examina", de, 18, p.Cuenta - 1, nil},
		{"al fijarlo", de, 18, p.Cuenta, van(0, 3)},
		{"acabándose el plazo de los primeros", de, 18, p.Cuenta + p.Tanda - 1, van(0, 3)},
		{"acabado", de, 18, p.Cuenta + p.Tanda, van(0, 6)},
		{"un momento antes de llamar al relleno", de, 9, p.Relleno - 1, van(0, 9)},
		{"y al llamarlo", de, 9, p.Relleno, van(0, 30)},
		{"cuando ya han tocado los dieciocho", de, 18, p.Relleno, van(0, 30)},
		{"si se conoce a pocos, todos van por tandas", de, 30, p.Relleno, van(0, 18)},
		{"cuando ya no hay tiempo", de, 18, p.Tope, nil},
		{"a una aspirante, de seis en seis", ella, 12, p.Cuenta, van(0, 6)},
		{"y otros seis", ella, 12, p.Cuenta + p.Tanda, van(0, 12)},
		{"si un puesto malo dice que no se conoce a nadie, no se llama a nadie antes", de, -5, p.Relleno - 1, nil},
	} {
		if l := toca(x.e, x.conocidas, x.ahora); !slices.Equal(l, x.quiero) {
			t.Errorf("%s toca a %v, y era a %v", x.que, l, x.quiero)
		}
	}
}

// El sorteo sale igual siempre, va por lo que ha hecho cada uno, repartirse en muchas cuentas no da más suerte, y un repaso de más o de menos en una cuenta no baraja a las otras.
func TestElSorteoVaPorTrabajo(t *testing.T) {
	c := func(n string) common.Address { return common.HexToAddress(cuenta(n)) }
	primero, juntas := 0, 0
	const veces = 4000
	for i := range veces {
		az, e := sha256.Sum256(fmt.Append(nil, "azar", i)), encargo()
		u := map[common.Address]int64{c("mucho"): 600, c("poco"): 200, c("otro"): 200, c("nada"): 0}
		sorteo := func(u map[common.Address]int64) []common.Address { o, _, _ := Orden(az, e, nil, u); return o }
		o := sorteo(u)
		if len(o) != 3 || !slices.Equal(o, sorteo(u)) || Lugar(o, c("nada")) != -1 {
			t.Fatal("el sorteo no sale igual, o entra quien no ha hecho nada")
		}
		if o[0] == c("mucho") {
			primero++
		}
		// Los 600 de «mucho», partidos en seis cuentas.
		v := map[common.Address]int64{c("poco"): 200, c("otro"): 200}
		for j := range 6 {
			v[c(fmt.Sprint("trozo", j))] = 100
		}
		if p := sorteo(v)[0]; p != c("poco") && p != c("otro") {
			juntas++
		}
		u[c("poco")] = 201
		sin := func(l []common.Address) []common.Address {
			return slices.DeleteFunc(slices.Clone(l), func(a common.Address) bool { return a == c("poco") })
		}
		if !slices.Equal(sin(o), sin(sorteo(u))) {
			t.Fatal("lo de una cuenta baraja a las demás")
		}
	}
	for que, n := range map[string]int{"con seis de cada diez partes del trabajo": primero, "y partido en seis": juntas} {
		if n < veces*57/100 || n > veces*63/100 {
			t.Errorf("%s sale primero %d de %d veces", que, n, veces)
		}
	}
}

// Trampa: la semana que le toca abrir la carrera, un puesto apunta a cuentas suyas doscientas veces lo que hacen los demás. Antes le tocaba a él examinar lo que había hecho él, y se ponía la nota que quería. Ahora se llama primero a la gente
// conocida, y lo que se hinche esa semana no cambia nada.
func TestQuienAbreLaCarreraNoSeExamina(t *testing.T) {
	c := func(s string) common.Address { return common.HexToAddress(cuenta(s)) }
	conocida, semana := map[common.Address]int64{}, map[common.Address]int64{}
	for i := range 20 {
		conocida[c(fmt.Sprint("de siempre ", i))], semana[c(fmt.Sprint("de siempre ", i))] = 1000, 50
	}
	suyas := map[common.Address]bool{}
	for i := range 4 {
		k := c(fmt.Sprint("suya ", i))
		suyas[k], semana[k] = true, 1<<40
	}
	filas := deTodos(conocida, map[common.Address]int64{}) // y las tiene conocidas: en la última semana de su puesto hizo lo mismo
	for k := range suyas {
		filas[8].Hizo[k] = 1 << 40
	}
	e, dos, antes := encargo(), 0, 0
	for i := range 4000 {
		az := sha256.Sum256(fmt.Append(nil, "azar", i))
		cuantas := func(l []common.Address) (n int) {
			for _, k := range l[:PorTanda] {
				if suyas[k] {
					n++
				}
			}
			return n
		}
		o, n, _ := Orden(az, e, filas, semana)
		if x, _, _ := Orden(az, e, filas, nil); n != 18 || len(o) != 24 || !slices.Equal(o[:n], x) {
			t.Fatalf("salen %d, y van por tandas %d: %v", len(o), n, o)
		}
		if cuantas(o) >= 2 {
			dos++
		}
		if o, _, _ = Orden(az, e, nil, semana); cuantas(o) >= 2 { // como antes: solo con lo de la semana
			antes++
		}
	}
	if dos > 0 { // en cada vuelta sale una suya, y las ocho de los demás
		t.Errorf("dos de los tres primeros son suyos %d veces de 4.000", dos)
	}
	if antes != 4000 {
		t.Errorf("la prueba no prueba nada: con lo de la semana solo, lo eran %d veces", antes)
	}
}

// Detrás de la gente conocida va el relleno: los demás que enseñaron esa semana, también los conocidos a los que no se ha llegado. Por muchos conocidos que haya, siempre queda sitio para él. Si se conoce a menos de los que hacen falta para que
// haya nota, van todos por tandas.
func TestDetrasDeLosConocidosVaElRelleno(t *testing.T) {
	c := func(s string) common.Address { return common.HexToAddress(cuenta(s)) }
	gente := func(nombre string, cuantas int) map[common.Address]int64 {
		l := map[common.Address]int64{}
		for i := range cuantas {
			l[c(fmt.Sprint(nombre, i))] = 1
		}
		return l
	}
	nueva, az, ella := gente("nueva ", 40), sha256.Sum256([]byte("azar")), deElla(encargo(), "5")
	for _, x := range []struct {
		que                 string
		e                   Encargo
		conocida, semana    map[common.Address]int64
		sorteados, portanda int
	}{
		{"cien conocidos, y ninguno ha venido", encargo(), gente("se fue ", 100), nueva, 30, 18},
		{"cien conocidos, y no enseña nadie", encargo(), gente("se fue ", 100), nil, 18, 18},
		{"cuarenta conocidos, que son los que enseñan", encargo(), nueva, nueva, 30, 18},
		{"dos conocidos", encargo(), gente("se fue ", 2), nueva, 30, 2},
		{"uno, que no basta para que haya nota", encargo(), gente("se fue ", 1), nueva, 30, 30},
		{"ninguno", encargo(), nil, gente("nueva ", 4), 4, 4},
		{"nadie de nadie", encargo(), nil, nil, 0, 0},
		{"una aspirante, con cien", ella, gente("se fue ", 100), nueva, 18, 12},
		{"con tres", ella, gente("se fue ", 3), nueva, 18, 3},
		{"con dos, que a ella no le bastan", ella, gente("se fue ", 2), nueva, 12, 12},
		{"y con ninguno", ella, nil, nueva, 12, 12},
	} {
		if x.conocida != nil {
			x.conocida[c("cero")] = 0
		}
		o, n, _ := Orden(az, x.e, juntos(x.conocida), x.semana)
		vistas := map[common.Address]bool{}
		for i, y := range o {
			es := x.conocida[y] > 0
			if vistas[y] || !es && x.semana[y] == 0 || i < min(len(x.conocida)-1, n) && !es {
				t.Errorf("%s: en el lugar %d sale %v", x.que, i, y)
			}
			vistas[y] = true
		}
		if len(o) != x.sorteados || n != x.portanda {
			t.Errorf("%s: salen %d y van por tandas %d, y eran %d y %d", x.que, len(o), n, x.sorteados, x.portanda)
		}
	}
}

func TestUnExamenEsDeQuienLoFirma(t *testing.T) {
	e := encargo()
	f, b := hecho(t, e, "ana", "algo")
	ok(t, Revisar(e, f, b))
	otro := e
	otro.Ronda++
	menos := e
	menos.Preguntas--
	deOtra := f
	deOtra.Cuenta = cuenta("luis")
	for que, err := range map[string]error{"de otra ronda": Revisar(otro, f, b), "con menos preguntas": Revisar(menos, f, b), "con un byte cambiado": Revisar(e, f, append(bytes.Clone(b), 'x')), "a nombre de otro": Revisar(e, deOtra, b)} {
		if err == nil {
			t.Error("admite un examen ", que)
		}
	}
	// Con la cabeza de lo que toca y firmado por él, pero la firma es de otra semana.
	g, _ := hecho(t, otro, "ana", "algo")
	f.Firma = g.Firma
	if Revisar(e, f, b) == nil {
		t.Error("admite la firma de otro examen")
	}
}

func TestElPaqueteDeUnaNota(t *testing.T) {
	e := encargo()
	p := Paquete{Encargo: e, Examenes: map[string][]byte{}}
	for _, n := range []string{"ana", "luis", "eva"} {
		f, b := hecho(t, e, n, "lo de "+n)
		p.Firmas, p.Examenes[f.Cuenta] = append(p.Firmas, f), b
	}
	b, err := p.Fichero()
	ok(t, err)
	if !EsPaquete(b) {
		t.Fatal("no reconoce su propio paquete")
	}
	q, err := LeerPaquete(b)
	ok(t, err)
	if q.Encargo != e || len(q.Firmas) != 3 || len(q.Cuentas()) != 3 {
		t.Errorf("%+v", q.Firmas)
	}
	slices.Reverse(p.Firmas)
	if c, _ := p.Fichero(); !bytes.Equal(b, c) {
		t.Error("de los mismos exámenes sale otro paquete")
	}
	uno := Paquete{Encargo: e, Firmas: p.Firmas[:1], Examenes: p.Examenes}
	if c, err := uno.Fichero(); err == nil {
		if _, err := LeerPaquete(c); err == nil {
			t.Error("admite uno con un solo examen")
		}
	}
	mal := p.Firmas[0]
	mal.Sha256 = strings.Repeat("0", 64)
	c, err := (Paquete{Encargo: e, Firmas: []Firmado{mal, p.Firmas[1]}, Examenes: p.Examenes}).Fichero()
	ok(t, err)
	if _, err := LeerPaquete(c); err == nil {
		t.Error("admite un examen que no es el firmado")
	}
	for _, x := range [][]int64{{5}, {}, {1, 2, 3, 4}} {
		if _, hay := Nota(x); hay {
			t.Error("hay nota con ", x)
		}
	}
	if n, _ := Nota([]int64{9, 2}); n != 2 {
		t.Error("de dos no coge el menor: ", n)
	}
	if n, _ := Nota([]int64{100_000, 3, 5}); n != 5 {
		t.Error("de tres no coge el del medio: ", n)
	}
}

// aula es la guarda de un puesto, con su puerta, y seis que enseñan.
type aula struct {
	*Guarda
	e     Encargo
	p     Plazos
	ahora int64
	url   string
	orden []string // nombres, por el orden del sorteo
}

func nuevaAula(t *testing.T, cuantos int) *aula {
	r := laRed(600)
	x := &aula{Guarda: NuevaGuarda(t.TempDir(), r, slog.New(slog.DiscardHandler)), e: encargo(), p: PlazosDe(r, 3)}
	x.e.Ronda, x.ahora = x.p.Ronda(), x.p.Cuenta+10
	u, por := map[common.Address]int64{}, map[string]string{}
	for i := range cuantos {
		n := fmt.Sprint("equipo", i)
		u[common.HexToAddress(cuenta(n))], por[cuenta(n)] = int64(100+i), n
	}
	ok(t, x.Poner(x.e, sha256.Sum256([]byte("azar")), nil, u))
	s, _ := x.De(3)
	for _, c := range s.Orden {
		x.orden = append(x.orden, por[c])
	}
	m := http.NewServeMux()
	x.Rutas(m, func() int64 { return x.ahora })
	y := httptest.NewServer(m)
	t.Cleanup(y.Close)
	x.url = y.URL
	return x
}

func (x *aula) entrega(t *testing.T, quien, dice string) error {
	f, b := hecho(t, x.e, quien, dice)
	return Entregar(t.Context(), http.DefaultClient, x.url, 3, f, Comprimir(b))
}

func codigo(err error) string {
	var r *Rechazo
	if errors.As(err, &r) {
		return r.Codigo
	}
	return fmt.Sprint(err)
}

// Un puesto solo guarda el examen de quien ha salido en el sorteo y ya le toca, uno por cuenta. Al que no, ni se le lee.
func TestSoloEntranLosQueTocan(t *testing.T) {
	x := nuevaAula(t, 12)
	for _, y := range []struct{ quien, dice string }{{x.orden[0], "<nil>"}, {x.orden[0], "repetido"}, {"nadie", "sorteo"}, {x.orden[8], "turno"}} {
		if c := codigo(x.entrega(t, y.quien, "lo mío")); c != y.dice {
			t.Errorf("a %s le dice %q y tocaba %q", y.quien, c, y.dice)
		}
	}
	f, b := hecho(t, x.e, x.orden[1], "lo mío")
	f.Firma = f.Firma[:20] + "00" + f.Firma[22:]
	if c := codigo(Entregar(t.Context(), http.DefaultClient, x.url, 3, f, Comprimir(b))); c != "firma" {
		t.Error("con la firma mal dice ", c)
	}
	f, _ = hecho(t, x.e, x.orden[1], "lo mío")
	if c := codigo(Entregar(t.Context(), http.DefaultClient, x.url, 3, f, Comprimir([]byte("otra cosa")))); c != "examen" {
		t.Error("con otro contenido dice ", c)
	}
	x.ahora = x.p.Cuenta + x.p.Tanda
	if c := codigo(x.entrega(t, x.orden[8], "ahora sí")); c != "<nil>" {
		t.Error("pasado el plazo de los primeros, al que antes no le tocaba le dice ", c)
	}
	x.ahora = x.p.Tope
	if c := codigo(x.entrega(t, x.orden[2], "tarde")); c != "turno" {
		t.Error("cuando ya no hay tiempo dice ", c)
	}
	// Al volver a abrir la carpeta sigue todo.
	if s, ok := NuevaGuarda(x.dir, x.red, x.reg).De(3); !ok || len(s.Tengo) != 2 || s.Encargo != x.e {
		t.Errorf("al volver a arrancar no sabe lo que tenía: %+v", s)
	}
}

// A los de detrás de la gente conocida no se les coge nada hasta que se los llama, aunque por el número de lugar les faltara poco. Y lo que enseña el puesto dice cuántos van delante, y cuándo se llama a los demás.
func TestElRellenoNoEntraAntes(t *testing.T) {
	x := nuevaAula(t, 8)
	semana, conocida, de := map[common.Address]int64{}, map[common.Address]int64{}, map[string]string{}
	for i := range 8 {
		n := fmt.Sprint("equipo", i)
		semana[common.HexToAddress(cuenta(n))], de[cuenta(n)] = 100, n
		if i < 4 {
			conocida[common.HexToAddress(cuenta(n))] = 100
		}
	}
	x.e.Apunte = strings.Repeat("8", 64) // otra que la que ya tiene puesta el aula, en la que no se conoce a nadie
	ok(t, x.Poner(x.e, sha256.Sum256([]byte("azar")), juntos(conocida), semana))
	s, _ := x.De(3)
	da := func(lugar int, ahora int64) string {
		x.ahora = ahora
		return codigo(x.entrega(t, de[s.Orden[lugar]], "lo mío"))
	}
	for _, y := range []struct {
		lugar int
		ahora int64
		dice  string
	}{{3, x.p.Cuenta, "<nil>"}, {4, x.p.Cuenta, "turno"}, {4, x.p.Relleno - 1, "turno"}, {7, x.p.Relleno, "<nil>"}, {4, x.p.Cierra, "<nil>"}, {5, x.p.Tope, "turno"}} {
		if d := da(y.lugar, y.ahora); d != y.dice {
			t.Errorf("al del lugar %d, a los %d s de fijarse, le dice %q y era %q", y.lugar, y.ahora-x.p.Cuenta, d, y.dice)
		}
	}
	x.ahora = x.p.Cuenta
	l, err := Ver(t.Context(), http.DefaultClient, x.url)
	ok(t, err)
	if e := l.Examenes[0]; e.Conocidas != 4 || len(e.Orden) != 8 || (Plazos{e.Abre, e.Cuenta, e.Tanda, e.Relleno, e.Cierra, e.Tope}) != x.p {
		t.Errorf("enseña %+v", e)
	}
}

// Lo que ha contestado cada uno no se enseña mientras los primeros no hayan acabado, y se haya visto que lo suyo vale: si no, se copiaría.
func TestNoSeEnsenanHastaQueAcabanLosPrimeros(t *testing.T) {
	x := nuevaAula(t, 6)
	ok(t, x.entrega(t, x.orden[0], "lo mío"))
	ver := func() string {
		b, err := Bajar(t.Context(), http.DefaultClient, x.url, 3, cuenta(x.orden[0]))
		if err != nil {
			return codigo(err)
		}
		b, err = Abrir(b)
		ok(t, err)
		return string(b)
	}
	if v := ver(); v != "cerrado" {
		t.Error("enseña lo que ha contestado uno antes de tiempo: ", v)
	}
	l, err := Ver(t.Context(), http.DefaultClient, x.url)
	ok(t, err)
	if e := l.Examenes[0]; e.Abierto || len(e.Tengo) != 1 || e.Encargo != x.e || len(e.Orden) != 6 {
		t.Errorf("%+v", e)
	}
	ok(t, x.entrega(t, x.orden[1], "lo mío"))
	ok(t, x.entrega(t, x.orden[2], "lo mío"))
	if v := ver(); v != "cerrado" {
		t.Error("sin haberlos corregido enseña ", v)
	}
	ok(t, x.Corregir(t.Context(), func(_ context.Context, _ [32]byte, l [][]byte) ([]Corregido, error) {
		return make([]Corregido, len(l)), nil
	}))
	if v := ver(); !strings.Contains(v, "lo mío") {
		t.Error("cuando han acabado los tres sigue sin enseñarlo: ", v)
	}
}

// Y cuándo acaban: si solo se conoce a dos, con los dos, y lo que conteste el relleno no cuenta para eso. Si falta alguno, cuando se acaba su plazo.
func TestCuandoSeEnsenan(t *testing.T) {
	p := PlazosDe(laRed(48), 3) // con días cortos, al relleno se le llama mientras contestan los primeros
	for _, x := range []struct {
		que       string
		conocidas int
		contestan []int
		ahora     int64
		si        bool
	}{
		{"de una aspirante, los tres primeros", 12, []int{0, 1, 2}, p.Cuenta + 1, true},
		{"de una aspirante, al acabar la primera tanda", 12, []int{0, 2, 3}, p.Cuenta + p.Tanda, false},
		{"de una aspirante, antes de que acabe la segunda", 12, []int{0, 2, 3, 7}, p.Cuenta + 2*p.Tanda - 1, false},
		{"de una aspirante, y al acabar", 12, []int{0, 2, 3, 7}, p.Cuenta + 2*p.Tanda, true},
		{"los tres primeros", 18, []int{0, 1, 2}, p.Cuenta + 1, true},
		{"dos de ellos y otro", 18, []int{0, 2, 3}, p.Cuenta + p.Tanda/2, false},
		{"un momento antes de que acabe su plazo", 18, []int{0, 2, 3}, p.Cuenta + p.Tanda - 1, false},
		{"y al acabar", 18, []int{0, 2, 3}, p.Cuenta + p.Tanda, true},
		{"los dos únicos conocidos", 2, []int{1, 0}, p.Cuenta + 1, true},
		{"uno de ellos y uno del relleno", 2, []int{0, 2}, p.Relleno + 1, false},
	} {
		s := Semana{Encargo: encargo(), Conocidas: x.conocidas}
		if strings.HasPrefix(x.que, "de una aspirante") {
			s.Encargo.Aspirante = strings.Repeat("5", 64)
		}
		for i := range 30 {
			s.Orden = append(s.Orden, fmt.Sprint("la ", i))
		}
		for _, i := range x.contestan {
			s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: s.Orden[i]}, Nota: &Corregido{}})
		}
		if s.Abiertos(p, x.ahora) != x.si {
			t.Errorf("%s: se enseñan, %v", x.que, !x.si)
		}
		if len(s.Tengo) > 0 && x.ahora < p.Cuenta+p.Tanda { // trampa: mandar uno que no vale, para ver los de los demás y contestar después
			s.Tengo[0].Nota = &Corregido{NoVale: "está mal escrito"}
			if s.Abiertos(p, x.ahora) {
				t.Errorf("%s, y uno no vale: se enseñan", x.que)
			}
		}
	}
}

// Qué exámenes entran en la nota, y desde cuándo. Los lugares del sorteo se cuentan desde 0: los primeros, los de gente conocida, van por tandas; detrás, el relleno.
func TestCuandoSeCierra(t *testing.T) {
	p, dos := PlazosDe(laRed(unDia), 3), deElla(encargo(), "5")
	una, otra := p.Cuenta+p.Tanda, p.Cuenta+2*p.Tanda // cuándo acaban la primera tanda y la segunda
	for _, x := range []struct {
		que                  string
		e                    Encargo
		sorteados, conocidas int
		contestan            []int
		ahora                int64
		entran               []int
	}{
		{"los tres primeros, sin esperar más", encargo(), 30, 18, []int{2, 0, 1}, p.Cuenta + 30, []int{0, 1, 2}},
		{"faltando uno de los tres", encargo(), 30, 18, []int{0, 2}, p.Cuenta + 30, nil},
		{"y uno de la tanda siguiente que se da prisa", encargo(), 30, 18, []int{0, 2, 3}, una - 1, nil},
		{"ni cuando acaba el plazo de los tres primeros: a él no le ha tocado todavía", encargo(), 30, 18, []int{0, 2, 3}, una, nil},
		{"hasta que acaba el suyo", encargo(), 30, 18, []int{0, 2, 3}, otra, []int{0, 2, 3}},
		{"los tres mejor puestos", encargo(), 30, 18, []int{5, 0, 4, 2}, otra, []int{0, 2, 4}},
		{"uno de los primeros que llega tarde todavía entra", encargo(), 30, 18, []int{0, 2, 3, 1}, una + 1, []int{0, 1, 2}},
		{"dos no bastan antes de tiempo", encargo(), 30, 18, []int{0, 17}, p.Cierra - 1, nil},
		{"al final, sí", encargo(), 30, 18, []int{0, 17}, p.Cierra, []int{0, 17}},
		{"y el relleno no entra con ellos", encargo(), 30, 18, []int{0, 17, 18, 19}, p.Cierra, []int{0, 17}},
		{"con uno solo de gente conocida, nada hasta el final", encargo(), 30, 18, []int{4, 18, 19, 20}, p.Cierra - 1, nil},
		{"y entonces entra uno del relleno, detrás de él, y vale el menor: con dos, le convendría callar a quien los tiene suyos", encargo(), 30, 18, []int{20, 19, 4, 18}, p.Cierra, []int{4, 18}},
		{"con uno y nadie del relleno no hay nota", encargo(), 30, 18, []int{4}, p.Tope - 1, nil},
		{"con ninguno, los tres mejor puestos del relleno", encargo(), 30, 18, []int{29, 21, 20, 18}, p.Cierra, []int{18, 20, 21}},
		{"o dos", encargo(), 30, 18, []int{29, 21}, p.Cierra, []int{21, 29}},
		{"con uno solo de todos no hay nota", encargo(), 30, 18, []int{18}, p.Tope - 1, nil},
		{"si solo se conoce a dos, los dos", encargo(), 30, 2, []int{0, 1}, p.Cuenta + 30, []int{0, 1}},
		{"si falta uno de los dos se le espera hasta el final", encargo(), 30, 2, []int{0, 2, 3}, p.Cierra - 1, nil},
		{"y entonces entra uno del relleno", encargo(), 30, 2, []int{0, 2, 3}, p.Cierra, []int{0, 2}},
		{"si van todos por tandas, igual", encargo(), 12, 12, []int{0, 2, 5}, otra, []int{0, 2, 5}},
		{"si solo enseñan dos, los dos", encargo(), 2, 2, []int{0, 1}, p.Cuenta + 30, []int{0, 1}},
		{"con uno de dos", encargo(), 2, 2, []int{0}, p.Tope - 1, nil},
		{"si solo enseña uno", encargo(), 1, 1, []int{0}, p.Tope - 1, nil},
		{"a una aspirante se la llama de seis en seis", dos, 18, 12, []int{0, 4, 5}, una, []int{0, 4, 5}},
		{"y el séptimo tampoco se adelanta", dos, 18, 12, []int{0, 4, 6}, una, nil},
		{"dos no le bastan nunca", dos, 18, 12, []int{0, 11}, p.Tope - 1, nil},
		{"con uno del relleno, al final", dos, 18, 12, []int{0, 11, 12}, p.Cierra - 1, nil},
		{"con uno del relleno", dos, 18, 12, []int{0, 11, 13, 12}, p.Cierra, []int{0, 11, 12}},
		{"con dos del relleno, no", dos, 18, 12, []int{0, 12, 13, 14}, p.Tope - 1, nil},
		{"si hay tres de gente conocida, ninguno del relleno", dos, 18, 12, []int{0, 1, 7, 12}, p.Cierra, []int{0, 1, 7}},
		{"si van todas por tandas", dos, 12, 12, []int{0, 7, 11}, otra, []int{0, 7, 11}},
	} {
		s := Semana{Encargo: x.e, Conocidas: x.conocidas}
		for i := range x.sorteados {
			s.Orden = append(s.Orden, fmt.Sprint("la ", i))
		}
		for _, i := range x.contestan {
			s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: s.Orden[i]}, Nota: &Corregido{}})
		}
		var l []int
		for _, r := range s.Cierre(p, x.ahora) {
			l = append(l, s.Lugar(r.Cuenta))
		}
		if !slices.Equal(l, x.entran) {
			t.Errorf("%s: entran %v y tocaban %v", x.que, l, x.entran)
		}
		s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: "la 1"}, Nota: &Corregido{NoVale: "está mal escrito"}}, &Recibido{Firmado: Firmado{Cuenta: "la 2"}}, &Recibido{Firmado: Firmado{Cuenta: "otra"}, Nota: &Corregido{}})
		if n := len(s.Cierre(p, x.ahora)); n != len(x.entran) {
			t.Errorf("%s: cuenta uno que no vale, uno sin corregir o uno que no ha salido en el sorteo: entran %d", x.que, n)
		}
	}
}

// De cada puesto entra uno en la nota, el mejor puesto en el sorteo. Aquí salen de nueve, uno por vuelta: el del lugar 9 es del mismo que el del 0, el del 10 que el del 1, y así.
func TestDeCadaPuestoEntraUnoEnLaNota(t *testing.T) {
	p, dos := PlazosDe(laRed(unDia), 3), deElla(encargo(), "5")
	for _, x := range []struct {
		que       string
		e         Encargo
		conocidas int
		contestan []int
		ahora     int64
		entran    []int
	}{
		{"los tres primeros, como siempre", encargo(), 18, []int{0, 1, 2}, p.Cuenta + 30, []int{0, 1, 2}},
		{"dos del mismo puesto y uno de otro no son tres, aunque a los tres se les haya acabado el plazo", encargo(), 18, []int{0, 4, 9}, p.Cierra - 1, nil},
		{"y al final entran dos", encargo(), 18, []int{0, 4, 9}, p.Cierra, []int{0, 4}},
		{"si el primero del puesto no contesta, el segundo sí entra", encargo(), 18, []int{1, 2, 9}, p.Cierra - 1, []int{1, 2, 9}},
		{"solo han contestado los dos del mismo: entra uno del relleno, detrás del primero", encargo(), 18, []int{0, 9, 18, 20}, p.Cierra, []int{0, 18}},
		{"y sin relleno no hay nota", encargo(), 18, []int{0, 9}, p.Tope - 1, nil},
		{"a una aspirante le hacen falta tres puestos", dos, 12, []int{0, 1, 9, 10}, p.Cierra, nil},
		{"o dos, y uno del relleno", dos, 12, []int{0, 1, 9, 12}, p.Cierra, []int{0, 1, 12}},
	} {
		s := Semana{Encargo: x.e, Conocidas: x.conocidas}
		for i := range 30 {
			if s.Orden = append(s.Orden, fmt.Sprint("la ", i)); i < x.conocidas {
				s.De = append(s.De, fmt.Sprint("puesto ", 1+i%9))
			}
		}
		for _, i := range x.contestan {
			s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: s.Orden[i]}, Nota: &Corregido{}})
		}
		var l []int
		for _, r := range s.Cierre(p, x.ahora) {
			l = append(l, s.Lugar(r.Cuenta))
		}
		if !slices.Equal(l, x.entran) {
			t.Errorf("%s: entran %v y tocaban %v", x.que, l, x.entran)
		}
	}
	// De qué puesto viene cada una lo dice el sorteo, y solo si vienen de tres o más: con menos no habría nunca tres exámenes.
	az := sha256.Sum256([]byte("azar"))
	for puestos, quiero := range map[int]int{1: 0, 2: 0, 3: 18, 9: 18} {
		var l []libro.DePuesto
		for i := range puestos {
			l = append(l, laDe(1+i, 30, 7))
		}
		orden, n, de := Orden(az, encargo(), l, nil)
		if n != 18 || len(de) != quiero {
			t.Errorf("con %d puestos salen %d, y se dice de qué puesto son %d", puestos, n, len(de))
		}
		for i := range de {
			if k := slices.IndexFunc(l, func(y libro.DePuesto) bool { return nombreDe(y) == de[i] }); k < 0 || l[k].Hizo[orden[i]] == 0 {
				t.Errorf("la del lugar %d no es de la fila «%s»", i, de[i])
			}
		}
	}
	if _, _, de := Orden(az, deElla(encargo(), "5"), []libro.DePuesto{laDe(1, 1, 7), laDe(2, 1, 7)}, laDe(5, 20, 7).Hizo); de != nil {
		t.Errorf("si se conoce a menos de los que hacen falta van todos igual, y dice %v", de)
	}
}

// Cuántos faltan para que haya nota se dice cuando ya se ha esperado a los primeros. Del relleno cuentan los que pueden entrar: a una aspirante, uno; a la IA de la red, tres si no ha contestado nadie de gente conocida, uno si ha contestado uno, y ninguno si han contestado dos.
func TestCuantosFaltan(t *testing.T) {
	p := PlazosDe(laRed(unDia), 3)
	for _, x := range []struct {
		e           Encargo
		contestan   []int
		hay, faltan int
	}{{encargo(), nil, 0, 2}, {encargo(), []int{5}, 1, 1}, {encargo(), []int{5, 18, 19}, 2, 0}, {encargo(), []int{5, 6, 18, 19}, 2, 0}, {encargo(), []int{18, 19}, 2, 0}, {encargo(), []int{18, 19, 20, 21}, 3, 0}, {deElla(encargo(), "5"), []int{5}, 1, 2}, {deElla(encargo(), "5"), []int{5, 12, 13, 14}, 2, 1}, {deElla(encargo(), "5"), []int{12, 13, 14}, 1, 2}, {deElla(encargo(), "5"), []int{3, 5, 12}, 3, 0}} {
		s := Semana{Encargo: x.e, Conocidas: 18}
		if x.e.Aspirante != "" {
			s.Conocidas = 12
		}
		for i := range 30 {
			s.Orden = append(s.Orden, fmt.Sprint("la ", i))
		}
		for _, i := range x.contestan {
			s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: s.Orden[i]}, Nota: &Corregido{}})
		}
		if a, b := s.Hay(), s.Faltan(p, p.Cuenta+p.Tanda); a != x.hay || b != x.faltan || s.Faltan(p, p.Cuenta+p.Tanda-1) != 0 {
			t.Errorf("aspirante %v, con %v: hay %d y faltan %d, y eran %d y %d", x.e.Aspirante != "", x.contestan, a, b, x.hay, x.faltan)
		}
	}
}

// A quien ya no puede entrar en la nota no se le llama: al relleno, si han contestado dos de gente conocida, y a la segunda de un puesto, si ha contestado la primera. A la primera sí, aunque haya contestado la segunda: va antes. Lo que no vale no cuenta.
func TestAQuienSobraNoSeLeLlama(t *testing.T) {
	relleno := []int{18, 19, 20}
	for _, x := range []struct {
		que       string
		e         Encargo
		contestan []int
		noVale    int
		sobran    []int
	}{
		{"nadie", encargo(), nil, -1, nil},
		{"la primera del puesto 1", encargo(), []int{0}, -1, []int{9}},
		{"la segunda", encargo(), []int{9}, -1, nil},
		{"las dos", encargo(), []int{0, 9}, -1, nil},
		{"la primera, y no vale", encargo(), []int{0}, 0, nil},
		{"dos de dos puestos", encargo(), []int{0, 2}, -1, append([]int{9, 11}, relleno...)},
		{"y otra del relleno, que ya ha contestado", encargo(), []int{0, 2, 19}, -1, []int{9, 11, 18, 20}},
		{"dos del mismo puesto: cuenta una", encargo(), []int{0, 9, 19}, -1, nil},
		{"a una aspirante le hacen falta tres", deElla(encargo(), "5"), []int{0, 2}, -1, []int{9, 11}},
	} {
		s := Semana{Encargo: x.e, Conocidas: 18}
		for i := range 21 {
			if s.Orden = append(s.Orden, fmt.Sprint("la ", i)); i < 18 {
				s.De = append(s.De, fmt.Sprint("puesto ", 1+i%9))
			}
		}
		for _, i := range x.contestan {
			c := &Corregido{}
			if i == x.noVale {
				c.NoVale = "está mal escrito"
			}
			s.Tengo = append(s.Tengo, &Recibido{Firmado: Firmado{Cuenta: s.Orden[i]}, Nota: c})
		}
		var l []int
		for _, c := range s.Sobran() {
			l = append(l, s.Lugar(c))
		}
		if !slices.Equal(l, x.sobran) {
			t.Errorf("ha contestado %s: sobran %v, y eran %v", x.que, l, x.sobran)
		}
	}
}

// Una cuenta que da a cada puesto un examen distinto: el que vale quita al que no, y de dos que valen cuenta el que dice que ha mejorado menos, llegue cuando llegue. Uno que no vale no quita a nadie, ni uno que no ha firmado ella.
func TestDeDosExamenesDeLaMismaCuentaCuentaUno(t *testing.T) {
	x := nuevaAula(t, 6)
	quien := x.orden[0]
	f, b := hecho(t, x.e, quien, "el primero")
	ok(t, x.Recibir(3, f, Comprimir(b), x.ahora))
	otro := func(dice string, sale Corregido) bool {
		t.Helper()
		f, b := hecho(t, x.e, quien, dice)
		si, err := x.Cambiar(3, f, b, sale)
		ok(t, err)
		s, _ := x.De(3)
		if c, err := x.Leer(3, f.Cuenta); err != nil || sobre.ID(c) != s.Tengo[0].Sha256 || len(s.Tengo) != 1 {
			t.Errorf("después de «%s», el que hay guardado no es el que dice", dice)
		}
		return si
	}
	if distinto, _ := hecho(t, x.e, quien, "otro"); x.Otro(3, distinto) || otro("otro", Corregido{Mejora: 1}) {
		t.Error("lo cambia antes de saber si vale el que había")
	}
	ok(t, x.Corregir(t.Context(), func(context.Context, [32]byte, [][]byte) ([]Corregido, error) {
		return []Corregido{{NoVale: "no vale"}}, nil
	}))
	if distinto, _ := hecho(t, x.e, quien, "otro"); !x.Otro(3, distinto) || x.Otro(3, f) {
		t.Error("no ve cuál es otro")
	}
	for _, y := range []struct {
		dice   string
		sale   Corregido
		cambia bool
	}{{"tampoco vale", Corregido{NoVale: "nada"}, false}, {"vale", Corregido{Mejora: 700}, true}, {"más alto", Corregido{Mejora: 900}, false}, {"no vale, y es más bajo", Corregido{NoVale: "nada"}, false}, {"más bajo", Corregido{Mejora: 300}, true}, {"vuelve el de antes", Corregido{Mejora: 700}, false}} {
		if si := otro(y.dice, y.sale); si != y.cambia {
			t.Errorf("«%s»: lo cambia, %v", y.dice, si)
		}
	}
	f, b = hecho(t, x.e, quien, "de otra")
	f.Firma = "0x00"
	if si, _ := x.Cambiar(3, f, b, Corregido{}); si {
		t.Error("coge uno que no ha firmado esa cuenta")
	}
	if s, _ := NuevaGuarda(x.dir, x.red, x.reg).De(3); s.Tengo[0].Nota == nil || s.Tengo[0].Nota.Mejora != 300 {
		t.Errorf("al volver a abrir tiene %+v", s.Tengo[0])
	}
	una, mas := Firmado{Sha256: "1"}, Firmado{Sha256: "2"}
	if !CuentaAntes(una, mas, Corregido{Mejora: 9, Supera: 1}, Corregido{Mejora: 1, Supera: 9}) || !CuentaAntes(una, mas, Corregido{}, Corregido{}) || CuentaAntes(mas, una, Corregido{}, Corregido{}) {
		t.Error("no va por lo que supera, después por lo que mejora y después por su nombre")
	}
}

func TestLoQueSeExaminaDeCadaSemana(t *testing.T) {
	x := nuevaAula(t, 4)
	ok(t, x.entrega(t, x.orden[0], "algo"))
	u := map[common.Address]int64{}
	for i := range 4 {
		u[common.HexToAddress(cuenta(fmt.Sprint("equipo", i)))] = int64(100 + i)
	}
	ok(t, x.Poner(x.e, sha256.Sum256([]byte("azar")), nil, u)) // lo mismo otra vez: no cambia ni el sorteo ni lo que ya ha llegado
	if s, _ := x.De(3); s.Encargo != x.e || len(s.Orden) != 4 || len(s.Tengo) != 1 {
		t.Errorf("al mirar lo mismo otra vez queda %+v", s)
	}
	otra := x.e
	otra.Apunte = strings.Repeat("f", 64)
	ok(t, x.Poner(otra, [32]byte{1}, nil, map[common.Address]int64{common.HexToAddress(cuenta("ana")): 1}))
	if s, _ := x.De(3); s.Encargo != otra || len(s.Orden) != 1 || len(s.Tengo) != 0 {
		t.Errorf("con otra cosa queda %+v", s)
	}
	if _, err := x.Leer(3, cuenta(x.orden[0])); err == nil {
		t.Error("guarda un examen de lo que ya no se examina")
	}
	for i := range uint32(6) {
		e := x.e
		e.Semana += i
		ok(t, x.Poner(e, [32]byte{1}, nil, map[common.Address]int64{common.HexToAddress(cuenta("ana")): 1}))
	}
	if l := x.Todas(); len(l) != semanasGuardadas || l[0].Encargo.Semana != 8 {
		t.Error("no olvida las viejas: ", len(l))
	}
}

// Un puesto se quedó con otro sorteo, porque cuando miró no sabía a quién se conocía. Al volver a mirarlo lo cambia, aunque se examine lo mismo, y de los exámenes que ya tenía se queda con los de quien sigue en él, corregidos. Antes se quedaba con
// el malo para siempre, y paraba la nota buena: «a esa cuenta no le tocaba examinar».
func TestElMismoExamenConOtroSorteo(t *testing.T) {
	x := nuevaAula(t, 6)
	az, semana, c := sha256.Sum256([]byte("azar")), map[common.Address]int64{}, func(n string) common.Address { return common.HexToAddress(cuenta(n)) }
	for i := range 6 {
		semana[c(fmt.Sprint("equipo", i))] = int64(100 + i)
	}
	ok(t, x.Poner(x.e, az, juntos(map[common.Address]int64{c("de la lista"): 7, c("equipo2"): 5}), semana)) // dos conocidas: van delante
	de := map[string]string{cuenta("de la lista"): "de la lista"}
	for i := range 6 {
		de[cuenta(fmt.Sprint("equipo", i))] = fmt.Sprint("equipo", i)
	}
	s, _ := x.De(3)
	if s.Conocidas != 2 || len(s.Orden) != 7 {
		t.Fatalf("%+v", s)
	}
	for _, y := range s.Orden[:2] {
		ok(t, x.entrega(t, de[y], "lo mío"))
	}
	corrige := func(_ context.Context, _ [32]byte, l [][]byte) (r []Corregido, _ error) {
		return make([]Corregido, len(l)), nil
	}
	ok(t, x.Corregir(t.Context(), corrige))
	historia := juntos(map[common.Address]int64{c("equipo1"): 9, c("equipo2"): 5, c("equipo3"): 9})
	ok(t, x.Poner(x.e, az, historia, semana))
	quiero, n, _ := Orden(az, x.e, historia, semana)
	mira := func(que string, g *Guarda) {
		t.Helper()
		s, _ := g.De(3)
		if s.Conocidas != 3 || n != 3 || len(s.Orden) != len(quiero) || s.Orden[0] != dir(quiero[0]) || s.Lugar(cuenta("de la lista")) != -1 {
			t.Errorf("%s: el sorteo es %v, de gente conocida %d, y era %v", que, s.Orden, s.Conocidas, quiero)
		}
		if len(s.Tengo) != 1 || s.Tengo[0].Cuenta != cuenta("equipo2") || !s.Tengo[0].Vale() {
			t.Errorf("%s: de los dos exámenes que había queda %+v", que, s.Tengo)
		}
		if _, err := g.Leer(3, cuenta("equipo2")); err != nil {
			t.Errorf("%s: %v", que, err)
		}
		if _, err := g.Leer(3, cuenta("de la lista")); err == nil {
			t.Errorf("%s: guarda el examen de quien ya no está en el sorteo", que)
		}
	}
	mira("al cambiarlo", x.Guarda)
	mira("al volver a abrir", NuevaGuarda(x.dir, x.red, x.reg))
	// El mismo sorteo, pero ahora se conoce a menos de los que hacen falta: los mismos, por el mismo orden, y van todos por tandas. También es otra cosa.
	sola := juntos(map[common.Address]int64{quiero[0]: 1})
	ok(t, x.Poner(x.e, az, sola, semana))
	if s, _ := x.De(3); s.Conocidas != len(s.Orden) || len(s.Tengo) != 1 {
		t.Errorf("si solo se conoce a una: van por tandas %d de %d, y queda %d", s.Conocidas, len(s.Orden), len(s.Tengo))
	}
	// Con otro azar son otras preguntas: no vale ninguno de los que había.
	ok(t, x.Poner(x.e, [32]byte{9}, historia, semana))
	if s, _ := x.De(3); len(s.Tengo) != 0 {
		t.Errorf("con otras preguntas queda %+v", s.Tengo)
	}
}

func TestCuantoSeParecenDosExamenes(t *testing.T) {
	p := Paquete{Encargo: encargo(), Examenes: map[string][]byte{}}
	p.Encargo.Preguntas = 4
	for _, quien := range []string{"a", "b", "c"} {
		f, b := hecho(t, p.Encargo, quien, "lo mismo")
		if quien == "c" { // la mitad, de otra manera
			b = bytes.Replace(b, []byte("lo mismo"), []byte("otra cosa"), 3)
			f = firmado(t, p.Encargo, quien, b)
		}
		p.Firmas, p.Examenes[f.Cuenta] = append(p.Firmas, f), b
	}
	var n []int
	for _, x := range p.Parecidos() {
		n = append(n, x.Iguales)
	}
	if !slices.Equal(n, []int{100, 50, 50}) {
		t.Error("a y b, a y c, b y c: ", n)
	}
}

// Una cuenta manda un examen cada vez. Si vuelve a empezar, porque se le cortó la línea o para llenar la memoria del puesto, lo de antes se deja y vale lo nuevo.
func TestCadaCuentaMandaUnoCadaVez(t *testing.T) {
	x := nuevaAula(t, 4)
	f, b := hecho(t, x.e, x.orden[0], "lo mío")
	u := fmt.Sprintf("%s/v1/examenes/3?cuenta=%s&sha256=%s&firma=%s", x.url, f.Cuenta, f.Sha256, f.Firma)
	const colgados = 5
	fin := make(chan error, colgados)
	for range colgados {
		lee, escribe := io.Pipe() // empieza a mandarlo y se queda a medias
		defer escribe.Close()
		go escribe.Write([]byte{0x1f, 0x8b, 8, 0})
		q, err := http.NewRequest(http.MethodPost, u, lee)
		ok(t, err)
		go func() {
			r, err := http.DefaultTransport.(*http.Transport).Clone().RoundTrip(q)
			if err == nil {
				r.Body.Close()
				if r.StatusCode == http.StatusOK {
					err = errors.New("coge un examen a medias")
				}
			}
			fin <- err
		}()
	}
	for i := 0; ; i++ {
		x.mu.Lock()
		n := len(x.envian)
		x.mu.Unlock()
		if n == 1 {
			break
		}
		if i > 200 {
			t.Fatal("no llegan")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	ok(t, Entregar(t.Context(), http.DefaultClient, x.url, 3, f, Comprimir(b)))
	for range colgados {
		select {
		case err := <-fin:
			if err != nil && strings.Contains(err.Error(), "a medias") {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("uno a medias sigue ocupando sitio")
		}
	}
	if s, _ := x.De(3); len(s.Tengo) != 1 || len(x.envian) != 0 {
		t.Errorf("tiene %d, y %d a medias", len(s.Tengo), len(x.envian))
	}
}

// Lo que se contesta tiene que venir con su forma antes de que nadie lo guarde: 47 MB de corchetes caben en 114 KB comprimidos, y al corregirlos ocupaban 2,5 GB.
func TestLasRespuestasTraenSuForma(t *testing.T) {
	e := encargo()
	bien := contestado(e, "la respuesta, con \"comillas\"\ny un salto")
	una, resto, _ := strings.Cut(bien, "\n")
	for que, dice := range map[string]string{
		"corchetes":              strings.Repeat("[", 1<<20) + strings.Repeat("]", 1<<20) + "\n" + resto,
		"algo de más":            strings.Replace(una, `"id"`, `"otra":[[[1]]],"id"`, 1) + "\n" + resto,
		"algo de más dentro":     strings.Replace(una, `"final"`, `"otra":{},"final"`, 1) + "\n" + resto,
		"una sin respuesta":      strings.Replace(una, `"despues"`, `"antes"`, 1) + "\n" + resto,
		"una línea enorme":       strings.Replace(una, "la respuesta", strings.Repeat("a", maxLinea), 1) + "\n" + resto,
		"una pregunta de menos":  resto,
		"una pregunta de más":    bien + una + "\n",
		"dos cosas en una línea": una + una + "\n" + resto,
		"vacío":                  "",
	} {
		b := append(Cabeza{e, cuenta("ana")}.Linea(), "\n"+dice...)
		if Revisar(e, firmado(t, e, "ana", b), b) == nil {
			t.Error("admite un examen con ", que)
		}
	}
	b := append(Cabeza{e, cuenta("ana")}.Linea(), "\n"+bien...)
	ok(t, Revisar(e, firmado(t, e, "ana", b), b))
}

// El que ya ha llegado entero y espera a que se abra sigue ocupando sitio: de una cuenta no se coge otro, y entre todas, cuatro. Antes esperaban todos en la memoria y un servidor de 1 GB se moría en tres segundos.
func TestLosQueEsperanNoLlenanLaMemoria(t *testing.T) {
	x := nuevaAula(t, 12)
	x.abre.Lock() // hay uno abriéndose, y tarda
	fin := make(chan error, 6)
	manda := func(i int) {
		f, b := hecho(t, x.e, x.orden[i], "lo mío")
		fin <- Entregar(t.Context(), http.DefaultClient, x.url, 3, f, Comprimir(b))
	}
	esperan := func(n int) {
		t.Helper()
		for i := 0; ; i++ {
			x.mu.Lock()
			k := 0
			for _, y := range x.envian {
				if y.entero {
					k++
				}
			}
			x.mu.Unlock()
			if k == n {
				return
			}
			if i > 300 {
				t.Fatalf("esperan %d y tenían que ser %d", k, n)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	for i := range aLaVez {
		go manda(i)
	}
	esperan(aLaVez)
	manda(0) // otra vez el mismo
	manda(4) // y uno nuevo
	for range 2 {
		var no *Rechazo
		if err := <-fin; !errors.As(err, &no) || no.Estado != http.StatusTooManyRequests {
			t.Error("coge más de los que caben: ", err)
		}
	}
	x.abre.Unlock()
	for range aLaVez {
		ok(t, <-fin)
	}
	if s, _ := x.De(3); len(s.Tengo) != aLaVez || len(x.envian) != 0 {
		t.Errorf("tiene %d, y %d esperando", len(s.Tengo), len(x.envian))
	}
}

// La firma de un examen no se enseña hasta que se abren todos: con ella, cualquiera empezaba una entrega a nombre de otro en los demás puestos y cortaba la buena.
func TestLaFirmaNoSeEnsenaAntesDeTiempo(t *testing.T) {
	x := nuevaAula(t, 4)
	ok(t, x.entrega(t, x.orden[0], "lo mío"))
	mira := func() string {
		r, err := http.Get(x.url + "/v1/examenes")
		ok(t, err)
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		ok(t, err)
		return string(b)
	}
	if l := mira(); strings.Contains(l, `"firma":"0x`) || !strings.Contains(l, cuenta(x.orden[0])) {
		t.Error("con los exámenes cerrados enseña ", l)
	}
	x.ahora = x.p.Cuenta + x.p.Tanda
	if l := mira(); !strings.Contains(l, `"firma":"0x`) {
		t.Error("con los exámenes abiertos hace falta la firma, para copiarlos: ", l)
	}
}

// Uno que no se puede corregir no deja sin nota a los que llegan con él.
func TestUnoQueNoSePuedeCorregirNoFrenaALosDemas(t *testing.T) {
	x := nuevaAula(t, 4)
	for i, dice := range []string{"bien", "malo", "bien"} {
		ok(t, x.entrega(t, x.orden[i], dice))
	}
	err := x.Corregir(t.Context(), func(_ context.Context, _ [32]byte, l [][]byte) (r []Corregido, _ error) {
		for _, b := range l {
			if bytes.Contains(b, []byte("malo")) {
				return nil, errors.New("me he caído")
			}
			r = append(r, Corregido{Mejora: 7})
		}
		return r, nil
	})
	if err == nil {
		t.Error("no dice que uno no se ha podido corregir")
	}
	s, _ := x.De(3)
	if n := len(slices.DeleteFunc(slices.Clone(s.Tengo), func(r *Recibido) bool { return r.Nota == nil })); n != 2 {
		t.Errorf("tienen nota %d de los 2 buenos", n)
	}
}

// Trampa: uno al que le toca manda un examen que hace fallar siempre al programa que corrige. Como va el primero, las notas esperan a saber si vale. A la tercera vez no vale. Si lo que falla es este ordenador, que no consigue corregir nada, eso no lo cuenta.
func TestUnoQueNoHayManeraDeCorregirAcabaSinValer(t *testing.T) {
	x := nuevaAula(t, 4)
	for i, dice := range []string{"malo", "bien"} {
		ok(t, x.entrega(t, x.orden[i], dice))
	}
	roto := true
	corrige := func(_ context.Context, _ [32]byte, l [][]byte) (r []Corregido, _ error) {
		for _, b := range l {
			if roto || bytes.Contains(b, []byte("malo")) {
				return nil, errors.New("me he caído")
			}
			r = append(r, Corregido{Mejora: 7})
		}
		return r, nil
	}
	mira := func() (sin, noValen int) {
		x.Corregir(t.Context(), corrige)
		s, _ := x.De(3)
		for _, r := range s.Tengo {
			if r.Nota == nil {
				sin++
			} else if r.Nota.NoVale != "" {
				noValen++
			}
		}
		return sin, noValen
	}
	for range 2 * maxFallos {
		if sin, _ := mira(); sin != 2 {
			t.Fatal("con el programa roto dice que alguno está corregido")
		}
	}
	roto = false
	for i := range maxFallos {
		if sin, noValen := mira(); sin+noValen != 1 || (noValen == 1) != (i == maxFallos-1) {
			t.Errorf("la %d.ª vez quedan %d sin corregir, y no valen %d", i+1, sin, noValen)
		}
	}
}

// Uno que aquí cabe, pero que al guardarlo ocuparía más de lo que otro puesto admite, no se coge: nadie lo podría copiar.
func TestUnoQueNadiePodriaCopiarNoEntra(t *testing.T) {
	x := nuevaAula(t, 4)
	e := x.e
	azar := make([]byte, 192<<10)
	rand.Read(azar)
	// De letras al azar, con un compresor que solo cuenta letras: ocupa menos que con el de siempre.
	var b bytes.Buffer
	b.Write(append(Cabeza{e, cuenta(x.orden[0])}.Linea(), '\n'))
	for i := range e.Preguntas {
		rand.Read(azar[:32])
		fmt.Fprintf(&b, `{"antes":{"fichas":1,"final":"fin","texto":"%s"},"despues":{"fichas":1,"final":"fin","texto":""},"id":"%032d"}`+"\n", base64.StdEncoding.EncodeToString(azar)[:250<<10], i)
	}
	if n := len(Comprimir(b.Bytes())); n > MaxComprimido {
		f := firmado(t, e, x.orden[0], b.Bytes())
		if err := x.Recibir(3, f, Comprimir(b.Bytes()), x.ahora); err == nil {
			t.Errorf("coge uno que guardado ocupa %d MB", n>>20)
		}
	}
}
