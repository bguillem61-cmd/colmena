package main

// Dejar encendida una orden. Un programa abierto en una terminal se cierra con ella, y un servidor así no sirve a nadie. «red servicio poner» deja esa misma orden como servicio del sistema (systemd): sigue al
// cerrar la ventana y vuelve sola si falla o si se reinicia el ordenador. No corre como administrador: lleva las mismas protecciones que los servidores del proyecto (despliegue/nube.sh.tmpl), y una prueba lo mira.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"colmena/interno/app"
	"colmena/interno/cartera"
	"colmena/interno/descarga"
	"colmena/interno/puerta/enlace"
)

func init() {
	ordenes["servicio"] = orden{"deja encendida una orden al cerrar la ventana y al reiniciar, dice si sigue o la quita", correrServicio}
}

const ayudaServicio = `Uso: red servicio poner ORDEN [opciones de esa orden]
     red servicio ver
     red servicio quitar ORDEN

Deja encendida una orden aunque cierres la ventana, y la enciende sola si se reinicia el ordenador. Es para Linux con systemd, y pide sudo.
Pon «servicio poner» delante de lo que ya te funciona a mano. Por ejemplo:

  sudo red servicio poner servidor --responsable "Tu nombre"
  sudo red servicio poner mesa --url http://1.2.3.4:8080
  sudo red servicio poner contesta --responsable "Tu nombre" --contacto "hola@taller.example" --pais ES
  sudo red servicio poner silla presentarse --regla regla.json

También con nodo y arbitro. No corre como administrador: lo lleva un usuario aparte, «red», que solo escribe en su carpeta de datos, ` + datosDeServicio + `.
Para guardarlo todo en otro disco: --datos /mnt/disco/red, una carpeta que no exista o esté vacía. Si ya tiene cosas de otros, no la toca.
Para pasarlo a otra versión del programa, o cambiarle algo, repite la orden.
`

const (
	datosDeServicio  = "/var/lib/red"
	usuarioServicio  = "red"
	carpetaUnidades  = "/etc/systemd/system"
	carpetaAjustes   = "/etc/red"           // copias de los ficheros que nombra la orden: el servicio no ve la carpeta de nadie
	carpetaVersiones = "/opt/red/versiones" // y del programa, si no viene de un paquete del sistema
)

// unServicio es una orden que se puede dejar encendida.
type unServicio struct {
	nombre string   // en systemd se llama red-NOMBRE
	orden  []string // lo que se escribe a mano
	que    string
	espera int // segundos hasta volver a intentarlo si se para
}

var servicios = []unServicio{
	{"servidor", []string{"servidor"}, "el servidor", 3},
	{"mesa", []string{"mesa"}, "la mesa", 30},
	{"contesta", []string{"contesta"}, "el que contesta preguntas", 30},
	{"candidatura", []string{"silla", "presentarse"}, "tu candidatura", 10},
	{"nodo", []string{"nodo"}, "la ayuda a la red", 30},
	{"arbitro", []string{"arbitro"}, "el que comprueba trabajos", 30},
}

func (v unServicio) unidad() string { return "red-" + v.nombre + ".service" }
func (v unServicio) fichero() string {
	return filepath.Join(carpetaUnidades, v.unidad())
}
func (v unServicio) puesto() bool { _, err := os.Stat(v.fichero()); return err == nil }

// abreIA dice si esa orden mueve la IA aquí: entonces tiene que ver la tarjeta gráfica.
func (v unServicio) abreIA(args []string) bool {
	return v.nombre == "contesta" || v.nombre == "nodo" || v.nombre == "arbitro" || v.nombre == "servidor" && (lleva(args, "contesta") || lleva(args, "arbitro"))
}

// lleva dice si entre las opciones está esa.
func lleva(args []string, opcion string) bool {
	return slices.ContainsFunc(args, func(a string) bool { n, _, _ := opcionDe(a); return n == opcion })
}

// servicioDe separa qué servicio es de sus opciones. Vale también por su nombre: «quitar candidatura».
func servicioDe(args []string) (unServicio, []string, error) {
	for _, v := range servicios {
		if n := len(v.orden); len(args) >= n && slices.Equal(args[:n], v.orden) {
			return v, args[n:], nil
		}
		if len(args) > 0 && args[0] == v.nombre {
			return v, args[1:], nil
		}
	}
	return unServicio{}, nil, malUso("di cuál: servidor, mesa, contesta, silla presentarse, nodo o arbitro")
}

func correrServicio(ctx context.Context, args []string) error {
	if len(args) == 0 || slices.Contains([]string{"-h", "--help", "-help", "ayuda"}, args[0]) {
		fmt.Print(conMiOrden(ayudaServicio))
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer: poner, ver o quitar")
		}
		return nil
	}
	f, hay := map[string]func(context.Context, []string) error{"poner": servicioPoner, "ver": servicioVer, "quitar": servicioQuitar}[args[0]]
	if !hay {
		return malUso("no conozco «servicio %s»: puede ser poner, ver o quitar", args[0])
	}
	if runtime.GOOS != "linux" {
		return errors.New("esto es solo para Linux. En Windows y en Mac, para que el programa se abra al encender el ordenador, está «Ajustes» en su ventana")
	}
	if !esCarpeta("/run/systemd/system") {
		return errors.New("este Linux no usa systemd (pasa en muchos contenedores alquilados), y de momento no sé dejarlo puesto de otra forma. Para que siga al cerrar la ventana: nohup ORDEN > registro.txt 2>&1 &")
	}
	return f(ctx, args[1:])
}

// --- Poner ---

