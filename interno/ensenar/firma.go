package ensenar

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

// Lo único que se firma para el proceso que enseña: textos cortos que empiezan así. No hay ningún otro mensaje de la red, ni de la cadena, que
// empiece igual, así que desde ese proceso no se puede mover una moneda ni contestar en nombre de este ordenador.
const (
	prefijoFirma = "rv1/enjambre/"
	maxTexto     = 4 << 10
	maxLinea     = 32 << 10 // con todas sus letras escapadas, un texto de 4 KB ocupa hasta 24
)

// Firmante firma con la cuenta de la persona. La clave se queda en él.
type Firmante interface {
	Cuenta() string // dirección de cobro, en minúsculas
	FirmarTexto(texto string) (string, error)
}

// atenderFirmas contesta a las peticiones de firma que llegan por un canal, una por línea, hasta que se cierre. Nunca apunta en ningún sitio lo que firma.
func atenderFirmas(canal io.ReadWriter, f Firmante) error {
	var mu sync.Mutex
	manda := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		mu.Lock()
		defer mu.Unlock()
		_, err = canal.Write(append(b, '\n'))
		return err
	}
	if err := manda(map[string]string{"cuenta": strings.ToLower(f.Cuenta())}); err != nil {
		return err
	}
	l := bufio.NewReaderSize(canal, maxLinea)
	for {
		b, err := l.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return errors.New("petición de firma demasiado larga")
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		var p struct {
			ID    *int64  `json:"id"`
			Texto *string `json:"texto"`
		}
		if json.Unmarshal(b, &p) != nil || p.ID == nil || p.Texto == nil {
			return errors.New("petición de firma que no se entiende")
		}
		if no := noSeFirma(*p.Texto); no != "" {
			err = manda(map[string]any{"id": *p.ID, "no": no})
		} else if s, fallo := f.FirmarTexto(*p.Texto); fallo != nil {
			err = manda(map[string]any{"id": *p.ID, "no": "la cartera no ha podido firmar"})
		} else {
			err = manda(map[string]any{"id": *p.ID, "firma": s})
		}
		if err != nil {
			return err
		}
	}
}

func noSeFirma(t string) string {
	switch {
	case !strings.HasPrefix(t, prefijoFirma):
		return "solo se firman textos de enseñar"
	case len(t) >= maxTexto:
		return "el texto es demasiado largo"
	case !utf8.ValidString(t):
		return "el texto no se entiende"
	}
	return ""
}
