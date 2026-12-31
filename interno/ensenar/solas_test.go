package ensenar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/azar"
	"colmena/interno/sobre"
	"colmena/mejora"
)

type azarFijo struct{ mal bool }

func (a azarFijo) Pedir(_ context.Context, r uint64) (azar.Valor, error) {
	if a.mal {
		return azar.Valor{}, errors.New("no hay red")
	}
	return azar.Valor{Ronda: r, Azar: sha256.Sum256([]byte{byte(r), byte(r >> 8), byte(r >> 16)})}, nil
}

// En cada momento le toca abrir a un solo puesto, a todos les sale el mismo, en nueve turnos les toca a los nueve, y el orden cambia.
func TestTurnosParaAbrir(t *testing.T) {
	c := ConfigSolas{Azar: azarFijo{}, Turno: 5 * time.Minute}
	vuelta := int64(9 * 300)
	ordenes := map[string]bool{}
	for v := range int64(6) {
		desde, orden := (700_000+v)*vuelta, []int{}
		for i := range int64(9) {
			a, err := c.leToca(context.Background(), time.Unix(desde+300*i, 0))
			b, _ := c.leToca(context.Background(), time.Unix(desde+300*i+299, 0))
			if err != nil || a != b || a < 0 || a > 8 {
				t.Fatalf("turno %d: %d y %d, %v", i, a, b, err)
			}
			orden = append(orden, a)
		}
		s := slices.Sorted(slices.Values(orden))
		if !slices.Equal(s, []int{0, 1, 2, 3, 4, 5, 6, 7, 8}) {
			t.Fatalf("no les toca a los nueve: %v", orden)
		}
		b, _ := json.Marshal(orden)
		ordenes[string(b)] = true
	}
	if len(ordenes) < 5 {
		t.Errorf("el orden casi no cambia: %d distintos en 6 vueltas", len(ordenes))
	}
	if _, err := (ConfigSolas{Azar: azarFijo{mal: true}, Turno: time.Minute}).leToca(context.Background(), time.Now()); err == nil {
		t.Error("sin azar no se sabe a quién le toca")
	}
}

// Una carrera es de una sola semana y acaba antes que ella. Lo que se abre al final, cuando la de antes ya ha acabado, es de la siguiente.
func TestSemanaDeUnaCarrera(t *testing.T) {
	const dia = 86400
	s := Semana{Genesis: 1_800_000_000, Dura: 7 * dia}
	for _, c := range []struct {
		que   string
		abre  int64 // desde el comienzo
		de    int64
		acaba int64
	}{
		{"antes de empezar", -dia, 0, 7*dia - 3600}, {"al empezar", 0, 0, 7*dia - 3600}, {"a mitad", 3 * dia, 0, 7*dia - 3600}, {"a falta de cuatro horas", 7*dia - 4*3600, 0, 7*dia - 3600},
		{"cuando acaba la de antes", 7*dia - 3600, 1, 14*dia - 3600}, {"la segunda", 7 * dia, 1, 14*dia - 3600},
	} {
		abre := s.Genesis + c.abre
		if d, a := s.De(abre), s.Acaba(abre)-s.Genesis; d != c.de || a != c.acaba {
			t.Errorf("%s: es de la semana %d y acaba en %d; esperaba %d y %d", c.que, d, a, c.de, c.acaba)
		}
		if acaba := s.Acaba(abre); !s.Vive(abre, acaba) || s.Vive(abre, acaba+3601) || acaba <= abre {
			t.Errorf("%s: tiene que durar hasta que acabe, y no más allá de su semana", c.que)
		}
	}
	if corta := (Semana{Genesis: 1000, Dura: 84}); corta.De(1000+84-3) != 1 || corta.Acaba(1000) != 1083 {
		t.Errorf("con semanas de prueba: %d %d", corta.De(1000+84-3), corta.Acaba(1000))
	}
	for dura, paso := range map[int64]float64{7 * dia: 900, 7 * 1800: 60, 7 * 12: 60, 0: 900, 90_000: 150} {
		if x := (Semana{Dura: dura}).paso(900); x != paso {
			t.Errorf("con semanas de %d s, pasos de %v", dura, x)
		}
	}
	if x := (Semana{}).Acaba(1000); x != 1000+7*dia {
		t.Errorf("sin saber la semana dura siete días: %d", x)
	}
}

