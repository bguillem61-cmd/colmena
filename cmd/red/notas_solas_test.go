package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/asiento"
	"colmena/interno/examenes"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type puertaSorda struct{}

func (puertaSorda) OfrecerDeDisco(string, string, string) {}
func (puertaSorda) DejarDeOfrecer(string)                 {}

func llaveDe(n string) *ecdsa.PrivateKey {
	h := sha256.Sum256([]byte(n))
	k, err := crypto.ToECDSA(h[:])
	if err != nil {
		panic(err)
	}
	return k
}

func cuentaDe(n string) string {
	return strings.ToLower(sobre.Dir(crypto.PubkeyToAddress(llaveDe(n).PublicKey)))
}

// tribunal son tres servidores con los nueve puestos, que ya saben qué se examina de una semana.
type tribunal struct {
	t     *testing.T
	red   perfil.Red
	e     examenes.Encargo
	p     examenes.Plazos
	g     []*gestorSillas
	orden []string // quién examina, por el orden del sorteo
}

func nuevoTribunal(t *testing.T, dia int64) *tribunal {
	x := func(c string) string { return strings.Repeat(c, 64) }
	b := &tribunal{t: t, red: perfil.Red{V: 1, Perfil: perfil.Perfiles["local"], CadenaID: 42161, Contratos: perfil.Contratos{Liquidador: "0x" + strings.Repeat("a1", 20), Genesis: 1_800_000_000}}}
	b.red.Perfil.Dia = dia
	b.red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000}
	for i := range tipos.NumPuestos {
		b.red.Puestos = append(b.red.Puestos, perfil.Puesto{Dir: cuentaDe(fmt.Sprint("puesto", i)), URL: fmt.Sprintf("http://127.0.0.1:%d/a%d", 1001+i%3, i+1)})
	}
	b.p = examenes.PlazosDe(b.red, 4)
	b.e = examenes.Encargo{V: 1, Red: b.red.Contratos.Liquidador, Semana: 4, Carrera: x("c"), Apunte: x("d"), Huella: x("e"), Despues: x("2"), Ronda: b.p.Ronda(), Preguntas: 40}
	u, por := map[common.Address]int64{}, map[string]string{}
	for i := range 9 {
		n := fmt.Sprint("equipo", i)
		u[common.HexToAddress(cuentaDe(n))], por[cuentaDe(n)] = int64(100+i), n
	}
	for i := range 3 {
		s := &servidor{reg: slog.New(slog.DiscardHandler)}
		s.o.red, s.o.datos, s.o.notasSolas = b.red, t.TempDir(), true
		var err error
		if s.sil, err = vivas.Fijas(b.red); err != nil {
			t.Fatal(err)
		}
		s.aprendido = mejoras.NuevaCustodia(mejoras.ConfigCustodia{Red: b.red, Dir: t.TempDir(), Puerta: puertaSorda{}, HTTP: http.DefaultClient, Puertas: func() []string { return nil }, Registro: s.reg})
		s.abrirExamenes()
		if err := s.examenes.Poner(b.e, sha256.Sum256([]byte("azar")), u); err != nil {
			t.Fatal(err)
		}
		g := &gestorSillas{s: s}
		for j := i; j < tipos.NumPuestos; j += 3 {
			g.abiertas[j] = &sillaAbierta{}
		}
		b.g = append(b.g, g)
	}
	q, _ := b.g[0].s.examenes.De(4)
	for _, c := range q.Orden {
		b.orden = append(b.orden, por[c])
	}
	return b
}

// contestado son las líneas de un examen en el que a todo se contesta lo mismo.
func contestado(e examenes.Encargo, dice string) string {
	r := fmt.Sprintf(`{"fichas":9,"final":"fin","texto":%q}`, dice)
	var b strings.Builder
	for i := range e.Preguntas {
		fmt.Fprintf(&b, `{"antes":%s,"despues":%s,"id":"%032d"}`+"\n", r, r, i)
	}
	return b.String()
}

