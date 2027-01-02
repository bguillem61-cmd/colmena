package main

// Versiones nuevas del programa sin pasar por nadie en especial (interno/versiones): lo que aprueban los nueve puestos se lee en la cadena,
// y la ficha y los paquetes los da cualquier puerta. Aquí se une eso con el programa de escritorio y con los servidores, y está la orden
// para quien no tiene ventana.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/app"
	"colmena/interno/cadena"
	"colmena/interno/descarga"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
)

func init() {
	ordenes["versiones"] = orden{"qué versiones nuevas del programa hay, quién responde de cada una y cómo bajarlas de cualquier puerta", correrVersiones}
}

// buscadorVersiones lee qué ha aprobado una red y lo consigue de sus puertas.
type buscadorVersiones struct {
	red perfil.Red
	dir string
	c   interface {
		versiones.Registro
		vivas.Lector
	}
	h       *http.Client
	mu      sync.Mutex
	puertas func() []string
}

// nuevoBuscador da nil si en esa red no hay dónde mirarlo.
func nuevoBuscador(red perfil.Red, dir string, otras []string) (*buscadorVersiones, error) {
	b := &buscadorVersiones{red: red, dir: dir, h: enlace.NuevoHTTP(red.Perfil.Nombre == "local")}
	var hay bool
	if b.c, hay = vivas.AbrirPerezosa(red).(interface {
		versiones.Registro
		vivas.Lector
	}); !hay || red.Contratos.Registro == "" {
		return nil, nil
	}
	var err error
	b.puertas, err = puertasDe(context.Background(), red, dir, otras, b.h)
	return b, err
}

func (b *buscadorVersiones) todas(context.Context) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.puertas()
}

// traer pide las fichas a las puertas una sola vez: después están en el disco.
func (b *buscadorVersiones) traer(ctx context.Context, sha, donde string) ([]byte, error) {
	ruta := filepath.Join(filepath.Dir(deCartera(b.dir, b.red.Contratos.Liquidador)), sha+".ficha")
	if x, err := os.ReadFile(ruta); err == nil && sobre.ID(x) == sha {
		return x, nil
	}
	x, err := versiones.DePuertas(b.h, func() []string { return b.todas(ctx) })(ctx, sha, donde)
	if err == nil && os.MkdirAll(filepath.Dir(ruta), 0o700) == nil {
		_ = os.WriteFile(ruta, x, 0o600) // solo ahorra volver a pedirla
	}
	return x, err
}

func (b *buscadorVersiones) ultima(ctx context.Context, desde int) (v app.VersionAprobada, err error) {
	if v.Aprobada, err = versiones.Ultima(ctx, b.c, desde); err != nil || v.N == 0 {
		return v, err
	}
	dia := b.red.Perfil.Dia // se firma hasta 14 días antes de anunciarla, y se hace entre 7 y 35 después
	v.DeCasa = b.deCasa(ctx, v.Cuando-(acciones.DiasParaFirmar+cadena.DiasAviso+cadena.DiasHacerla)*dia, v.Cuando-cadena.DiasAviso*dia)
	v.Ficha, _, err = v.Aprobada.Ficha(ctx, b.traer)
	return v, err
}

// deCasa cuenta los puestos que tenían cuentas de la empresa, las que declara red.json, cuando la firmaron. No se sabe el día exacto, solo entre
// cuáles: si cambió alguno en medio, vale el número más alto. No se presume de haber soltado más de lo que se soltó. -1 si no se puede saber.
func (b *buscadorVersiones) deCasa(ctx context.Context, desde, hasta int64) (n int) {
	l, err := b.c.Cambios(ctx)
	if err != nil {
		return -1
	}
	var quien [tipos.NumPuestos]string
	contar := func() (n int) {
		for _, q := range quien {
			if slices.ContainsFunc(b.red.CuentasEmpresa, func(x string) bool { return strings.EqualFold(x, q) }) {
				n++
			}
		}
		return n
	}
	for i, x := range l {
		if i >= len(quien) { // los nueve primeros son los del día que se creó
			if x.Desde > hasta {
				break
			}
			if x.Desde > desde {
				n = max(n, contar())
			}
		}
		quien[x.Silla] = sobre.Dir(x.Quien)
	}
	return max(n, contar())
}

