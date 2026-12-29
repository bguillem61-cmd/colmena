//go:build linux

package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func arbol(t *testing.T, f map[string]string) string {
	t.Helper()
	d := t.TempDir()
	for n, s := range f {
		p := filepath.Join(d, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestEnergiaLinux(t *testing.T) {
	for _, c := range []struct {
		que string
		f   map[string]string
		q   Energia
	}{
		{"sobremesa", nil, Enchufado},
		{"portátil enchufado", map[string]string{"AC/type": "Mains", "AC/online": "1", "BAT0/type": "Battery", "BAT0/status": "Charging"}, Enchufado},
		{"portátil sin enchufe", map[string]string{"AC/type": "Mains", "AC/online": "0", "BAT0/type": "Battery", "BAT0/status": "Discharging"}, ConBateria},
		{"cargador USB-C", map[string]string{"ucsi/type": "USB", "ucsi/online": "1", "BAT0/type": "Battery", "BAT0/status": "Not charging"}, Enchufado},
		{"ratón con pila en un sobremesa", map[string]string{"hidpp/type": "Battery", "hidpp/scope": "Device", "hidpp/status": "Discharging"}, Enchufado},
		{"dos baterías, una gastándose", map[string]string{"BAT0/type": "Battery", "BAT0/status": "Full", "BAT1/type": "Battery", "BAT1/status": "Discharging"}, ConBateria},
		{"no se sabe", map[string]string{"BAT0/type": "Battery", "BAT0/status": "Unknown"}, EnergiaDesconocida},
	} {
		if e := energiaLinux(arbol(t, c.f)); e != c.q {
			t.Errorf("%s: %v", c.que, e)
		}
	}
	if energiaLinux(filepath.Join(t.TempDir(), "no-hay")) != Enchufado {
		t.Error("sin carpeta de corriente")
	}
}

func TestCalorLinux(t *testing.T) {
	d := arbol(t, map[string]string{"thermal_zone0/type": "acpitz", "thermal_zone0/temp": "120000", "thermal_zone1/type": "x86_pkg_temp", "thermal_zone1/temp": "60000"})
	if calorLinux(d) {
		t.Error("un sensor que no es del procesador no cuenta")
	}
	if !calorLinux(arbol(t, map[string]string{"thermal_zone1/type": "x86_pkg_temp", "thermal_zone1/temp": "97000"})) {
		t.Error("97 grados es demasiado")
	}
}

// Quien tiene sus datos en otra carpeta los encuentra también al encender el ordenador: con la carpeta de siempre se
// abriría una cartera nueva.
func TestArranqueConOtraCarpeta(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := montar(t, t.TempDir(), func(c *Config, _ *montaje) { c.OtroDir = true })
	m.manda("/local/ajustes", `{"arranque":true}`)
	b, err := os.ReadFile(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "autostart", "red.desktop"))
	if err != nil || !strings.Contains(string(b), ` app --oculto --datos "`+m.dir+`"`) {
		t.Fatalf("%s %v", b, err)
	}
}

func TestArranque(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	if err := ponerArranque(true, `/opt/mi "carpeta" $rara%/red`, ""); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, "autostart", "red.desktop"))
	if err != nil || !strings.Contains(string(b), `Exec="/opt/mi \\"carpeta\\" \\$rara%%/red" app --oculto`+"\n") {
		t.Fatalf("%s %v", b, err)
	}
	if err := ponerArranque(false, "", ""); err != nil || hayArranque() {
		t.Fatal(err)
	}
	if err := ponerArranque(false, "", ""); err != nil {
		t.Fatal("quitar dos veces:", err)
	}
}

