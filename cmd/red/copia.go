package main

import (
	"context"
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/claves"
	"colmena/interno/copia"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// --- En el servidor ---

// maquina es lo que recibe al nacer un servidor creado por los guiones de despliegue.
type maquina struct{ id, ficheroCodigo, codigo, paraCopia string }

func (m *maquina) opciones(op *flag.FlagSet) {
	op.StringVar(&m.id, "id", "", "nombre del servidor")
	op.StringVar(&m.ficheroCodigo, "codigo", "", "fichero con el código de un solo uso con el que se creó la máquina")
	op.StringVar(&m.paraCopia, "codigo-copia", "", "código de la cartera que podrá abrir la copia de las llaves de sus puestos (red cartera codigo-copia)")
}

// abrir lee o crea las claves de este servidor, guarda las recuperadas que le hayan mandado y cierra la copia de las de sus
// puestos. Se hace en cada arranque: así la copia es siempre la de las llaves que hay. Que algo de eso falle no lo para.
func (m *maquina) abrir(datos string, puestos []int, avisar func(string, error)) (*claves.Claves, []byte, error) {
	if m.ficheroCodigo != "" {
		b, err := os.ReadFile(m.ficheroCodigo)
		if err != nil {
			return nil, nil, err
		}
		m.codigo = strings.TrimSpace(string(b))
	}
	if m.paraCopia != "" {
		if m.id == "" || m.codigo == "" {
			return nil, nil, malUso("--codigo-copia necesita --id y --codigo")
		}
		if _, err := copia.LeerCodigo(m.paraCopia); err != nil {
			return nil, nil, malUso("--codigo-copia: %v", err)
		}
	}
	k, err := claves.AbrirOCrear(datos, puestos)
	if err != nil {
		return nil, nil, err
	}
	if k, err = copia.Recibir(datos, k); err != nil {
		avisar("no puedo guardar las llaves recuperadas", err)
	}
	if m.paraCopia == "" || len(k.Puestos) == 0 {
		return k, nil, nil
	}
	p, err := copia.Cerrar(m.paraCopia, m.id, k.Puestos)
	if err != nil {
		avisar("no puedo cerrar la copia de las llaves", err)
		return k, nil, nil
	}
	b, err := json.Marshal(p)
	return k, b, err
}

// --- Órdenes para quien tiene las 12 palabras ---

func carteraCodigoCopia(_ context.Context, o opCartera, args []string) error {
	if _, err := o.leer(args, 0, ""); err != nil {
		return err
	}
	w, err := o.abrir()
	if err != nil {
		return err
	}
	c, err := codigoDe(w)
	if err != nil {
		return err
	}
	fmt.Println(c)
	fmt.Fprintln(os.Stderr, "\nEste código no es secreto. Los servidores cierran con él la copia de las llaves de sus puestos y solo la abren las 12 palabras\nde esta cartera. Si las pierdes, esa copia no la abre nadie: tenlas en papel antes de dar el código.")
	return nil
}

func codigoDe(w *cartera.Cartera) (string, error) {
	k, err := w.ClaveCopia()
	if err != nil {
		return "", err
	}
	return copia.Codigo(k.PublicKey()), nil
}

const ayudaCopia = `Uso: red silla copia ver FICHERO       para qué puestos vale una copia de las llaves
     red silla copia probar FICHERO    pide tus 12 palabras y comprueba que la abren, sin enseñar ni guardar nada
`

func sillaCopia(_ context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(conMiOrden(ayudaCopia))
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer con la copia: ver o probar")
		}
		return nil
	}
	if args[0] != "ver" && args[0] != "probar" {
		return malUso("no conozco «silla copia %s»: puede ser ver o probar", args[0])
	}
	op := opciones("silla copia " + args[0])
	s, err := leerMezcladas(op, args[1:])
	if err != nil {
		return err
	}
	if len(s) != 1 {
		return malUso("hace falta un fichero: red silla copia %s copia-llaves-….json", args[0])
	}
	f, err := copia.Leer(s[0])
	if err != nil {
		return err
	}
	bien := ""
	if args[0] == "probar" {
		k, err := pedirPalabras(f.Codigo)
		if err != nil {
			return err
		}
		if err := f.Probar(k); err != nil {
			return err
		}
		bien = "  bien"
	}
	fmt.Printf("Copia del %s. Huella: %s\nSolo la abre la cartera con el código %s\n\n", f.Creada, f.Huella, f.Codigo)
	llaves := 0
	var faltan []string
	for n := range tipos.NumPuestos {
		antes := llaves
		for _, p := range f.Paquetes {
			if d := p.Puestos[n]; d != "" {
				fmt.Printf("  puesto %d  servidor %s  %s%s\n", n+1, p.Servidor, d, bien)
				llaves++
			}
		}
		if llaves == antes {
			faltan = append(faltan, fmt.Sprint(n+1))
		}
	}
	fmt.Println()
	if len(faltan) > 0 {
		return fmt.Errorf("esta copia no vale: le faltan los puestos %s", strings.Join(faltan, ", "))
	}
	if llaves > tipos.NumPuestos {
		fmt.Println("Hay puestos con dos llaves: están pasando de un servidor a otro, y vale la de quien lo ocupe en cada momento.")
	}
	if bien == "" {
		fmt.Println(conMiOrden("Tiene los nueve puestos. Que se abra solo lo saben tus 12 palabras: red silla copia probar FICHERO"))
	} else {
		fmt.Println("Tus 12 palabras abren las llaves de los nueve puestos y cada una es la de su dirección. No se han enseñado ni guardado.")
	}
	return nil
}

