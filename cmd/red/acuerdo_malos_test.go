package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/asiento"
	"colmena/interno/examenes"
	"colmena/interno/libro"
	"colmena/interno/mesas"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// Lo que puede hacer un puesto malo con las listas que se leen los servidores cada minuto.

func letra(c string) string { return strings.Repeat(c, 64) }

// ensenan pone lo mismo en todos los puestos honrados: una carrera en la que han trabajado ana y luis, que son la gente conocida.
func (n *nueveServidores) ensenan() {
	hizo := map[common.Address]int64{common.HexToAddress(cuentaDe("ana")): 100, common.HexToAddress(cuentaDe("luis")): 70}
	for _, p := range n.p {
		if p != nil {
			p.enseno, p.conocen = &asiento.Examinable{Carrera: letra("c"), Apunte: letra("d"), Huella: letra("e"), Unidades: hizo}, []libro.DePuesto{{Puesto: 3, Hizo: hizo}}
		}
	}
}

// firmado dice que una cuenta ha entregado algo con ese sha256.
func firmado(t *testing.T, e examenes.Encargo, quien, sha string) examenes.Firmado {
	t.Helper()
	f := examenes.Firmado{Cuenta: cuentaDe(quien), Sha256: sha}
	var err error
	f.Firma, err = sobre.FirmarTexto(llaveDe(quien), examenes.TextoAFirmar(e, f.Sha256))
	ok(t, err)
	return f
}

// Trampa: un puesto dice que tiene el examen de una cuenta suya, repite el renglón miles de veces y no contesta cuando se le pide. Se intentaba bajar cada vez, hasta cinco minutos cada uno, y mientras tanto ni se corregía ni se acordaba nada: diez días con una sola lista. Ahora, uno de cada
// cuenta en cada vuelta, y un rato entre todos.
func TestUnaListaNoParaLaVueltaDeLosDemas(t *testing.T) {
	n := nuevosNueve(t, "no para", true)
	n.ensenan()
	n.miran(t, n.z.Cuenta+30)
	n.miran(t, n.z.Cuenta+90)
	q, hay := n.s[0].examenes.De(0)
	if !hay {
		t.Fatal("no se ha abierto")
	}
	var l examenes.Lista
	for v := range 40 {
		x := examenes.EnLista{Encargo: q.Encargo, Abierto: true}
		for i := range 15 {
			for _, quien := range []string{"ana", "luis"} {
				x.Tengo = append(x.Tengo, firmado(t, q.Encargo, quien, sobre.ID(fmt.Append(nil, "no existe ", v, i))))
			}
		}
		l.Examenes = append(l.Examenes, x)
	}
	var veces, tarda atomic.Int64
	n.malo = func(int) examenes.Lista {
		if veces.Add(1) > 1 {
			time.Sleep(time.Duration(tarda.Load()))
		}
		return l
	}
	n.miran(t, n.z.Cuenta+400)
	if veces.Load() != 8*(1+2) {
		t.Errorf("los ocho le piden %d cosas: la lista y, de cada cuenta, un examen", veces.Load())
	}
	antes := maxCopia
	defer func() { maxCopia = antes }()
	maxCopia = 200 * time.Millisecond
	tarda.Store(int64(time.Second))
	veces.Store(0)
	ini := time.Now()
	ok(t, n.s[0].gestor.vueltaExamenes(t.Context(), n.z.Cuenta+460))
	if d := time.Since(ini); d > 800*time.Millisecond || veces.Load() < 2 {
		t.Errorf("si no acaba de contestar, la vuelta dura %v, y le ha pedido %d cosas", d, veces.Load())
	}
	// Y mientras se está fijando lo de una semana no se le pide nada: los demás tienen que poder leer lo de este servidor en cinco minutos.
	tarda.Store(0)
	veces.Store(0)
	n.miran(t, n.z.Cuenta+200)
	if veces.Load() != 8 {
		t.Errorf("en los cinco primeros minutos los ocho le piden %d cosas", veces.Load())
	}
}

