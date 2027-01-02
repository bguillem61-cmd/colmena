package ensenar

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
)

// Fases, por el orden en que suelen pasar. Las del centro las cuenta el propio proceso que enseña.
const (
	Parado      = "parado"
	Mirando     = "mirando" // si el ordenador puede
	Bajando     = "bajando"
	Comprobando = "comprobando"
	Preparando  = "preparando"
	Buscando    = "buscando"
	AlDia       = "al_dia" // baja lo que han aprendido los demás
	Escribiendo = "escribiendo"
	Aprendiendo = "aprendiendo"
	Repasando   = "repasando"
	Entregando  = "entregando"
	Esperando   = "esperando"
	Examinando  = "examinando" // le ha tocado contestar el examen de la semana
	Parando     = "parando"
	Pausado     = "pausado"
	ConFallo    = "error"
)

// delProceso traduce lo que dice el proceso que enseña. Su «bajando» no es la bajada de los programas: es ponerse al día con lo de los demás.
var delProceso = map[string]string{"buscando": Buscando, "bajando": AlDia, "preparando": Preparando, "escribiendo": Escribiendo, "aprendiendo": Aprendiendo,
	"repasando": Repasando, "entregando": Entregando, "esperando": Esperando, "examinando": Examinando}

// Trabaja dice si está dentro de una carrera, dando vueltas: escribir, aprender, entregar y esperar a que se cierre un paso. Si espera por otra cosa, está parado, y conviene que se vea.
func (e Estado) Trabaja() bool {
	switch e.Fase {
	case Esperando:
		return e.Carrera != nil && e.Detalle != turno && e.Detalle != sinTrabajo && e.Detalle != faltanEquipos
	case AlDia, Escribiendo, Aprendiendo, Repasando, Entregando:
		return e.Carrera != nil
	}
	return false
}

// Averia es un fallo contado en una frase que entiende cualquiera. Fija: no se arregla volviendo a intentarlo.
type Averia struct {
	Texto string
	Causa error
	Fija  bool
}

func (a *Averia) Error() string {
	if a.Causa != nil {
		return a.Texto + " (" + a.Causa.Error() + ")"
	}
	return a.Texto
}
func (a *Averia) Unwrap() error { return a.Causa }

// Progreso de una bajada.
type Progreso struct {
	Hechos  int64  `json:"hechos"`
	Total   int64  `json:"total"`
	QuedanS *int64 `json:"quedan_s"`
}

// Carrera es lo que se ve en la cadena de una carrera sobre esta cuenta: no lo que uno cree haber hecho.
type Carrera struct {
	ID      string `json:"id"`
	Paso    int    `json:"paso"`
	Aportes int    `json:"aportes"` // entregados
	Dentro  int    `json:"dentro"`  // y los que ya cuentan
	Repasos int    `json:"repasos"` // de aportes de otros
	Fichas  int64  `json:"fichas"`
	Huella  string `json:"huella"`
	NoPaga  string `json:"no_paga,omitempty"` // por qué quizá no se cobre en ella
}

// Estado es lo que se enseña a la persona.
type Estado struct {
	Fase     string    `json:"fase"`
	Detalle  string    `json:"detalle"`
	Desde    time.Time `json:"-"`
	DesdeMs  int64     `json:"desde_ms"`
	Progreso *Progreso `json:"progreso"`
	Carrera  *Carrera  `json:"carrera"` // en la que está ahora; nil si no está en ninguna
	Total    Suma      `json:"total"`
	Error    string    `json:"error"` // el último fallo, en una frase; vacío si va bien
}

// Suma de lo hecho por esta cuenta en todas las carreras, según sus cadenas.
type Suma struct {
	Carreras int   `json:"carreras"`
	Dentro   int   `json:"dentro"`
	Repasos  int   `json:"repasos"`
	Fichas   int64 `json:"fichas"`
}

// suceso es una línea de las que escribe el proceso que enseña.
type suceso struct {
	T       string `json:"t"`
	Fase    string `json:"fase"`
	Detalle string `json:"detalle"`

	Carrera string `json:"carrera"`
	Paso    int    `json:"paso"`
	Aportes int    `json:"aportes"`
	Dentro  int    `json:"dentro"`
	Repasos int    `json:"repasos"`
	Fichas  int64  `json:"fichas"`
	Huella  string `json:"huella"`

	Motivo string `json:"motivo"`
	Texto  string `json:"texto"`
	Grave  bool   `json:"grave"`
}

// leerSucesos llama a cada con lo que va contando el proceso, hasta que cierre su lado. Lo que no se entiende se salta: contar mal no es motivo para dejar de enseñar.
func leerSucesos(r io.Reader, cada func(suceso)) error {
	l, larga := bufio.NewReaderSize(r, 64<<10), false
	for {
		b, err := l.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			larga = true
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if larga {
			larga = false
			continue
		}
		var s suceso
		if json.Unmarshal(b, &s) == nil && s.T != "" {
			s.Detalle, s.Motivo, s.Texto = frase(s.Detalle), frase(s.Motivo), frase(s.Texto)
			cada(s)
		}
	}
}

// ultima es la última línea que dijo un programa que ha fallado: en Python es la que cuenta qué ha pasado. Lo demás está en el registro.
func ultima(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return frase(l[len(l)-1])
}

// frase deja una sola línea, corta y sin signos raros: puede venir de lo que ha dicho una mesa cualquiera, y va a una terminal y a una página.
func frase(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t' || r == '\r':
			return ' '
		case unicode.IsControl(r), unicode.In(r, unicode.Cf), r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if x := []rune(s); len(x) > 300 {
		s = string(x[:299]) + "…"
	}
	return s
}
