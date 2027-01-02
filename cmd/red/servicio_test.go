package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"colmena/interno/cartera"
)

// Un servidor puesto por cualquiera lleva las mismas protecciones que los del proyecto: la que se añada allí tiene que estar también aquí.
func TestUnServicioLlevaLasProteccionesDeNuestrosServidores(t *testing.T) {
	b, err := os.ReadFile("../../despliegue/nube.sh.tmpl")
	ok(t, err)
	_, x, hay := strings.Cut(string(b), "Description=Servidor de la red\n")
	x, _, fin := strings.Cut(x, "[Install]")
	if !hay || !fin {
		t.Fatal("no encuentro el servicio en la plantilla de los servidores")
	}
	suya := escribirUnidad(servicios[0], "/opt/red/x/red", datosDeServicio, nil, nil, nil)
	miradas := 0
	for l := range strings.Lines(x) {
		l = strings.TrimSpace(l)
		n, _, es := strings.Cut(l, "=")
		if !es || strings.HasPrefix(l, "#") || n == "ExecStart" || n == "ReadWritePaths" {
			continue
		}
		miradas++
		if !strings.Contains(suya, "\n"+l+"\n") {
			t.Errorf("le falta «%s»", l)
		}
	}
	if miradas < 20 || !strings.Contains(suya, "\nReadWritePaths=\""+datosDeServicio+"\"\n") {
		t.Error("solo he comparado", miradas, "líneas, o puede escribir en otro sitio")
	}
	// Quien abre la IA tiene que ver la tarjeta gráfica. Es lo único que cambia.
	for _, v := range servicios {
		con := escribirUnidad(v, "/opt/red/x/red", datosDeServicio, nil, nil, []string{"render"})
		if ve := strings.Contains(con, "PrivateDevices=false\nSupplementaryGroups=render\n"); ve != v.abreIA(nil) || ve == strings.Contains(con, "PrivateDevices=true") {
			t.Errorf("%s: ve los aparatos del ordenador: %v", v.nombre, ve)
		}
	}
	if !servicios[0].abreIA([]string{"--contesta"}) || servicios[0].abreIA(nil) {
		t.Error("un servidor solo abre la IA si contesta o comprueba trabajos")
	}
}

// Los nombres los pone la gente: llegan enteros al programa, y la orden se puede copiar tal cual.
func TestLoQueSeEscribeLlegaIgual(t *testing.T) {
	quien := `Ana «la del taller», 100 % $HOME "sí" \ 'no'`
	u := escribirUnidad(servicios[0], "/opt/red/x/red", "/mnt/disco grande", []string{"--responsable", quien}, []string{"10.0.0.2"}, nil)
	for _, x := range []string{
		`ExecStart="/opt/red/x/red" "servidor" "--datos" "/mnt/disco grande" "--responsable" "Ana «la del taller», 100 %% $$HOME \"sí\" \\ 'no'"`,
		`# Orden: servicio poner servidor --datos '/mnt/disco grande' --responsable 'Ana «la del taller», 100 % $HOME "sí" \ '\''no'\'''`,
		`ReadWritePaths="/mnt/disco grande"`, `Environment="HOME=/mnt/disco grande"`, "IPAddressAllow=10.0.0.2",
	} {
		if !strings.Contains(u, "\n"+x+"\n") {
			t.Errorf("falta: %s\nhay: %s", x, u)
		}
	}
	if l := dnsDeCasa("# uno\nnameserver 127.0.0.53\nnameserver 192.168.1.1\nnameserver 1.1.1.1\nnameserver fe80::1%eth0\noptions edns0\n"); !slices.Equal(l, []string{"192.168.1.1", "fe80::1"}) {
		t.Error("solo hacen falta los servidores de nombres de dentro de casa:", l)
	}
}

// El nombre de una carpeta lo puede elegir otro, y la orden acaba en un fichero que systemd lee por líneas y como administrador.
func TestNadaConSaltosDeLineaLlegaASystemd(t *testing.T) {
	for _, x := range []string{"/mnt/mod\n[Service]\nEnvironment=COLADO=si\n#", "a\rb", "a\x00b", "a\x1bb", "a\u0085b", "a\u2028b", "a\xffb"} {
		if err := seEntiende("--ficheros", x); err == nil {
			t.Errorf("pasa: %q", x)
		} else if strings.ContainsAny(err.Error(), "\n\r\x00\x1b") {
			t.Errorf("la frase lleva el propio signo: %q", err)
		}
	}
	if err := seEntiende("--responsable", `Ana «la del taller», 100 % $HOME "sí" \ 'no'`, "/mnt/disco grande/niño"); err != nil {
		t.Error("esto sí se puede:", err)
	}
}

