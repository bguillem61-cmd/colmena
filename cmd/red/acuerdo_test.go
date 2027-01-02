package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/asiento"
	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/examenes"
	"colmena/interno/libro"
	"colmena/interno/mejoras"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

// puestoQueSabe dice una cosa si se le pregunta por lo que conocía a la hora de fijarlo, y otra si se le pregunta por lo que conoce ahora.
type puestoQueSabe struct {
	puestoQue
	ahora *asiento.Examinable
}

func (p *puestoQueSabe) ParaExaminar(_ context.Context, _ uint32, _ int64, sabido ...int64) (*asiento.Examinable, error) {
	if len(sabido) > 0 && sabido[0] > 0 {
		return p.enseno, nil
	}
	return p.ahora, nil
}

// azarALaHora no da una ronda que todavía no ha salido.
type azarALaHora struct{ ahora *int64 }

func (z azarALaHora) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	if azar.Instante(ronda) > *z.ahora {
		return azar.Valor{}, errors.New("esa ronda no ha salido")
	}
	return azar.Valor{Ronda: ronda, Azar: sha256.Sum256(fmt.Append(nil, "azar", ronda))}, nil
}

// Un servidor no dice qué se examina hasta que se ha fijado y ha salido el azar. Trampa: cuando ya no queda tiempo, el puesto que va el primero enseña un paso más de su carrera. Los exámenes que había se olvidaban, el reloj no volvía a empezar, y como «no habían contestado dos
// de gente conocida» entraba al momento el relleno, que son cuentas suyas: la nota entera era de él aunque contestara todo el mundo.
func TestElServidorFijaLoQueSeExaminaYNoLoCambia(t *testing.T) {
	x := nuevaRedDePrueba(t, "fija", nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000}; p.Dia = 86400 })
	dir, yo := carteraDePrueba(t)
	ok(t, x.mem.Sentar(t.Context(), 5, yo))
	s, _ := x.servidor(t.TempDir(), nil, dir)
	ahora, n := int64(0), func(c string) string { return strings.Repeat(c, 64) }
	s.seExamina(t, x.red, &ahora)
	g, u := s.gestor, map[common.Address]int64{common.HexToAddress(cuentaDe("ana")): 100, common.HexToAddress(cuentaDe("luis")): 100}
	p := &puestoQueSabe{puestoQue: puestoQue{piezaPuesto: g.uno(), enseno: &asiento.Examinable{Carrera: n("c"), Apunte: n("d"), Huella: n("e"), Unidades: u}}}
	p.ahora = p.enseno
	g.abiertas[5].p = p
	z := examenes.PlazosDe(x.red, 0)
	mira := func(cuando int64, abierto bool) examenes.Fijado {
		t.Helper()
		ahora, g.deNotas.repaso = cuando, map[uint32]time.Time{}
		err := g.vueltaExamenes(t.Context(), ahora)
		q, hay := s.examenes.Acuerdo(0).Tengo("")
		if hay != abierto || abierto && err != nil {
			t.Fatalf("a los %d s de la hora de fijarlo, lo dice %v: %v", cuando-z.Cuenta, hay, err)
		}
		if _, hay := s.examenes.De(0); hay {
			t.Error("llama a examinar él solo, sin que lo digan seis puestos")
		}
		return q
	}
	mira(z.Abre+60, false)
	mira(z.Cuenta-1, false)
	mira(z.Cuenta, false) // el azar sale unos segundos después
	era := mira(z.Cuenta+azar.Periodo+1, true)
	if era.Encargo.Apunte != n("d") || era.Encargo.Ronda != z.Ronda() {
		t.Errorf("examina %+v", era.Encargo)
	}
	p.ahora = &asiento.Examinable{Carrera: n("c"), Apunte: n("6"), Huella: n("7"), Unidades: u}
	for _, cuando := range []int64{z.Cuenta + 3600, z.Cierra + 3600} {
		if q := mira(cuando, true); q.Huella() != era.Huella() {
			t.Errorf("a los %d DIA de fijarlo examina otra cosa: hasta el paso %.8s…", (cuando-z.Cuenta)/x.red.Perfil.Dia, q.Encargo.Apunte)
		}
	}
}

