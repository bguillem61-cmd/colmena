package ensenar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/cerrojo"
	"colmena/interno/premios"
	"colmena/interno/sobre"
)

// CarpetaMesas es donde guarda sus carreras quien lleva una mesa. No está dentro de Carpeta: borrar lo de enseñar no borra los registros.
func CarpetaMesas(datos string) string { return filepath.Join(datos, "mesas") }

// ConfigMesa de quien lleva una mesa. No hace falta tarjeta.
type ConfigMesa struct {
	Datos    string
	Firmante Firmante
	Buscador *Buscador // dónde está la carrera que se sigue
	URL      string    // cómo se llega a esta mesa desde fuera: http://IP:PUERTO
	Puerto   int       // en el que escucha aquí
	Crear    []string  // opciones de «mesa crear»: si las hay, la carrera la abre esta mesa y no sigue a ninguna
	Serie    *DeSerie  // lo que hace falta para abrirla sin esas opciones; si está, también la abre esta mesa

	Anunciar func(ctx context.Context, carrera string) error // da a conocer la mesa; nil = no se anuncia
	Cada     time.Duration                                   // cada cuánto se anuncia; 0 = diez minutos
	Dice     func(string)                                    // frases para la terminal
	Registro *log.Logger
	Prueba   *Prueba // solo para pruebas: otro Python
}

// LlevarMesa sigue una carrera abierta y la guarda entera, y si la mesa que manda se apaga puede relevarla. Al acabar una carrera la sigue
// enseñando hasta que haya otra en marcha. Vuelve cuando se cancela ctx.
func LlevarMesa(ctx context.Context, c ConfigMesa) error {
	if c.Registro == nil {
		c.Registro = log.New(io.Discard, "", 0)
	}
	if c.Dice == nil {
		c.Dice = func(string) {}
	}
	if c.Cada == 0 {
		c.Cada = 10 * time.Minute
	}
	if por := c.memoria(); por != "" {
		return errors.New(por)
	}
	soltar, err := c.tomar()
	if err != nil {
		return err
	}
	defer soltar()
	python, codigo, err := c.preparar(ctx)
	if err != nil {
		return err
	}
	for fallos := 0; ctx.Err() == nil; {
		empezo := time.Now()
		err := c.unaCarrera(ctx, python, codigo)
		if ctx.Err() != nil {
			break
		}
		var a *Averia
		espera := cadaBusqueda
		switch {
		case err == nil:
			fallos = 0
			continue
		case errors.Is(err, ErrNinguna):
			c.Dice("Ahora no encuentro ninguna carrera en marcha. Vuelvo a mirar dentro de un minuto.")
		case errors.As(err, &a) && a.Fija:
			return err
		default:
			if time.Since(empezo) > 10*time.Minute {
				fallos = 0
			}
			espera = esperas[min(fallos, len(esperas)-1)]
			fallos++
			c.Registro.Printf("fallo de la mesa: %v; se vuelve a intentar en %s", err, espera)
			c.Dice(fmt.Sprintf("%s Lo vuelvo a intentar en %s.", mayuscula(err.Error()), espera))
		}
		select {
		case <-time.After(espera):
		case <-ctx.Done():
		}
	}
	return ctx.Err()
}

// tomar la carpeta de las mesas: solo la usa un programa a la vez. Lo que hubiera quedado vivo de la vez anterior se mata.
func (c ConfigMesa) tomar() (soltar func(), err error) {
	if err := os.MkdirAll(CarpetaMesas(c.Datos), 0o700); err != nil {
		return nil, err
	}
	soltar, ocupado, err := cerrojo.Tomar(filepath.Join(CarpetaMesas(c.Datos), ficheroCerrojo))
	if ocupado {
		return nil, errors.New("ya hay una mesa abierta con esta carpeta de datos")
	}
	if err == nil {
		matarMarcados(c.marca())
	}
	return soltar, err
}

func (c ConfigMesa) preparar(ctx context.Context) (python, codigo string, err error) {
	if t := c.Prueba; c.minuscula() {
		if codigo = t.Codigo; codigo == "" {
			codigo, err = ponerCodigo(c.Datos)
		}
		return t.Python, codigo, err
	}
	var ultimo time.Time
	return ligeroCon(ctx, c.Datos, func(h, t int64) {
		if time.Since(ultimo) > 10*time.Second || h == t {
			ultimo = time.Now()
			c.Dice(Frase(Estado{Fase: Bajando, Progreso: &Progreso{Hechos: h, Total: t}}))
		}
	}, func(_, detalle string) { c.Dice(detalle) })
}

func (c ConfigMesa) abre() bool { return len(c.Crear) > 0 || c.Serie != nil }

// minuscula: es una prueba con un modelo de mentira, que no gasta nada.
func (c ConfigMesa) minuscula() bool { return c.Prueba != nil && c.Prueba.Python != "" }

func (c ConfigMesa) marca() string { return "RED_MESA_EN=" + CarpetaMesas(c.Datos) }

