// Orden paquete: ayudante de construir.sh. Hace lo que conviene que salga igual en cualquier
// ordenador: bajar el motor oficial y quedarse solo con lo necesario, comprimir sin fechas ni dueños,
// juntar licencias, dibujar iconos y escribir los resúmenes de lo publicado.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"colmena/interno/app"
	"colmena/interno/descarga"
	"colmena/interno/versiones"
)

func main() {
	if err := correr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "paquete:", err)
		os.Exit(1)
	}
}

func correr(args []string) error {
	if len(args) == 0 {
		return errors.New("falta la orden: motor, dependencias, comprimir, iconos, licencias o publicar")
	}
	o, args := args[0], args[1:]
	switch o {
	case "motor":
		return motor(args)
	case "dependencias":
		return dependencias(args)
	case "comprimir":
		return comprimir(args)
	case "iconos":
		return iconos(args)
	case "licencias":
		return licencias(args)
	case "publicar":
		return publicar(args)
	}
	return fmt.Errorf("no conozco la orden %q", o)
}

// --- Motor ---

// piezasMotor: por dónde se empieza a buscar lo que hace falta del archivo oficial. Lo demás sobra.
var piezasMotor = map[string]struct {
	raices []string // lo que se abre directamente
	cargas []string // lo que el motor carga en marcha según el procesador
}{
	"linux":   {[]string{"llama-server"}, []string{"libggml-cpu-*.so"}},
	"windows": {[]string{"llama-server.exe"}, []string{"ggml-cpu-*.dll"}},
	"darwin":  {[]string{"llama-server"}, nil},
}

