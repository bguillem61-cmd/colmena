// Pruebas de los guiones de despliegue: aquí solo hay guiones, así que se ejecutan tal cual con python3, bash y jq.
package despliegue

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cuidador"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
)

// Los nueve puestos tienen que poder abrirse con los ejercicios de cada red. Los de la definitiva pedían respuestas más largas de lo que admite el programa: solo se habría visto con la moneda ya creada.
func TestLosPuestosSeAbrenConLosEjerciciosDeCadaRed(t *testing.T) {
	lee := func(ruta string) []byte {
		b, err := os.ReadFile(filepath.Join("..", ruta))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	hay := map[string]bool{}
	for _, f := range []string{"servidores.json", "servidor-ensayo.json"} {
		var c struct {
			Manifiesto, Ia   string
			Campanas, Bancos map[string]string
		}
		if err := json.Unmarshal(lee("despliegue/"+f), &c); err != nil {
			t.Fatal(err)
		}
		man := lee(c.Manifiesto)
		for red, ruta := range c.Campanas {
			camp := lee(ruta)
			if _, err := libro.CargarTrabajo(sobre.ID(camp), sobre.ID(man), 1000, camp, man, lee(c.Bancos[red])); err != nil {
				t.Errorf("%s: %v", red, err)
			}
			hay[red] = true
		}
		if c.Ia != "" && !slices.ContainsFunc(aspirantes.Dentro(), func(a aspirantes.Aspirante) bool { return a.Nombre == c.Ia && a.Manifiesto == string(man) }) {
			t.Errorf("%s: la red nacería con «%s», y ese no es su manifiesto o el programa no la trae", f, c.Ia)
		}
	}
	if !maps.Equal(hay, map[string]bool{"ensayo-cerrado": true, "ensayo-publico": true, "definitivo": true}) {
		t.Errorf("solo tienen ejercicios: %v", hay)
	}
}

func programa(t *testing.T, nombre string) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("los guiones de despliegue se usan en Linux")
	}
	if _, err := exec.LookPath(nombre); err != nil {
		t.Skipf("no hay %s", nombre)
	}
}

func lanzar(dir string, entorno []string, args ...string) (string, error) {
	c := exec.Command(args[0], args[1:]...)
	c.Dir, c.Env = dir, append(os.Environ(), append(entorno, "PYTHONDONTWRITEBYTECODE=1")...)
	b, err := c.CombinedOutput()
	return string(b), err
}

func escribir(t *testing.T, ruta string, v any) string {
	t.Helper()
	b, es := v.([]byte)
	if !es {
		var err error
		if b, err = json.Marshal(v); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ruta, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return ruta
}

func leerJSON(t *testing.T, ruta string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(ruta)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(ruta, err)
	}
	return v
}

func TestGuiones(t *testing.T) {
	programa(t, "python3")
	if s, err := lanzar(".", nil, "python3", "prueba_ensayo.py"); err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
}

// El de unas palabras públicas de ejemplo (interno/copia).
const codigoCopia = "BBFK-HH91-MB78-3VTF-2XZW-VV22-3A2Z-ENJS-E3C8-5YYY-19V2-4XGZ-D051-CY89"

// arranque da el primer arranque que recibiría el servidor «a» con esas claves.
func arranque(t *testing.T, publicas map[string]string, soloHasta int64) (string, error) {
	t.Helper()
	c := leerJSON(t, "servidores.json")
	c["programa"] = map[string]string{"url": "https://ejemplo.invalid/red", "sha256": strings.Repeat("a", 64)}
	c["ordenes"] = []string{"https://ejemplo.invalid/orden.json"}
	c["llaves"] = map[string]any{"publicas": publicas, "solo_hasta": soloHasta}
	c["codigo_copia"] = codigoCopia
	d := t.TempDir()
	return lanzar(".", []string{"RED_CONF=" + escribir(t, filepath.Join(d, "conf.json"), c), "RED_ESTADO=" + filepath.Join(d, "estado.json")}, "python3", "nube.py", "texto", "a")
}