// seguirVersiones hace que el programa de escritorio ofrezca también lo que aprueban los nueve puestos.
func seguirVersiones(c *app.Config) {
	b, err := nuevoBuscador(*c.Red, c.Dir, nil)
	if err != nil {
		c.Registro.Printf("aviso: no podré ver las versiones que aprueben los puestos: %v", err)
	}
	if b != nil && err == nil {
		c.VersionDePuestos, c.Puertas = b.ultima, b.todas
	}
}

// --- Servidores ---

func (s *servidor) carpetaVersiones() string { return filepath.Join(s.carpetaRed(), "versiones") }

// abrirCustodia prepara la parte de la puerta que tiene y da la última versión que hayan aprobado los puestos, sea de quien sea el servidor:
// así nadie depende del sitio donde se publicó. Sin contrato Registro no hay ninguna.
func (s *servidor) abrirCustodia() {
	if s.o.red.Contratos.Registro != "" {
		s.custodia = versiones.NuevaCustodia(versiones.ConfigCustodia{Red: s.o.red, Dir: s.carpetaVersiones(), Cadena: s.cadena, Puerta: s.puerta, Puertas: s.sil.Puertas,
			HTTP: enlace.NuevoHTTP(s.o.red.Perfil.Nombre == "local"), Permitidas: s.versionesPermitidas, Version: version, Registro: s.reg})
	}
}

func (s *servidor) guardarVersiones(ctx context.Context) error {
	if s.custodia == nil {
		return nil
	}
	return s.custodia.Correr(ctx)
}

// versionesPermitidas son las que quiere aprobar el dueño de este servidor.
func (s *servidor) versionesPermitidas() (l []versiones.Aprobada) {
	d, _ := leerDecisiones(s.o.datos) // si no se entiende, ya lo dice quien firma
	for _, b := range d.Permitidas {
		if a, err := acciones.Leer(b); err == nil && a.Version != nil && strings.EqualFold(a.Red, s.o.red.Contratos.Liquidador) {
			l = append(l, a.Version.Aprobada())
		}
	}
	return l
}

// enOrden busca un fichero de la página en varios sitios: vale el primero que lo tenga.
type enOrden []http.FileSystem

func (l enOrden) Open(n string) (http.File, error) {
	err := os.ErrNotExist
	for _, x := range l {
		f, e := x.Open(n)
		if e == nil {
			return f, nil
		}
		err = e
	}
	return nil, err
}

// --- «red versiones» ---

type vistaVersion struct {
	Version  string              `json:"version"`
	Nueva    bool                `json:"nueva"` // más alta que esta
	Aprueban []string            `json:"aprueban"`
	Aprobada *versiones.Aprobada `json:"aprobada,omitempty"` // por los nueve puestos
	DeCasa   *int                `json:"de_casa,omitempty"`  // de los nueve, cuántos eran de la empresa
	Ficha    versiones.Ficha     `json:"ficha"`
}

