package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/aprendido"
	"colmena/interno/aspirantes"
	"colmena/interno/ensenar"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

func init() {
	ordenes["aspirante"] = orden{"otras IA que alguien propone para la red: verlas, preparar una o presentarla", correrAspirante}
}

const ayudaAspirante = `Una aspirante es otra IA que alguien propone para la red: un modelo abierto y lo que practica, en un fichero público.
La puede presentar cualquiera, le enseña quien quiere y cada semana hace el mismo examen que la IA que contesta. Si la
supera con claridad, ocupa su sitio. Enseñarle solo se cobra las semanas en que la supera.

  ver [NOMBRE]           las que hay y quién les enseña ahora. Con un nombre, todo lo que dice su fichero
  preparar               escribe el fichero de una nueva, con su receta ya calculada
  presentar FICHERO      la presenta a la red con tu firma. No cuesta nada: una por cuenta y día

Después, para enseñarle: «red ensena --a NOMBRE». Y para abrir su carrera: «red mesa --abrir --aspirante NOMBRE --url …».`

func correrAspirante(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(conMiOrden(ayudaAspirante))
		return nil
	}
	f, ok := map[string]func(context.Context, []string) error{"ver": aspiranteVer, "preparar": aspirantePreparar, "presentar": aspirantePresentar}[args[0]]
	if !ok {
		return malUso("no conozco «aspirante %s»: puede ser ver, preparar o presentar", args[0])
	}
	return f(ctx, args[1:])
}

// minNombre es lo que hay que escribir como poco del nombre de una: con menos, sería fácil fabricar otra que empiece igual.
const minNombre = 8

// buscarAspirante encuentra una por su nombre o por cómo empieza, o en un fichero: primero entre las que trae el programa y después en las puertas. De una puerta solo se cree lo que cuadra con el nombre.
func buscarAspirante(ctx context.Context, h *http.Client, puertas []string, cual string) (a aspirantes.Aspirante, err error) {
	if b, err := os.ReadFile(cual); err == nil {
		return aspirantes.Leer(b)
	}
	cual = strings.ToLower(strings.TrimSpace(cual))
	if len(cual) < minNombre || strings.Trim(cual, "0123456789abcdef") != "" || len(cual) > 64 {
		return a, malUso("el nombre de una aspirante son 64 cifras y letras de la «a» a la «f», o al menos las %d primeras. Las que hay: red aspirante ver", minNombre)
	}
	for _, x := range aspirantes.Dentro() {
		if strings.HasPrefix(x.ID(), cual) {
			return x, nil
		}
	}
	l := aspirantesDe(ctx, h, puertas)
	son := map[string]bool{}
	for _, x := range l {
		if strings.HasPrefix(x.ID, cual) {
			son[x.ID] = true
		}
	}
	if len(son) > 1 {
		return a, fmt.Errorf("hay %d aspirantes que empiezan por %s: escribe más letras de su nombre", len(son), cual)
	}
	for _, x := range l {
		if son[x.ID] {
			if b, e := aspirantes.Bajar(ctx, h, x.puerta, x.ID); e == nil {
				return aspirantes.Leer(b)
			}
		}
	}
	if len(cual) == 64 { // puede estar en una puerta que no la tenga en la lista
		return vigencias.LaAspirante(ctx, vigencias.DePuertas(h, func() []string { return puertas }), cual)
	}
	return a, fmt.Errorf("no encuentro ninguna aspirante que empiece por %s. Las que hay: red aspirante ver", cual)
}

type vistaEn struct {
	aspirantes.EnLista
	puerta string
}

// quienPresento dice qué cuenta presentó una aspirante, según las puertas: cada una se queda con la primera presentación que le llega. Si no dicen todas lo mismo, lo que digan más.
func quienPresento(ctx context.Context, red perfil.Red, h *http.Client, puertas []string, id string) (sale string) {
	van := map[string]int{}
	for _, x := range aspirantesDe(ctx, h, puertas) {
		if x.ID != id {
			continue
		}
		if q := x.Quien(red); q != "" {
			if van[q]++; van[q] > van[sale] {
				sale = q
			}
		}
	}
	return sale
}

// aspirantesDe junta las que conocen unas cuantas puertas.
func aspirantesDe(ctx context.Context, h *http.Client, puertas []string) (r []vistaEn) {
	ctx, fin := context.WithTimeout(ctx, 15*time.Second)
	defer fin()
	var mu sync.Mutex
	var g sync.WaitGroup
	for _, u := range puertas[:min(len(puertas), 8)] {
		g.Go(func() {
			l, err := aspirantes.Lista(ctx, h, u)
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, x := range l {
				r = append(r, vistaEn{x, u})
			}
		})
	}
	g.Wait()
	slices.SortStableFunc(r, func(a, b vistaEn) int { return strings.Compare(a.ID, b.ID) })
	return r
}

