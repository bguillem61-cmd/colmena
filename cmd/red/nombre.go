package main

// Cómo se llama aquí este programa. Con el paquete .deb la orden es «colmena», porque en esos sistemas «red» es otro programa; en una carpeta descargada es ./red. Quien copia una orden de la pantalla tiene que poder pegarla.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"

	"colmena/interno/app"
)

// miOrden es lo que hay que escribir en una terminal para llamar a este programa: lo mismo que se ha escrito esta vez.
func miOrden() string {
	if app.LeerClase() == "deb" {
		return strings.ToLower(app.Nombre)
	}
	return ordenDe(os.Args[0], runtime.GOOS)
}

// ordenDe arregla lo escrito para poder repetirlo. En Windows hay al lado otro programa, el de la ventana, que no escribe nada en la terminal: se nombra siempre el de las órdenes.
func ordenDe(escrito, so string) string {
	i := strings.LastIndexAny(escrito, `/\`)
	o := escrito[:i+1] + "red"
	if so != "windows" {
		return paraCopiar([]string{o})
	}
	if i >= 0 {
		o = strings.ReplaceAll(o, "/", `\`) + ".exe" // «./red.exe» no funciona en la ventana de órdenes, y «.\red.exe», en las dos
	}
	const raras = " ()&'"
	if strings.ContainsAny(o, raras) {
		o = rutaCorta(o)
	}
	switch {
	case !strings.ContainsAny(o, raras):
		return o
	case os.Getenv("PROMPT") != "": // lo pone cmd
		return `"` + o + `"`
	}
	return `& "` + o + `"` // y así lo entiende PowerShell, que es lo que se abre al pedir una terminal
}

// ordenPara es una orden entera, lista para copiar: con su nombre, con sudo si hace falta y con la carpeta de datos si no es la normal.
func ordenPara(datos string, args ...string) string {
	if datos != "" {
		if n, err := carpetaDatosNormal(); err != nil || filepath.Clean(n) != datos {
			args = append(args, "--datos", datos)
		}
	}
	o := miOrden()
	if runtime.GOOS != "windows" {
		o += " " + paraCopiar(args)
	} else {
		for _, a := range args {
			if strings.Contains(a, " ") {
				a = `"` + a + `"`
			}
			o += " " + a
		}
	}
	if os.Getenv("SUDO_USER") != "" || os.Geteuid() > 0 && (datos == datosDeServicio || len(args) > 1 && args[0] == "servicio" && args[1] != "ver") {
		o = "sudo " + o
	}
	return o
}

// enTexto encuentra las órdenes escritas dentro de una frase: entre comillas o paréntesis, detrás de dos puntos, en una lista o al principio de una línea con sangría. «La red contesta» no lo es.
var enTexto = sync.OnceValue(func() *regexp.Regexp {
	l := []string{"ayuda", "ORDEN"}
	for k := range ordenes {
		l = append(l, regexp.QuoteMeta(k))
	}
	return regexp.MustCompile(`(?m)(«|\(|: |, | o |^ {2,}|sudo )red (` + strings.Join(l, "|") + `)\b`)
})

// conMiOrden pone en un texto el nombre que tiene aquí este programa. En el código las órdenes se escriben siempre «red …».
func conMiOrden(texto string) string {
	o := miOrden()
	if o == "red" {
		return texto
	}
	return enTexto().ReplaceAllStringFunc(texto, func(x string) string {
		i := strings.LastIndex(x, "red ")
		return x[:i] + o + x[i+3:]
	})
}

// decir escribe en la terminal un texto que nombra alguna orden.
func decir(formato string, a ...any) { fmt.Print(conMiOrden(fmt.Sprintf(formato, a...))) }
