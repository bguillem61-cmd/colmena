package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// Ajustes es lo que la persona puede elegir (web/API_LOCAL.md, apartado 5).
type Ajustes struct {
	Arranque      bool     `json:"arranque"`
	SoloEnchufado bool     `json:"solo_enchufado"`
	PausaEnUso    bool     `json:"pausa_en_uso"`
	MinutosLibre  int      `json:"minutos_libre"`
	Despierto     bool     `json:"despierto"`
	Huecos        int      `json:"huecos"`
	HuecosMax     int      `json:"huecos_max"`
	AvisoAceptado *string  `json:"aviso_aceptado"`
	UsarMonedas   bool     `json:"usar_monedas"` // gastar monedas para que las preguntas a la red pasen antes
	Mejora        bool     `json:"mejora"`       // contestar mis preguntas con la IA mejorada, que es experimental. Para ayudar se usa siempre la de la red
	NoDisponibles []string `json:"no_disponibles"`
}

// guardado es lo que se escribe en ajustes.json: las elecciones y lo que hay que recordar.
type guardado struct {
	Ajustes           Ajustes `json:"ajustes"`
	Encendido         bool    `json:"encendido"`                    // pulsó «Empezar» y no «Parar»
	Cartera           string  `json:"cartera,omitempty"`            // cuenta de la que la persona conoce; si aparece otra, se avisa
	PalabrasApuntadas bool    `json:"palabras_apuntadas,omitempty"` // dice que tiene en papel las 12 palabras de Cartera
	Prueba            *prueba `json:"prueba,omitempty"`             // última prueba de velocidad buena
	VersionVista      string  `json:"version_vista,omitempty"`      // la versión más alta que han ofrecido las claves: nunca se baja de ahí

	Aprobada *aprobadaVista `json:"aprobada,omitempty"` // y la de los nueve puestos

	Pagadas pagadasDia `json:"pagadas,omitzero"` // preguntas aceptadas para pagar hoy

	Ensenando      bool    `json:"ensenando,omitempty"` // pulsó «Enseñar» y no «Parar»: al volver a abrir, sigue
	EnsenarPausado bool    `json:"ensenar_pausado,omitempty"`
	EnsenarA       string  `json:"ensenar_a,omitempty"`     // a qué aspirante; vacío, a la IA de la red
	EnsenarAviso   *string `json:"ensenar_aviso,omitempty"` // versión del aviso de enseñar que aceptó
}

type prueba struct {
	Modelo     string `json:"modelo"` // sha256 del fichero probado
	Motor      string `json:"motor"`
	Clase      string `json:"clase"`
	FichasSMil int64  `json:"fichas_s_mil"`
}

func deFabrica() guardado {
	return guardado{Ajustes: Ajustes{
		SoloEnchufado: true, PausaEnUso: true, MinutosLibre: 3, Despierto: true, Huecos: 1, HuecosMax: 1,
	}}
}

const ficheroAjustes = "ajustes.json"

func leerGuardado(dir string) (guardado, error) {
	g := deFabrica()
	b, err := os.ReadFile(filepath.Join(dir, ficheroAjustes))
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return g, err
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return deFabrica(), fmt.Errorf("los ajustes guardados están estropeados: %w", err)
	}
	if g.Ajustes.HuecosMax < 1 {
		g.Ajustes.HuecosMax = 1
	}
	g.Ajustes.Huecos = min(max(1, g.Ajustes.Huecos), g.Ajustes.HuecosMax)
	if g.Ajustes.MinutosLibre < 1 || g.Ajustes.MinutosLibre > 60 {
		g.Ajustes.MinutosLibre = 3
	}
	return g, nil
}

func (g guardado) escribir(dir string) error {
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	return escribirEntero(filepath.Join(dir, ficheroAjustes), append(b, '\n'), 0o600)
}

// guardar hace un cambio y lo escribe en el disco. Si no se puede, todo queda como estaba: la página no puede decir que
// algo está hecho si al volver a abrir el programa no va a estarlo. Se llama con mu tomado.
func (a *App) guardar(cambio func(g *guardado)) error {
	antes := a.g
	cambio(&a.g)
	if err := a.g.escribir(a.cfg.Dir); err != nil {
		a.g = antes
		return fmt.Errorf("no puedo guardar los ajustes: %w", err)
	}
	return nil
}

// escribirEntero deja el fichero nuevo completo o el viejo intacto, nunca medio escrito.
func escribirEntero(ruta string, b []byte, modo os.FileMode) (err error) {
	defer func() {
		if err == nil {
			return
		}
		if libre, e := SitioLibre(filepath.Dir(ruta)); e == nil && libre < 1<<20 {
			err = errors.New("no queda sitio en el disco. Borra algo que no necesites y vuelve a probar")
		}
	}()
	f, err := os.CreateTemp(filepath.Dir(ruta), ".nuevo-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(b)
	if err == nil {
		err = f.Chmod(modo)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, ruta)
}

var reAviso = regexp.MustCompile(`^[0-9A-Za-z._-]{1,40}$`)

// conCambios aplica solo los campos recibidos. Si uno no vale, no se cambia ninguno.
func (a Ajustes) conCambios(cuerpo []byte) (Ajustes, error) {
	d := json.NewDecoder(bytes.NewReader(cuerpo))
	d.UseNumber()
	var m map[string]json.RawMessage
	if err := d.Decode(&m); err != nil || m == nil {
		return a, errors.New("los ajustes deben llegar en un objeto JSON")
	}
	for k, v := range m {
		var destino any
		switch k {
		case "arranque":
			destino = &a.Arranque
		case "solo_enchufado":
			destino = &a.SoloEnchufado
		case "pausa_en_uso":
			destino = &a.PausaEnUso
		case "despierto":
			destino = &a.Despierto
		case "minutos_libre":
			destino = &a.MinutosLibre
		case "huecos":
			destino = &a.Huecos
		case "aviso_aceptado":
			destino = &a.AvisoAceptado
		case "usar_monedas":
			destino = &a.UsarMonedas
		case "mejora":
			destino = &a.Mejora
		default:
			return a, fmt.Errorf("no existe el ajuste «%s»", k)
		}
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) || json.Unmarshal(v, destino) != nil {
			return a, fmt.Errorf("valor no válido para «%s»", k)
		}
		if slices.Contains(a.NoDisponibles, k) {
			return a, fmt.Errorf("«%s» no se puede cambiar en este sistema", k)
		}
	}
	switch {
	case a.MinutosLibre < 1 || a.MinutosLibre > 60:
		return a, errors.New("los minutos deben estar entre 1 y 60")
	case a.Huecos < 1 || a.Huecos > a.HuecosMax:
		return a, fmt.Errorf("las tareas a la vez deben estar entre 1 y %d", a.HuecosMax)
	case a.AvisoAceptado != nil && !reAviso.MatchString(*a.AvisoAceptado):
		return a, errors.New("versión del aviso no válida")
	}
	return a, nil
}