// llega el examen del que ocupa ese lugar en el sorteo a unos servidores, y lo corrigen. hace: cuánto hace.
func (b *tribunal) llega(lugar int, mejora int64, hace time.Duration, a ...int) {
	b.t.Helper()
	b.contesta(lugar, "lo de "+b.orden[lugar], mejora, hace, a...)
}

func (b *tribunal) contesta(lugar int, dice string, mejora int64, hace time.Duration, a ...int) {
	b.t.Helper()
	n := b.orden[lugar]
	x := append(examenes.Cabeza{Encargo: b.e, Cuenta: cuentaDe(n)}.Linea(), "\n"+contestado(b.e, dice)...)
	f := examenes.Firmado{Cuenta: cuentaDe(n), Sha256: sobre.ID(x)}
	var err error
	if f.Firma, err = sobre.FirmarTexto(llaveDe(n), examenes.TextoAFirmar(b.e, f.Sha256)); err != nil {
		b.t.Fatal(err)
	}
	for _, i := range a {
		q := b.g[i].s.examenes
		if err := q.Recibir(4, f, examenes.Comprimir(x), b.p.Abre+int64(lugar/3)*b.p.Tanda+1); err != nil {
			b.t.Fatal(err)
		}
		if err := q.Corregir(b.t.Context(), func(_ context.Context, _ [32]byte, l [][]byte) (r []examenes.Corregido, _ error) {
			for range l {
				r = append(r, examenes.Corregido{Mejora: mejora})
			}
			return r, nil
		}); err != nil {
			b.t.Fatal(err)
		}
		// Cuánto hace que llegó se cambia en su fichero, y se vuelve a abrir.
		f := filepath.Join(b.g[i].s.carpetaRed(), "examenes", "4", "semana.json")
		var s examenes.Semana
		c, err := os.ReadFile(f)
		if err == nil {
			err = json.Unmarshal(c, &s)
		}
		for _, r := range s.Tengo {
			if r.Cuenta == cuentaDe(n) {
				r.Visto = time.Now().Add(-hace).UnixMilli()
			}
		}
		if c, _ = json.Marshal(s); err == nil {
			err = os.WriteFile(f, c, 0o600)
		}
		if err != nil {
			b.t.Fatal(err)
		}
		b.g[i].s.abrirExamenes()
	}
}

