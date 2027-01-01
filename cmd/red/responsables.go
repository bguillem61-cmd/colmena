package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"colmena/interno/cartera"
	"colmena/interno/cliente"
	"colmena/interno/contestadores"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/tipos"
)

func init() {
	ordenes["responsables"] = orden{"quién puede contestar a tus preguntas, y elegir a uno", correrResponsables}
	ordenes["preguntar"] = orden{"hace una pregunta a la red desde aquí", correrPreguntar}
}

// guiaDe es lo que sabe este ordenador de por dónde se entra en la red y quién contesta: las puertas de red.json, las que ya han servido,
// las apuntadas a mano y las del contrato Registro. No sale a la red hasta que se le pregunta algo.
func guiaDe(red perfil.Red, dir string, reg *slog.Logger) *contestadores.Guia {
	c := contestadores.ConfigGuia{Red: red, Datos: dir, Registro: reg}
	if k := vivas.AbrirPerezosa(red); k != nil {
		if s, err := vivas.Nuevo(vivas.Config{Red: red, Cadena: k, SoloHistoria: true, Mudas: ficheroMudas(dir), Registro: reg}); err == nil {
			c.Anunciadas = s.PuertasAnunciadas
		}
	}
	return contestadores.NuevaGuia(c)
}

// aprenderPuertas mira de vez en cuando qué puertas hay, aunque todo vaya bien. Quien enseña o lleva una mesa pasa días sin preguntar nada a nadie y, si un día se apagaran a la vez
// las que traía el programa, no sabría a cuál ir: visto en máquinas de verdad el 31-12-2026.
func aprenderPuertas(ctx context.Context, g *contestadores.Guia) {
	for espera := time.Minute; ; {
		if g.Mirar(ctx) == nil {
			espera = time.Hour
		} else {
			espera = min(2*espera, time.Hour)
		}
		if !dormir(ctx, espera) {
			return
		}
	}
}

// ficheroMudas recuerda qué puertas del Registro no contestan, para no volver a esperarlas.
func ficheroMudas(dir string) string { return filepath.Join(dir, "puertas-mudas.json") }

// conMasPuertas da red.json con todas las puertas que se conocen, antes las que contestan. Es para bajar ficheros fijados por su sha256 y
// leer lo público: da igual quién lo entregue. Así un programa recién instalado entra en la red aunque no quede ninguna de red.json.
func conMasPuertas(ctx context.Context, red perfil.Red, g *contestadores.Guia) perfil.Red {
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	_ = g.AlDia(c) // si no contesta nadie, quedan las que se sabían
	l := g.Puertas()
	red.Puertas = l[:min(len(l), 20)]
	return red
}

const avisoLee = "Quien contesta puede leer tus preguntas. El nombre y el contacto los escribe él: la red no comprueba quién es."

const avisoParecido = "OJO: hay otro con un nombre que se confunde con este, y la red no sabe cuál es el bueno. Compara el código con el que te haya dado él."

// contarResponsables escribe la lista: los que contestan ahora, los que vienen en el programa y el elegido; con todos, también los demás.
// Devuelve false si no hay nadie.
func contarResponsables(l []contestadores.Responsable, todos bool) bool {
	if len(l) == 0 {
		fmt.Println("Ahora no conozco a nadie que conteste en esta red.")
		return false
	}
	fmt.Printf("Quién puede contestar a tus preguntas. %s\n\n", avisoLee)
	salen, faltan := 0, 0
	for i, r := range l {
		if !todos && !r.Elegido && !r.DeRed && (!r.EnLinea || salen >= contestadores.Caben) {
			faltan++
			continue
		}
		salen++
		fmt.Printf("%3d. %s\n", i+1, lineaDeResponsable(r))
		if r.Parecido {
			fmt.Println("     " + avisoParecido)
		}
	}
	if faltan > 0 {
		decir("     Y otros %d, casi todos sin contestar ahora: red responsables ver --todos\n", faltan)
	}
	return true
}

func lineaDeResponsable(r contestadores.Responsable) string {
	p := []string{r.Nombre, r.Contacto, r.Pais}
	switch {
	case r.DeRed:
		p = append(p, "viene escrito en el programa")
	default:
		p = append(p, "código "+r.Codigo())
	}
	if r.Desde > 0 {
		p = append(p, "lo conocen desde hace "+hace(time.Since(time.UnixMilli(r.Desde))))
	}
	if r.EnLinea {
		p = append(p, "contesta ahora")
	} else {
		p = append(p, "ahora no contesta")
	}
	s := strings.Join(p, " · ")
	if r.Elegido {
		s += "   ← el que has elegido"
	}
	return s
}

func hace(d time.Duration) string {
	plural := func(n int, uno, varios string) string {
		if n == 1 {
			return "1 " + uno
		}
		return strconv.Itoa(n) + " " + varios
	}
	switch h := int(d.Hours()); {
	case d < time.Hour:
		return plural(max(int(d.Minutes()), 1), "minuto", "minutos")
	case h < 48:
		return plural(h, "hora", "horas")
	default:
		return plural(h/24, "día", "días")
	}
}

