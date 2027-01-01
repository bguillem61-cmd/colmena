package ensenar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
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

	"colmena/interno/aprendido"
	"colmena/interno/azar"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/mejora"
	"runtime"

	"github.com/ethereum/go-ethereum/crypto"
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
	pon(".viejos/000003-x.npy", "grande")
	pon(".marcas/000015.npz", "grande")
	for _, n := range copias {
		pon(copiaDe(n), "copia "+m.nombre+string(rune('0'+n%10)))
	}
	return d
}

// Quien lleva una mesa por su cuenta también hace sitio al empezar otra, pero solo con las que acabaron: una que abrió y dejó a medias es suya.
func TestUnaMesaSueltaHaceSitio(t *testing.T) {
	datos := t.TempDir()
	m := func(n string, fin bool) mesaDePega {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, fin: fin, paso: 9}
	}
	sigo := m("la que sigo", true)
	acabada, aMedias, suya := guardarCarrera(t, datos, "acabada", m("acabada", true), 5, 9), guardarCarrera(t, datos, carpetaPropia, m("a medias", false), 5, 9), guardarCarrera(t, datos, "sigo", sigo, 5, 9)
	ConfigMesa{Datos: datos}.aligerarLasDemas(sigo.id())
	hay := func(d, f string) bool { return existeFichero(filepath.Join(d, filepath.FromSlash(f))) }
	if hay(acabada, "aportes") || hay(acabada, ".viejos") || hay(acabada, ".marcas") || hay(acabada, "estado-3-x.npy") || hay(acabada, copiaDe(5)) || !hay(acabada, copiaDe(9)) || !hay(acabada, "apuntes.jsonl") {
		t.Error("de la acabada quedan los registros y lo último que aprendió")
	}
	for _, d := range []string{aMedias, suya} {
		if !hay(d, "aportes") || !hay(d, copiaDe(5)) {
			t.Errorf("%s no se toca", d)
		}
	}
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
	m := func(n string, desde int64, equipos int, abre string) string {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, paso: 5, equipos: equipos, desde: desde}.abiertaPor(abre).abrir(t)
	}
	tarde, antes, intrusa, paga := m("tarde", 2000, 9, "puesto"), m("antes", 1000, 1, "puesto"), m("intrusa", 10, 50, "otro"), deUnPuesto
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

func deUnPuesto(x Mesa) string {
	if x.Abre != cuentaDe("puesto") {
		return "no la abrió ningún puesto"
	}
	return ""
}

// Es el ataque del 31-12-2026: un servidor web con los ajustes de la carrera de verdad, que dice que la abrió un puesto un segundo antes. Con eso apagaba la buena en
// todos los servidores. Que la abrió un puesto lo tiene que probar una firma suya.
func TestElSenueloNoEngana(t *testing.T) {
	normal := mesaDePega{manifiesto: conocido, formato: "q4", abierta: true, equipos: 3}
	con := func(n string, desde int64, paso int, f func(*mesaDePega)) mesaDePega {
		m := normal
		m.nombre, m.desde, m.paso = n, desde, paso
		m = m.abiertaPor("puesto")
		if f != nil {
			f(&m)
		}
		return m
	}
	buena := con("buena", 2000, 3, nil)
	for que, m := range map[string]mesaDePega{
		"solo un servidor web":                                               con("pega", 1000, 0, func(m *mesaDePega) { m.firma, m.abrio = nil, nil }),
		"con su propia firma, sin pasos":                                     con("pega", 1000, 0, func(m *mesaDePega) { m.firma = claveDe("otro") }),
		"con un primer paso firmado por él":                                  con("pega", 1000, 4, func(m *mesaDePega) { m.firma, m.abrio = claveDe("otro"), claveDe("otro") }),
		"dice que lleva pasos y no los enseña":                               con("pega", 1000, 4, func(m *mesaDePega) { m.abrio = nil }),
		"de verdad la abrió un puesto, pero va después":                      con("tardía", 3000, 4, nil),
		"de un puesto y dice que antes, pero sin pasos":                      con("vacía", 1000, 0, nil),
		"de un puesto y abierta antes, pero ya acabó":                        con("vieja", 1000, 4, func(m *mesaDePega) { m.hasta = 5000 }),
		"de un puesto y abierta antes, pero se quedó sin nadie que la lleve": con("sola", 1000, 2, func(m *mesaDePega) { m.perdida = true }),
	} {
		b := &Buscador{Todas: true, Paga: deUnPuesto, Fijas: []string{m.abrir(t), buena.abrir(t)}}
		for _, solo := range []bool{false, true} {
			b.SoloPaga = solo
			if l, _, err := b.Buscar(context.Background()); err != nil || l[0].Nombre != "buena" {
				t.Errorf("%s: %+v %v", que, l, err)
			}
		}
	}
	// Recién abierta, la prueba su mesa; la de otro que la sigue, no, pero basta con que una lo haga.
	nueva := con("nueva", 1000, 0, nil)
	otra := nueva
	otra.firma = claveDe("vecino")
	u := otra.abrir(t)
	b := &Buscador{Todas: true, Paga: deUnPuesto, SoloPaga: true, Fijas: []string{u}}
	if _, _, err := b.Buscar(context.Background()); !errors.Is(err, ErrNinguna) {
		t.Errorf("solo con la de un vecino no se sabe: %v", err)
	}
	b.Fijas = []string{u, nueva.abrir(t)}
	if l, _, err := b.Buscar(context.Background()); err != nil || len(l) != 2 {
		t.Errorf("%+v %v", l, err)
	}
}