// seExamina deja un servidor listo para seguir los exámenes, con lo aprendido que nombran las pruebas ya en su disco.
func (s *servidor) seExamina(t *testing.T, red perfil.Red, ahora *int64) {
	s.o.notasSolas, s.azar = true, azarALaHora{ahora}
	s.aprendido = mejoras.NuevaCustodia(mejoras.ConfigCustodia{Red: red, Dir: t.TempDir(), Puerta: puertaSorda{}, HTTP: http.DefaultClient, Puertas: func() []string { return nil }, Registro: s.reg})
	s.abrirExamenes()
	s.gestor.deNotas = deNotas{sin: map[uint32]bool{}, sabidos: map[string]string{}, listas: map[string]examenes.Lista{}, repaso: map[uint32]time.Time{}}
	for _, c := range []string{"e", "7", "8"} {
		sabe := []byte("lo que ha aprendido la " + c)
		ok(t, s.aprendido.Conservar(sabe))
		s.gestor.deNotas.sabidos[strings.Repeat(c, 64)] = sobre.ID(sabe)
	}
}

// nueveServidores de verdad, uno por puesto, que se leen por su puerta. Lo que ha visto cada uno en las carreras se dice en p.
type nueveServidores struct {
	red   perfil.Red
	z     examenes.Plazos
	s     [tipos.NumPuestos]*servidor
	p     [tipos.NumPuestos]*puestoQue
	ahora int64
	malo  func(a int) examenes.Lista // lo que le enseña el puesto 9 al que le pregunta
	lee   int                        // quién está preguntando
}

func nuevosNueve(t *testing.T, semilla string, malo bool) *nueveServidores {
	x := nuevaRedDePrueba(t, semilla, nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000}; p.Dia = 86400 })
	n := &nueveServidores{}
	var carteras [tipos.NumPuestos]string
	for i := range tipos.NumPuestos {
		dir, yo := carteraDePrueba(t)
		ok(t, x.mem.Sentar(t.Context(), i, yo))
		h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if n.s[i] != nil {
				r.URL.Path = strings.TrimPrefix(r.URL.Path, fmt.Sprintf("/a%d", i+1))
				conExamenes(http.NotFoundHandler(), n.s[i].examenes).ServeHTTP(w, r)
			} else if n.malo != nil {
				json.NewEncoder(w).Encode(n.malo(n.lee))
			} else {
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(h.Close)
		carteras[i], x.red.Puestos[i] = dir, perfil.Puesto{Dir: sobre.Dir(yo), URL: fmt.Sprintf("%s/a%d", h.URL, i+1)}
	}
	n.red, n.z = x.red, examenes.PlazosDe(x.red, 0)
	for i := range tipos.NumPuestos {
		if malo && i == tipos.NumPuestos-1 {
			break
		}
		s, _ := x.servidor(t.TempDir(), nil, carteras[i])
		s.seExamina(t, x.red, &n.ahora)
		n.p[i] = &puestoQue{piezaPuesto: s.gestor.uno()}
		s.gestor.abiertas[i].p = n.p[i]
		n.s[i] = s
	}
	return n
}

// miran todos una vez a una hora.
func (n *nueveServidores) miran(t *testing.T, ahora int64) {
	t.Helper()
	n.ahora = ahora
	for i, s := range n.s {
		if s != nil {
			n.lee = i
			if err := s.gestor.vueltaExamenes(t.Context(), ahora); err != nil {
				t.Fatalf("el puesto %d: %v", i+1, err)
			}
		}
	}
}

// examinan dice qué examen tiene abierto cada uno.
func (n *nueveServidores) examinan() map[string]int {
	l := map[string]int{}
	for _, s := range n.s {
		if s == nil {
			continue
		}
		dice := "nada"
		if q, hay := s.examenes.De(0); hay {
			dice = q.Fijado().Huella()
		}
		l[dice]++
	}
	return l
}

