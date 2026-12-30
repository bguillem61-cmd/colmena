package motor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/descarga"
	"colmena/interno/tipos"
)

// Equipo describe el ordenador en lo que importa para trabajar.
type Equipo struct {
	SO      string `json:"so"`
	Arq     string `json:"arq"`
	Clase   string `json:"clase"`   // cpu-x64, cpu-arm64
	Nucleos int    `json:"nucleos"` // físicos
	Hilos   int    `json:"hilos"`   // lógicos
	RAM     uint64 `json:"ram"`     // bytes en total
	Libre   uint64 `json:"libre"`   // bytes disponibles ahora; 0 si no se sabe

	Graficas []Grafica `json:"graficas,omitempty"` // las de NVIDIA, que se saben sin tener todavía el motor
}

func claseProcesador() string {
	if runtime.GOARCH == "arm64" {
		return "cpu-arm64"
	}
	return "cpu-x64"
}

var nucleosUnaVez = sync.OnceValue(func() int {
	n := nucleosFisicos()
	if n < 1 {
		n = max(1, runtime.NumCPU()/2)
	}
	// Dentro de un contenedor o con permiso para pocos procesadores mandan los que se pueden usar.
	return min(n, runtime.NumCPU(), runtime.GOMAXPROCS(0))
})

// NucleosFisicos cuenta los núcleos de verdad. Usar más hilos que núcleos hace más lento al modelo.
func NucleosFisicos() int { return nucleosUnaVez() }

// EsteEquipo mira el ordenador donde corre el programa.
func EsteEquipo() Equipo {
	t, l := memoria()
	return Equipo{SO: runtime.GOOS, Arq: runtime.GOARCH, Clase: claseProcesador(), Nucleos: NucleosFisicos(),
		Hilos: runtime.NumCPU(), RAM: t, Libre: l, Graficas: tarjetasNvidia()}
}