// El servicio no ve la carpeta de nadie: los ficheros que nombra la orden se copian, y las llaves no.
func TestLosFicherosDeUnaOrdenVanConElServicio(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("«servicio» es solo para Linux")
	}
	d := t.TempDir()
	t.Chdir(d)
	datos, dir := filepath.Join(d, "datos"), filepath.Join(d, "ajustes")
	ok(t, os.MkdirAll(filepath.Join(d, "ficheros", "sub"), 0o700))
	ok(t, os.MkdirAll(filepath.Join(d, "cartera"), 0o700))
	ok(t, os.MkdirAll(filepath.Join(datos, "carteras"), 0o700))
	ok(t, os.WriteFile("red.json", []byte("una"), 0o600))
	ok(t, os.WriteFile("ficheros/sub/banco", []byte("dos"), 0o600))
	r, nuevas, err := llevarFicheros(dir, datos, []string{"--red", "red.json", "--ficheros=ficheros", "--aspirante", "mi-ia", "--cartera", filepath.Join(datos, "carteras"), "--responsable", "red.json"})
	ok(t, err)
	if !slices.Equal(nuevas, []string{filepath.Join(dir, "red.json"), filepath.Join(dir, "ficheros")}) {
		t.Errorf("para quitarlo si no se pone hay que saber qué ha copiado: %q", nuevas)
	}
	if quiero := []string{"--red", filepath.Join(dir, "red.json"), "--ficheros=" + filepath.Join(dir, "ficheros"), "--aspirante", "mi-ia", "--cartera", filepath.Join(datos, "carteras"), "--responsable", "red.json"}; !slices.Equal(r, quiero) {
		t.Errorf("salen %q", r)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "ficheros/sub/banco")); err != nil || string(b) != "dos" {
		t.Error("no ha copiado la carpeta entera:", err)
	}
	// Al repetir la orden va lo nuevo, y lo que usa el servicio de ahora no se toca hasta que arranque el otro.
	ok(t, os.WriteFile("red.json", []byte("tres"), 0o600))
	r, _, err = llevarFicheros(dir, datos, []string{"--red", "red.json"})
	ok(t, err)
	if b, _ := os.ReadFile(r[1]); string(b) != "tres" {
		t.Error("al repetir la orden se queda con el de antes:", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "red.json")); string(b) != "una" {
		t.Error("ha pisado lo que usa el servicio que está en marcha")
	}
	// Al acabar se borra lo que copió el programa y ya no hace falta. Lo que alguien haya dejado ahí a mano se queda, y se dice. También al quitar el servicio.
	ok(t, os.WriteFile(filepath.Join(dir, "notas.txt"), []byte("del administrador"), 0o600))
	sal := capturar(t, func() { quitarCopiado(dir, func(f string) bool { return f == r[1] }) })
	if l := nombresDe(t, dir); !slices.Equal(l, []string{listaCopiado, filepath.Base(r[1]), "notas.txt"}) || !strings.Contains(sal, "«notas.txt»") || strings.Contains(sal, "red.json") {
		t.Errorf("queda %q, y dice %s", l, sal)
	}
	sal = capturar(t, func() { quitarCopiado(dir, func(string) bool { return false }) })
	if l := nombresDe(t, dir); !slices.Equal(l, []string{"notas.txt"}) || !strings.Contains(sal, "«notas.txt»") {
		t.Errorf("queda %q, y dice %s", l, sal)
	}
	ok(t, os.Remove(filepath.Join(dir, "notas.txt")))
	ok(t, os.Remove(dir))
	if _, _, err := llevarFicheros(dir, datos, []string{"--cartera", "cartera"}); err == nil || !strings.Contains(err.Error(), "cartera crear --recuperar") {
		t.Error("una cartera de fuera no se copia: se dice cómo llevarla:", err)
	}
	if _, _, err := llevarFicheros(dir, datos, []string{"--red", "no-esta.json"}); err == nil || !strings.Contains(err.Error(), "no encuentro") {
		t.Error(err)
	}
	if x, l, err := datosAparte([]string{"--url", "x", "--datos=/mnt/disco", "--si"}); err != nil || x != "/mnt/disco" || !slices.Equal(l, []string{"--url", "x", "--si"}) {
		t.Error(x, l, err)
	}
	if x, _, err := datosAparte(nil); err != nil || x != datosDeServicio {
		t.Error(x, err)
	}
	if _, _, err := datosAparte([]string{"--datos", "/home/ana/red"}); err == nil || !strings.Contains(err.Error(), datosDeServicio) {
		t.Error("los datos no pueden estar en la carpeta de una persona:", err)
	}
}