// Con los nueve servidores leyéndose de verdad. El puesto malo enseña una carrera a la mitad un segundo antes de fijarlo: cuatro examinarían una cosa y cuatro otra, y él le da la razón a cada uno, también cuando sale de rey. Hasta que coinciden no se llama a nadie, y después los
// ocho tienen el mismo encargo y el mismo sorteo.
func TestLosNueveServidoresAcabanExaminandoLoMismo(t *testing.T) {
	n, c := nuevosNueve(t, "partidos", true), func(c string) string { return strings.Repeat(c, 64) }
	hizo := map[common.Address]int64{common.HexToAddress(cuentaDe("ana")): 100, common.HexToAddress(cuentaDe("luis")): 70}
	una, otra := &asiento.Examinable{Carrera: c("c"), Apunte: c("d"), Huella: c("e"), Unidades: hizo}, &asiento.Examinable{Carrera: c("9"), Apunte: c("a"), Huella: c("7"), Unidades: hizo}
	for i, p := range n.p {
		if p != nil {
			p.enseno = []*asiento.Examinable{una, otra}[i%2]
		}
	}
	n.malo = func(a int) examenes.Lista {
		f := n.s[a].examenes.Acuerdo(0).Vista()
		return examenes.Lista{Fijan: []examenes.Fija{f}}
	}
	n.miran(t, n.z.Cuenta-60)
	largo := n.red.Perfil.Dia / 2
	v := 0
	for ; len(n.examinan()) != 1 || n.examinan()["nada"] > 0; v++ {
		if v > 12 {
			t.Fatalf("después de %d vueltas, %v", v, n.examinan())
		}
		for _, hace := range []int64{60, 120, largo/2 + 60, largo/2 + 120} {
			n.miran(t, n.z.Cuenta+int64(v)*largo+hace)
			if l := n.examinan(); v == 0 && l["nada"] != 8 {
				t.Fatalf("se llama a quien examina sin que coincidan: %v", l)
			}
		}
	}
	t.Logf("los ocho examinan lo mismo en la vuelta %d", v)
}

// En una red sana se abre el examen al minuto de fijarlo. A uno que se equivocó, porque le salió otro sorteo, y a uno que estaba apagado, les vale lo que dicen los demás.
func TestQuienSeEquivocaOEstabaApagadoCogeLoDeLosDemas(t *testing.T) {
	n, c := nuevosNueve(t, "sanos", false), func(c string) string { return strings.Repeat(c, 64) }
	hizo := map[common.Address]int64{common.HexToAddress(cuentaDe("ana")): 100, common.HexToAddress(cuentaDe("luis")): 70}
	for i, p := range n.p {
		p.enseno, p.conocen = &asiento.Examinable{Carrera: c("c"), Apunte: c("d"), Huella: c("e"), Unidades: hizo}, []libro.DePuesto{{Puesto: 3, Hizo: hizo}}
		switch i {
		case 0: // sin saber a quién se conocía
			p.conocen = soloLista(map[common.Address]int64{common.HexToAddress(cuentaDe("de la lista")): 1, common.HexToAddress(cuentaDe("otra")): 1})
		case 1: // apagado a esa hora: no le consta nada
			p.enseno = nil
		}
	}
	n.miran(t, n.z.Cuenta+30)
	n.miran(t, n.z.Cuenta+90)
	if l := n.examinan(); l["nada"] != 1 || len(l) != 2 {
		t.Errorf("minuto y medio después de fijarlo examinan %v", l)
	}
	for _, hace := range []int64{n.red.Perfil.Dia/4 + 60, n.red.Perfil.Dia/2 + 60, n.red.Perfil.Dia/2 + 120} {
		n.miran(t, n.z.Cuenta+hace)
	}
	if l := n.examinan(); len(l) != 1 || l["nada"] != 0 {
		t.Errorf("en la vuelta siguiente examinan %v", l)
	}
}

// Lo que dice otro se comprueba entero: con la misma carrera tienen que salir el mismo encargo y el mismo sorteo. Si cambia a quién le toca, o nombra una carrera que aquí no está, no vale.
func TestLoQueDiceOtroSeComprueba(t *testing.T) {
	n, c := nuevosNueve(t, "comprueban", true), func(c string) string { return strings.Repeat(c, 64) }
	hizo := map[common.Address]int64{common.HexToAddress(cuentaDe("ana")): 100, common.HexToAddress(cuentaDe("luis")): 70}
	for _, p := range n.p {
		if p != nil {
			p.enseno = &asiento.Examinable{Carrera: c("c"), Apunte: c("d"), Huella: c("e"), Unidades: hizo}
		}
	}
	n.miran(t, n.z.Cuenta+30)
	g := n.s[3].gestor
	a := n.s[3].examenes.Acuerdo(0)
	suyo, _ := n.s[2].examenes.Acuerdo(0).Tengo("")
	if err := g.tambienVale(t.Context(), 0, n.z, a, suyo, false, false); err != nil {
		t.Errorf("lo que dice otro, que es verdad: %v", err)
	}
	alReves, otra, peor := suyo, suyo, suyo
	alReves.Orden = []string{suyo.Orden[1], suyo.Orden[0]}
	otra.Encargo.Carrera = c("9")
	peor.Encargo.Antes = c("1")
	for que, f := range map[string]examenes.Fijado{"con otro sorteo": alReves, "de otra carrera": otra, "comparada con otra cosa": peor} {
		if g.tambienVale(t.Context(), 0, n.z, a, f, false, false) == nil {
			t.Error("da por bueno lo de otro ", que)
		}
	}
}

