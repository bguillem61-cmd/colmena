package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/cartera"
)

const (
	deRed, deAna, dePostgres = 4242, 1000, 105
)

// duenos dice de quién es cada cosa de una carpeta.
func duenos(t *testing.T, dir string) map[string]int {
	t.Helper()
	m := map[string]int{}
	ok(t, filepath.Walk(dir, func(r string, i os.FileInfo, err error) error {
		m[r] = int(duenoDe(i).Uid)
		return err
	}))
	return m
}

func soloAdmin(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("cambiar de dueño solo lo puede hacer el administrador. Con sudo de verdad lo mira pruebas/servicio.py")
	}
}

// dejar pone un fichero de alguien dentro de una carpeta suya.
func dejar(t *testing.T, ruta string, de int) {
	t.Helper()
	ok(t, os.MkdirAll(filepath.Dir(ruta), 0o755))
	ok(t, os.WriteFile(ruta, []byte("de otro"), 0o600))
	ok(t, os.Chown(filepath.Dir(ruta), de, de))
	ok(t, os.Chown(ruta, de, de))
}

// Un disco donde ya hay cosas es lo primero que se le ocurre a quien pone un servidor. Sin esto, la base de datos y las fotos pasaban a ser de «red», y no había vuelta atrás.
func TestUnServicioNoSeQuedaConLoDeOtros(t *testing.T) {
	soloAdmin(t)
	d := filepath.Join(t.TempDir(), "disco")
	dejar(t, filepath.Join(d, "postgres", "base"), dePostgres)
	dejar(t, filepath.Join(d, "fotos-de-ana", "boda.jpg"), deAna)
	ok(t, os.Chown(d, 0, 0))
	suyo := filepath.Join(t.TempDir(), "de-root")
	dejar(t, filepath.Join(suyo, "copia"), 0)
	deUnaPersona := filepath.Join(t.TempDir(), "de-ana")
	dejar(t, filepath.Join(deUnaPersona, "algo"), deAna)
	time.Sleep(100 * time.Millisecond) // para que lo de antes se vea de antes

	for dir, que := range map[string]string{d: "«fotos-de-ana»", suyo: "«copia»", deUnaPersona: "«algo»"} {
		antes := duenos(t, dir)
		for _, err := range []error{libre(dir, -1, time.Now()), libre(dir, deRed, time.Now()), quedarse(dir, deRed, deRed, time.Now())} {
			if err == nil || !strings.Contains(err.Error(), que) || !strings.Contains(err.Error(), "por ejemplo "+filepath.Join(dir, "red")) {
				t.Errorf("%s: %v", dir, err)
			}
		}
		if x := duenos(t, dir); !maps.Equal(x, antes) {
			t.Errorf("no se toca nada: había %v y queda %v", antes, x)
		}
	}
	// La carpeta que propone sí vale, y solo cambia esa.
	antes := duenos(t, d)
	ok(t, libre(filepath.Join(d, "red"), -1, time.Now()))
	ok(t, quedarse(filepath.Join(d, "red"), deRed, deRed, time.Now()))
	antes[filepath.Join(d, "red")], antes[filepath.Join(d, "red", marca)] = deRed, deRed
	if x := duenos(t, d); !maps.Equal(x, antes) {
		t.Errorf("queda %v y tenía que quedar %v", x, antes)
	}
}

// Un disco recién formateado trae dentro «lost+found», que no es de nadie: se puede dar entero a un servicio, y esa carpeta se queda como estaba.
func TestUnDiscoRecienFormateadoEstaVacio(t *testing.T) {
	soloAdmin(t)
	d := filepath.Join(t.TempDir(), "disco")
	dejar(t, filepath.Join(d, "lost+found", "#12"), 0)
	ok(t, os.Chown(d, 0, 0))
	time.Sleep(100 * time.Millisecond)
	ok(t, libre(d, -1, time.Now()))
	if n, sal, mal := ordenar(t, "cartera", "crear", "--sin-contrasena", "--datos", d); n != 0 {
		t.Fatal(sal, mal)
	}
	time.Sleep(100 * time.Millisecond)
	for range 2 { // y al repetir la orden
		ok(t, libre(d, deRed, time.Now()))
		ok(t, quedarse(d, deRed, deRed, time.Now()))
	}
	quiero := map[string]int{d: deRed, filepath.Join(d, marca): deRed, filepath.Join(d, cartera.Fichero): deRed, filepath.Join(d, "lost+found"): 0, filepath.Join(d, "lost+found", "#12"): 0}
	if x := duenos(t, d); !maps.Equal(x, quiero) {
		t.Errorf("queda %v", x)
	}
	if err := libre(filepath.Join(d, marca), deRed, time.Now()); err == nil || !strings.Contains(err.Error(), "no es una carpeta") {
		t.Error(err)
	}
}

