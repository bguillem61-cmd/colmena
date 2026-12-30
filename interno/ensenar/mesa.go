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
	if err := os.MkdirAll(CarpetaMesas(c.Datos), 0o700); err != nil {
		return err
	}
	soltar, ocupado, err := cerrojo.Tomar(filepath.Join(CarpetaMesas(c.Datos), ficheroCerrojo))
	if ocupado {
		return errors.New("ya hay una mesa abierta con esta carpeta de datos")
	}
	if err != nil {
		return err
	}
	defer soltar()
	matarMarcados(c.marca())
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

func (c ConfigMesa) preparar(ctx context.Context) (python, codigo string, err error) {
	if t := c.Prueba; t != nil {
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

func (c ConfigMesa) marca() string { return "RED_MESA_EN=" + CarpetaMesas(c.Datos) }

func (c ConfigMesa) entorno() []string {
	v := entornoLimpio([]string{"PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "PYTHONUTF8=1"})
	if c.Prueba != nil {
		v = append(v, c.Prueba.Env...)
	}
	return v
}

// abrir crea la carrera de esta mesa, si no está ya creada en su carpeta. La cuenta que la abre es la que firma su primer paso.
func (c ConfigMesa) abrir(ctx context.Context, python, codigo, carpeta string) error {
	if _, err := os.Stat(filepath.Join(carpeta, "mesa.json")); err == nil {
		return nil
	}
	relevo, args := map[string]any{}, []string{"-s", "-m", "enjambre.mesa", "crear", "--carpeta", carpeta}
	for i := 0; i < len(c.Crear); i++ {
		if c.Crear[i] == "--relevo" && i+1 < len(c.Crear) {
			if err := json.Unmarshal([]byte(c.Crear[i+1]), &relevo); err != nil {
				return &Averia{Texto: "Lo que va detrás de --relevo tiene que ser un JSON.", Causa: err, Fija: true}
			}
			i++
			continue
		}
		args = append(args, c.Crear[i])
	}
	args = rutasEnteras(args)
	relevo["primera"] = strings.ToLower(c.Firmante.Cuenta())
	b, err := json.Marshal(relevo)
	if err != nil {
		return err
	}
	// Con «primera» dicho, --cuenta solo dice que la carrera es abierta: no se abre ningún fichero de clave.
	args = append(args, "--cuenta", "la-que-firma", "--relevo", string(b))
	c.Dice("Abro la carrera.")
	s, err := correrUna(ctx, python, codigo, args, c.entorno())
	if err != nil {
		return &Averia{Texto: "No se ha podido abrir la carrera: " + ultima(s), Causa: err, Fija: true}
	}
	c.Dice(frase(s))
	return nil
}

// conFichero son las opciones de «mesa crear» que llevan rutas.
var conFichero = map[string]bool{"--config": true, "--manifiesto": true, "--banco": true, "--lista": true, "--anadido": true}

// rutasEnteras escribe enteras las rutas que se den a medias: el programa que abre la carrera trabaja en otra carpeta que quien da la orden.
func rutasEnteras(args []string) []string {
	r, ruta := make([]string, len(args)), false
	for i, a := range args {
		if r[i] = a; strings.HasPrefix(a, "--") {
			nombre, valor, junto := strings.Cut(a, "=")
			if ruta = conFichero[nombre]; ruta && junto {
				if e, err := filepath.Abs(valor); err == nil {
					r[i] = nombre + "=" + e
				}
			}
		} else if ruta && a != "" {
			if e, err := filepath.Abs(a); err == nil {
				r[i] = e
			}
		}
	}
	return r
}

func (c ConfigMesa) unaCarrera(ctx context.Context, python, codigo string) error {
	args, carpeta := []string{"-m", "enjambre.mesa"}, ""
	if c.Crear != nil {
		carpeta = filepath.Join(CarpetaMesas(c.Datos), "propia")
		if err := c.abrir(ctx, python, codigo, carpeta); err != nil {
			return err
		}
		args = append(args, "servir")
	} else {
		mesas, _, err := c.Buscador.Buscar(ctx)
		if err != nil {
			return err
		}
		carpeta = filepath.Join(CarpetaMesas(c.Datos), mesas[0].Carrera[:16])
		var urls []string
		for _, m := range mesas {
			if m.URL != c.URL { // a sí misma no se copia
				urls = append(urls, m.URL)
			}
		}
		if len(urls) == 0 {
			if _, err := os.Stat(filepath.Join(carpeta, "mesa.json")); err != nil {
				return ErrNinguna
			}
		}
		c.Dice(fmt.Sprintf("Sigo la carrera %s «%s», que va por el paso %d.", mesas[0].Carrera[:12], mesas[0].Nombre, mesas[0].Paso))
		args = append(args, "seguir", "--carrera", mesas[0].Carrera, "--de", strings.Join(urls, ","))
	}
	args = append(args, "--carpeta", carpeta, "--puerto", strconv.Itoa(c.Puerto), "--url", c.URL, "--firma-por", descriptorFirma, "--estado-por", descriptorEstado)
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
	aqui := fmt.Sprintf("http://127.0.0.1:%d", c.Puerto)
	var id string
	acabada, anuncio, mira := false, time.Now(), time.NewTicker(latidoMesa)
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
		m, err := estaMesa(ctx, aqui)
		if err != nil {
			continue // aún está copiando la carrera
		}
		if id == "" {
			id = m.Carrera
			c.Dice(fmt.Sprintf("Mesa abierta en el puerto %d: carrera %s, paso %d. Desde fuera se entra por %s", c.Puerto, id[:12], m.Paso, c.URL))
		}
		if c.Anunciar != nil && !m.Fin && time.Now().After(anuncio) {
			anuncio = time.Now().Add(c.Cada)
			if err := c.Anunciar(ctx, id); err != nil {
				anuncio = time.Now().Add(c.Cada / 10)
				c.Registro.Printf("no se ha podido anunciar la mesa: %v", err)
			}
		}
		if !m.Fin {
			continue
		}
		if !acabada {
			acabada = true
			c.Dice("La carrera ha acabado. Sigo enseñando sus registros y, si empieza otra, paso a ella.")
			mira.Reset(max(latidoMesa, cadaBusqueda))
		}
		if c.Crear != nil {
			continue
		}
		if l, _, err := c.Buscador.Buscar(ctx); err == nil && l[0].Carrera != id {
			p.parar()
			return nil
		}
	}
}

// latidoMesa es cada cuánto se mira la mesa propia. Variable para poder probarlo.
var latidoMesa = 5 * time.Second

var deAqui = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}

func estaMesa(ctx context.Context, u string) (Mesa, error) {
	b := &Buscador{Local: true}
	b.unaVez.Do(func() { b.http = deAqui })
	return b.mirar(ctx, u)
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