// Una máquina nace con las claves que obedecerá siempre. Con menos de tres no se crea; y con las tres, una orden
// firmada por K2 y K3 vale aunque K1 ya no exista, también cuando ya no basta una firma.
func TestCadaServidorNaceConTresClaves(t *testing.T) {
	programa(t, "python3")
	pub, priv := map[string]string{}, map[string]ed25519.PrivateKey{}
	for _, n := range []string{"K1", "K2", "K3"} {
		p, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pub[n], priv[n] = hex.EncodeToString(p), k
	}
	dias3 := time.Now().Unix() + 3*86400
	for caso, x := range map[string]map[string]string{
		"ninguna": {}, "una": {"K1": pub["K1"]}, "dos": {"K1": pub["K1"], "K2": pub["K2"]},
		"una repetida": {"K1": pub["K1"], "K2": pub["K2"], "K3": pub["K2"]}, "una mal escrita": {"K1": pub["K1"], "K2": pub["K2"], "K3": "x"},
	} {
		if s, err := arranque(t, x, dias3); err == nil || !strings.Contains(s, "tres claves") {
			t.Errorf("con %s no se debía crear: %v %.200s", caso, err, s)
		}
	}
	if s, err := arranque(t, pub, dias3+86400); err == nil || !strings.Contains(s, "más de tres días") {
		t.Errorf("una sola firma no puede valer cuatro días: %v %.200s", err, s)
	}
	s, err := arranque(t, pub, dias3)
	if err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
	m := regexp.MustCompile(`(?s)> /etc/red/cuidador\.json <<'J'\n(.*?)\nJ\n`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("no encuentro cuidador.json en el primer arranque")
	}
	var c cuidador.Config
	if err := json.Unmarshal([]byte(m[1]), &c); err != nil {
		t.Fatal(err)
	}
	cuerpo, _ := json.Marshal(cuidador.Orden{V: 1, Num: 1, Caduca: dias3 + 90*86400})
	despues := time.Unix(dias3+3600, 0)
	firmada := func(quienes ...string) []byte {
		var o cuidador.OrdenFirmada
		for _, n := range quienes {
			o = cuidador.Firmar(n, priv[n], o, cuerpo)
		}
		b, _ := json.Marshal(o)
		return b
	}
	if _, err := cuidador.Comprobar(firmada("K2", "K3"), c.Llaves, 0, despues); err != nil {
		t.Fatal("K2 y K3 debían bastar sin K1:", err)
	}
	for _, n := range []string{"K1", "K2", "K3"} {
		if _, err := cuidador.Comprobar(firmada(n), c.Llaves, 0, despues); err == nil {
			t.Error("pasados tres días no basta una sola firma:", n)
		}
	}
}

// El primer arranque quita el cortafuegos que traen algunas empresas antes de poner el nuestro: si no, al reiniciar se
// cargaría después y cerraría el servidor al mundo. No espera al almacén de paquetes, que a veces se atasca, y cuando
// empieza a contestar ya está todo en el disco. Y ninguna conversación puede acabar en él.
func TestPrimerArranque(t *testing.T) {
	programa(t, "python3")
	pub := map[string]string{"K1": strings.Repeat("1", 64), "K2": strings.Repeat("2", 64), "K3": strings.Repeat("3", 64)}
	s, err := arranque(t, pub, 0)
	if err != nil {
		t.Fatal(s)
	}
	antes := -1
	for _, x := range []string{"command -v nft >/dev/null || /opt/red/paquetes.sh", "ufw --force disable", "systemctl disable --now ufw.service", "systemctl mask ufw.service",
		"for u in ssh.socket ssh.service sshd.service; do systemctl disable --now $u || true; systemctl mask $u", "systemctl enable --now nftables; nft -f /etc/nftables.conf",
		"systemctl enable red.service red-cuidador.service red-paquetes.service", "\nsync ", "systemctl start red.service red-cuidador.service; systemctl start --no-block red-paquetes.service"} {
		i := strings.Index(s, x)
		if i < 0 || i < antes {
			t.Fatalf("falta «%s» o no va en su sitio", x)
		}
		antes = i
	}
	if x := regexp.MustCompile(`(?s)> /opt/red/paquetes\.sh <<'J'\n(.*?)\nJ\n`).FindString(s); strings.Count(s, "apt-get") != 1 || !strings.Contains(x, "apt-get") || !strings.Contains(x, "timeout") {
		t.Error("los paquetes solo se bajan en su propio guion, por detrás y con un plazo")
	}
	if !strings.Contains(s, "apt-cache policy >/dev/null 2>&1 || rm -rf /var/lib/apt/lists/*\n  a 300 update") {
		t.Error("una lista de paquetes que llegó dañada se tira antes de volver a pedirla: si no, el servidor se queda sin ellos para siempre")
	}
	if x := regexp.MustCompile(`(?s)> /etc/systemd/system/red-paquetes\.service <<'J'\n(.*?)\nJ\n`).FindString(s); !strings.Contains(x, "\nRestart=on-failure\n") || !strings.Contains(x, "\nStartLimitIntervalSec=0\n") {
		t.Error("si no puede bajarlos, tiene que insistir: sin libgomp1 la IA no arranca")
	}
	servicio := regexp.MustCompile(`(?s)> /etc/systemd/system/red\.service <<'J'\n(.*?)\nJ\n`).FindString(s)
	for _, x := range []string{"LimitCORE=0", "MemorySwapMax=0"} {
		if i := strings.Index(servicio, "\n"+x+"\n"); i < strings.Index(servicio, "[Service]") {
			t.Errorf("falta %s en el servicio", x)
		}
	}
	// En espera y en una red, siempre arranca sabiendo quién es y para quién cierra la copia de sus llaves.
	if !strings.Contains(s, "COPIA='"+codigoCopia+"'") || !strings.Contains(s, `printf '%s' "$COPIA" > /etc/red/codigo-copia`) {
		t.Error("la máquina no guarda para quién es la copia de sus llaves")
	}
	lanza := regexp.MustCompile(`(?s)> /opt/red/lanzar\.sh <<'J'\n(.*?)\nJ\n`).FindString(s)
	if n := strings.Count(lanza, `"${M[@]}"`); n != 2 || !strings.Contains(lanza, `M=(--id "$(cat /etc/red/id)" --codigo /etc/red/codigo --codigo-copia "$(cat /etc/red/codigo-copia)")`) {
		t.Error("el servidor no recibe al arrancar para quién es la copia de sus llaves:", n)
	}
	if m, err := lanzar(".", nil, "bash", "-n", escribir(t, filepath.Join(t.TempDir(), "x.sh"), []byte(s))); err != nil {
		t.Error("el guion no se entiende:", m)
	}
}