// Quien trae su carpeta de otro ordenador se encuentra con que allí «red» tenía otro número: no se le quita a nadie sin preguntar, pero tiene que haber una salida, que dentro están sus llaves. Lo mismo si una orden con sudo
// se cortó de golpe y dejó algo a nombre del administrador.
func TestUnaCarpetaTraidaDeOtroOrdenadorTieneSalida(t *testing.T) {
	soloAdmin(t)
	d := filepath.Join(t.TempDir(), "mi red")
	ok(t, quedarse(d, deRed, deRed, time.Now()))
	dejar(t, filepath.Join(d, "carteras", "una"), deRed)
	otro := deRed + 1
	for _, f := range []func() error{func() error { return libre(d, otro, time.Now()) }, func() error { return quedarse(d, otro, otro, time.Now()) }} {
		if err := f(); err == nil || !strings.Contains(err.Error(), "sudo chown -R root:root '"+d+"'") { // con comillas: lleva un espacio, y sin ellas cambiaría el dueño de otra
			t.Error(err)
		}
	}
	for r := range duenos(t, d) { // lo que hace esa orden
		ok(t, os.Lchown(r, 0, 0))
	}
	time.Sleep(100 * time.Millisecond)
	ok(t, quedarse(d, otro, otro, time.Now()))
	for r, de := range duenos(t, d) {
		if de != otro {
			t.Errorf("%s sigue siendo de %d", r, de)
		}
	}
	dejar(t, filepath.Join(d, "a-medias", "x"), 0)
	time.Sleep(100 * time.Millisecond)
	if err := libre(d, otro, time.Now()); err == nil || !strings.Contains(err.Error(), "«a-medias»") || !strings.Contains(err.Error(), "sudo chown -R root:root '"+d+"'") {
		t.Error(err)
	}
}

// La cartera se crea con sudo antes de poner el servicio: esa carpeta la ha creado el programa, y el servicio se la queda entera. Lo que después deje ahí otra persona, no.
func TestUnServicioSeQuedaConLoQueHaPuestoEstePrograma(t *testing.T) {
	soloAdmin(t)
	d, fuera := filepath.Join(t.TempDir(), "red"), filepath.Join(t.TempDir(), "secreto")
	ok(t, os.WriteFile(fuera, []byte("de root"), 0o600))
	if n, sal, mal := ordenar(t, "cartera", "crear", "--sin-contrasena", "--datos", d); n != 0 {
		t.Fatal(sal, mal)
	}
	ok(t, os.Symlink(fuera, filepath.Join(d, "enlace")))
	ok(t, os.Link(fuera, filepath.Join(d, "otro-nombre")))
	time.Sleep(100 * time.Millisecond)
	ok(t, libre(d, -1, time.Now()))
	ok(t, quedarse(d, deRed, deRed, time.Now()))
	x := duenos(t, d)
	if x[d] != deRed || x[filepath.Join(d, cartera.Fichero)] != deRed || x[filepath.Join(d, marca)] != deRed {
		t.Error("la cartera creada con sudo no la podría abrir el servicio:", x)
	}
	if i, err := os.Stat(fuera); err != nil || duenoDe(i).Uid != 0 {
		t.Error("ha cambiado de dueño un fichero de fuera, por un enlace:", err)
	}
	ok(t, os.Remove(filepath.Join(d, "otro-nombre")))
	ok(t, os.Lchown(filepath.Join(d, "enlace"), deRed, deRed))

	// Al repetir la orden sigue valiendo, también con lo que escriba ella misma. Si entre medias alguien ha guardado ahí algo, no.
	empieza := time.Now()
	dejar(t, filepath.Join(d, "de-esta-orden", "x"), 0)
	ok(t, libre(d, deRed, empieza))
	ok(t, quedarse(d, deRed, deRed, empieza))
	if x := duenos(t, d); x[filepath.Join(d, "de-esta-orden", "x")] != deRed {
		t.Error("lo que escribe la misma orden también es del servicio:", x)
	}
	for _, de := range []int{0, deAna} {
		dejar(t, filepath.Join(d, "ajeno", "x"), de)
		time.Sleep(100 * time.Millisecond)
		if err := quedarse(d, deRed, deRed, time.Now()); err == nil || !strings.Contains(err.Error(), "«ajeno»") {
			t.Errorf("de %d: %v", de, err)
		}
		if x := duenos(t, d); x[filepath.Join(d, "ajeno", "x")] != de {
			t.Errorf("de %d, y queda de %d", de, x[filepath.Join(d, "ajeno", "x")])
		}
	}
}