// Trampa: un puesto dice que lo que aprendió la carrera es un fichero que solo tiene él, y como ese, seis mil más. Se buscaban uno por uno, y antes que en las mesas. Ahora se pregunta antes a las mesas, y a cada servidor se le hace caso una vez.
func TestLoAprendidoSeBuscaPrimeroEnLasMesas(t *testing.T) {
	b := nuevoTribunal(t, 600)
	g := b.g[0]
	var mu sync.Mutex
	var va []string
	apunta := func(quien string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if x := quien + r.URL.Path; !slices.Contains(va, x) {
				va = append(va, x)
			}
			http.NotFound(w, r)
		}
	}
	mesa, malo := httptest.NewServer(apunta("mesa")), httptest.NewServer(apunta("malo"))
	defer mesa.Close()
	defer malo.Close()
	g.s.o.mesas = []string{mesa.URL}
	g.s.bajadas = &vigencias.Bajadas{HTTP: http.DefaultClient, Puertas: func() []string { return []string{malo.URL} }}
	g.deNotas.sabidos, g.deNotas.listas = map[string]string{}, map[string]examenes.Lista{}
	for s := range 2 {
		var l examenes.Lista
		for i := range 50 {
			e := b.e
			e.Despues = sobre.ID(fmt.Append(nil, "no existe ", s, i))
			l.Examenes = append(l.Examenes, examenes.EnLista{Encargo: e})
		}
		g.deNotas.listas[fmt.Sprint("el malo ", s)] = l
	}
	if _, err := g.loAprendido(t.Context(), b.e.Carrera, b.e.Apunte, b.e.Huella); err == nil {
		t.Fatal("no lo tenía nadie")
	}
	if len(va) != 3 || !strings.HasPrefix(va[0], "mesa") || !strings.HasPrefix(va[1], "malo") || !strings.HasPrefix(va[2], "malo") {
		t.Errorf("pregunta, por este orden, %q", va)
	}
}

// Trampa: los tres primeros contestaron hace un día, y aquí están, pero este servidor no ha podido corregirlos. El malo propone una nota que se los calla y lleva los que le convienen, y se firmaba: lo que no estaba corregido no se echaba en falta. Ahora se contesta que aún no, también cuando ya
// está anunciada. En cuanto se corrigen, que le faltan; y si no hay manera de corregirlos, que vale.
func TestNoSeFirmaUnaNotaQueSeCallaAlQueEstaSinCorregir(t *testing.T) {
	const dia = 600
	for _, falla := range []bool{false, true} {
		b := nuevoTribunal(t, dia, 9)
		for _, k := range []int{0, 1, 2} {
			b.sinCorregir(k, 24*time.Hour, 1)
		}
		for _, k := range []int{3, 5, 8} { // los que le convienen al malo, que es el servidor 0
			b.llega(k, 90_000, time.Hour, 0)
		}
		ahora := b.p.Cuenta + 3*b.p.Tanda + esperaPlazo(dia)
		n, a := b.propone(0, 1, ahora, 3, 5, 8)
		espera := func(cuando string) {
			t.Helper()
			for _, ya := range []bool{false, true} {
				if err := b.g[1].esLaNotaQueToca(t.Context(), n, a, ahora, ya); !errors.Is(err, acciones.ErrAunNo) || !strings.Contains(err.Error(), "sin corregir") {
					t.Errorf("%s, ya anunciada %v, dice: %v", cuando, ya, err)
				}
			}
		}
		corrige := func() {
			b.g[1].s.examenes.Corregir(t.Context(), func(_ context.Context, _ [32]byte, l [][]byte) (r []examenes.Corregido, _ error) {
				for _, x := range l {
					if falla && strings.Contains(string(x), `"antes":{`) {
						return nil, errors.New("el programa que corrige se queda colgado")
					}
					r = append(r, examenes.Corregido{Mejora: 700})
				}
				return r, nil
			})
		}
		espera("con los tres primeros sin corregir")
		if falla {
			for range 2 {
				corrige()
				espera("mientras lo intenta")
			}
		}
		corrige()
		err := b.g[1].esLaNotaQueToca(t.Context(), n, a, ahora, false)
		if falla && err != nil {
			t.Errorf("cuando ya se ve que no hay manera de corregirlos dice: %v", err)
		} else if !falla && (err == nil || errors.Is(err, acciones.ErrAunNo) || !strings.Contains(err.Error(), "le falta el examen")) {
			t.Errorf("ya corregidos dice: %v", err)
		}
	}
}

