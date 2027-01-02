package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/asiento"
	"colmena/interno/ensenar"
	"colmena/interno/examenes"
	"colmena/interno/libro"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// puestoQueSigue apunta qué carreras le dicen que llevó hasta el final la mesa de su servidor, y lo que le mandan poner en Estado.
type puestoQueSigue struct {
	puestoQue
	suyas    []string
	historia *libro.Ensenaban
	examina  *asiento.Examinable
	noSabe   bool                              // todavía, cuál vale
	compiten atomic.Pointer[[]asiento.Compite] // lo lee otro hilo
	avisa    atomic.Value
}

func (p *puestoQueSigue) ParaExaminar(ctx context.Context, e uint32, hora int64, sabido ...int64) (*asiento.Examinable, error) {
	if p.noSabe {
		return nil, asiento.ErrTodavia
	}
	return p.puestoQue.ParaExaminar(ctx, e, hora, sabido...)
}
func (p *puestoQueSigue) Examinar(ctx context.Context, e uint32, hora int64, carrera, apunte string, _ ...int64) (*asiento.Examinable, error) {
	if p.examina != nil {
		return p.examina, nil
	}
	return p.puestoQue.Examinar(ctx, e, hora, carrera, apunte)
}
func (p *puestoQueSigue) LasQueCompiten(context.Context, uint32, int64) ([]asiento.Compite, error) {
	if l := p.compiten.Load(); l != nil {
		return *l, nil
	}
	return nil, nil
}
func (p *puestoQueSigue) Avisar(asunto, texto string) { p.avisa.Store(asunto + ": " + texto) }

func (p *puestoQueSigue) ParaSeguir(_ context.Context, _ uint32, suyas ...string) (string, string, int, bool) {
	p.suyas = suyas
	return "la que diga", "su huella", 3, true
}
func (p *puestoQueSigue) HistoriaDeEnsenar(context.Context, uint32) (*libro.Ensenaban, error) {
	return p.historia, nil
}

func conPuestoQueSigue(t *testing.T, semilla string) (*servidor, *puestoQueSigue, *redDePrueba) {
	x := nuevaRedDePrueba(t, semilla, nil, func(p *perfil.Perfil) { p.Ensenar = perfil.Ensenar{Parte: 700, Meta: 1000} })
	dir, yo := carteraDePrueba(t)
	ok(t, x.mem.Sentar(t.Context(), 5, yo))
	s, _ := x.servidor(t.TempDir(), nil, dir)
	p := &puestoQueSigue{puestoQue: puestoQue{piezaPuesto: s.gestor.uno()}}
	for _, a := range s.gestor.abiertas {
		if a != nil {
			a.p = p
		}
	}
	return s, p, x
}