func componer(t *testing.T, nombre string, mas ...string) (perfil.Red, string, error) {
	t.Helper()
	return componerCon(t, nombre, []string{"a", "b", "c"}, func(i string, n, k int) string {
		if k%3 != n {
			return ""
		}
		return llavePrueba(k)
	}, nil, mas...)
}

func llavePrueba(k int) string { return fmt.Sprintf("0x%040d", k+1) }

// componerCon escribe el red.json de esos servidores. llave da la que tiene el servidor n para el puesto k; vacía si no tiene.
func componerCon(t *testing.T, nombre string, ids []string, llave func(i string, n, k int) string, delContrato []perfil.Puesto, mas ...string) (perfil.Red, string, error) {
	t.Helper()
	d := t.TempDir()
	red := perfil.Red{V: 1, Perfil: perfil.Perfiles[nombre], CadenaID: 42161, RPC: []string{"https://ejemplo.invalid"}, Azar: "drand", Puestos: delContrato}
	altas := map[string]any{}
	for n, i := range ids {
		puestos := map[string]string{}
		for k := range 9 {
			if x := llave(i, n, k); x != "" {
				puestos[fmt.Sprint(k)] = x
			}
		}
		altas[i] = map[string]any{"url": fmt.Sprintf("https://192-0-2-%d.sslip.io", n+1), "ip": fmt.Sprintf("192.0.2.%d", n+1), "pais": "ES", "publicas": map[string]any{
			"servicio": fmt.Sprintf("0x%040d", 100+n), "nodo": fmt.Sprintf("0x%040d", 200+n), "puerta": fmt.Sprintf("0x%040d", 300+n), "arbitro": fmt.Sprintf("0x%040d", 400+n), "clave_x": "x", "puestos": puestos}}
	}
	salida := filepath.Join(d, "red.json")
	s, err := lanzar(".", nil, append([]string{"python3", "componer.py", "--contratos", escribir(t, filepath.Join(d, "c.json"), red), "--servidores", escribir(t, filepath.Join(d, "a.json"), altas),
		"--manifiesto", "servidores.json", "--campana", "servidores.json", "--contestan", "a", "--arbitros", "a", "--salida", salida}, mas...)...)
	if err != nil {
		if _, e := os.Stat(salida); e == nil {
			t.Error("si se niega no debe dejar ningún red.json")
		}
		return red, s, err
	}
	red, e := perfil.Leer(salida)
	if e != nil {
		t.Fatal("el programa no entiende el red.json:", e)
	}
	return red, s, nil
}

