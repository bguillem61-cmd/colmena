package premios

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash/maphash"
	"io"
	"os"
	"path/filepath"
)

// respuestas mira cuáles son iguales a otra de antes, que no vuelven a sumar (regla 2), sin tenerlas todas en la memoria. En una semana de veinte equipos hay diecisiete millones: solo sus
// sha256 ocuparían un giga, y un puesto puede ir en un servidor que tiene uno para todo. Cuando hay muchas las reparte en ficheros, con las iguales siempre en el mismo, y mira uno cada vez.
type respuestas struct {
	dir     string // donde se dejan los ficheros mientras tanto
	juntas  []respuesta
	aportes []*aporte
	d       string
	fs      []*os.File
	w       []*bufio.Writer
	semilla maphash.Seed
}

type respuesta struct {
	que    [32]byte
	de     uint32 // qué aporte
	fichas uint32
}

var enMemoria = 1 << 17 // las que se tienen sin repartir: unos 5 MB. Se cambia en las pruebas

const (
	trozos    = 64
	deUna     = 40 // bytes de cada una en un fichero
	carpetaDe = ".repetidas-"
)

// contar apunta lo que suma un aporte: las respuestas de los ejercicios que enseñan, en huecos que no haya gastado otro.
func (v *respuestas) contar(c *carrera, es []ejercicio, a *aporte) error {
	v.aportes = append(v.aportes, a)
	for _, e := range es {
		if c.huecos.gastar(e.hueco) || !e.ensena {
			continue
		}
		for _, f := range e.respuestas {
			if len(f) == 0 {
				continue
			}
			b := make([]byte, 0, 4*len(f))
			for _, x := range f {
				b = binary.LittleEndian.AppendUint32(b, uint32(x))
			}
			v.juntas = append(v.juntas, respuesta{sha256.Sum256(b), uint32(len(v.aportes) - 1), uint32(len(f))})
		}
	}
	if len(v.juntas) < enMemoria {
		return nil
	}
	return v.repartir()
}

func (v *respuestas) repartir() error {
	if v.fs == nil {
		viejas, _ := filepath.Glob(filepath.Join(v.dir, carpetaDe+"*")) // de una vez que se apagó a medias
		for _, x := range viejas {
			os.RemoveAll(x)
		}
		var err error
		if v.d, err = os.MkdirTemp(v.dir, carpetaDe); err != nil {
			return err
		}
		v.semilla = maphash.MakeSeed() // que nadie pueda escribir respuestas que caigan todas en el mismo fichero
		for i := range trozos {
			f, err := os.Create(filepath.Join(v.d, string(rune('A'+i%26))+string(rune('a'+i/26))))
			if err != nil {
				return err
			}
			v.fs, v.w = append(v.fs, f), append(v.w, bufio.NewWriterSize(f, 32<<10))
		}
	}
	var b [deUna]byte
	for _, x := range v.juntas {
		copy(b[:], x.que[:])
		binary.LittleEndian.PutUint32(b[32:], x.de)
		binary.LittleEndian.PutUint32(b[36:], x.fichas)
		if _, err := v.w[maphash.Bytes(v.semilla, x.que[:])%trozos].Write(b[:]); err != nil {
			return err
		}
	}
	v.juntas = v.juntas[:0]
	return nil
}

// sumar da a cada aporte sus fichas. Dentro de cada fichero van por orden de llegada: la primera es la que cuenta.
func (v *respuestas) sumar() error {
	suma := func(vistas map[[32]byte]struct{}, x respuesta) {
		if _, ya := vistas[x.que]; !ya {
			vistas[x.que] = struct{}{}
			v.aportes[x.de].fichas += int64(x.fichas)
		}
	}
	if v.fs == nil {
		vistas := map[[32]byte]struct{}{}
		for _, x := range v.juntas {
			suma(vistas, x)
		}
		return nil
	}
	if err := v.repartir(); err != nil {
		return err
	}
	for i, f := range v.fs {
		if err := v.w[i].Flush(); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		vistas, r := map[[32]byte]struct{}{}, bufio.NewReaderSize(f, 256<<10)
		for {
			var b [deUna]byte
			if _, err := io.ReadFull(r, b[:]); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return err
			}
			suma(vistas, respuesta{[32]byte(b[:32]), binary.LittleEndian.Uint32(b[32:]), binary.LittleEndian.Uint32(b[36:])})
		}
	}
	return nil
}

func (v *respuestas) cerrar() {
	for _, f := range v.fs {
		f.Close()
	}
	if v.d != "" {
		os.RemoveAll(v.d)
	}
}