func TestFrenos(t *testing.T) {
	if pocaMemoria(4_100_000_000) != "" || pocaMemoria(0) != "" || !strings.Contains(pocaMemoria(1<<30), "hacen falta 4 GB") {
		t.Error("memoria")
	}
	if pocoDisco(25e9, discoParaEmpezar) != "" || pocoDisco(0, discoParaEmpezar) != "" || pocoDisco(15e9, discoParaSeguir) != "" {
		t.Error("con sitio no se frena")
	}
	if x := pocoDisco(9e9, discoParaSeguir); !strings.Contains(x, "9,0 GB") || !strings.Contains(x, "10,0 GB") {
		t.Errorf("%q", x)
	}
	// Con el disco lleno no se abre ni se sigue ninguna, y se dice por qué.
	c := ConfigMesa{Datos: t.TempDir(), Prueba: &Prueba{Python: "/no/hay", Disco: 1 << 60}, Dice: func(string) {}, Serie: &DeSerie{}}
	if err := c.unaCarrera(context.Background(), "/no/hay", "/no/hay"); err == nil || !strings.Contains(err.Error(), "en el disco quedan") {
		t.Errorf("%v", err)
	}
}

func guardarCarrera(t *testing.T, datos, carpeta string, m mesaDePega, copias ...int) (d string) {
	t.Helper()
	d = filepath.Join(CarpetaMesas(datos), carpeta)
	pon := func(f, x string) {
		f = filepath.Join(d, filepath.FromSlash(f))
		if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o700), os.WriteFile(f, []byte(x), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	pon("mesa.json", string(m.conf()))
	e, _ := json.Marshal(map[string]any{"paso": m.paso, "fin": m.fin, "huella": sobre.ID([]byte(m.nombre))})
	pon("estado.json", string(e))
	pon("apuntes.jsonl", "{}\n")
	pon("aportes/000001-x.sobre", "grande")
	pon("estado-3-x.npy", "grande")
	for _, n := range copias {
		pon(copiaDe(n), "copia "+m.nombre+string(rune('0'+n%10)))
	}
	return d
}

// Antes de otra carrera se hace sitio: de las acabadas quedan los registros y lo último que aprendieron; de las que se dejaron a medias, nada.
func TestRecoger(t *testing.T) {
	datos := t.TempDir()
	m := func(n string, desde int64, fin bool, paso int) mesaDePega {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, desde: desde, fin: fin, paso: paso}
	}
	acabada := m("acabada", 100, true, 23)
	guardarCarrera(t, datos, carpetaPropia, acabada, 15, 23)
	aMedias := guardarCarrera(t, datos, "a-medias", m("a medias", 90, false, 7), 5)
	sigo := m("la que sigo", 200, false, 3)
	suya := guardarCarrera(t, datos, "la-que-sigo", sigo)
	for i := range carrerasQueQuedan + 1 {
		guardarCarrera(t, datos, "vieja-"+string(rune('a'+i)), m("vieja "+string(rune('a'+i)), int64(10+i), true, 4), 4)
	}
	var x Mesa
	_ = x.leer(sigo.conf())
	ConfigMesa{Datos: datos}.recoger(x.Carrera)
	_ = x.leer(acabada.conf())
	d := filepath.Join(CarpetaMesas(datos), x.Carrera[:16])
	hay := func(f string) bool { return existeFichero(filepath.Join(d, filepath.FromSlash(f))) }
	if existeFichero(filepath.Join(CarpetaMesas(datos), carpetaPropia)) || !hay("mesa.json") || !hay("apuntes.jsonl") || !hay(copiaDe(23)) || hay(copiaDe(15)) || hay("aportes") || hay("estado-3-x.npy") {
		t.Error("de una acabada tienen que quedar solo los registros y lo último que aprendió")
	}
	if existeFichero(aMedias) || !existeFichero(filepath.Join(suya, "aportes")) {
		t.Error("la que se dejó a medias sobra, y la que se va a seguir no se toca")
	}
	l := Finales(context.Background(), datos)
	if len(l) != carrerasQueQuedan || l[0].Paso != 23 && !slices.ContainsFunc(l, func(f Final) bool { return f.Carrera == x.Carrera && f.Paso == 23 }) {
		t.Errorf("quedan %d: %+v", len(l), l)
	}
	b, _ := os.ReadFile(filepath.Join(d, filepath.FromSlash(copiaDe(23))))
	if i := slices.IndexFunc(l, func(f Final) bool { return f.Carrera == x.Carrera }); i < 0 || l[i].Sha256 != sobre.ID(b) {
		t.Error("el sha256 de lo aprendido no es el suyo")
	}
	// La siguiente sigue a la última que acabó de las que se pagan.
	todas, ninguna := func(Mesa) string { return "" }, func(Mesa) string { return "no se paga" }
	if p := UltimaAcabada(datos, todas); p == nil || p.Carrera != x.Carrera || p.Paso != 23 || p.Huella != sobre.ID([]byte("acabada")) || UltimaAcabada(datos, ninguna) != nil {
		t.Errorf("desde dónde seguir: %+v", p)
	}
	// Se puede seguir desde ahí. Si del paso que se pide no hay copia, desde la más nueva que haya, con su huella. De una carrera que no está aquí, no.
	c, sabe := ConfigMesa{Datos: datos}, anadidoDePega(5)
	f := filepath.Join(d, filepath.FromSlash(copiaDe(23)))
	_ = os.WriteFile(f, sabe, 0o600)
	h, err := aprendido.Huella(sabe)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []*Paso{{x.Carrera, h, 23}, {x.Carrera, "otra", 23}, {x.Carrera, "otra", 30}} {
		if g, p := c.loDe(context.Background(), q); g != f || p.Paso != 23 || p.Huella != h || p.Carrera != x.Carrera {
			t.Errorf("%+v: %s %+v", q, g, p)
		}
	}
	for _, q := range []*Paso{nil, {x.Carrera, h, 9}, {strings.Repeat("9", 64), h, 23}} {
		if g, _ := c.loDe(context.Background(), q); g != "" {
			t.Errorf("%+v: %s", q, g)
		}
	}
}