// iaDe dice a qué IA se enseña: la que ha elegido la persona o, si no ha elegido, la de la red, que puede cambiar de una semana a otra con el programa abierto.
type iaDe struct {
	red    *perfil.Red
	fija   *aspirantes.Aspirante
	vig    *vigencias.Seguidor // nil = la de red.json
	traer  vigencias.Traer
	grande tipos.Manifiesto // el modelo de la de siempre

	mu    sync.Mutex
	sabe  map[string]aspirantes.Aspirante
	mirar time.Time // cuándo se puede volver a pedir una que no se ha conseguido
}

// nombre de la IA a la que se enseña ahora; vacío si es la de siempre.
func (x *iaDe) nombre() string {
	switch {
	case x.fija != nil:
		return x.fija.ID()
	case x.vig != nil: // la de la semana, y no la que contesta en este instante: cuando otra ocupa su sitio empieza a contestar algo después de que empiecen a enseñarle
		s := ensenar.Semana{Genesis: x.red.Contratos.Genesis, Dura: x.red.Perfil.Epoca()}
		return x.vig.Lista().DeLaSemana(s.Toca(time.Now().Unix())).Aspirante()
	case x.red != nil:
		return x.red.Aspirante
	}
	return ""
}

// aspira es falso si es la de la red: también si se eligió cuando aspiraba y ya ha pasado a contestar. Entonces sus carreras las abren los puestos, y en otra no se cobra.
func (x *iaDe) aspira() bool {
	if x.fija == nil {
		return false
	}
	de := &iaDe{red: x.red, vig: x.vig}
	return de.nombre() != x.fija.ID()
}