// cualEs entiende el nombre que viene en el programa, un identificador o un código tal como se enseña. Si después una persona va a ver su nombre
// y a decir que sí (seVe), también un número de la lista o el principio del código. Si no, no: el número pasa a ser de otro en cuanto alguien se
// apaga, y un principio corto lo puede copiar cualquiera.
func cualEs(l []contestadores.Responsable, s string, seVe bool) (r contestadores.Responsable, err error) {
	if n, e := strconv.Atoi(s); e == nil && n >= 1 && n <= len(l) {
		if r = l[n-1]; seVe {
			return r, nil
		}
		como := r.Codigo()
		if como == "" {
			como = "«" + r.Nombre + "»"
		}
		return r, malUso("los números de la lista cambian de dueño cuando alguien llega o se apaga: aquí hace falta su código. Ahora el %d es %s: %s", n, r.Nombre, como)
	}
	var suyos, son []contestadores.Responsable
	for _, x := range l {
		switch {
		case x.ID == s:
			return x, nil
		case x.EsCodigo(s):
			suyos = append(suyos, x)
		case len(s) >= 8 && strings.HasPrefix(s, "0x") && strings.HasPrefix(x.ID, strings.ToLower(s)):
			son = append(son, x)
		}
	}
	switch {
	case len(suyos) == 1:
		return suyos[0], nil
	case len(suyos) > 1:
		return r, malUso("con ese código hay ordenadores en varios países: añade cuál, como en %s-%s", suyos[0].Codigo(), suyos[0].Pais)
	case len(son) == 1 && seVe:
		return son[0], nil
	case len(son) == 1:
		return r, malUso("ese código está a medias, y otro podría empezar igual. El de %s es %s", son[0].Nombre, son[0].Codigo())
	case seVe:
		return r, fmt.Errorf("no sé quién es «%s»: escribe su número de la lista o su código", s)
	}
	return r, fmt.Errorf("no sé quién es «%s», o ahora no lo conoce ninguna puerta: escribe su código como sale en «red responsables»", s)
}

func correrResponsables(ctx context.Context, args []string) error {
	que := "ver"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		que, args = args[0], args[1:]
	}
	op := opciones("responsables " + que)
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos, donde se recuerda a quién has elegido")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas)")
	enJSON := op.Bool("json", false, "con «ver»: para otros programas")
	todos := op.Bool("todos", false, "con «ver»: también los que ahora no contestan")
	si := op.Bool("si", false, "con «elegir» y su código: sin preguntar")
	s, err := leerMezcladas(op, args)
	if err != nil {
		return err
	}
	if len(s) > 1 || len(s) == 1 && que != "elegir" || len(s) == 0 && que == "elegir" {
		return malUso("se escribe así: red responsables ver, red responsables elegir 2 o red responsables olvidar")
	}
	red, _, g, err := abrirGuia(*rutaRed, *datos, *puerta)
	if err != nil {
		return err
	}
	switch que {
	case "olvidar":
		if _, err := g.Elegir(""); err != nil {
			return err
		}
		if len(red.Contestadores) > 0 {
			fmt.Printf("Hecho. Mientras no elijas a otro, se te propone el que viene en el programa: %s.\n", red.Contestadores[0].Responsable)
			return nil
		}
		fmt.Println("Hecho. Ahora no hay nadie elegido.")
		return nil
	case "ver", "elegir":
	default:
		return malUso("no conozco «responsables %s»: puede ser ver, elegir u olvidar", que)
	}
	mal := g.Mirar(ctx)
	l := g.Responsables()
	if que == "ver" {
		if *enJSON {
			b, err := json.MarshalIndent(g.Vista(), "", " ")
			if err != nil {
				return err
			}
			fmt.Println(string(b))
			return mal
		}
		if mal != nil {
			fmt.Printf("%s: enseño lo último que supe.\n", mayusculaInicial(mal.Error()))
		}
		if contarResponsables(l, *todos) {
			fmt.Println(conMiOrden("\nPara elegir: red responsables elegir NÚMERO"))
		}
		return nil
	}
	r, err := cualEs(l, s[0], !*si)
	if err != nil {
		return err
	}
	fmt.Println(lineaDeResponsable(r))
	if r.Parecido {
		fmt.Println(avisoParecido)
	}
	if !*si {
		if err := preguntarSi(avisoLee + " ¿Le envío tus preguntas a partir de ahora?"); err != nil {
			return err
		}
	}
	if _, err := g.Elegir(r.ID); err != nil {
		return err
	}
	fmt.Printf("Hecho: desde ahora contesta %s. Si algún día no contesta, te lo diré; nunca pasaré tus preguntas a otro sin que tú lo elijas.\n", r.Nombre)
	return nil
}

func mayusculaInicial(s string) string {
	for i, c := range s {
		return strings.ToUpper(string(c)) + s[i+len(string(c)):]
	}
	return s
}

