package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	"colmena/interno/azar"
	"colmena/interno/examenes"
	"colmena/interno/libro"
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

// soloLista es gente conocida que sale de la lista con la que nació la red, sin historia todavía: va toda junta.
func soloLista(puntos map[common.Address]int64) []libro.DePuesto {
	return []libro.DePuesto{{Lista: true, Hizo: puntos}}
}

// conocidas son los que solían enseñar, de los nueve que han enseñado esa semana. Si no se dice, ninguno: van todos por tandas.
func nuevoTribunal(t *testing.T, dia int64, conocidas ...int) *tribunal {
	x := func(c string) string { return strings.Repeat(c, 64) }
	b := &tribunal{t: t, red: perfil.Red{V: 1, Perfil: perfil.Perfiles["local"], CadenaID: 42161, Contratos: perfil.Contratos{Liquidador: "0x" + strings.Repeat("a1", 20), Genesis: 1_800_000_000}}}
	b.red.Perfil.Dia = dia
	b.red.Perfil.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000}
	for i := range tipos.NumPuestos {
		b.red.Puestos = append(b.red.Puestos, perfil.Puesto{Dir: cuentaDe(fmt.Sprint("puesto", i)), URL: fmt.Sprintf("http://127.0.0.1:%d/a%d", 1001+i%3, i+1)})
	}
	b.p = examenes.PlazosDe(b.red, 4)
	b.e = examenes.Encargo{V: 1, Red: b.red.Contratos.Liquidador, Semana: 4, Carrera: x("c"), Apunte: x("d"), Huella: x("e"), Despues: x("2"), Ronda: b.p.Ronda(), Preguntas: 40}
	u, conocida, por := map[common.Address]int64{}, map[common.Address]int64{}, map[string]string{}
	for i := range 9 {
		n := fmt.Sprint("equipo", i)
		u[common.HexToAddress(cuentaDe(n))], por[cuentaDe(n)] = int64(100+i), n
		if len(conocidas) > 0 && i < conocidas[0] {
			conocida[common.HexToAddress(cuentaDe(n))] = int64(100 + i)
		}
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
		if err := s.examenes.Poner(b.e, sha256.Sum256([]byte("azar")), soloLista(conocida), u); err != nil {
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
		if err := q.Recibir(4, f, examenes.Comprimir(x), b.p.Cierra); err != nil { // para entonces ya se ha llamado a todos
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
	a, err := b.g[i].escribirNota(s, l, b.g[i].baseDe(i), rondaDeNota(b.p, ahora, b.red.Perfil.Dia).caduca)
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
	// Los plazos son los mismos para los tres tribunales. tarde: cuando ya ha acabado el de los seis primeros.
	pronto, tarde, final := b.p.Cuenta+60, b.p.Cuenta+2*b.p.Tanda+esperaPlazo(dia), b.p.Cierra+esperaPlazo(dia)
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
	espera("acabado el de los tres primeros, con uno al que todavía no le tocaba", c.dice(1, x, y, tarde-b.p.Tanda, false), "todavía hay que esperar")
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
	// Uno de más atrás, que solo tiene el servidor que propone.
	b.llega(8, 5, time.Hour, 0)
	n, a := b.propone(0, 1, b.p.Cuenta+60, 0, 1, 8)
	if d := b.dice(1, n, a, b.p.Cuenta+60, false); !strings.Contains(d, "no le tocaba") {
		t.Error("admite uno al que no le tocaba: ", d)
	}
	// Los que faltaban aquí se cogen del propio paquete de la nota.
	n, a = b.propone(0, 2, b.p.Cuenta+60, 0, 1, 2)
	if d := b.dice(2, n, a, b.p.Cuenta+60, false); d != "" {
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

// Un puesto malo que enseña firmada una nota distinta cada vez no hace esperar a los demás más que un rato, ni les hace repetir una cuenta por cada una.
func TestUnPuestoMaloNoRetrasaLaNota(t *testing.T) {
	b := nuevoTribunal(t, 600)
	r := rondaDeNota(b.p, b.p.Cuenta+60, 600)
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

// Quien enseña con la misma cartera en dos ordenadores contesta dos veces, y con tarjetas distintas no sale lo mismo. A cada servidor le llega uno. Cuenta el que dice que ha mejorado menos: la nota que lleva ese la firman los dos, y el que tenía el otro lo cambia. La que lleva el
// otro no la firma quien ya conocía el que cuenta: si no, una cuenta que diera uno a cada puesto elegiría cuál entra con dárselo al que propone.
func TestLaMismaCuentaContestaDosVeces(t *testing.T) {
	b := nuevoTribunal(t, 600)
	b.corrigen(map[string]examenes.Corregido{"lo que sale en casa": {Mejora: 700}, "lo que sale en el trabajo": {Mejora: 300}})
	b.contesta(0, "lo que sale en casa", 700, time.Hour, 0)
	b.contesta(0, "lo que sale en el trabajo", 300, time.Hour, 1)
	for i := range 2 {
		b.llega(i+1, 500, time.Hour, 0, 1)
	}
	ahora := b.p.Cuenta + 60
	n, a := b.propone(0, 1, ahora, 0, 1, 2)
	if d := b.dice(1, n, a, ahora, false); !strings.Contains(d, "de la cuenta "+cuentaDe(b.orden[0])+" hay otro examen") {
		t.Errorf("de la nota que lleva el que no cuenta dice «%s»", d)
	}
	n, a = b.propone(1, 0, ahora, 0, 1, 2)
	if d := b.dice(0, n, a, ahora, false); d != "" {
		t.Errorf("no firma la que lleva el que cuenta: %s", d)
	}
	if n, a = b.propone(0, 1, ahora, 0, 1, 2); n.Mejora != 500 || b.dice(1, n, a, ahora, false) != "" {
		t.Errorf("después de ver el otro no propone la misma: %d, %s", n.Mejora, b.dice(1, n, a, ahora, false))
	}
	// Al que se acaba de copiar no se le exige: la nota que se está firmando lleva el de antes.
	c := nuevoTribunal(t, 600)
	c.corrigen(map[string]examenes.Corregido{"lo que sale en casa": {Mejora: 700}})
	c.contesta(0, "lo que sale en casa", 700, time.Hour, 0)
	c.contesta(0, "lo que sale en el trabajo", 300, 0, 1)
	for i := range 2 {
		c.llega(i+1, 500, time.Hour, 0, 1)
	}
	n, a = c.propone(0, 1, ahora, 0, 1, 2)
	if d := c.dice(1, n, a, ahora, false); d != "" {
		t.Errorf("exige el que acaba de llegar: %s", d)
	}
}

// corrigen pone un corrector que dice lo que sale de cada examen por lo que contesta.
func (b *tribunal) corrigen(sale map[string]examenes.Corregido) (veces *int) {
	veces = new(int)
	for _, g := range b.g {
		g.s.corrige = func(_ context.Context, _ [32]byte, l [][]byte) (r []examenes.Corregido, _ error) {
			for _, x := range l {
				*veces++
				c := examenes.Corregido{NoVale: "no contesta a lo que se le pregunta"}
				for dice, y := range sale {
					if strings.Contains(string(x), `"`+dice+`"`) {
						c = y
					}
				}
				r = append(r, c)
			}
			return r, nil
		}
	}
	return veces
}

// seLeen pone a los tres servidores en direcciones de verdad, para que se copien los exámenes. ahora es la hora a la que contestan.
func (b *tribunal) seLeen(ahora int64, puertas ...http.Handler) {
	b.t.Helper()
	var urls []string
	for i, g := range b.g {
		m := http.NewServeMux()
		g.s.examenes.Rutas(m, func() int64 { return ahora })
		h := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.URL.Path = r.URL.Path[strings.Index(r.URL.Path, "/v1/"):]
			if i < len(puertas) && puertas[i] != nil {
				puertas[i].ServeHTTP(w, r)
				return
			}
			m.ServeHTTP(w, r)
		}))
		s := httptest.NewServer(h)
		b.t.Cleanup(s.Close)
		urls = append(urls, s.URL)
	}
	for j := range b.red.Puestos {
		b.red.Puestos[j].URL = fmt.Sprintf("%s/a%d", urls[j%3], j+1)
	}
	for _, g := range b.g {
		sil, err := vivas.Fijas(b.red)
		ok(b.t, err)
		g.s.o.red, g.s.sil, g.deNotas.listas = b.red, sil, map[string]examenes.Lista{}
	}
}

// Trampa: una cuenta a la que le toca examinar, sin ningún puesto, da a cada servidor un examen distinto. A uno, el que vale, y a los otros dos, uno que no. El primero que llegaba se quedaba el sitio para siempre: el que tenía el bueno no firmaba una nota sin él, los otros no proponían
// otra, y no había nunca seis firmas. Ahora se lo copian, y les queda a todos el mismo. También si valen los tres, que es el que dice que ha mejorado menos.
func TestUnExamenDistintoACadaPuestoNoDejaLaSemanaSinNota(t *testing.T) {
	const dia = 86400
	for _, x := range []struct {
		que   string
		salen map[string]examenes.Corregido
		queda string
	}{
		{"uno vale y dos no", map[string]examenes.Corregido{"al 1": {Mejora: 500}}, "al 1"},
		{"valen los tres", map[string]examenes.Corregido{"al 0": {Mejora: 700}, "al 1": {Mejora: 500}, "al 2": {Mejora: 300}}, "al 2"},
	} {
		b := nuevoTribunal(t, dia)
		ahora := b.p.Cuenta + 2*b.p.Tanda + esperaPlazo(dia)
		b.corrigen(x.salen)
		for i, g := range b.g {
			b.contesta(0, fmt.Sprint("al ", i), 0, 30*time.Hour, i)
			c := x.salen[fmt.Sprint("al ", i)] // con lo que sale de verdad
			if len(x.salen) == 1 && i != 1 {
				c = examenes.Corregido{NoVale: "no contesta a lo que se le pregunta"}
			}
			b.pone(g, 0, c)
		}
		for _, k := range []int{1, 2} {
			b.llega(k, 400, 30*time.Hour, 0, 1, 2)
		}
		b.seLeen(ahora)
		for range 2 {
			for _, g := range b.g {
				g.leerListas(t.Context())
				g.copiarExamenes(t.Context(), ahora)
			}
		}
		for i, g := range b.g {
			s, _ := g.s.examenes.De(4)
			c, err := g.s.examenes.Leer(4, s.Orden[0])
			if ok(t, err); !strings.Contains(string(c), x.queda) {
				t.Errorf("%s: al servidor %d no le queda el que cuenta", x.que, i)
			}
			n, a := b.propone(i, (i+1)%3, ahora, 0, 1, 2)
			for _, j := range []int{(i + 1) % 3, (i + 2) % 3} {
				y, err := b.g[i].s.aprendido.Leer(n.Examen)
				ok(t, err)
				ok(t, b.g[j].s.aprendido.ConservarNota(n.Fichero(), y))
				if d := b.dice(j, n, a, ahora, false); d != "" {
					t.Errorf("%s: la nota que propone el servidor %d no la firma el %d: %s", x.que, i, j, d)
				}
			}
		}
	}
}

// pone lo que sale del examen de quien ocupa ese lugar, que ya está en un servidor.
func (b *tribunal) pone(g *gestorSillas, lugar int, c examenes.Corregido) {
	b.t.Helper()
	f := filepath.Join(g.s.carpetaRed(), "examenes", "4", "semana.json")
	var s examenes.Semana
	x, err := os.ReadFile(f)
	ok(b.t, err)
	ok(b.t, json.Unmarshal(x, &s))
	for _, r := range s.Tengo {
		if s.Lugar(r.Cuenta) == lugar {
			r.Nota = &c
		}
	}
	x, _ = json.Marshal(s)
	ok(b.t, os.WriteFile(f, x, 0o600))
	g.s.abrirExamenes()
}

// Con una cuenta suya, un puesto malo enseña cada vez un examen distinto, firmado de verdad. Se le miran unos pocos, y los de los demás puestos se siguen mirando: el que cuenta acaba llegando.
func TestUnPuestoMaloNoHaceCorregirSinParar(t *testing.T) {
	b := nuevoTribunal(t, 86400)
	ahora, van := b.p.Cuenta+b.p.Tanda+60, 0
	b.contesta(0, "el de aquí", 700, 30*time.Hour, 0)
	b.contesta(0, "el que cuenta", 300, 30*time.Hour, 1)
	veces := b.corrigen(map[string]examenes.Corregido{"el que cuenta": {Mejora: 300}})
	dado := map[string][]byte{}
	b.seLeen(ahora, nil, nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/examenes" {
			w.Write(dado["ahora"])
			return
		}
		van++
		x := append(examenes.Cabeza{Encargo: b.e, Cuenta: cuentaDe(b.orden[0])}.Linea(), "\n"+contestado(b.e, fmt.Sprint("otro más ", van))...)
		f := examenes.Firmado{Cuenta: cuentaDe(b.orden[0]), Sha256: sobre.ID(x)}
		f.Firma, _ = sobre.FirmarTexto(llaveDe(b.orden[0]), examenes.TextoAFirmar(b.e, f.Sha256))
		s, _ := b.g[0].s.examenes.De(4)
		dado["ahora"] = examenes.Comprimir(x)
		json.NewEncoder(w).Encode(examenes.Lista{Examenes: []examenes.EnLista{{Encargo: b.e, Orden: s.Orden, Conocidas: s.Conocidas, Abierto: true, Tengo: []examenes.Firmado{f}}}})
	}))
	for range 12 {
		b.g[0].leerListas(t.Context())
		b.g[0].copiarExamenes(t.Context(), ahora)
	}
	if van != 12 || *veces != maxDistintos+1 {
		t.Errorf("el malo enseña %d y se corrigen %d", van, *veces)
	}
	s, _ := b.g[0].s.examenes.De(4)
	if x, err := b.g[0].s.examenes.Leer(4, s.Orden[0]); err != nil || !strings.Contains(string(x), "el que cuenta") || s.Tengo[0].Nota.Mejora != 300 {
		t.Errorf("no le queda el que cuenta: %+v %v", s.Tengo[0].Nota, err)
	}
}

