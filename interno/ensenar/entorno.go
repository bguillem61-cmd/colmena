package ensenar

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/cerrojo"
	"colmena/interno/descarga"
	"colmena/interno/tipos"
	"colmena/mejora"
)

// Carpeta es donde se guarda todo lo de enseñar, dentro de la carpeta de datos, menos el modelo y el motor, que están con los de contestar.
func Carpeta(datos string) string { return filepath.Join(datos, "ensenar") }

// modeloGrande es el fichero del modelo que se enseña. Es el mismo con el que se contesta.
const modeloGrande = "qwen3.6-35b-a3b-q4_k_xl.gguf"

// pieza es un fichero que se baja, siempre con su tamaño y su sha256.
type pieza struct {
	Nombre  string   `json:"fichero"`
	Bytes   int64    `json:"bytes"`
	Sha256  string   `json:"sha256"`
	URL     string   `json:"url"`
	Fuentes []string `json:"-"`
}

// Python y quien instala sus paquetes, para no depender del Python del ordenador, que puede faltar o ser otro. Los dos se han bajado y probado
// el 30-12-2026, y los dos sitios dan los mismos bytes.
var (
	piezaPython = pieza{Nombre: "cpython-3.12.13+20260718-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", Bytes: 34199823, Sha256: "5854aa6ec71cad00334d5065633c210b2e7feb40956767a59a91791cadcf0b79", Fuentes: []string{
		"https://github.com/astral-sh/python-build-standalone/releases/download/20260718/cpython-3.12.13%2B20260718-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz",
		"https://releases.astral.sh/github/python-build-standalone/releases/download/20260718/cpython-3.12.13%2B20260718-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz"}}
	piezaUV = pieza{Nombre: "uv-0.11.32-x86_64-unknown-linux-musl.tar.gz", Bytes: 26493763, Sha256: "1fd052f196108d87e61fc3d98fe06b4ec758c9a1eb1466a6fd1a436fe45885f2", Fuentes: []string{
		"https://github.com/astral-sh/uv/releases/download/0.11.32/uv-x86_64-unknown-linux-musl.tar.gz",
		"https://releases.astral.sh/github/uv/releases/download/0.11.32/uv-x86_64-unknown-linux-musl.tar.gz"}}
)

// fichaPC es lo que dice mejora/enjambre/entorno_pc.json: qué motor y qué variables necesita el taller de PC. Se lee de ahí, para que no haya dos
// sitios donde cambiarlo.
type fichaPC struct {
	Motor struct {
		Version string    `json:"version"`
		Juegos  [][]pieza `json:"juegos"` // se prueban por orden: vale el primero que arranque y vea la tarjeta
	} `json:"motor"`
	Entorno  map[string]string `json:"entorno"`
	Paquetes struct {
		Listas []struct {
			Fichero string `json:"fichero"`
			Sha256  string `json:"sha256"`
		} `json:"listas"`
	} `json:"paquetes"`
	Hace struct {
		Controlador int     `json:"controlador_nvidia"`
		Disco       float64 `json:"disco_libre_gb"`
	} `json:"hace_falta"`
}

var ficha = sync.OnceValue(func() (f fichaPC) {
	b, err := mejora.Codigo.ReadFile("enjambre/entorno_pc.json")
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		panic(err) // va dentro del programa
	}
	for _, j := range f.Motor.Juegos {
		for i := range j {
			j[i].Nombre, j[i].Fuentes = path.Base(j[i].URL), []string{j[i].URL}
		}
	}
	return f
})

// paqueteDe Python, de la lista fija que hace herramientas/paquetes_python.py.
type paqueteDe struct {
	pieza
	Proyecto string `json:"nombre"`
	Version  string `json:"version"`
	Ligero   bool   `json:"ligero"`
	Pleno    bool   `json:"pleno"`
}

//go:embed paquetes.json
var paquetesJSON []byte

var todosLosPaquetes = sync.OnceValue(func() (l []paqueteDe) {
	if err := json.Unmarshal(paquetesJSON, &l); err != nil {
		panic(err) // va dentro del programa
	}
	for i := range l {
		l[i].Fuentes = []string{l[i].URL}
	}
	return l
})