func servicioPoner(ctx context.Context, args []string) error {
	v, suyas, err := servicioDe(args)
	if err == nil {
		err = seEntiende(suyas...)
	}
	if err != nil {
		return err
	}
	if slices.ContainsFunc(suyas, func(a string) bool { return slices.Contains([]string{"-h", "--help", "-help"}, a) }) {
		return ordenes[v.orden[0]].correr(ctx, append(slices.Clone(v.orden[1:]), "--help"))
	}
	if os.Geteuid() != 0 {
		return errors.New("escríbelo con sudo delante: hace falta para dejar algo puesto en el sistema. El servicio no correrá como administrador")
	}
	empieza := time.Now()
	datos, suyas, err := datosAparte(suyas)
	if err == nil {
		err = seEntiende(datos) // por si era un enlace a una carpeta con otro nombre
	}
	if err != nil {
		return err
	}
	if err := libre(datos, uidDeServicio(), empieza); err != nil { // lo primero, antes de escribir nada en ningún sitio
		return err
	}
	if err := os.MkdirAll(filepath.Dir(datos), 0o755); err != nil { // las de encima, que el servicio pueda pasar por ellas
		return err
	}
	candidatura := servicios[slices.IndexFunc(servicios, func(x unServicio) bool { return x.nombre == "candidatura" })]
	if servidor := servicios[0]; v.nombre == "candidatura" && servidor.puesto() {
		return fmt.Errorf("aquí ya hay un servidor encendido, y él mismo enseña tu candidatura: no hace falta otro servicio. Preséntate con %s", ordenPara(datos, append(slices.Clone(v.orden), suyas...)...))
	}
	ajustes := filepath.Join(carpetaAjustes, v.nombre)
	suyas, nuevas, err := llevarFicheros(ajustes, datos, suyas)
	if err != nil {
		return err
	}
	listo := false
	defer func() {
		if !listo && len(nuevas) > 0 { // el que había sigue con lo suyo, que no se ha tocado
			quitarCopiado(ajustes, func(f string) bool { return !slices.Contains(nuevas, f) })
		}
	}()
	if suyas, err = v.antes(ctx, datos, suyas); err != nil {
		return err
	}
	exe, err := programaFijo()
	if err != nil {
		return err
	}
	gid, err := usuarioYCarpeta(datos, empieza)
	if err == nil {
		err = paraElServicio(ajustes, gid)
	}
	if err != nil {
		return err
	}
	if err := seEntiende(suyas...); err != nil { // otra vez: lo copiado lleva el nombre de lo que señalaba un enlace
		return err
	}
	resolv, _ := os.ReadFile("/etc/resolv.conf")
	nueva := escribirUnidad(v, exe, datos, suyas, dnsDeCasa(string(resolv)), gruposDeTarjeta(v.abreIA(suyas)))
	vieja, _ := os.ReadFile(v.fichero())
	sobra := v.nombre == "servidor" && candidatura.puesto() // los dos usan los puertos 80 y 443, y el servidor la enseña también
	if sobra {
		if _, err := systemctl(ctx, "stop", candidatura.unidad()); err != nil {
			return err
		}
	}
	fmt.Println("Lo enciendo…")
	desde := time.Now()
	if err = encender(ctx, v, []byte(nueva)); err != nil {
		cortado := ctx.Err() != nil
		ctx := context.WithoutCancel(ctx) // aunque se haya cortado: no se puede quedar sin ninguno
		pasa, dice := "no arranca", porQue(ctx, v, desde)
		if cortado {
			pasa, dice = "lo has cortado antes de que arrancara", ""
		}
		que := "No lo he dejado puesto."
		if len(vieja) > 0 { // lo que había funcionaba
			que = "He vuelto a dejar el que había."
			if e := encender(ctx, v, vieja); e != nil {
				que = "Y el que había tampoco vuelve."
			}
		} else if e := retirar(ctx, v); e != nil {
			que = "Y no consigo quitarlo: " + e.Error() + "."
		}
		if sobra {
			if _, e := systemctl(ctx, "start", candidatura.unidad()); e != nil {
				que += " La candidatura tampoco vuelve: " + e.Error() + "."
			}
		}
		return errors.New(strings.TrimSpace(pasa + ". " + que + " " + dice))
	}
	listo = true
	quitarCopiado(ajustes, func(f string) bool {
		return slices.ContainsFunc(suyas, func(a string) bool { return strings.Contains(a, f) })
	})
	if sobra {
		if err := retirar(ctx, candidatura); err != nil {
			return err
		}
		fmt.Println("He quitado el servicio de la candidatura: ahora la enseña el servidor.")
	}
	limpiarVersiones()
	fmt.Printf("Puesto. Sigue en marcha aunque cierres esta ventana, y vuelve si se reinicia el ordenador. Lo lleva el usuario «%s»; lo suyo está en %s.\n", usuarioServicio, datos)
	e := estadoDe(ctx, v)
	if e.dice != "" {
		fmt.Println(e.dice)
	}
	if l := entradas(e.dice); len(l) > 0 && v.publico() {
		fmt.Println("Pruebo a entrar desde fuera; la primera vez, el certificado tarda un minuto o dos…")
		fmt.Println(seEntra(ctx, l[0], 2*time.Minute))
	}
	fmt.Printf("Para ver si sigue:  %s\nPara quitarlo:      %s\n", ordenPara("", "servicio", "ver"), ordenPara("", "servicio", "quitar", v.nombre))
	return nil
}

// seEntiende comprueba que nada de la orden lleve saltos de línea ni otros signos que no se ven. Se escribe en un fichero que systemd lee por líneas y como
// administrador, y el nombre de una carpeta lo puede haber elegido otra persona: con un salto de línea dentro, mandaría ella.
func seEntiende(orden ...string) error {
	for _, a := range orden {
		if !utf8.ValidString(a) || strings.ContainsFunc(a, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) {
			return malUso("%q lleva un salto de línea u otro signo que no se ve: cámbiale el nombre y repite la orden", a)
		}
	}
	return nil
}

// publico dice si ese servicio se tiene que ver desde internet por https.
func (v unServicio) publico() bool { return v.nombre == "servidor" || v.nombre == "candidatura" }

