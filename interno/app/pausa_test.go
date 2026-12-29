package app

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDecidir(t *testing.T) {
	a := deFabrica().Ajustes
	sinPausa, bateria := a, a
	sinPausa.PausaEnUso = false
	bateria.SoloEnchufado = false
	uso := func(d time.Duration, e Energia) Senales { return Senales{Uso: UsoConocido, Inactivo: d, Energia: e} }
	for _, c := range []struct {
		que      string
		s        Senales
		a        Ajustes
		ya       bool
		trabajar bool
		despacio bool
		motivo   string
	}{
		{"nadie y enchufado", uso(time.Hour, Enchufado), a, false, true, false, ""},
		{"justo a los 3 minutos", uso(3*time.Minute, Enchufado), a, false, true, false, ""},
		{"un segundo antes", uso(3*time.Minute-time.Second, Enchufado), a, false, false, false, PausaEnUso},
		{"tecleando", uso(0, Enchufado), a, false, false, false, PausaEnUso},
		{"tecleando, «ya»", uso(0, Enchufado), a, true, true, true, ""},
		{"libre, «ya»: a toda velocidad", uso(time.Hour, Enchufado), a, true, true, false, ""},
		{"tecleando sin esa pausa", uso(0, Enchufado), sinPausa, false, true, false, ""},
		{"batería", uso(time.Hour, ConBateria), a, false, false, false, PausaSinLuz},
		{"batería, «ya»", uso(0, ConBateria), a, true, false, false, PausaSinLuz},
		{"batería permitida", uso(time.Hour, ConBateria), bateria, false, true, false, ""},
		{"no se sabe la corriente", uso(time.Hour, EnergiaDesconocida), a, false, true, false, ""},
		{"no se sabe el uso", Senales{Energia: Enchufado}, a, false, true, true, ""},
		{"no se sabe el uso ni importa", Senales{Energia: Enchufado}, sinPausa, false, true, false, ""},
		{"servidor", Senales{Uso: SinPersona, Energia: Enchufado}, a, false, true, false, ""},
		{"calor", Senales{Uso: SinPersona, Energia: Enchufado, MuyCalor: true}, a, true, false, false, PausaPorCalor},
	} {
		d := Decidir(c.s, c.a, c.ya)
		if d.Trabajar != c.trabajar || d.Despacio != c.despacio || d.Motivo != c.motivo {
			t.Errorf("%s: %+v", c.que, d)
		}
		if !d.Trabajar && d.Motivo == "" {
			t.Errorf("%s: pausa sin razón", c.que)
		}
	}
	if d := Decidir(uso(100*time.Second, Enchufado), a, false); d.SigueEn == nil || *d.SigueEn != 80 {
		t.Error("cuenta atrás", d.SigueEn)
	}
	if d := Decidir(uso(time.Second, Enchufado), a, false); d.SigueEn != nil {
		t.Error("con la persona tecleando no hay cuenta atrás")
	}
}

func TestLeerMac(t *testing.T) {
	if d, ok := interpretarIoreg("+-o IOHIDSystem\n    {\n      \"HIDIdleTime\" = 183250000000\n      \"X\" = 1\n"); !ok || d != 183250*time.Millisecond {
		t.Error(d, ok)
	}
	if _, ok := interpretarIoreg("nada"); ok {
		t.Error("inventa un dato")
	}
	for s, q := range map[string]Energia{
		"Now drawing from 'AC Power'\n -InternalBattery-0 (id=1)\t100%; charged;": Enchufado,
		"Now drawing from 'Battery Power'\n -InternalBattery-0\t80%; discharging": ConBateria,
		"Now drawing from 'UPS Power'\n":                                          ConBateria,
		"":                                                                        EnergiaDesconocida,
	} {
		if e := interpretarPmset(s); e != q {
			t.Errorf("%q: %v", s, e)
		}
	}
	if !interpretarTermico("CPU_Scheduler_Limit = 100\n\tCPU_Speed_Limit \t= 50\n") || interpretarTermico("CPU_Speed_Limit = 100") || interpretarTermico("No thermal warning level has been recorded") {
		t.Error("temperatura")
	}
}