// motor baja el archivo oficial (con su sha256 fijado en interno/descarga) y deja en destino solo lo
// que usa llama-server, sin enlaces: cada pieza con el nombre por el que se la busca.
func motor(args []string) error {
	fs := flag.NewFlagSet("motor", flag.ContinueOnError)
	so := fs.String("so", "", "linux, windows o darwin")
	arq := fs.String("arq", "", "amd64 o arm64")
	cache := fs.String("cache", "", "carpeta donde guardar lo bajado")
	destino := fs.String("destino", "", "carpeta nueva para el motor")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *cache == "" || *destino == "" {
		return errors.New("faltan -cache y -destino")
	}
	a, err := descarga.MotorPara(*so, *arq, "")
	if err != nil {
		return err
	}
	ctx := context.Background()
	ruta, err := descarga.Fichero(ctx, *cache, a.Nombre, a.Sha256, a.Bytes, a.Fuentes(), nil)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(*cache, "abierto-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	todo := filepath.Join(tmp, "m")
	if err := descarga.Extraer(ctx, ruta, todo); err != nil {
		return err
	}
	p := piezasMotor[*so]
	lista := slices.Clone(p.raices)
	for _, g := range p.cargas {
		x, err := filepath.Glob(filepath.Join(todo, g))
		if err != nil || len(x) == 0 {
			return fmt.Errorf("el archivo oficial no trae %s", g)
		}
		for _, f := range x {
			lista = append(lista, filepath.Base(f))
		}
	}
	if err := os.MkdirAll(*destino, 0o755); err != nil {
		return err
	}
	vistos := map[string]bool{}
	for len(lista) > 0 {
		n := lista[0]
		lista = lista[1:]
		if vistos[n] {
			continue
		}
		vistos[n] = true
		b, err := os.ReadFile(filepath.Join(todo, n)) // sigue los enlaces: queda un fichero normal
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(*destino, n), b, 0o755); err != nil {
			return err
		}
		im, err := importa(b)
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		for _, d := range im {
			d = path.Base(d)
			if _, err := os.Stat(filepath.Join(todo, d)); err == nil {
				lista = append(lista, d)
			}
		}
	}
	lic, err := filepath.Glob(filepath.Join(todo, "LICENSE*"))
	if err != nil {
		return err
	}
	hayMIT := false
	for _, f := range lic {
		hayMIT = hayMIT || filepath.Base(f) == "LICENSE"
		if err := copiar(f, filepath.Join(*destino, filepath.Base(f)+".txt"), 0o644); err != nil {
			return err
		}
	}
	if !hayMIT { // el archivo de Windows no la trae
		if err := os.WriteFile(filepath.Join(*destino, "LICENSE.txt"), []byte(licenciaLlama), 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("motor %s para %s-%s: %d piezas\n", descarga.VersionMotor, *so, *arq, len(vistos))
	return nil
}

func copiar(de, a string, permisos fs.FileMode) error {
	b, err := os.ReadFile(de)
	if err != nil {
		return err
	}
	return os.WriteFile(a, b, permisos)
}

// importa dice qué bibliotecas necesita un programa, sea de Linux, de Windows o de macOS.
func importa(b []byte) ([]string, error) {
	r := bytes.NewReader(b)
	switch {
	case bytes.HasPrefix(b, []byte("\x7fELF")):
		f, err := elf.NewFile(r)
		if err != nil {
			return nil, err
		}
		return f.ImportedLibraries()
	case bytes.HasPrefix(b, []byte("MZ")):
		f, err := pe.NewFile(r)
		if err != nil {
			return nil, err
		}
		s, err := f.ImportedSymbols() // "función:biblioteca"
		if err != nil {
			return nil, err
		}
		v := map[string]bool{}
		var l []string
		for _, x := range s {
			if _, d, ok := strings.Cut(x, ":"); ok && !v[strings.ToLower(d)] {
				v[strings.ToLower(d)] = true
				l = append(l, d)
			}
		}
		return l, nil
	}
	f, err := macho.NewFile(r)
	if err != nil {
		return nil, fmt.Errorf("no es un programa conocido: %w", err)
	}
	return f.ImportedLibraries()
}

// --- Dependencias ---

// Bibliotecas que pone el sistema. En Linux son las que pide el .deb.
var delSistema = map[string]*regexp.Regexp{
	"linux":   regexp.MustCompile(`^(ld-linux.*|libc|libm|libstdc\+\+|libgcc_s|libgomp|libssl|libcrypto|libpthread|libdl|librt)\.so(\.\d+)?$`),
	"windows": regexp.MustCompile(`(?i)^(kernel32|advapi32|ws2_32|shell32|user32|ole32|crypt32|bcrypt|psapi|dbghelp|winhttp|iphlpapi|ntdll|setupapi|powrprof|api-ms-win-[a-z0-9-]+|ucrtbase)\.dll$`),
	"darwin":  regexp.MustCompile(`^(/usr/lib/|/System/Library/)`),
}

// dependencias comprueba que en un paquete no falta ninguna biblioteca. Los ordenadores de prueba de
// GitHub ya traen de todo, así que sin esto un paquete incompleto pasaría las pruebas.
func dependencias(args []string) error {
	fs := flag.NewFlagSet("dependencias", flag.ContinueOnError)
	so := fs.String("so", "", "linux, windows o darwin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir := fs.Arg(0)
	re := delSistema[*so]
	if re == nil || dir == "" {
		return errors.New("uso: dependencias -so linux|windows|darwin CARPETA")
	}
	hay := map[string]bool{}
	var progs []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		hay[strings.ToLower(d.Name())] = true
		progs = append(progs, p)
		return nil
	})
	if err != nil {
		return err
	}
	falta := map[string][]string{}
	n := 0
	for _, p := range progs {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !esPrograma(b) {
			continue
		}
		n++
		l, err := importa(b)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		for _, d := range l {
			if !re.MatchString(d) && !hay[strings.ToLower(path.Base(d))] {
				falta[d] = append(falta[d], filepath.Base(p))
			}
		}
	}
	if n == 0 {
		return fmt.Errorf("en %s no hay ningún programa", dir)
	}
	if len(falta) > 0 {
		var l []string
		for d, q := range falta {
			l = append(l, fmt.Sprintf("  %s (la piden %s)", d, strings.Join(q, ", ")))
		}
		sort.Strings(l)
		return fmt.Errorf("faltan bibliotecas en el paquete:\n%s", strings.Join(l, "\n"))
	}
	fmt.Printf("dependencias bien: %d programas, no falta nada\n", n)
	return nil
}

func esPrograma(b []byte) bool {
	return bytes.HasPrefix(b, []byte("\x7fELF")) || bytes.HasPrefix(b, []byte("MZ")) || bytes.HasPrefix(b, []byte{0xCF, 0xFA, 0xED, 0xFE})
}

// --- Comprimir ---

func fechaFija() time.Time {
	n, err := strconv.ParseInt(os.Getenv("SOURCE_DATE_EPOCH"), 10, 64)
	if err != nil {
		n = 1767225600 // 2026-01-01
	}
	return time.Unix(n, 0).UTC()
}

// comprimir guarda una carpeta en .tar.gz o .zip: mismos ficheros, mismos bytes.
func comprimir(args []string) error {
	if len(args) != 2 {
		return errors.New("uso: comprimir CARPETA SALIDA.tar.gz|SALIDA.zip")
	}
	dir, salida := filepath.Clean(args[0]), args[1]
	var fich []string
	err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		fich = append(fich, p)
		return err
	})
	if err != nil {
		return err
	}
	sort.Strings(fich)
	f, err := os.Create(salida)
	if err != nil {
		return err
	}
	defer f.Close()
	padre := filepath.Dir(dir)
	t := fechaFija()
	if strings.HasSuffix(salida, ".zip") {
		z := zip.NewWriter(f)
		for _, p := range fich {
			i, err := os.Lstat(p)
			if err != nil {
				return err
			}
			r, _ := filepath.Rel(padre, p)
			h := &zip.FileHeader{Name: filepath.ToSlash(r), Method: zip.Deflate, Modified: t}
			h.SetMode(permisos(i))
			if i.IsDir() {
				h.Name += "/"
				h.Method = zip.Store
			} else if !i.Mode().IsRegular() {
				return fmt.Errorf("%s no es un fichero normal", p)
			}
			w, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			if !i.IsDir() {
				if err := volcar(w, p); err != nil {
					return err
				}
			}
		}
		if err := z.Close(); err != nil {
			return err
		}
		return f.Close()
	}
	g, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	w := tar.NewWriter(g)
	for _, p := range fich {
		i, err := os.Lstat(p)
		if err != nil {
			return err
		}
		r, _ := filepath.Rel(padre, p)
		h := &tar.Header{Name: filepath.ToSlash(r), Mode: int64(permisos(i).Perm()), ModTime: t, Format: tar.FormatPAX}
		if i.IsDir() {
			h.Typeflag, h.Name = tar.TypeDir, h.Name+"/"
		} else if i.Mode().IsRegular() {
			h.Typeflag, h.Size = tar.TypeReg, i.Size()
		} else {
			return fmt.Errorf("%s no es un fichero normal", p)
		}
		if err := w.WriteHeader(h); err != nil {
			return err
		}
		if !i.IsDir() {
			if err := volcar(w, p); err != nil {
				return err
			}
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := g.Close(); err != nil {
		return err
	}
	return f.Close()
}

// permisos iguales en todos los sistemas: Windows no sabe cuáles son programas.
func permisos(i os.FileInfo) fs.FileMode {
	if i.IsDir() {
		return fs.ModeDir | 0o755
	}
	n := i.Name()
	if i.Mode()&0o111 != 0 || strings.HasSuffix(n, ".exe") || strings.HasSuffix(n, ".dll") {
		return 0o755
	}
	return 0o644
}

func volcar(w io.Writer, p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// --- Iconos ---

// iconos dibuja los de todos los sistemas, los de la web (los recoge web/iconos.mjs) y las imágenes del instalador de
// Windows.
func iconos(args []string) error {
	if len(args) != 1 {
		return errors.New("uso: iconos CARPETA")
	}
	if err := os.MkdirAll(args[0], 0o755); err != nil {
		return err
	}
	f := map[string][]byte{
		"icono.ico":  app.IconoICO(true, 16, 20, 24, 32, 40, 48, 64, 256),
		"icono.icns": app.IconoICNS(),
		// iPhone y Android recortan ellos la forma. Android puede quitar hasta un quinto por los bordes.
		"icono-180.png":       app.IconoFicha(180, 180, 122),
		"icono-512-lleno.png": app.IconoFicha(512, 512, 300),
	}
	for _, l := range []int{16, 20, 22, 24, 32, 40, 48, 64, 128, 192, 256, 512} {
		f[fmt.Sprintf("icono-%d.png", l)] = app.IconoPNG(l, true)
	}
	// Las medidas que pide el asistente con la pantalla al 100, 150 y 250 %: él elige la que mejor le va.
	for _, x := range [][3]int{{202, 386, 58}, {336, 643, 97}, {534, 1022, 159}} {
		f[fmt.Sprintf("asistente-lado-%d.png", x[0])] = app.IconoFicha(x[0], x[1], x[0]*62/100)
		f[fmt.Sprintf("asistente-alto-%d.png", x[2])] = app.IconoConAire(x[2], x[2]*3/4)
	}
	for n, b := range f {
		if err := os.WriteFile(filepath.Join(args[0], n), b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// --- Licencias ---

// licencias junta la licencia de cada biblioteca que acaba dentro del programa.
func licencias(args []string) error {
	if len(args) != 1 {
		return errors.New("uso: licencias SALIDA.txt")
	}
	type mod struct{ Path, Version, Dir string }
	mods := map[string]mod{}
	for _, so := range []string{"linux", "windows", "darwin"} {
		c := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}", "./cmd/red")
		c.Env = append(os.Environ(), "GOOS="+so, "GOARCH=arm64", "CGO_ENABLED=0")
		if so == "windows" {
			c.Env = append(c.Env, "GOARCH=amd64")
		}
		c.Stderr = os.Stderr
		b, err := c.Output()
		if err != nil {
			return fmt.Errorf("go list: %w", err)
		}
		for _, l := range strings.Split(string(b), "\n") {
			if p := strings.Split(strings.TrimSpace(l), "\t"); len(p) == 3 {
				mods[p[0]] = mod{p[0], p[1], p[2]}
			}
		}
	}
	var l []string
	for k := range mods {
		l = append(l, k)
	}
	sort.Strings(l)
	var s strings.Builder
	s.WriteString("Este programa usa trabajo de otras personas. Gracias. Estas son sus licencias.\n\n")
	bloque := func(n, t string) {
		fmt.Fprintf(&s, "%s\n%s\n%s\n\n%s\n\n", strings.Repeat("=", 78), n, strings.Repeat("=", 78), strings.TrimSpace(t))
	}
	bloque("llama.cpp "+descarga.VersionMotor+" (motor de IA, sin modificar)", licenciaLlama)
	bloque("tokenizer.json de Qwen3.6-35B-A3B-FP8 (vocabulario del modelo, sin modificar)", "Copyright Alibaba Cloud\n\nLicensed under the Apache License, Version 2.0 (the \"License\"). You may obtain a copy of the License at\n\n    http://www.apache.org/licenses/LICENSE-2.0\n")
	gr, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	if b, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(gr)), "LICENSE")); err == nil {
		bloque("Go y su biblioteca", string(b))
	} else {
		return err
	}
	b, err := os.ReadFile("interno/contestadores/UNICODE-LICENSE.txt")
	if err != nil {
		return err
	}
	bloque("Unicode, tabla de letras que se confunden (reducida)", string(b))
	re := regexp.MustCompile(`(?i)^(licen[cs]e|copying|unlicense|notice)`)
	for _, k := range l {
		m := mods[k]
		fs, err := os.ReadDir(m.Dir)
		if err != nil {
			return err
		}
		t := ""
		for _, f := range fs {
			if f.Type().IsRegular() && re.MatchString(f.Name()) {
				b, err := os.ReadFile(filepath.Join(m.Dir, f.Name()))
				if err != nil {
					return err
				}
				t += "[" + f.Name() + "]\n" + string(b) + "\n"
			}
		}
		if t == "" {
			return fmt.Errorf("%s no trae licencia: no se puede repartir", k)
		}
		bloque(m.Path+" "+m.Version, t)
	}
	fmt.Printf("licencias de %d bibliotecas\n", len(l))
	return os.WriteFile(args[0], []byte(s.String()), 0o644)
}

const licenciaLlama = `MIT License

Copyright (c) 2023-2026 The ggml authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`

// --- Publicar ---

// paqueteFinal: red-<versión>-<sistema>-<arquitectura>.<extensión>
var reFinal = regexp.MustCompile(`^red-(\d+\.\d+\.\d+(?:-[0-9A-Za-z.]+)?)-(?:(windows|mac|linux)-(x64|arm64)\.(exe|zip|deb|tar\.gz)|codigo\.tar\.gz)$`)

type archivo struct { // web/API_LOCAL.md, apartado 11
	Sistema      string `json:"sistema"`
	Arquitectura string `json:"arquitectura"`
	Tipo         string `json:"tipo"`
	Nombre       string `json:"nombre"`
	URL          string `json:"url"`
	Bytes        int64  `json:"bytes"`
	Sha256       string `json:"sha256"`
	Firmado      bool   `json:"firmado"`
}

// avisos de lo que le falta a una versión: publicarla así se puede, pero deja a alguien fuera.
func avisos(v versiones.Ficha) (l []string) {
	if _, hay := v.Para(versiones.Codigo, versiones.Codigo); !hay {
		l = append(l, fmt.Sprintf("falta red-%s-codigo.tar.gz, que hace herramientas/construir.sh. Sin el código, los puestos no la aprueban", v.Version))
	}
	if faltan := v.Faltan(nil); len(faltan) > 0 {
		t := fmt.Sprintf("no hay paquete para %s. Quien lo tenga no podrá actualizarse", strings.Join(faltan, "; "))
		if v.Minima != "" {
			t += ", y con -minima dejaría de trabajar: si la versión anterior sí lo traía, los puestos no la firman"
		}
		l = append(l, t+". Qué hace falta para cada sistema: docs/publicar-una-version.md")
	}
	return l
}

// publicar escribe SHA256SUMS, descargas.json (para la web) y version.json, la ficha de la versión: es lo que firman las claves
// (herramientas/firmar) y lo que aprueban los nueve puestos (red silla accion redactar version).
func publicar(args []string) error {
	fs := flag.NewFlagSet("publicar", flag.ContinueOnError)
	base := fs.String("url", "", "dirección de la carpeta donde estarán los ficheros")
	codigo := fs.String("codigo", "", "dirección del código de esta versión")
	notas := fs.String("notas", "", "qué cambia, en una frase")
	minima := fs.String("minima", "", "las versiones anteriores a esta dejarán de trabajar; solo cuenta si la aprueban los nueve puestos")
	dias := fs.Int("dias", 90, "días que vale el aviso si lo firman las claves; si la aprueban los puestos, no caduca")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir := fs.Arg(0)
	if dir == "" || *base == "" {
		return errors.New("uso: publicar -url https://… CARPETA")
	}
	ds, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var as []archivo
	var sumas strings.Builder
	ver := ""
	hoy := time.Now().UTC() // la fecha es la de publicar, no la del código
	v := versiones.Ficha{V: 1, Notas: *notas, Minima: *minima, Caduca: hoy.Add(time.Duration(*dias) * 24 * time.Hour).Unix()}
	for _, d := range ds {
		m := reFinal.FindStringSubmatch(d.Name())
		if m == nil {
			continue
		}
		if ver != "" && ver != m[1] {
			return fmt.Errorf("hay paquetes de dos versiones: %s y %s", ver, m[1])
		}
		ver = m[1]
		f, err := os.Open(filepath.Join(dir, d.Name()))
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		sha := hex.EncodeToString(h.Sum(nil))
		url := strings.TrimSuffix(*base, "/") + "/" + d.Name()
		fmt.Fprintf(&sumas, "%s  %s\n", sha, d.Name())
		if m[2] == "" { // el código no se instala: va en la ficha, y en la página es un enlace
			v.Ficheros = append(v.Ficheros, versiones.Fichero{Sistema: versiones.Codigo, Clase: versiones.Codigo, Nombre: d.Name(), Bytes: n, Sha256: sha, Fuentes: []string{url}})
			continue
		}
		tipo, clase := map[string]string{"exe": "instalador", "zip": "zip", "deb": "deb", "tar.gz": "tar"}[m[4]], ""
		switch {
		case m[4] == "exe":
			clase = "instalador"
		case m[4] == "tar.gz":
			clase = "tgz"
		case m[4] == "deb":
			clase = "deb"
		case m[2] == "mac":
			clase = "app"
		default:
			clase = "zip"
		}
		as = append(as, archivo{m[2], m[3], tipo, d.Name(), url, n, sha, false})
		so := map[string]string{"windows": "windows", "mac": "darwin", "linux": "linux"}[m[2]]
		arq := map[string]string{"x64": "amd64", "arm64": "arm64"}[m[3]]
		v.Ficheros = append(v.Ficheros, versiones.Fichero{Sistema: so + "-" + arq, Clase: clase, Nombre: d.Name(), Bytes: n, Sha256: sha, Fuentes: []string{url}})
	}
	if len(as) == 0 {
		return fmt.Errorf("en %s no hay ningún paquete", dir)
	}
	v.Version = ver
	var cod any
	if *codigo != "" {
		cod = *codigo
	}
	if _, err := versiones.Leer(v.Escrita()); err != nil { // la misma ficha que aprueban los puestos: hay una sola forma de escribirla
		return err
	}
	b, err := json.MarshalIndent(map[string]any{"v": 1, "version": ver, "fecha": hoy.Format("2006-01-02"), "codigo": cod, "archivos": as}, "", "  ")
	if err != nil {
		return err
	}
	for n, x := range map[string][]byte{"descargas.json": append(b, '\n'), "version.json": v.Escrita()} {
		if err := os.WriteFile(filepath.Join(dir, n), x, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%d paquetes de la versión %s\n", len(as), ver)
	for _, x := range avisos(v) {
		fmt.Println("OJO: " + x)
	}
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(sumas.String()), 0o644)
}