// Contra un servidor X de verdad, si lo hay: el tiempo sin tocar nada crece.
func TestInactivoX11(t *testing.T) {
	x, err := exec.LookPath("Xvfb")
	if err != nil {
		t.Skip("no hay Xvfb")
	}
	// Sin -noreset, este servidor de pruebas pone la cuenta a cero cada vez que se va su único cliente.
	c := exec.Command(x, ":94", "-screen", "0", "64x64x8", "-nolisten", "tcp", "-noreset")
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { _ = c.Process.Kill(); _ = c.Wait() }()
	ctx, fin := context.WithTimeout(context.Background(), 20*time.Second)
	defer fin()
	var a time.Duration
	for {
		if a, err = inactivoX11(ctx, ":94"); err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Skip("Xvfb no arranca:", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for b := a; b < a+500*time.Millisecond; {
		time.Sleep(200 * time.Millisecond)
		if b, err = inactivoX11(ctx, ":94.0"); err != nil {
			t.Fatalf("no crece: antes %v, después %v, %v", a, b, err)
		}
	}
	for _, m := range []string{"", ":95", "otro.ordenador:0", "x"} {
		if _, err := inactivoX11(ctx, m); err == nil {
			t.Errorf("%q: debía fallar", m)
		}
	}
}

// Señales de verdad de esta máquina: no deben tardar ni romperse.
func TestLeerSenalesDeVerdad(t *testing.T) {
	ini := time.Now()
	s := LeerSenales(context.Background())
	if d := time.Since(ini); d > 5*time.Second {
		t.Errorf("tarda %v", d)
	}
	t.Logf("%+v", s)
	if MemoriaTotal() < 1<<28 {
		t.Error("memoria total")
	}
	if n, err := SitioLibre(t.TempDir()); err != nil || n <= 0 {
		t.Error(n, err)
	}
}

// La versión nueva se pone en el sitio de la vieja; si el paquete está mal, la vieja sigue ahí.
func TestCambiarPrograma(t *testing.T) {
	if os.Getenv("RED_PRUEBA_CAMBIO") != "" {
		c, err := cambiarPrograma(context.Background(), os.Getenv("RED_PRUEBA_CAMBIO"))
		if err != nil {
			t.Fatal(err)
		}
		t.Log("cambiada en", c)
		return
	}
	if os.Getenv("RED_PRUEBA_LIMPIAR") != "" {
		(&App{cfg: Config{Dir: t.TempDir(), Clase: "tgz"}}).limpiarVersiones()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	raiz := t.TempDir()
	vieja := filepath.Join(raiz, "red-0.1.0-linux-x64")
	if err := os.Mkdir(vieja, 0o755); err != nil {
		t.Fatal(err)
	}
	copia := filepath.Join(vieja, "red")
	if err := os.WriteFile(copia, b, 0o755); err != nil {
		t.Fatal(err)
	}
	escribe := func(n, s string) {
		if err := os.WriteFile(n, []byte(s), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	escribe(filepath.Join(vieja, "marca"), "vieja")
	nueva := filepath.Join(raiz, "p", "red-0.2.0-linux-x64")
	if err := os.MkdirAll(nueva, 0o755); err != nil {
		t.Fatal(err)
	}
	escribe(filepath.Join(nueva, "marca"), "nueva")
	escribe(filepath.Join(nueva, "red"), "#!/bin/sh\n")
	paquete := filepath.Join(raiz, "p.tar.gz")
	if s, err := exec.Command("tar", "-czf", paquete, "-C", filepath.Join(raiz, "p"), "red-0.2.0-linux-x64").CombinedOutput(); err != nil {
		t.Skipf("sin tar: %s", s)
	}
	corre := func(p string) (string, error) {
		c := exec.Command(copia, "-test.run", "^TestCambiarPrograma$", "-test.v")
		c.Env = append(os.Environ(), "RED_PRUEBA_CAMBIO="+p)
		s, err := c.CombinedOutput()
		return string(s), err
	}
	leer := func() string { b, _ := os.ReadFile(filepath.Join(vieja, "marca")); return string(b) }
	malo := filepath.Join(raiz, "malo.tar.gz")
	escribe(malo, "esto no es un paquete")
	if s, err := corre(malo); err == nil || leer() != "vieja" {
		t.Fatalf("con un paquete malo: %v %q\n%s", err, leer(), s)
	}
	// Si se cortó mientras se abría el paquete, al volver a abrir el programa no quedan restos.
	resto := filepath.Join(carpetaNueva(vieja), "abierta")
	if err := os.MkdirAll(resto, 0o755); err != nil {
		t.Fatal(err)
	}
	limpia := exec.Command(copia, "-test.run", "^TestCambiarPrograma$")
	limpia.Env = append(os.Environ(), "RED_PRUEBA_LIMPIAR=1")
	if s, err := limpia.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, s)
	}
	if fs, err := os.ReadDir(raiz); err != nil || len(fs) != 4 { // el programa y lo que ha puesto la prueba: p, p.tar.gz y malo.tar.gz
		t.Fatalf("quedan restos: %v %v", fs, err)
	}
	// La persona tiene cosas suyas en esa carpeta: incluso sus datos, con la cartera.
	mio := filepath.Join(vieja, "mis datos", "cartera.json")
	if err := os.Mkdir(filepath.Dir(mio), 0o700); err != nil {
		t.Fatal(err)
	}
	escribe(mio, "12 palabras")
	if s, err := corre(paquete); err != nil || leer() != "nueva" {
		t.Fatalf("%v %q\n%s", err, leer(), s)
	}
	if b, err := os.ReadFile(filepath.Join(vieja+sufijoViejo, "marca")); err != nil || string(b) != "vieja" {
		t.Fatal("la anterior debía quedar apartada", err)
	}
	if b, err := os.ReadFile(mio); err != nil || string(b) != "12 palabras" {
		t.Fatal("actualizar se ha llevado lo que la persona guardaba junto al programa:", err)
	}
	// Si algo falla a mitad, vuelve todo lo de antes.
	escribe(filepath.Join(vieja, "marca"), "vieja")
	if err := cambiarPiezas([]pieza{{filepath.Join(nueva, "marca"), filepath.Join(vieja, "marca")}, {filepath.Join(nueva, "no-hay"), filepath.Join(vieja, "red")}}, vieja+sufijoViejo); err == nil || leer() != "vieja" {
		t.Fatalf("a medias: %v %q", err, leer())
	}
	if _, err := os.Stat(copia); err != nil {
		t.Fatal("el programa de antes no ha vuelto a su sitio:", err)
	}
}

// Si se va la luz justo al cambiar el programa, en su sitio está el viejo o el nuevo, pero nunca falta.
func TestActualizarNuncaDejaSinPrograma(t *testing.T) {
	d := t.TempDir()
	red, nuevo := filepath.Join(d, "red"), filepath.Join(d, "nuevo")
	if err := os.WriteFile(red, []byte("vieja"), 0o755); err != nil {
		t.Fatal(err)
	}
	fin, falta := make(chan struct{}), make(chan int)
	go func() {
		n := 0
		for {
			select {
			case <-fin:
				falta <- n
				return
			default:
				if _, err := os.Lstat(red); err != nil {
					n++
				}
			}
		}
	}()
	for i := range 200 {
		if err := os.WriteFile(nuevo, []byte("nueva"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := cambiarPiezas([]pieza{{nuevo, red}}, filepath.Join(d, "aparte")); err != nil {
			t.Fatal(i, err)
		}
	}
	close(fin)
	if n := <-falta; n > 0 {
		t.Fatalf("ha habido %d momentos sin programa", n)
	}
	if b, err := os.ReadFile(red); err != nil || string(b) != "nueva" {
		t.Fatalf("%q %v", b, err)
	}
}
