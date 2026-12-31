// Orden firmar: firma el aviso de una versión nueva para los programas de los voluntarios. Hacen falta
// dos firmas de tres claves guardadas por personas distintas. La clave privada nunca sale de su fichero.
//
//	firmar crear CLAVE                                       crea una clave y escribe solo la parte pública
//	firmar poner CLAVE NOMBRE ENTRADA.json SALIDA.json       añade una firma a version.json o a uno ya firmado
//	firmar comprobar PÚBLICA,PÚBLICA,PÚBLICA FICHERO.json    dice si un programa lo aceptaría
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"colmena/interno/app"
	"colmena/interno/versiones"
)

func main() {
	if err := correr(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "firmar:", err)
		os.Exit(1)
	}
}

func correr(a []string) error {
	switch {
	case len(a) == 2 && a[0] == "crear" && !strings.HasPrefix(a[1], "-"): // «--help» no es un sitio donde dejar una clave
		return crear(a[1])
	case len(a) == 5 && a[0] == "poner":
		return poner(a[1], a[2], a[3], a[4])
	case len(a) == 3 && a[0] == "comprobar":
		return comprobar(a[1], a[2])
	}
	return errors.New("uso: firmar crear CLAVE | poner CLAVE NOMBRE ENTRADA SALIDA | comprobar CLAVES FICHERO")
}

func crear(ruta string) error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // nunca encima de otra clave
	if err != nil {
		return err
	}
	_, err = f.WriteString(hex.EncodeToString(priv.Seed()) + "\n")
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		fmt.Println(hex.EncodeToString(pub))
	}
	return err
}

func leerClave(ruta string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	s, err := hex.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(s) != ed25519.SeedSize {
		return nil, errors.New("el fichero no contiene una clave privada válida")
	}
	return ed25519.NewKeyFromSeed(s), nil
}

func poner(clave, nombre, entrada, salida string) error {
	k, err := leerClave(clave)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(entrada)
	if err != nil {
		return err
	}
	var f app.Firmado
	cuerpo := b
	if json.Unmarshal(b, &f) == nil && f.Cuerpo != "" {
		if cuerpo, err = base64.RawURLEncoding.Strict().DecodeString(f.Cuerpo); err != nil {
			return errors.New("el fichero firmado está mal codificado")
		}
	}
	var v versiones.Ficha
	if err := json.Unmarshal(cuerpo, &v); err != nil || v.V != 1 || v.Version == "" || len(v.Ficheros) == 0 {
		return errors.New("eso no es un aviso de versión")
	}
	if v.Caduca <= time.Now().Unix() {
		return errors.New("ese aviso ya ha caducado")
	}
	// Quien firma debe ver qué firma.
	fmt.Printf("Versión %s, vale hasta %s. Notas: %s\n", v.Version, time.Unix(v.Caduca, 0).UTC().Format("2006-01-02"), v.Notas)
	for _, x := range v.Ficheros {
		fmt.Printf("  %s  %s\n", x.Sha256, x.Nombre)
	}
	r, err := json.MarshalIndent(app.FirmarVersion(f, nombre, k, cuerpo), "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(salida, append(r, '\n'), 0o644)
}

func comprobar(claves, ruta string) error {
	k, err := app.LeerClaves(claves)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	v, err := app.ComprobarVersion(b, k, "", time.Now())
	if err != nil {
		return err
	}
	fmt.Printf("Bien firmado: versión %s, %d ficheros\n", v.Version, len(v.Ficheros))
	return nil
}