// Los dos entornos de Python: el que aprende con la tarjeta y el que solo lleva una mesa o vuelve a poner notas.
const (
	pleno  = "pleno"
	ligero = "ligero"
)

func paquetesDe(cual string) (l []paqueteDe) {
	for _, p := range todosLosPaquetes() {
		if cual == pleno && p.Pleno || cual == ligero && p.Ligero {
			l = append(l, p)
		}
	}
	return l
}

// huellaEntorno cambia si cambia algo de lo que se instala: entonces se hace otro.
func huellaEntorno(cual string) string {
	h := sha256.New()
	fmt.Fprintln(h, piezaPython.Sha256)
	for _, p := range paquetesDe(cual) {
		fmt.Fprintln(h, p.Nombre, p.Sha256)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// reglasPython: de lo que trae Python sobran las ventanas, los manuales y sus propias pruebas.
var reglasPython = descarga.Reglas{Bytes: 1 << 30, Entradas: 20000, Quitar: 1, Amplias: true, Salvo: func(n string) bool {
	for _, x := range []string{"share", "include", "lib/tcl", "lib/tk", "lib/itcl", "lib/thread", "lib/python3.12/test", "lib/python3.12/idlelib", "lib/python3.12/turtledemo", "lib/python3.12/lib2to3", "bin/2to3", "bin/idle"} {
		if strings.HasPrefix(n, x) {
			return true
		}
	}
	return false
}}

var reglasCUDA = descarga.Reglas{Bytes: 4 << 30, Entradas: 2000, Quitar: 1}

// cuenta junta lo que llevan todas las bajadas, que van varias a la vez, para enseñar una sola.
type cuenta struct {
	mu     sync.Mutex
	total  int64
	hechos map[string]int64
	suma   int64
	ultimo time.Time
	avisa  func(hechos, total int64)
}

// sumar apunta lo que habrá que bajar.
func (c *cuenta) sumar(ps ...pieza) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range ps {
		if _, ya := c.hechos[p.Sha256]; !ya {
			c.hechos[p.Sha256] = 0
			c.total += p.Bytes
		}
	}
}

func (c *cuenta) de(p pieza) func(int64, int64) {
	return func(h, _ int64) {
		c.mu.Lock()
		c.suma += h - c.hechos[p.Sha256]
		c.hechos[p.Sha256] = h
		s, t, toca := c.suma, c.total, time.Since(c.ultimo) > 200*time.Millisecond || c.suma == c.total
		if toca {
			c.ultimo = time.Now()
		}
		c.mu.Unlock()
		if toca && c.avisa != nil {
			c.avisa(s, t)
		}
	}
}

// preparador deja en el disco lo que hace falta. Todo cuelga de la carpeta de datos.
type preparador struct {
	datos string
	c     *cuenta
	dice  func(fase, detalle string)
}

func nuevoPreparador(datos string, avisa func(hechos, total int64), dice func(fase, detalle string)) *preparador {
	if dice == nil {
		dice = func(string, string) {}
	}
	return &preparador{datos: datos, c: &cuenta{hechos: map[string]int64{}, avisa: avisa}, dice: dice}
}

func (p *preparador) bajado() string { return filepath.Join(Carpeta(p.datos), "bajado") }

func (p *preparador) bajar(ctx context.Context, x pieza) (string, error) {
	return descarga.Fichero(ctx, p.bajado(), x.Nombre, x.Sha256, x.Bytes, x.Fuentes, p.c.de(x))
}

// aLaVez hace varias cosas a la vez y, si una falla, corta las demás. Devuelve el primer fallo.
func aLaVez(ctx context.Context, cuantas int, fs ...func(context.Context) error) error {
	ctx, cortar := context.WithCancelCause(ctx)
	defer cortar(nil)
	turno := make(chan struct{}, cuantas)
	var g sync.WaitGroup
	for _, f := range fs {
		g.Go(func() {
			select {
			case turno <- struct{}{}:
				defer func() { <-turno }()
			case <-ctx.Done():
				return
			}
			if err := f(ctx); err != nil {
				cortar(err)
			}
		})
	}
	g.Wait()
	return context.Cause(ctx)
}

func ejecutablePython(entorno string) string { return filepath.Join(entorno, "bin", "python3.12") }

const ficheroListo = ".listo"

// python devuelve el Python de un entorno, y lo hace si falta. Es una copia entera de Python con sus paquetes dentro: no toca nada del
// ordenador y se quita borrando la carpeta.
func (p *preparador) python(ctx context.Context, cual string) (string, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return "", errors.New("esto todavía solo funciona en Linux con procesador Intel o AMD de 64 bits")
	}
	huella, ps := huellaEntorno(cual), paquetesDe(cual)
	destino := filepath.Join(Carpeta(p.datos), "python-"+cual+"-"+huella)
	listo := func() bool {
		b, err := os.ReadFile(filepath.Join(destino, ficheroListo))
		return err == nil && string(b) == huella
	}
	if listo() {
		return ejecutablePython(destino), nil
	}
	if err := os.MkdirAll(p.bajado(), 0o700); err != nil {
		return "", err
	}
	soltar, err := esperarTurno(ctx, filepath.Join(Carpeta(p.datos), cual+".cerrojo")) // una mesa y un equipo pueden querer lo mismo a la vez
	if err != nil {
		return "", err
	}
	defer soltar()
	if listo() {
		return ejecutablePython(destino), nil
	}
	p.c.sumar(piezaPython, piezaUV)
	fs := []func(context.Context) error{}
	bajar := func(x pieza) {
		fs = append(fs, func(ctx context.Context) error { _, err := p.bajar(ctx, x); return err })
	}
	bajar(piezaPython)
	bajar(piezaUV)
	// Primero los grandes: así no queda uno de 600 MB solo al final.
	for _, x := range slices.SortedFunc(slices.Values(ps), func(a, b paqueteDe) int { return cmp.Compare(b.Bytes, a.Bytes) }) {
		p.c.sumar(x.pieza)
		bajar(x.pieza)
	}
	if err := aLaVez(ctx, 6, fs...); err != nil {
		return "", err
	}
	p.dice("preparando", "Instalo los programas. Tarda unos minutos y solo pasa una vez.")
	if err := p.instalar(ctx, destino, ps); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(destino, ficheroListo), []byte(huella), 0o600); err != nil {
		return "", err
	}
	// Los paquetes ya están dentro. Se quitan también los entornos de versiones anteriores de este programa.
	for _, x := range ps {
		_ = os.Remove(filepath.Join(p.bajado(), x.Nombre))
	}
	viejos, _ := filepath.Glob(filepath.Join(Carpeta(p.datos), "python-"+cual+"-*"))
	for _, v := range viejos {
		if v != destino {
			_ = os.RemoveAll(v)
		}
	}
	return ejecutablePython(destino), nil
}