func sillaRecuperar(ctx context.Context, args []string) error {
	op := opciones("silla recuperar")
	rutaRed, ruta := op.String("red", "", "otra red.json"), op.String("copia", "", "fichero con la copia de las llaves")
	puestos := op.String("puestos", "", "puestos que llevaba el servidor perdido, de 1 a 9 y separados por comas")
	para := op.String("para", "", "código del servidor nuevo: deja las llaves en un fichero que solo puede abrir él")
	datos := op.String("datos", "", "carpeta de datos del servidor nuevo, si es este mismo ordenador")
	salida := op.String("salida", "", "con --para: fichero nuevo donde dejarlas (normal: llaves-2-5-8.json, según los puestos)")
	confirmo := op.String("confirmo", "", "frase exacta, solo si el servidor viejo todavía contesta o no se puede saber")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	if *ruta == "" || *puestos == "" || (*datos == "") == (*para == "") {
		return malUso("hacen falta --copia, --puestos y uno de estos dos: --para CÓDIGO (el servidor nuevo es otro) o --datos CARPETA (es este ordenador)")
	}
	var ns []int
	for _, x := range porComas(*puestos) {
		if len(x) != 1 || x < "1" || x > "9" || slices.Contains(ns, int(x[0]-'1')) {
			return malUso("--puestos son números de 1 a 9 distintos, separados por comas")
		}
		ns = append(ns, int(x[0]-'1'))
	}
	f, err := copia.Leer(*ruta)
	if err != nil {
		return err
	}
	if *para != "" {
		if p, err := copia.LeerCodigo(*para); err != nil {
			return malUso("--para: %v", err)
		} else if copia.Codigo(p) == f.Codigo {
			return malUso("--para es el código del servidor nuevo, y ese es el tuyo")
		}
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	// Las llaves que hacen falta son las de quien ocupa ahora cada puesto: puede haber relevado al que dice red.json.
	conf := vivas.Config{Red: red}
	if c, err := cadena.Abrir(ctx, red, nil); err == nil {
		conf.Cadena = c
	}
	seg, err := vivas.Nuevo(conf)
	if err != nil {
		return err
	}
	if seg.Refrescar(ctx) != nil {
		fmt.Fprintln(os.Stderr, seg.Aviso())
	}
	quienes := map[int]string{}
	for _, n := range ns {
		quienes[n] = sobre.Dir(seg.Historia().Titular(n).Quien)
		if !slices.Contains(f.Puestos()[n], quienes[n]) {
			return fmt.Errorf("esta copia no es de esta red o es de antes de un relevo: no guarda la llave de quien ocupa el puesto %d, %s", n+1, quienes[n])
		}
	}
	if *confirmo != fraseViejoApagado {
		if err := viejoApagado(ctx, seg, red, quienes); err != nil {
			return err
		}
	}
	k, err := pedirPalabras(f.Codigo)
	if err != nil {
		return err
	}
	llaves, err := f.Abrir(k, quienes)
	if err != nil {
		return err
	}
	if *datos != "" {
		dir, err := carpetaDatos(*datos) // lo que escriba aquí el administrador acaba a nombre de quien lleva el servidor
		if err != nil {
			return err
		}
		if err := claves.Anadir(dir, llaves); err != nil {
			return err
		}
		fmt.Printf("Las llaves de los puestos %s ya están en %s. Vuelve a arrancar ese servidor para que las use.\n", *puestos, dir)
	} else {
		p, err := copia.Cerrar(*para, "", llaves)
		if err != nil {
			return err
		}
		if *salida == "" {
			*salida = "llaves-" + strings.Join(porComas(*puestos), "-") + ".json"
		}
		if err := escribirNuevo(*salida, p); err != nil {
			return err
		}
		fmt.Printf("Las llaves de los puestos %s están en %s, cerradas: solo las puede abrir el servidor nuevo. Ya se lo puedes mandar\na quien lo lleva, por donde quieras.\n", *puestos, *salida)
	}
	fmt.Println("\nIMPORTANTE: dos servidores no pueden usar la misma llave a la vez. El viejo tiene que estar borrado o apagado para siempre.")
	return nil
}

// escribirNuevo guarda un fichero que no existía.
func escribirNuevo(ruta string, v any) error {
	h, err := os.OpenFile(ruta, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(h).Encode(v), h.Close())
}

// pedirPalabras pide las 12 palabras sin que se vean y da la clave que abre lo cerrado para ese código. No guarda nada.
func pedirPalabras(codigo string) (*ecdh.PrivateKey, error) {
	p, err := cartera.LeerOculto("Escribe tus 12 palabras en orden, separadas por espacios (no se verán): ")
	if errors.Is(err, cartera.ErrSinPantalla) {
		p, err = cartera.LeerLinea(os.Stdin)
	}
	if err != nil {
		return nil, fmt.Errorf("no he podido leer las palabras: %w", err)
	}
	w, err := cartera.DePalabras(p)
	if err != nil {
		return nil, err
	}
	k, err := w.ClaveCopia()
	if err != nil {
		return nil, err
	}
	if suyo := copia.Codigo(k.PublicKey()); suyo != codigo {
		return nil, fmt.Errorf("esas palabras son de otra cartera: su código es %s", suyo)
	}
	return k, nil
}

const fraseViejoApagado = "el servidor viejo esta apagado y no volvera"

// viejoApagado se niega si alguno de esos puestos contesta todavía, donde dice red.json o donde se haya anunciado después.
func viejoApagado(ctx context.Context, seg *vivas.Seguidor, red perfil.Red, quienes map[int]string) error {
	fmt.Fprintln(os.Stderr, "Miro si el servidor viejo contesta todavía…")
	contestan := seg.Copiar(ctx)
	h := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
	h.Timeout = 10 * time.Second
	var vivos []string
	for _, n := range slices.Sorted(maps.Keys(quienes)) {
		for _, u := range slices.Compact([]string{red.Puestos[n].URL, seg.URL(n)}) {
			if u == "" {
				continue
			}
			var e struct {
				Dir string `json:"dir"`
			}
			estado, err := enlace.Pedir(ctx, h, http.MethodGet, u+"/v1/estado", nil, &e, enlace.MaxCuerpo)
			var no *enlace.Fallo
			otro := err == nil && !strings.EqualFold(e.Dir, quienes[n]) || errors.As(err, &no) && no.Codigo == "no_aqui"
			if estado != 0 && !otro { // ante la duda, está vivo
				vivos = append(vivos, fmt.Sprintf("el puesto %d contesta en %s", n+1, u))
			}
		}
	}
	por := strings.Join(vivos, "\n  ")
	if len(vivos) == 0 {
		if contestan > 0 {
			return nil
		}
		por = "no contesta ningún servidor de la red, así que no sé si el viejo sigue en marcha. ¿Tiene internet este ordenador?"
	}
	return fmt.Errorf(`no recupero nada todavía:
  %s
Dos servidores con la misma llave a la vez se estorban y pueden firmar cosas distintas. Borra antes el viejo.
Si estás seguro de que no va a volver, repite la orden añadiendo:
  --confirmo "%s"`, por, fraseViejoApagado)
}