// propone una nota el servidor i, con los exámenes de esos lugares, y la deja a mano del servidor j.
func (b *tribunal) propone(i, j int, ahora int64, lugares ...int) (notas.Nota, acciones.Accion) {
	b.t.Helper()
	s, _ := b.g[i].s.examenes.De(4)
	var l []*examenes.Recibido
	for _, k := range lugares {
		l = append(l, s.Tengo[slices.IndexFunc(s.Tengo, func(r *examenes.Recibido) bool { return s.Lugar(r.Cuenta) == k })])
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", 1001+i)
	a, err := b.g[i].escribirNota(s, l, base, rondaDeNota(b.p, ahora, b.red.Perfil.Dia).caduca)
	if err != nil {
		b.t.Fatal(err)
	}
	x, err := b.g[i].s.aprendido.Leer(a.Nota.Sha256)
	if err != nil {
		b.t.Fatal(err)
	}
	n, err := notas.Leer(x)
	if err != nil {
		b.t.Fatal(err)
	}
	p, err := b.g[i].s.aprendido.Leer(n.Examen)
	if err != nil {
		b.t.Fatal(err)
	}
	if err := b.g[j].s.aprendido.ConservarNota(x, p); err != nil {
		b.t.Fatal(err)
	}
	return n, *a
}

func (b *tribunal) dice(j int, n notas.Nota, a acciones.Accion, ahora int64, ya bool) string {
	if err := b.g[j].esLaNotaQueToca(b.t.Context(), n, a, ahora, ya); err != nil {
		return err.Error()
	}
	return ""
}

// Un puesto firma sin que se la permitan la nota que sale de los exámenes que tocan, y ninguna otra: ni callándose uno, ni antes de tiempo, ni de otra cosa, ni escrita de otra manera.
func TestSoloSeFirmaLaNotaQueToca(t *testing.T) {
	const dia = 600
	b := nuevoTribunal(t, dia)
	pronto, tarde, final := b.p.Abre+60, b.p.Abre+b.p.Tanda+esperaPlazo(dia), b.p.Cierra+esperaPlazo(dia) // los plazos son los mismos para los tres tribunales
	espera := func(que, dice, quiero string) {
		t.Helper()
		if quiero == "" && dice != "" || !strings.Contains(dice, quiero) {
			t.Errorf("%s: dice «%s» y se esperaba «%s»", que, dice, quiero)
		}
	}
	for i, m := range []int64{500, 100_000, 700} {
		b.llega(i, m, time.Hour, 0, 1)
	}
	n, a := b.propone(0, 1, pronto, 0, 1, 2)
	if n.Mejora != 700 {
		t.Error("la nota no es la del medio: ", n.Mejora)
	}
	espera("la que toca", b.dice(1, n, a, pronto, false), "")
	// Se calla uno, para que salga más.
	x, y := b.propone(0, 1, pronto, 1, 2)
	espera("con dos, antes de tiempo", b.dice(1, x, y, pronto, false), "le falta el examen")
	x, y = b.propone(0, 1, b.p.Cierra, 1, 2)
	espera("con dos, al final, habiendo tres", b.dice(1, x, y, b.p.Cierra, false), "le falta el examen de "+cuentaDe(b.orden[0]))
	b.llega(4, 90_000, time.Hour, 0, 1)
	x, y = b.propone(0, 1, tarde, 1, 2, 4)
	espera("cambiando uno por otro que va detrás", b.dice(1, x, y, tarde, false), "le falta el examen de "+cuentaDe(b.orden[0]))
	// A quien no sabía de ese examen no se le puede pedir que lo eche en falta, pero sí que se haya esperado.
	c := nuevoTribunal(t, dia)
	c.llega(1, 5, time.Hour, 0, 1)
	c.llega(2, 6, time.Hour, 0, 1)
	x, y = c.propone(0, 1, pronto, 1, 2)
	espera("con dos y sin esperar al tercero", c.dice(1, x, y, pronto, false), "todavía hay que esperar")
	espera("pasado el plazo, con dos", c.dice(1, x, y, tarde, false), "todavía hay que esperar")
	x, y = c.propone(0, 1, final, 1, 2)
	espera("al final, con dos, recién acabado el plazo", c.dice(1, x, y, final-60, false), "todavía hay que esperar")
	espera("al final, con dos", c.dice(1, x, y, final, false), "")
	c.llega(0, 7, 0, 1)
	espera("el que acaba de llegar no se exige", c.dice(1, x, y, final, false), "")
	c.llega(5, 7, time.Hour, 0, 1)
	x, y = c.propone(0, 1, tarde, 1, 2, 5)
	espera("recién acabado el plazo, los tres que hay", c.dice(1, x, y, tarde-60, false), "todavía hay que esperar")
	espera("pasado el plazo, los tres que hay", c.dice(1, x, y, tarde, false), "")
	// De otra cosa.
	for que, cambia := range map[string]func(*notas.Nota){
		"de otra carrera":                func(n *notas.Nota) { n.Carrera = strings.Repeat("9", 64) },
		"hasta otro paso":                func(n *notas.Nota) { n.Apunte = strings.Repeat("9", 64) },
		"con otras preguntas":            func(n *notas.Nota) { n.Ronda++ },
		"comparada con otra cosa":        func(n *notas.Nota) { n.Antes = strings.Repeat("9", 64) },
		"de lo que ha aprendido otro":    func(n *notas.Nota) { n.Despues = strings.Repeat("9", 64) },
		"de una semana que nadie espera": func(n *notas.Nota) { n.Semana = 7 },
	} {
		mala := n
		cambia(&mala)
		if b.dice(1, mala, a, pronto, false) == "" {
			t.Error("firma una ", que)
		}
	}
	// Escrita de otra manera.
	for que, cambia := range map[string]func(*acciones.Accion){
		"con otro motivo":      func(a *acciones.Accion) { a.Motivo = "entra en mi página" },
		"que caduca más tarde": func(a *acciones.Accion) { a.Caduca = a.Caduca.Add(time.Hour) },
		"tras un veto":         func(a *acciones.Accion) { a.TrasVeto = true },
	} {
		mala := a
		cambia(&mala)
		if b.dice(1, n, mala, pronto, false) == "" {
			t.Error("firma una ", que)
		}
	}
	mala := n
	mala.Donde = "https://otro.example/" + n.Examen
	espera("con el examen en otro sitio", b.dice(1, mala, a, pronto, false), "no está escrita como")
	// Ya anunciada por los demás. Da igual cómo esté escrita, pero no lo que dice: ni en eso pueden ponerse de acuerdo seis.
	anunciada := func(x notas.Nota) acciones.Accion {
		return acciones.Accion{Nota: &acciones.Nota{Semana: x.Semana, Sha256: sobre.ID(x.Fichero()), Direccion: "https://otro.example/n"}}
	}
	espera("anunciada, sin haberla visto antes", b.dice(1, n, anunciada(n), pronto, true), "")
	x = n
	x.Ronda++
	espera("anunciada, y no es la que toca", b.dice(1, x, anunciada(x), pronto, true), "no se ha examinado lo que toca")
	x, _ = b.propone(0, 1, b.p.Cierra, 1, 2)
	espera("anunciada, callándose uno que aquí se conocía de hace mucho", b.dice(1, x, anunciada(x), b.p.Cierra, true), "le falta el examen de "+cuentaDe(b.orden[0]))
	d := nuevoTribunal(t, dia)
	d.llega(1, 5, time.Hour, 0, 1)
	d.llega(2, 6, time.Hour, 0, 1)
	x, _ = d.propone(0, 1, pronto, 1, 2)
	espera("anunciada antes de tiempo", d.dice(1, x, anunciada(x), pronto, true), "todavía hay que esperar")
	d.llega(0, 7, time.Since(time.Unix(final-dia/2, 0)), 0, 1)
	espera("anunciada cuando el que falta llevaba aquí medio DIA", d.dice(1, x, anunciada(x), final, true), "")
	espera("y cuando llevaba dos", d.dice(1, x, anunciada(x), d.p.Cierra+2*dia, true), "le falta el examen de "+cuentaDe(d.orden[0]))
}

// Un examen de alguien a quien no le ha llegado el turno no entra en ninguna nota.
func TestNoEntraQuienNoTocaba(t *testing.T) {
	b := nuevoTribunal(t, 600)
	for _, i := range []int{0, 1, 2} {
		b.llega(i, 5, time.Hour, 0)
	}
	// Uno de más atrás, que solo ha cogido el servidor que propone.
	b.llega(8, 5, time.Hour, 0)
	n, a := b.propone(0, 1, b.p.Abre+60, 0, 1, 8)
	if d := b.dice(1, n, a, b.p.Abre+60, false); !strings.Contains(d, "no le tocaba") {
		t.Error("admite uno al que no le tocaba: ", d)
	}
	// Los que faltaban aquí se cogen del propio paquete de la nota.
	n, a = b.propone(0, 2, b.p.Abre+60, 0, 1, 2)
	if d := b.dice(2, n, a, b.p.Abre+60, false); d != "" {
		t.Error("no firma la buena por no haber visto antes los exámenes: ", d)
	}
	if s, _ := b.g[2].s.examenes.De(4); len(s.Tengo) != 3 {
		t.Error("no se queda con los exámenes que traía la nota: ", len(s.Tengo))
	}
}

func TestLasRondasDeUnaNota(t *testing.T) {
	for _, dia := range []int64{48, 86400} {
		b := nuevoTribunal(t, dia)
		primeros, antes := map[int]bool{}, int64(0)
		for ahora := b.p.Abre; ahora < b.p.Tope; ahora += dia {
			r := rondaDeNota(b.p, ahora, dia)
			if r.caduca > b.p.Tope || r.caduca <= ahora || r.caduca < antes {
				t.Fatalf("a los %d DIA la ronda es %+v", (ahora-b.p.Abre)/dia, r)
			}
			antes = r.caduca
			ocupados := map[int]bool{}
			for i := range tipos.NumPuestos {
				ocupados[r.lugar(4, i)] = true
				if r.lugar(4, i) == 0 {
					primeros[i] = true
				}
			}
			if len(ocupados) != tipos.NumPuestos {
				t.Fatal("dos puestos con el mismo lugar")
			}
		}
		if len(primeros) < 5 {
			t.Error("empieza casi siempre el mismo: ", primeros)
		}
	}
}

// Si otro puesto examina otra cosa, se vuelve a mirar aquí, de vez en cuando. No se copia lo del otro.
func TestSiOtroPuestoExaminaOtraCosaSeVuelveAMirar(t *testing.T) {
	b := nuevoTribunal(t, 600)
	g := b.g[0]
	dice := func(e examenes.Encargo) {
		g.deNotas.listas, g.deNotas.repaso = map[string]examenes.Lista{"otro": {Examenes: []examenes.EnLista{{Encargo: e}}}}, map[uint32]time.Time{}
	}
	dice(b.e)
	if g.discrepa(4) {
		t.Error("dicen lo mismo")
	}
	otra := b.e
	otra.Despues = strings.Repeat("9", 64)
	dice(otra)
	if g.discrepa(3) || !g.discrepa(4) {
		t.Error("no ve que en la semana 4 se examina otra cosa")
	}
	if g.discrepa(4) {
		t.Error("lo mira sin parar")
	}
	g.deNotas.repaso[4] = time.Now().Add(-time.Hour)
	if !g.discrepa(4) {
		t.Error("no lo vuelve a mirar nunca")
	}
	otra.Semana = 5 // una de la que aquí no consta nada
	dice(otra)
	if !g.discrepa(5) {
		t.Error("no hace caso de una semana que examinan otros")
	}
	if s, _ := g.s.examenes.De(4); s.Encargo != b.e {
		t.Error("copia lo de otro puesto")
	}
}

// Un puesto malo que enseña firmada una nota distinta cada vez no hace esperar a los demás más que un rato, ni les hace repetir una cuenta por cada una.
func TestUnPuestoMaloNoRetrasaLaNota(t *testing.T) {
	b := nuevoTribunal(t, 600)
	r := rondaDeNota(b.p, b.p.Abre+60, 600)
	ensena := func(quien int, caduca int64, base string, mejoras ...int64) (v acciones.Visto) {
		for _, m := range mejoras {
			n := notas.Nota{V: 1, Red: b.e.Red, Semana: 4, Carrera: b.e.Carrera, Apunte: b.e.Apunte, Despues: b.e.Despues, Ronda: b.e.Ronda, Examen: strings.Repeat("7", 64), Donde: base + "/x", Mejora: m}
			v.Acciones = append(v.Acciones, acciones.Apunte{Accion: laAccion(n, base, caduca), Firma: "0x1"})
		}
		return v
	}
	base := func(i int) string { return b.g[0].baseDe(i) }
	var vistos [tipos.NumPuestos]acciones.Visto
	vistos[1] = ensena(1, r.caduca, base(1), 1, 2, 3, 4, 5, 6, 7) // el malo
	vistos[2] = ensena(2, r.caduca, base(2), 700)
	vistos[5] = ensena(5, r.caduca, base(2), 700)              // firma la misma
	vistos[7] = ensena(7, r.caduca-1, base(7), 8)              // de otra ronda
	vistos[8] = ensena(8, r.caduca, "https://otro.example", 9) // en un sitio que no es de ningún puesto
	l := b.g[0].deOtros(vistos, 4, r)
	if len(l) != 2 {
		t.Errorf("mira %d notas, y son dos: una de cada puesto que enseña alguna que valga", len(l))
	}
	if q := []int{r.lugar(4, 1), r.lugar(4, 2)}; len(l) == 2 && (l[0].Nota.Direccion[:len(base(1))] == base(1)) != (q[0] < q[1]) {
		t.Error("no va primero la del que propone antes en esta ronda")
	}
	for lugar := range tipos.NumPuestos {
		toca := time.Duration(lugar) * r.turno
		if r.propone(lugar, false, toca-1) || !r.propone(lugar, false, toca) || r.propone(lugar, true, toca) || !r.propone(lugar, true, toca+3*r.turno) {
			t.Errorf("en el lugar %d no propone cuando le toca", lugar)
		}
	}
}

// Quien enseña con la misma cartera en dos ordenadores contesta dos veces, y con tarjetas distintas no sale lo mismo. A cada servidor le llega uno, y firma también la nota hecha con el otro, que va dentro de ella. Si exigiera el suyo, una
// sola cuenta podría dejar la semana sin nota.
func TestLaMismaCuentaContestaDosVeces(t *testing.T) {
	b := nuevoTribunal(t, 600)
	b.contesta(0, "lo que sale en casa", 700, time.Hour, 0)
	b.contesta(0, "lo que sale en el trabajo", 300, time.Hour, 1)
	for i := range 2 {
		b.llega(i+1, 500, time.Hour, 0, 1)
	}
	var examen []string
	for i := range 2 {
		n, a := b.propone(i, 1-i, b.p.Abre+60, 0, 1, 2)
		if d := b.dice(1-i, n, a, b.p.Abre+60, false); d != "" {
			t.Errorf("el servidor %d no firma la nota del %d: %s", 2-i, i+1, d)
		}
		examen = append(examen, n.Examen)
	}
	if examen[0] == examen[1] {
		t.Error("la prueba no prueba nada: los dos tenían lo mismo")
	}
}

// Si dos exámenes de una nota no se parecen, el servidor lo dice una vez. La nota se firma igual.
func TestAvisaSiDosExamenesNoSeParecen(t *testing.T) {
	b := nuevoTribunal(t, 600)
	for i := range 3 {
		b.llega(i, 700, time.Hour, 0, 1)
	}
	var dice strings.Builder
	b.g[1].s.reg = slog.New(slog.NewTextHandler(&dice, nil))
	n, a := b.propone(0, 1, b.p.Abre+60, 0, 1, 2)
	for range 3 { // sus tres puestos
		if d := b.dice(1, n, a, b.p.Abre+60, false); d != "" {
			t.Fatal(d)
		}
	}
	if k := strings.Count(dice.String(), "no se parecen"); k != 3 { // de tres, tres parejas
		t.Errorf("avisa %d veces: %s", k, dice.String())
	}
	dice.Reset()
	x := examenes.Paquete{Encargo: b.e, Firmas: []examenes.Firmado{{Cuenta: "a"}, {Cuenta: "b"}}, Examenes: map[string][]byte{"a": []byte("de a\nlo mismo\n"), "b": []byte("de b\nlo mismo\n")}}
	b.g[1].siNoSeParecen("otro", x)
	if dice.Len() != 0 {
		t.Error("avisa de dos que contestan lo mismo: ", dice.String())
	}
}

// Un puesto malo dice que lo aprendido es otro fichero cualquiera, que sí se puede bajar. No es motivo para dejar de preguntar a los demás.
func TestUnFicheroFalsoNoTapaElBueno(t *testing.T) {
	b := nuevoTribunal(t, 600)
	g, basura := b.g[0], []byte("esto no es lo que ha aprendido nadie")
	malo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(basura) }))
	defer malo.Close()
	var preguntas atomic.Int64
	mesa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { preguntas.Add(1); http.NotFound(w, r) }))
	defer mesa.Close()
	g.s.o.mesas = []string{mesa.URL}
	g.s.bajadas = &vigencias.Bajadas{HTTP: http.DefaultClient, Puertas: func() []string { return []string{malo.URL} }}
	g.deNotas.sabidos = map[string]string{}
	mal := b.e
	mal.Despues = sobre.ID(basura)
	g.deNotas.listas = map[string]examenes.Lista{"el malo": {Examenes: []examenes.EnLista{{Encargo: mal}}}}
	if _, err := g.loAprendido(t.Context(), b.e.Carrera, b.e.Apunte, b.e.Huella); err == nil || preguntas.Load() == 0 {
		t.Errorf("con el fichero falso ya no pregunta a ninguna mesa: %v", err)
	}
}

