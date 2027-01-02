package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"colmena/interno/app"
	"colmena/interno/cartera"
	"colmena/interno/descarga"
	"colmena/interno/motor"
	"colmena/interno/nodo"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

func init() {
	ordenes["nodo"] = orden{"ayuda a la red con este ordenador, sin ventanas", correrNodo}
}

func correrNodo(ctx context.Context, args []string) error {
	op := opciones("nodo")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	datos := op.String("datos", "", "carpeta de datos (cartera, modelo y pruebas del trabajo)")
	huecos := op.Int("huecos", 0, "tareas por turno, de 1 a 64; 0 = las que quepan según la velocidad")
	modelo := op.String("manifiesto", "", "fichero con el manifiesto del modelo, si no lo dan las puertas")
	cada := op.Duration("estado", time.Minute, "cada cuánto escribir una línea con el estado; 0 = nunca")
	detalle := op.Bool("detalle", false, "escribe también los detalles técnicos")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	if *huecos < 0 || *huecos > tipos.MaxHuecos {
		return malUso("--huecos debe estar entre 0 y %d", tipos.MaxHuecos)
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	dir, err := carpetaDatos(*datos)
	if err != nil {
		return err
	}
	k, err := carteraDeTerminal(dir)
	if err != nil {
		return err
	}
	firma, err := cartera.FirmarCuenta(k.ClaveCuenta(), k.Nodo())
	if err != nil {
		return err
	}
	x, err := k.ClaveX()
	if err != nil {
		return err
	}
	nivel := slog.LevelInfo
	if *detalle {
		nivel = slog.LevelDebug
	}
	reg := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: nivel}))
	fmt.Printf("Este ordenador: %s\nCuenta donde se cobra: %s\n%s\n", sobre.Dir(k.Nodo()), sobre.Dir(k.Cuenta()), red.Perfil.Aviso)

	red = conMasPuertas(ctx, red, guiaDe(red, dir, reg)) // aunque no quede ninguna de red.json
	c := nodo.Config{Red: red, Datos: dir, Clave: k.ClaveNodo(), Cuenta: sobre.Dir(k.Cuenta()), FirmaCuenta: firma, ClaveX: x, Registro: reg,
		Vigencias: seguirModelos(ctx, red, dir, reg)}
	go adelantar(ctx, c.Vigencias, red, dir, 0, nil, reg)
	avisaListo("Empieza.")
	return siempre(ctx, func() error { return unModelo(ctx, c, *modelo, *huecos, *cada) }, 10*time.Second, reg)
}

// siempre sigue trabajando aunque la red cambie de IA. Si la nueva no se puede bajar o abrir todavía, lo vuelve a intentar: la red puede tardar en tenerla en todas partes. Si lo que falla es lo primero
// que se intenta, lo dice y acaba: algo le falta a este ordenador.
func siempre(ctx context.Context, una func() error, empieza time.Duration, reg *slog.Logger) error {
	cambio, espera := false, empieza
	for f := (freno{}); ; {
		switch err := una(); {
		case errors.Is(err, nodo.ErrOtroModelo):
			cambio, espera = true, empieza
			reg.Info("la red usa ya otra IA: la abro y sigo")
			f.esperar(ctx)
		case err == nil || ctx.Err() != nil || !cambio:
			return err
		default:
			reg.Error("todavía no puedo trabajar con la IA que usa ahora la red; lo vuelvo a intentar", "error", err, "reintento", espera.String())
			if !dormir(ctx, espera) {
				return nil
			}
			espera = min(2*espera, 10*time.Minute)
		}
	}
}

// freno para no insistir sin parar: si la IA que se acaba de abrir tampoco es la que usa la red, cada vez se espera más.
type freno struct {
	antes  time.Time
	espera time.Duration
}

func (f *freno) esperar(ctx context.Context) {
	if time.Since(f.antes) > 2*time.Minute {
		f.espera = 0
	} else {
		f.espera = min(max(2*f.espera, time.Second), time.Minute)
		select {
		case <-ctx.Done():
		case <-time.After(f.espera):
		}
	}
	f.antes = time.Now()
}