// Cualquier orden con sudo deja lo que escribe a nombre del dueño de la carpeta, y nada más: antes cambiaba también de dueño lo que otros tuvieran ahí.
func TestUnaOrdenConSudoSoloDevuelveLoQueHaEscrito(t *testing.T) {
	soloAdmin(t)
	d := t.TempDir()
	dejar(t, filepath.Join(d, "postgres", "base"), dePostgres)
	dejar(t, filepath.Join(d, "de-root", "copia"), 0)
	ok(t, os.Chown(d, deAna, deAna))
	time.Sleep(100 * time.Millisecond)
	quiero := duenos(t, d)
	if n, sal, mal := ordenar(t, "cartera", "crear", "--sin-contrasena", "--datos", d); n != 0 {
		t.Fatal(sal, mal)
	}
	quiero[filepath.Join(d, cartera.Fichero)] = deAna
	if x := duenos(t, d); !maps.Equal(x, quiero) {
		t.Errorf("queda %v y tenía que quedar %v", x, quiero)
	}
}

// Quien maneja la carpeta es un usuario sin permisos. Si cambia una subcarpeta por un enlace mientras el administrador la repasa, no consigue quedarse con un fichero de fuera: por rutas salía a la vuelta 22.
func TestNadieSeQuedaConLoDeFueraCambiandoUnaCarpetaPorUnEnlace(t *testing.T) {
	soloAdmin(t)
	d := t.TempDir()
	suya, fuera := filepath.Join(d, "red"), filepath.Join(d, "fuera")
	a, b, x := filepath.Join(suya, "a"), filepath.Join(suya, "b"), filepath.Join(suya, "x")
	ok(t, os.MkdirAll(a, 0o755))
	ok(t, os.MkdirAll(fuera, 0o755))
	for i := range 400 {
		ok(t, os.WriteFile(filepath.Join(a, fmt.Sprintf("1%03d", i)), nil, 0o600))
	}
	ok(t, os.WriteFile(filepath.Join(a, "0"), nil, 0o600))
	victima := filepath.Join(fuera, "0")
	ok(t, os.WriteFile(victima, []byte("de root"), 0o600))
	ok(t, os.Symlink(fuera, b))
	ok(t, os.Chown(suya, deRed, deRed))
	fin, acaba := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(acaba)
		for {
			select {
			case <-fin:
				return
			default:
				for _, v := range [][2]string{{a, x}, {b, a}, {a, b}, {x, a}} {
					_ = os.Rename(v[0], v[1])
				}
			}
		}
	}()
	defer func() { close(fin); <-acaba }()
	for n, t0 := 1, time.Now(); time.Since(t0) < 3*time.Second; n++ {
		devolverAlDueno(suya, time.Time{})
		i, err := os.Lstat(victima)
		ok(t, err)
		if duenoDe(i).Uid != 0 {
			t.Fatalf("a la vuelta %d, un fichero de fuera de la carpeta pasa a ser de %d", n, duenoDe(i).Uid)
		}
		for _, c := range []string{a, x} { // que en la vuelta siguiente vuelva a haber algo del administrador
			l, _ := filepath.Glob(filepath.Join(c, "[01]*"))
			for _, f := range l {
				_ = os.Lchown(f, 0, 0)
			}
		}
	}
}