func correrVersiones(ctx context.Context, args []string) error {
	op := opciones("versiones")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas), por si ya no contesta ninguna de red.json")
	bajar := op.String("bajar", "", "carpeta donde dejar el paquete para este ordenador, comprobado. No instala nada")
	de := op.String("de", "", "con --bajar, de quién fiarse: «puestos» o «claves». Normal: los puestos y, si no han aprobado ninguna más nueva, las claves")
	sistema := op.String("sistema", runtime.GOOS+"-"+runtime.GOARCH, "con --bajar, para qué sistema: linux-amd64, linux-arm64, windows-amd64 o darwin-arm64")
	clase := op.String("clase", "", "con --bajar, qué paquete: tgz, deb, zip, instalador o app. Normal: como está instalado este programa")
	codigo := op.Bool("codigo", false, "con --bajar, el código fuente con el que se ha hecho, para comprobarla o para hacer la siguiente")
	enJSON := op.Bool("json", false, "escribe el resultado para que lo lea otro programa")
	if err := leer(op, args); err != nil {
		return err
	}
	switch {
	case op.NArg() > 0:
		return malUso("sobra «%s»", op.Arg(0))
	case *de != "" && *de != versiones.Puestos && *de != versiones.Claves:
		return malUso("--de es «puestos» o «claves»")
	case *codigo:
		*sistema, *clase = versiones.Codigo, versiones.Codigo
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	red, _, err := abrirRedCruda(*rutaRed)
	if err != nil {
		return err
	}
	var b *buscadorVersiones
	var l []vistaVersion
	var fallos []error
	if red != nil {
		if b, err = nuevoBuscador(*red, dir, porComas(*puerta)); err != nil {
			return err
		}
	}
	if b != nil {
		if u, err := b.ultima(ctx, 0); err != nil {
			fallos = append(fallos, fmt.Errorf("no puedo saber qué han aprobado los nueve puestos: %w", err))
		} else if u.N > 0 {
			x := vistaVersion{Version: u.Ficha.Version, Nueva: versiones.MasAlta(u.Ficha.Version, version), Aprueban: []string{versiones.Puestos}, Aprobada: &u.Aprobada, Ficha: u.Ficha}
			if u.DeCasa >= 0 {
				x.DeCasa = &u.DeCasa
			}
			l = append(l, x)
		}
	}
	if app.ClavesVersion != "" && app.FuentesVersion != "" {
		if f, err := app.DeClaves(ctx, app.ClavesVersion, app.FuentesVersion, "", time.Now()); err != nil {
			fallos = append(fallos, fmt.Errorf("no puedo saber qué firman las claves de quien hizo el programa: %w", err))
		} else {
			l = append(l, vistaVersion{Version: f.Version, Nueva: versiones.MasAlta(f.Version, version), Aprueban: []string{versiones.Claves}, Ficha: f})
		}
	}
	if *bajar != "" {
		return bajarVersion(ctx, l, fallos, *bajar, *de, *sistema, *clase, b, red)
	}
	if *enJSON {
		b, err := json.MarshalIndent(map[string]any{"esta": version, "versiones": append([]vistaVersion{}, l...)}, "", " ")
		if err == nil {
			fmt.Println(string(b))
		}
		return errors.Join(append(fallos, err)...)
	}
	fmt.Printf("Este programa es la versión %s.\n", version)
	if len(l) == 0 && len(fallos) == 0 {
		switch claves := app.ClavesVersion != "" && app.FuentesVersion != ""; {
		case b != nil && claves:
			fmt.Println("Los nueve puestos no han aprobado ninguna otra, y las claves que trae este programa no firman ninguna.")
		case b != nil:
			fmt.Println("Los nueve puestos no han aprobado ninguna otra. Este programa no trae claves de nadie: solo ellos pueden aprobar una.")
		case claves:
			fmt.Println("Las claves que trae este programa no firman ninguna otra. No trae ninguna red con puestos que puedan aprobarla.")
		default:
			fmt.Println("No puedo saber si hay otra: este programa no trae ninguna red ni claves de nadie. Míralo donde lo bajaste, o di qué red con --red.")
		}
	}
	for _, x := range l {
		quien := "La firman 2 de las 3 claves de quien hizo este programa. No la han aprobado los nueve puestos"
		if x.Aprobada != nil {
			quien = fmt.Sprintf("La aprobaron los nueve puestos el %s: seis firmas o más, tras 7 días de aviso. Es la nº %d", acciones.Fecha(x.Aprobada.Cuando), x.Aprobada.N)
			if x.DeCasa != nil {
				quien += fmt.Sprintf(". Cuando la firmaron, %d de los nueve eran todavía los que puso quien hizo este programa", *x.DeCasa)
			}
		}
		que := "Versión %s\n"
		if !x.Nueva {
			que = "Versión %s: no es más nueva que esta\n"
		}
		fmt.Printf("\n"+que+"  %s.\n%s", x.Version, quien, contarFicha(x.Ficha))
	}
	if slices.ContainsFunc(l, func(x vistaVersion) bool { return x.Nueva }) {
		fmt.Println(conMiOrden("\nPara bajar la de este ordenador: red versiones --bajar CARPETA. No se instala nada solo."))
	}
	return errors.Join(fallos...)
}