// ella es su fichero. No está si es la de siempre, o si todavía no se ha conseguido.
func (x *iaDe) ella() (a aspirantes.Aspirante, hay bool) {
	n := x.nombre()
	if x.fija != nil {
		return *x.fija, true
	}
	if n == "" {
		return a, false
	}
	if a, hay = aspirantes.Dentro().De(n); hay {
		return a, true
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if a, hay = x.sabe[n]; hay || x.traer == nil || time.Now().Before(x.mirar) {
		return a, hay
	}
	c, fin := context.WithTimeout(context.Background(), 30*time.Second)
	defer fin()
	a, err := vigencias.LaAspirante(c, x.traer, n)
	if err != nil {
		x.mirar = time.Now().Add(30 * time.Second)
		return a, false
	}
	x.sabe = map[string]aspirantes.Aspirante{n: a}
	return a, true
}

func (x *iaDe) ensenada() ensenar.Ensenada {
	if a, hay := x.ella(); hay {
		m, _ := a.Modelo() // aspirantes.Leer ya lo ha leído
		return ensenar.Ensenada{Aspirante: a.ID(), Fichero: a.Fichero(), Modelo: m, Pide: a.Pide}
	}
	return ensenar.Ensenada{Aspirante: x.nombre(), Modelo: x.grande}
}

// receta con la que se paga a quien le enseña.
func (x *iaDe) receta() string {
	if a, hay := x.ella(); hay {
		return a.Receta
	}
	if x.red == nil {
		return ""
	}
	return x.red.Perfil.Ensenar.Receta
}

func aspiranteVer(ctx context.Context, args []string) error {
	op := opciones("aspirante ver")
	rutaRed, datos := op.String("red", "", "otra red.json"), op.String("datos", "", "carpeta de datos")
	if err := leer(op, args); err != nil {
		return err
	}
	red, cruda, err := abrirRedCruda(*rutaRed)
	if err != nil {
		return err
	}
	var puertas []string
	var b *ensenar.Buscador
	h := enlace.NuevoHTTP(red != nil && red.Perfil.Nombre == "local")
	if red != nil {
		dir, err := carpetaDatos(*datos)
		if err != nil {
			return err
		}
		g := guiaDe(*red, dir, slog.New(slog.DiscardHandler))
		puertas = conMasPuertas(ctx, *red, g).Puertas
		if b, _, err = buscadorDe(red, cruda, nil, g, nil); err != nil {
			return err
		}
	}
	if op.NArg() > 0 {
		a, err := buscarAspirante(ctx, h, puertas, op.Arg(0))
		if err != nil {
			return err
		}
		m, err := a.Modelo()
		if err != nil {
			return err
		}
		fmt.Printf("%s\n  nombre    %s\n  modelo    %s, de %s (%s)\n            %s\n  pide      una tarjeta de %d GB y %d GB de memoria\n  receta    %s\n  practica\n", a.Nombre, a.ID(), m.Modelo.Nombre, m.Modelo.Creador, m.Modelo.Licencia, m.Modelo.Origen,
			a.Pide.Tarjeta, a.Pide.Memoria, a.Receta)
		p := a.Practica()
		for _, t := range slices.Sorted(maps.Keys(p)) {
			fmt.Printf("            %s, niveles %s\n", t, strings.Trim(fmt.Sprint(p[t]), "[]"))
		}
		return nil
	}
	quien := map[string][2]int{} // por aspirante: carreras en marcha y equipos en ellas
	if b != nil {
		vista := map[string]bool{}
		for _, m := range b.EnMarcha(ctx) {
			if !vista[m.Carrera] {
				vista[m.Carrera] = true
				x := quien[m.Aspirante]
				quien[m.Aspirante] = [2]int{x[0] + 1, x[1] + m.Equipos}
			}
		}
	}
	cuentan := map[string]unaIA{}
	for _, x := range lasQueCuenta(ctx, h, puertas) {
		cuentan[x.ID] = x
	}
	linea := func(id, nombre, de string) {
		x, t := quien[id], "nadie le enseña ahora"
		if x[0] > 0 {
			t = fmt.Sprintf("le enseñan %d", x[1])
		}
		if y, hay := cuentan[id]; hay {
			if de += "; " + y.frase(); y.Contesta {
				de = "CONTESTA AHORA; " + de
			}
		}
		fmt.Printf("%.12s  %-34.34s %-24s %s\n", id, nombre, t, de)
	}
	antes := ""
	if red != nil {
		antes = red.Aspirante
		nombre := "la IA con la que nació la red"
		if a, err := vigencias.LaAspirante(ctx, vigencias.DePuertas(h, func() []string { return puertas }), antes); antes != "" && err == nil {
			nombre = a.Nombre
		}
		linea(antes, nombre, "con ella nació la red")
	}
	for _, a := range aspirantes.Dentro() {
		if red == nil || a.ID() != red.Aspirante {
			linea(a.ID(), a.Nombre, "viene con el programa")
		}
	}
	for _, x := range aspirantesDe(ctx, h, puertas) {
		if x.ID != antes && (red == nil || x.ID != red.Aspirante) {
			antes = x.ID
			linea(x.ID, limpio(x.Nombre), fmt.Sprintf("la presentó %.10s… el %s", x.Cuenta, time.UnixMilli(x.Ms).UTC().Format("02-01-2006")))
		}
	}
	fmt.Println(conMiOrden("\nCuántos ordenadores enseñan a cada una lo dice quien lleva su mesa, sin comprobar. Todo lo que dice una: red aspirante ver NOMBRE. Para enseñarle: red ensena --a NOMBRE. El nombre se puede acortar a sus ocho primeras letras."))
	return nil
}

// limpio quita de un texto que ha escrito otra persona lo que podría estropear la terminal.
func limpio(s string) string {
	return strings.Map(func(r rune) rune {
		if strconv.IsPrint(r) {
			return r
		}
		return -1
	}, s)
}

func aspirantePresentar(ctx context.Context, args []string) error {
	op := opciones("aspirante presentar")
	rutaRed, datos := op.String("red", "", "otra red.json"), op.String("datos", "", "carpeta de datos, con tu cartera")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") { // el fichero, delante o detrás de las opciones
		args = append(slices.Clone(args[1:]), args[0])
	}
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() != 1 {
		return malUso("falta el fichero: red aspirante presentar asp.json")
	}
	b, err := os.ReadFile(op.Arg(0))
	if err != nil {
		return err
	}
	a, err := aspirantes.Leer(b)
	if err != nil {
		return err
	}
	sigue := fmt.Sprintf("Para que alguien le enseñe hace falta una carrera, y la puede abrir cualquiera: red mesa --abrir --aspirante %.12s --url http://IP:PUERTO", a.ID())
	if _, dentro := aspirantes.Dentro().De(a.ID()); dentro {
		fmt.Printf("«%s» ya viaja con el programa: no hace falta presentarla. %s\n", a.Nombre, sigue)
		return nil
	}
	red, _, err := abrirRedCruda(*rutaRed)
	if err != nil {
		return err
	}
	if red == nil {
		return errSinRed
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	k, err := carteraDeTerminal(dir)
	if err != nil {
		return err
	}
	puertas := conMasPuertas(ctx, *red, guiaDe(*red, dir, slog.New(slog.DiscardHandler))).Puertas
	n, err := presentar(ctx, enlace.NuevoHTTP(red.Perfil.Nombre == "local"), *red, puertas, firmanteCartera{k}, a)
	if err != nil {
		return err
	}
	fmt.Printf("Presentada en %d puertas, que se la pasan a las demás: %s\n  %s\n%s\n", n, a.Nombre, a.ID(), sigue)
	return nil
}

// presentar da a conocer una aspirante, firmada, y dice cuántas puertas la han cogido.
func presentar(ctx context.Context, h *http.Client, red perfil.Red, puertas []string, f firmanteCartera, a aspirantes.Aspirante) (int, error) {
	p, err := aspirantes.Presentar(red, a, time.Now(), f.FirmarTexto)
	if err != nil {
		return 0, err
	}
	n, err := aspirantes.Mandar(ctx, h, puertas, p)
	if err != nil {
		return 0, fmt.Errorf("no la ha cogido ninguna puerta: %w", err)
	}
	return n, nil
}

// sabeEnsenarle mira si el modelo de esa ficha es de los que este programa sabe enseñar.
func sabeEnsenarle(ficha string) error {
	b, err := os.ReadFile(ficha)
	if err != nil {
		return err
	}
	var m tipos.Manifiesto
	if json.Unmarshal(b, &m) != nil || m.Modelo.Origen == "" {
		return fmt.Errorf("%s no es la ficha de un modelo: tiene que ser como las de spec/manifiestos, y decir en «origen» de qué página sale", ficha)
	}
	if _, err := aprendido.DeOrigen(m.Modelo.Origen); err != nil {
		return fmt.Errorf("hoy este programa solo sabe enseñar a %s, y esa ficha es de otro modelo (%s). Para uno nuevo hace falta otra versión del programa, que aprueban los nueve puestos. Con esos dos sí puedes proponer otros ejercicios, o que partan de algo ya aprendido",
			strings.Join(aprendido.Conocidos(), " y a "), m.Modelo.Origen)
	}
	return nil
}

func aspirantePreparar(ctx context.Context, args []string) error {
	op := opciones("aspirante preparar")
	datos := op.String("datos", "", "carpeta de datos: ahí se baja, la primera vez, el Python que hace las cuentas (120 MB)")
	manifiesto := op.String("manifiesto", "", "fichero con la ficha del modelo, sin nada aprendido (como los de spec/manifiestos)")
	config := op.String("config", "", "config.json del modelo original")
	tareas := op.String("tareas", "", "qué practica: un JSON {\"tarea\": [niveles]}, o lo que escribe «gimnasio elegir»")
	serie := op.String("serie", "", "con qué ajustes se abren sus carreras; sin él, los de siempre")
	nombre := op.String("nombre", "", "cómo se llama, para las personas; sin él, el del modelo")
	parte := op.String("parte-de", "", "fichero con lo que ya ha aprendido, si no empieza de cero (adapter_model.safetensors)")
	fuentes := op.String("fuentes", "", "con --parte-de: de dónde se baja, direcciones https separadas por comas")
	cuaderno := op.String("cuaderno", "", "sha256 del cuaderno de soluciones que ha estudiado, si ha estudiado uno")
	tarjeta := op.Int("tarjeta", 0, "GB de tarjeta gráfica que hacen falta para enseñarle; sin él, 24 si el modelo ocupa más de 8 GB y 16 si no")
	memoria := op.Int("memoria", 0, "GB de memoria del ordenador; sin él, 31 o 15")
	salida := op.String("salida", "asp.json", "dónde se escribe")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	if *manifiesto == "" || *config == "" || *tareas == "" {
		return malUso("hacen falta --manifiesto, --config y --tareas")
	}
	if err := sabeEnsenarle(*manifiesto); err != nil { // lo primero: antes de bajar nada
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	python, codigo, err := pythonLigero(ctx, dir)
	if err != nil {
		return err
	}
	o := []string{"--vocabulario", shaVocabularioDentro}
	for _, x := range [][2]string{{"--manifiesto", *manifiesto}, {"--config", *config}, {"--tareas", *tareas}, {"--serie", *serie}, {"--parte-de", *parte}, {"--salida", *salida}} {
		if x[1] != "" {
			ruta, err := filepath.Abs(x[1])
			if err != nil {
				return err
			}
			o = append(o, x[0], ruta)
		}
	}
	for _, x := range [][2]string{{"--nombre", *nombre}, {"--fuentes", *fuentes}, {"--cuaderno", *cuaderno}} {
		if x[1] != "" {
			o = append(o, x[0], x[1])
		}
	}
	if *tarjeta > 0 {
		o = append(o, "--tarjeta", strconv.Itoa(*tarjeta))
	}
	if *memoria > 0 {
		o = append(o, "--memoria", strconv.Itoa(*memoria))
	}
	if err := ensenar.PrepararAspirante(ctx, python, codigo, o); err != nil {
		return err
	}
	b, err := os.ReadFile(*salida)
	if err != nil {
		return err
	}
	a, err := aspirantes.Leer(b) // que los dos programas entiendan lo mismo
	if err != nil {
		return err
	}
	decir("Escrita en %s: %s\n  %s\nPara presentarla: red aspirante presentar %s\n", *salida, a.Nombre, a.ID(), *salida)
	return nil
}