// Si en una semana hay dos carreras de puestos distintos, ningún puesto firma su nota sin que se la permitan. Pero si seis la han firmado a mano, tampoco la para. Pasado el plazo, se olvida.
func TestConDosCarrerasDecideUnaPersona(t *testing.T) {
	b := nuevoTribunal(t, 600)
	for i := range 3 {
		b.llega(i, 700, time.Hour, 0, 1)
	}
	ahora := b.p.Abre + 60
	n, a := b.propone(0, 1, ahora, 0, 1, 2)
	if d := b.dice(1, n, a, ahora, false); d != "" {
		t.Fatal(d)
	}
	b.g[1].deNotas.dos.Store(uint32(4), (&asiento.DosCarreras{Carreras: [2]string{b.e.Carrera, strings.Repeat("9", 64)}, Puestos: [2]int{3, 9}}).Error())
	if d := b.dice(1, n, a, ahora, false); !strings.Contains(d, "la decide una persona") || !strings.Contains(d, "el puesto 9") {
		t.Errorf("la firma igual, o no dice por qué: «%s»", d)
	}
	de := n
	de.Carrera = strings.Repeat("9", 64) // seis personas han decidido que la de verdad era la otra
	if d := b.dice(1, de, a, ahora, true); d != "" {
		t.Errorf("para la que han decidido seis personas: «%s»", d)
	}
	b.g[1].avisarDeDos(b.p.Tope - 1)
	if d := b.dice(1, n, a, ahora, false); d == "" {
		t.Error("se le olvida antes de tiempo")
	}
	b.g[1].avisarDeDos(b.p.Tope)
	if d := b.dice(1, n, a, ahora, false); d != "" {
		t.Error("no se le olvida nunca: ", d)
	}
}

