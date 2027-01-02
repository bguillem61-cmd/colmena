package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/asiento"
	"colmena/interno/aspirantes"
	"colmena/interno/examenes"
	"colmena/interno/notas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// La nota de una aspirante sale igual que la de la IA de la red, y aparte: con sus exámenes, su clave y su nombre en la dirección. Los puestos firman la que toca y ninguna otra, y a la de la red no le pasa nada.
func TestLosPuestosPonenLaNotaDeUnaAspirante(t *testing.T) {
	b := nuevoTribunal(t, 600)
	id := func(c string) string { return strings.Repeat(c, 64) }
	e := b.e
	e.Carrera, e.Despues, e.Aspirante, e.Usa, e.PartidaEs = id("8"), id("3"), id("5"), "", "red"
	u, por := map[common.Address]int64{}, map[string]string{}
	for i := range 9 {
		n := fmt.Sprint("equipo", i)
		u[common.HexToAddress(cuentaDe(n))], por[cuentaDe(n)] = int64(100+i), n
	}
	r := `{"fichas":9,"final":"fin","texto":"algo"}`
	var l strings.Builder
	for i := range e.Total() {
		fmt.Fprintf(&l, `{"id":"%032d","red":%s,"suya":%s}`+"\n", i, r, r)
	}
	sale := []examenes.Corregido{{Mejora: 6000, Supera: 7000}, {Mejora: 100_000, Supera: 100_000}, {Mejora: 6500, Supera: 8000}}
	pronto := b.p.Cuenta + 60
	for _, g := range b.g {
		los := g.s.examenes.Para(e.Aspirante)
		if err := los.Poner(e, sha256.Sum256([]byte("azar")), nil, u); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := b.g[0].s.examenes.Para(e.Aspirante).De(4)
	for i, c := range sale {
		n := por[s.Orden[i]]
		x := append(examenes.Cabeza{Encargo: e, Cuenta: s.Orden[i]}.Linea(), "\n"+l.String()...)
		f := examenes.Firmado{Cuenta: s.Orden[i], Sha256: sobre.ID(x)}
		var err error
		if f.Firma, err = sobre.FirmarTexto(llaveDe(n), examenes.TextoAFirmar(e, f.Sha256)); err != nil {
			t.Fatal(err)
		}
		for _, g := range b.g[:2] {
			los := g.s.examenes.Para(e.Aspirante)
			if err := los.Recibir(4, f, examenes.Comprimir(x), pronto); err != nil {
				t.Fatal(err)
			}
			if err := los.Corregir(t.Context(), func(context.Context, [32]byte, [][]byte) ([]examenes.Corregido, error) {
				return []examenes.Corregido{c}, nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	g := b.g[0]
	s, _ = g.s.examenes.Para(e.Aspirante).De(4)
	base := g.baseDe(0)
	a, err := g.escribirNota(s, s.Cierre(b.p, pronto), base, rondaDeNota(b.p, pronto, 600).caduca)
	if err != nil {
		t.Fatal(err)
	}
	x, err := g.s.aprendido.Leer(a.Nota.Sha256)
	if err != nil {
		t.Fatal(err)
	}
	n, err := notas.Leer(x)
	if err != nil || n.Aspirante != e.Aspirante || n.Mejora != 6500 || n.Supera != 8000 || !strings.HasSuffix(a.Nota.Direccion, "/v1/ficheros/"+a.Nota.Sha256+"?aspirante="+e.Aspirante) || !strings.Contains(a.Motivo, "la aspirante") {
		t.Fatalf("%+v %+v %v", n, a, err)
	}
	c, _, err := a.ParaElContrato(b.red)
	if err != nil {
		b.red.Contratos.Registro = "0x" + strings.Repeat("a6", 20)
		if c, _, err = a.ParaElContrato(b.red); err != nil {
			t.Fatal(err)
		}
	}
	if y, es := acciones.NotaDeAccion(b.red, c, b.red.Contratos.Genesis+6*b.red.Perfil.Epoca()); !es || y.Semana != 4 || y.Aspirante() != e.Aspirante || !strings.Contains(acciones.Describir(b.red, c), "de la aspirante 555555555555…") {
		t.Error("por la cadena no se reconoce: ", y, es, acciones.Describir(b.red, c))
	}
	p, err := g.s.aprendido.Leer(n.Examen)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range []int{1, 2} { // el segundo servidor los tenía; el tercero los coge del paquete
		if err := b.g[j].s.aprendido.ConservarNota(x, p); err != nil {
			t.Fatal(err)
		}
		if d := b.dice(j, n, *a, pronto, false); d != "" {
			t.Errorf("el servidor %d no la firma: %s", j, d)
		}
	}
	for que, cambia := range map[string]func(*notas.Nota){
		"de otra aspirante":                func(n *notas.Nota) { n.Aspirante = id("6") },
		"como si fuera de la IA de la red": func(n *notas.Nota) { n.Aspirante, n.Supera = "", 0 },
		"de otra carrera":                  func(n *notas.Nota) { n.Carrera = id("9") },
		"comparada con otra":               func(n *notas.Nota) { n.Antes = id("9") },
	} {
		mala := n
		cambia(&mala)
		if b.dice(1, mala, *a, pronto, false) == "" {
			t.Error("firma una ", que)
		}
	}
	// Que esa semana haya varias carreras de la IA de la red no tiene que ver con la nota de la aspirante: ni la para, ni deja pasar otra.
	b.g[1].deNotas.varias.Store(uint32(4), lasDeUnaSemana{l: []asiento.Compite{{Carrera: b.e.Carrera, Puesto: 3}, {Carrera: id("9"), Puesto: 9}}, mirado: time.Now()})
	if d := b.dice(1, n, *a, pronto, false); d != "" {
		t.Error("lo de la IA de la red para la nota de una aspirante: ", d)
	}
	otra := n
	otra.Carrera = id("9")
	if b.dice(1, otra, *a, pronto, true) == "" {
		t.Error("da por buena la nota de una aspirante con una carrera de la red")
	}
	// Las que enseñan otros puestos no se mezclan con las de la red.
	var vistos [tipos.NumPuestos]acciones.Visto
	vistos[1] = acciones.Visto{Acciones: []acciones.Apunte{{Accion: a, Firma: "0x1"}}}
	ronda := rondaDeNota(b.p, pronto, 600)
	if k, q := len(b.g[2].deOtros(vistos, 4, ronda)), len(b.g[2].deOtros(vistos, 4, ronda, e.Aspirante)); k != 0 || q != 1 {
		t.Errorf("la de una aspirante sale %d veces entre las de la red y %d entre las suyas", k, q)
	}
	if s, _ := g.s.examenes.De(4); s.Encargo != b.e || len(s.Tengo) != 0 {
		t.Error("los exámenes de la IA de la red han cambiado")
	}
}

// Lo que practica la IA de siempre se lee del mismo sitio que en el examen, y es lo que dice el fichero de la que trae el programa.
func TestLoQuePracticaLaDeSiempre(t *testing.T) {
	grande, _ := aspirantes.Dentro().De("74b4eae99485d08299b848fb947279deb75bb2870d12fa77f498083a1d0104d9")
	var a, b map[string][]int
	if json.Unmarshal([]byte(deSerie()), &a) != nil || json.Unmarshal([]byte(grande.Tareas), &b) != nil || len(a) < 5 || fmt.Sprint(a) != fmt.Sprint(b) {
		t.Error(deSerie(), grande.Tareas)
	}
	if n := examenes.Suyas(1500, a, b); n != 0 {
		t.Error("de lo mismo que practica la red le hace preguntas suyas: ", n)
	}
}

// A quien enseña a la IA de la red le toca también examinar a las aspirantes: primero el de la red, después el de ellas, y cada uno acaba en su sitio.
func TestExaminaTambienALaAspirante(t *testing.T) {
	x, ctx := nuevaEscuela(t), t.Context()
	id := func(c string) string { return strings.Repeat(c, 64) }
	ella := x.e
	ella.Carrera, ella.Despues, ella.Aspirante, ella.PartidaEs, ella.Suyas, ella.Usa = id("8"), id("3"), id("5"), "red", 2, id("1")
	for i := range 3 {
		x.dicen(t, i, x.e)
		if err := x.g[i].Para(ella.Aspirante).Poner(ella, sha256.Sum256([]byte("azar")), nil, x.unid); err != nil {
			t.Fatal(err)
		}
	}
	ana := x.alumno(t, "ana")
	entrega := func(quiero examenes.Encargo, lineas string) {
		t.Helper()
		q, err := ana.Toca(ctx)
		if err != nil || q == nil || q.Aspirante != quiero.Aspirante || q.Preguntas != quiero.Total() || string(q.Cabeza) != string(examenes.Cabeza{Encargo: quiero, Cuenta: cuentaDe("ana")}.Linea()) {
			t.Fatalf("le toca %+v %v", q, err)
		}
		f := filepath.Join(t.TempDir(), "examen.jsonl")
		if err := os.WriteFile(f, append(q.Cabeza, "\n"+lineas...), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ana.Entregar(ctx, q, f); err != nil {
			t.Fatal(err)
		}
	}
	entrega(x.e, contestado(x.e, "lo de la red"))
	var l strings.Builder
	r := `{"fichas":9,"final":"fin","texto":"algo"}`
	for i := range ella.Total() {
		fmt.Fprintf(&l, `{"id":"%032d","red":%s,"suya":%s}`+"\n", i, r, r)
	}
	entrega(ella, l.String())
	if q, err := ana.Toca(ctx); q != nil || err != nil {
		t.Errorf("le vuelve a tocar: %+v %v", q, err)
	}
	for i, g := range x.g {
		a, _ := g.De(4)
		b, _ := g.Para(ella.Aspirante).De(4)
		if len(a.Tengo) != 1 || len(b.Tengo) != 1 || a.Tengo[0].Sha256 == b.Tengo[0].Sha256 {
			t.Errorf("el servidor %d tiene %d de la red y %d de la aspirante", i, len(a.Tengo), len(b.Tengo))
		}
	}
	// Lo que hay que bajar: de la aspirante, su fichero y lo suyo; de la red, lo que usa. Partió de lo mismo que la red, así que nada más.
	falta := fmt.Sprint(ana.hacenFalta(ella))
	for _, sha := range []string{ella.Aspirante, ella.Despues, ella.Usa} {
		if !strings.Contains(falta, sha) {
			t.Errorf("no baja %.8s: %s", sha, falta)
		}
	}
}