// sinCorregir deja un examen en un servidor como lo deja la puerta: guardado y sin nota.
func (b *tribunal) sinCorregir(lugar int, hace time.Duration, a int) {
	b.t.Helper()
	n := b.orden[lugar]
	x := append(examenes.Cabeza{Encargo: b.e, Cuenta: cuentaDe(n)}.Linea(), "\n"+contestado(b.e, "lo de "+n)...)
	ok(b.t, b.g[a].s.examenes.Recibir(4, firmado(b.t, b.e, n, sobre.ID(x)), examenes.Comprimir(x), b.p.Cierra))
	ruta := filepath.Join(b.g[a].s.carpetaRed(), "examenes", "4", "semana.json")
	c, err := os.ReadFile(ruta)
	ok(b.t, err)
	var s examenes.Semana
	ok(b.t, json.Unmarshal(c, &s))
	for _, r := range s.Tengo {
		if r.Cuenta == cuentaDe(n) {
			r.Visto = time.Now().Add(-hace).UnixMilli()
		}
	}
	c, _ = json.Marshal(s)
	ok(b.t, os.WriteFile(ruta, c, 0o600))
	b.g[a].s.abrirExamenes()
}

// Con servidores de verdad: los ocho honrados acaban de comprobar la carrera doce horas después de la hora de fijarlo, y el noveno dice mientras tanto que no hay nada que examinar. Con eso se quedaban sin examen para siempre.
func TestDecirQueNoHayNadaNoDejaSinExamen(t *testing.T) {
	n := nuevosNueve(t, "nada", true)
	n.ensenan()
	for _, p := range n.p[:8] {
		p.falta = asiento.ErrTodavia
	}
	n.malo = func(int) examenes.Lista {
		v := n.z.Vuelta(n.ahora)
		return examenes.Lista{Fijan: []examenes.Fija{{Vuelta: v, Mitad: n.ahora >= n.z.Mitad(v), Todas: true, Dice: map[string]examenes.Voz{"": {Tiene: "-", Repite: "-"}}}}}
	}
	for v := range int64(3) {
		for _, x := range []int64{60, 120, n.red.Perfil.Dia/4 + 60, n.red.Perfil.Dia/4 + 120} {
			n.ahora = n.z.Cuenta + v*n.red.Perfil.Dia/2 + x
			for i, s := range n.s[:8] {
				n.lee = i
				s.gestor.vueltaExamenes(t.Context(), n.ahora)
			}
		}
		for _, p := range n.p[:8] {
			p.falta = nil
		}
	}
	if l := n.examinan(); len(l) != 1 || l["nada"] > 0 {
		t.Errorf("tres vueltas después examinan %v", l)
	}
}