// instalar pone los paquetes, ya bajados y comprobados, en una copia nueva de Python. Sin red: el instalador no baja nada por su cuenta.
func (p *preparador) instalar(ctx context.Context, destino string, ps []paqueteDe) error {
	uv := filepath.Join(Carpeta(p.datos), "uv-0.11.32")
	if descarga.ComprobarMotor(ctx, uv) != nil {
		if err := descarga.ExtraerCon(ctx, uv, descarga.Reglas{Bytes: 200 << 20, Entradas: 20, Quitar: 1}, filepath.Join(p.bajado(), piezaUV.Nombre)); err != nil {
			return err
		}
	}
	nuevo, cache := destino+".nuevo", filepath.Join(Carpeta(p.datos), "instalando")
	defer os.RemoveAll(nuevo)
	defer os.RemoveAll(cache)
	if err := errors.Join(os.RemoveAll(nuevo), os.RemoveAll(cache), os.RemoveAll(destino)); err != nil {
		return err
	}
	if err := descarga.ExtraerCon(ctx, nuevo, reglasPython, filepath.Join(p.bajado(), piezaPython.Nombre)); err != nil {
		return err
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return err
	}
	// Dos veces: lo que solo se publica sin empaquetar se empaqueta aquí mismo, y para eso hace falta que ya estén los demás.
	for _, suelto := range []bool{false, true} {
		var l strings.Builder
		for _, x := range ps {
			if strings.HasSuffix(x.Nombre, ".whl") != suelto {
				fmt.Fprintf(&l, "%s==%s --hash=sha256:%s\n", x.Proyecto, x.Version, x.Sha256)
			}
		}
		if l.Len() == 0 {
			continue
		}
		lista := filepath.Join(cache, "lista.txt")
		if err := os.WriteFile(lista, []byte(l.String()), 0o600); err != nil {
			return err
		}
		a := []string{"pip", "install", "--offline", "--no-index", "--find-links", p.bajado(), "--no-deps", "--require-hashes", "--no-config",
			"--python", ejecutablePython(nuevo), "--break-system-packages", "--link-mode", "hardlink", "--compile-bytecode", "-r", lista}
		if suelto {
			a = append(a, "--no-build-isolation")
		}
		q := exec.CommandContext(ctx, filepath.Join(uv, "uv"), a...)
		q.Dir = cache
		q.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + cache, "TMPDIR=" + cache, "UV_CACHE_DIR=" + filepath.Join(cache, "uv"), "LANG=C.UTF-8"}
		if b, err := q.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("no se han podido instalar los programas de Python: %w. %s", err, cola(b, 600))
		}
	}
	return os.Rename(nuevo, destino)
}