// Si en una semana hay varias carreras con trabajo, en Estado se dice: cuáles, qué puesto abrió cada una y cuál vale. El examen sale igual. Mientras no se sabe cuál vale no se ponen a comprobar las demás, que la harían esperar; y en cuanto la semana tiene
// nota ya no hay nada que corregir.
func TestSiHayVariasCarrerasSeDiceEnEstado(t *testing.T) {
	s, p, x := conPuestoQueSigue(t, "varias")
	s.o.notasSolas, s.azar = true, azarFijo{}
	s.aprendido = mejoras.NuevaCustodia(mejoras.ConfigCustodia{Red: x.red, Dir: t.TempDir(), Puerta: puertaSorda{}, HTTP: http.DefaultClient, Puertas: func() []string { return nil }, Registro: s.reg})
	s.abrirExamenes()
	g, n, sabe := s.gestor, func(c string) string { return strings.Repeat(c, 64) }, []byte("lo que ha aprendido")
	ok(t, s.aprendido.Conservar(sabe))
	p.enseno = &asiento.Examinable{Carrera: n("c"), Apunte: n("d"), Huella: n("e"), Unidades: map[common.Address]int64{{1}: 100, {2}: 100, {3}: 100}}
	p.compiten.Store(&[]asiento.Compite{{Carrera: n("c"), Puesto: 5}, {Carrera: n("9"), Puesto: 9}})
	g.deNotas = deNotas{sin: map[uint32]bool{}, sabidos: map[string]string{n("e"): sobre.ID(sabe)}, listas: map[string]examenes.Lista{}, repaso: map[uint32]time.Time{}}
	fija := examenes.PlazosDe(x.red, 0).Cuenta
	p.noSabe = true
	if err := g.vueltaExamenes(t.Context(), fija+1); !errors.Is(err, asiento.ErrTodavia) {
		t.Fatal("no dice que le falta algo: ", err)
	}
	if _, mira := g.deNotas.varias.Load(uint32(0)); mira {
		t.Error("se pone a comprobar las demás sin saber todavía cuál vale")
	}
	p.noSabe = false
	avisa := func(que string, hay bool) {
		t.Helper()
		for range 200 {
			if v, _ := g.deNotas.varias.Load(uint32(0)); v != nil && !v.(lasDeUnaSemana).mirando {
				g.deNotas.varias.Store(uint32(0), lasDeUnaSemana{l: v.(lasDeUnaSemana).l}) // como si hubiera pasado un rato
			}
			ok(t, g.vueltaExamenes(t.Context(), fija+1))
			if a, _ := p.avisa.Load().(string); strings.HasPrefix(a, "varias_carreras: en la semana 0 hay 2 carreras con trabajo: la cccccccccccc…, que abrió el puesto 5 y la 999999999999…, que abrió el puesto 9. Vale la primera") == hay {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Errorf("%s: el aviso es «%v»", que, p.avisa.Load())
	}
	avisa("hay dos", true)
	if q, hay := s.examenes.Acuerdo(0).Tengo(""); !hay || q.Encargo.Carrera != n("c") {
		t.Errorf("no dice que se examine la que vale: %+v", q.Encargo)
	}
	avisa("y sigue", true)
	ok(t, x.mem.Aprobar(t.Context(), notas.Clave(0), [32]byte{1}, "https://ejemplo.invalid/x"))
	avisa("ya hay nota", false)
}

// La carrera siguiente parte de la que llevó este servidor hasta el final: su mesa rehízo cada paso. Una que dejó a medias, o que no se paga, no es ninguna de esas.
func TestLaQueSeAbreSigueALaQueLlevoEsteServidor(t *testing.T) {
	s, p, _ := conPuestoQueSigue(t, "sigue la suya")
	k := s.gestor.firmantes()[5].(firmanteClave).k
	ahora := time.Now().UnixMilli()
	guarda := func(nombre string, fin bool, abre int64) *falsa.Carrera {
		t.Helper()
		c := falsa.Abierta(t.TempDir(), nombre, k, abre)
		c.Paso(ahora, false, nil)
		c.Paso(ahora+1, fin, nil)
		d := filepath.Join(ensenar.CarpetaMesas(s.carpetaRed()), c.ID[:16])
		ok(t, os.CopyFS(d, os.DirFS(c.Dir)))
		b, _ := json.Marshal(map[string]any{"paso": 2, "fin": fin, "huella": strings.Repeat("a", 64)})
		ok(t, os.WriteFile(filepath.Join(d, "estado.json"), b, 0o600))
		sabe := filepath.Join(d, "copias", "paso-00002", "anadido")
		ok(t, os.MkdirAll(sabe, 0o700))
		ok(t, os.WriteFile(filepath.Join(sabe, "adapter_model.safetensors"), []byte("lo aprendido"), 0o600))
		return c
	}
	mira := func(que string, quiero ...string) {
		t.Helper()
		if c, h, n, hay := s.paraSeguir(t.Context()); !hay || c != "la que diga" || h != "su huella" || n != 3 {
			t.Fatalf("%s: sigue a «%s» %s %d %v", que, c, h, n, hay)
		}
		if !slices.Equal(p.suyas, quiero) {
			t.Errorf("%s: dice que ha llevado %v, y es %v", que, p.suyas, quiero)
		}
	}
	mira("sin ninguna")
	guarda("la que se dejó a medias", false, ahora-50)
	mira("con una a medias")
	c := guarda("la que llevó", true, ahora-100)
	mira("con una acabada", c.ID)
}

// Si seis personas aprueban la nota de otra carrera que la que valía por su orden, lo aprendido en ella no pasa solo a ser lo que usa la red: también lo tienen que firmar. Cuánta gente enseñó se mira en la que valía.
func TestLaNotaQueCorrigenLasPersonasNoCambiaSolaLaIA(t *testing.T) {
	s, p, _ := conPuestoQueSigue(t, "corrigen")
	n := func(c string) string { return strings.Repeat(c, 64) }
	p.enseno = &asiento.Examinable{Carrera: n("c"), Unidades: map[common.Address]int64{{1}: 100}}
	p.historia = &libro.Ensenaban{Semana: 1, Semanas: 1, De: map[common.Address]int64{{1}: 100}}
	con := func(carrera string) error {
		s.vistas.m = map[uint32]notaVista{9: {n: &notas.Aprobada{Nota: notas.Nota{Semana: 9, Carrera: carrera}}, firme: true}}
		return s.basta(t.Context(), 9)
	}
	if err := con(n("c")); err != nil {
		t.Errorf("la de la que valía no basta: %v", err)
	}
	if err := con(n("9")); err == nil || errors.Is(err, acciones.ErrPocaGente) || !strings.Contains(err.Error(), "la decidieron personas") {
		t.Errorf("la de otra basta: %v", err)
	}
	// Después de fijarlo, el puesto que iba antes enseña otra: la que valía es la que acordaron examinar los nueve. Si no, con eso paraba para siempre la mejora que sale de ella.
	s.examenes = examenes.NuevaGuarda(t.TempDir(), s.o.red, s.reg)
	e := examenes.Encargo{V: 1, Red: strings.ToLower(s.o.red.Contratos.Liquidador), Semana: 9, Carrera: n("c"), Apunte: n("d"), Huella: n("e"), Despues: n("1"), Ronda: 7, Preguntas: 40}
	ok(t, s.examenes.Poner(e, [32]byte{}, nil, nil))
	acordada := &asiento.Examinable{Carrera: n("c"), Apunte: n("d"), Unidades: p.enseno.Unidades}
	p.enseno, p.examina = &asiento.Examinable{Carrera: n("9"), Unidades: p.enseno.Unidades}, acordada
	s.vistas.m = map[uint32]notaVista{9: {n: &notas.Aprobada{Nota: notas.Nota{Semana: 9, Carrera: n("c"), Apunte: n("d")}}, firme: true}}
	if err := s.basta(t.Context(), 9); err != nil {
		t.Errorf("la que acordaron examinar ya no basta: %v", err)
	}
	if err := con(n("9")); err == nil || !strings.Contains(err.Error(), "la decidieron personas") {
		t.Errorf("la que se enseñó después basta: %v", err)
	}
}