// Uno de los tres primeros del sorteo y otro que va detrás quieren poner la nota entre los dos: al honrado que falta le cortan la entrega, y su examen solo llega a un servidor. Hasta que acaba el plazo no se lo pueden
// copiar. Los demás no firman nada entonces: esperan, lo copian y echan en falta el suyo.
func TestAlAcabarElPlazoSeEsperaALosQueFaltan(t *testing.T) {
	const dia = 86400
	b := nuevoTribunal(t, dia)
	b.llega(0, 0, 40*time.Hour, 0, 1, 2)
	b.llega(2, 0, 40*time.Hour, 0) // cortado en los demás
	b.llega(1, 10_000, 40*time.Hour, 1, 2)
	b.llega(4, 10_000, 40*time.Hour, 1, 2)
	plazo := b.p.Abre + b.p.Tanda
	n, a := b.propone(1, 2, plazo+1, 0, 1, 4)
	if n.Mejora != 10_000 {
		t.Fatal("la prueba no vale: la nota es de ", n.Mejora)
	}
	for _, s := range []int64{1, 60, esperaPlazo(dia) - 10} {
		for _, j := range []int{1, 2} {
			if d := b.dice(j, n, a, plazo+s, false); !strings.Contains(d, "todavía hay que esperar") {
				t.Errorf("a los %d s del plazo, el servidor %d dice «%s»", s, j, d)
			}
		}
	}
	s, _ := b.g[1].s.examenes.De(4)
	if l := s.Cierre(b.p, plazo+1); len(l) != 3 || desdeCuando(b.p, dia, len(s.Orden), 3, s.Lugar(l[2].Cuenta)) != plazo+600 {
		t.Error("este servidor la propondría antes de tiempo")
	}
	// Lo copian en cuanto se puede, y a los diez minutos ya cuenta.
	b.llega(2, 0, 9*time.Minute, 1, 2)
	for _, j := range []int{1, 2} {
		if d := b.dice(j, n, a, plazo+esperaPlazo(dia), false); !strings.Contains(d, "le falta el examen de "+cuentaDe(b.orden[2])) {
			t.Errorf("con el que faltaba ya copiado, el servidor %d dice «%s»", j, d)
		}
	}
	// Y la buena, con los tres primeros, no espera a nada.
	n, a = b.propone(1, 2, plazo+1, 0, 1, 2)
	if d := b.dice(2, n, a, plazo+1, false); d != "" || n.Mejora != 0 {
		t.Errorf("la de los tres primeros, de %d: «%s»", n.Mejora, d)
	}
	for dia, quiero := range map[int64]int64{6: 3, 48: 24, 600: 300, 1800: 600, 86400: 600} {
		if e := esperaPlazo(dia); e != quiero {
			t.Errorf("con un DIA de %d s se esperan %d", dia, e)
		}
	}
}