// antes hace en la terminal lo que un servicio no puede: preguntar, enseñar un aviso y decir que se apunten las 12 palabras.
func (v unServicio) antes(ctx context.Context, datos string, args []string) ([]string, error) {
	if f, err := cartera.Ver(filepath.Join(datos, cartera.Fichero)); err == nil && f.ConContrasena && v.nombre != "servidor" {
		return nil, fmt.Errorf("la cartera de %s tiene contraseña, y un servicio que se enciende solo no puede escribirla. Ponla sin ella, con sus 12 palabras: %s", datos, ordenPara(datos, "cartera", "crear", "--recuperar", "--sin-contrasena"))
	}
	lleva := func(n string) bool { return lleva(args, n) }
	switch v.nombre {
	case "mesa":
		if !lleva("si") {
			fmt.Println(avisoMesa)
			if !preguntaSi("¿La ponemos? Escribe «si» y pulsa Intro: ") {
				return nil, errors.New("no se ha puesto. Para aceptar el aviso sin que pregunte: --si")
			}
			args = append([]string{"--si"}, args...)
		}
		if !lleva("puesto") {
			if _, err := carteraDeTerminal(datos); err != nil {
				return nil, err
			}
		}
	case "nodo":
		if _, err := carteraDeTerminal(datos); err != nil {
			return nil, err
		}
	case "contesta":
		if _, err := cartera.Ver(filepath.Join(datos, cartera.Fichero)); errors.Is(err, cartera.ErrNoHay) && !lleva("cartera") {
			fmt.Printf("En %s no hay ninguna cartera: lo que gasten las personas en tus respuestas irá a una cuenta que solo está en este ordenador. Si la quieres poder recuperar con 12 palabras: %s, y repite esta orden.\n",
				datos, ordenPara(datos, "cartera", "crear", "--sin-contrasena"))
		}
	case "candidatura": // se firma aquí, a la vista; el servicio solo la enseña
		if err := presentarse(ctx, append([]string{"--datos", datos}, args...), true); err != nil {
			return nil, err
		}
		if !lleva("servir") {
			args = append([]string{"--servir"}, args...)
		}
	}
	return args, nil
}

// opcionDe separa «--nombre=valor». con dice si el valor va pegado.
func opcionDe(a string) (nombre, valor string, con bool) {
	if !strings.HasPrefix(a, "-") {
		return "", "", false
	}
	return strings.Cut(strings.TrimLeft(a, "-"), "=")
}

// datosAparte saca --datos de las opciones. Sin ella, la carpeta de los servicios.
func datosAparte(args []string) (datos string, quedan []string, err error) {
	datos = datosDeServicio
	for i := 0; i < len(args); i++ {
		n, x, con := opcionDe(args[i])
		if n != "datos" {
			quedan = append(quedan, args[i])
			continue
		}
		if !con {
			if i++; i == len(args) {
				return "", nil, malUso("falta el valor de la opción --datos")
			}
			x = args[i]
		}
		if x == "" {
			return "", nil, malUso("--datos necesita una carpeta. Sin esa opción se usa %s", datosDeServicio)
		}
		if datos, err = filepath.Abs(x); err != nil {
			return "", nil, err
		}
	}
	if datos, err = rutaReal(datos); err != nil {
		return "", nil, err
	}
	for _, no := range []string{"/home", "/root", "/run/user", "/tmp", "/var/tmp"} {
		if dentroDe(no, datos) {
			return "", nil, fmt.Errorf("los datos de un servicio no pueden estar en %s: no ve las carpetas de las personas. Quita --datos y usará %s. Para llevar ahí tu cartera: %s",
				datos, datosDeServicio, ordenPara(datosDeServicio, "cartera", "crear", "--recuperar", "--sin-contrasena"))
		}
	}
	// Del sistema: estas a secas, y las otras enteras.
	aSecas := []string{"/", "/var", "/var/lib", "/var/log", "/var/cache", "/opt", "/srv", "/mnt", "/media"}
	enteras := []string{"/etc", "/usr", "/boot", "/dev", "/proc", "/sys", "/run", "/bin", "/sbin", "/lib", "/lib64", "/opt/red"}
	if slices.Contains(aSecas, datos) || slices.ContainsFunc(enteras, func(no string) bool { return dentroDe(no, datos) }) {
		return "", nil, fmt.Errorf("los datos de un servicio no pueden estar en %s, que es del sistema. Di una carpeta para ellos solos, por ejemplo /mnt/disco/red. Sin --datos se usa %s", datos, datosDeServicio)
	}
	return datos, quedan, nil
}

// rutaReal es una ruta sin enlaces, aunque lo último todavía no exista.
func rutaReal(ruta string) (string, error) {
	r, err := filepath.EvalSymlinks(ruta)
	if !errors.Is(err, os.ErrNotExist) || ruta == filepath.Dir(ruta) {
		return r, err
	}
	if _, err := os.Lstat(ruta); err == nil {
		return "", fmt.Errorf("%s es un enlace a algo que no existe", ruta)
	}
	d, err := rutaReal(filepath.Dir(ruta))
	return filepath.Join(d, filepath.Base(ruta)), err
}

func dentroDe(dir, ruta string) bool {
	r, err := filepath.Rel(dir, ruta)
	return err == nil && r != ".." && !strings.HasPrefix(r, "../")
}

// traslado es algo que nombra la orden y hay que llevar a la carpeta del sistema.
type traslado struct {
	de, a  string
	piezas []pieza
}

type pieza struct {
	ruta  string // dentro de la carpeta; si es un fichero suelto, «.»
	bytes int64
}