// contarFicha cuenta qué trae una versión, con la huella de cada paquete y para qué ordenador es.
func contarFicha(f versiones.Ficha) string {
	var s strings.Builder
	if f.Notas != "" {
		fmt.Fprintf(&s, "  Qué cambia: %s\n", f.Notas)
	}
	if f.Minima != "" {
		fmt.Fprintf(&s, "  Las anteriores a la %s dejarán de trabajar para la red.\n", f.Minima)
	}
	for _, x := range f.Ficheros {
		fmt.Fprintf(&s, "  %s  %s (%s)%s\n", x.Sha256, x.Nombre, descarga.Tamano(x.Bytes), paraQuien(x))
	}
	if faltan := f.Faltan(nil); len(faltan) > 0 {
		fmt.Fprintf(&s, "  No trae paquete para %s: quien lo tenga se queda en la que tiene.\n", strings.Join(faltan, "; "))
	}
	return s.String()
}

func paraQuien(x versiones.Fichero) string {
	if x.Sistema == versiones.Codigo {
		return ", el código con el que se ha hecho"
	}
	return ", para " + x.Es()
}

func bajarVersion(ctx context.Context, l []vistaVersion, fallos []error, carpeta, de, sistema, clase string, b *buscadorVersiones, red *perfil.Red) error {
	i := slices.IndexFunc(l, func(x vistaVersion) bool { // el código de la que ya se tiene también sirve
		return (x.Nueva || sistema == versiones.Codigo) && (de == "" || x.Aprueban[0] == de)
	})
	if i < 0 {
		return errors.Join(append([]error{fmt.Errorf("no hay ninguna versión más nueva que esta, la %s: no bajo nada", version)}, fallos...)...)
	}
	if clase == "" {
		if clase = app.LeerClase(); clase == "" || sistema != runtime.GOOS+"-"+runtime.GOARCH {
			clase = map[string]string{"linux": "tgz", "windows": "zip", "darwin": "app"}[strings.Split(sistema, "-")[0]]
		}
	}
	x := l[i]
	f, hay := x.Ficha.Para(sistema, clase)
	if !hay {
		return fmt.Errorf("la versión %s no trae ningún paquete «%s» para %s:\n%s", x.Version, clase, sistema, contarFicha(x.Ficha))
	}
	var puertas []string
	if b != nil {
		puertas = b.todas(ctx)
	}
	ficha := ""
	if x.Aprobada != nil {
		ficha = x.Aprobada.Direccion
	}
	local := red != nil && red.Perfil.Nombre == "local"
	ruta, err := f.Bajar(ctx, carpeta, f.Nombre, ficha, puertas, local)
	if err != nil {
		return err
	}
	fmt.Printf("%s\nEs la versión %s. Responden de ella: %s. Su sha256 es el que dicen, %s.\nNo se ha instalado nada.\n", ruta, x.Version,
		map[string]string{versiones.Puestos: "los nueve puestos de la red", versiones.Claves: "las claves de quien hizo este programa"}[x.Aprueban[0]], f.Sha256)
	return nil
}

// --- Aprobar una ---

// hay baja lo publicado para comprobar que es lo que dice la ficha. Lo guarda mientras en la carpeta de datos: la de los temporales puede
// estar en la memoria, y son unos cientos de megas.
func (d *decisor) hay() versiones.Hay {
	baja := versiones.BajandoEn(d.datos, d.sil.Puertas, d.red.Perfil.Nombre == "local")
	return func(ctx context.Context, x versiones.Fichero, ficha string) error {
		if err := os.MkdirAll(d.datos, 0o700); err != nil {
			return err
		}
		fmt.Printf("Compruebo que lo publicado es lo que dice la ficha: bajo %s (%s)\n", x.Nombre, descarga.Tamano(x.Bytes))
		return baja(ctx, x, ficha)
	}
}

