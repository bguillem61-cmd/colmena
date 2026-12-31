package vigencias

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/descarga"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"
)

// Plazos, en DIA, que mira un puesto antes de firmar.
const (
	margen = 1 // para que alguien haga la acción en cuanto acabe su aviso
	// maxEspera es lo más que puede tardar en empezar. Cada vigencia empieza después de la anterior: una con la fecha muy lejos
	// no dejaría cambiar nada hasta entonces.
	maxEspera = 60
)

// Licencias con las que cualquiera puede usar, cambiar y repartir el modelo.
var Licencias = []string{"Apache-2.0", "MIT"}

// plantillas que saben usar los programas de la red. Los números de las fichas especiales cambian con cada modelo; esto no.
var plantillas = []tipos.Plantilla{
	{Sistema: "system\n", Usuario: "user\n", Asistente: "assistant\n<think>\n\n</think>\n\n", Entre: "\n"}, // Qwen
	{Sistema: "system\n", Usuario: "user\n", Asistente: "model\n", Entre: "\n"},                            // Gemma
}

// Contenido son los ficheros de un trabajo, ya comprobados.
type Contenido struct {
	Campana    tipos.Campana
	Manifiesto tipos.Manifiesto
}

var errCampana = errors.New("la campaña no se entiende")

// Ficheros nombra todo lo que hace falta para hacer los trabajos de una vigencia: sus campañas, sus manifiestos y sus bancos de
// ejercicios. Los de los bancos solo se saben leyendo las campañas. Y si dice a qué IA se enseña, su fichero.
func (v Vigencia) Ficheros(ctx context.Context, traer Traer) (map[string][]byte, error) {
	r := map[string][]byte{}
	bajar := func(sha string) error {
		if r[sha] != nil {
			return nil
		}
		b, err := Pedir(ctx, traer, sha, "")
		if err != nil {
			return fmt.Errorf("no consigo el fichero %s…: %w", sha[:12], err)
		}
		r[sha] = b
		return nil
	}
	for _, t := range v.Trabajos {
		if err := errors.Join(bajar(t.Campana), bajar(t.Manifiesto)); err != nil {
			return nil, err
		}
		var c tipos.Campana
		if err := json.Unmarshal(r[t.Campana], &c); err != nil || !enlace.EsID(strings.ToLower(c.Banco)) {
			return nil, errCampana
		}
		if err := bajar(strings.ToLower(c.Banco)); err != nil {
			return nil, err
		}
	}
	if ia := v.Aspirante(); ia != "" {
		if a, dentro := aspirantes.Dentro().De(ia); dentro {
			r[ia] = a.Fichero()
		} else if err := bajar(ia); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// PrimerTurno es el primero en el que puede empezar una vigencia cuya acción se puede anunciar hasta caduca.
func (l Lista) PrimerTurno(caduca int64) uint64 {
	return l.TurnoDesde(caduca + (cadena.DiasAviso+margen+Antelacion)*l.red.Perfil.Dia)
}

// TurnoDesde es el primero que empieza en ese momento o después.
func (l Lista) TurnoDesde(unix int64) uint64 {
	t := sorteo.TurnoDe(azar.Ronda(unix), l.red.Perfil.RondasTurno)
	for l.Inicio(t) < unix {
		t++
	}
	return t
}

// ia es el nombre de la IA a la que se enseña con una vigencia.
func (l Lista) ia(v Vigencia) string { return cmp.Or(v.Aspirante(), l.red.Aspirante) }

// abreSemana dice si un turno es el primero de una semana de la red.
func (l Lista) abreSemana(turno uint64) bool {
	genesis, dura := l.red.Contratos.Genesis, l.red.Perfil.Epoca()
	van := l.Inicio(turno) - genesis
	return van >= 0 && l.TurnoDesde(genesis+van/dura*dura) == turno
}

// Revisar es lo que mira cada puesto, por su cuenta, antes de firmar la aprobación de v. caduca es el último momento en que se
// podrá anunciar. traer debe pedir los ficheros a las puertas: si allí no están, los ordenadores que ayudan tampoco los tendrían.
func (l Lista) Revisar(ctx context.Context, v Vigencia, caduca int64, traer Traer) ([]Contenido, error) {
	u := l.Ultima()
	primero, ultimo := l.PrimerTurno(caduca), l.TurnoDesde(caduca+maxEspera*l.red.Perfil.Dia)
	fecha := func(t uint64) string { return time.Unix(l.Inicio(t), 0).UTC().Format("02-01-2006 15:04") + " UTC" }
	switch {
	case !EnUso && l.red.Perfil.Nombre == "definitivo":
		return nil, errors.New("en la moneda definitiva los puestos todavía no aprueban cambios de modelo: antes hay que haber hecho uno con dos modelos de verdad en la prueba cerrada")
	case v.Red != u.Red:
		return nil, errors.New("esa vigencia es de otra red")
	case v.N <= len(l.aprobadas):
		return nil, fmt.Errorf("la vigencia %d ya está aprobada: la siguiente es la %d", v.N, l.Siguiente())
	case v.N > l.Siguiente():
		return nil, fmt.Errorf("antes de la vigencia %d hay que aprobar la %d", v.N, l.Siguiente())
	case v.Desde <= u.Desde:
		return nil, fmt.Errorf("debe empezar después de la anterior, que empieza en el turno %d", u.Desde)
	case v.Desde < primero:
		return nil, fmt.Errorf("empieza demasiado pronto para el aviso de 7 días: como pronto, en el turno %d (%s)", primero, fecha(primero))
	case v.Desde > ultimo:
		return nil, fmt.Errorf("empieza demasiado tarde y no dejaría aprobar otra antes: como muy tarde, en el turno %d (%s)", ultimo, fecha(ultimo))
	case l.ia(v) != l.ia(u) && !l.abreSemana(v.Desde): // lo que se enseña se paga por semanas, y cada una tiene una sola IA
		return nil, errors.New("cambia la IA a la que se enseña: tiene que empezar en el primer turno de una semana")
	}
	for _, t := range v.Trabajos {
		if t.Tipo != Intentos {
			return nil, fmt.Errorf("este programa no conoce el trabajo «%s»: quizá haya que actualizarlo", t.Tipo)
		}
		if t.Manifiesto != v.Trabajos[0].Manifiesto { // el sorteo de los repasos no mira qué modelo tiene cada uno
			return nil, errors.New("los trabajos que se hacen a la vez tienen que usar el mismo modelo")
		}
	}
	f, err := v.Ficheros(ctx, traer)
	if err != nil {
		return nil, err
	}
	var r []Contenido
	for _, t := range v.Trabajos {
		var c tipos.Campana
		if err := json.Unmarshal(f[t.Campana], &c); err != nil {
			return nil, err
		}
		w, err := libro.CargarTrabajo(t.Campana, t.Manifiesto, t.FactorMil, f[t.Campana], f[t.Manifiesto], f[strings.ToLower(c.Banco)])
		if err != nil {
			return nil, err
		}
		if c.Tipo != Intentos {
			return nil, fmt.Errorf("la campaña es de otro tipo de trabajo: «%s»", c.Tipo)
		}
		if err := revisarModelo(l.red.Perfil, w.Manifiesto); err != nil {
			return nil, err
		}
		r = append(r, Contenido{c, w.Manifiesto})
	}
	if ia := v.Aspirante(); ia != "" {
		if a, err := aspirantes.Leer(f[ia]); err != nil {
			return nil, err
		} else if m, err := a.Modelo(); err != nil || !strings.EqualFold(m.Modelo.Sha256, r[0].Manifiesto.Modelo.Sha256) {
			return nil, errors.New("la IA a la que se enseñaría no es la que contestaría: el modelo es otro")
		}
	}
	// Durante el cambio hacen falta los dos: con el mismo nombre, uno taparía al otro.
	var antes tipos.Manifiesto
	if b, err := Pedir(ctx, traer, u.Trabajos[0].Manifiesto, ""); err != nil {
		return nil, fmt.Errorf("no consigo el manifiesto del modelo de ahora: %w", err)
	} else if err := json.Unmarshal(b, &antes); err != nil {
		return nil, err
	}
	if m := r[0].Manifiesto.Modelo; m.Archivo == antes.Modelo.Archivo && !strings.EqualFold(m.Sha256, antes.Modelo.Sha256) {
		return nil, fmt.Errorf("el fichero del modelo se llama igual que el de ahora, «%s»: hay que ponerle otro nombre", m.Archivo)
	}
	return r, nil
}

// revisarModelo mira que cualquiera pueda usar el modelo, conseguirlo y ponerlo en marcha con este programa.
func revisarModelo(p perfil.Perfil, m tipos.Manifiesto) error {
	if !slices.Contains(Licencias, m.Modelo.Licencia) {
		return fmt.Errorf("la licencia del modelo es «%s» y solo se admiten %s", m.Modelo.Licencia, strings.Join(Licencias, " y "))
	}
	if len(m.Modelo.Fuentes) == 0 || !enlace.EsID(m.Modelo.Sha256) || m.Parche != nil && (len(m.Parche.Fuentes) == 0 || !enlace.EsID(m.Parche.Sha256) || m.Parche.Aprendido != "" && !enlace.EsID(m.Parche.Aprendido)) {
		return errors.New("el manifiesto no dice de dónde bajar el modelo")
	}
	if m.Motor != descarga.VersionMotor && (m.Motor != "falso" || p.Nombre != "local") {
		return fmt.Errorf("el modelo pide el motor %s y este programa trae el %s: hay que actualizarlo antes", m.Motor, descarga.VersionMotor)
	}
	pl := m.Plantilla
	forma := func(k tipos.Plantilla) bool {
		return k.Sistema == pl.Sistema && k.Usuario == pl.Usuario && k.Asistente == pl.Asistente && k.Entre == pl.Entre
	}
	// Las fichas que abren y cierran cada turno no las puede escribir el modelo por su cuenta, y al cerrar el suyo termina.
	if !slices.ContainsFunc(plantillas, forma) || len(pl.Inicio) > 1 || len(pl.AbreTurno) != 1 || len(pl.CierraTurno) != 1 ||
		!slices.Contains(m.Prohibidas, pl.AbreTurno[0]) || !slices.Contains(m.Fin, pl.CierraTurno[0]) {
		return errors.New("el modelo usa una plantilla de conversación que este programa no conoce")
	}
	return nil
}
