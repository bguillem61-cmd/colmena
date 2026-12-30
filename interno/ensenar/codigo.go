package ensenar

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sync"

	"colmena/mejora"
	"colmena/pruebas"
)

// codigoDentro es el Python que lleva el programa, con la misma forma que el repositorio: hay piezas de mejora/ que buscan
// pruebas/contable2.py dos carpetas más arriba.
var codigoDentro = sync.OnceValue(func() map[string][]byte {
	r := map[string][]byte{"pruebas/contable2.py": pruebas.Contable2}
	err := fs.WalkDir(mejora.Codigo, ".", func(ruta string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		r[path.Join("mejora", ruta)], err = mejora.Codigo.ReadFile(ruta)
		return err
	})
	if err != nil {
		panic(err) // va dentro del programa: no puede faltar
	}
	return r
})

// HuellaCodigo identifica el código de Python de este programa. Cambia si cambia una letra o un nombre.
var HuellaCodigo = sync.OnceValue(func() string {
	h := sha256.New()
	for _, n := range slices.Sorted(maps.Keys(codigoDentro())) {
		fmt.Fprintf(h, "%s %x\n", n, sha256.Sum256(codigoDentro()[n]))
	}
	return hex.EncodeToString(h.Sum(nil))
})

// ponerCodigo deja el código en una carpeta que lleva su huella, para que dos versiones del programa no se mezclen, y devuelve la carpeta
// desde la que se lanza: la que tiene dentro enjambre/, entrenar/ y lo demás. Si ya está, mira que siga igual.
func ponerCodigo(datos string) (string, error) {
	destino := filepath.Join(Carpeta(datos), "codigo", HuellaCodigo()[:16])
	if igualQueDentro(destino) {
		return filepath.Join(destino, "mejora"), nil
	}
	if err := os.MkdirAll(filepath.Dir(destino), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(destino), ".poniendo-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for n, b := range codigoDentro() {
		f := filepath.Join(tmp, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(f, b, 0o600); err != nil {
			return "", err
		}
	}
	if err := os.RemoveAll(destino); err != nil { // estaba a medias o alguien lo ha tocado
		return "", err
	}
	if err := os.Rename(tmp, destino); err != nil && !igualQueDentro(destino) { // otra copia del programa ha podido llegar antes
		return "", err
	}
	return filepath.Join(destino, "mejora"), nil
}

// igualQueDentro mira que en la carpeta esté todo el código, igual y sin nada más que se pueda ejecutar.
func igualQueDentro(carpeta string) bool {
	hay := 0
	err := filepath.WalkDir(carpeta, func(ruta string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n, err := filepath.Rel(carpeta, ruta)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(ruta)
		if err != nil {
			return err
		}
		if x, es := codigoDentro()[filepath.ToSlash(n)]; !es || !bytes.Equal(x, b) {
			return errors.New("no es el de dentro")
		}
		hay++
		return nil
	})
	return err == nil && hay == len(codigoDentro())
}