// La carpeta de los ficheros la puede tocar más gente, y los lee el administrador. Un enlace puesto por otro serviría para llevar a la copia un fichero que no puede leer. Las descargas de Hugging Face son enlaces a ficheros del
// mismo dueño, y esas valen.
func TestUnEnlaceNoSirveParaCopiarLoQueNoPuedeLeerQuienLoPuso(t *testing.T) {
	soloAdmin(t)
	d := t.TempDir()
	for x := d; x != "/tmp" && x != "/"; x = filepath.Dir(x) {
		ok(t, os.Chmod(x, 0o755)) // que lo abierto a todos lo esté de verdad
	}
	dejar(t, filepath.Join(d, "de-root", "secreto"), 0)
	dejar(t, filepath.Join(d, "cerrada", "abierto-a-todos"), 0) // como los de /root: el fichero deja leer a cualquiera, y la carpeta no deja llegar
	ok(t, os.Chmod(filepath.Join(d, "cerrada", "abierto-a-todos"), 0o644))
	ok(t, os.Chmod(filepath.Join(d, "cerrada"), 0o700))
	dejar(t, filepath.Join(d, "publica", "de-todos"), 0)
	ok(t, os.Chmod(filepath.Join(d, "publica", "de-todos"), 0o644))
	dejar(t, filepath.Join(d, "blobs", "de-ana"), deAna)
	dejar(t, filepath.Join(d, "ficheros", "normal"), deAna)
	enlaza := func(a, en string, de int) {
		ok(t, os.Symlink(a, en))
		ok(t, os.Lchown(en, de, de))
	}
	en := func(n string) string { return filepath.Join(d, n) }
	enlaza(en("de-root/secreto"), en("escalon"), deAna)
	enlaza(en("de-root"), en("toda"), deAna)
	for _, x := range []struct {
		que, a string
		de     int
		dice   string // vacío: se copia
	}{
		{"de otro, y cerrado", en("de-root/secreto"), deAna, "no copio"},
		{"abierto a todos, en una carpeta que no lo está", en("cerrada/abierto-a-todos"), deAna, "no copio"},
		{"lo mismo con dos enlaces, el primero del administrador", en("escalon"), 0, "no copio"},
		{"lo mismo por una carpeta que es un enlace", en("toda/secreto"), 0, "no copio"},
		{"suyo, como los de Hugging Face", "../blobs/de-ana", deAna, ""},
		{"de otro, pero lo puede leer cualquiera", en("publica/de-todos"), deAna, ""},
		{"puesto por el administrador", en("de-root/secreto"), 0, ""},
	} {
		enlaza(x.a, en("ficheros/modelo.gguf"), x.de)
		_, err := piezasDe(en("ficheros"))
		if x.dice == "" && err != nil || x.dice != "" && (err == nil || !strings.Contains(err.Error(), x.dice) || !strings.Contains(err.Error(), "pon ahí una copia")) {
			t.Errorf("%s: %v", x.que, err)
		}
		ok(t, os.Remove(en("ficheros/modelo.gguf")))
	}
	// La carpeta entera puede ser el enlace: a una cerrada, o a una que se puede mirar pero con algo cerrado dentro.
	dejar(t, filepath.Join(d, "publica", "cerrado"), 0)
	enlaza(en("publica"), en("otra"), deAna)
	for _, x := range []string{"toda", "otra"} {
		if _, err := piezasDe(en(x)); err == nil || !strings.Contains(err.Error(), "no copio") {
			t.Errorf("%s: %v", x, err)
		}
	}
}

// Entre mirar un enlace y abrirlo lo pueden cambiar: cuenta lo que se ha abierto.
func TestUnEnlaceQueCambiaMientrasSeMiraNoCuelaNada(t *testing.T) {
	soloAdmin(t)
	d := t.TempDir()
	dejar(t, filepath.Join(d, "de-root", "secreto"), 0)
	dejar(t, filepath.Join(d, "ficheros", "bueno"), deAna)
	en := func(n string) string { return filepath.Join(d, "ficheros", n) }
	pone := func(a string) { // un enlace, o un fichero normal si no dice a dónde
		if a == "" {
			_ = os.WriteFile(en("nuevo"), nil, 0o600)
		} else {
			_ = os.Symlink(a, en("nuevo"))
		}
		_ = os.Lchown(en("nuevo"), deAna, deAna)
		_ = os.Rename(en("nuevo"), en("modelo.gguf"))
	}
	pone(en("bueno"))
	fin, acaba := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(acaba)
		for {
			select {
			case <-fin:
				return
			default:
				for _, a := range []string{"", en("bueno")} {
					pone(filepath.Join(d, "de-root", "secreto"))
					pone(a)
				}
			}
		}
	}()
	defer func() { close(fin); <-acaba }()
	bien := 0
	for n, t0 := 1, time.Now(); time.Since(t0) < 3*time.Second; n++ {
		f, _, err := abrirAjeno(en("modelo.gguf"))
		if err != nil {
			continue
		}
		i, err := f.Stat()
		ok(t, err)
		ok(t, f.Close())
		if bien++; duenoDe(i).Uid == 0 {
			t.Fatalf("a la vuelta %d ha abierto un fichero del administrador", n)
		}
	}
	if bien == 0 {
		t.Error("no ha podido abrir ni una vez el bueno")
	}
}