// unModelo ayuda a la red con la IA que usa ahora, hasta que pase a usar otra.
func unModelo(ctx context.Context, c nodo.Config, modelo string, huecos int, cada time.Duration) error {
	v := c.Vigencias.DeAhora()
	red := redCon(c.Red, v)
	c.Huecos = max(huecos, 1)
	var err error
	if c.SinIA, err = noPuede(ctx, c.Vigencias, v, c.Red, c.Datos); err != nil {
		return err
	}
	if c.SinIA == "" {
		m, man, err := abrirMotorDeRed(ctx, c.Datos, modelo, red, func(s string) { c.Registro.Info(s) }, nil)
		if err != nil {
			return err
		}
		defer m.Cerrar()
		if c.Motor = m; huecos == 0 {
			if c.Huecos, err = huecosPosibles(ctx, c.Datos, red, m, man); err != nil {
				return err
			}
			if c.Huecos == 0 {
				return errors.New("este ordenador va demasiado justo para terminar una tarea dentro de su turno; puedes forzarlo con --huecos 1")
			}
			c.Registro.Info("tareas por turno según la velocidad medida", "huecos", c.Huecos)
		}
	} else {
		c.Registro.Warn(c.SinIA)
	}
	n, err := nodo.Nuevo(c)
	if err != nil {
		return err
	}
	if cada > 0 {
		ctx, fin := context.WithCancel(ctx)
		defer fin()
		go contarEstado(ctx, n, cada)
	}
	return n.Correr(ctx)
}

func contarEstado(ctx context.Context, n *nodo.Nodo, cada time.Duration) {
	t := time.NewTicker(cada)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l := lineaDeEstado(n.Estado())
			fmt.Println(l)
			avisaListo(l)
		}
	}
}

// lineaDeEstado cuenta en una línea cómo va el día. Lo entregado no cuenta todavía: antes lo comprueban otros.
func lineaDeEstado(e nodo.Estado) string {
	s := e.Detalle
	if e.Aviso != "" {
		s += " " + e.Aviso
	}
	return fmt.Sprintf("%s Entregado hoy, pendiente de comprobar: %d tareas, %d repasos, %d fichas. Por entregar: %d.",
		s, e.Hoy.Tareas, e.Hoy.Repasos, e.Hoy.Fichas, e.Pendientes)
}

func abrirMotorDeRed(ctx context.Context, dir, manifiesto string, red perfil.Red, aviso func(string), dentro [][]byte) (motor.Motor, tipos.Manifiesto, error) {
	abrir, man, err := prepararIA(ctx, dir, manifiesto, red, aviso, dentro)
	if err != nil {
		return nil, man, err
	}
	m, err := abrir(ctx)
	return m, man, err
}

// prepararIA baja lo que falte de la IA que pide la red y da la forma de abrirla. dentro son manifiestos que ya se tienen. El modelo
// de mentira solo existe en los programas compilados para pruebas.
func prepararIA(ctx context.Context, dir, manifiesto string, red perfil.Red, aviso func(string), dentro [][]byte) (func(context.Context) (motor.Motor, error), tipos.Manifiesto, error) {
	ia, err := iaLocal(dir, manifiesto, &red, aviso)
	if err != nil {
		return nil, tipos.Manifiesto{}, err
	}
	ia.Dentro = append(ia.Dentro, dentro...)
	if manifiesto != "" {
		ia.Sha = red.Manifiesto // aunque se dé un fichero, solo vale el de la red
	}
	if red.Perfil.Nombre == "local" { // solo en la red de pruebas puede haber un modelo de mentira
		if man, e := manifiestoCrudo(ctx, dir, red, dentro); e == nil && man.Motor == "falso" { // no trae ni nombre ni tamaño
			aviso("AVISO: modelo de mentira, solo para pruebas.")
			if man.Parche == nil {
				return func(context.Context) (motor.Motor, error) { return motor.FalsoDe(man.Modelo.Sha256, "") }, man, nil
			}
			ruta, err := ia.Parche(ctx, man, nil) // lo que se le suma sí es de verdad
			return func(ctx context.Context) (motor.Motor, error) {
				if err := descarga.Comprobar(ctx, ruta, man.Parche.Sha256, man.Parche.Bytes); err != nil {
					return nil, err
				}
				return motor.FalsoDe(man.Modelo.Sha256, man.Parche.Huella())
			}, man, err
		}
	}
	man, _, err := ia.Manifiesto(ctx)
	if err != nil {
		return nil, man, err
	}
	if man.Motor == "falso" {
		return nil, man, errors.New("el modelo de mentira solo vale en la red de pruebas")
	}
	ultimo := time.Time{}
	err = ia.Bajar(ctx, func(que string, hechos, total int64) {
		if time.Since(ultimo) > 10*time.Second && total > 0 {
			ultimo = time.Now()
			aviso(fmt.Sprintf("%s la IA: %d %%", map[string]string{"bajando": "Bajando", "comprobando": "Comprobando"}[que], hechos*100/total))
		}
	})
	if err != nil {
		return nil, man, err
	}
	return func(ctx context.Context) (motor.Motor, error) {
		m, err := ia.Abrir(ctx)
		if err != nil {
			return nil, err
		}
		if err := autoprueba(ctx, dir, m, man, aviso); err != nil {
			m.Cerrar()
			return nil, err
		}
		return m, nil
	}, man, nil
}

