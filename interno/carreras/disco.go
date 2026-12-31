package carreras

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"

	"colmena/interno/premios"
)

// escribir un fichero entero o nada.
func escribir(ruta string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(ruta), ".a-medias-")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		if err = os.Chmod(f.Name(), 0o644); err == nil {
			err = os.Rename(f.Name(), ruta)
		}
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func comprimir(b []byte) ([]byte, error) {
	var x bytes.Buffer
	z := gzip.NewWriter(&x)
	_, err := z.Write(b)
	err = errors.Join(err, z.Close()) // antes de coger lo escrito: al cerrar sale lo último
	return x.Bytes(), err
}

// enlazar da otro nombre al mismo fichero; donde no se pueda, lo copia.
func enlazar(de, a string) error {
	if os.Link(de, a) == nil {
		return nil
	}
	b, err := os.ReadFile(de)
	if err != nil {
		return err
	}
	return os.WriteFile(a, b, 0o644)
}

// cortar copia las primeras n líneas de la cadena que hay en el disco.
func (k *carrera) cortar(a string, n int) error {
	k.ojo.RLock() // que no la cambien por otra mientras se copia; crecer por detrás no molesta
	defer k.ojo.RUnlock()
	return lineas(filepath.Join(k.dir, premios.FApuntes), 0, n, func(r *bufio.Reader, _ int) error {
		f, err := os.Create(a)
		if err != nil {
			return err
		}
		defer f.Close()
		for range n {
			l, err := r.ReadBytes('\n')
			if err != nil {
				return err
			}
			if _, err := f.Write(l); err != nil {
				return err
			}
		}
		return f.Close()
	})
}

// lineas deja un lector al principio de la línea desde, y dice hasta cuál se quiere.
func lineas(ruta string, desde, hasta int, f func(*bufio.Reader, int) error) error {
	x, err := os.Open(ruta)
	if errors.Is(err, os.ErrNotExist) && hasta == 0 {
		return f(bufio.NewReader(bytes.NewReader(nil)), 0)
	}
	if err != nil {
		return err
	}
	defer x.Close()
	r := bufio.NewReaderSize(x, 1<<16)
	for range desde {
		if err := saltarLinea(r); err != nil {
			return err
		}
	}
	return f(r, hasta-desde)
}

func saltarLinea(r *bufio.Reader) error {
	for {
		_, err := r.ReadSlice('\n')
		if err == nil || !errors.Is(err, bufio.ErrBufferFull) {
			return err
		}
	}
}

// anadir pone unas líneas detrás de la cadena que hay en el disco. n son las que tenía: si en el disco sobra algo, es que la última vez se cortó a
// mitad, y se quita.
func (k *carrera) anadir(n int, ls [][]byte) error {
	return anadirEn(filepath.Join(k.dir, premios.FApuntes), n, ls)
}

func anadirEn(ruta string, n int, ls [][]byte) error {
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
	var hasta int64
	for range n {
		l, err := r.ReadSlice('\n')
		hasta += int64(len(l))
		for errors.Is(err, bufio.ErrBufferFull) {
			l, err = r.ReadSlice('\n')
			hasta += int64(len(l))
		}
		if err != nil {
			return err
		}
	}
	if err := f.Truncate(hasta); err != nil {
		return err
	}
	if _, err := f.Seek(hasta, io.SeekStart); err != nil {
		return err
	}
	var b bytes.Buffer
	for _, l := range ls {
		b.Write(l)
		b.WriteByte('\n')
	}
	if _, err := f.Write(b.Bytes()); err != nil {
		return err
	}
	return f.Close()
}