// Una red pública no sale sin decir quién responde. Una prueba cerrada no sale sin la lista de quién entra.
func TestComponerSeNiega(t *testing.T) {
	programa(t, "python3")
	quien, correo, cuenta := []string{"--responsable", "Empresa de Prueba SL"}, []string{"--contacto", "hola@ejemplo.invalid"}, "0xAbCd000000000000000000000000000000000002"
	todo := append(append([]string{}, quien...), correo...)
	for _, x := range []struct {
		perfil, dice string
		mas          []string
	}{
		{"ensayo-publico", "responsable", nil},
		{"ensayo-publico", "responsable", quien},
		{"ensayo-publico", "responsable", correo},
		{"ensayo-publico", "responsable", append([]string{"--responsable", "  "}, correo...)},
		{"ensayo-publico", "corchetes", append([]string{"--responsable", "[EMPRESA]"}, correo...)},
		{"definitivo", "responsable", nil},
		{"ensayo-publico", "entra cualquiera", append([]string{"--admitidas", cuenta}, todo...)},
		{"ensayo-cerrado", "lista de cuentas", todo},
		{"ensayo-cerrado", "no es una cuenta", []string{"--admitidas", "0x12"}},
	} {
		if _, s, err := componer(t, x.perfil, x.mas...); err == nil || !strings.Contains(s, x.dice) {
			t.Errorf("%s %v: debía negarse por «%s»: %v %s", x.perfil, x.mas, x.dice, err, s)
		}
	}
	red, s, err := componer(t, "ensayo-publico", todo...)
	if err != nil {
		t.Fatal(s)
	}
	// Cada puerta, con su nombre y con su dirección numérica: si falla el servicio de nombres se llega igual.
	if x := strings.Join(red.Puertas, " "); x != "https://192-0-2-1.sslip.io https://192-0-2-2.sslip.io https://192-0-2-3.sslip.io https://192.0.2.1 https://192.0.2.2 https://192.0.2.3" {
		t.Error("puertas:", x)
	}
	if red.Contestadores[0].Responsable != "Empresa de Prueba SL" || len(red.CuentasAdmitidas) != 0 {
		t.Errorf("%+v", red)
	}
	if red, s, err = componer(t, "ensayo-cerrado", "--admitidas", cuenta+", "+cuenta); err != nil {
		t.Fatal(s)
	}
	if len(red.CuentasAdmitidas) != 1 || !red.Admite(strings.ToLower(cuenta)) || red.Admite("0x0000000000000000000000000000000000000f09") {
		t.Errorf("admitidas: %v", red.CuentasAdmitidas)
	}
	// Los que podrán contestar más adelante van ya en la lista, con quién responde de ellos, y son de la empresa.
	reserva := `[{"nodo":"0x00000000000000000000000000000000000000AB","clave_x":"` + strings.Repeat("A", 43) + `","pais":"EU"}]`
	if red, s, err = componer(t, "ensayo-publico", append([]string{"--reserva-contestan", reserva}, todo...)...); err != nil {
		t.Fatal(s)
	}
	if u := red.Contestadores[len(red.Contestadores)-1]; len(red.Contestadores) != 2 || u.Nodo != "0x00000000000000000000000000000000000000ab" || u.Responsable != "Empresa de Prueba SL" || u.Pais != "EU" ||
		!slices.Contains(red.CuentasEmpresa, u.Nodo) {
		t.Errorf("de reserva: %+v %v", red.Contestadores, red.CuentasEmpresa)
	}
	for _, mala := range []string{`[{"nodo":"0x12","clave_x":"` + strings.Repeat("A", 43) + `"}]`, `[{"nodo":"` + cuenta + `","clave_x":"corta"}]`} {
		if _, _, err = componer(t, "ensayo-publico", append([]string{"--reserva-contestan", mala}, todo...)...); err == nil {
			t.Errorf("ha admitido %s", mala)
		}
	}
	// Un dominio propio es un solo ajuste.
	if red, s, err = componer(t, "ensayo-publico", append([]string{"--dominio", "ejemplo.org"}, todo...)...); err != nil {
		t.Fatal(s)
	}
	if red.Puertas[0] != "https://a.ejemplo.org" || red.Puestos[1].URL != "https://b.ejemplo.org/a2" || red.Puertas[3] != "https://192.0.2.1" {
		t.Errorf("%v %v", red.Puertas, red.Puestos)
	}
}

