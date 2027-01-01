package main

// Nacer sin dueño: los nueve primeros puestos salen de un sorteo público entre quienes ya han trabajado (interno/nacer). Aquí están sus tres órdenes. Quien quiere uno se presenta, cualquiera hace el
// sorteo y a cualquiera le sale igual, y quien ha salido lo acepta con su firma. Con eso crea los contratos «red desplegar --aceptan».

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/carreras"
	"colmena/interno/cuidador"
	"colmena/interno/libro"
	"colmena/interno/nacer"
	"colmena/interno/perfil"
	"colmena/interno/premios"
	"colmena/interno/puerta"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// Ficheros que deja un sorteo en su carpeta.
const (
	ficheroUnidades   = "unidades.json"
	ficheroLista      = "lista.json"
	ficheroNacimiento = "nacimiento.json"
	ficheroAsientos   = "asientos.txt"
	ficheroAceptan    = "aceptaciones.json"
)

// --- Presentarse ---

// horaDeQuienSePresenta es la de este ordenador. Solo en las pruebas va atrasada (atraso_pruebas.go).
var horaDeQuienSePresenta = time.Now

func sillaPresentarse(ctx context.Context, args []string) error {
	op := opciones("silla presentarse")
	datos := op.String("datos", "", "carpeta de datos con tu cartera")
	rutaRegla := op.String("regla", "", "fichero con las reglas del sorteo, tal como se ha publicado")
	dir := op.String("url", "", "dirección del servidor en el que llevarías el puesto, p. ej. https://1-2-3-4.sslip.io. Con --servir puede faltar: es la de este ordenador")
	servir := op.Bool("servir", false, "además, enseña tu candidatura desde este ordenador hasta que lo pares: es lo que prueba que el servidor es tuyo y que contesta. Necesita los puertos 80 y 443")
	escucha := op.String("escucha", "", "con --servir: dirección:puerto de esta máquina sin cifrar, si el certificado lo pone otro programa")
	if err := leer(op, args); err != nil {
		return err
	}
	switch {
	case op.NArg() > 0:
		return malUso("sobra «%s»", op.Arg(0))
	case *rutaRegla == "":
		return malUso("falta --regla: el fichero con las reglas del sorteo")
	case *escucha != "" && !*servir:
		return malUso("--escucha va con --servir")
	}
	b, err := os.ReadFile(*rutaRegla)
	if err != nil {
		return err
	}
	r, err := nacer.LeerRegla(b)
	if err != nil {
		return err
	}
	if *dir == "" && *servir {
		ip, err := cuidador.IPPublica()
		if err != nil {
			return fmt.Errorf("no sé con qué dirección se llega a este ordenador (%w): dila con --url", err)
		}
		*dir = "https://" + cuidador.NombreIP(ip)
	}
	u, err := enlace.LimpiarPuerta(*dir, r.Local())
	if err != nil {
		return malUso("--url: %v", err)
	}
	carpeta, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	w, err := opCartera{datos: &carpeta}.abrir()
	if err != nil {
		return err
	}
	if p, err := leerPapeles(carpeta); err == nil && es(p, r, u, sobre.Dir(w.Cuenta())) {
		fmt.Println("Ya te habías presentado con esta cuenta y este servidor: tu candidatura sigue valiendo.")
	} else {
		ahora := horaDeQuienSePresenta()
		if ahora.Unix() >= r.Corte {
			return fmt.Errorf("llegas tarde: las candidaturas se cerraron el %s", fechaCorta(r.Corte))
		}
		s, err := nacer.Presentarse(w, r, u, ahora.UnixMilli())
		if err != nil {
			return err
		}
		if err := escribirJSON(filepath.Join(carpeta, nacer.Fichero), nacer.Papeles{Candidatura: s}); err != nil {
			return err
		}
	}
	fmt.Printf(`Candidatura de la cuenta %s, firmada en %s.
Llevarías el puesto en %s. Ese servidor tiene que estar encendido y enseñarla en %s%s cuando se cierre la lista, y otra vez cuando se cree la red.
Se cierra el %s. El sorteo es con el azar público de %s.
`, sobre.Dir(w.Cuenta()), filepath.Join(carpeta, nacer.Fichero), u, u, nacer.Ruta, fechaCorta(r.Corte), fechaCorta(azar.Instante(r.Ronda())))
	if !*servir {
		fmt.Println("Para enseñarla: repite la orden con --servir, o ten encendido un «red servidor» con esta cartera.")
		return nil
	}
	return servirPapeles(ctx, carpeta, u, *escucha)
}

