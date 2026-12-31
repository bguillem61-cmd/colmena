package descarga

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// VersionMotor es la compilación oficial de llama.cpp que usa la red.
const VersionMotor = "b13368"

// Archivo oficial del motor para un sistema. Los sha256 se comprobaron bajando cada archivo.
type Archivo struct {
	SO, Arq  string // como runtime.GOOS y runtime.GOARCH
	Variante string // "" = procesador (y gráfica de Apple); "vulkan" = además, tarjetas gráficas
	Nombre   string
	Bytes    int64
	Sha256   string
}

const publicaciones = "https://github.com/ggml-org/llama.cpp/releases/download/" + VersionMotor + "/"

// Fuentes de un archivo del motor.
func (a Archivo) Fuentes() []string { return []string{publicaciones + a.Nombre} }

// Motores es la lista cerrada de archivos admitidos.
var Motores = []Archivo{
	{"linux", "amd64", "", "llama-b13368-bin-ubuntu-x64.tar.gz", 24501903, "20bc773e5520fd593df1cd7f51d9845f4b7e565296fbda940db739727358ba83"},
	{"linux", "arm64", "", "llama-b13368-bin-ubuntu-arm64.tar.gz", 19904357, "d8d87879ea308f4f3e6bfcd2ed2b913e39da20d1da890958607be6aa51494580"},
	{"darwin", "arm64", "", "llama-b13368-bin-macos-arm64.tar.gz", 17629551, "615d610946ca893197d29d6fe4fced29db4a65aafc06c6883617902cdf8b066c"},
	{"windows", "amd64", "", "llama-b13368-bin-win-cpu-x64.zip", 27446602, "6ddc1b22f4d41c191097cb1474e6ccc64d76f006c2b178cb04c61e64cddc103f"},
	{"linux", "amd64", "vulkan", "llama-b13368-bin-ubuntu-vulkan-x64.tar.gz", 29003767, "cf3808175fe69d93f2b5283a9585638603cb61a7b4e6bb7e03fc2f8994ebddd5"},
	{"windows", "amd64", "vulkan", "llama-b13368-bin-win-vulkan-x64.zip", 30696248, "77549767d85ad0fa04d8c5823394baad7b24ee032e2f444b065c65d51e125a07"},
}

// MotorPara busca el archivo de un sistema.
func MotorPara(so, arq, variante string) (Archivo, error) {
	for _, a := range Motores {
		if a.SO == so && a.Arq == arq && a.Variante == variante {
			return a, nil
		}
	}
	switch {
	case so == "darwin" && arq == "amd64":
		return Archivo{}, errors.New("los Mac con procesador Intel no pueden ayudar todavía: usa la página web")
	case so == "windows" && arq == "arm64":
		return Archivo{}, errors.New("los Windows con procesador ARM no pueden ayudar todavía: usa la página web")
	}
	return Archivo{}, fmt.Errorf("no hay motor de IA para este sistema (%s %s %s)", so, arq, variante)
}

// Motor deja listo el motor oficial de este sistema dentro de la carpeta de datos y devuelve su
// carpeta. Si ya está, comprueba que no falte ni haya cambiado ningún fichero.
func Motor(ctx context.Context, datos string, avance func(hechos, total int64)) (string, error) {
	return MotorVariante(ctx, datos, "", avance)
}

// MotorVariante es Motor con la versión para tarjetas gráficas ("vulkan").
func MotorVariante(ctx context.Context, datos, variante string, avance func(hechos, total int64)) (string, error) {
	a, err := MotorPara(runtime.GOOS, runtime.GOARCH, variante)
	if err != nil {
		return "", err
	}
	destino := filepath.Join(CarpetaMotor(datos), "llama-"+VersionMotor)
	if variante != "" {
		destino += "-" + variante
	}
	if ComprobarMotor(ctx, destino) == nil {
		return destino, nil
	}
	bajado, err := Fichero(ctx, CarpetaMotor(datos), a.Nombre, a.Sha256, a.Bytes, a.Fuentes(), avance)
	if err != nil {
		return "", err
	}
	if err := Extraer(ctx, bajado, destino); err != nil {
		return "", err
	}
	_ = os.Remove(bajado)
	return destino, nil
}

const listaContenido = ".contenido.json" // sha256 de cada fichero extraído