func cola(b []byte, n int) string {
	b = bytes.TrimSpace(b)
	return strings.ToValidUTF8(string(b[max(0, len(b)-n):]), "")
}

// esperarTurno toma un cerrojo y, si lo tiene otro programa, espera.
func esperarTurno(ctx context.Context, ruta string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(ruta), 0o700); err != nil {
		return nil, err
	}
	for {
		soltar, ocupado, err := cerrojo.Tomar(ruta)
		if err == nil || !ocupado {
			return soltar, err
		}
		select {
		case <-time.After(300 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// carpetaCUDA es donde se abre cada juego del motor. Lleva su sha256: si cambia, es otra.
func carpetaCUDA(datos string, i int) string {
	f := ficha().Motor
	return filepath.Join(descarga.CarpetaMotor(datos), "llama-"+f.Version+"-cuda-"+f.Juegos[i][0].Sha256[:8])
}

// motor deja listo el motor para tarjetas de NVIDIA y mira que vea la de este ordenador.
func (p *preparador) motor(ctx context.Context) (string, error) {
	var ultimo error
	for i, piezas := range ficha().Motor.Juegos {
		destino := carpetaCUDA(p.datos, i)
		if descarga.ComprobarMotor(ctx, destino) != nil {
			p.c.sumar(piezas...)
			var archivos []string
			for _, x := range piezas {
				a, err := p.bajar(ctx, x)
				if err != nil {
					return "", err
				}
				archivos = append(archivos, a)
			}
			if err := descarga.ExtraerCon(ctx, destino, reglasCUDA, archivos...); err != nil {
				return "", err
			}
			for _, a := range archivos {
				_ = os.Remove(a)
			}
		}
		if ultimo = veLaTarjeta(ctx, destino); ultimo == nil {
			// Los de versiones anteriores del programa ya no hacen falta.
			viejos, _ := filepath.Glob(filepath.Join(descarga.CarpetaMotor(p.datos), "llama-*-cuda-*"))
			for _, v := range viejos {
				if v != destino {
					_ = os.RemoveAll(v)
				}
			}
			return destino, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", &Averia{Texto: "El motor no ve tu tarjeta de NVIDIA. Reinicia el ordenador y, si sigue igual, actualiza su controlador.", Causa: ultimo, Fija: true}
}

func veLaTarjeta(ctx context.Context, carpeta string) error {
	c, fin := context.WithTimeout(ctx, time.Minute)
	defer fin()
	q := exec.CommandContext(c, filepath.Join(carpeta, "llama-server"), "--list-devices")
	q.Dir = carpeta
	q.Env = append(entornoLimpio(nil), "LD_LIBRARY_PATH="+carpeta)
	b, err := q.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, cola(b, 300))
	}
	if !bytes.Contains(b, []byte("CUDA0")) {
		return fmt.Errorf("no sale ninguna tarjeta: %s", cola(b, 300))
	}
	return nil
}

// Preparado es dónde está cada cosa que se le dice al proceso que enseña.
type Preparado struct {
	Python string // el ejecutable
	Codigo string // desde dónde se lanza
	Motor  string // carpeta de llama-server para tarjetas de NVIDIA
	Modelo string // el fichero del modelo
}

// Todo baja y deja listo lo que hace falta para enseñar ese modelo. Si se corta, la próxima vez sigue por donde iba.
func (p *preparador) todo(ctx context.Context, man tipos.Manifiesto) (r Preparado, err error) {
	if r.Codigo, err = ponerCodigo(p.datos); err != nil {
		return r, err
	}
	x := man.Modelo
	modelo := pieza{Nombre: x.Archivo, Bytes: x.Bytes, Sha256: x.Sha256}
	p.c.sumar(modelo) // antes de empezar, para que el total no crezca a mitad
	// Desde la segunda vez casi todo está ya aquí, y lo que tarda es repasar entero el modelo: que no parezca que se baja otra vez.
	if f, err := os.Stat(filepath.Join(descarga.CarpetaModelos(p.datos), x.Archivo)); err == nil && f.Size() == x.Bytes {
		p.dice(Comprobando, "")
		p.c.de(modelo)(x.Bytes, x.Bytes) // si falta algo más, que solo se cuente eso
	} else {
		p.dice(Bajando, "")
	}
	err = aLaVez(ctx, 3,
		func(ctx context.Context) (err error) { r.Python, err = p.python(ctx, pleno); return err },
		func(ctx context.Context) (err error) { r.Motor, err = p.motor(ctx); return err },
		func(ctx context.Context) (err error) {
			r.Modelo, err = descarga.Modelo(ctx, p.datos, man, p.c.de(modelo))
			return err
		})
	if err == nil {
		r.Modelo = aparte(p.datos, r.Modelo)
	}
	return r, err
}

func carpetaModelo(datos string) string { return filepath.Join(Carpeta(datos), "modelo") }

// aparte da al modelo otro nombre en una carpeta para él solo, sin copiarlo: quien lo abre mira también qué más hay al lado, y en la de los modelos
// puede haber otros. Si no se puede, vale el de siempre.
func aparte(datos, modelo string) string {
	otro := filepath.Join(carpetaModelo(datos), filepath.Base(modelo))
	a, e1 := os.Stat(modelo)
	b, e2 := os.Stat(otro)
	if e1 == nil && e2 == nil && os.SameFile(a, b) {
		return otro
	}
	if os.RemoveAll(carpetaModelo(datos)) != nil || os.MkdirAll(carpetaModelo(datos), 0o700) != nil || os.Link(modelo, otro) != nil {
		return modelo
	}
	return otro
}

// Ligero deja listo, si falta, un Python con lo justo para llevar una mesa y volver a poner las notas de un registro, sin tarjeta: numpy,
// tokenizers y Reasoning Gym. python es el ejecutable y codigo, la carpeta desde la que se lanza: «python -m enjambre.cadena …».
// La primera vez baja unos 120 MB.
func Ligero(ctx context.Context, datos string) (python, codigo string, err error) {
	return ligeroCon(ctx, datos, nil, nil)
}

func ligeroCon(ctx context.Context, datos string, avisa func(hechos, total int64), dice func(fase, detalle string)) (python, codigo string, err error) {
	if codigo, err = ponerCodigo(datos); err != nil {
		return "", "", err
	}
	python, err = nuevoPreparador(datos, avisa, dice).python(ctx, ligero)
	return python, codigo, err
}

// usosLigeros son las cosas que se lanzan con el Python ligero. Con --help no hacen nada, pero abren todo su código.
var usosLigeros = [][]string{{"enjambre.mesa", "seguir"}, {"enjambre.cadena", "comprobar"}, {"abierto.decidir_grande"}, {"enjambre.encontrar"}, {"enjambre.ejercicios"}, {"enjambre.cuaderno_comun"}, {"aspirantes", "preparar"}}

// Probar baja el Python ligero y mira que todo lo que se lanza con él arranque en este ordenador, sin tarjeta y sin red. ficha es la del modelo grande: con ella
// se prepara una carrera de verdad, con pocos ejercicios, y tiene que ser de las que paga la red.
func Probar(ctx context.Context, datos string, ficha []byte, avisa func(hechos, total int64)) error {
	python, codigo, err := ligeroCon(ctx, datos, avisa, nil)
	if err != nil {
		return err
	}
	e := entornoLimpio([]string{"PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "PYTHONUTF8=1"})
	for _, u := range usosLigeros {
		if s, err := correrUna(ctx, python, codigo, append([]string{"-s", "-m", u[0]}, append(u[1:len(u):len(u)], "--help")...), e); err != nil {
			return fmt.Errorf("no arranca %s: %w. %s", strings.Join(u, " "), err, cola([]byte(s), 600))
		}
	}
	// El corrector de los ejercicios es quien más paquetes abre. Y numpy y tokenizers llevan partes compiladas: hay que ver que valen aquí.
	s, err := correrUna(ctx, python, codigo, []string{"-s", "-c", "import numpy, tokenizers, banco.gimnasio, premios.reparto, sys; print('BIEN', sys.prefix)"}, e)
	if err != nil || !strings.HasPrefix(s, "BIEN "+Carpeta(datos)) {
		return fmt.Errorf("el Python del programa no funciona aquí: %w. %s", err, cola([]byte(s), 600))
	}
	d, err := os.MkdirTemp("", "carrera-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	receta, err := RecetaDeSerie()
	if err != nil {
		return err
	}
	c := ConfigMesa{Datos: d, Firmante: nadie{}, Dice: func(string) {}, Serie: &DeSerie{Fichas: [][]byte{ficha}, Receta: receta, Exige: true, Ejercicios: 900,
		Azar: func(context.Context) (uint64, []byte, error) { return 1, make([]byte, 32), nil }}}
	if err := c.abrir(ctx, python, codigo, filepath.Join(CarpetaMesas(d), carpetaPropia)); err != nil {
		return fmt.Errorf("aquí no se puede abrir una carrera: %w", err)
	}
	return nil
}

// nadie es quien abre una carrera de prueba: no firma.
type nadie struct{}

func (nadie) Cuenta() string                     { return "0x" + strings.Repeat("0", 40) }
func (nadie) FirmarTexto(string) (string, error) { return "", errors.New("de prueba") }

// Borrar quita todo lo que se ha bajado para enseñar. El modelo grande también se usa para contestar: solo se quita si conModelo.
func Borrar(datos string, conModelo bool) (int64, error) {
	soltar, ocupado, err := cerrojo.Tomar(filepath.Join(Carpeta(datos), ficheroCerrojo))
	if ocupado {
		return 0, errors.New("ahora mismo se está enseñando: para primero")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	antes := SeBorra(datos, true)
	var fallos []error
	l, _ := os.ReadDir(Carpeta(datos))
	for _, x := range l {
		if x.Name() != ficheroCerrojo { // el cerrojo, al final y ya suelto: Windows no deja borrar un fichero abierto
			fallos = append(fallos, os.RemoveAll(filepath.Join(Carpeta(datos), x.Name())))
		}
	}
	if soltar != nil {
		soltar()
	}
	fallos = append(fallos, os.RemoveAll(Carpeta(datos)))
	for i := range ficha().Motor.Juegos {
		fallos = append(fallos, os.RemoveAll(carpetaCUDA(datos, i)))
	}
	if conModelo {
		fallos = append(fallos, descarga.Quitar(datos, modeloGrande))
		aMedias, _ := filepath.Glob(filepath.Join(descarga.CarpetaModelos(datos), modeloGrande+".*.parcial"))
		for _, f := range aMedias {
			fallos = append(fallos, os.Remove(f))
		}
	}
	return antes - SeBorra(datos, true), errors.Join(fallos...)
}