// Un servidor nuevo releva los tres puestos de otro con llaves nuevas: red.json sigue llevando los titulares del contrato, porque los de
// ahora los da la cadena, y la dirección del viejo desaparece con él.
// En la prueba cerrada también se enseña al modelo, y se paga con las mismas carreras que en la definitiva. Sin esto, ningún puesto abría ninguna.
func TestLaPruebaCerradaTambienPagaPorEnsenar(t *testing.T) {
	cuenta := "0x" + strings.Repeat("ab", 20)
	red, s, err := componer(t, "ensayo-cerrado", "--admitidas", cuenta, "--meta-ensenar", "200000")
	if err != nil {
		t.Fatal(s)
	}
	como := perfil.Perfiles["definitivo"].Ensenar
	if como.Meta = 200000; red.Perfil.Ensenar != como {
		t.Errorf("no se pagan las mismas carreras que en la definitiva: %+v y %+v", red.Perfil.Ensenar, como)
	}
	if red, _, err = componer(t, "ensayo-cerrado", "--admitidas", cuenta); err != nil || red.Perfil.Ensenar != (perfil.Ensenar{}) {
		t.Error("sin pedirlo no se paga por enseñar:", err, red.Perfil.Ensenar)
	}
	if _, s, err = componer(t, "ensayo-publico", "--responsable", "x", "--contacto", "x", "--meta-ensenar", "200000"); err == nil || !strings.Contains(s, "solo para una prueba cerrada") {
		t.Error("en una red pública no se puede cambiar:", s)
	}
	// Y ensayo.py se lo pide con lo que dice servidores.json.
	c, guion := leerJSON(t, "servidores.json"), ""
	if b, err := os.ReadFile("ensayo.py"); err == nil {
		guion = string(b)
	}
	if c["meta_ensenar_prueba_cerrada"].(float64) < 1 || !strings.Contains(guion, `"--meta-ensenar", c.get("meta_ensenar_prueba_cerrada", 0)`) {
		t.Error("ensayo.py no hace la prueba cerrada pagando por enseñar")
	}
}

func TestComponerConRelevos(t *testing.T) {
	programa(t, "python3")
	var contrato []perfil.Puesto
	for k := range 9 {
		contrato = append(contrato, perfil.Puesto{Dir: llavePrueba(k)})
	}
	llave := func(i string, _, k int) string {
		switch {
		case i == "d" && k%3 == 2:
			return llavePrueba(k + 50)
		case i != "d" && k%3 == int(i[0]-'a'):
			return llavePrueba(k)
		}
		return ""
	}
	for _, x := range []struct {
		ids  string
		dice string
		url  string // la del puesto 3
	}{
		{"abc", "", "https://192-0-2-3.sslip.io/a3"},
		{"abcd", "", "https://192-0-2-3.sslip.io/a3"},
		{"abd", "", ""},
		{"ab", "faltan sillas: 2, 5, 8", ""},
	} {
		red, s, err := componerCon(t, "ensayo-cerrado", strings.Split(x.ids, ""), llave, contrato, "--admitidas", llavePrueba(1))
		if (err != nil) != (x.dice != "") || !strings.Contains(s, x.dice) {
			t.Errorf("%s: %v %s", x.ids, err, s)
		}
		if err != nil {
			continue
		}
		for k, p := range red.Puestos {
			if p.Dir != llavePrueba(k) {
				t.Errorf("%s: el puesto %d no es el del contrato: %s", x.ids, k+1, p.Dir)
			}
		}
		// Las llaves nuevas son de la empresa y hay que decirlo: la página cuenta los puestos que no son suyos.
		for _, k := range []int{2, 5, 8} {
			if slices.Contains(red.CuentasEmpresa, llavePrueba(k+50)) != strings.Contains(x.ids, "d") {
				t.Errorf("%s: la llave nueva del puesto %d, entre las de la empresa: %v", x.ids, k+1, red.CuentasEmpresa)
			}
		}
		if red.Puestos[2].URL != x.url || red.Puestos[1].URL != "https://192-0-2-2.sslip.io/a2" || len(red.Puertas) != 2*len(x.ids) {
			t.Errorf("%s: %+v %v", x.ids, red.Puestos, red.Puertas)
		}
	}
	// Los nueve pueden acabar con otras llaves, por ejemplo si alguien ha visto las palabras de la copia.
	todas := func(_ string, n, k int) string {
		if k%3 != n {
			return ""
		}
		return llavePrueba(k + 50)
	}
	red, s, err := componerCon(t, "ensayo-cerrado", []string{"d", "e", "f"}, todas, contrato, "--contestan", "d", "--arbitros", "d", "--admitidas", llavePrueba(1))
	if err != nil {
		t.Fatal(s)
	}
	for k, p := range red.Puestos {
		if p.Dir != llavePrueba(k) || p.URL != "" || !slices.Contains(red.CuentasEmpresa, llavePrueba(k+50)) {
			t.Errorf("puesto %d: %+v %v", k+1, p, red.CuentasEmpresa)
		}
	}
}