// redactarVersion prepara la aprobación de la ficha que escribe «herramientas/paquete publicar».
func (d *decisor) redactarVersion(ctx context.Context, fichero, direccion string) (*acciones.Version, error) {
	if fichero == "" || direccion == "" {
		return nil, malUso("para una versión hacen falta --ficha y --direccion")
	}
	b, err := os.ReadFile(fichero)
	if err != nil {
		return nil, err
	}
	f, err := versiones.Leer(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", fichero, err)
	}
	u, err := versiones.Ultima(ctx, d.c, 0)
	if err != nil {
		return nil, err
	}
	fmt.Printf("Versión %s\n%s\n", f.Version, contarFicha(f))
	return &acciones.Version{Numero: u.N + 1, Sha256: sobre.ID(b), Direccion: direccion}, nil
}

// contarVersion cuenta a quien va a firmar qué está aprobando y, si ha construido él los paquetes, los compara. sin son los que firma sin
// haberlos comparado.
func (d *decisor) contarVersion(ctx context.Context, v acciones.Version, construida string, sin []string) error {
	f, _, err := v.Aprobada().Ficha(ctx, d.traer())
	if err != nil {
		return err
	}
	fmt.Printf("Versión %s\n%s\n", f.Version, contarFicha(f))
	if construida == "" {
		if len(sin) > 0 {
			return malUso("--sin-comparar va con --construida")
		}
		fmt.Print("Las huellas dicen qué se va a instalar, no qué hace. Para saber que sale del código público, constrúyelo (herramientas/construir.sh) y\nañade --construida CARPETA: se comparan una a una.\n\n")
		return nil
	}
	for _, n := range sin {
		if !slices.ContainsFunc(f.Ficheros, func(x versiones.Fichero) bool { return x.Nombre == n }) {
			return malUso("--sin-comparar: esa versión no trae «%s»", n)
		}
	}
	comparado := map[string]bool{versiones.Codigo: true} // sistemas de los que se ha construido algo. El código sale siempre al construir
	var faltan []versiones.Fichero
	for _, x := range f.Ficheros {
		if slices.Contains(sin, x.Nombre) {
			faltan = append(faltan, x)
			continue
		}
		b, err := os.ReadFile(filepath.Join(construida, x.Nombre))
		switch {
		case errors.Is(err, os.ErrNotExist):
			faltan = append(faltan, x)
		case err != nil:
			return err
		case sobre.ID(b) != x.Sha256:
			return fmt.Errorf("%s no sale igual que el tuyo, que es %s: no la firmo", x.Nombre, sobre.ID(b))
		default:
			comparado[x.Sistema] = true
			fmt.Printf("  %s%s: igual que el tuyo\n", x.Nombre, paraQuien(x))
		}
	}
	if len(comparado) == 1 { // tener el mismo código no es haberlo construido
		return fmt.Errorf("en %s no hay ningún paquete de esa versión: no puedo comparar", construida)
	}
	if len(faltan) == 0 {
		fmt.Println()
		return nil
	}
	var no []string
	fmt.Print("\nOJO, SIN COMPARAR. Estos paquetes no los has construido tú: pueden llevar cualquier cosa. Que los construya antes otro puesto:\n")
	for _, x := range faltan {
		fmt.Printf("  %s%s\n", x.Nombre, paraQuien(x))
		if comparado[x.Sistema] && !slices.Contains(sin, x.Nombre) {
			no = append(no, x.Nombre)
		}
	}
	fmt.Println()
	if len(no) > 0 {
		return fmt.Errorf("falta comparar %s, que sale al construir lo mismo que ya has construido: no la firmo. Ponlo en esa carpeta o, si sabes por qué falta, añade --sin-comparar %s", strings.Join(no, " y "), strings.Join(no, ","))
	}
	return nil
}