func nombresDe(t *testing.T, dir string) (l []string) {
	t.Helper()
	x, err := os.ReadDir(dir)
	if !errors.Is(err, os.ErrNotExist) {
		ok(t, err)
	}
	for _, y := range x {
		l = append(l, y.Name())
	}
	return l
}

// Con la IA grande son más de 20 GB. Se dice cuánto se copia, se mira antes si cabe, y lo que no sale bien no se queda ocupando el disco del sistema.
func TestLoQueSeCopiaParaUnServicioCabeOSeDice(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("«servicio» es solo para Linux")
	}
	d := t.TempDir()
	t.Chdir(d)
	datos, dir := filepath.Join(d, "datos"), filepath.Join(d, "ajustes")
	pon := func(ruta, que string) {
		ok(t, os.MkdirAll(filepath.Dir(ruta), 0o700))
		ok(t, os.WriteFile(ruta, []byte(que), 0o600))
	}
	pon("a/modelos/x.gguf", "la de a")
	pon("b/modelos/x.gguf", "la de b")
	pon("blobs/grande", "señalado")
	pon("suya/"+cartera.Fichero, "{}")
	pon("red.json", "{}")
	ok(t, os.MkdirAll("vacia", 0o700))
	ok(t, os.MkdirAll("enlaces", 0o700))
	ok(t, os.Symlink("../blobs/grande", "enlaces/modelo.gguf"))
	ok(t, os.MkdirAll("rotos", 0o700))
	ok(t, os.Symlink("../no-existe", "rotos/modelo.gguf"))
	ok(t, os.MkdirAll("disimulada", 0o700))
	ok(t, os.Symlink("../suya/"+cartera.Fichero, "disimulada/modelo.gguf"))
	pon("apartada/cartera-apartada-1.json", "{}")

	var r []string
	var err error
	sal := capturar(t, func() { r, _, err = llevarFicheros(dir, datos, []string{"--ficheros", "a/modelos,b/modelos,enlaces"}) })
	ok(t, err)
	if !strings.Contains(sal, "Copio 1 KB a "+dir) {
		t.Error("no dice cuánto copia:", sal)
	}
	for i, quiero := range []string{"modelos/x.gguf la de a", "2-modelos/x.gguf la de b", "enlaces/modelo.gguf señalado"} {
		f, que, _ := strings.Cut(quiero, " ")
		if b, err := os.ReadFile(filepath.Join(dir, f)); err != nil || string(b) != que || strings.Split(r[1], ",")[i] != filepath.Join(dir, filepath.Dir(f)) {
			t.Errorf("%s: %q %v, y la orden dice %s", f, b, err, r[1])
		}
	}
	if i, err := os.Stat(filepath.Join(dir, "modelos/x.gguf")); err != nil || i.Mode().Perm() != 0o600 {
		t.Error("hasta que se le dé al servicio, la copia solo la puede leer el administrador:", i.Mode(), err)
	}
	quitarCopiado(dir, func(string) bool { return false })

	pon("enorme/modelo.gguf", "")
	ok(t, os.Truncate("enorme/modelo.gguf", 1<<42))         // dice que ocupa 4 TB, y no ocupa nada
	ok(t, os.Symlink("/proc/self/mem", "enorme/a-primero")) // falla al leerlo: si un día no se mira antes, que no se llene el disco de quien pase la prueba
	for _, x := range [][]string{
		{"enorme", "hay que copiar 4398,0 GB"}, {"suya", "hay una cartera o unas llaves"}, {"disimulada", "hay una cartera o unas llaves"}, {"apartada", "hay una cartera o unas llaves"}, {"rotos", "enlace a algo que no existe"}, {"vacia", "está vacía"}, {"/dev/null", "no es un fichero"},
		{"/proc/self/mem", "he borrado lo copiado"}, // se deja abrir, y falla al leerlo
	} {
		sal := capturar(t, func() { _, _, err = llevarFicheros(dir, datos, []string{"--red", "red.json", "--ficheros", x[0]}) })
		if err == nil || !strings.Contains(err.Error(), x[1]) {
			t.Errorf("%s: %v %s", x[0], err, sal)
		}
		if l := nombresDe(t, dir); len(l) > 0 {
			t.Errorf("%s: se queda a medias en el disco %q", x[0], l)
		}
	}
}