// tarjetasNvidia las pregunta una vez al programa que viene con su controlador. Lo libre es lo del momento de preguntar.
var tarjetasNvidia = sync.OnceValue(func() []Grafica {
	c, fin := context.WithTimeout(context.Background(), 5*time.Second)
	defer fin()
	b, err := exec.CommandContext(c, "nvidia-smi", "--query-gpu=name,memory.total,memory.free", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	return leerNvidia(string(b))
})

func leerNvidia(salida string) (r []Grafica) {
	for _, l := range strings.Split(salida, "\n") {
		x := strings.Split(l, ",")
		if len(x) != 3 {
			continue
		}
		if g := (Grafica{Texto: strings.TrimSpace(x[0]), Clase: "vulkan-nvidia", Total: mib(strings.TrimSpace(x[1])), Libre: mib(strings.TrimSpace(x[2]))}); g.Total > 0 {
			r = append(r, g)
		}
	}
	return r
}

// MemoriaNecesaria del modelo en marcha, contando las partes del fichero que el sistema mantiene en memoria. La dice el
// manifiesto; si no, el tamaño y un poco más.
func MemoriaNecesaria(man tipos.Manifiesto) uint64 {
	if man.Modelo.Memoria > 0 {
		return uint64(man.Modelo.Memoria)
	}
	return uint64(man.Modelo.Bytes) + 300<<20
}

// Apto dice si el equipo puede con el modelo. El error explica por qué no.
func (e Equipo) Apto(man tipos.Manifiesto) error {
	if _, err := descarga.MotorPara(e.SO, e.Arq, ""); err != nil {
		return err
	}
	if e.RAM == 0 {
		return nil // no se sabe: se intenta
	}
	n := MemoriaNecesaria(man)
	if man.Modelo.Especialistas > 0 { // con una tarjeta en la que quepa, la memoria del ordenador casi no hace falta
		if _, fuera, cabe := dondeCabe(e.Graficas, man); cabe {
			n = 3 << 30
			if fuera {
				n += uint64(man.Modelo.Especialistas)
			}
		}
	}
	if e.RAM < n+1500<<20 {
		return fmt.Errorf("este ordenador tiene %s de memoria y el modelo necesita un equipo con al menos %s", descarga.Tamano(int64(e.RAM)), descarga.Tamano(int64(n+1500<<20)))
	}
	if e.Libre > 0 && e.Libre < n {
		return fmt.Errorf("ahora mismo quedan %s de memoria libres y hacen falta %s: cierra otros programas", descarga.Tamano(int64(e.Libre)), descarga.Tamano(int64(n)))
	}
	return nil
}

// Grafica es una tarjeta gráfica que el motor sabe usar.
type Grafica struct {
	ID    string `json:"id"` // como la llama el motor: Vulkan0, MTL0…
	Texto string `json:"texto"`
	Clase string `json:"clase"` // metal, vulkan-nvidia, vulkan-amd, vulkan-intel, vulkan-otra
	Total int64  `json:"total"` // bytes de su memoria
	Libre int64  `json:"libre"`
}

var reGrafica = regexp.MustCompile(`^\s+(\w+): (.+) \((\d+) MiB, (\d+) MiB free\)`)

func leerGraficas(salida string) []Grafica {
	var r []Grafica
	s := bufio.NewScanner(strings.NewReader(salida))
	for s.Scan() {
		x := reGrafica.FindStringSubmatch(s.Text())
		if x == nil {
			continue
		}
		g, t := Grafica{ID: x[1], Texto: x[2], Total: mib(x[3]), Libre: mib(x[4])}, strings.ToLower(x[1]+" "+x[2])
		tiene := func(l ...string) bool {
			for _, p := range l {
				if strings.Contains(t, p) {
					return true
				}
			}
			return false
		}
		switch {
		case strings.Contains(t, "llvmpipe") || strings.Contains(t, "swiftshader") || strings.Contains(t, "blas"):
			continue // imitación por programa o biblioteca de cálculo: no es una tarjeta
		case strings.HasPrefix(t, "mtl") || strings.HasPrefix(t, "metal"):
			g.Clase = "metal"
		case !strings.HasPrefix(t, "vulkan"):
			continue
		case tiene("nvidia", "geforce", "quadro", "tesla", "rtx"):
			g.Clase = "vulkan-nvidia"
		case tiene("amd", "radeon", "radv"):
			g.Clase = "vulkan-amd"
		case tiene("intel"):
			g.Clase = "vulkan-intel"
		default:
			g.Clase = "vulkan-otra"
		}
		r = append(r, g)
	}
	return r
}

// Graficas pregunta al motor qué tarjetas gráficas puede usar.
func Graficas(ctx context.Context, carpeta string) ([]Grafica, error) {
	c, fin := context.WithTimeout(ctx, 30*time.Second)
	defer fin()
	q := exec.CommandContext(c, filepath.Join(carpeta, ejecutable()), "--list-devices")
	q.Dir, q.Env = carpeta, entorno(carpeta)
	b, err := q.Output()
	if err != nil {
		return nil, fmt.Errorf("no se han podido mirar las tarjetas gráficas: %w", err)
	}
	return leerGraficas(string(b)), nil
}

func mib(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n << 20
}

// margenGrafica es lo que ocupan en la tarjeta la conversación y las cuentas, además del modelo.
const margenGrafica = 1800 << 20

const (
	fijoGrafica = 3700 // MiB: lo que no son especialistas (2.050), la conversación, las cuentas y el controlador. Lo demás de la tarjeta, para los especialistas
	cacheMinima = 1024 // MiB: con menos no compensa
)

// Automatico pide que el motor elija solo: la tarjeta gráfica si el modelo cabe en ella, y si no, el procesador.
const Automatico = "automatico"

// dondeCabe busca una tarjeta de verdad en la que quepa el modelo entero o, si tiene especialistas, todo menos ellos, que se quedan en la
// memoria del ordenador. Una gráfica de las que van dentro del procesador usa esa misma memoria: no se gana nada y no cuenta.
func dondeCabe(l []Grafica, man tipos.Manifiesto) (g Grafica, fuera, cabe bool) {
	n := man.Modelo.Bytes + margenGrafica
	if p := man.Parche; p != nil {
		n += p.Bytes
	}
	for _, sinEllos := range []bool{false, true} {
		if sinEllos {
			if man.Modelo.Especialistas <= 0 {
				break
			}
			n -= man.Modelo.Especialistas
		}
		for _, x := range l {
			t := strings.ToLower(x.Texto)
			propia := x.Clase == "metal" && !sinEllos || x.Clase == "vulkan-nvidia" || x.Clase == "vulkan-amd" && (strings.Contains(t, " rx ") || strings.Contains(t, "instinct"))
			if propia && x.Libre >= n && (!cabe || x.Libre > g.Libre) {
				g, fuera, cabe = x, sinEllos, true
			}
		}
		if cabe {
			return g, fuera, true
		}
	}
	return Grafica{}, false, false
}

// VarianteMotor dice qué versión del motor hace falta: la que sabe usar tarjetas gráficas, para los modelos de especialistas. En un Mac es la de siempre.
func VarianteMotor(man tipos.Manifiesto) string {
	if man.Modelo.Especialistas > 0 {
		if _, err := descarga.MotorPara(runtime.GOOS, runtime.GOARCH, "vulkan"); err == nil {
			return "vulkan"
		}
	}
	return ""
}

// CarpetaPara encuentra el motor que le toca a un modelo: el que viene con el programa o, si es de especialistas, el que sabe usar tarjetas, que se baja aparte.
func CarpetaPara(pedida, datos string, man tipos.Manifiesto) (string, error) {
	v := VarianteMotor(man)
	if pedida != "" || v == "" {
		return BuscarCarpeta(pedida, datos)
	}
	return BuscarCarpeta(filepath.Join(descarga.CarpetaMotor(datos), "llama-"+VersionMotor+"-"+v), "")
}

func (m *Llama) elegirGrafica(ctx context.Context) error {
	l, err := Graficas(ctx, m.carpeta)
	if err != nil {
		return err
	}
	if m.cfg.Dispositivo == Automatico {
		if g, fuera, cabe := dondeCabe(l, m.cfg.Manifiesto); cabe {
			m.aparato, m.fuera, m.info.Clase = g.ID, fuera, g.Clase
			if fuera {
				m.cache = g.Libre>>20 - fijoGrafica
			}
		}
		return nil
	}
	for _, g := range l {
		if m.cfg.Dispositivo == "grafica" || m.cfg.Dispositivo == g.ID {
			m.aparato, m.info.Clase = g.ID, g.Clase
			return nil
		}
	}
	return errors.New("no hay ninguna tarjeta gráfica que este motor pueda usar")
}

// Velocidad medida, en fichas por segundo.
type Velocidad struct {
	Escribe float64 `json:"escribe"`
	Lee     float64 `json:"lee"`
	Fichas  int     `json:"fichas"` // escritas durante la prueba
	Segs    float64 `json:"segs"`
}

const textoVelocidad = "En un pueblo de la costa, tres vecinos quieren recuperar un molino abandonado. Una quiere hacer pan, " +
	"otro quiere enseñar a los niños cómo se molía antes y la tercera quiere producir electricidad para la escuela. " +
	"El ayuntamiento les deja usarlo diez años si presentan un plan sencillo, con fechas, tareas y responsables. " +
	"Tienen poco dinero, muchas herramientas viejas y la ayuda de una carpintera jubilada. " +
	"Escribe el plan completo paso a paso, explicando cada decisión con detalle y proponiendo qué hacer si algo sale mal."

// MedirVelocidad escribe de verdad durante el tiempo indicado (20 a 30 s es lo recomendable).
func MedirVelocidad(ctx context.Context, m Motor, man tipos.Manifiesto, dura time.Duration) (Velocidad, error) {
	e, err := Entrada(ctx, m, man, []Mensaje{{"usuario", textoVelocidad}})
	if err != nil {
		return Velocidad{}, err
	}
	fin := time.Now().Add(dura)
	c, cortar := context.WithDeadline(ctx, fin.Add(time.Minute))
	defer cortar()
	var v Velocidad
	var lee, escribe float64
	leidas, saltos := 0, 0
	for vuelta := int64(0); vuelta == 0 || time.Now().Before(fin); vuelta++ {
		c1, parar := context.WithCancel(c)
		ini, ultima, n := time.Now(), time.Time{}, 0
		mu := man.Muestreo
		_, err := m.Generar(c1, Peticion{Entrada: e, MaxFichas: 512, Muestreo: Muestreo{TMil: max(mu.TMil, 1000), MinPMil: mu.MinPMil, K: max(mu.K, 1), Semilla: 1 + vuelta}},
			func(int32, string) {
				t := time.Now()
				if n == 0 {
					lee += t.Sub(ini).Seconds()
					leidas += len(e)
				} else {
					escribe += t.Sub(ultima).Seconds()
					saltos++
				}
				n, ultima = n+1, t
				v.Fichas++
				if t.After(fin) && saltos >= 4 {
					parar()
				}
			})
		parada := c1.Err() != nil && c.Err() == nil
		parar()
		if err != nil && !parada {
			return v, err
		}
		if n == 0 {
			return v, errors.New("el modelo no ha escrito nada en la prueba de velocidad")
		}
	}
	if saltos == 0 || escribe <= 0 || lee <= 0 {
		return v, errors.New("la prueba de velocidad ha sido demasiado corta")
	}
	v.Escribe, v.Lee, v.Segs = float64(saltos)/escribe, float64(leidas)/lee, lee+escribe
	return v, nil
}

// Carga de un hueco: lo que hay que hacer en cada turno.
type Carga struct {
	SegundosTurno int64 // duración del turno
	Intentos      int
	MaxFichas     int
	FichasEntrada int // tamaño típico del ejercicio; 0 = 200
}

// HuecosRecomendados dice cuántos huecos puede prometer un equipo sin llegar tarde, contando las
// respuestas más largas posibles, los repasos que le pueden tocar y un 20 % de margen. 0 = va
// demasiado justo para trabajar.
func (v Velocidad) HuecosRecomendados(c Carga) int {
	if v.Escribe <= 0 || v.Lee <= 0 || c.Intentos < 1 || c.MaxFichas < 1 || c.SegundosTurno < 1 {
		return 0
	}
	if c.FichasEntrada <= 0 {
		c.FichasEntrada = 200
	}
	uno := float64(c.FichasEntrada)/v.Lee + float64(c.MaxFichas)/v.Escribe
	turno := float64(c.SegundosTurno)
	repasos := min(3*uno, turno/4) // cada recibo lo pueden repasar tres, y nadie repasa más de la cuarta parte del turno
	h := math.Floor((0.8*turno - repasos) / (float64(c.Intentos) * uno))
	return int(max(0, min(h, tipos.MaxHuecos)))
}