// ComprobarMotor verifica que una carpeta extraída sigue completa y sin cambios.
func ComprobarMotor(ctx context.Context, carpeta string) error {
	b, err := os.ReadFile(filepath.Join(carpeta, listaContenido))
	if err != nil {
		return err
	}
	var l map[string]string
	if err := json.Unmarshal(b, &l); err != nil || len(l) == 0 {
		return errors.New("lista de contenido dañada")
	}
	for n, s := range l {
		if !filepath.IsLocal(filepath.FromSlash(n)) {
			return errors.New("lista de contenido dañada")
		}
		if err := Comprobar(ctx, filepath.Join(carpeta, filepath.FromSlash(n)), s, 0); err != nil {
			return fmt.Errorf("el motor de IA está incompleto (puede que el antivirus haya apartado algo): %w", err)
		}
	}
	return nil
}

// Reglas dicen qué se admite dentro de un archivo y qué se deja sin sacar.
type Reglas struct {
	Bytes    int64             // lo más que puede ocupar abierto
	Entradas int               // y cuántas cosas puede llevar
	Quitar   int               // carpetas del principio que no se crean: con 1, «python/bin/x» sale en «bin/x»
	Amplias  bool              // admite nombres que empiezan por punto y enlaces a otra carpeta de dentro, como los que trae Python
	Salvo    func(string) bool // lo que no hace falta. nil = todo hace falta
}

// ReglasMotor son las del motor de IA que llevan los paquetes.
var ReglasMotor = Reglas{Bytes: 1 << 30, Entradas: 2000}

// Extraer abre un .tar.gz o .zip en una carpeta nueva. Todo o nada: la carpeta aparece de una vez
// cuando está completa. Rechaza rutas que salgan de ella, enlaces hacia fuera y ficheros especiales.
func Extraer(ctx context.Context, archivo, destino string) error {
	return ExtraerCon(ctx, destino, ReglasMotor, archivo)
}

