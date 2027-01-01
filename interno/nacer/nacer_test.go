package nacer

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"colmena/interno/azar"
	"colmena/interno/cartera"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

const hora, semana = 1_798_000_000, 7

func regla(t *testing.T, cambia ...func(*Regla)) Regla {
	t.Helper()
	r := Regla{V: 1, Perfil: "local", Desde: hora, Corte: hora + 4*semana, Dia: 1, Semanas: 3, Azar: "falso:x"}
	for _, f := range cambia {
		f(&r)
	}
	b, _ := json.Marshal(r)
	r, err := LeerRegla(b)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func gente(t *testing.T, n int) (l []*cartera.Cartera) {
	t.Helper()
	for i := range n {
		w, err := cartera.Crear(filepath.Join(t.TempDir(), fmt.Sprint(i)), "")
		if err != nil {
			t.Fatal(err)
		}
		l = append(l, w)
	}
	return l
}

func url(i int) string { return fmt.Sprintf("http://127.0.0.1:%d", 9000+i) }

func presentar(t *testing.T, w *cartera.Cartera, r Regla, u string, ms int64) tipos.Sobre {
	t.Helper()
	s, err := Presentarse(w, r, u, ms)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// trabajo de cuatro semanas en las que todos enseñan y todos han repasado; cambia lo toca antes de escribirlo.
func trabajo(ws []*cartera.Cartera, cambia ...func(*Trabajo)) []byte {
	t := Trabajo{V: 1, Repasos: map[string]int64{}}
	for range 4 {
		m := map[string]int64{}
		for i, w := range ws {
			m[sobre.Dir(w.Cuenta())] = int64(1000 * (i + 1))
		}
		t.Semanas = append(t.Semanas, m)
	}
	for _, w := range ws {
		t.Repasos[sobre.Dir(w.Cuenta())] = 2
	}
	for _, f := range cambia {
		f(&t)
	}
	return t.Bytes()
}

// Cada requisito deja fuera a quien no lo cumple, y a nadie más.
func TestQuienEntraEnElSorteo(t *testing.T) {
	ws := gente(t, 13)
	c := func(i int) string { return sobre.Dir(ws[i].Cuenta()) }
	r := regla(t, func(r *Regla) { r.Excluidas = []string{c(1)} })
	otro := regla(t, func(r *Regla) { r.Semanas = 2 })
	b := trabajo(ws, func(x *Trabajo) {
		delete(x.Semanas[0], c(2)) // tres semanas bastan
		delete(x.Semanas[0], c(3)) // con dos, no
		x.Semanas[3][c(3)] = 0
		delete(x.Repasos, c(4))
		x.Semanas[0][c(5)], x.Semanas[1][c(5)] = 1<<62, 1<<62
	})
	ms := int64(1000*hora + 5)
	var ss []tipos.Sobre
	for i, w := range ws {
		switch u := url(i); i {
		case 6: // el servidor de otro
			ss = append(ss, presentar(t, w, r, url(100), ms))
		case 7, 8: // el mismo servidor los dos
			ss = append(ss, presentar(t, w, r, url(7), ms))
		case 9:
			ss = append(ss, presentar(t, w, otro, u, ms))
		case 10:
			ss = append(ss, presentar(t, w, r, u, 1000*r.Corte))
		case 11:
			ss = append(ss, presentar(t, w, r, u+"/carpeta", ms))
		case 12: // firma otra persona en su nombre
			x := Candidatura{1, r.ID(), c(12), u, ms}
			s, err := sobre.Cerrar(ws[0].ClaveCuenta(), TCandidatura, x)
			if err != nil {
				t.Fatal(err)
			}
			ss = append(ss, s)
		default:
			ss = append(ss, presentar(t, w, r, u, ms))
		}
	}
	l, err := NuevaLista(r, b, ss, func(c Candidatura) error {
		if c.URL == url(100) {
			return errors.New("enseña la candidatura de otra cuenta")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var entran []string
	for _, x := range l.Candidatos {
		entran = append(entran, x.Cuenta)
	}
	quiero := []string{c(0), c(2)}
	if slices.Sort(quiero); !slices.Equal(entran, quiero) {
		t.Fatalf("entran %v y tenían que entrar %v. Fuera: %+v", entran, quiero, l.Fuera)
	}
	por := map[string]string{}
	for _, x := range l.Fuera {
		por[x.Cuenta] = x.Por
	}
	for i, que := range map[int]string{1: "de la empresa", 3: "en 2 semanas", 4: "no ha repasado", 5: "no cabe", 6: "no contesta bien", 7: "varias cuentas", 8: "varias cuentas", 9: "otro sorteo", 10: "después del cierre", 11: "la dirección"} {
		if !strings.Contains(por[c(i)], que) {
			t.Errorf("la %d tenía que quedar fuera porque «%s», y dice «%s»", i, que, por[c(i)])
		}
	}
	if !strings.Contains(por[""], "firma") || len(l.Fuera) != 11 {
		t.Errorf("la firmada por otro: %+v", l.Fuera)
	}
	if _, err := LeerLista(l.Bytes()); err != nil {
		t.Error(err)
	}
	l.Candidatos[0].Semanas = 2 // nadie puede colar en la lista a quien no cumple
	if _, err := LeerLista(l.Bytes()); err == nil {
		t.Error("vale una lista con alguien que no cumple las reglas")
	}
}

// Ataque: firmar con cuentas nuevas, que son gratis, que los servidores de los demás son tuyos. Si con eso quedaran fuera, en el sorteo solo entraría quien ataca. Decide lo que enseña cada servidor.
func TestDecirQueUnServidorEsTuyoNoEchaASuDueno(t *testing.T) {
	ws, r := gente(t, 6), regla(t)
	hacen := trabajo(ws[:4]) // las dos últimas no han hecho nada
	es := map[string]string{}
	var ss []tipos.Sobre
	for i := range 3 {
		es[url(i)] = sobre.Dir(ws[i].Cuenta())
		ss = append(ss, presentar(t, ws[i], r, url(i), 1000*hora+1))
	}
	ss = append(ss, presentar(t, ws[3], r, url(0), 1000*hora+2), presentar(t, ws[4], r, url(1), 1000*hora+2), presentar(t, ws[5], r, url(2), 1000*hora+2))
	l, err := NuevaLista(r, hacen, ss, func(c Candidatura) error {
		if es[c.URL] != c.Cuenta {
			return errors.New("enseña la candidatura de otra cuenta")
		}
		return nil
	})
	if err != nil || len(l.Candidatos) != 3 || len(l.Fuera) != 3 {
		t.Fatalf("%v: entran %+v, y quedan fuera %+v", err, l.Candidatos, l.Fuera)
	}
	for _, x := range l.Candidatos {
		if es[x.URL] != x.Cuenta {
			t.Errorf("entra %s con el servidor de otro", x.Cuenta)
		}
	}
}

// Una por cuenta: vale la última que firmó, llegue en el orden que llegue.
func TestUnaPorCuenta(t *testing.T) {
	ws, r := gente(t, 1), regla(t)
	a, b := presentar(t, ws[0], r, url(1), 1000*hora+1), presentar(t, ws[0], r, url(2), 1000*hora+2)
	for _, ss := range [][]tipos.Sobre{{a, b}, {b, a}, {b, a, b}} {
		l, err := NuevaLista(r, trabajo(ws), ss, func(Candidatura) error { return nil })
		if err != nil || len(l.Candidatos) != 1 || l.Candidatos[0].URL != url(2) {
			t.Fatalf("%v %+v", err, l)
		}
	}
}

func sorteado(t *testing.T, n int) (Nacimiento, []*cartera.Cartera, Regla) {
	t.Helper()
	ws, r := gente(t, n), regla(t)
	var ss []tipos.Sobre
	for i, w := range ws {
		ss = append(ss, presentar(t, w, r, url(i), 1000*hora+1))
	}
	l, err := NuevaLista(r, trabajo(ws), ss, func(Candidatura) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	x, err := Sortear(l, azar.Valor{Ronda: r.Ronda(), Azar: [32]byte{1, 2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	return x, ws, r
}

// Quien recibe el resultado rehace el sorteo: no vale si se ha tocado algo.
func TestUnResultadoCambiadoNoVale(t *testing.T) {
	n, _, r := sorteado(t, 12)
	if x, err := Leer(n.Bytes()); err != nil || x.ID() != n.ID() {
		t.Fatal(err)
	}
	for que, f := range map[string]func(*Nacimiento){
		"el orden":      func(n *Nacimiento) { n.Orden[0], n.Orden[5] = n.Orden[5], n.Orden[0] },
		"alguien menos": func(n *Nacimiento) { n.Orden = n.Orden[1:] },
		"las papeletas": func(n *Nacimiento) { n.Datos.Candidatos[2].Unidades *= 9 },
		"las papeletas y lista": func(n *Nacimiento) { // al último del sorteo: a quien ya sale el primero, más papeletas no le cambian el sitio
			for i, x := range n.Datos.Candidatos {
				if x.Cuenta == n.Orden[len(n.Orden)-1] {
					n.Datos.Candidatos[i].Unidades *= 10_000
				}
			}
			n.Lista = sobre.ID(n.Datos.Bytes())
		},
		"el azar":  func(n *Nacimiento) { n.Azar = strings.Repeat("07", 32) },
		"la ronda": func(n *Nacimiento) { n.Ronda++ },
		"otra regla": func(n *Nacimiento) {
			n.Datos.Regla.Semanas = 1
			n.Lista = sobre.ID(n.Datos.Bytes())
			n.Datos.Regla.Corte += 30
		},
	} {
		x, err := Leer(n.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		f(&x)
		if _, err := Leer(x.Bytes()); err == nil {
			t.Errorf("vale un resultado en el que se ha cambiado %s", que)
		}
	}
	// Lo que se cuela al copiar y pegar no cambia nada; un dato de más, sí.
	for _, b := range [][]byte{append(n.Bytes(), " \n\n"...), bytes.TrimSpace(n.Bytes()), bytes.ReplaceAll(n.Bytes(), []byte("\n"), []byte("\r\n"))} {
		if x, err := Leer(b); err != nil || x.ID() != n.ID() {
			t.Errorf("copiado y pegado ya no vale: %v", err)
		}
	}
	if _, err := Leer(bytes.Replace(n.Bytes(), []byte("{\n"), []byte("{\n \"otra\": 1,\n"), 1)); err == nil {
		t.Error("vale con un dato que no es suyo")
	}
	if _, err := Sortear(n.Datos, azar.Valor{Ronda: r.Ronda() + 1}); err == nil {
		t.Error("se puede elegir la ronda")
	}
}

// Con drand, el azar tiene que ser el que firmó drand en esa ronda.
func TestElAzarEsElDeDrand(t *testing.T) {
	const ronda, firma = 1_000_000, "83ad29e4c409f9470fc2ef02f90214df49e02b441a1a241a82d622d9f608ef98fd8b11a029f1bee9d9e83b45088abe72" // la de verdad, como en interno/azar
	f, _ := hex.DecodeString(firma)
	az, err := azar.Comprobar(ronda, f)
	if err != nil {
		t.Fatal(err)
	}
	corte := azar.Instante(ronda-1) - 1
	r := regla(t, func(r *Regla) { r.Desde, r.Corte, r.Azar = corte-4*semana, corte, "drand" })
	if r.Ronda() != ronda {
		t.Fatalf("la ronda es %d", r.Ronda())
	}
	l := Lista{V: 1, Regla: r, Unidades: strings.Repeat("0", 64), Candidatos: []Candidato{}, Fuera: []Descartado{}}
	n, err := Sortear(l, azar.Valor{Ronda: ronda, Firma: f, Azar: az})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []func(*Nacimiento){func(n *Nacimiento) { n.Azar = strings.Repeat("ab", 32) }, func(n *Nacimiento) { n.Firma = "" }, func(n *Nacimiento) { n.Firma = strings.Repeat("ab", 48) }} {
		x := n
		if g(&x); x.comprobar() == nil {
			t.Error("vale un azar que no es el de drand")
		}
	}
}

// En una red pública las reglas no se pueden dejar flojas.
func TestLasReglasDeUnaRedPublica(t *testing.T) {
	buena := func() Regla {
		return Regla{V: 1, Perfil: "definitivo", Desde: hora, Corte: hora + 4*7*86400, Dia: 86400, Semanas: 3, Receta: strings.Repeat("a", 64), Abren: []string{"0x" + strings.Repeat("1a", 20)}, Azar: "drand"}
	}
	leer := func(f func(*Regla)) error {
		r := buena()
		f(&r)
		b, _ := json.Marshal(r)
		_, err := LeerRegla(b)
		return err
	}
	if err := leer(func(*Regla) {}); err != nil {
		t.Fatal(err)
	}
	for que, f := range map[string]func(*Regla){
		"días cortos":          func(r *Regla) { r.Dia = 60 },
		"dos semanas":          func(r *Regla) { r.Semanas = 2 },
		"no caben las semanas": func(r *Regla) { r.Corte = r.Desde + 2*7*86400 },
		"cualquier carrera":    func(r *Regla) { r.Receta = "" },
		"la abre cualquiera":   func(r *Regla) { r.Abren = nil },
		"azar de mentira":      func(r *Regla) { r.Azar = "falso:x" },
		"perfil desconocido":   func(r *Regla) { r.Perfil = "otro" },
		"cuenta mal escrita":   func(r *Regla) { r.Excluidas = []string{"0x12"} },
	} {
		if leer(f) == nil {
			t.Errorf("valen unas reglas con: %s", que)
		}
	}
	// Escritas de otra forma son las mismas: si no, la candidatura de quien las copió con otros espacios no valdría.
	r := buena()
	a, _ := json.Marshal(r)
	b, _ := json.MarshalIndent(r, "", "    ")
	x, _ := LeerRegla(a)
	y, _ := LeerRegla(bytes.ReplaceAll(b, []byte("1a1a"), []byte("1A1A")))
	if x.ID() != y.ID() {
		t.Error("las mismas reglas con otros espacios o mayúsculas dan otra huella")
	}
}

// El trabajo puede salir de una red de prueba en la que cada día de verdad es una semana. Ni con semanas más cortas, ni con un azar que salga antes de que se pague la última y la lista esté un día a la vista.
func TestLasReglasQueSalenDeUnEnsayo(t *testing.T) {
	const dia = 12342
	leer := func(f func(*Regla)) (Regla, error) {
		r := Regla{V: 1, Perfil: "definitivo", Desde: hora, Corte: hora + 14*7*dia, Dia: dia, Semanas: 7, Azar: "drand", Ensayo: "0x" + strings.Repeat("1A", 20), Espera: 6 * 86400}
		f(&r)
		b, _ := json.Marshal(r)
		return LeerRegla(b)
	}
	r, err := leer(func(*Regla) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Tramos()) != 14 || r.Tramos()[13] != [2]int64{hora + 13*7*dia, r.Corte} {
		t.Errorf("no son catorce semanas de un día: %v", r.Tramos())
	}
	if sale := azar.Instante(r.Ronda()); sale < r.Corte+6*86400 || sale > r.Corte+6*86400+6 {
		t.Errorf("el azar sale %d segundos después del cierre", sale-r.Corte)
	}
	if r.Ensayo != "0x"+strings.Repeat("1a", 20) {
		t.Error("el contrato no está escrito como los demás:", r.Ensayo)
	}
	for que, f := range map[string]func(*Regla){
		"semanas de tres horas":                 func(r *Regla) { r.Dia = 1800 },
		"dos semanas":                           func(r *Regla) { r.Semanas = 2 },
		"el azar antes de que se pague":         func(r *Regla) { r.Espera = 33 * dia },
		"la lista a la vista menos de un día":   func(r *Regla) { r.Espera = 34*dia + 80000 },
		"sin decir cuánto se espera":            func(r *Regla) { r.Espera = 0 },
		"una red que no es un contrato":         func(r *Regla) { r.Ensayo = "la de prueba" },
		"ni red de prueba ni carreras de nadie": func(r *Regla) { r.Ensayo = "" },
	} {
		if _, err := leer(f); err == nil {
			t.Errorf("valen unas reglas con: %s", que)
		}
	}
}

// La suerte es proporcional al trabajo, y repartirse en muchas cuentas no da más.
func TestLaSuerteEsProporcional(t *testing.T) {
	cuenta := func(i int) string { return fmt.Sprintf("0x%040x", i+1) }
	az, r := [32]byte{}, rand.New(rand.NewPCG(1, 2))
	const veces = 20000
	una, muchas := 0, 0
	for range veces {
		for i := range az {
			az[i] = byte(r.Uint32())
		}
		if Orden(az, []Candidato{{Cuenta: cuenta(0), Unidades: 3000}, {Cuenta: cuenta(1), Unidades: 1000}})[0] == cuenta(0) {
			una++
		}
		l := []Candidato{{Cuenta: cuenta(1), Unidades: 1000}}
		for i := range 30 { // las mismas 3.000, en treinta cuentas
			l = append(l, Candidato{Cuenta: cuenta(i + 2), Unidades: 100})
		}
		if Orden(az, l)[0] != cuenta(1) {
			muchas++
		}
	}
	for que, n := range map[string]int{"en una cuenta": una, "en treinta": muchas} {
		if p := float64(n) / veces; p < .74 || p > .76 { // tres cuartos; el margen son más de tres desviaciones
			t.Errorf("con tres de cada cuatro partes del trabajo, %s, sale primero el %.1f %% de las veces", que, 100*p)
		}
	}
}

// pruebas/sorteo2.py se escribió aparte y con logaritmos de 60 cifras: en miles de casos tiene que dar el mismo orden.
func TestElMismoOrdenQueElOtroPrograma(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("no hay python3")
	}
	const casos = 4000
	r := rand.New(rand.NewPCG(7, 7))
	var entra bytes.Buffer
	var mios [][]string
	for range casos {
		var az [32]byte
		for i := range az {
			az[i] = byte(r.Uint32())
		}
		u, l := map[string]int64{}, []Candidato{}
		for range 1 + r.IntN(40) {
			n := int64(1) << r.IntN(62)
			c := Candidato{Cuenta: fmt.Sprintf("0x%020x%020x", r.Uint64(), r.Uint64()), Unidades: n + r.Int64N(n)}
			u[c.Cuenta], l = c.Unidades, append(l, c)
		}
		b, _ := json.Marshal(map[string]any{"azar": hex.EncodeToString(az[:]), "unidades": u})
		entra.Write(append(b, '\n'))
		mios = append(mios, Orden(az, l))
	}
	c := exec.Command(py, "-I", "-B", filepath.Join("..", "..", "pruebas", "sorteo2.py"), "--casos")
	c.Stdin = &entra
	sale, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(sale))
	for i, mio := range mios {
		var suyo []string
		if err := d.Decode(&suyo); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(mio, suyo) {
			t.Fatalf("caso %d: aquí sale %v y en el otro %v", i, mio, suyo)
		}
	}
}

// Si alguno de los nueve no aparece, entra el siguiente del sorteo, sin que cambie el orden de los demás.
func TestEntranLosSuplentes(t *testing.T) {
	n, _, _ := sorteado(t, 12)
	faltan := map[string]bool{n.Orden[1]: true, n.Orden[4]: true, n.Orden[7]: true}
	ps, no := n.Sientan(func(c, _ string) error {
		if faltan[c] {
			return errors.New("no lo ha aceptado")
		}
		return nil
	})
	var quien []string
	for i, p := range ps {
		quien = append(quien, p.Cuenta)
		if p.Suplente != (i >= 6) {
			t.Errorf("el puesto %d: suplente %v", i+1, p.Suplente)
		}
	}
	quiero := []string{n.Orden[0], n.Orden[2], n.Orden[3], n.Orden[5], n.Orden[6], n.Orden[8], n.Orden[9], n.Orden[10], n.Orden[11]}
	if !slices.Equal(quien, quiero) || len(no) != 3 {
		t.Fatalf("se sientan %v", quien)
	}
	if ps, _ := n.Sientan(func(c, _ string) error {
		if c > n.Datos.Candidatos[7].Cuenta {
			return errors.New("no contesta")
		}
		return nil
	}); len(ps) != 8 {
		t.Errorf("con ocho que aceptan se sientan %d", len(ps))
	}
}
