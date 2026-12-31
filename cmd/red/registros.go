package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"colmena/interno/carreras"
	"colmena/interno/libro"
)

// Los registros de lo que se enseña, en cualquier puerta. Sin ellos no se le puede pagar a nadie por enseñar, y si solo los guardaran los nueve puestos se perderían con ellos: cuando otra gente los
// ocupara, dos meses después, no quedaría con qué hacer las cuentas. Por eso los guarda cada puerta, lleve puestos o no, hasta que se paguen. Se los copian unas de otras y los da a cualquiera, en
// /v1/carreras y /v1/carrera/<id>/, igual que un puesto (interno/carreras).

const (
	registrosSolos  = -2 // lo que se presta de disco lo decide el programa: la mitad de lo libre, o la cuarta parte si este servidor contesta, que necesita sitio para la IA siguiente
	semanasDeCadena = 5  // semanas que se guarda la cadena de una carrera después de pagada: la que la sigue tiene que poder demostrar de dónde parte
	puertasPorVez   = 12 // a cuántas se les pregunta en cada vuelta, además de a los puestos
)

var reRegistros = regexp.MustCompile(`^([0-9]{1,6}) ?(MB|GB)$`)

// leerRegistros entiende cuánto disco se presta: «10GB», «500MB», «no», o nada.
func leerRegistros(t string) (int64, error) {
	switch t = strings.ToUpper(strings.TrimSpace(t)); t {
	case "":
		return registrosSolos, nil
	case "NO", "0":
		return 0, nil
	}
	m := reRegistros.FindStringSubmatch(t)
	if m == nil {
		return 0, errors.New("--registros es una cantidad de disco, como 10GB o 500MB, o «no»")
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	if n *= 1e6; m[2] == "GB" {
		n *= 1000
	}
	return n, nil
}

// prestaDisco es lo que se presta para los registros mientras este servidor no lleve ningún puesto (carreras.Config.Prestado).
func (o opcionesServidor) prestaDisco() int64 {
	if o.registros < 0 && o.contesta {
		return 2 * registrosSolos
	}
	return o.registros
}

// guardarRegistros los guarda mientras viva el servidor.
func (s *servidor) guardarRegistros(ctx context.Context) {
	if s.o.red.Perfil.Ensenar.Parte == 0 || s.o.registros == 0 {
		return
	}
	// Una puerta nueva todavía está copiando de otra los ficheros de la red. Y mientras no se abra un puesto que es de este servidor, esto no es un préstamo: con el tope de una puerta se borraría lo que necesita.
	for espera := time.Second; s.gestor.preparar() != nil || s.gestor.faltanPorAbrir(); espera = min(2*espera, time.Minute) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
	g, l := s.gestor.registros(), s.gestor.libroDeReglas()
	if g == nil {
		return
	}
	var proxima atomic.Int64 // la primera semana sin pagar; mientras no se sepa, ninguna está pagada
	semana := func(ms int64) int64 {
		if e, ok := l.EpocaEn(ms / 1000); ok {
			return int64(e)
		}
		return 0 // antes de que empiece la primera
	}
	defer g.Necesita(carreras.Necesidad{Prestado: true,
		Viva:   func(ms int64) bool { return semana(ms)+semanasDeCadena >= proxima.Load() },
		Pagada: func(ms int64) bool { return semana(ms) < proxima.Load() }})()
	if len(s.gestor.llaves) > 0 { // algún día le puede tocar hacer las cuentas: que no tenga que bajar entonces, con el plazo corriendo, el programa con el que se comprueban
		go s.tenerPython(ctx)
	}
	for ctx.Err() == nil {
		c, fin := context.WithTimeout(ctx, 20*time.Second)
		if e, err := s.cadena.ProximaEpoca(c); err == nil {
			proxima.Store(primeraSinPagar(l, e, time.Now().Unix()))
		}
		fin()
		g.Paso(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(s.cadaRegistros()):
		}
	}
}

// primeraSinPagar es la primera semana sin pagar, según un acceso a la cadena, pero nunca una que todavía no ha podido pagarse. De los accesos no nos podemos fiar del todo, y lo que se da por pagado se borra.
func primeraSinPagar(l *libro.Reglas, dice uint32, ahora int64) int64 {
	n := uint32(0)
	if e, ok := l.EpocaEn(ahora); ok {
		n = min(dice, e)
	}
	for n > 0 && l.Madura(n-1) > ahora {
		n--
	}
	return int64(n)
}

// tenerPython deja listo en este servidor lo que hace falta para comprobar una carrera: unos 120 MB que bajar y 500 en el disco, una vez.
func (s *servidor) tenerPython(ctx context.Context) {
	for espera := 10 * time.Second; ; espera = min(2*espera, time.Hour) {
		_, err := s.entornoPython(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		s.reg.Warn("todavía no puedo comprobar lo que se enseña; lo vuelvo a intentar", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
}

func (s *servidor) cadaRegistros() time.Duration {
	return min(max(time.Duration(s.o.red.Perfil.Dia)*time.Second/6, 2*time.Second), 10*time.Minute)
}

// puertasConRegistros son a las que se les piden, además de a los puestos: unas cuantas al azar, cada vez otras, para no cargar siempre a las mismas. A un servidor con puestos se le pregunta por ellos.
func (s *servidor) puertasConRegistros(puestos []string) []string {
	s.gestor.mu.RLock()
	mias := slices.Clone(s.gestor.bases)
	s.gestor.mu.RUnlock()
	l := slices.DeleteFunc(s.sil.Puertas(), func(u string) bool {
		return slices.ContainsFunc(mias, func(b string) bool { return strings.EqualFold(b, u) }) || slices.ContainsFunc(puestos, func(p string) bool { return strings.HasPrefix(p, u+"/") })
	})
	rand.Shuffle(len(l), func(i, j int) { l[i], l[j] = l[j], l[i] })
	return l[:min(len(l), puertasPorVez)]
}

// darRegistros contesta a /v1/carreras y /v1/carrera/… con lo que guarde este servidor.
func (s *servidor) darRegistros(w http.ResponseWriter, r *http.Request) {
	if h := s.gestor.rutasRegistros(); h != nil {
		h.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":"no_esta","detalle":"Esta puerta no guarda registros de lo que se enseña."}`))
}