// El código que viaja con una versión lo copian todas las puertas: no puede llevar una llave que alguien tuviera en esa carpeta. Y tiene que
// salir igual desde el repositorio que desde el propio código, aunque se hayan corrido pruebas en medio.
func TestElCodigoNoLlevaLlaves(t *testing.T) {
	programa(t, "bash")
	programa(t, "git")
	repo := t.TempDir()
	guion, err := os.ReadFile("../herramientas/codigo.sh")
	if err != nil {
		t.Fatal(err)
	}
	ignora, err := os.ReadFile("../.gitignore")
	if err != nil {
		t.Fatal(err)
	}
	for n, b := range map[string]string{"herramientas/codigo.sh": string(guion), ".gitignore": string(ignora), "go.mod": "module x\n", "cmd/red/main.go": "package main\n", "web/dist/página con espacios.html": "<p>", "pruebas/a.py": "1\n"} {
		escribir(t, filepath.Join(repo, n), []byte(b))
	}
	orden := func(dir string, o ...string) string {
		t.Helper()
		s, err := lanzar(dir, nil, o...)
		if err != nil {
			t.Fatal(o, err, s)
		}
		return s
	}
	orden(repo, "git", "init", "-q")
	orden(repo, "git", "add", "-A")
	n := 0
	copiar := func(dir, dice string) string { // la copia o, si tiene que negarse, por qué
		t.Helper()
		n++
		copia := filepath.Join(t.TempDir(), fmt.Sprint("copia", n))
		s, err := lanzar(dir, nil, "bash", "herramientas/codigo.sh", copia)
		if (dice != "") != (err != nil) || !strings.Contains(s, dice) {
			t.Fatalf("se esperaba «%s»: %v %s", dice, err, s)
		}
		return copia
	}
	lista := func(dir string) string {
		t.Helper()
		var l []string
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, e := os.ReadFile(p)
				r, _ := filepath.Rel(dir, p)
				l, err = append(l, fmt.Sprintf("%s %x", filepath.ToSlash(r), sha256.Sum256(b))), e
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(l, "\n")
	}

	// Desde el repositorio: lo que git no quiere no va, y lo que no conoce para todo.
	escribir(t, filepath.Join(repo, "v1.hex"), []byte("secreta"))
	escribir(t, filepath.Join(repo, "claves/paga"), []byte("secreta"))
	uno := copiar(repo, "")
	sale := lista(uno)
	if strings.Count(sale, "\n") != 6 || strings.Contains(sale, "v1.hex") || strings.Contains(sale, "claves") || !strings.Contains(sale, "FICHEROS.txt") || !strings.Contains(sale, "página con espacios.html") {
		t.Fatal(sale)
	}
	escribir(t, filepath.Join(repo, "notas-de-casa.txt"), []byte("privado"))
	copiar(repo, "notas-de-casa.txt")

	// Desde el propio código, sin git, que es como lo tiene quien sigue sin nosotros.
	if dos := lista(copiar(uno, "")); dos != sale {
		t.Fatalf("no sale igual:\n%s\n%s", sale, dos)
	}
	for _, x := range []string{"pruebas/__pycache__/a.cpython-313.pyc", "dist/red-1.0.0-linux-x64.tar.gz", "web/node_modules/x/y.js", "contratos/out/x.json", "prueba.log"} {
		escribir(t, filepath.Join(uno, x), []byte("lo dejan las herramientas"))
	}
	if dos := lista(copiar(uno, "")); dos != sale {
		t.Fatalf("haber corrido una prueba cambia el código:\n%s", dos)
	}
	for _, x := range []string{"v1.hex", ".env", "claves/paga", "datos/cartera.json", "cmd/red/otra.go"} {
		escribir(t, filepath.Join(uno, x), []byte("secreta"))
		copiar(uno, x)
		if err := os.Remove(filepath.Join(uno, x)); err != nil {
			t.Fatal(err)
		}
	}
	// Quien lo cambia apunta lo suyo, y lo que quita deja de ir.
	escribir(t, filepath.Join(uno, "cmd/red/otra.go"), []byte("package main\n"))
	f, err := os.ReadFile(filepath.Join(uno, "FICHEROS.txt"))
	if err != nil {
		t.Fatal(err)
	}
	escribir(t, filepath.Join(uno, "FICHEROS.txt"), append(f, "cmd/red/otra.go\n"...))
	if err := os.Remove(filepath.Join(uno, "pruebas/a.py")); err != nil {
		t.Fatal(err)
	}
	tres := copiar(uno, "")
	if s := lista(tres); !strings.Contains(s, "cmd/red/otra.go") || strings.Contains(s, "pruebas/a.py") {
		t.Fatal(s)
	}
	if dos := lista(copiar(tres, "")); dos != lista(tres) {
		t.Fatal("el código cambiado tampoco sale igual la segunda vez")
	}
	if err := os.Remove(filepath.Join(tres, "FICHEROS.txt")); err != nil {
		t.Fatal(err)
	}
	copiar(tres, "sin una lista no sé")
}