// ExtraerCon es Extraer con otras reglas y, si hace falta, con varios archivos que van a la misma carpeta.
func ExtraerCon(ctx context.Context, destino string, reglas Reglas, archivos ...string) (err error) {
	if err := os.MkdirAll(filepath.Dir(destino), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(destino), ".extrayendo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	raiz, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer raiz.Close()
	x := &extractor{ctx: ctx, raiz: raiz, r: reglas, sumas: map[string]string{}, enlaces: map[string]string{}}
	for _, archivo := range archivos {
		if strings.HasSuffix(strings.ToLower(archivo), ".zip") {
			err = x.zip(archivo)
		} else {
			err = x.tar(archivo)
		}
		if err != nil {
			return fmt.Errorf("no se ha podido abrir %s: %w", filepath.Base(archivo), err)
		}
	}
	if err := x.crearEnlaces(); err != nil {
		return err
	}
	if len(x.sumas) == 0 {
		return errors.New("el archivo está vacío")
	}
	b, err := json.MarshalIndent(x.sumas, "", " ")
	if err != nil {
		return err
	}
	if err := raiz.WriteFile(listaContenido, b, 0o644); err != nil {
		return err
	}
	raiz.Close()
	viejo := ""
	if _, err := os.Lstat(destino); err == nil {
		viejo = tmp + "-viejo"
		if err := mover(destino, viejo); err != nil {
			return fmt.Errorf("no se ha podido cambiar el motor anterior (¿está en marcha?): %w", err)
		}
	}
	if err := mover(tmp, destino); err != nil {
		if viejo != "" {
			_ = mover(viejo, destino)
		}
		return err
	}
	if viejo != "" {
		_ = os.RemoveAll(viejo)
	}
	return nil
}

type extractor struct {
	ctx     context.Context
	raiz    *os.Root
	r       Reglas
	n       int
	total   int64
	sumas   map[string]string // fichero -> sha256
	enlaces map[string]string // enlace -> destino (en la misma carpeta)
}

// ruta limpia y comprueba un nombre del archivo. "" = no hay nada que crear.
func (x *extractor) ruta(n string) (string, error) {
	if x.n++; x.n > x.r.Entradas {
		return "", errors.New("demasiados ficheros")
	}
	if n == "" || strings.ContainsAny(n, "\\:\x00") || strings.HasPrefix(n, "/") {
		return "", fmt.Errorf("ruta no permitida: %q", n)
	}
	for _, p := range strings.Split(strings.TrimSuffix(n, "/"), "/") {
		if p != "." && p != "" && !NombreValido(p) && !(x.r.Amplias && NombreValido(strings.TrimLeft(p, "."))) { // tampoco ".." ni nombres ocultos
			return "", fmt.Errorf("ruta no permitida: %q", n)
		}
	}
	n = path.Clean(n)
	if !filepath.IsLocal(filepath.FromSlash(n)) {
		return "", fmt.Errorf("ruta no permitida: %q", n)
	}
	for range x.r.Quitar {
		_, n, _ = strings.Cut(n, "/")
	}
	if n == "" || x.r.Salvo != nil && x.r.Salvo(n) {
		return "", nil
	}
	// La carpeta envolvente "llama-b13368/" se quita.
	if p := "llama-" + VersionMotor; n == p {
		return "", nil
	} else if r, ok := strings.CutPrefix(n, p+"/"); ok {
		n = r
	}
	if n == "." {
		return "", nil
	}
	return n, nil
}

func (x *extractor) fichero(n string, r io.Reader, ejecutable bool) error {
	if d := path.Dir(n); d != "." {
		if err := x.raiz.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	permisos := fs.FileMode(0o644)
	if ejecutable {
		permisos = 0o755
	}
	f, err := x.raiz.OpenFile(n, os.O_CREATE|os.O_EXCL|os.O_WRONLY, permisos)
	if err != nil {
		return err
	}
	h := sha256.New()
	c, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(lectorCtx{x.ctx, r}, x.r.Bytes-x.total+1))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if x.total += c; x.total > x.r.Bytes {
		return errors.New("ocupa demasiado al abrirlo")
	}
	x.sumas[n] = hex.EncodeToString(h.Sum(nil))
	return nil
}

func (x *extractor) enlace(n, destino string) error {
	// Solo enlaces a un fichero de la misma carpeta, como libggml.so -> libggml.so.1. Con las reglas amplias, también a otra carpeta del archivo.
	local := x.r.Amplias && filepath.IsLocal(filepath.FromSlash(path.Join(path.Dir(n), destino))) && !strings.HasPrefix(destino, "/")
	if destino == "" || strings.ContainsAny(destino, "\\:\x00") || path.Join(path.Dir(n), destino) == n ||
		!local && (destino != path.Base(destino) || destino == "." || destino == "..") {
		return fmt.Errorf("enlace no permitido: %q -> %q", n, destino)
	}
	if _, ya := x.enlaces[n]; ya {
		return fmt.Errorf("nombre repetido: %q", n)
	}
	x.enlaces[n] = destino
	return nil
}

// crearEnlaces los crea al final, cuando ya no se escribe nada: ningún fichero puede pasar por ellos.
func (x *extractor) crearEnlaces() error {
	var l []string
	for n := range x.enlaces {
		l = append(l, n)
	}
	sort.Strings(l)
	for _, n := range l {
		// Hay que acabar en un fichero real de este archivo.
		d, pasos := n, 0
		for x.enlaces[d] != "" && pasos <= len(l) {
			d, pasos = path.Join(path.Dir(d), x.enlaces[d]), pasos+1
		}
		if x.sumas[d] == "" {
			return fmt.Errorf("enlace roto: %q", n)
		}
		if p := path.Dir(n); p != "." {
			if err := x.raiz.MkdirAll(p, 0o755); err != nil {
				return err
			}
		}
		if err := x.raiz.Symlink(x.enlaces[n], filepath.FromSlash(n)); err != nil {
			return err
		}
	}
	return nil
}

func (x *extractor) tar(archivo string) error {
	f, err := os.Open(archivo)
	if err != nil {
		return err
	}
	defer f.Close()
	g, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer g.Close()
	t := tar.NewReader(g)
	for {
		c, err := t.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if c.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		n, err := x.ruta(c.Name)
		if err != nil {
			return err
		}
		if n == "" {
			continue
		}
		switch c.Typeflag {
		case tar.TypeReg:
			err = x.fichero(n, t, c.Mode&0o111 != 0)
		case tar.TypeDir:
			err = x.raiz.MkdirAll(filepath.FromSlash(n), 0o755)
		case tar.TypeSymlink:
			err = x.enlace(n, c.Linkname)
		default:
			err = fmt.Errorf("tipo de fichero no permitido: %q", c.Name)
		}
		if err != nil {
			return err
		}
	}
}

func (x *extractor) zip(archivo string) error {
	z, err := zip.OpenReader(archivo)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, c := range z.File {
		n, err := x.ruta(c.Name)
		if err != nil {
			return err
		}
		if n == "" {
			continue
		}
		switch m := c.Mode(); {
		case m.IsDir():
			err = x.raiz.MkdirAll(filepath.FromSlash(n), 0o755)
		case m.IsRegular():
			err = func() error {
				r, err := c.Open()
				if err != nil {
					return err
				}
				defer r.Close()
				return x.fichero(n, r, true)
			}()
		default:
			err = fmt.Errorf("tipo de fichero no permitido: %q", c.Name)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
