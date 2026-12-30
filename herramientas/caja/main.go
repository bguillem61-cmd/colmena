// Orden caja: cierra ficheros secretos para una sola persona. Solo los abren sus 12 palabras, así que la caja se puede guardar en
// cualquier sitio, también en uno que se pueda perder o copiar.
//
//	caja cerrar CÓDIGO CAJA.json FICHERO…     el código lo da «red cartera codigo-copia» o el programa, en «Tus 12 palabras»
//	caja abrir CAJA.json CARPETA              pide las 12 palabras y deja los ficheros en una carpeta nueva
//	caja ver CAJA.json                        dice para quién es y qué lleva, sin abrirla
//
// Es la misma cerradura que la copia de las llaves de los puestos (interno/copia): HPKE para el código público de una cartera.
package main

import (
	"bytes"
	"crypto/ecdh"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/cartera"
	"colmena/interno/cifrado"
	"colmena/interno/copia"
	"colmena/interno/sobre"
)

// Caja: lo que se ve sin abrirla no es secreto.
type Caja struct {
	LeeEsto  string   `json:"lee_esto"`
	V        int      `json:"v"`
	Creada   string   `json:"creada"`
	Codigo   string   `json:"codigo"`
	Ficheros []string `json:"ficheros"`
	Enc      string   `json:"enc"`
	Ct       string   `json:"ct"`
}

// id ata lo cerrado a lo que se lee por fuera: si alguien cambia algo, no se abre.
func (c Caja) id() string {
	return "rv1/caja|" + c.Creada + "|" + c.Codigo + "|" + strings.Join(c.Ficheros, "|")
}

const maxCaja = 4 << 20

func main() {
	if err := correr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "caja:", err)
		os.Exit(1)
	}
}

func correr(a []string) error {
	switch {
	case len(a) >= 4 && a[0] == "cerrar":
		return cerrar(a[1], a[2], a[3:], time.Now())
	case len(a) == 3 && a[0] == "abrir":
		p, err := cartera.LeerOculto("Escribe tus 12 palabras en orden, separadas por espacios (no se verán): ")
		if errors.Is(err, cartera.ErrSinPantalla) {
			p, err = cartera.LeerLinea(os.Stdin)
		}
		if err != nil {
			return err
		}
		return abrir(a[1], a[2], p)
	case len(a) == 2 && a[0] == "ver":
		c, err := leer(a[1])
		if err == nil {
			fmt.Printf("Hecha: %s\nLa abre: %s\nLleva: %s\n", c.Creada, c.Codigo, strings.Join(c.Ficheros, ", "))
		}
		return err
	}
	return errors.New("uso: caja cerrar CÓDIGO CAJA.json FICHERO… | abrir CAJA.json CARPETA | ver CAJA.json")
}

func cerrar(codigo, salida string, rutas []string, ahora time.Time) error {
	pub, err := copia.LeerCodigo(codigo)
	if err != nil {
		return err
	}
	dentro := map[string][]byte{}
	for _, r := range rutas {
		n := filepath.Base(r)
		if dentro[n] != nil {
			return fmt.Errorf("hay dos ficheros con el mismo nombre: %s", n)
		}
		if dentro[n], err = os.ReadFile(r); err != nil {
			return err
		}
	}
	c := Caja{LeeEsto: "Claves del proyecto, cerradas. Solo las abren las 12 palabras de la cartera de este código.", V: 1,
		Creada: ahora.UTC().Format(time.RFC3339), Codigo: copia.Codigo(pub)}
	for n := range dentro {
		c.Ficheros = append(c.Ficheros, n)
	}
	slices.Sort(c.Ficheros)
	b, err := json.Marshal(dentro)
	if err != nil {
		return err
	}
	enc, ct, _, err := cifrado.Cerrar(pub.Bytes(), c.id(), b)
	if err != nil {
		return err
	}
	c.Enc, c.Ct = sobre.B64.EncodeToString(enc), sobre.B64.EncodeToString(ct)
	if b, err = json.MarshalIndent(c, "", " "); err != nil {
		return err
	}
	f, err := os.OpenFile(salida, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // nunca encima de otra
	if err != nil {
		return err
	}
	if _, err = f.Write(append(b, '\n')); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	h := sha256.Sum256(append(b, '\n'))
	fmt.Printf("%s: %d ficheros cerrados para %s. Huella: %s\n", salida, len(dentro), c.Codigo, hex.EncodeToString(h[:8]))
	return nil
}

func leer(ruta string) (Caja, error) {
	var c Caja
	if i, err := os.Stat(ruta); err != nil {
		return c, err
	} else if i.Size() > maxCaja {
		return c, errors.New("es demasiado grande para ser una caja")
	}
	b, err := os.ReadFile(ruta)
	if err != nil {
		return c, err
	}
	if json.Unmarshal(b, &c) != nil || c.V != 1 || c.Enc == "" || c.Ct == "" {
		return c, fmt.Errorf("%s no es una caja, o está estropeada", ruta)
	}
	return c, nil
}

func abrir(ruta, carpeta, palabras string) error {
	c, err := leer(ruta)
	if err != nil {
		return err
	}
	w, err := cartera.DePalabras(palabras)
	if err != nil {
		return err
	}
	k, err := w.ClaveCopia()
	if err != nil {
		return err
	}
	dentro, err := c.abrir(k)
	if err != nil {
		return err
	}
	if r, err := repositorio(carpeta); err != nil {
		return err
	} else if r != "" {
		return fmt.Errorf("%s está dentro de un repositorio (%s): las claves podrían acabar publicadas. Elige una carpeta de fuera", carpeta, r)
	}
	if err := os.Mkdir(carpeta, 0o700); err != nil { // tiene que ser nueva: no se pisa nada
		return err
	}
	for n, b := range dentro {
		if err := os.WriteFile(filepath.Join(carpeta, n), b, 0o600); err != nil {
			return err
		}
	}
	fmt.Printf("%d ficheros en %s: %s\n", len(dentro), carpeta, strings.Join(c.Ficheros, ", "))
	return nil
}

// repositorio dice en qué repositorio de git está una carpeta que todavía no existe; vacío si en ninguno.
func repositorio(carpeta string) (string, error) {
	d, err := filepath.Abs(carpeta)
	if err != nil {
		return "", err
	}
	if d, err = filepath.EvalSymlinks(filepath.Dir(d)); err != nil {
		return "", err
	}
	for ; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d, nil
		}
		if d == filepath.Dir(d) {
			return "", nil
		}
	}
}

func (c Caja) abrir(k *ecdh.PrivateKey) (map[string][]byte, error) {
	if suyo := copia.Codigo(k.PublicKey()); suyo != c.Codigo {
		return nil, fmt.Errorf("esas palabras son de otra cartera: su código es %s", suyo)
	}
	enc, err1 := sobre.B64.DecodeString(c.Enc)
	ct, err2 := sobre.B64.DecodeString(c.Ct)
	b, _, err3 := cifrado.Abrir(k, c.id(), enc, ct)
	var dentro map[string][]byte
	if errors.Join(err1, err2, err3) != nil || json.NewDecoder(bytes.NewReader(b)).Decode(&dentro) != nil || len(dentro) != len(c.Ficheros) {
		return nil, errors.New("no se abre: está estropeada o alguien la ha cambiado")
	}
	for n := range dentro {
		if n != filepath.Base(n) || n == "." || n == ".." || !slices.Contains(c.Ficheros, n) {
			return nil, fmt.Errorf("lleva un nombre que no puede ser: %q", n)
		}
	}
	return dentro, nil
}