// Lo que nombra un examen abierto no se borra aunque la carpeta esté llena, ni el de la IA de la red ni el de una aspirante. Lo demás, sí.
func TestNoSeBorraLoQueSeExamina(t *testing.T) {
	x := nuevaRedDePrueba(t, "examinan", nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000} })
	x.red.Contratos.Registro = "0x" + strings.Repeat("a6", 20)
	s, _ := x.servidor(t.TempDir(), nil)
	s.o.notasSolas = true
	s.abrirExamenes()
	n := func(c string) string { return strings.Repeat(c, 64) }
	e := examenes.Encargo{V: 1, Red: x.red.Contratos.Liquidador, Semana: 7, Carrera: n("c"), Apunte: n("d"), Huella: n("e"), Despues: n("1"), Antes: n("2"), Ronda: 77, Preguntas: 40}
	ok(t, s.examenes.Poner(e, [32]byte{}, nil))
	e.Aspirante, e.Despues, e.Antes, e.Usa, e.DeLaRed = n("5"), n("3"), n("4"), n("2"), n("6")
	ok(t, s.examenes.Para(e.Aspirante).Poner(e, [32]byte{}, nil))
	d := filepath.Join(s.carpetaRed(), "aprendido")
	ok(t, os.MkdirAll(d, 0o700))
	const cada = 1 << 30 // huecos: no ocupan de verdad
	for i, c := range []string{"1", "2", "3", "4", "6", "7", "8"} {
		f := filepath.Join(d, n(c)+".safetensors")
		ok(t, os.WriteFile(f, nil, 0o600))
		ok(t, os.Truncate(f, cada))
		hace := time.Now().Add(-time.Duration(9-i) * time.Second) // las que se examinan, las más viejas; ninguna ha caducado
		ok(t, os.Chtimes(f, hace, hace))
	}
	ok(t, s.aprendido.Vuelta(t.Context()))
	quedan := ""
	l, _ := os.ReadDir(d)
	for _, f := range l {
		quedan += f.Name()[:1]
	}
	if quedan != "12346" {
		t.Errorf("quedan %s: se examina con las cinco primeras, y las otras dos no hacen falta", quedan)
	}
}