// es dice si unos papeles son los de esa cuenta, para ese sorteo y con ese servidor.
func es(p nacer.Papeles, r nacer.Regla, url, cuenta string) bool {
	c, _, err := nacer.AbrirCandidatura(p.Candidatura)
	return err == nil && c.Regla == r.ID() && c.URL == url && c.Cuenta == cuenta
}

func leerPapeles(carpeta string) (p nacer.Papeles, err error) {
	b, err := os.ReadFile(filepath.Join(carpeta, nacer.Fichero))
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(b, &p)
}

// darPapeles enseña lo que han firmado las carteras de este servidor. Es público: lo lee cualquiera que repita el sorteo. Un servidor, una cuenta: si hay varias, solo la primera.
func darPapeles(carteras []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		for _, d := range carteras {
			if p, err := leerPapeles(d); err == nil {
				json.NewEncoder(w).Encode(p)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":"no_hay","detalle":"En este servidor nadie se ha presentado a un puesto."}`)
	})
}

// servirPapeles los enseña mientras todavía no hay red. Cuando la haya, «red servidor» con la misma cartera hace esto y todo lo demás, con los mismos certificados.
func servirPapeles(ctx context.Context, carpeta, base, escucha string) error {
	m := http.NewServeMux()
	m.HandleFunc("GET /v1/salud", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") })
	m.Handle("GET "+nacer.Ruta, darPapeles([]string{carpeta}))
	reg := slog.New(slog.NewTextHandler(os.Stderr, nil))
	var l net.Listener
	var err error
	if escucha != "" {
		if h, _, e := net.SplitHostPort(escucha); e != nil || net.ParseIP(h) == nil || !net.ParseIP(h).IsLoopback() {
			return malUso("--escucha es dirección:puerto, y solo se admite en esta máquina (127.0.0.1)")
		}
		l, err = net.Listen("tcp", escucha)
	} else {
		x, _ := url.Parse(base)
		l, err = puerta.EscucharTLS(ctx, puerta.ConfigTLS{Dir: filepath.Join(carpeta, "certificados"), Nombres: []string{x.Hostname()}, HTTPS: ":443", HTTP: ":80", Registro: reg})
	}
	if err != nil {
		return err
	}
	s := puerta.Servidor(m, reg)
	go func() { <-ctx.Done(); s.Close() }()
	fmt.Println("Tu candidatura se ve en " + base + nacer.Ruta + ". Para dejar de enseñarla, Ctrl+C.")
	if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// --- Aceptar lo que ha tocado ---

// aceptarNacimiento firma que se acepta el puesto de un sorteo, cuando todavía no hay ninguna red.
func aceptarNacimiento(ruta, datos string, si bool) error {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	n, err := nacer.Leer(b)
	if err != nil {
		return err
	}
	carpeta, err := carpetaDatos(datos)
	if err != nil {
		return err
	}
	w, err := opCartera{datos: &carpeta}.abrir()
	if err != nil {
		return err
	}
	yo := sobre.Dir(w.Cuenta())
	i := slices.Index(n.Orden, yo)
	if i < 0 {
		if j := slices.IndexFunc(n.Datos.Fuera, func(x nacer.Descartado) bool { return x.Cuenta == yo }); j >= 0 {
			return fmt.Errorf("tu cuenta %s se quedó fuera del sorteo: %s", yo, n.Datos.Fuera[j].Por)
		}
		return fmt.Errorf("tu cuenta %s no está en ese sorteo", yo)
	}
	p, err := leerPapeles(carpeta)
	if err != nil {
		return fmt.Errorf("en %s no está la candidatura con la que te presentaste: %w", carpeta, err)
	}
	u := n.Datos.Candidatos[slices.IndexFunc(n.Datos.Candidatos, func(c nacer.Candidato) bool { return c.Cuenta == yo })].URL
	if i < tipos.NumPuestos {
		fmt.Printf("Te ha tocado el puesto %d de los nueve.\n", i+1)
	} else {
		fmt.Printf("Has quedado en el lugar %d. Solo entrarás si no aparece alguno de los que van delante.\n", i+1)
	}
	fmt.Printf(`Quien acepta un puesto:
  - tiene su servidor %s siempre encendido: con cuatro de los nueve apagados no se paga a nadie, y si pasa antes del primer pago esa moneda se queda parada para siempre;
  - paga las comisiones de la cadena de lo que firma, muy pequeñas: antes de encender el servidor con la red nueva pone unos 0,001 ETH de Arbitrum One en %s. Sin ellos no puede dar señal ni parar un pago falso;
  - es el único que tiene la llave de su puesto. Si la pierde, el puesto se queda callado.
`, u, yo)
	if !si {
		if err := preguntarSi("¿Lo aceptas?"); err != nil {
			return err
		}
	}
	s, err := nacer.Aceptar(w, n, u, time.Now().UnixMilli())
	if err != nil {
		return err
	}
	p.Aceptacion = &s
	if err := escribirJSON(filepath.Join(carpeta, nacer.Fichero), p); err != nil {
		return err
	}
	fmt.Printf("Aceptado y firmado. Tu servidor lo enseña en %s%s: no hace falta mandar nada a nadie.\n", u, nacer.Ruta)
	return nil
}

// --- El sorteo ---

func sillaSorteo(ctx context.Context, args []string) error {
	op := opciones("silla sorteo")
	rutaRegla := op.String("regla", "", "fichero con las reglas, tal como se publicó antes de empezar")
	candidaturas := op.String("candidaturas", "", "quién se presenta, separados por comas: direcciones de sus servidores, ficheros o carpetas con sus candidaturas")
	deCarreras := op.String("carreras", "", "carpetas con los registros de las carreras en las que se ha enseñado, separadas por comas: de ahí sale el trabajo de cada uno, con todas sus notas puestas otra vez")
	unidades := op.String("unidades", "", "en vez de --carreras: el fichero unidades.json con ese trabajo ya calculado")
	ensayo := op.String("ensayo", "", "red.json de la red de prueba en la que los ordenadores voluntarios de los candidatos han repasado trabajos")
	salida := op.String("salida", "", "carpeta donde se deja todo: unidades.json, lista.json, nacimiento.json y asientos.txt. Si ya hay una lista.json, no se cambia")
	datos := op.String("datos", "", "con --carreras: carpeta de datos, donde se queda el programa que las comprueba")
	if err := leer(op, args); err != nil {
		return err
	}
	switch {
	case op.NArg() > 0:
		return malUso("sobra «%s»", op.Arg(0))
	case *salida == "":
		return malUso("falta --salida")
	}
	if err := os.MkdirAll(*salida, 0o755); err != nil {
		return err
	}
	en := func(n string) string { return filepath.Join(*salida, n) }
	var l nacer.Lista
	b, err := os.ReadFile(en(ficheroLista))
	switch {
	case err == nil:
		if l, err = nacer.LeerLista(b); err != nil {
			return fmt.Errorf("%s: %w", en(ficheroLista), err)
		}
		fmt.Println("La lista ya estaba fijada: no la cambio.")
	case !errors.Is(err, os.ErrNotExist):
		return err
	default:
		if *rutaRegla == "" || *candidaturas == "" || (*deCarreras == "") == (*unidades == "") {
			return malUso("hacen falta --regla, --candidaturas y una de las dos, --carreras o --unidades")
		}
		trabajo := func(r nacer.Regla) (nacer.Trabajo, error) {
			if *unidades != "" {
				b, err := os.ReadFile(*unidades)
				if err != nil {
					return nacer.Trabajo{}, err
				}
				return nacer.LeerTrabajo(b)
			}
			carpeta, err := carpetaDatos(*datos)
			if err != nil {
				return nacer.Trabajo{}, err
			}
			traer, err := deEsaRed(*ensayo)
			if err != nil {
				return nacer.Trabajo{}, err
			}
			return trabajoDe(ctx, r, porComas(*deCarreras), carpeta, traer)
		}
		if l, err = fijarLista(ctx, *rutaRegla, porComas(*candidaturas), trabajo, *ensayo, *salida); err != nil {
			return err
		}
	}
	contarLista(l)
	r := l.Regla
	sale := azar.Instante(r.Ronda())
	fmt.Printf("Huella de la lista: %s\n", sobre.ID(l.Bytes()))
	if falta := time.Until(time.Unix(sale, 0)); falta > 2*time.Minute {
		fmt.Printf("El azar sale el %s (ronda %d de drand). Publica antes esa huella: así se ve que nadie ha tocado la lista después.\nLuego, repite la orden con --salida %s.\n", fechaCorta(sale), r.Ronda(), *salida)
		return nil
	}
	fuente, err := enlace.AbrirAzar(perfil.Red{Perfil: perfil.Perfil{Nombre: r.Perfil}, Azar: r.Azar})
	if err != nil {
		return err
	}
	v, err := fuente.Pedir(ctx, r.Ronda())
	if err != nil {
		return err
	}
	n, err := nacer.Sortear(l, v)
	if err != nil {
		return err
	}
	ps, _ := n.Sientan(func(string, string) error { return nil })
	if err := errors.Join(escribirBytes(en(ficheroNacimiento), n.Bytes()), escribirBytes(en(ficheroAsientos), nacer.Asientos(ps))); err != nil {
		return err
	}
	fmt.Printf("\nSorteado con la ronda %d de drand, del %s:\n", n.Ronda, fechaCorta(sale))
	for i, c := range n.Orden {
		que := fmt.Sprintf("puesto %d", i+1)
		if i >= tipos.NumPuestos {
			que = fmt.Sprintf("suplente %d", i+1-tipos.NumPuestos)
		}
		fmt.Printf("  %-12s %s\n", que, c)
	}
	if len(ps) < tipos.NumPuestos {
		return fmt.Errorf("hay %d candidatos y hacen falta nueve: con esto no puede nacer ninguna red", len(ps))
	}
	fmt.Printf(`
Está en %s. Su huella es %s.
Ahora cada uno, también los suplentes, lo acepta en su servidor: red silla aceptar --nacimiento nacimiento.json
Después se crean los contratos con los nueve primeros que hayan aceptado: red desplegar --aceptan %s …
`, en(ficheroNacimiento), n.ID(), *salida)
	return nil
}

// fijarLista mira a cada candidato y deja escrita la lista. Después ya no se toca.
func fijarLista(ctx context.Context, rutaRegla string, quienes []string, trabajo func(nacer.Regla) (nacer.Trabajo, error), ensayo, salida string) (l nacer.Lista, err error) {
	b, err := os.ReadFile(rutaRegla)
	if err != nil {
		return l, err
	}
	r, err := nacer.LeerRegla(b)
	if err != nil {
		return l, err
	}
	ahora := time.Now().Unix()
	if ahora < r.Corte {
		return l, fmt.Errorf("todavía no: la lista se cierra el %s", fechaCorta(r.Corte))
	}
	if sale := azar.Instante(r.Ronda()); ahora >= sale {
		fmt.Printf("AVISO: el azar de este sorteo salió el %s. Quien fija la lista ahora ya puede saber a quién le toca: solo vale si es la misma que se publicó antes.\n", fechaCorta(sale))
	}
	h := enlace.NuevoHTTP(r.Local())
	t, err := trabajo(r)
	if err == nil && ensayo != "" {
		t.Repasos, err = repasosDe(ctx, ensayo)
	}
	if err != nil {
		return l, err
	}
	b = t.Bytes()
	if err := escribirBytes(filepath.Join(salida, ficheroUnidades), b); err != nil {
		return l, err
	}
	ss, err := reunirCandidaturas(ctx, h, quienes)
	if err != nil {
		return l, err
	}
	if l, err = nacer.NuevaLista(r, b, ss, func(c nacer.Candidatura) error {
		p, err := pedirPapeles(ctx, h, c.URL)
		if err == nil && !es(p, r, c.URL, c.Cuenta) {
			err = errors.New("enseña la candidatura de otra cuenta")
		}
		return err
	}); err != nil {
		return l, err
	}
	return l, escribirBytes(filepath.Join(salida, ficheroLista), l.Bytes())
}

// pedirPapeles lee lo que enseña el servidor de un candidato. Prueba tres veces: un corte de un momento no deja a nadie fuera.
func pedirPapeles(ctx context.Context, h *http.Client, base string) (p nacer.Papeles, err error) {
	for i := range 3 {
		if i > 0 {
			select {
			case <-ctx.Done():
				return p, ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		c, fin := context.WithTimeout(ctx, 15*time.Second)
		_, err = enlace.Pedir(c, h, http.MethodGet, base+nacer.Ruta, nil, &p, 16<<10)
		if fin(); err == nil {
			return p, nil
		}
	}
	return p, err
}

// reunirCandidaturas las lee de donde estén: el servidor de cada uno, un fichero o una carpeta.
func reunirCandidaturas(ctx context.Context, h *http.Client, de []string) (l []tipos.Sobre, err error) {
	for _, x := range de {
		if strings.HasPrefix(x, "http://") || strings.HasPrefix(x, "https://") {
			p, err := pedirPapeles(ctx, h, strings.TrimRight(x, "/"))
			if err != nil {
				fmt.Printf("  %s no enseña ninguna candidatura: %v\n", x, err)
				continue
			}
			l = append(l, p.Candidatura)
			continue
		}
		fs := []string{x}
		if esCarpeta(x) {
			fs, _ = filepath.Glob(filepath.Join(x, "*.json"))
		}
		for _, f := range fs {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			var p nacer.Papeles
			if json.Unmarshal(b, &p) != nil || p.Candidatura.F == "" {
				fmt.Printf("  %s no es una candidatura\n", f)
				continue
			}
			l = append(l, p.Candidatura)
		}
	}
	return l, nil
}

func contarLista(l nacer.Lista) {
	var total, mayor int64
	for _, c := range l.Candidatos {
		total, mayor = total+c.Unidades/1000, max(mayor, c.Unidades/1000)
	}
	fmt.Printf("Entran en el sorteo %d cuentas", len(l.Candidatos))
	if total > 0 {
		fmt.Printf("; la que más ha enseñado tiene el %d %% de las papeletas", 100*mayor/total)
	}
	fmt.Println(". Una misma persona puede tener varias: no hay forma de saberlo.")
	for _, x := range l.Fuera {
		fmt.Printf("  fuera %s (%s): %s\n", x.Cuenta, x.URL, x.Por)
	}
}

// trabajoDe cuenta lo que enseñó cada cuenta en cada semana de las que valen, con los registros de las carreras. Antes el programa de la carrera comprueba firmas, sorteos y repasos, y vuelve a poner todas las notas.
// traer da el fichero de una IA que no venga en el programa.
func trabajoDe(ctx context.Context, r nacer.Regla, carpetas []string, donde string, traer vigencias.Traer) (nacer.Trabajo, error) {
	t := nacer.Trabajo{V: 1, Repasos: map[string]int64{}}
	for range r.Tramos() {
		t.Semanas = append(t.Semanas, map[string]int64{})
	}
	comprobar := carreras.ConPython(func(ctx context.Context) (carreras.Entorno, error) {
		return entornoPython(ctx, conSuReloj(r), donde, traer)
	})
	vistas := map[string]bool{}
	for _, d := range carpetas {
		// El programa que las comprueba trabaja en otra carpeta: con una dirección relativa no las encontraría.
		d, err := filepath.Abs(d)
		if err != nil {
			return t, err
		}
		x, err := premios.Abrir(d, "")
		if err != nil {
			return t, fmt.Errorf("%s: %w", d, err)
		}
		if r.Receta != "" && x.Conf.Receta != r.Receta {
			return t, fmt.Errorf("la carrera de %s no se enseña con la receta que dicen las reglas: no cuenta", d)
		}
		if quien, _, ok := x.Abrio(); len(r.Abren) > 0 && (!ok || !slices.Contains(r.Abren, sobre.Dir(quien))) {
			return t, fmt.Errorf("la carrera de %s no la abrió nadie de los que dicen las reglas: no cuenta", d)
		}
		if vistas[x.Conf.ID] {
			return t, fmt.Errorf("la carrera de %s está dos veces", d)
		}
		vistas[x.Conf.ID] = true
		ultimo := x.Ultimo()
		x = x.Antes(1000 * r.Corte)
		for i, s := range r.Tramos() {
			desde, hasta := 1000*s[0], 1000*s[1]
			if !x.Tiene(desde, hasta) {
				continue
			}
			fmt.Printf("Compruebo la carrera %.12s… en la semana %d: puede tardar\n", x.Conf.ID, i+1)
			dice, err := comprobar(ctx, d, desde, hasta)
			if err != nil {
				return t, fmt.Errorf("la carrera de %s: %w", d, err)
			}
			if dice.Carrera != x.Conf.ID || dice.Ultimo != ultimo {
				return t, fmt.Errorf("la carrera de %s ha cambiado mientras se comprobaba: copia antes la carpeta", d)
			}
			falsas := map[string]bool{}
			for _, m := range dice.Malas {
				falsas[m.Nombre] = true
			}
			u, err := x.Unidades(desde, hasta, func(n string) bool { return falsas[n] }, func(common.Address) bool { return true })
			if err != nil {
				return t, fmt.Errorf("la carrera de %s: %w", d, err)
			}
			for c, n := range u {
				t.Semanas[i][sobre.Dir(c)] += n
			}
		}
	}
	return t, nil
}

// conSuReloj es una red con las semanas de esas reglas. Lo que practica una carrera sale de lo que se acertó en la anterior hasta un día antes de acabar su semana: con otro reloj sale otra lista, y todas menos la
// primera parecerían malas. Pasó el 31-12-2026, al probar el sorteo con carreras de verdad.
func conSuReloj(r nacer.Regla) perfil.Red {
	x := perfil.Red{Perfil: perfil.Perfiles[r.Perfil], Azar: r.Azar, Contratos: perfil.Contratos{Genesis: r.Desde}}
	x.Perfil.Dia = r.Dia
	return x
}

// deEsaRed pide lo que no traiga este programa a las puertas de la red de prueba. Sin ella, no hay a quién.
func deEsaRed(ruta string) (vigencias.Traer, error) {
	if ruta == "" {
		return func(context.Context, string, string) ([]byte, error) {
			return nil, errors.New("este programa no lo trae; con --ensayo se lo pide a las puertas de esa red")
		}, nil
	}
	red, err := perfil.Leer(ruta)
	if err != nil {
		return nil, err
	}
	return vigencias.DePuertas(enlace.NuevoHTTP(red.Perfil.Nombre == "local"), func() []string { return red.Puertas }), nil
}

// repasosDe cuenta cuántos trabajos ajenos repasó bien el ordenador voluntario de cada cuenta en una red de prueba: los que cobraron en sus semanas pagadas. Las cuentas que enseña un puesto solo valen si
// dan la raíz que está en la cadena.
func repasosDe(ctx context.Context, ruta string) (map[string]int64, error) {
	red, err := perfil.Leer(ruta)
	if err != nil {
		return nil, err
	}
	c, err := cadena.Abrir(ctx, red, nil)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer los contratos de la red de prueba: %w", err)
	}
	proxima, err := c.ProximaEpoca(ctx)
	if err != nil {
		return nil, err
	}
	h, buenos := enlace.NuevoHTTP(red.Perfil.Nombre == "local"), map[string]int64{}
	for e := range proxima {
		raiz, err := c.Raiz(ctx, e)
		if err != nil {
			return nil, err
		}
		if raiz == ([32]byte{}) {
			continue
		}
		var t []byte
		for _, p := range red.Puestos {
			var b []byte
			if _, err := enlace.Pedir(ctx, h, http.MethodGet, strings.TrimRight(p.URL, "/")+"/v1/epocas/"+strconv.FormatUint(uint64(e), 10)+"/resumen", nil, &b, 64<<20); err != nil {
				continue
			}
			if x, err := libro.LeerResumen(b); err == nil && x.Epoca == e && x.Raiz() == raiz {
				t = b
				break
			}
		}
		if t == nil {
			return nil, fmt.Errorf("ningún puesto de la red de prueba enseña las cuentas de su semana %d", e)
		}
		for l := range strings.Lines(string(t)) {
			if x := strings.Fields(l); len(x) == 6 && x[0] == "d" && x[5] != "0" {
				buenos[x[3]]++
			}
		}
	}
	return buenos, nil
}

// --- Los nueve que han aceptado ---

// nacidos da los nueve primeros del sorteo de una carpeta que lo han aceptado y cuyo servidor contesta ahora, y guarda sus firmas al lado.
func nacidos(ctx context.Context, carpeta string) (n nacer.Nacimiento, puestos []perfil.Puesto, puertas []string, err error) {
	b, err := os.ReadFile(filepath.Join(carpeta, ficheroNacimiento))
	if err != nil {
		return n, nil, nil, err
	}
	if n, err = nacer.Leer(b); err != nil {
		return n, nil, nil, err
	}
	h := enlace.NuevoHTTP(n.Datos.Regla.Local())
	firmas := []tipos.Sobre{}
	ps, faltan := n.Sientan(func(cuenta, url string) error {
		p, err := pedirPapeles(ctx, h, url)
		if err != nil {
			return fmt.Errorf("su servidor no contesta: %w", err)
		}
		if p.Aceptacion == nil {
			return errors.New("no lo ha aceptado")
		}
		a, err := nacer.AbrirAceptacion(*p.Aceptacion)
		if err != nil {
			return err
		}
		if a.Cuenta != cuenta || a.URL != url || a.Nacimiento != n.ID() {
			return errors.New("lo que ha aceptado es otra cosa")
		}
		firmas = append(firmas, *p.Aceptacion)
		return nil
	})
	for _, x := range faltan {
		fmt.Printf("  no entra %s (%s): %s\n", x.Cuenta, x.URL, x.Por)
	}
	if len(ps) < tipos.NumPuestos {
		return n, nil, nil, fmt.Errorf("solo %d de los sorteados han aceptado y contestan; hacen falta nueve", len(ps))
	}
	for i, p := range ps {
		que := ""
		if p.Suplente {
			que = "  (suplente)"
		}
		fmt.Printf("  puesto %d: %s en %s%s\n", i+1, p.Cuenta, p.URL, que)
		puestos = append(puestos, perfil.Puesto{Dir: p.Cuenta, URL: fmt.Sprintf("%s/a%d", p.URL, i+1)})
		puertas = append(puertas, p.URL)
	}
	return n, puestos, puertas, errors.Join(escribirJSON(filepath.Join(carpeta, ficheroAceptan), firmas), escribirBytes(filepath.Join(carpeta, ficheroAsientos), nacer.Asientos(ps)))
}

// --- La primera señal ---

// sinSenal dice cuáles de los nueve primeros titulares no han dado ninguna señal desde que se crearon los contratos. Al crearlos, el contrato les apunta la hora a todos: solo cuenta lo que venga después.
func sinSenal(ctx context.Context, c interface {
	Cambios(context.Context) ([]cadena.CambioSilla, error)
	Asientos(context.Context) ([9]cadena.Asiento, error)
}) (faltan []int, err error) {
	cam, err := c.Cambios(ctx)
	if err != nil {
		return nil, err
	}
	l, err := c.Asientos(ctx)
	if err != nil {
		return nil, err
	}
	for i, a := range l {
		if a.Quien == cam[i].Quien && a.Vivo <= cam[i].Desde {
			faltan = append(faltan, i)
		}
	}
	return faltan, nil
}

// comprobarPresencia dice si los nueve de una red recién creada están de verdad. Si faltan cuatro antes del primer pago, esa moneda se queda parada para siempre, y no se puede arreglar: mejor no usarla.
func comprobarPresencia(ctx context.Context, ruta string) error {
	red, err := perfil.Leer(ruta)
	if err != nil {
		return err
	}
	c, err := cadena.Abrir(ctx, red, nil)
	if err != nil {
		return fmt.Errorf("no puedo leer los contratos: %w", err)
	}
	faltan, err := sinSenal(ctx, c)
	if err != nil {
		return fmt.Errorf("no puedo leer los puestos: %w", err)
	}
	for i, p := range red.Puestos {
		que := "ha dado señal"
		if slices.Contains(faltan, i) {
			que = "NO ha dado señal"
		}
		fmt.Printf("  puesto %d: %s %s\n", i+1, p.Dir, que)
	}
	if len(faltan) == 0 {
		fmt.Println("Los nueve han dado señal desde que se creó: esta red se puede usar.")
		return nil
	}
	plazo := "empezó el "
	if time.Now().Unix() < red.Contratos.Genesis {
		plazo = "tienen hasta el "
	}
	return fmt.Errorf("faltan %d de los nueve, y la red %s%s. No la uses mientras falte alguno: si no aparece, crea otra con el siguiente del sorteo", len(faltan), plazo, fechaCorta(red.Contratos.Genesis))
}