// Las mesas de los puestos van delante, y nadie pasa por una de ellas poniéndose en medio: la dirección también va firmada.
func TestLasMesasDeLosPuestosPrimero(t *testing.T) {
	m := mesaDePega{nombre: "una", manifiesto: conocido, formato: "q4", abierta: true, equipos: 3, desde: 1000, paso: 3}.abiertaPor("puesto")
	enMedio, vecina, adelantada := m, m, m
	enMedio.otraURL = "http://127.0.0.1:1"
	vecina.firma, adelantada.firma, adelantada.paso = claveDe("vecino"), claveDe("listo"), 900
	suya := m.abrir(t)
	b := &Buscador{Todas: true, Paga: deUnPuesto, EsPuesto: func(c string) bool { return c == cuentaDe("puesto") }, Fijas: []string{enMedio.abrir(t), adelantada.abrir(t), vecina.abrir(t), suya}}
	l, _, err := b.Buscar(context.Background())
	if err != nil || len(l) != 4 || l[0].URL != suya || l[0].Cuenta != cuentaDe("puesto") || l[3].Cuenta != "" {
		t.Fatalf("%+v %v", l, err)
	}
	anuncio := func(quien, u string) tipos.Sobre { return firmado(claveDe(quien), "mesa", map[string]any{"url": u}) }
	if x := b.dePuestos([]tipos.Sobre{anuncio("listo", "http://1.1.1.1:1"), anuncio("puesto", suya), {T: "mesa", C: "e30", F: "0x"}}); !slices.Equal(x, []string{suya}) {
		t.Errorf("%q", x)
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

// La mesa escribe en la carrera de qué red es, y la receta no cambia: los puestos que no lo miran la admiten igual.
func TestLaCarreraDiceDeQueRedEs(t *testing.T) {
	s, err := leerSerie()
	if err != nil {
		t.Fatal(err)
	}
	red := "0x" + strings.Repeat("aB", 20)
	opciones := func(red string, dichas map[string]string) string {
		c := ConfigMesa{Dice: func(string) {}, Serie: &DeSerie{Red: red, Azar: func(context.Context) (uint64, []byte, error) { return 9, make([]byte, 32), nil }}}
		dichas["--banco"], dichas["--manifiesto"] = "banco", "ficha"
		args, _, err := c.deSerie(t.Context(), s, dichas, "", t.TempDir(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if i := slices.Index(args, "--extras"); i >= 0 {
			return args[i+1]
		}
		return ""
	}
	dice := opciones(red, map[string]string{})
	if opciones("", map[string]string{}) != "" || opciones(red, map[string]string{"--extras": "{}"}) != "" {
		t.Error("sin red, o si la persona dice otros extras, no hay que escribirla")
	}
	conf := func(extras string) premios.Conf {
		var x any
		if err := json.Unmarshal([]byte(extras), &x); err != nil {
			t.Fatal(err)
		}
		c := map[string]any{"nombre": "ronda 9", "manifiesto": conocido, "banco": strings.Repeat("b", 64), "extras": x, "ajustes": map[string]any{"respuestas": 8, "max_fichas": 64}, "relevo": map[string]any{"calla": 30}}
		b, _ := json.Marshal(c)
		c["id"] = sobre.ID(b)
		b, _ = json.Marshal(c)
		r, err := premios.LeerConf(b)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	con, sin := conf(dice), conf("{}")
	if con.Red != strings.ToLower(red) || con.DeOtra(red) || !con.DeOtra("0x"+strings.Repeat("c1", 20)) || sin.DeOtra(red) {
		t.Errorf("dice %q: %+v", dice, con)
	}
	if con.Receta != sin.Receta || con.Reglas != sin.Reglas || con.ID == sin.ID {
		t.Error("la red tiene que cambiar el nombre de la carrera, que es lo que se firma, y no su receta")
	}
	for _, x := range []string{`{"red":"cualquier cosa"}`, `{"red":7}`, `[]`, `{"a2":"--mentir"}`} {
		if c := conf(x); c.Red != "" {
			t.Errorf("%s: %q", x, c.Red)
		}
	}
}

// Quien enseña pasa a otra carrera cuando conviene, y no antes.
func TestPasarseAOtraCarrera(t *testing.T) {
	m := func(n string, desde int64, paso int, abre string) mesaDePega {
		return mesaDePega{nombre: n, manifiesto: conocido, formato: "q4", abierta: true, paso: paso, equipos: 2, desde: desde}.abiertaPor(abre)
	}
	paga := deUnPuesto
	antes, esta, recien, despues, intrusa := m("antes", 1000, 5, "puesto"), m("esta", 2000, 5, "puesto"), m("recién", 2000, 0, "puesto"), m("después", 3000, 5, "puesto"), m("intrusa", 10, 5, "otro")
	for _, c := range []struct {
		que     string
		aqui    mesaDePega
		viva    bool
		otra    mesaDePega
		veces   int
		se      bool
		sinPaga bool
	}{
		{"las dos se pagan, la otra se abrió antes y esta no ha dado ningún paso", recien, true, antes, 1, true, false},
		{"las dos se pagan y avanzan, y la otra se abrió antes", esta, true, antes, 1, true, false},
		{"las dos se pagan, y esta, que se abrió antes, se ha quedado muy atrás", m("parada", 1500, 5, "puesto"), true, m("lejos", 1600, 15, "puesto"), 1, true, false},
		{"las dos se pagan, y esta, que se abrió antes, va algo por detrás", m("lenta", 1500, 5, "puesto"), true, m("rápida", 1600, 14, "puesto"), 5, false, false},
		{"la otra se abrió antes, pero se ha quedado muy atrás", m("larga", 1700, 15, "puesto"), true, antes, 5, false, false},
		{"la otra se abrió después", esta, true, despues, 5, false, false},
		{"esta no se paga y la otra sí", intrusa, true, despues, 1, true, false},
		{"la otra no se paga", esta, true, intrusa, 5, false, false},
		{"de esta ya no contesta nadie, pero solo ha pasado dos veces", esta, false, despues, 2, false, false},
		{"de esta ya no contesta nadie", esta, false, despues, 3, true, false},
		{"en una red que no paga por enseñar no se cambia por gusto", esta, true, antes, 5, false, true},
	} {
		b := &Buscador{Todas: true, Paga: paga, EsPuesto: func(c string) bool { return c == cuentaDe("puesto") }}
		if c.sinPaga {
			b.Paga = nil
		}
		u := "http://127.0.0.1:1"
		if c.viva {
			u = c.aqui.abrir(t)
		}
		b.Fijas = []string{u, c.otra.abrir(t)}
		var suya Mesa
		if err := suya.leer(c.aqui.conf()); err != nil {
			t.Fatal(err)
		}
		suya.URL = u
		if suya.Abre = c.aqui.primera; b.Paga != nil {
			suya.NoPaga = b.Paga(suya)
		}
		x, se, sinVer := &Ensenador{cfg: Config{Buscador: b, Firmante: deMentira{}}}, false, 0
		for range c.veces {
			se = se || x.hayOtraMejor(context.Background(), []Mesa{suya}, &sinVer)
		}
		if se != c.se {
			t.Errorf("%s: se pasa %v", c.que, se)
		}
	}
}

// Lo que se abre con otros ajustes, si la red no lo paga, solo si se pide a sabiendas. Un puesto y el servidor, nunca.
func TestNoSeAbreSinQuererUnaQueNoSePaga(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hace de Python un guion de sh; y en Windows no se llevan mesas ni se repasan registros")
	}
	d := t.TempDir()
	conf := mesaDePega{nombre: "a mi gusto", manifiesto: conocido, formato: "q4", abierta: true}.conf()
	if err := os.WriteFile(filepath.Join(d, "mesa.json"), conf, 0o600); err != nil {
		t.Fatal(err)
	}
	python := filepath.Join(d, "python") // hace de «enjambre.mesa crear»: deja la carrera donde se le dice
	guion := "#!/bin/sh\nwhile [ \"$1\" != --carpeta ]; do shift; done\nmkdir -p \"$2\" && cp '" + d + "/mesa.json' \"$2/mesa.json\" && echo '10 ejercicios'\n"
	if err := os.WriteFile(python, []byte(guion), 0o700); err != nil {
		t.Fatal(err)
	}
	var suya Mesa
	if err := suya.leer(conf); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		que, receta string
		exige, abre bool
		dice        string
	}{
		{"la paga la red", suya.Receta, true, true, ""},
		{"no la paga y no lo ha pedido", strings.Repeat("9", 64), true, false, "--sin-premio"},
		{"no la paga y la quiere igual", strings.Repeat("9", 64), false, true, "Ojo"},
	} {
		dicho := ""
		m := ConfigMesa{Datos: t.TempDir(), Firmante: nadie{}, Dice: func(s string) { dicho += s + "\n" }, Crear: []string{"--config", "x", "--banco", "x", "--lista", "x", "--manifiesto", "x", "--azar", "00"},
			Serie: &DeSerie{Receta: c.receta, Exige: c.exige}}
		donde := filepath.Join(CarpetaMesas(m.Datos), carpetaPropia)
		err := m.abrir(t.Context(), python, d, donde)
		if err != nil {
			dicho += err.Error()
		}
		if (err == nil) != c.abre || existeFichero(filepath.Join(donde, "mesa.json")) != c.abre || !strings.Contains(dicho, c.dice) {
			t.Errorf("%s: %v\n%s", c.que, err, dicho)
		}
	}
}

// Los turnos de un puesto cuyo servidor no puede llevar una mesa son de los demás: no se queda nadie esperando a quien no va a abrir nada.
func TestLosTurnosSonDeQuienPuede(t *testing.T) {
	preguntados := make([]atomic.Int32, 9)
	c := ConfigSolas{Azar: azarDeRonda{}, Turno: 5 * time.Minute, Puestos: func() map[int]Firmante { return map[int]Firmante{4: nadie{}} },
		NoLleva: func(_ context.Context, i int) bool { preguntados[i].Add(1); return i != 7 && i != 8 }}
	tocan, seguidos, antes := map[int]int{}, 0, -1
	ahora := time.Unix(1_800_000_000/2700*2700, 0)
	for i := range 90 {
		n, err := c.leToca(t.Context(), ahora.Add(time.Duration(i)*c.Turno))
		if err != nil {
			t.Fatal(err)
		}
		if tocan[n]++; n == antes {
			seguidos++
		}
		antes = n
	}
	if len(tocan) != 3 || tocan[4] != 30 || tocan[7] != 30 || tocan[8] != 30 || seguidos > 10 || preguntados[4].Load() != 0 {
		t.Errorf("les toca %v, %d seguidos; a sí mismo se pregunta %d veces", tocan, seguidos, preguntados[4].Load())
	}
	// Si todos dijeran que no, o no se puede preguntar, valen los nueve: mejor esperar que quedarse sin nadie.
	c.Puestos, c.NoLleva = func() map[int]Firmante { return nil }, func(context.Context, int) bool { return true }
	uno, _ := c.leToca(t.Context(), ahora)
	c.NoLleva = nil
	if otro, _ := c.leToca(t.Context(), ahora); uno != otro {
		t.Errorf("%d y %d", uno, otro)
	}
}

type azarDeRonda struct{}

func (azarDeRonda) Pedir(_ context.Context, r uint64) (azar.Valor, error) {
	return azar.Valor{Ronda: r, Azar: sha256.Sum256(fmt.Append(nil, r))}, nil
}

// Con el puerto ocupado por otro programa no se lanza nada: se dice cuál es y qué hacer, y en cuanto queda libre se sigue. Un servidor, además, avisa a los demás de que ahora no lleva mesa: su turno
// de abrir lo coge otro, y no se dan por malas las carreras que ya tenía.
func TestElPuertoDeLaMesaEstaOcupado(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza ninguna mesa, y en un Mac dos programas pueden escuchar a la vez en el mismo puerto")
	}
	var otro net.Listener
	puerto := 20000 // de los que el sistema no da a cualquiera que salga a internet: si no, al soltarlo se lo puede quedar otro
	for ; otro == nil && puerto < 32000; puerto++ {
		otro, _ = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", puerto))
	}
	if puerto--; otro == nil {
		t.Skip("no hay ningún puerto libre")
	}
	c := ConfigMesa{Datos: t.TempDir(), Puerto: puerto, Prueba: &Prueba{Python: "/no/hay", Disco: 1}, Dice: func(string) {}, Buscador: &Buscador{}, Registro: log.New(io.Discard, "", 0)}
	quiere := fmt.Sprintf("el puerto %d ya lo usa otro programa. Cierra ese programa o elige otro con --puerto", puerto)
	if err := c.unaCarrera(t.Context(), "/no/hay", "/no/hay"); err == nil || err.Error() != quiere || !errors.Is(err, errPuerto) {
		t.Errorf("%v", err)
	}
	c.Opcion = "--puerto-mesa"
	puede := true
	s := &solas{ConfigSolas: ConfigSolas{Mesa: c, Turno: time.Hour, Puestos: func() map[int]Firmante { return map[int]Firmante{0: nadie{}} }, Puedo: func(si bool) { puede = si }}, malas: map[string]int{}, poco: time.Second}
	if espera, err := s.vuelta(t.Context()); err == nil || err.Error() != quiere+"-mesa" || puede || espera != time.Second || len(s.malas) != 0 {
		t.Errorf("%v %v %v", espera, err, puede)
	}
	otro.Close()
	if err := c.puertoLibre(); err != nil {
		t.Error("ya está libre: ", err)
	}
}

// Si la mesa se cierra sola, lo último que ha dicho queda en el registro del programa, y a la persona se le dice dónde está el resto.
func TestQueDiceUnaMesaQueSeCierraSola(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza ninguna mesa")
	}
	d := t.TempDir()
	guion := filepath.Join(d, "python")
	if err := os.WriteFile(guion, []byte("#!/bin/sh\necho antes; echo 'OSError: se ha roto algo' >&2; exit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var reg strings.Builder
	c := ConfigMesa{Datos: d, Firmante: nadie{}, Prueba: &Prueba{Python: guion, Disco: 1}, Dice: func(string) {}, Registro: log.New(&reg, "", 0)}
	if err := os.MkdirAll(CarpetaMesas(d), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		reg.Reset()
		err := c.llevar(t.Context(), guion, d, filepath.Join(d, "x"), []string{"servir"}, func(Mesa, time.Duration) string { return "" })
		if err == nil || !strings.Contains(err.Error(), "se ha cerrado sola") || !strings.Contains(err.Error(), filepath.Join("mesas", "registro.txt")) {
			t.Fatal(err)
		}
		if s := reg.String(); !strings.Contains(s, "ha salido con 1") || strings.Count(s, "OSError: se ha roto algo") != 1 || strings.Contains(s, "===") {
			t.Errorf("%q", s)
		}
	}
}

// Lo que tiene que saber quien pone una mesa, como que nadie puede entrar en ella, se lo dice el programa.
func TestLoQueAvisaLaMesaLlegaAQuienLaPone(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fuera de Linux no se lanza ninguna mesa")
	}
	d := t.TempDir()
	guion := filepath.Join(d, "python")
	if err := os.WriteFile(guion, []byte("#!/bin/sh\necho '{\"t\": \"aviso\", \"texto\": \"NADIE PUEDE ENTRAR\"}' >&4; sleep 0.3; exit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var dicho []string
	c := ConfigMesa{Datos: d, Firmante: nadie{}, Prueba: &Prueba{Python: guion, Disco: 1}, Registro: log.New(io.Discard, "", 0), Dice: func(s string) { mu.Lock(); defer mu.Unlock(); dicho = append(dicho, s) }}
	if err := os.MkdirAll(CarpetaMesas(d), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = c.llevar(t.Context(), guion, d, filepath.Join(d, "x"), []string{"servir"}, func(Mesa, time.Duration) string { return "" })
	mu.Lock()
	defer mu.Unlock()
	if len(dicho) != 1 || dicho[0] != "NADIE PUEDE ENTRAR" {
		t.Errorf("%q", dicho)
	}
}

// Si ya no contesta ninguna de las puertas que se conocen, se pregunta a otras: las que se anuncian en el contrato. Mientras conteste una, no.
func TestSiNoQuedanPuertasSeBuscanOtras(t *testing.T) {
	da := func(s string) *httptest.Server {
		x := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, s) }))
		t.Cleanup(x.Close)
		return x
	}
	muerta, vecina, vacia := da("{}"), da(`{"mesas":["http://203.0.113.7:8090"]}`), da(`{"mesas":[]}`)
	muerta.Close()
	veces := 0
	b := &Buscador{Local: true, Puertas: func() []string { return []string{muerta.URL} }, Otras: func(context.Context) []string { veces++; return []string{muerta.URL, vecina.URL} }}
	if l := b.dePuertas(t.Context()); len(l) != 1 || l[0] != "http://203.0.113.7:8090" || veces != 1 {
		t.Errorf("%q, %d veces", l, veces)
	}
	b.Puertas = func() []string { return []string{muerta.URL, vacia.URL} }
	if l := b.dePuertas(t.Context()); len(l) != 0 || veces != 1 {
		t.Errorf("con una que contesta: %q, %d veces", l, veces)
	}
}

// Una carrera dura una semana. Tres fallos seguidos de su mesa dicen que no se puede seguir con ella; tres sueltos, en días distintos, no.
func TestLosFallosDeDiasDistintosNoSeSuman(t *testing.T) {
	s, mal := &solas{malas: map[string]int{}}, errors.New("la mesa se ha cerrado sola")
	for range 5 {
		s.apuntar("propia", time.Now().Add(-buenRato), mal)
	}
	if s.malas["propia"] != 1 {
		t.Errorf("tras cinco fallos en días distintos cuenta %d seguidos", s.malas["propia"])
	}
	for range 2 {
		s.apuntar("propia", time.Now(), mal)
	}
	if s.malas["propia"] != 3 {
		t.Errorf("tras tres seguidos cuenta %d", s.malas["propia"])
	}
	if s.apuntar("propia", time.Now(), nil); s.malas["propia"] != 0 {
		t.Error("una carrera que acaba bien sigue contada como mala")
	}
}

// Un servidor que se reinicia a mitad de semana sigue con su carrera aunque ya no quede sitio para empezar otra.
func TestLaCarreraEmpezadaPideMenosDisco(t *testing.T) {
	clave, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	c := falsa.Nueva(t.TempDir(), "la mía", clave, "")
	s := &solas{ConfigSolas: ConfigSolas{Mesa: ConfigMesa{Buscador: &Buscador{Paga: func(Mesa) string { return "" }}}}, malas: map[string]int{}}
	for _, x := range []struct {
		estado string
		pide   int64
	}{{`{"paso":0,"fin":false}`, discoParaEmpezar}, {`{"paso":300,"fin":false}`, discoParaSeguir}, {`{"paso":668,"fin":true}`, discoParaEmpezar}} {
		if err := os.WriteFile(filepath.Join(c.Dir, "estado.json"), []byte(x.estado), 0o600); err != nil {
			t.Fatal(err)
		}
		if n := s.discoQueHaceFalta(c.Dir); n != x.pide {
			t.Errorf("con %s pide %d", x.estado, n)
		}
	}
	if n := s.discoQueHaceFalta(t.TempDir()); n != discoParaEmpezar {
		t.Errorf("sin carrera pide %d", n)
	}
}

// Al acabar la carrera de una semana, una hora antes que ella, ya hay que enseñar a la IA de la siguiente. Hasta entonces, a la de esta, aunque una carrera que se abriera ya contase para la otra.
func TestLaSemanaQueToca(t *testing.T) {
	s := Semana{Genesis: 1_800_000_000, Dura: 7 * 86400}
	lunes := s.Genesis + 3*s.Dura
	for _, x := range []struct{ ahora, toca, seAbre int64 }{
		{s.Genesis - 9999, 0, 0}, {lunes - 3*3600 - 1, 2, 2}, {lunes - 3*3600, 2, 3}, {lunes - 3601, 2, 3}, {lunes - 3600, 3, 3}, {lunes, 3, 3}, {lunes + 600, 3, 3},
	} {
		if n := (s.Toca(x.ahora) - s.Genesis) / s.Dura; n != x.toca {
			t.Errorf("a %d s del lunes toca la semana %d, y es la %d", x.ahora-lunes, n, x.toca)
		}
		if n := (s.Empieza(x.ahora) - s.Genesis) / s.Dura; n != x.seAbre {
			t.Errorf("a %d s del lunes se abre una de la semana %d, y es la %d", x.ahora-lunes, n, x.seAbre)
		}
	}
}