// llevarFicheros copia a dir los ficheros y carpetas que nombra la orden, que suelen estar en la carpeta de una persona, y pone ahí sus rutas. Nunca encima de lo que ya hay, que lo está usando el servicio de ahora. Da también
// lo que ha copiado, para quitarlo si al final no se pone. Lo que lleva llaves no se copia: se dice cómo llevarlo.
func llevarFicheros(dir, datos string, args []string) (r, nuevas []string, err error) {
	lleva := []string{"red", "ficheros", "web", "manifiesto", "regla", "aspirante", "prueba"}
	llaves := []string{"cartera", "claves"}
	r = slices.Clone(args)
	var todo []traslado
	var total int64
	for i := 0; i < len(r); i++ {
		n, x, con := opcionDe(r[i])
		if !slices.Contains(lleva, n) && !slices.Contains(llaves, n) {
			continue
		}
		if !con {
			if i++; i == len(r) {
				break // que lo diga la propia orden
			}
			x = r[i]
		}
		var l []string
		for _, f := range porComas(x) {
			a, err := filepath.Abs(f)
			if err != nil {
				return nil, nil, err
			}
			_, falta := os.Stat(a)
			switch {
			case n == "aspirante" && falta != nil: // es un nombre, no un fichero
				a = f
			case falta != nil:
				return nil, nil, fmt.Errorf("--%s: no encuentro %s", n, a)
			case dentroDe(datos, a) || dentroDe(dir, a):
			case slices.Contains(llaves, n):
				return nil, nil, fmt.Errorf("--%s: el servicio no puede abrir lo que hay en %s. Lleva esa cartera a su carpeta con las 12 palabras: %s. Después, --%s %s", n, a, ordenPara(datos, "cartera", "crear", "--recuperar", "--sin-contrasena"), n, datos)
			default:
				c := traslado{de: a, a: filepath.Join(dir, filepath.Base(a))}
				for i := 2; existeAlgo(c.a) || slices.ContainsFunc(todo, func(x traslado) bool { return x.a == c.a }); i++ {
					c.a = filepath.Join(dir, fmt.Sprintf("%d-%s", i, filepath.Base(a)))
				}
				if c.piezas, err = piezasDe(a); err != nil {
					return nil, nil, fmt.Errorf("--%s: %w", n, err)
				}
				for _, p := range c.piezas {
					total += p.bytes
				}
				todo, a = append(todo, c), c.a
			}
			l = append(l, a)
		}
		if r[i] = strings.Join(l, ","); con {
			r[i] = "--" + n + "=" + r[i]
		}
	}
	if len(todo) == 0 {
		return r, nil, nil
	}
	if hay := descarga.EspacioLibre(dir); hay > 0 && uint64(total+total/10+64<<20) > hay { // con algo de margen: es el disco del sistema
		return nil, nil, fmt.Errorf("hay que copiar %s a %s, porque el servicio no ve la carpeta de nadie, y quedan %s libres. No he copiado nada: haz sitio, o quita de la orden lo que no haga falta", descarga.Tamano(total), dir, descarga.Tamano(int64(hay)))
	}
	fmt.Printf("Copio %s a %s, porque el servicio no ve la carpeta de nadie. Si después cambias esos ficheros, repite la orden.\n", descarga.Tamano(total), dir)
	apuntados := loCopiado(dir)
	for _, c := range todo {
		nuevas = append(nuevas, c.a)
		apuntados = append(apuntados, filepath.Base(c.a))
	}
	err = errors.Join(os.MkdirAll(dir, 0o755), apuntarCopiado(dir, apuntados)) // antes de copiar: si se corta a medias, también se sabe que es suyo
	for _, c := range todo {
		for _, p := range c.piezas {
			if err == nil {
				if err = copiarPieza(filepath.Join(c.de, p.ruta), filepath.Join(c.a, p.ruta), p.bytes); err != nil {
					err = fmt.Errorf("no he podido copiar %s, y he borrado lo copiado: %w", c.de, sinSitio(err, dir))
				}
			}
		}
	}
	if err != nil {
		quitarCopiado(dir, func(f string) bool { return !slices.Contains(nuevas, f) })
		return nil, nil, err
	}
	return r, nuevas, nil
}

// piezasDe dice qué ficheros hay en lo que se va a copiar. De un enlace se copia lo que señala: en la copia no llevaría a ningún sitio. Cada uno se abre por la ruta que ha dicho la persona, y no por la de verdad: la carpeta
// entera también puede ser un enlace que ha puesto otro.
func piezasDe(de string) (l []pieza, err error) {
	f, raiz, err := abrirAjeno(de)
	if err != nil {
		return nil, err
	}
	f.Close()
	err = filepath.WalkDir(raiz, func(ruta string, x fs.DirEntry, err error) error {
		if err != nil || x.IsDir() {
			return err
		}
		d, err := filepath.Rel(raiz, ruta)
		if err != nil {
			return err
		}
		f, bytes, err := abrirPieza(filepath.Join(de, d))
		if err != nil {
			return err
		}
		l = append(l, pieza{d, bytes})
		return f.Close()
	})
	if err == nil && len(l) == 0 {
		err = fmt.Errorf("%s está vacía", de)
	}
	return l, err
}

// reLlaves son los ficheros donde se guarda una cartera o las llaves de un servidor; también los que se apartan al recuperarla y los que se quedan a medias.
var reLlaves = regexp.MustCompile(`^(\.?(cartera|claves)(-[^.]*)?(\.json)?|.*\.clave)$`)