// Un puesto no cambia la carrera que enseñan con él otros cuatro por otra que también vale pero va detrás. Por otro paso de la misma, o por una que va antes, sí.
func TestNoSeCambiaPorUnaQueVaDetras(t *testing.T) {
	n := nuevosNueve(t, "va detrás", true)
	n.ensenan()
	otra := *n.p[2].enseno
	otra.Carrera, otra.Apunte, otra.Huella = letra("9"), letra("a"), letra("7")
	n.p[2].enseno = &otra
	n.p[3].otra = &otra
	n.miran(t, n.z.Cuenta+30)
	a, g := n.s[3].examenes.Acuerdo(0), n.s[3].gestor
	suyo, hay := n.s[2].examenes.Acuerdo(0).Tengo("")
	if !hay || suyo.Encargo.Carrera != otra.Carrera {
		t.Fatalf("el otro examinaría %+v", suyo.Encargo)
	}
	for _, x := range []struct{ va, antes, vale bool }{{false, true, false}, {true, true, true}, {false, false, true}} {
		n.p[3].vaAntes = x.va
		if err := g.tambienVale(t.Context(), 0, n.z, a, suyo, false, x.antes); (err == nil) != x.vale {
			t.Errorf("va antes %v, y se mira %v: %v", x.va, x.antes, err)
		}
	}
	paso := *n.p[3].enseno
	paso.Apunte, paso.Huella = letra("a"), letra("7")
	n.p[2].enseno, n.p[3].otra, n.p[3].vaAntes = &paso, &paso, false
	m := examenes.NuevoAcuerdo(0, "")
	ok(t, n.s[2].gestor.fijarExamen(t.Context(), 0, n.z, m))
	suyo, _ = m.Tengo("")
	if err := g.tambienVale(t.Context(), 0, n.z, a, suyo, false, true); err != nil || suyo.Encargo.Apunte != paso.Apunte {
		t.Errorf("otro paso de la misma carrera: %v", err)
	}
}

// Lo que se piden los servidores cada minuto no dice dos veces lo mismo: lo que ya está abierto va entre los exámenes, y quien lo lee sabe qué quiere decir su huella. En las vueltas siguientes siguen viendo que los nueve dicen lo mismo.
func TestLoQueYaEstaAbiertoNoSeRepite(t *testing.T) {
	n := nuevosNueve(t, "no se repite", false)
	n.ensenan()
	lee := func() (b []byte, l examenes.Lista) {
		t.Helper()
		r, err := http.Get(n.red.Puestos[4].URL + "/v1/examenes")
		ok(t, err)
		defer r.Body.Close()
		b, err = io.ReadAll(r.Body)
		ok(t, err)
		ok(t, json.Unmarshal(b, &l))
		return b, l
	}
	n.miran(t, n.z.Cuenta+30)
	antes, l := lee()
	if len(l.Examenes) != 0 || len(l.Fijan) != 1 || len(l.Fijan[0].Que) != 1 {
		t.Fatalf("antes de abrirlo enseña %+v", l)
	}
	n.miran(t, n.z.Cuenta+90)
	largo := n.red.Perfil.Dia / 2
	for _, x := range []int64{largo + 60, largo + largo/2 + 60, 2*largo + 60, 2*largo + 120} {
		n.miran(t, n.z.Cuenta+x)
	}
	luego, l := lee()
	if len(l.Examenes) != 1 || len(l.Fijan) != 1 || len(l.Fijan[0].Que) != 0 || l.Fijan[0].Dice[""].Tiene != l.Examenes[0].Fijado().Huella() {
		t.Errorf("ya abierto enseña %+v", l)
	}
	if v, err := examenes.Ver(t.Context(), http.DefaultClient, n.red.Puestos[4].URL); err != nil || v.Fijan[0].Que[v.Fijan[0].Dice[""].Tiene].Huella() != v.Fijan[0].Dice[""].Tiene {
		t.Errorf("y quien lo lee no sabe qué es: %+v %v", v.Fijan, err)
	}
	for i, s := range n.s {
		suyo, _ := s.examenes.Acuerdo(0).Tengo("")
		for j, h := range s.examenes.Acuerdo(0).Puntos[""].Oido {
			if h != suyo.Huella() {
				t.Errorf("dos vueltas después, el puesto %d no sabe qué dice el %d", i+1, j+1)
			}
		}
	}
	t.Logf("la lista, sin abrir y abierta: %d y %d bytes", len(antes), len(luego))
}