// Lo mismo con una aspirante, por su lado: su encargo lleva con qué se la compara, que es lo que se examina esa semana de la IA de la red, y a los nueve les sale igual. El que todavía está comprobando sus registros no dice que no la haya, y el que tiene otra que no tiene nadie más
// se queda sin ella. La de la IA de la red no espera por ninguna.
func TestLosNueveAcuerdanTambienLaAspirante(t *testing.T) {
	n, c := nuevosNueve(t, "con aspirante", false), func(c string) string { return strings.Repeat(c, 64) }
	hizo := map[common.Address]int64{common.HexToAddress(cuentaDe("ana")): 100, common.HexToAddress(cuentaDe("luis")): 70}
	var ids []string
	for _, a := range aspirantes.Dentro() {
		ids = append(ids, a.ID())
	}
	if len(ids) < 2 {
		t.Fatal("el programa trae ", len(ids))
	}
	de := func(id, carrera string) asiento.DeAspirante {
		return asiento.DeAspirante{Aspirante: id, Examinable: asiento.Examinable{Carrera: c(carrera), Apunte: c("b"), Huella: c("8"), Unidades: hizo}, Respaldo: 5}
	}
	for i, p := range n.p {
		p.enseno, p.conocen, p.aspirantes = &asiento.Examinable{Carrera: c("c"), Apunte: c("d"), Huella: c("e"), Unidades: hizo}, []libro.DePuesto{{Puesto: 3, Hizo: hizo}}, []asiento.DeAspirante{de(ids[0], "4")}
		switch i {
		case 4:
			p.aspirantes, p.pendientes = nil, []string{ids[0]}
		case 7:
			p.aspirantes = append(p.aspirantes, de(ids[1], "5"))
		}
	}
	n.miran(t, n.z.Cuenta-60) // que no acaban de arrancar
	n.miran(t, n.z.Cuenta+30)
	n.miran(t, n.z.Cuenta+90)
	n.miran(t, n.z.Cuenta+150)
	if l := n.examinan(); len(l) != 1 || l["nada"] > 0 {
		t.Errorf("de la IA de la red examinan %v", l)
	}
	salen := map[string]int{}
	for i, s := range n.s {
		los, hay := s.examenes.La(ids[0])
		q, abierto := examenes.Semana{}, false
		if hay {
			q, abierto = los.De(0)
		}
		if e := q.Encargo; !abierto || e.Aspirante != ids[0] || e.Carrera != c("4") || e.Respaldo != 5 || e.DeLaRed != sobre.ID([]byte("lo que ha aprendido la e")) || e.Ronda != n.z.Ronda() {
			t.Errorf("el puesto %d examina de la aspirante %+v", i+1, e)
		}
		salen[q.Fijado().Huella()]++
		if _, hay := s.examenes.La(ids[1]); hay {
			t.Errorf("el puesto %d examina la que solo tiene uno", i+1)
		}
	}
	if len(salen) != 1 {
		t.Errorf("no les sale lo mismo: %v", salen)
	}
	// Lo que dice otro de ella también se comprueba entero.
	a := n.s[2].examenes.Acuerdo(0)
	suyo, _ := n.s[0].examenes.Acuerdo(0).Tengo(ids[0])
	if err := n.s[2].gestor.tambienVale(t.Context(), 0, n.z, a, suyo, false, false); err != nil {
		t.Error(err)
	}
	if suyo.Encargo.Respaldo++; n.s[2].gestor.tambienVale(t.Context(), 0, n.z, a, suyo, false, false) == nil {
		t.Error("da por bueno un respaldo que no es")
	}
}