// Lo copiado lo leen el servicio y el administrador, y nadie más. Lo que alguien haya dejado al lado no se toca.
func TestLoCopiadoLoLeeSoloElServicio(t *testing.T) {
	soloAdmin(t)
	d := t.TempDir()
	t.Chdir(d)
	dir := filepath.Join(d, "ajustes")
	dejar(t, filepath.Join("ficheros", "sub", "uno"), deAna)
	ok(t, os.Chmod("ficheros/sub/uno", 0o644))
	dejar(t, filepath.Join(dir, "notas.txt"), deAna)
	_, _, err := llevarFicheros(dir, filepath.Join(d, "datos"), []string{"--ficheros", "ficheros"})
	ok(t, err)
	ok(t, apuntarCopiado(dir, append(loCopiado(dir), "borrado-a-mano"))) // lo que ya no está no impide poner el servicio
	ok(t, paraElServicio(dir, deRed))
	for f, modo := range map[string]os.FileMode{"ficheros": 0o750, "ficheros/sub": 0o750, "ficheros/sub/uno": 0o640, "notas.txt": 0o600} {
		i, err := os.Stat(filepath.Join(dir, f))
		ok(t, err)
		s, uid, gid := duenoDe(i), 0, deRed
		if f == "notas.txt" {
			uid, gid = deAna, deAna
		}
		if i.Mode().Perm() != modo || int(s.Uid) != uid || int(s.Gid) != gid {
			t.Errorf("%s: %v de %d:%d", f, i.Mode(), s.Uid, s.Gid)
		}
	}
}

// Sin ser administrador se ve lo mismo con dos números: lo mío es mío, y para otro es de otros.
func TestUnaCarpetaEsLibreSiNoHayNadaDeOtros(t *testing.T) {
	d, yo := t.TempDir(), os.Getuid()
	luego := time.Now().Add(time.Hour)
	for _, uid := range []int{-1, yo, deRed} {
		ok(t, libre(d, uid, luego))
		ok(t, libre(filepath.Join(d, "no-existe"), uid, luego))
	}
	ok(t, os.WriteFile(filepath.Join(d, "algo"), nil, 0o600))
	ok(t, libre(d, yo, luego))
	for _, uid := range []int{-1, deRed} {
		if err := libre(d, uid, luego); err == nil || !strings.Contains(err.Error(), "«algo»") {
			t.Error(uid, err)
		}
	}
}

// Una carpeta del sistema no se le da a nadie, tampoco si se llega por un enlace. Y sin nombre no es «la carpeta en la que estés».
func TestDondeNoVanLosDatosDeUnServicio(t *testing.T) {
	d := t.TempDir()
	for de, a := range map[string]string{"etc": "/etc", "mnt": "/mnt", "casas": "/home", "raiz": "/", "roto": "/no-existe/nada"} {
		ok(t, os.Symlink(a, filepath.Join(d, de)))
	}
	ok(t, os.Symlink(filepath.Join(d, "etc"), filepath.Join(d, "dos-saltos")))
	for datos, dice := range map[string]string{
		"": "necesita una carpeta", "/": "en /,", "/etc": "en /etc,", "/etc/red": "en /etc/red,", "/usr/local/red": "en /usr/local/red,", "/var": "en /var,", "/var/lib/": "en /var/lib,", "/boot": "en /boot,", "/dev/shm": "en /dev/shm,",
		"/proc": "en /proc,", "/sys": "en /sys,", "/opt": "en /opt,", "/srv": "en /srv,", "/mnt": "en /mnt,", "/media": "en /media,", "/mnt/disco/..": "en /mnt,", "/opt/red/versiones": "en /opt/red/versiones,",
		"/home": "en /home:", "/root": "en /root:", "/tmp": "en /tmp:", "/home/ana/red": "en /home/ana/red:",
		filepath.Join(d, "etc"): "en /etc,", filepath.Join(d, "etc", "nueva", "red"): "en /etc/nueva/red,", filepath.Join(d, "mnt"): "en /mnt,", filepath.Join(d, "casas", "ana", "red"): "en /home/ana/red:", filepath.Join(d, "roto", "red"): "roto es un enlace a algo que no existe", filepath.Join(d, "raiz"): "en /,", filepath.Join(d, "dos-saltos"): "en /etc,",
	} {
		for _, args := range [][]string{{"--datos", datos}, {"--datos=" + datos}} {
			if x, _, err := datosAparte(args); err == nil || !strings.Contains(err.Error(), dice) {
				t.Errorf("%q: %s %v", args, x, err)
			}
		}
	}
	for _, datos := range []string{"/mnt/disco/red", "/srv/red", "/var/lib/red", "/datos", "/opt/colmena"} {
		if x, _, err := datosAparte([]string{"--datos", datos}); err != nil || x != datos {
			t.Errorf("%s: %s %v", datos, x, err)
		}
	}
}