// abrirGuia prepara lo que necesitan las órdenes de quien pregunta.
func abrirGuia(rutaRed, datos, puerta string) (red perfil.Red, dir string, g *contestadores.Guia, err error) {
	if red, err = abrirRed(rutaRed); err != nil {
		return
	}
	if dir, err = carpetaDatos(datos); err != nil {
		return
	}
	otras := porComas(puerta)
	for i, u := range otras {
		if otras[i], err = enlace.LimpiarPuerta(u, red.Perfil.Nombre == "local"); err != nil {
			return red, dir, nil, malUso("--puerta: %v", err)
		}
	}
	g = guiaDe(red, dir, slog.Default())
	g.Apuntar(otras)
	return
}

// elegirAhora enseña quién hay y pide a la persona que elija. Sin nadie delante de la pantalla no elige: lo dice.
func elegirAhora(g *contestadores.Guia) (r contestadores.Responsable, err error) {
	l := g.Responsables()
	if !contarResponsables(l, false) {
		return r, cliente.ErrSinEquipos
	}
	if !cartera.EsPantalla(os.Stdin) {
		return r, errors.New("elige antes quién quieres que conteste: red responsables elegir NÚMERO")
	}
	fmt.Print("\n¿Quién quieres que conteste? Escribe su número: ")
	s, err := cartera.LeerLinea(os.Stdin)
	if err != nil {
		return r, err
	}
	if r, err = cualEs(l, strings.TrimSpace(s), true); err != nil { // el número es de la lista que tiene delante
		return r, err
	}
	return g.Elegir(r.ID)
}

// correrPreguntar hace una pregunta suelta. La primera vez pide elegir quién contesta.
func correrPreguntar(ctx context.Context, args []string) error {
	op := opciones("preguntar")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas)")
	quien := op.String("responsable", "", "quién contesta solo esta vez: su código, como sale en «red responsables», o el nombre que viene en el programa. Vacío = el que hayas elegido")
	fichas := op.Int("fichas", tipos.MaxFichas, "largo máximo de la respuesta")
	pagar := op.Bool("pagar", false, "gasta tus monedas recargadas para que la pregunta pase antes en la cola. Quien contesta sabrá qué cartera la hace")
	ajenas := op.Bool("solo-puertas-ajenas", false, "si solo se llega a quien contesta por una puerta suya, no preguntar: sabría también desde qué conexión a internet lo haces")
	enJSON := op.Bool("json", false, "escribe la respuesta y quién la ha dado para otros programas")
	s, err := leerMezcladas(op, args)
	if err != nil {
		return err
	}
	texto := strings.TrimSpace(strings.Join(s, " "))
	if texto == "" {
		return malUso("falta la pregunta: red preguntar «¿Por qué el cielo es azul?»")
	}
	red, dir, g, err := abrirGuia(*rutaRed, *datos, *puerta)
	if err != nil {
		return err
	}
	if err := g.Mirar(ctx); err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	id := *quien
	switch {
	case id != "":
		r, err := cualEs(g.Responsables(), id, false)
		if err != nil {
			return err
		}
		id = r.ID
	case g.HaElegido() == nil:
		r, err := elegirAhora(g)
		if err != nil {
			return err
		}
		id = r.ID
	}
	c, err := cliente.Con(red, g)
	if err != nil {
		return err
	}
	o := cliente.Opciones{MaxFichas: *fichas, Responsable: id, SoloAjenas: *ajenas, Avisar: func(e cliente.Estado) {
		if s := map[string]string{"cola": fmt.Sprintf("En la cola: faltan unos %d segundos.", e.Segundos), "sin_pagar": "Va sin pagar: " + e.Detalle, "puerta_suya": "OJO: " + e.Detalle}[e.Paso]; s != "" {
			fmt.Fprintln(os.Stderr, s)
		}
	}}
	if *pagar {
		if o.Pagar, err = pagadorDe(dir, red); err != nil {
			return err
		}
		o.Pagar.ConPuertas(g.Puertas)
		defer o.Pagar.Esperar(30 * time.Second)
	}
	var b strings.Builder
	r, err := c.Preguntar(ctx, []motor.Mensaje{{Rol: "usuario", Texto: texto}}, o, func(t string) {
		b.WriteString(t)
		if !*enJSON {
			fmt.Print(t)
		}
	})
	if *enJSON {
		j := map[string]any{"texto": b.String(), "responsable": r.Responsable, "contacto": r.Contacto, "pais": r.Pais, "nodo": r.Nodo, "id": r.ID, "fichas": r.Fichas, "modelo": r.Modelo, "pagadas": r.Pagadas, "leida_por": r.Equipos}
		if err != nil {
			var f *cliente.Fallo
			j["error"] = err.Error()
			if errors.As(err, &f) {
				j["otros"], j["hay_que_elegir"] = f.Otros, errors.Is(err, cliente.ErrElegir)
			}
		}
		x, _ := json.Marshal(j)
		fmt.Println(string(x))
		return err
	}
	if b.Len() > 0 {
		cual := ""
		if len(r.Modelo) == 64 {
			cual = fmt.Sprintf(" (manifiesto %.12s…)", r.Modelo)
		}
		fmt.Printf("\n\nEscrito por una IA%s. Contestó un ordenador de %s (%s, %s).\n", cual, r.Responsable, r.Contacto, r.Pais)
	}
	return err
}