// Mesas se anuncian las que se quiera. Si unas cuantas no acaban de contestar, en el rato que se les da no se llega a preguntar a todas. Cada vez se empieza por otras: si no, a la buena no se llegaba nunca.
func TestCadaVezSePreguntaAntesAOtrasMesas(t *testing.T) {
	x := nuevaRedDePrueba(t, "mesas", nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000} })
	dir, yo := carteraDePrueba(t)
	ok(t, x.mem.Sentar(t.Context(), 5, yo))
	s, url := x.servidor(t.TempDir(), nil, dir)
	var ahora int64
	s.seExamina(t, x.red, &ahora)
	rato := ratoDeMesas
	defer func() { ratoDeMesas = rato }()
	ratoDeMesas = 150 * time.Millisecond
	var mu sync.Mutex
	vistas := map[int]bool{}
	for i := range 12 {
		h := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			mu.Lock()
			vistas[i] = true
			mu.Unlock()
			<-r.Context().Done()
		}))
		t.Cleanup(h.Close)
		a, err := mesas.Firmar(x.red, letra("c"), h.URL, time.Now(), func(s string) (string, error) { return sobre.FirmarTexto(llaveDe(fmt.Sprint("mesa ", i)), s) })
		ok(t, err)
		if n, err := mesas.Anunciar(t.Context(), http.DefaultClient, []string{url}, a); n != 1 {
			t.Fatal(err)
		}
	}
	primera := 0
	for i := range 8 {
		if _, err := s.gestor.loAprendido(t.Context(), letra("c"), letra("d"), letra("5")); err == nil {
			t.Fatal("no lo tenía nadie")
		}
		mu.Lock()
		if i == 0 {
			primera = len(vistas)
		}
		mu.Unlock()
	}
	mu.Lock()
	defer mu.Unlock()
	if primera != mesasALaVez || len(vistas) < mesasALaVez+3 {
		t.Errorf("la primera vez pregunta a %d mesas, y en ocho veces a %d de las 12", primera, len(vistas))
	}
}

// Qué aspirantes tenían aquí todos sus ficheros se mira lo primero al llegar la hora, aunque la carrera de la IA de la red todavía se esté comprobando, que puede tardar horas: para entonces ya se sabría a quién le toca examinar cada una.
func TestLoPrimeroAlFijarEsVerQueAspirantesEstaban(t *testing.T) {
	n := nuevosNueve(t, "lo primero", false)
	n.ensenan()
	p := &puestoQueApunta{puestoQue: n.p[0]}
	p.falta = asiento.ErrTodavia
	n.s[0].gestor.abiertas[0].p = p
	n.ahora = n.z.Cuenta - 30
	n.s[0].gestor.vueltaExamenes(t.Context(), n.ahora)
	p.preguntan = nil
	for _, hace := range []int64{30, 90} {
		n.ahora = n.z.Cuenta + hace
		n.s[0].gestor.vueltaExamenes(t.Context(), n.ahora)
	}
	if len(p.preguntan) < 2 || p.preguntan[0] != "aspirantes" || slices.Contains(p.preguntan[1:], "aspirantes") {
		t.Errorf("al fijarlo pregunta por %q", p.preguntan)
	}
}

// puestoQueApunta dice por qué se le pregunta, cuando ya se ha fijado.
type puestoQueApunta struct {
	*puestoQue
	preguntan []string
}

func (p *puestoQueApunta) ParaExaminar(ctx context.Context, e uint32, hora int64, sabido ...int64) (*asiento.Examinable, error) {
	p.preguntan = append(p.preguntan, "la red")
	return p.puestoQue.ParaExaminar(ctx, e, hora, sabido...)
}

func (p *puestoQueApunta) AspirantesYPendientes(ctx context.Context, e uint32, hora int64, sabido ...int64) ([]asiento.DeAspirante, []string, error) {
	if len(sabido) > 0 {
		p.preguntan = append(p.preguntan, "aspirantes")
	}
	return p.puestoQue.AspirantesYPendientes(ctx, e, hora, sabido...)
}