// Cerrar la terminal es pedir que pare, no cortar: se entrega lo hecho, aunque ya no haya dónde escribir. Con «nohup», sigue.
func TestCerrarLaTerminalNoCortaDeGolpe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("allí no hay esa señal")
	}
	if os.Getenv("PRUEBA_TERMINAL") == "" && signal.Ignored(syscall.SIGHUP) { // con «nohup» delante, el programa de la prueba la hereda apagada
		t.Skip("las pruebas se han lanzado con la señal de cerrar la terminal apagada (nohup): así no se puede mirar")
	}
	if f := os.Getenv("PRUEBA_TERMINAL"); f != "" {
		os.Exit(correr("prueba", orden{"", func(ctx context.Context, _ []string) error {
			fmt.Println("en marcha")
			<-ctx.Done()
			for range 3 {
				fmt.Println("entregando") // la terminal ya no está
			}
			return errors.Join(os.WriteFile(f, []byte("entregado"), 0o600), ctx.Err())
		}}, nil))
	}
	plazo, basta := context.WithTimeout(t.Context(), 30*time.Second) // si algo no acaba, se corta y la prueba falla: no se queda esperando
	defer basta()
	lanza := func(f string, antes string) (*exec.Cmd, *os.File) {
		lee, escribe, err := os.Pipe()
		ok(t, err)
		c := exec.CommandContext(plazo, "sh", "-c", antes+`exec "$0" -test.run='^TestCerrarLaTerminalNoCortaDeGolpe$'`, os.Args[0])
		c.Env, c.Stdout, c.Stderr = append(os.Environ(), "PRUEBA_TERMINAL="+f), escribe, escribe
		ok(t, c.Start())
		t.Cleanup(func() { c.Process.Kill() })
		escribe.Close()
		if l, err := bufio.NewReader(lee).ReadString('\n'); err != nil || l != "en marcha\n" {
			t.Fatalf("no arranca: %q %v", l, err)
		}
		lee.Close()
		return c, lee
	}
	f := filepath.Join(t.TempDir(), "hecho")
	c, _ := lanza(f, "")
	ok(t, c.Process.Signal(syscall.SIGHUP))
	err := c.Wait()
	if b, _ := os.ReadFile(f); err != nil || string(b) != "entregado" {
		t.Errorf("se ha cortado sin entregar: %v", err)
	}
	g := filepath.Join(t.TempDir(), "hecho")
	c, _ = lanza(g, "trap '' HUP; ")
	ok(t, c.Process.Signal(syscall.SIGHUP))
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(g); err == nil {
		t.Error("con nohup tenía que seguir")
	}
	ok(t, c.Process.Signal(syscall.SIGTERM))
	_ = c.Wait()
}

// La primera vez que una orden crea la cartera dice que se apunten las 12 palabras y cómo verlas. La segunda, no.
func TestLasDocePalabrasSeDicenAlCrearLaCartera(t *testing.T) {
	d := t.TempDir()
	dice := func() string {
		return capturar(t, func() {
			_, err := carteraDeTerminal(d)
			ok(t, err)
		})
	}
	if s := dice(); !strings.Contains(s, "12 PALABRAS") || !strings.Contains(s, ordenPara(d, "cartera", "exportar")) || !strings.Contains(s, "--datos "+d) {
		t.Errorf("la primera vez: %q", s)
	}
	if s := dice(); s != "" {
		t.Errorf("la segunda sobra: %q", s)
	}
	// Las órdenes que crean una cartera pasan todas por ahí.
	l, err := filepath.Glob("*.go")
	ok(t, err)
	for _, f := range l {
		b, err := os.ReadFile(f)
		ok(t, err)
		if n := strings.Count(string(b), " abrirCartera("); n > 0 && !strings.HasSuffix(f, "_test.go") && f != "app_piezas.go" {
			t.Errorf("%s crea la cartera sin decirlo", f)
		}
	}
	if _, err := os.Stat(filepath.Join(d, cartera.Fichero)); err != nil {
		t.Error(err)
	}
}