// abrirPieza abre un fichero para copiarlo, si lo es y no lleva llaves. Cuenta también cómo se llama lo que señala un enlace.
func abrirPieza(ruta string) (f *os.File, bytes int64, err error) {
	f, deVerdad, err := abrirAjeno(ruta)
	if err != nil {
		return nil, 0, err
	}
	i, err := f.Stat()
	switch {
	case err != nil:
	case !i.Mode().IsRegular():
		err = fmt.Errorf("no puedo copiar %s: no es un fichero", ruta)
	case reLlaves.MatchString(filepath.Base(ruta)) || reLlaves.MatchString(filepath.Base(deVerdad)):
		err = fmt.Errorf("en %s hay una cartera o unas llaves (%s), y no las copio. Di una carpeta que solo tenga los ficheros de la red", filepath.Dir(ruta), deVerdad)
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, i.Size(), nil
}

// copiarPieza copia un fichero del tamaño que se midió. De momento solo lo puede leer el administrador: paraElServicio se lo da después.
func copiarPieza(de, a string, bytes int64) error {
	l, _, err := abrirPieza(de)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := os.MkdirAll(filepath.Dir(a), 0o700); err != nil {
		return err
	}
	e, err := os.OpenFile(a, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(e, io.LimitReader(l, bytes+1)) // uno de más: si ha crecido se nota, y no llena el disco
	if err == nil && n != bytes {
		err = fmt.Errorf("%s ha cambiado mientras lo copiaba", de)
	}
	return errors.Join(err, e.Sync(), e.Close())
}

// paraElServicio deja lo copiado de modo que lo lean el servicio y el administrador, y nadie más: donde estaba quizá no lo podía leer cualquiera.
func paraElServicio(dir string, gid int) error {
	for _, n := range loCopiado(dir) {
		err := filepath.WalkDir(filepath.Join(dir, n), func(ruta string, x fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) { // alguien lo borró a mano, o se fue la luz antes de copiarlo
				return nil
			}
			if err != nil {
				return err
			}
			modo := os.FileMode(0o640)
			if x.IsDir() {
				modo = 0o750
			}
			return errors.Join(os.Lchown(ruta, 0, gid), os.Chmod(ruta, modo))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// listaCopiado está en cada carpeta de ajustes y dice qué ha puesto ahí el programa. Solo eso se borra: lo demás lo ha dejado alguien a mano.
const listaCopiado = ".copiado-por-colmena"

func loCopiado(dir string) (l []string) {
	b, _ := os.ReadFile(filepath.Join(dir, listaCopiado))
	_ = json.Unmarshal(b, &l)
	return slices.DeleteFunc(l, func(n string) bool { return n != filepath.Base(n) || n == "." || n == ".." })
}

func apuntarCopiado(dir string, l []string) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return escribirBytes(filepath.Join(dir, listaCopiado), b)
}

// quitarCopiado borra de una carpeta de ajustes lo que puso ahí el programa y ya no hace falta. Si queda algo de otros, lo dice.
func quitarCopiado(dir string, haceFalta func(ruta string) bool) {
	var siguen, deOtros []string
	for _, n := range loCopiado(dir) {
		if haceFalta(filepath.Join(dir, n)) {
			siguen = append(siguen, n)
		} else {
			_ = os.RemoveAll(filepath.Join(dir, n))
		}
	}
	if len(siguen) > 0 {
		_ = apuntarCopiado(dir, siguen)
	} else {
		_ = os.Remove(filepath.Join(dir, listaCopiado))
	}
	l, _ := os.ReadDir(dir)
	for _, x := range l {
		if x.Name() != listaCopiado && !slices.Contains(siguen, x.Name()) {
			deOtros = append(deOtros, "«"+x.Name()+"»")
		}
	}
	if len(deOtros) > 0 {
		fmt.Printf("En %s hay algo que no puso este programa, y lo dejo como está: %s\n", dir, strings.Join(deOtros, ", "))
	}
	_ = os.Remove(dir) // solo si ha quedado vacía
}

// sinSitio dice en español que el disco está lleno.
func sinSitio(err error, dir string) error {
	if errors.Is(err, syscall.ENOSPC) {
		return fmt.Errorf("no queda sitio en el disco de %s", dir)
	}
	return err
}

// copiar un fichero o una carpeta entera en el sitio de lo que hubiera.
func copiar(de, a string, modo os.FileMode) error {
	if err := errors.Join(os.MkdirAll(filepath.Dir(a), 0o755), os.RemoveAll(a+".nuevo")); err != nil {
		return err
	}
	if esCarpeta(de) {
		if err := errors.Join(os.CopyFS(a+".nuevo", os.DirFS(de)), os.RemoveAll(a)); err != nil {
			return err
		}
		return os.Rename(a+".nuevo", a)
	}
	l, err := os.Open(de)
	if err != nil {
		return err
	}
	defer l.Close()
	e, err := os.OpenFile(a+".nuevo", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, modo)
	if err != nil {
		return err
	}
	_, err = io.Copy(e, l)
	if err = errors.Join(err, e.Chmod(modo), e.Sync(), e.Close()); err != nil {
		return err
	}
	return os.Rename(a+".nuevo", a)
}

// programaFijo da un programa que el servicio pueda abrir: el del paquete del sistema o, si se ha abierto desde la carpeta de una persona, una copia en la del sistema, con su motor.
func programaFijo() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	if app.LeerClase() == "deb" || dentroDe(carpetaVersiones, exe) {
		return exe, nil
	}
	f, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	d := filepath.Join(carpetaVersiones, hex.EncodeToString(h.Sum(nil))[:16])
	if esCarpeta(d) {
		return filepath.Join(d, "red"), nil
	}
	nueva := d + ".nueva"
	defer os.RemoveAll(nueva) // si no se acaba, que no se quede ocupando el disco
	if err := errors.Join(os.RemoveAll(nueva), os.MkdirAll(nueva, 0o755)); err != nil {
		return "", err
	}
	for _, n := range []string{"motor", "paquete.txt", "LICENSE.txt", "LICENCIAS.txt"} {
		if de := filepath.Join(filepath.Dir(exe), n); existeAlgo(de) {
			if err := copiar(de, filepath.Join(nueva, n), 0o644); err != nil {
				return "", fmt.Errorf("no puedo copiar el programa a %s: %w", carpetaVersiones, sinSitio(err, carpetaVersiones))
			}
		}
	}
	if err := copiar(exe, filepath.Join(nueva, "red"), 0o755); err != nil {
		return "", fmt.Errorf("no puedo copiar el programa a %s: %w", carpetaVersiones, sinSitio(err, carpetaVersiones))
	}
	return filepath.Join(d, "red"), os.Rename(nueva, d)
}

func existeAlgo(r string) bool { _, err := os.Stat(r); return err == nil }

// reCopiaPrograma es como se llaman las copias del programa. Lo demás que haya ahí no es suyo.
var reCopiaPrograma = regexp.MustCompile(`^[0-9a-f]{16}(\.nueva)?$`)

// limpiarVersiones borra las copias del programa que ya no usa ningún servicio.
func limpiarVersiones() {
	l, _ := filepath.Glob(filepath.Join(carpetaVersiones, "*"))
	var usan strings.Builder
	for _, v := range servicios {
		b, _ := os.ReadFile(v.fichero())
		usan.Write(b)
	}
	for _, d := range l {
		if reCopiaPrograma.MatchString(filepath.Base(d)) && !strings.Contains(usan.String(), d+"/") {
			_ = os.RemoveAll(d)
		}
	}
}

// uidDeServicio es el del usuario sin permisos que lleva los servicios, o -1 si todavía no existe.
func uidDeServicio() int {
	u, err := user.Lookup(usuarioServicio)
	if err != nil {
		return -1
	}
	n, err := strconv.Atoi(u.Uid)
	if err != nil {
		return -1
	}
	return n
}

// usuarioYCarpeta crea, si faltan, el usuario sin permisos y su carpeta, y le da lo que haya puesto en ella este programa.
func usuarioYCarpeta(datos string, desde time.Time) (gid int, err error) {
	u, err := user.Lookup(usuarioServicio)
	if err != nil {
		nadie := "/usr/sbin/nologin"
		if !existeAlgo(nadie) {
			nadie = "/sbin/nologin"
		}
		if b, err := exec.Command("useradd", "--system", "--user-group", "--home-dir", datosDeServicio, "--no-create-home", "--shell", nadie, usuarioServicio).CombinedOutput(); err != nil {
			return 0, fmt.Errorf("no puedo crear el usuario «%s»: %w: %s", usuarioServicio, err, strings.TrimSpace(string(b)))
		}
		if u, err = user.Lookup(usuarioServicio); err != nil {
			return 0, err
		}
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err := errors.Join(err1, err2); err != nil {
		return 0, err
	}
	if uid == 0 {
		return 0, fmt.Errorf("el usuario «%s» de este ordenador es un administrador: no lo uso", usuarioServicio)
	}
	return gid, quedarse(datos, uid, gid, desde)
}

// dnsDeCasa son los servidores de nombres que están en la red interna de este ordenador. El servicio no puede hablar con nada de dentro, salvo con ellos: sin nombres no encontraría a nadie.
func dnsDeCasa(resolv string) (l []string) {
	for x := range strings.Lines(resolv) {
		if c := strings.Fields(x); len(c) > 1 && c[0] == "nameserver" {
			if a, err := netip.ParseAddr(c[1]); err == nil && (a.IsPrivate() || a.IsLinkLocalUnicast()) {
				l = append(l, a.WithZone("").String())
			}
		}
	}
	return l
}

// gruposDeTarjeta son los que dejan usar la tarjeta gráfica, de los que haya en este Linux.
func gruposDeTarjeta(abre bool) (l []string) {
	for _, g := range []string{"render", "video"} {
		if _, err := user.LookupGroup(g); abre && err == nil {
			l = append(l, g)
		}
	}
	return l
}

// escribirUnidad es el fichero del servicio. Las protecciones son las de despliegue/nube.sh.tmpl, con una salvedad: quien abre la IA tiene que ver la tarjeta gráfica.
func escribirUnidad(v unServicio, exe, datos string, args, dns, grupos []string) string {
	todo := append(append([]string{exe}, v.orden...), append([]string{"--datos", datos}, args...)...)
	var orden []string
	for _, a := range todo {
		orden = append(orden, citar(a))
	}
	dispositivos := "PrivateDevices=true"
	if v.abreIA(args) {
		dispositivos = "PrivateDevices=false"
		if len(grupos) > 0 {
			dispositivos += "\nSupplementaryGroups=" + strings.Join(grupos, " ")
		}
	}
	casa := ""
	if len(dns) > 0 {
		casa = "IPAddressAllow=" + strings.Join(dns, " ") + "\n"
	}
	return fmt.Sprintf(`# Lo ha escrito «red servicio poner». Para cambiarlo, repite la orden; para quitarlo, «red servicio quitar %s».
%s%s
[Unit]
Description=%s: %s
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0
[Service]
Type=notify
TimeoutStartSec=300
User=%s
Group=%s
Environment=%s
ExecStart=%s
Restart=always
RestartSec=%d
# Una orden mal escrita no se arregla repitiéndola.
RestartPreventExitStatus=%d
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=%s
ProtectHome=true
PrivateTmp=true
%s
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
RestrictNamespaces=true
LockPersonality=true
IPAddressDeny=169.254.0.0/16 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 fc00::/7 fe80::/10
%sLimitNOFILE=200000
TasksMax=4096
# Si la IA falla o falta memoria, ninguna conversación acaba escrita en el disco.
LimitCORE=0
MemorySwapMax=0
OOMPolicy=continue
[Install]
WantedBy=multi-user.target
`, v.nombre, marcaOrden, paraCopiar(append(append([]string{"servicio", "poner"}, v.orden...), sinDatosNormales(datos, args)...)), app.Nombre, v.que, usuarioServicio, usuarioServicio, citar("HOME="+datos),
		strings.Join(orden, " "), v.espera, salidaUso, citar(datos), dispositivos, casa)
}

const marcaOrden = "# Orden: "

func sinDatosNormales(datos string, args []string) []string {
	if datos == datosDeServicio {
		return args
	}
	return append([]string{"--datos", datos}, args...)
}

// citar escribe un argumento como lo entiende systemd.
func citar(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`, "\n", `\n`).Replace(s) + `"`
}

var reSinComillas = regexp.MustCompile(`^[A-Za-z0-9_./:@+,=-]+$`)

// paraCopiar escribe una orden como hay que teclearla en una terminal.
func paraCopiar(args []string) string {
	var l []string
	for _, a := range args {
		if !reSinComillas.MatchString(a) {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		l = append(l, a)
	}
	return strings.Join(l, " ")
}

// --- Hablar con systemd ---

func systemctl(ctx context.Context, args ...string) (string, error) {
	b, err := exec.CommandContext(ctx, "systemctl", args...).CombinedOutput()
	s := strings.TrimSpace(string(b))
	if err != nil {
		return s, fmt.Errorf("systemctl %s: %w: %s", args[0], err, s)
	}
	return s, nil
}

// encender escribe el servicio y espera a que diga que funciona. Lo que falla enseguida también cuenta: mejor verlo ahora que dentro de una semana.
func encender(ctx context.Context, v unServicio, unidad []byte) error {
	if err := escribirBytes(v.fichero(), unidad); err != nil {
		return err
	}
	for _, o := range [][]string{{"daemon-reload"}, {"enable", v.unidad()}, {"restart", v.unidad()}} {
		if _, err := systemctl(ctx, o...); err != nil {
			return err
		}
	}
	dormir(ctx, 5*time.Second)
	if e := estadoDe(ctx, v); e.activo != "active" {
		return errors.New("se ha parado nada más empezar")
	}
	return nil
}

// retirar lo apaga y lo quita. Sus datos no se tocan.
func retirar(ctx context.Context, v unServicio) error {
	_, err := systemctl(ctx, "disable", "--now", v.unidad())
	if e := os.Remove(v.fichero()); !errors.Is(e, os.ErrNotExist) {
		err = errors.Join(err, e)
	}
	quitarCopiado(filepath.Join(carpetaAjustes, v.nombre), func(string) bool { return false })
	_, e := systemctl(ctx, "daemon-reload")
	_, _ = systemctl(ctx, "reset-failed", v.unidad()) // si había fallado, que no salga para siempre en la lista de averías del sistema
	return errors.Join(err, e)
}

type estadoServicio struct {
	activo, sub, dice, solo string // sub: auto-restart, si se ha parado y espera para volver a intentarlo; solo: enabled, si se enciende con el ordenador
	desde                   int64
	veces                   int // cuántas ha vuelto a empezar
}

func estadoDe(ctx context.Context, v unServicio) (e estadoServicio) {
	s, err := systemctl(ctx, "show", v.unidad(), "--timestamp=unix", "--property=ActiveState,SubState,StatusText,UnitFileState,ActiveEnterTimestamp,NRestarts")
	if err != nil {
		return e
	}
	for l := range strings.Lines(s) {
		n, x, _ := strings.Cut(strings.TrimSpace(l), "=")
		switch n {
		case "ActiveState":
			e.activo = x
		case "SubState":
			e.sub = x
		case "StatusText":
			e.dice = x
		case "UnitFileState":
			e.solo = x
		case "ActiveEnterTimestamp":
			e.desde, _ = strconv.ParseInt(strings.TrimPrefix(x, "@"), 10, 64)
		case "NRestarts":
			e.veces, _ = strconv.Atoi(x)
		}
	}
	return e
}

// porQue dice por qué se ha parado: con qué terminó su registro. Si acabó con un mensaje de los nuestros, solo ese.
func porQue(ctx context.Context, v unServicio, desde time.Time) string {
	o := []string{"--unit", v.unidad(), "--no-pager", "--output=cat", "--lines=40"}
	if !desde.IsZero() {
		o = append(o, "--since=@"+strconv.FormatInt(desde.Unix(), 10))
	}
	b, err := exec.CommandContext(ctx, "journalctl", o...).Output()
	l := strings.Split(strings.TrimSpace(string(b)), "\n")
	if err != nil || l[0] == "" {
		return "No puedo leer lo que ha dicho. Míralo con: sudo journalctl -u " + v.unidad()
	}
	nuestro := regexp.MustCompile(`^red ` + v.orden[0] + `: `)
	for i := len(l) - 1; i >= 0; i-- {
		if nuestro.MatchString(l[i]) {
			return "Ha dicho: " + nuestro.ReplaceAllString(strings.Join(l[i:], " "), "")
		}
	}
	return "Lo último que ha dicho:\n  " + strings.Join(l[max(0, len(l)-8):], "\n  ")
}

// avisaListo le dice al sistema que la orden ya funciona y qué hay que saber de ella. Se puede repetir: sale en «red servicio ver». Fuera de un servicio no hace nada.
func avisaListo(texto string) {
	d := os.Getenv("NOTIFY_SOCKET")
	if d == "" {
		return
	}
	c, err := net.Dial("unixgram", d)
	if err != nil {
		return
	}
	defer c.Close()
	fmt.Fprintf(c, "READY=1\nSTATUS=%s\n", strings.Join(strings.Fields(texto), " "))
}

// pizarra es lo que dice de sí mismo un servidor en «red servicio ver»: por dónde se entra y, detrás, lo que tiene que mirar quien lo lleva.
type pizarra struct {
	mu    sync.Mutex
	bien  string
	falta map[string]string
}

const ojo = " OJO: "

func (p *pizarra) di(bien string) { p.mu.Lock(); p.bien = bien; p.escribe() }

// aviso pone algo que mirar, o lo quita si el texto está vacío.
func (p *pizarra) aviso(asunto, texto string) {
	p.mu.Lock()
	if p.falta == nil {
		p.falta = map[string]string{}
	}
	if p.falta[asunto] = texto; texto == "" {
		delete(p.falta, asunto)
	}
	p.escribe()
}

// escribe suelta el cerrojo. Mientras no se sepa por dónde se entra, calla: el sistema no puede creer que el servidor ya funciona.
func (p *pizarra) escribe() {
	defer p.mu.Unlock()
	if p.bien == "" {
		return
	}
	t := p.bien
	for _, k := range slices.Sorted(maps.Keys(p.falta)) {
		t += ojo + p.falta[k]
	}
	avisaListo(t)
}

// --- Ver y quitar ---

func servicioVer(ctx context.Context, args []string) error {
	if len(args) > 0 {
		return malUso("sobra «%s»", args[0])
	}
	var mal []string
	hay := false
	for _, v := range servicios {
		b, err := os.ReadFile(v.fichero())
		if err != nil {
			continue
		}
		if hay {
			fmt.Println()
		}
		hay = true
		e := estadoDe(ctx, v)
		switch {
		case e.activo == "active":
			fmt.Printf("%s: en marcha desde el %s.", mayusculaInicial(v.que), fechaCorta(e.desde))
		case e.sub == "auto-restart" || e.activo == "activating":
			mal = append(mal, v.que)
			fmt.Printf("%s: NO ARRANCA. Lo intenta cada %d segundos; lleva %d veces.", mayusculaInicial(v.que), v.espera, e.veces)
		default:
			mal = append(mal, v.que)
			fmt.Printf("%s: NO ESTÁ EN MARCHA.", mayusculaInicial(v.que))
		}
		if e.solo == "enabled" {
			fmt.Println(" Vuelve con el ordenador.")
		} else {
			fmt.Println(" OJO: no volverá cuando se reinicie el ordenador.")
		}
		if e.activo != "active" {
			fmt.Println("  " + porQue(ctx, v, time.Time{}))
		} else if e.dice != "" {
			fmt.Println("  " + strings.ReplaceAll(e.dice, ojo, "\n "+ojo))
			if l := entradas(e.dice); len(l) > 0 && v.publico() {
				fmt.Println("  " + seEntra(ctx, l[0], 0))
			}
		}
		fmt.Printf("  Todo lo que dice:    sudo journalctl -u %s\n", v.unidad())
		if _, o, si := strings.Cut(string(b), marcaOrden); si {
			o, _, _ = strings.Cut(o, "\n")
			fmt.Printf("  Para cambiarlo:      sudo %s %s\n", miOrden(), o)
		}
		fmt.Printf("  Para quitarlo:       %s\n", ordenPara("", "servicio", "quitar", v.nombre))
	}
	if !hay {
		fmt.Printf("Aquí no hay ninguna orden puesta como servicio. Cómo se pone: %s\n", ordenPara("", "servicio", "--help"))
		return nil
	}
	if len(mal) > 0 {
		return fmt.Errorf("no funciona %s", strings.Join(mal, " ni "))
	}
	return nil
}

func servicioQuitar(ctx context.Context, args []string) error {
	v, sobran, err := servicioDe(args)
	if err != nil {
		return err
	}
	if len(sobran) > 0 {
		return malUso("sobra «%s»", sobran[0])
	}
	b, err := os.ReadFile(v.fichero())
	if err != nil {
		return fmt.Errorf("aquí no está puesto %s", v.que)
	}
	if os.Geteuid() != 0 {
		return errors.New("escríbelo con sudo delante")
	}
	if err := retirar(ctx, v); err != nil {
		return err
	}
	limpiarVersiones()
	datos := datosDeServicio
	if _, x, si := strings.Cut(string(b), "ReadWritePaths=\""); si {
		datos, _, _ = strings.Cut(x, "\"\n")
	}
	fmt.Printf("Quitado: ya no se enciende %s. Lo que guardaba sigue en %s, también la cartera si la hay. Si vas a borrar esa carpeta, apunta antes sus 12 palabras: %s\n", v.que, datos, ordenPara(datos, "cartera", "exportar"))
	return nil
}

var reEntrada = regexp.MustCompile(`https://[^\s,]+`)

// entradas son las direcciones que dice un servicio, sin carpetas detrás.
func entradas(dice string) (l []string) {
	for _, x := range reEntrada.FindAllString(dice, -1) {
		if c := strings.SplitN(x, "/", 4); len(c) > 2 {
			l = append(l, "https://"+strings.TrimRight(c[2], "."))
		}
	}
	return l
}

// porQueNoEntra lo dice en una frase: el error de la conexión viene en inglés y no lo entiende quien pone su primer servidor.
func porQueNoEntra(err error) string {
	switch {
	case errors.As(err, new(*net.DNSError)):
		return "no encuentro ese nombre"
	case strings.Contains(err.Error(), "tls: "):
		return "todavía no tiene certificado"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "el puerto 443 está cerrado"
	case errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH):
		return "desde este ordenador no se llega a esa dirección"
	case os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded):
		return "no contesta nadie"
	}
	return err.Error()
}

// seEntra prueba a entrar por una dirección pública, insistiendo hasta plazo, y lo cuenta.
func seEntra(ctx context.Context, u string, plazo time.Duration) string {
	h := enlace.NuevoHTTP(false)
	for fin := time.Now().Add(plazo); ; {
		c, basta := context.WithTimeout(ctx, 10*time.Second)
		q, err := http.NewRequestWithContext(c, http.MethodGet, u+"/v1/salud", nil)
		if err == nil {
			var r *http.Response
			if r, err = h.Do(q); err == nil {
				r.Body.Close()
				if basta(); r.StatusCode == http.StatusOK {
					return "Se entra por " + u + ": bien."
				}
				err = fmt.Errorf("contesta %d", r.StatusCode)
			}
		}
		basta()
		if time.Now().After(fin) || !dormir(ctx, 5*time.Second) {
			return fmt.Sprintf("Por %s no consigo entrar desde aquí: %s. Pruébalo desde el móvil, sin la wifi de esta red. Si tampoco, mira que los puertos 80 y 443 estén abiertos en el cortafuegos y en la página de quien te alquila el ordenador.", u, porQueNoEntra(err))
		}
	}
}