// Lo que este servidor propone en una ronda se vuelve a escribir si cambia lo que se examina, o qué exámenes entran. Si no cambia nada, es siempre la misma.
func TestLaNotaSeVuelveAEscribirSiCambiaLoQueEntra(t *testing.T) {
	b := nuevoTribunal(t, 600)
	for i := range 4 {
		b.llega(i, int64(100*i), time.Hour, 0)
	}
	s, _ := b.g[0].s.examenes.De(4)
	d, veces := &deNotas{escrita: map[string]*acciones.Accion{}}, 0
	pide := func(s examenes.Semana, l ...*examenes.Recibido) {
		t.Helper()
		a, err := d.laEscrita("la ronda", s, l, func() (*acciones.Accion, error) { veces++; return &acciones.Accion{}, nil })
		if ok(t, err); a != d.escrita["la ronda"] {
			t.Error("no da la que guarda")
		}
	}
	otra := s
	otra.Conocidas--
	for i, x := range []struct {
		s     examenes.Semana
		l     []*examenes.Recibido
		veces int
	}{{s, s.Tengo[:3], 1}, {s, s.Tengo[:3], 1}, {s, s.Tengo[1:], 2}, {otra, s.Tengo[1:], 3}, {otra, s.Tengo[1:], 3}} {
		if pide(x.s, x.l...); veces != x.veces {
			t.Errorf("la %d.ª vez la ha escrito %d veces, y eran %d", i+1, veces, x.veces)
		}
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
	n, a := b.propone(0, 1, b.p.Cuenta+60, 0, 1, 2)
	for range 3 { // sus tres puestos
		if d := b.dice(1, n, a, b.p.Cuenta+60, false); d != "" {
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

// Si en una semana hay varias carreras con trabajo, la nota de la que vale sale sola. La de otra no la firma ningún puesto sin permiso; pero si seis personas la han firmado a mano, tampoco la para nadie solo: han corregido cuál vale.
func TestConVariasCarrerasLaNotaSaleSolaYSePuedeCorregir(t *testing.T) {
	b := nuevoTribunal(t, 600)
	for i := range 3 {
		b.llega(i, 700, time.Hour, 0, 1)
	}
	ahora := b.p.Cuenta + 60
	n, a := b.propone(0, 1, ahora, 0, 1, 2)
	otra, ajena := n, n
	otra.Carrera, ajena.Carrera = strings.Repeat("9", 64), strings.Repeat("8", 64)
	if d := b.dice(1, otra, a, ahora, true); !strings.Contains(d, "todavía no sabe qué carreras compiten") {
		t.Errorf("sin haberlo mirado, de la que han firmado seis dice «%s»", d)
	}
	b.g[1].deNotas.varias.Store(uint32(4), lasDeUnaSemana{l: []asiento.Compite{{Carrera: b.e.Carrera, Puesto: 3}, {Carrera: otra.Carrera, Puesto: 9}}, mirado: time.Now()})
	for _, y := range []struct {
		que   string
		n     notas.Nota
		ya    bool
		firma bool
	}{
		{"la de la que vale", n, false, true},
		{"la de la que vale, ya anunciada", n, true, true},
		{"la de la otra, sin permiso", otra, false, false},
		{"la de la otra, que han firmado seis a mano", otra, true, true},
		{"la de una que no es de esa semana, aunque la hayan firmado seis", ajena, true, false},
	} {
		if d := b.dice(1, y.n, a, ahora, y.ya); (d == "") != y.firma {
			t.Errorf("%s: dice «%s»", y.que, d)
		}
	}
	b.g[1].avisarDeVarias(b.p.Tope - 1)
	if _, hay := b.g[1].deNotas.varias.Load(uint32(4)); !hay {
		t.Error("se le olvida antes de tiempo")
	}
	b.g[1].avisarDeVarias(b.p.Tope)
	if _, hay := b.g[1].deNotas.varias.Load(uint32(4)); hay {
		t.Error("no se le olvida nunca")
	}
	// La página lee esto mismo (web/pruebas).
	const dos = "en la semana 4 hay 2 carreras con trabajo: la 999999999999…, que abrió el puesto 9 y la 888888888888…, que abrió el puesto 3. Vale la primera, la del puesto 9, que va antes esa semana. Si no es la buena, tres puestos pueden vetar su nota y seis firmar la de otra"
	if x := hayVarias(4, []asiento.Compite{{Carrera: otra.Carrera, Puesto: 9}, {Carrera: ajena.Carrera, Puesto: 3}}, ""); x != dos || x != hayVarias(4, []asiento.Compite{{Carrera: otra.Carrera, Puesto: 9}, {Carrera: ajena.Carrera, Puesto: 3}}, otra.Carrera) {
		t.Error(x)
	}
	// Si la que va antes se enseñó cuando ya estaba fijado qué se examina, no es la que vale.
	if x := hayVarias(4, []asiento.Compite{{Carrera: otra.Carrera, Puesto: 9}, {Carrera: ajena.Carrera, Puesto: 3}}, ajena.Carrera); !strings.Contains(x, "con trabajo: la 888888888888…, que abrió el puesto 3 y la 999999999999…, que abrió el puesto 9. Vale la primera, la del puesto 3, que es la que conocían los puestos") {
		t.Error(x)
	}
	if x := hayVarias(4, []asiento.Compite{{Carrera: otra.Carrera, Puesto: 9}, {Carrera: ajena.Carrera, Puesto: 3}, {Carrera: n.Carrera, Puesto: 3}}, ""); !strings.Contains(x, "hay 3 carreras con trabajo: la 999999999999…, que abrió el puesto 9, la 888888888888…, que abrió el puesto 3 y la ") {
		t.Error(x)
	}
}

// Uno de los tres primeros del sorteo y otro que va detrás quieren poner la nota entre los dos: al honrado que falta le cortan la entrega, y cuando acaba el plazo su examen solo está en un servidor. Los demás no firman nada entonces: esperan, lo
// copian y echan en falta el suyo.
func TestAlAcabarElPlazoSeEsperaALosQueFaltan(t *testing.T) {
	const dia = 86400
	b := nuevoTribunal(t, dia)
	b.llega(0, 0, 40*time.Hour, 0, 1, 2)
	b.llega(2, 0, 40*time.Hour, 0) // cortado en los demás
	b.llega(1, 10_000, 40*time.Hour, 1, 2)
	b.llega(4, 10_000, 40*time.Hour, 1, 2)
	plazo := b.p.Cuenta + 2*b.p.Tanda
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
	if len(entran(s, b.p, dia, plazo+599)) != 0 || len(entran(s, b.p, dia, plazo+600)) != 3 {
		t.Error("este servidor no la propondría cuando toca")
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
	if s, _ = b.g[1].s.examenes.De(4); len(entran(s, b.p, dia, b.p.Cuenta)) != 3 {
		t.Error("con los tres primeros, espera")
	}
	if d := b.dice(2, n, a, plazo+1, false); d != "" || n.Mejora != 0 {
		t.Errorf("la de los tres primeros, de %d: «%s»", n.Mejora, d)
	}
	for dia, quiero := range map[int64]int64{6: 3, 48: 24, 600: 300, 1800: 600, 86400: 600} {
		if e := esperaPlazo(dia); e != quiero {
			t.Errorf("con un DIA de %d s se esperan %d", dia, e)
		}
	}
}

// Detrás de la gente conocida va el relleno, que la semana que abre la carrera un puesto malo son cuentas suyas. Con ellas no se firma nada si se conoce un examen de gente conocida que falta, ni si con los de ella basta, ni antes de que se acabe el
// tiempo.
func TestConElRellenoNoSeFirmaSiNoHaceFalta(t *testing.T) {
	const dia = 600
	conocen := func() *tribunal { return nuevoTribunal(t, dia, 5) } // los cinco primeros, del 0 al 4, son de gente conocida
	b := conocen()
	final := b.p.Cierra + esperaPlazo(dia)
	for _, i := range []int{2, 5, 6, 7} {
		b.llega(i, int64(1000*i), time.Hour, 0, 1)
	}
	espera := func(b *tribunal, que string, ahora int64, ya bool, quiero string, lugares ...int) {
		t.Helper()
		n, a := b.propone(0, 1, ahora, lugares...)
		if d := b.dice(1, n, a, ahora, ya); quiero == "" && d != "" || !strings.Contains(d, quiero) {
			t.Errorf("%s: dice «%s» y se esperaba «%s»", que, d, quiero)
		}
	}
	espera(b, "antes de llamarlos", b.p.Relleno-1, false, "no le tocaba", 2, 5)
	espera(b, "antes de que se acabe el tiempo", final-60, false, "todavía hay que esperar", 2, 5)
	espera(b, "al final, con el único de gente conocida y otro detrás", final, false, "", 2, 5)
	espera(b, "anunciada, lo mismo", final, true, "", 2, 5)
	espera(b, "con dos detrás, para que salga más", final, false, "sobra algún examen", 2, 5, 6)
	espera(b, "sin él", final, false, "le falta el examen de "+cuentaDe(b.orden[2]), 5, 6, 7)
	espera(b, "saltándose a uno del relleno", final, false, "le falta el examen de "+cuentaDe(b.orden[5]), 2, 6)
	b.llega(4, 9000, 0, 1)
	espera(b, "si acaba de llegar otro de gente conocida, no se exige", final, false, "", 2, 5)
	f := conocen()
	for _, i := range []int{5, 6, 7} {
		f.llega(i, int64(1000*i), time.Hour, 0, 1)
	}
	espera(f, "con tres del relleno, si de gente conocida no ha contestado nadie", final, false, "", 5, 6, 7)
	c := conocen()
	for _, i := range []int{2, 4, 5, 6} {
		c.llega(i, int64(1000*i), time.Hour, 0, 1)
	}
	espera(c, "callándose uno de gente conocida", final, false, "le falta el examen de "+cuentaDe(c.orden[4]), 2, 5, 6)
	espera(c, "con los dos de gente conocida y uno del relleno, para que salga más", final, false, "sobra algún examen", 2, 4, 5)
	espera(c, "con los dos de gente conocida", final, false, "", 2, 4)
	d := conocen()
	for _, i := range []int{2, 5, 6} {
		d.llega(i, int64(1000*i), time.Hour, 0, 1)
	}
	d.llega(4, 4000, time.Since(time.Unix(final-2*dia, 0)), 1) // aquí llevaba dos DIA cuando la anunciaron
	espera(d, "anunciada, callándose uno que aquí se conocía de hace mucho", final, true, "le falta el examen de "+cuentaDe(d.orden[4]), 2, 5, 6)
	// Si solo se conoce a dos, con los dos basta desde el principio, y lo que conteste el relleno no se echa en falta.
	e := nuevoTribunal(t, dia, 2)
	for _, i := range []int{0, 1, 3} {
		e.llega(i, int64(1000*i), time.Hour, 0, 1)
	}
	espera(e, "con los dos únicos conocidos", e.p.Cuenta+60, false, "", 0, 1)
}

// De cada puesto entra uno en la nota. Cuando se ha ido casi toda la gente de los demás, los dos que salen del puesto malo contestan siempre, y son dos de tres: la que los trae a los dos no la firma nadie.
func TestNoSeFirmaConDosDelMismoPuesto(t *testing.T) {
	const dia = 600
	b := nuevoTribunal(t, dia)
	todos, nombre := map[common.Address]int64{}, map[string]string{}
	for i := range 9 {
		n := fmt.Sprint("equipo", i)
		todos[common.HexToAddress(cuentaDe(n))], nombre[cuentaDe(n)] = 100, n
	}
	del := func(puesto int, quienes ...int) libro.DePuesto {
		x := libro.DePuesto{Puesto: puesto, Hizo: map[common.Address]int64{}}
		for _, i := range quienes {
			x.Hizo[common.HexToAddress(cuentaDe(fmt.Sprint("equipo", i)))] = 100
		}
		return x
	}
	for _, g := range b.g {
		ok(t, g.s.examenes.Poner(b.e, sha256.Sum256([]byte("azar")), []libro.DePuesto{del(9, 0, 1), del(2, 2), del(3, 3)}, todos))
	}
	q, _ := b.g[0].s.examenes.De(4)
	b.orden = nil
	for _, c := range q.Orden {
		b.orden = append(b.orden, nombre[c])
	}
	malo, honrado := slices.IndexFunc(q.De[:3], func(f string) bool { return f == "puesto 9" }), slices.Index(q.De, "puesto 2")
	if q.Conocidas != 4 || malo < 0 || honrado < 0 || q.De[3] != "puesto 9" { // en la primera vuelta, uno de cada uno; en la segunda solo queda el otro del 9
		t.Fatalf("el sorteo es %v, de %v", q.Orden, q.De)
	}
	for _, i := range []int{malo, 3, honrado} {
		b.llega(i, int64(1000*i), time.Hour, 0, 1)
	}
	final := b.p.Cierra + esperaPlazo(dia)
	n, a := b.propone(0, 1, final, malo, honrado, 3)
	if d := b.dice(1, n, a, final, false); !strings.Contains(d, "sobra algún examen") {
		t.Errorf("con los dos del malo y otro dice «%s»", d)
	}
	if n, a = b.propone(0, 1, final, malo, honrado); b.dice(1, n, a, final, false) != "" {
		t.Errorf("con uno de cada puesto dice «%s»", b.dice(1, n, a, final, false))
	}
}

// puestoQue dice lo que se le diga de una semana: qué se enseñó y a quién se conoce. Lo demás, como el de verdad.
type puestoQue struct {
	piezaPuesto
	enseno  *asiento.Examinable
	conocen []libro.DePuesto
	falta   error

	aspirantes []asiento.DeAspirante
	pendientes []string
	otra       *asiento.Examinable // otra carrera de la IA de la red que también se podría examinar
	vaAntes    bool                // y si va antes que la suya
}

func (p *puestoQue) VaAntes(context.Context, uint32, string, asiento.Examinable, asiento.Examinable) (bool, error) {
	return p.vaAntes, nil
}
func (p *puestoQue) ParaExaminar(context.Context, uint32, int64, ...int64) (*asiento.Examinable, error) {
	return p.enseno, nil
}
func (p *puestoQue) AspirantesYPendientes(context.Context, uint32, int64, ...int64) ([]asiento.DeAspirante, []string, error) {
	return p.aspirantes, p.pendientes, nil
}
func (p *puestoQue) ExaminarAspirante(_ context.Context, _ uint32, _ int64, aspirante, carrera, apunte string, _ ...int64) (*asiento.DeAspirante, error) {
	for _, x := range p.aspirantes {
		if x.Aspirante == aspirante && x.Carrera == carrera && x.Apunte == apunte {
			return &x, nil
		}
	}
	return nil, errors.New("aquí no está esa carrera")
}
func (p *puestoQue) Conocen(context.Context, uint32) ([]libro.DePuesto, error) {
	return p.conocen, p.falta
}
func (p *puestoQue) Examinar(_ context.Context, _ uint32, _ int64, carrera, apunte string, _ ...int64) (*asiento.Examinable, error) {
	for _, x := range []*asiento.Examinable{p.enseno, p.otra} {
		if x != nil && x.Carrera == carrera && x.Apunte == apunte {
			return x, nil
		}
	}
	return nil, errors.New("aquí no está esa carrera")
}

type azarFijo struct{}

func (azarFijo) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	return azar.Valor{Ronda: ronda, Azar: sha256.Sum256([]byte("azar"))}, nil
}

// Un puesto lee de la cadena si una semana ya tiene nota, y lo dice al enseñar el examen: anunciada por seis, aunque falte el aviso, o aprobada. La de una semana no cuenta para otra, ni la de la IA de la red para la de una aspirante.
func TestUnPuestoDiceQueYaHayNota(t *testing.T) {
	x := nuevaRedDePrueba(t, "ya hay nota", nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000} })
	x.red.Contratos.Registro = "0x" + strings.Repeat("a6", 20)
	ctx, n := t.Context(), func(c string) string { return strings.Repeat(c, 64) }
	dir, yo := carteraDePrueba(t)
	ok(t, x.mem.Sentar(ctx, 5, yo))
	s, _ := x.servidor(t.TempDir(), nil, dir)
	s.o.notasSolas = true
	s.abrirExamenes()
	e := examenes.Encargo{V: 1, Red: strings.ToLower(x.red.Contratos.Liquidador), Semana: 1, Carrera: n("c"), Apunte: n("d"), Huella: n("e"), Despues: n("1"), Ronda: examenes.PlazosDe(x.red, 1).Ronda(), Preguntas: 40}
	ella := e
	ella.Aspirante = n("5")
	ok(t, s.examenes.Poner(e, [32]byte{1}, nil, map[common.Address]int64{{7}: 1}))
	ok(t, s.examenes.Para(ella.Aspirante).Poner(ella, [32]byte{1}, nil, map[common.Address]int64{{7}: 1}))
	hora, err := x.mem.Ahora(ctx)
	ok(t, err)
	p := examenes.PlazosDe(x.red, 1)
	x.adelanto.Add(p.Abre + 1 - hora)
	m := http.NewServeMux()
	s.examenes.Rutas(m, func() int64 { return p.Abre + 1 })
	h := httptest.NewServer(m)
	t.Cleanup(h.Close)
	mira := func(que string, red, aspirante bool) {
		t.Helper()
		_, err := s.gestor.notasSolas(ctx, [tipos.NumPuestos]acciones.Visto{}, s.gestor.abiertas)
		ok(t, err)
		l, err := examenes.Ver(ctx, http.DefaultClient, h.URL)
		ok(t, err)
		if len(l.Examenes) != 2 {
			t.Fatalf("%s: enseña %d exámenes", que, len(l.Examenes))
		}
		for _, y := range l.Examenes {
			if quiero := map[bool]bool{true: aspirante, false: red}[y.Encargo.Aspirante != ""]; y.ConNota != quiero {
				t.Errorf("%s (de una aspirante, %v): dice que hay nota, %v", que, y.Encargo.Aspirante != "", y.ConNota)
			}
		}
	}
	anuncia := func(x *redDePrueba, semana uint32, aspirante string) {
		t.Helper()
		a := laAccion(notas.Nota{V: 1, Red: e.Red, Semana: semana, Carrera: n("c"), Apunte: n("d"), Ronda: 7, Examen: n("f"), Mejora: 5, Aspirante: aspirante}, "https://puesto.example", p.Abre+3*x.red.Perfil.Dia)
		c, _, err := a.ParaElContrato(x.red)
		ok(t, err)
		ok(t, x.mem.Anunciar(ctx, c))
	}
	mira("sin nada en la cadena", false, false)
	anuncia(x, 2, "")
	mira("con la de otra semana anunciada", false, false)
	anuncia(x, 1, "")
	mira("anunciada la de la IA de la red", true, false)
	ok(t, x.mem.Aprobar(ctx, notas.ClaveDe(ella.Aspirante, 1), [32]byte{3}, "https://puesto.example/nota.json"))
	mira("y aprobada la de la aspirante", true, true)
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
	ok(t, s.examenes.Poner(e, [32]byte{}, nil, nil))
	e.Aspirante, e.Despues, e.Antes, e.Usa, e.DeLaRed = n("5"), n("3"), n("4"), n("2"), n("6")
	ok(t, s.examenes.Para(e.Aspirante).Poner(e, [32]byte{}, nil, nil))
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
