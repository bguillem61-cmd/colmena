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

// Los plazos caben en la red definitiva y en una de prueba con días de 48 segundos: se examina, sobra para llamar a otros, y la nota caduca a tiempo de contar.
func TestLosPlazosCaben(t *testing.T) {
	for _, dia := range []int64{48, 60, 86400} {
		r := laRed(dia)
		p, fin := PlazosDe(r, 3), r.Contratos.Genesis+4*7*dia
		if p.Abre != fin+dia || p.Tope != fin+22*dia || p.Cierra != fin+18*dia {
			t.Errorf("con un DIA de %d s: %+v", dia, p)
		}
		if p.Tanda < min(420, 9*dia) || p.Abre+p.Tanda >= p.Cierra {
			t.Errorf("con un DIA de %d s cada tanda tiene %d s", dia, p.Tanda)
		}
		if i := azar.Instante(p.Ronda()); i <= p.Abre || i > p.Abre+azar.Periodo {
			t.Error("la ronda no es la primera de después: ", i-p.Abre)
		}
		if p.Llamados(p.Abre-1) != 0 || p.Llamados(p.Abre) != 3 || p.Llamados(p.Abre+p.Tanda) != 6 || p.Llamados(p.Tope) != 0 {
			t.Error("no llama a quien toca")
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
		o := Orden(az, e, u)
		if len(o) != 3 || !slices.Equal(o, Orden(az, e, u)) || Lugar(o, c("nada")) != -1 {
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
		if p := Orden(az, e, v)[0]; p != c("poco") && p != c("otro") {
			juntas++
		}
		u[c("poco")] = 201
		sin := func(l []common.Address) []common.Address {
			return slices.DeleteFunc(slices.Clone(l), func(a common.Address) bool { return a == c("poco") })
		}
		if !slices.Equal(sin(o), sin(Orden(az, e, u))) {
			t.Fatal("lo de una cuenta baraja a las demás")
		}
	}
	for que, n := range map[string]int{"con seis de cada diez partes del trabajo": primero, "y partido en seis": juntas} {
		if n < veces*57/100 || n > veces*63/100 {
			t.Errorf("%s sale primero %d de %d veces", que, n, veces)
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
	x.e.Ronda, x.ahora = x.p.Ronda(), x.p.Abre+10
	u, por := map[common.Address]int64{}, map[string]string{}
	for i := range cuantos {
		n := fmt.Sprint("equipo", i)
		u[common.HexToAddress(cuenta(n))], por[cuenta(n)] = int64(100+i), n
	}
	ok(t, x.Poner(x.e, sha256.Sum256([]byte("azar")), u))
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
	x.ahora = x.p.Abre + x.p.Tanda
	if c := codigo(x.entrega(t, x.orden[5], "ahora sí")); c != "<nil>" {
		t.Error("pasado el plazo de los primeros, al sexto le dice ", c)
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

// Lo que ha contestado cada uno no se enseña mientras los primeros no hayan acabado: si no, se copiaría.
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
	if v := ver(); !strings.Contains(v, "lo mío") {
		t.Error("cuando han acabado los tres sigue sin enseñarlo: ", v)
	}
}

// Qué exámenes entran en la nota: los tres primeros en cuanto están; pasado su plazo, los tres mejor puestos; y al final, dos. Uno que no vale no cuenta.
func TestCuandoSeCierra(t *testing.T) {
	x := nuevaAula(t, 12)
	vale := map[string]bool{}
	corrige := func(_ context.Context, _ [32]byte, l [][]byte) (r []Corregido, _ error) {
		for _, b := range l {
			c := Corregido{Mejora: 7}
			if strings.Contains(string(b), "basura") {
				c.NoVale = "está mal escrito"
			}
			r = append(r, c)
		}
		return r, nil
	}
	pon := func(i int, dice string) {
		x.ahora = max(x.ahora, x.p.Abre+int64(i/3)*x.p.Tanda)
		ok(t, x.entrega(t, x.orden[i], dice))
		ok(t, x.Corregir(t.Context(), corrige))
		vale[x.orden[i]] = dice != "basura"
	}
	entran := func(ahora int64) (l []int) {
		s, _ := x.De(3)
		for _, r := range s.Cierre(x.p, ahora) {
			l = append(l, s.Lugar(r.Cuenta))
		}
		return l
	}
	es := func(que string, ahora int64, quiero ...int) {
		t.Helper()
		if l := entran(ahora); !slices.Equal(l, quiero) {
			t.Errorf("%s: entran %v y tocaban %v", que, l, quiero)
		}
	}
	pon(0, "bien")
	pon(2, "bien")
	es("faltando uno de los tres", x.p.Abre+20)
	es("y pasado su plazo, con dos", x.p.Abre+x.p.Tanda)
	pon(1, "basura")
	es("con uno que no vale", x.p.Abre+x.p.Tanda)
	es("al final bastan dos", x.p.Cierra, 0, 2)
	pon(5, "bien")
	es("pasado el plazo, los tres que hay", x.p.Abre+x.p.Tanda, 0, 2, 5)
	es("antes de su plazo no se cierra sin los primeros", x.p.Abre+x.p.Tanda-1)
	pon(4, "bien")
	es("los tres mejor puestos", x.p.Abre+x.p.Tanda, 0, 2, 4)

	y := nuevaAula(t, 12)
	x = y
	for i := range 3 {
		pon(i, "bien")
	}
	es("los tres primeros, sin esperar más", x.p.Abre+30, 0, 1, 2)

	x = nuevaAula(t, 2) // si solo enseñan dos, los dos
	pon(0, "bien")
	es("con uno de dos", x.p.Cierra)
	pon(1, "bien")
	es("con los dos", x.p.Abre+30, 0, 1)
	x = nuevaAula(t, 1)
	pon(0, "bien")
	es("con uno solo no hay nota", x.p.Tope-1)
}

func TestLoQueSeExaminaDeCadaSemana(t *testing.T) {
	x := nuevaAula(t, 4)
	ok(t, x.entrega(t, x.orden[0], "algo"))
	ok(t, x.Poner(x.e, [32]byte{9}, nil)) // lo mismo otra vez: no cambia ni el sorteo ni lo que ya ha llegado
	if s, _ := x.De(3); s.Encargo != x.e || len(s.Orden) != 4 || len(s.Tengo) != 1 {
		t.Errorf("al mirar lo mismo otra vez queda %+v", s)
	}
	otra := x.e
	otra.Apunte = strings.Repeat("f", 64)
	ok(t, x.Poner(otra, [32]byte{1}, map[common.Address]int64{common.HexToAddress(cuenta("ana")): 1}))
	if s, _ := x.De(3); s.Encargo != otra || len(s.Orden) != 1 || len(s.Tengo) != 0 {
		t.Errorf("con otra cosa queda %+v", s)
	}
	if _, err := x.Leer(3, cuenta(x.orden[0])); err == nil {
		t.Error("guarda un examen de lo que ya no se examina")
	}
	for i := range uint32(6) {
		e := x.e
		e.Semana += i
		ok(t, x.Poner(e, [32]byte{1}, map[common.Address]int64{common.HexToAddress(cuenta("ana")): 1}))
	}
	if l := x.Todas(); len(l) != semanasGuardadas || l[0].Encargo.Semana != 8 {
		t.Error("no olvida las viejas: ", len(l))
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
	x.ahora = x.p.Abre + x.p.Tanda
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