// construir.sh se niega a hacer una versión que no se podría arreglar después en los ordenadores de la gente.
func TestConstruirSeNiega(t *testing.T) {
	programa(t, "python3")
	programa(t, "bash")
	d := t.TempDir()
	guion, err := os.ReadFile("../herramientas/construir.sh")
	if err != nil {
		t.Fatal(err)
	}
	escribir(t, filepath.Join(d, "herramientas/construir.sh"), guion)
	clave := func(c string) string { return strings.Repeat(c, 64) }
	type caja = map[string]any
	red := func(nombre string) caja {
		return caja{"perfil": caja{"nombre": nombre}, "contestadores": []caja{{"responsable": "Empresa de Prueba SL", "contacto": "hola@ejemplo.invalid"}}}
	}
	bien := func() (caja, caja, string, string) {
		return caja{"claves": []string{clave("1"), clave("2"), clave("3")}, "fuentes": []string{"https://ejemplo.invalid/v.json"}, "contacto": "hola@ejemplo.invalid"}, red("ensayo-publico"), "Titular: Empresa de Prueba SL.", "app"
	}
	probar := func(version string, v, r caja, legal, pagina string) (string, error) {
		escribir(t, filepath.Join(d, "herramientas/versiones.json"), v)
		escribir(t, filepath.Join(d, "cmd/red/red.json"), r)
		escribir(t, filepath.Join(d, "web/src/textos/legal.ts"), []byte(legal))
		escribir(t, filepath.Join(d, "web/dist/assets/app-1.js"), []byte(pagina))
		return lanzar(d, nil, "bash", "herramientas/construir.sh", "--version", version, "--comprobar")
	}
	v, r, legal, pagina := bien()
	if s, err := probar("1.2.3", v, r, legal, pagina); err != nil {
		t.Fatalf("con todo en su sitio debía poderse: %s", s)
	}
	vacia := caja{"claves": []string{}, "fuentes": []string{}, "contacto": ""}
	if s, err := probar("1.2.3-rc1", vacia, caja{"sin_red": true}, "[EMPRESA]", "[EMPRESA]"); err != nil {
		t.Fatalf("una candidata se puede hacer antes de que haya red: %s", s)
	}
	for caso, x := range map[string]struct {
		dice    string
		cambiar func(v, r *caja, legal, pagina *string)
	}{
		"sin claves":          {"tres claves", func(v, _ *caja, _, _ *string) { (*v)["claves"] = []string{} }},
		"dos claves":          {"tres claves", func(v, _ *caja, _, _ *string) { (*v)["claves"] = []string{clave("1"), clave("2")} }},
		"una clave repetida":  {"tres claves", func(v, _ *caja, _, _ *string) { (*v)["claves"] = []string{clave("a"), clave("2"), clave("A")} }},
		"sin avisos":          {"fuentes", func(v, _ *caja, _, _ *string) { (*v)["fuentes"] = []string{} }},
		"sin correo":          {"contacto", func(v, _ *caja, _, _ *string) { (*v)["contacto"] = "" }},
		"sin red":             {"todavía no hay red", func(_, r *caja, _, _ *string) { *r = caja{"sin_red": true} }},
		"red cerrada":         {"prueba nuestra", func(_, r *caja, _, _ *string) { *r = red("ensayo-cerrado") }},
		"red local":           {"prueba nuestra", func(_, r *caja, _, _ *string) { *r = red("local") }},
		"solo unas cuentas":   {"prueba nuestra", func(_, r *caja, _, _ *string) { (*r)["cuentas_admitidas"] = []string{"0x1"} }},
		"sin responsable":     {"quién responde", func(_, r *caja, _, _ *string) { (*r)["contestadores"] = []caja{{"responsable": "", "contacto": ""}} }},
		"textos sin rellenar": {"[EMPRESA], [NIF]", func(_, _ *caja, l, _ *string) { *l = "Titular: [EMPRESA]. NIF: [NIF]." }},
		"un hueco en inglés":  {"[PRIVACY E-MAIL]", func(_, _ *caja, l, _ *string) { *l = "Write to [PRIVACY E-MAIL]." }},
		"página vieja":        {"web/dist", func(_, _ *caja, _, p *string) { *p = `"Titular: [EMPRESA]"` }},
	} {
		v, r, legal, pagina := bien()
		x.cambiar(&v, &r, &legal, &pagina)
		if s, err := probar("1.2.3", v, r, legal, pagina); err == nil || !strings.Contains(s, x.dice) {
			t.Errorf("%s: debía negarse por «%s»: %v %s", caso, x.dice, err, s)
		}
	}
	// La red de la prueba cerrada no va dentro de ningún programa, tampoco de una candidata.
	v, _, legal, pagina = bien()
	if s, err := probar("1.2.3-rc1", v, red("ensayo-cerrado"), legal, pagina); err == nil {
		t.Errorf("una candidata con la red cerrada: %s", s)
	}
}