// anadidoDePega es un safetensors con una sola matriz de 2x2.
func anadidoDePega(v byte) []byte {
	cab := []byte(`{"__metadata__":{"format":"pt"},"a.lora_A.weight":{"dtype":"F32","shape":[2,2],"data_offsets":[0,16]}}`)
	for len(cab)%8 != 0 {
		cab = append(cab, ' ')
	}
	b := binary.LittleEndian.AppendUint64(nil, uint64(len(cab)))
	return append(append(b, cab...), bytes.Repeat([]byte{0, 0, 128, v}, 4)...)
}

// Si hay varias que se pagan, todos van a la que se abrió antes, la vean por donde la vean: de cada semana se paga una. Y las que no se pagan, solo si no hay otra.
func TestTodosALaMisma(t *testing.T) {
	m := func(n string, desde int64, equipos int, primera string) string {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: equipos, desde: desde, primera: primera}.abrir(t)
	}
	tarde, antes, intrusa := m("tarde", 2000, 9, "0xpuesto"), m("antes", 1000, 1, "0xpuesto"), m("intrusa", 10, 50, "0xotro")
	paga := func(x Mesa) string {
		if x.Primera != "0xpuesto" {
			return "no la abrió ningún puesto"
		}
		return ""
	}
	for _, c := range []struct {
		urls  []string
		solo  bool
		sale  string
		marca string
	}{{[]string{tarde, antes, intrusa}, false, "antes", ""}, {[]string{intrusa, tarde}, false, "tarde", ""}, {[]string{intrusa}, false, "intrusa", "no la abrió ningún puesto"}, {[]string{intrusa}, true, "", ""}} {
		b := &Buscador{Fijas: c.urls, Todas: true, Paga: paga, SoloPaga: c.solo}
		l, _, err := b.Buscar(context.Background())
		if c.sale == "" {
			if !errors.Is(err, ErrNinguna) {
				t.Errorf("una que no se paga no cuenta: %v %v", l, err)
			}
			continue
		}
		if err != nil || l[0].Nombre != c.sale || l[0].NoPaga != c.marca {
			t.Errorf("esperaba %s: %+v %v", c.sale, l, err)
		}
	}
}

// Lo que trae el programa para abrir una carrera se entiende, y sus ficheros van dentro.
func TestDeSerie(t *testing.T) {
	s, err := leerSerie()
	if err != nil || s.Ejercicios < 20000 || string(s.Ajustes["segundos"]) != "900" || string(s.Ajustes["repasar_cada"]) != "2" || s.Relevo["azar"] != "drand" {
		t.Fatalf("%+v %v", s, err)
	}
	for _, f := range []string{s.Config, s.Tareas, "datos/grande/receta.json"} {
		if _, err := mejora.Codigo.ReadFile(f); err != nil {
			t.Error(err)
		}
	}
	for sha, x := range s.Aprendido {
		if !reCarrera.MatchString(sha) || x.Bytes == 0 || len(x.Fuentes) == 0 || !strings.HasPrefix(x.Fuentes[0], "https://") {
			t.Errorf("%s: %+v", sha, x)
		}
	}
	c := ConfigMesa{Crear: []string{"--minutos", "60", "--azar=ab", "--banco", "a", "b", "--relevo", `{"calla": 60.0}`}}
	if d := c.dichas(); d["--minutos"] != "60" || d["--azar"] != "ab" || d["--banco"] != "a" || len(d) != 4 {
		t.Errorf("%v", d)
	}
}