// pruebaPasada recuerda que este ordenador ya demostró calcular bien con este motor y este modelo. Se
// repite cada semana y siempre que cambie algo: la prueba tarda y nadie debe esperarla en cada arranque.
type pruebaPasada struct {
	Motor, Modelo, Parche, Clase string
	Unix                         int64
}

func autoprueba(ctx context.Context, dir string, m motor.Motor, man tipos.Manifiesto, aviso func(string)) error {
	if !motor.TieneReferencias(man) {
		return nil
	}
	i := m.Info()
	hoy := pruebaPasada{i.Motor, i.Modelo, i.Parche, i.Clase, time.Now().Unix()}
	ruta := filepath.Join(dir, "autoprueba-"+i.Modelo[:min(12, len(i.Modelo))]+".json") // una por modelo: un árbitro puede ir cambiando
	var v pruebaPasada
	if b, err := os.ReadFile(ruta); err == nil && json.Unmarshal(b, &v) == nil {
		edad := hoy.Unix - v.Unix
		if v.Unix = hoy.Unix; v == hoy && edad >= 0 && edad < 7*86400 {
			return nil
		}
	}
	aviso("Compruebo que este ordenador calcula bien…")
	r, err := motor.Autoprueba(ctx, m, man)
	if err != nil {
		return err
	}
	if !r.Bien {
		return fmt.Errorf("este ordenador no da las mismas cuentas que los demás (desviación %d milésimas); no debe trabajar para la red", r.R)
	}
	aviso(fmt.Sprintf("Calcula bien: desviación %d milésimas en %.0f segundos.", r.R, r.Segundos))
	if b, err := json.Marshal(hoy); err == nil {
		_ = os.WriteFile(ruta, b, 0o600) // si no se puede guardar, solo se repetirá la próxima vez
	}
	return nil
}

func manifiestoCrudo(ctx context.Context, dir string, red perfil.Red, dentro [][]byte) (man tipos.Manifiesto, err error) {
	var b []byte
	for _, x := range dentro {
		if sobre.ID(x) == strings.ToLower(red.Manifiesto) {
			b = x
		}
	}
	if b == nil {
		if b, err = app.FicheroPorResumen(ctx, dir, red.Puertas, red.Manifiesto); err != nil {
			return man, err
		}
	}
	return man, json.Unmarshal(b, &man)
}

// huecosPosibles mide la velocidad de verdad y calcula cuántas tareas caben en un turno.
func huecosPosibles(ctx context.Context, dir string, red perfil.Red, m motor.Motor, man tipos.Manifiesto) (int, error) {
	c, err := leerCampana(ctx, dir, &red)
	if err != nil {
		return 0, err
	}
	fmt.Println("Mido lo rápido que va este ordenador (unos 20 segundos)…")
	v, err := motor.MedirVelocidad(ctx, m, man, 20*time.Second)
	if err != nil {
		return 0, err
	}
	return v.HuecosRecomendados(motor.Carga{SegundosTurno: int64(red.Perfil.RondasTurno) * 3, Intentos: c.Intentos, MaxFichas: c.MaxFichas}), nil
}