// La página solo ofrece versiones terminadas: ni candidatas ni las copias del modelo.
func TestLaPaginaSoloOfreceVersionesTerminadas(t *testing.T) {
	programa(t, "jq")
	b, err := os.ReadFile("../.github/workflows/paginas.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`--jq '([^']+)'`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no encuentro el filtro en paginas.yml")
	}
	for lista, espera := range map[string]string{
		`[{"tagName":"modelo-0123","isPrerelease":false},{"tagName":"v0.2.0-rc1","isPrerelease":true},{"tagName":"v0.1.0","isPrerelease":false},{"tagName":"v0.0.9","isPrerelease":false}]`: "v0.1.0",
		`[{"tagName":"v0.1.0-rc1","isPrerelease":false},{"tagName":"modelo-0123","isPrerelease":false}]`:                                                                                    "",
		`[{"tagName":"v0.3.0","isPrerelease":true},{"tagName":"v0.2.0","isPrerelease":false}]`:                                                                                              "v0.2.0",
		`[]`: "",
	} {
		s, err := lanzar(".", nil, "sh", "-c", `printf %s "$1" | jq -r "$2"`, "sh", lista, string(m[1]))
		if err != nil || strings.TrimSpace(s) != espera {
			t.Errorf("de %s sale %q y debía salir %q (%v)", lista, s, espera, err)
		}
	}
	if b, err = os.ReadFile("../.github/workflows/publicar.yml"); err != nil {
		t.Fatal(err)
	}
	if i := strings.Index(string(b), "\n  pagina:\n"); i < 0 || !strings.Contains(string(b[i:]), "if: ${{ !contains(github.ref_name, '-') }}") {
		t.Error("una candidata no debe cambiar la página")
	}
}

// La página que va dentro del paquete lleva la misma red que el programa: sin ella se fiaría de la que le diera quien la enseñara, y con una vieja no dejaría entrar a nadie.
func TestConstruirMiraLaRedDeLaPagina(t *testing.T) {
	programa(t, "python3")
	programa(t, "bash")
	d := t.TempDir()
	guion, err := os.ReadFile("../herramientas/construir.sh")
	if err != nil {
		t.Fatal(err)
	}
	escribir(t, filepath.Join(d, "herramientas/construir.sh"), guion)
	escribir(t, filepath.Join(d, "herramientas/versiones.json"), map[string]any{"claves": []string{}, "fuentes": []string{}, "contacto": "hola@ejemplo.invalid"})
	escribir(t, filepath.Join(d, "web/src/textos/legal.ts"), []byte("Titular: Gente de Prueba SL."))
	escribir(t, filepath.Join(d, "web/dist/assets/app-1.js"), []byte("app"))
	red := `{"perfil":{"nombre":"definitivo"},"contratos":{"registro":"0x1"},"contestadores":[],"puertas":["https://a.ejemplo"]}`
	escribir(t, filepath.Join(d, "cmd/red/red.json"), []byte(red))
	for dentro, bien := range map[string]bool{
		"null": false, strings.Replace(red, "a.ejemplo", "b.ejemplo", 1): false,
		red: true, ` {"puertas":["https:\u002f/a.ejemplo"],"contestadores":[],"contratos":{"registro":"0x1"},"perfil":{"nombre":"definitivo"}} `: true, // la misma, escrita de otra forma
	} {
		escribir(t, filepath.Join(d, "web/dist/index.html"), []byte(`<html><script id="red" type="application/json">`+dentro+`</script></html>`))
		s, err := lanzar(d, nil, "bash", "herramientas/construir.sh", "--version", "0.1.0", "--comprobar")
		if (err == nil) != bien || !bien && !strings.Contains(s, "no lleva dentro esta red") {
			t.Errorf("con %s: %v %s", dentro, err, s)
		}
	}
}