// Lo que sale en la pantalla se copia y se pega: se llama al programa como lo ha llamado la persona.
func TestLaOrdenSeEscribeComoAqui(t *testing.T) {
	t.Setenv("PROMPT", "")
	for _, x := range [][3]string{
		{"red", "linux", "red"}, {"./red", "linux", "./red"}, {"/home/ana/red-0.1.0/red", "linux", "/home/ana/red-0.1.0/red"}, {"/home/ana pérez/red", "linux", "'/home/ana pérez/red'"},
		{"red", "windows", "red"}, {`.\red.exe`, "windows", `.\red.exe`}, {"./red", "windows", `.\red.exe`}, {`C:\Programas\Colmena\Colmena.exe`, "windows", `C:\Programas\Colmena\red.exe`}, {`C:\Users\Ana Pérez\red.exe`, "windows", `& "C:\Users\Ana Pérez\red.exe"`},
	} {
		if s := ordenDe(x[0], x[1]); s != x[2] {
			t.Errorf("%s en %s sale %s", x[0], x[1], s)
		}
	}
	t.Setenv("PROMPT", "$P$G") // la ventana de órdenes de siempre no entiende «&» delante
	if s := ordenDe(`C:\Users\Ana Pérez\red.exe`, "windows"); s != `"C:\Users\Ana Pérez\red.exe"` {
		t.Error(s)
	}
}

// capturar da lo que escribe algo en la terminal.
func capturar(t *testing.T, f func()) string {
	t.Helper()
	sal, err := os.CreateTemp(t.TempDir(), "sal")
	ok(t, err)
	antes := os.Stdout
	os.Stdout = sal
	defer func() { os.Stdout = antes }()
	f()
	ok(t, sal.Close())
	b, err := os.ReadFile(sal.Name())
	ok(t, err)
	return string(b)
}

// Un servidor al que le falta el certificado, o que no consigue apuntarse en la lista, lo dice en «red servicio ver»: el registro del sistema no lo mira nadie.
func TestVerElServicioDiceLoQueFalta(t *testing.T) {
	d := filepath.Join(t.TempDir(), "aviso")
	l, err := net.ListenPacket("unixgram", d)
	if err != nil {
		t.Skip("este sistema no tiene esa clase de conexión: ", err)
	}
	defer l.Close()
	t.Setenv("NOTIFY_SOCKET", d)
	dicho := func() string {
		b := make([]byte, 4096)
		l.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, _, _ := l.ReadFrom(b)
		return string(b[:n])
	}
	s := &servidor{reg: slog.New(slog.DiscardHandler)}
	s.gestor = &gestorSillas{s: s}
	s.avisarCertificado("a.ejemplo", "todavía no tengo certificado para a.ejemplo")
	if x := dicho(); x != "" { // «READY» antes de tiempo diría que ya funciona
		t.Errorf("aún no ha abierto los puertos: %q", x)
	}
	s.dice.di("Se entra por https://1-2-3-4.sslip.io.")
	if x := dicho(); x != "READY=1\nSTATUS=Se entra por https://1-2-3-4.sslip.io. OJO: todavía no tengo certificado para a.ejemplo\n" {
		t.Errorf("%q", x)
	}
	s.avisar("lista pública de puertas", "el nombre a.ejemplo lleva a 5.6.7.8")
	if x := dicho(); strings.Count(x, "OJO: ") != 2 || !strings.Contains(x, "lleva a 5.6.7.8") {
		t.Errorf("%q", x)
	}
	s.avisarCertificado("a.ejemplo", "")
	s.avisar("lista pública de puertas", "")
	dicho()
	if x := dicho(); x != "READY=1\nSTATUS=Se entra por https://1-2-3-4.sslip.io.\n" {
		t.Errorf("ya está todo y lo sigue diciendo: %q", x)
	}
	for _, x := range []struct {
		err  error
		dice string
	}{{&net.DNSError{Err: "no such host"}, "no encuentro ese nombre"}, {errors.New("remote error: tls: internal error"), "todavía no tiene certificado"}, {context.DeadlineExceeded, "no contesta nadie"}} {
		if y := porQueNoEntra(fmt.Errorf("Get \"https://a\": %w", x.err)); y != x.dice {
			t.Errorf("%v: %q", x.err, y)
		}
	}
}