func (c ConfigMesa) entorno() []string {
	v := entornoLimpio([]string{"PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "PYTHONUTF8=1"})
	if c.Prueba != nil {
		v = append(v, c.Prueba.Env...)
	}
	return v
}

// unaCarrera lleva la que toque: la suya o la de otro.
func (c ConfigMesa) unaCarrera(ctx context.Context, python, codigo string) error {
	if por := c.disco(discoParaEmpezar); por != "" {
		return errors.New(por)
	}
	// Al acabar se sigue enseñando lo que se hizo hasta que haya otra en marcha.
	mira := time.Now()
	basta := func(m Mesa, acabada time.Duration) string {
		if acabada < 0 || c.abre() || time.Since(mira) < cadaBusqueda {
			return ""
		}
		mira = time.Now()
		if l, _, err := c.Buscador.Buscar(ctx); err == nil && l[0].Carrera != m.Carrera {
			return "Ha empezado otra carrera: paso a ella."
		}
		return ""
	}
	if !c.abre() && c.Buscador.Paga != nil { // y si hay dos a la vez, se sigue la que siguen los puestos
		alAcabar, visto := basta, time.Now()
		basta = func(m Mesa, acabada time.Duration) string {
			if acabada < 0 && time.Since(visto) > cadaVigia {
				if visto = time.Now(); c.Buscador.Mejor(ctx, m) != nil {
					return "Hay otra carrera en la que conviene estar: paso a ella."
				}
			}
			return alAcabar(m, acabada)
		}
	}
	if c.abre() {
		carpeta := filepath.Join(CarpetaMesas(c.Datos), carpetaPropia)
		if x, err := leerCarpeta(carpeta); err == nil && x.Fin { // la de la otra vez ya acabó: se guarda y se abre otra
			c.archivar()
		}
		if err := c.abrir(ctx, python, codigo, carpeta); err != nil {
			return err
		}
		if x, err := leerCarpeta(carpeta); err == nil {
			c.aligerarLasDemas(x.Carrera)
		}
		return c.llevar(ctx, python, codigo, carpeta, []string{"servir"}, basta)
	}
	mesas, _, err := c.Buscador.Buscar(ctx)
	if err != nil {
		return err
	}
	c.aligerarLasDemas(mesas[0].Carrera)
	return c.seguir(ctx, python, codigo, mesas, basta)
}

// seguir copia y comprueba la carrera de otras mesas.
func (c ConfigMesa) seguir(ctx context.Context, python, codigo string, mesas []Mesa, basta func(Mesa, time.Duration) string) error {
	carpeta := filepath.Join(CarpetaMesas(c.Datos), mesas[0].Carrera[:16])
	var urls []string
	for _, m := range mesas {
		if m.URL != "" && m.URL != c.URL { // a sí misma no se copia
			urls = append(urls, m.URL)
		}
	}
	if len(urls) == 0 {
		if _, err := os.Stat(filepath.Join(carpeta, "mesa.json")); err != nil {
			return ErrNinguna
		}
	}
	c.Dice(fmt.Sprintf("Sigo la carrera %s «%s», que va por el paso %d.", mesas[0].Carrera[:12], mesas[0].Nombre, mesas[0].Paso))
	que := []string{"seguir", "--carrera", mesas[0].Carrera}
	if len(urls) > 0 {
		que = append(que, "--de", strings.Join(urls, ","))
	}
	return c.llevar(ctx, python, codigo, carpeta, que, basta)
}

// llevar tiene abierta una mesa hasta que se cancela ctx, hasta que basta dice por qué hay que dejarla o hasta que falla. A basta se le da cómo va y
// cuánto hace que acabó la carrera, negativo si sigue en marcha.
func (c ConfigMesa) llevar(ctx context.Context, python, codigo, carpeta string, que []string, basta func(Mesa, time.Duration) string) error {
	args := append(append([]string{"-m", "enjambre.mesa"}, que...), "--carpeta", carpeta, "--puerto", strconv.Itoa(c.Puerto), "--url", c.URL,
		"--firma-por", descriptorFirma, "--estado-por", descriptorEstado)
	reg, err := abrirRegistroEn(filepath.Join(CarpetaMesas(c.Datos), "registro.txt"))
	if err != nil {
		return err
	}
	defer reg.Close()
	fmt.Fprintf(reg, "\n=== %s: %s\n", time.Now().UTC().Format(time.RFC3339), strings.Join(args, " "))
	var mu sync.Mutex
	var ultimoError string
	paso := -1
	p, err := lanzar(orden{Python: python, Carpeta: codigo, Args: args, Entorno: c.entorno(), Marca: c.marca(), Salida: reg, Firmante: c.Firmante, Suceso: func(s suceso) {
		mu.Lock()
		defer mu.Unlock()
		switch s.T {
		case "error":
			ultimoError = s.Texto
			c.Registro.Printf("dice la mesa: %s", s.Texto)
		case "cuenta":
			if s.Paso != paso {
				paso = s.Paso
				c.Dice(fmt.Sprintf("Paso %d copiado y comprobado.", paso))
			}
		}
	}})
	if err != nil {
		return fmt.Errorf("no arranca el Python que lleva la mesa: %w", err)
	}
	defer p.matar()
	p.apartar()
	aqui := fmt.Sprintf("http://127.0.0.1:%d", c.Puerto)
	var id string
	var acabo time.Time
	anuncio, mira := time.Now(), time.NewTicker(latidoMesa/10) // hasta que conteste, más a menudo: cuanto antes se anuncie, mejor
	defer mira.Stop()
	for {
		select {
		case <-p.fin:
			mu.Lock()
			t := ultimoError
			mu.Unlock()
			c.Registro.Printf("la mesa ha salido con %d", p.codigo)
			if t == "" {
				t = "la mesa se ha cerrado sola"
			}
			return errors.New(t)
		case <-ctx.Done():
			c.Dice("Cierro la mesa.")
			p.parar()
			return nil
		case <-mira.C:
		}
		if por := c.disco(discoParaSeguir); por != "" {
			c.Dice("Cierro la mesa para no dejar sin sitio a lo demás: " + por + ". Si mandaba, otra mesa toma el mando.")
			p.parar()
			return errors.New(por)
		}
		m, err := estaMesa(ctx, aqui)
		if err != nil {
			continue // aún está copiando la carrera
		}
		m.copia = true
		m.quienAbre(carpeta)
		if id == "" {
			id = m.Carrera
			mira.Reset(latidoMesa)
			c.Dice(fmt.Sprintf("Mesa abierta en el puerto %d: carrera %s, paso %d. Desde fuera se entra por %s", c.Puerto, id[:12], m.Paso, c.URL))
		}
		if c.Anunciar != nil && !m.Fin && time.Now().After(anuncio) {
			anuncio = time.Now().Add(c.Cada)
			if err := c.Anunciar(ctx, id); err != nil {
				anuncio = time.Now().Add(c.Cada / 10)
				c.Registro.Printf("no se ha podido anunciar la mesa: %v", err)
			}
		}
		acabada := time.Duration(-1)
		if m.Fin {
			if acabo.IsZero() {
				acabo = time.Now()
				c.Dice("La carrera ha acabado. Sigo enseñando sus registros y, si empieza otra, paso a ella.")
			}
			acabada = time.Since(acabo)
		}
		if por := basta(m, acabada); por != "" {
			c.Dice(por)
			p.parar()
			return nil
		}
	}
}

// leerCarpeta dice qué carrera hay guardada en una carpeta y por dónde iba.
func leerCarpeta(carpeta string) (m Mesa, err error) {
	b, err := os.ReadFile(filepath.Join(carpeta, "mesa.json"))
	if err != nil {
		return m, err
	}
	if err := m.leer(b); err != nil {
		return m, err
	}
	var e struct {
		Paso int  `json:"paso"`
		Fin  bool `json:"fin"`
	}
	if b, err = os.ReadFile(filepath.Join(carpeta, "estado.json")); err == nil {
		err = json.Unmarshal(b, &e)
		m.Paso, m.Fin = e.Paso, e.Fin
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil // recién abierta
	}
	if err == nil {
		m.copia = true
		m.quienAbre(carpeta)
	}
	return m, err
}

// quienAbre mira en lo guardado quién abrió de verdad la carrera: quien firmó su primer paso o, si aún no ha dado ninguno y es la que abrió este ordenador, él.
func (m *Mesa) quienAbre(carpeta string) {
	f, err := os.Open(filepath.Join(carpeta, premios.FApuntes))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && filepath.Base(carpeta) == carpetaPropia {
			m.Abre = m.Primera
		}
		return
	}
	defer f.Close()
	if e, err := premios.LeerSuelto(json.NewDecoder(io.LimitReader(f, 4<<20))); err == nil && e.Paso && e.Anterior == m.Carrera && strings.EqualFold(sobre.Dir(e.Quien), m.Primera) {
		m.Abre, m.Abrio = m.Primera, e.Ms
	}
}

// latidoMesa es cada cuánto se mira la mesa propia. Variable para poder probarlo.
var latidoMesa = 5 * time.Second

var deAqui = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}

func estaMesa(ctx context.Context, u string) (Mesa, error) {
	b := &Buscador{Local: true}
	b.unaVez.Do(func() { b.http = deAqui })
	return b.comoVa(ctx, u) // quién la abrió se mira en su carpeta
}

func abrirRegistroEn(ruta string) (*os.File, error) {
	if i, err := os.Stat(ruta); err == nil && i.Size() > maxRegistro {
		_ = os.Rename(ruta, ruta+".anterior")
	}
	return os.OpenFile(ruta, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// Carreras guardadas en este ordenador por quien lleva una mesa: sus carpetas, la más reciente la primera.
func Carreras(datos string) []string {
	l, _ := filepath.Glob(filepath.Join(CarpetaMesas(datos), "*", "mesa.json"))
	fecha := func(f string) int64 {
		if i, err := os.Stat(filepath.Join(filepath.Dir(f), "apuntes.jsonl")); err == nil {
			return i.ModTime().UnixNano()
		}
		return 0
	}
	slices.SortFunc(l, func(a, b string) int { return int(max(-1, min(1, fecha(b)-fecha(a)))) })
	for i := range l {
		l[i] = filepath.Dir(l[i])
	}
	return l
}