func TestAjustesGuardados(t *testing.T) {
	dir := t.TempDir()
	g, err := leerGuardado(dir)
	if err != nil || !g.Ajustes.SoloEnchufado || g.Ajustes.Arranque || g.Encendido {
		t.Fatal("valores de fábrica", g, err)
	}
	g.Ajustes.MinutosLibre, g.Encendido = 7, true
	if err := g.escribir(dir); err != nil {
		t.Fatal(err)
	}
	if h, err := leerGuardado(dir); err != nil || h.Ajustes.MinutosLibre != 7 || !h.Encendido {
		t.Fatal(h, err)
	}
	// Un fichero estropeado o con valores imposibles no deja el programa sin abrir.
	for _, s := range []string{"{", `{"ajustes":{"huecos":-3,"huecos_max":0,"minutos_libre":900}}`} {
		if err := os.WriteFile(filepath.Join(dir, ficheroAjustes), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		h, _ := leerGuardado(dir)
		if h.Ajustes.Huecos != 1 || h.Ajustes.HuecosMax != 1 || h.Ajustes.MinutosLibre != 3 {
			t.Errorf("%s: %+v", s, h.Ajustes)
		}
	}
}

func TestIconos(t *testing.T) {
	im, err := png.Decode(bytes.NewReader(IconoPNG(64, true)))
	if err != nil || im.Bounds().Dx() != 64 {
		t.Fatal(err)
	}
	if _, _, _, a := im.At(0, 0).RGBA(); a != 0 {
		t.Error("la esquina debía ser transparente")
	}
	b := IconoICO(true, 16, 32, 256)
	le := binary.LittleEndian
	if le.Uint16(b[2:]) != 1 || le.Uint16(b[4:]) != 3 {
		t.Fatal("cabecera .ico")
	}
	for i := range 3 {
		e := b[6+16*i:]
		tam, pos := int(le.Uint32(e[8:])), int(le.Uint32(e[12:]))
		if pos+tam > len(b) || i == 2 && (e[0] != 0 || !bytes.HasPrefix(b[pos:], []byte("\x89PNG"))) || i < 2 && le.Uint32(b[pos:]) != 40 {
			t.Fatalf("imagen %d mal puesta", i)
		}
		if i == 2 && pos+tam != len(b) {
			t.Fatal("sobran bytes")
		}
	}
	c := IconoICNS()
	if string(c[:4]) != "icns" || int(binary.BigEndian.Uint32(c[4:])) != len(c) {
		t.Fatal("cabecera .icns")
	}
}

// El nombre visible sale de un solo sitio.
func TestNombre(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "spec", "nombres.json"))
	if err != nil {
		t.Fatal(err)
	}
	var n struct{ Red string }
	if err := json.Unmarshal(b, &n); err != nil || n.Red != Nombre {
		t.Fatalf("spec/nombres.json dice %q y el programa %q", n.Red, Nombre)
	}
}

func TestFrases(t *testing.T) {
	for _, c := range [][2]string{{"parado", ""}, {"preparando", "bajando"}, {"preparando", "comprobando"}, {"preparando", "arrancando"}, {"preparando", "probando"},
		{"trabajando", "examinando"}, {"trabajando", "revisando"}, {"espera", "turno"}, {"espera", "sin_trabajo"}, {"espera", "sin_red"}, {"espera", "sin_azar"},
		{"pausa", "en_uso"}, {"pausa", "sin_enchufe"}, {"pausa", "chat"}, {"pausa", "calor"}, {"error", "motor"}, {"error", "disco"}, {"error", "memoria"}, {"error", "descarga"}, {"error", "version"}} {
		e := Estado{Fase: c[0]}
		if c[1] != "" {
			e.Motivo = &c[1]
		}
		if f := Frase(e); f == "" || f == c[0] || !strings.ContainsAny(f[len(f)-1:], ".…") && !strings.HasSuffix(f, "…") {
			t.Errorf("%v: %q", c, f)
		}
	}
	sinRed, detalle := Estado{Fase: "parado", Funciones: []string{"chat", "ajustes", "salir"}}, "No puedo bajar la IA. Lo vuelvo a intentar solo."
	if f := Frase(sinRed); strings.Contains(f, "Empezar") {
		t.Errorf("sin red no hay botón de empezar: %q", f)
	}
	if f := Frase(Estado{Fase: "error", Motivo: punt("descarga"), Detalle: &detalle}); f != detalle {
		t.Errorf("la misma frase dos veces: %q", f)
	}
}
