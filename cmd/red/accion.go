package main

// «red silla accion»: lo que deciden los nueve puestos además de los pagos. Lo que hace un servidor por su cuenta está en acciones.go.

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/cadena"
	"colmena/interno/notas"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

const ayudaAccion = `Uso: red silla accion ORDEN [opciones]

Además de los pagos, los nueve puestos deciden cinco cosas y ninguna más: con qué modelo y qué ejercicios se trabaja (una
«vigencia»), la nota de cada semana (cuánto ha mejorado el modelo), qué versión del programa se ofrece a todos, quién ocupa un
puesto y en qué se gasta el fondo común.
Hacen falta 6 firmas, se anuncia 7 días antes y, en ese tiempo, 3 puestos pueden pararlo.

  redactar vigencia|version|puesto|pago|nota
                                  escribe una decisión en un fichero y explica qué hará. No envía nada
  firmar FICHERO                  la firma con tu puesto, después de comprobarla. Una versión del programa, mejor después de
                                  construirla tú: con --construida CARPETA se comparan las huellas
  enviar FICHERO                  reúne las firmas de los nueve puestos y, si bastan, la anuncia
  ver [FICHERO | 0x…]             qué hay anunciado, quién ha firmado y cuándo se puede hacer
  vetar FICHERO | 0x…             la para: hacen falta los vetos de 3 puestos
  ejecutar FICHERO | 0x…          la hace, cuando ha terminado su aviso. Lo puede hacer cualquiera, y los servidores cuyos
                                  puestos la firmaron lo hacen solos

Los puestos de los servidores del proyecto firman solo lo que permite una orden firmada por su dueño.
Cada una tiene su ayuda: red silla accion enviar --help
`

func sillaAccion(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "ayuda" {
		fmt.Print(ayudaAccion)
		if len(args) == 0 {
			return malUso("falta decir qué quieres hacer")
		}
		return nil
	}
	f, ok := map[string]func(context.Context, []string) error{"redactar": accionRedactar, "firmar": accionFirmar, "enviar": accionEnviar,
		"ver": accionVer, "vetar": accionVetar, "ejecutar": accionEjecutar}[args[0]]
	if !ok {
		return malUso("no conozco «silla accion %s»: puede ser redactar, firmar, enviar, ver, vetar o ejecutar", args[0])
	}
	return f(ctx, args[1:])
}

// decisor es lo que necesitan todas: la red, la cadena y cómo llegar a los puestos y a las puertas.
type decisor struct {
	red    perfil.Red
	c      *cadena.Cliente
	h      *http.Client
	sil    *vivas.Seguidor
	datos  string         // carpeta de datos
	cuenta common.Address // la que paga la comisión, si se va a enviar algo
}

func opcionesAccion(nombre string, manda bool) opCartera {
	return opcionesDecisor("silla accion "+nombre, manda)
}

func opcionesDecisor(nombre string, manda bool) opCartera {
	fs := opciones(nombre)
	o := opCartera{fs: fs, red: fs.String("red", "", "otra red.json"), datos: fs.String("datos", "", "carpeta de datos, con tu cartera"), paga: new(string)}
	if manda {
		o.paga = fs.String("paga", "", "fichero con la clave de otra cartera que paga la comisión (normal: tu cuenta)")
		o.si = fs.Bool("si", false, "no preguntar antes de enviar")
	}
	return o
}

func (o opCartera) decisor(ctx context.Context, manda bool) (*decisor, error) {
	d := &decisor{}
	var err error
	if d.datos, err = carpetaDatos(*o.datos); err != nil {
		return nil, err
	}
	var k *ecdsa.PrivateKey
	if manda && *o.paga == "" {
		w, err := o.abrir()
		if err != nil {
			return nil, fmt.Errorf("%w. Para pagar la comisión con otra cartera: --paga FICHERO", err)
		}
		k = w.ClaveCuenta()
	}
	if d.red, d.c, err = o.conectarPara(ctx, k); err != nil {
		return nil, err
	}
	d.cuenta, _ = d.c.Paga()
	d.h = enlace.NuevoHTTP(d.red.Perfil.Nombre == "local")
	var anunciadas []string
	d.sil, err = vivas.Nuevo(vivas.Config{Red: d.red, Cadena: d.c, HTTP: d.h, Puertas: func() []string {
		l, _ := enlace.LeerPuertas(d.datos)
		return slices.Concat(l, enlace.PuertasVistas(d.datos, d.red.Perfil.Nombre == "local"), anunciadas)
	}})
	if err == nil { // las del Registro: puede que ya no quede ninguna de red.json
		anunciadas, _ = d.sil.PuertasAnunciadas(ctx)
	}
	return d, err
}

func (d *decisor) traer() vigencias.Traer { return vigencias.DePuertas(d.h, d.sil.Puertas) }

// mesa abre la del puesto de esta persona.
func (d *decisor) mesa(k *ecdsa.PrivateKey, sinAnterior bool) (*acciones.Mesa, error) {
	return acciones.NuevaMesa(acciones.Config{Red: d.red, Clave: k, Dir: deCartera(d.datos, d.red.Contratos.Liquidador), Cadena: d.c, Traer: d.traer(), Hay: d.hay(), SinAnterior: sinAnterior, Nota: d.repetirNota})
}

func leerAccion(ruta string) (acciones.Accion, error) {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return acciones.Accion{}, err
	}
	a, err := acciones.Leer(b)
	if err != nil {
		return a, fmt.Errorf("%s: %w", ruta, err)
	}
	return a, nil
}

var reID = regexp.MustCompile(`^0x[0-9a-f]{64}$`)

// anunciada busca en la cadena una acción por su identificador o por su fichero, y dice cómo va: vacío si no está.
func (d *decisor) anunciada(ctx context.Context, cual string) (a cadena.Anuncio, estado string, err error) {
	if x := strings.ToLower(cual); reID.MatchString(x) {
		a.ID = common.HexToHash(x)
	} else {
		f, err := leerAccion(cual)
		if err == nil {
			_, a.ID, err = f.ParaElContrato(d.red)
		}
		if err != nil {
			return a, "", err
		}
	}
	ahora, err := d.c.Ahora(ctx)
	if err != nil {
		return a, "", err
	}
	l, err := d.c.Acciones(ctx, 0)
	if err != nil {
		return a, "", err
	}
	for _, x := range l {
		if x.ID == a.ID {
			return x, x.Estado(ahora, d.red.Perfil.Dia), nil
		}
	}
	return a, "", nil
}

// contarAnunciada dice en qué punto está una acción que ya está en la cadena.
func (d *decisor) contarAnunciada(a cadena.Anuncio, estado string) string {
	hasta := acciones.Fecha(a.Hasta(d.red.Perfil.Dia))
	switch estado {
	case cadena.AccionEspera:
		return fmt.Sprintf("Anunciada. Se podrá hacer desde el %s hasta el %s.", acciones.Fecha(a.Cuando), hasta)
	case cadena.AccionLista:
		return fmt.Sprintf("Ya la puede hacer cualquiera, hasta el %s.", hasta)
	case cadena.AccionHecha:
		return "Ya está hecha."
	case cadena.AccionVetada:
		return "La han vetado: no se hará."
	}
	return "Nadie la hizo a tiempo y ya no vale."
}

// contarDespues dice cómo ha quedado tras enviar algo.
func (d *decisor) contarDespues(ctx context.Context, id [32]byte) error {
	a, estado, err := d.anunciada(ctx, acciones.Texto(id))
	if err == nil && estado == "" {
		err = errors.New("la transacción ha ido bien, pero todavía no veo la acción en la cadena")
	}
	if err == nil {
		fmt.Printf("%s\nSu identificador es %s\n", d.contarAnunciada(a, estado), acciones.Texto(id))
	}
	return err
}

// preguntar mira qué tienen firmado los nueve puestos, cada uno donde esté ahora.
func (d *decisor) preguntar(ctx context.Context) (v [tipos.NumPuestos]acciones.Visto, titulares [9]cadena.Asiento, err error) {
	if titulares, err = d.c.Asientos(ctx); err != nil {
		return v, titulares, err
	}
	if err = d.sil.Refrescar(ctx); err != nil {
		return v, titulares, err
	}
	d.sil.Copiar(ctx)
	_ = enlace.ApuntarVistas(d.datos, time.Now().Unix(), d.sil.Contestan()...) // solo es una ayuda para la próxima vez
	return acciones.Preguntar(ctx, d.h, d.sil.URL), titulares, nil
}

// reunir junta lo que enseñan los nueve puestos con lo que hay firmado en esta carpeta de datos, y lo cuenta.
func (d *decisor) reunir(ctx context.Context, id, resumen [32]byte, veto bool) (f acciones.Firmas, err error) {
	aqui, err := acciones.LeerCarpeta(deCartera(d.datos, d.red.Contratos.Liquidador))
	if err != nil {
		return f, err
	}
	vistos, titulares, err := d.preguntar(ctx)
	if err != nil {
		return f, err
	}
	f = acciones.Buscar(vistos, aqui, titulares, id, resumen, veto)
	bien := "firma"
	if veto {
		bien = "veta"
	}
	for i := range f.De {
		t := bien
		if f.De[i] == nil {
			t = f.PorQue[i]
		}
		fmt.Printf("  puesto %d: %s\n", i+1, t)
	}
	return f, nil
}

func faltan(tras bool) int {
	if tras {
		return tipos.SuperQuorum
	}
	return tipos.Quorum
}

// --- Redactar ---

func accionRedactar(ctx context.Context, args []string) error {
	que := ""
	if len(args) > 0 {
		que, args = args[0], args[1:]
	}
	if !slices.Contains([]string{"vigencia", "version", "puesto", "pago", "nota"}, que) {
		return malUso("di qué quieres decidir: red silla accion redactar vigencia, version, puesto, pago o nota")
	}
	o := opcionesAccion("redactar "+que, false)
	texto := func(nombre, ayuda string) *string { return o.fs.String(nombre, "", ayuda) }
	motivo := texto("motivo", "por qué, en una frase. Lo leerá todo el mundo")
	dias := o.fs.Int64("dias", 3, "días de la red para reunir las firmas, 14 como mucho")
	tras := o.fs.Bool("tras-veto", false, "confirma algo que ya se vetó: hacen falta 8 firmas y no se podrá parar")
	salida := texto("salida", "nombre del fichero nuevo; de una vigencia, de la carpeta nueva")
	var numero *int
	var entra, a, monedas, ficha, direccion, nota *string
	var v nuevaVigencia
	switch que {
	case "puesto":
		numero, entra = o.fs.Int("numero", 0, "puesto que cambia de manos, de 1 a 9"), texto("entra", "cuenta que lo ocupará; antes debe aceptarlo con «red silla aceptar»")
	case "pago":
		a, monedas = texto("a", "cuenta que cobra"), texto("monedas", "cuántas, por ejemplo 1200,5")
	case "version":
		ficha = texto("ficha", "fichero version.json con los paquetes y sus huellas: lo escribe «herramientas/paquete publicar»")
		direccion = texto("direccion", "dirección de internet donde has publicado esa ficha, p. ej. https://red.ejemplo/0.2.0/version.json. Los paquetes, donde diga ella o a su lado")
	case "nota":
		nota = texto("nota", "fichero nota.json de la semana: lo escribe «python -m premios.nota preparar»")
		direccion = texto("direccion", "dirección de internet donde has publicado ese fichero, p. ej. https://red.ejemplo/notas/7/nota.json. El examen, donde diga él")
	case "vigencia":
		v = nuevaVigencia{texto("campana", "fichero de la campaña; varios, separados por comas, si se hacen varios trabajos a la vez"),
			texto("factor", "cuánto vale cada punto de cada campaña, en milésimas y en el mismo orden; vacío = 1000 para todas"),
			texto("manifiesto", "fichero con el manifiesto del modelo"), texto("banco", "fichero con el banco de ejercicios, uno por campaña"),
			texto("direccion", "carpeta de internet donde vas a publicar sus ficheros, p. ej. https://red.ejemplo/vigencias/1"),
			texto("desde", "día en que empieza, como 2027-01-31 (hora UTC); vacío = lo antes posible"),
			texto("mejora", "para que el modelo de ahora lleve lo que ha aprendido en una carrera: el fichero .gguf que abre el motor. Antes, los puestos tienen que haber aprobado su nota"),
			texto("aprendido", "con --mejora, lo mismo tal como salió de la carrera: su adapter_model.safetensors")}
	}
	if err := leer(o.fs, args); err != nil {
		return err
	}
	switch {
	case o.fs.NArg() > 0:
		return malUso("sobra «%s»", o.fs.Arg(0))
	case *motivo == "":
		return malUso("falta --motivo: por qué, en una frase")
	case *dias < 1 || *dias > acciones.DiasParaFirmar:
		return malUso("--dias va de 1 a %d", acciones.DiasParaFirmar)
	}
	d, err := o.decisor(ctx, false)
	if err != nil {
		return err
	}
	ahora, err := d.c.Ahora(ctx)
	if err != nil {
		return err
	}
	x := acciones.Accion{V: 1, Red: strings.ToLower(d.red.Contratos.Liquidador), Motivo: *motivo, TrasVeto: *tras, Caduca: time.Unix(ahora+*dias*d.red.Perfil.Dia, 0).UTC()}
	switch que {
	case "puesto":
		i, err := numeroSilla(*numero)
		if err != nil {
			return err
		}
		nueva, err := direccionEscrita(*entra)
		if err != nil {
			return malUso("--entra: %v", err)
		}
		l, err := d.c.Asientos(ctx)
		if err != nil {
			return err
		}
		x.Puesto = &acciones.Puesto{Numero: i + 1, Sale: sobre.Dir(l[i].Quien), Entra: sobre.Dir(nueva)}
	case "pago":
		cobra, err := direccionEscrita(*a)
		if err != nil {
			return malUso("--a: %v", err)
		}
		v, err := leerCantidad(*monedas)
		if err != nil {
			return malUso("--monedas: %v", err)
		}
		x.Pago = &acciones.Pago{A: sobre.Dir(cobra), Monedas: cadena.Unidades(v, 18)}
	case "version":
		if x.Version, err = d.redactarVersion(ctx, *ficha, *direccion); err != nil {
			return err
		}
	case "nota":
		b, err := os.ReadFile(*nota)
		if err != nil {
			return malUso("--nota: %v", err)
		}
		n, err := notas.Leer(b)
		if err != nil {
			return fmt.Errorf("%s: %w", *nota, err)
		}
		x.Nota = &acciones.Nota{Semana: n.Semana, Sha256: sobre.ID(b), Direccion: *direccion}
	case "vigencia":
		return d.redactarVigencia(ctx, x, v, *salida)
	}
	t, err := x.Explicar(d.red)
	if err != nil {
		return err
	}
	if *salida == "" {
		*salida = "accion-" + que + ".json"
	}
	if err := escribirNuevos("", map[string][]byte{*salida: x.Fichero()}); err != nil {
		return err
	}
	fmt.Println(t)
	err = acciones.RevisarCon(ctx, acciones.Config{Red: d.red, Cadena: d.c, Traer: d.traer(), Hay: d.hay(), Nota: d.repetirNota}, x)
	if no, si := cadena.EsRechazo(err); si && no.Nombre == "SinConsentimiento" {
		fmt.Print("Quien entra todavía no lo ha aceptado, y sin eso los puestos no la firman. Un servidor del proyecto lo hace solo cuando se\nle permite; una persona, con: red silla aceptar\n\n")
	} else if err != nil {
		fmt.Printf("OJO: ahora mismo los puestos no la firmarían: %v.\n\n", err)
	}
	comoSigue(*salida)
	return nil
}

// conLoAprendido hace la ficha del modelo de ahora con lo que acaba de aprender, y las mismas campañas para ella. motor es el fichero que abre el motor y sabe, lo mismo
// tal como salió de la carrera. Lo que haya que publicar lo deja en ficheros.
func (d *decisor) conLoAprendido(ctx context.Context, l vigencias.Lista, motor, sabe, donde string, ficheros map[string][]byte) ([]vigencias.Trabajo, error) {
	m, err := os.ReadFile(motor)
	if err != nil {
		return nil, err
	}
	s, err := os.ReadFile(sabe)
	if err != nil {
		return nil, err
	}
	ficheros[sobre.ID(m)], ficheros[sobre.ID(s)] = m, s
	// Se cambia solo lo que toca: lo demás de cada fichero se queda como está, también lo que este programa no conozca.
	cambiar := func(sha, campo string, valor any) (string, error) {
		b, err := vigencias.Pedir(ctx, d.traer(), sha, "")
		if err != nil {
			return "", err
		}
		x := map[string]json.RawMessage{}
		if err := json.Unmarshal(b, &x); err != nil {
			return "", err
		}
		if x[campo], err = json.Marshal(valor); err != nil {
			return "", err
		}
		if b, err = json.Marshal(x); err != nil {
			return "", err
		}
		ficheros[sobre.ID(b)] = b
		return sobre.ID(b), nil
	}
	u := l.Ultima().Trabajos
	man, err := cambiar(u[0].Manifiesto, "parche", tipos.Parche{Tipo: "lora", Archivo: filepath.Base(motor), Bytes: int64(len(m)), Sha256: sobre.ID(m), Escala: "1.0",
		Fuentes: []string{donde + "/" + sobre.ID(m)}, Etiqueta: "experimental", Aprendido: sobre.ID(s)})
	if err != nil {
		return nil, err
	}
	var r []vigencias.Trabajo
	for _, t := range u {
		if t.Campana, err = cambiar(t.Campana, "manifiesto", man); err != nil {
			return nil, err
		}
		t.Manifiesto = man
		r = append(r, t)
	}
	return r, nil
}

func comoSigue(ruta string) {
	fmt.Printf(`Está en %s. No se ha enviado nada. Ahora:
  - Quien lleva los servidores del proyecto la permite en una orden: ensayo.py orden --permitir %s
  - Quien tenga su propio puesto la firma: red silla accion firmar %s
  - Con las firmas, cualquiera la anuncia: red silla accion enviar %s
`, ruta, ruta, ruta, ruta)
}

// nuevaVigencia son las opciones con las que se hace una: o los ficheros de un modelo y sus ejercicios, o lo que ha aprendido el de ahora.
type nuevaVigencia struct{ campana, factor, manifiesto, banco, direccion, desde, mejora, aprendido *string }

// redactarVigencia escribe la vigencia que toca y deja juntos los ficheros que hay que publicar. Comprueba aquí lo mismo que
// comprobará cada puesto.
func (d *decisor) redactarVigencia(ctx context.Context, x acciones.Accion, o nuevaVigencia, salida string) error {
	campanas, factores := porComas(*o.campana), porComas(*o.factor)
	switch {
	case *o.mejora != "" || *o.aprendido != "":
		if *o.mejora == "" || *o.aprendido == "" || *o.direccion == "" {
			return malUso("para que el modelo de ahora lleve lo aprendido hacen falta --mejora, --aprendido y --direccion")
		}
		if len(campanas)+len(factores) != 0 || *o.manifiesto != "" || *o.banco != "" {
			return malUso("con --mejora, el modelo y los ejercicios son los de ahora: sobran --campana, --factor, --manifiesto y --banco")
		}
	case len(campanas) == 0 || *o.manifiesto == "" || *o.banco == "" || *o.direccion == "":
		return malUso("para una vigencia hacen falta --campana, --manifiesto, --banco y --direccion; o --mejora, --aprendido y --direccion")
	case len(factores) != 0 && len(factores) != len(campanas):
		return malUso("--factor lleva un número por campaña")
	}
	l, err := vigencias.Cargar(ctx, d.red, d.c, d.traer())
	if err != nil {
		return err
	}
	donde := strings.TrimRight(*o.direccion, "/")
	ficheros := map[string][]byte{} // por su sha256
	var trabajos []vigencias.Trabajo
	if *o.mejora != "" {
		if trabajos, err = d.conLoAprendido(ctx, l, *o.mejora, *o.aprendido, donde, ficheros); err != nil {
			return err
		}
	} else {
		var shas []string
		for _, f := range slices.Concat([]string{*o.manifiesto}, campanas, porComas(*o.banco)) {
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			shas = append(shas, sobre.ID(b))
			ficheros[sobre.ID(b)] = b
		}
		for i := range campanas {
			t := vigencias.Trabajo{Tipo: vigencias.Intentos, Campana: shas[1+i], Manifiesto: shas[0], FactorMil: 1000}
			if len(factores) > 0 {
				n, err := strconv.ParseInt(factores[i], 10, 64)
				if err != nil {
					return malUso("--factor: «%s» no es un número", factores[i])
				}
				t.FactorMil = n
			}
			trabajos = append(trabajos, t)
		}
	}
	v := vigencias.Vigencia{V: 1, Red: x.Red, N: l.Siguiente(), Desde: l.PrimerTurno(x.Caduca.Unix()), Trabajos: trabajos}
	if *o.desde != "" {
		t, err := time.Parse(time.DateOnly, *o.desde)
		if err != nil {
			return malUso("--desde es un día escrito como 2027-01-31")
		}
		v.Desde = l.TurnoDesde(t.Unix())
	}
	// Lo que se va a publicar todavía no está en internet. Lo que no es nuevo ya lo dan las puertas.
	traer := func(ctx context.Context, sha, donde string) ([]byte, error) {
		if b, hay := ficheros[sha]; hay {
			return b, nil
		}
		if *o.mejora != "" || sha == l.Ultima().Trabajos[0].Manifiesto {
			return d.traer()(ctx, sha, donde)
		}
		return nil, errors.New("no es ninguno de los que has indicado")
	}
	k, err := l.Revisar(ctx, v, x.Caduca.Unix(), traer)
	if err == nil {
		err = acciones.RevisarMejora(ctx, acciones.Config{Red: d.red, Cadena: d.c, Traer: traer}, l, k[0].Manifiesto)
	}
	if err != nil {
		return fmt.Errorf("los puestos no firmarían esa vigencia: %w", err)
	}
	nombre := fmt.Sprintf("vigencia-%d", v.N)
	x.Vigencia = &acciones.Vigencia{Numero: v.N, Sha256: sobre.ID(v.Fichero()), Direccion: donde + "/" + nombre + ".json"}
	t, err := x.Explicar(d.red)
	if err != nil {
		return err
	}
	if salida == "" {
		salida = nombre
	}
	todos := map[string][]byte{"accion.json": x.Fichero(), filepath.Join("publicar", nombre+".json"): v.Fichero()}
	for sha, b := range ficheros {
		todos[filepath.Join("publicar", sha)] = b
	}
	if err := escribirNuevos(salida, todos); err != nil {
		return err
	}
	m, haran := k[0].Manifiesto.Modelo, []string{}
	for i, x := range k {
		s := fmt.Sprintf("la campaña «%s» (%d ejercicios)", x.Campana.Nombre, x.Campana.N)
		if len(k) > 1 {
			s += fmt.Sprintf(", con sus puntos por %d milésimas", trabajos[i].FactorMil)
		}
		haran = append(haran, s)
	}
	fmt.Printf("%s\nDesde el turno %d, que empieza el %s, los ordenadores que ayudan harán %s con el modelo %s, de licencia %s.\n\n",
		t, v.Desde, acciones.Fecha(l.Inicio(v.Desde)), strings.Join(haran, " y "), m.Nombre, m.Licencia)
	fmt.Printf("Antes de pedir firmas, publica lo que hay en %s, con esos mismos nombres, en %s\n\n", filepath.Join(salida, "publicar"), donde)
	comoSigue(filepath.Join(salida, "accion.json"))
	return nil
}

// escribirNuevos crea ficheros que no existían, con sus carpetas.
func escribirNuevos(dir string, l map[string][]byte) error {
	for n, b := range l {
		ruta := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(ruta), 0o755); err != nil {
			return err
		}
		if err := reservar(ruta); err != nil {
			return err
		}
		if err := escribirBytes(ruta, b); err != nil {
			return err
		}
	}
	return nil
}

// --- Firmar, enviar, vetar y ejecutar ---

func accionFirmar(ctx context.Context, args []string) error {
	o := opcionesAccion("firmar", false)
	si := o.fs.Bool("si", false, "no preguntar antes de firmar")
	construida := o.fs.String("construida", "", "para una versión del programa: carpeta con los paquetes que has construido tú. Si alguno no sale igual, o falta alguno de un sistema que sí has construido, no se firma")
	sinComparar := o.fs.String("sin-comparar", "", "con --construida: paquetes que firmas sin haberlos comparado, separados por comas; por ejemplo, el instalador de Windows, que puede no salir igual")
	sinAnterior := o.fs.Bool("sin-anterior", false, "para una versión del programa: firmarla aunque no aparezca la ficha de la última aprobada, y no se pueda comprobar que no vuelve a una más vieja")
	s, err := o.leer(args, 1, "el fichero de la acción: red silla accion firmar accion.json")
	if err != nil {
		return err
	}
	a, err := leerAccion(s[0])
	if err != nil {
		return err
	}
	d, err := o.decisor(ctx, false)
	if err != nil {
		return err
	}
	t, err := a.Explicar(d.red)
	if err != nil {
		return err
	}
	w, err := o.abrir()
	if err != nil {
		return err
	}
	m, err := d.mesa(w.ClaveCuenta(), *sinAnterior)
	if err != nil {
		return err
	}
	fmt.Println(t)
	if a.Version != nil {
		if err := d.contarVersion(ctx, *a.Version, *construida, porComas(*sinComparar)); err != nil {
			return err
		}
	}
	if !*si {
		if err := preguntarSi("¿La firmas con tu puesto?"); err != nil {
			return err
		}
	}
	if _, err := m.Firmar(ctx, a); errors.Is(err, versiones.ErrSinAnterior) {
		return fmt.Errorf("no la firmo: %w. Apunta una puerta que la tenga (red puertas añadir https://…) o, si se ha perdido en todas partes y sabes que esta es más alta, repítelo con --sin-anterior", err)
	} else if err != nil {
		return fmt.Errorf("no la firmo: %w", err)
	}
	fmt.Println("Firmada. La enseña enseguida el servidor que lleva tu puesto (red servidor --cartera CARPETA), y así la encuentra quien la anuncie.")
	return nil
}

func accionEnviar(ctx context.Context, args []string) error {
	o := opcionesAccion("enviar", true)
	s, err := o.leer(args, 1, "el fichero de la acción: red silla accion enviar accion.json")
	if err != nil {
		return err
	}
	a, err := leerAccion(s[0])
	if err != nil {
		return err
	}
	d, err := o.decisor(ctx, true)
	if err != nil {
		return err
	}
	c, id, err := a.ParaElContrato(d.red)
	if err != nil {
		return err
	}
	if x, estado, err := d.anunciada(ctx, s[0]); err != nil {
		return err
	} else if estado != "" {
		fmt.Println(d.contarAnunciada(x, estado))
		return nil
	}
	if err := d.c.SePuedeAnunciar(ctx, c); err != nil {
		return fmt.Errorf("el contrato no la admitiría: %w. No se ha enviado nada", err)
	}
	r, err := d.c.ResumenAccion(ctx, c)
	if err != nil {
		return err
	}
	t, err := a.Explicar(d.red)
	if err != nil {
		return err
	}
	fmt.Println(t)
	f, err := d.reunir(ctx, id, r, false)
	if err != nil {
		return err
	}
	if n := f.Cuantas(); n < faltan(a.TrasVeto) {
		return fmt.Errorf("firman %d puestos y hacen falta %d. No se ha enviado nada: se puede repetir hasta el %s", n, faltan(a.TrasVeto), acciones.Fecha(c.Caduca))
	}
	que := fmt.Sprintf("\nVas a anunciarla con las firmas de %d puestos.", f.Cuantas())
	if err := conCoste(ctx, d.c, d.cuenta, que, *o.si, func() (string, error) { return d.c.Programar(ctx, c, f.De) }); err != nil {
		return err
	}
	return d.contarDespues(ctx, id)
}

func accionVetar(ctx context.Context, args []string) error {
	o := opcionesAccion("vetar", true)
	s, err := o.leer(args, 1, "la acción: red silla accion vetar 0x… (mira «red silla accion ver»)")
	if err != nil {
		return err
	}
	d, err := o.decisor(ctx, true)
	if err != nil {
		return err
	}
	x, estado, err := d.anunciada(ctx, s[0])
	switch {
	case err != nil:
		return err
	case estado == "":
		return errors.New("esa acción no está anunciada: no hay nada que parar")
	case estado != cadena.AccionEspera && estado != cadena.AccionLista:
		fmt.Println(d.contarAnunciada(x, estado))
		return nil
	case x.Firme:
		return errors.New("esa acción lleva 8 firmas después de un veto: ya no se puede parar")
	}
	fmt.Println(acciones.Describir(d.red, x.Accion))
	fmt.Println(d.contarAnunciada(x, estado))
	// Con puesto propio, primero el veto de uno mismo. Sin él se pueden juntar y enviar los de los demás.
	l, err := d.c.Asientos(ctx)
	if err != nil {
		return err
	}
	if w, err := o.abrir(); err == nil && slices.ContainsFunc(l[:], func(s cadena.Asiento) bool { return s.Quien == w.Cuenta() }) {
		if !*o.si {
			if err := preguntarSi("¿La vetas con tu puesto?"); err != nil {
				return err
			}
		}
		m, err := d.mesa(w.ClaveCuenta(), false)
		if err == nil {
			_, err = m.Vetar(ctx, x.ID)
		}
		if err != nil {
			return err
		}
	}
	f, err := d.reunir(ctx, x.ID, cadena.ResumenDeVeto(d.red.CadenaID, common.HexToAddress(d.red.Contratos.Liquidador), x.ID), true)
	if err != nil {
		return err
	}
	if n := f.Cuantas(); n < tipos.Veto {
		return fmt.Errorf("para pararla hacen falta los vetos de %d puestos y ahora hay %d. Cuando otros la veten, repite esta orden", tipos.Veto, n)
	}
	que := fmt.Sprintf("\nVas a pararla con los vetos de %d puestos.", f.Cuantas())
	if err := conCoste(ctx, d.c, d.cuenta, que, *o.si, func() (string, error) { return d.c.VetarAccion(ctx, x.ID, f.De) }); err != nil {
		return err
	}
	return d.contarDespues(ctx, x.ID)
}

func accionEjecutar(ctx context.Context, args []string) error {
	o := opcionesAccion("ejecutar", true)
	s, err := o.leer(args, 1, "la acción: red silla accion ejecutar 0x… (mira «red silla accion ver»)")
	if err != nil {
		return err
	}
	d, err := o.decisor(ctx, true)
	if err != nil {
		return err
	}
	x, estado, err := d.anunciada(ctx, s[0])
	switch {
	case err != nil:
		return err
	case estado == "":
		return errors.New("esa acción todavía no está anunciada: antes, red silla accion enviar")
	case estado == cadena.AccionHecha:
		fmt.Println(d.contarAnunciada(x, estado))
		return nil
	case estado != cadena.AccionLista:
		return errors.New(d.contarAnunciada(x, estado) + " No se ha enviado nada")
	}
	if err := conCoste(ctx, d.c, d.cuenta, acciones.Describir(d.red, x.Accion), *o.si, func() (string, error) { return d.c.HacerAccion(ctx, x.Accion) }); err != nil {
		return err
	}
	return d.contarDespues(ctx, x.ID)
}

// --- Ver ---

type vistaAccion struct {
	ID      string `json:"id"`
	Estado  string `json:"estado"` // por_firmar, o cómo va en la cadena
	Que     string `json:"que"`
	Motivo  string `json:"motivo,omitempty"`
	Firme   bool   `json:"firme,omitempty"`
	Desde   int64  `json:"desde,omitempty"`  // se puede hacer
	Hasta   int64  `json:"hasta,omitempty"`  // se puede hacer
	Caduca  int64  `json:"caduca,omitempty"` // se puede anunciar
	Firman  []int  `json:"firman,omitempty"` // puestos, de 1 a 9
	Vetan   []int  `json:"vetan,omitempty"`
	detalle string
}

const porFirmar = "por_firmar"

// vistas junta lo que hay en la cadena con lo que enseñan los puestos. De un fichero ajeno solo se toma el motivo, y solo si de él
// sale la misma acción.
func (d *decisor) vistas(ctx context.Context, mia *acciones.Accion) ([]vistaAccion, error) {
	ahora, err := d.c.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	l, err := d.c.Acciones(ctx, 0)
	if err != nil {
		return nil, err
	}
	vistos, titulares, err := d.preguntar(ctx)
	if err != nil {
		return nil, err
	}
	motivos, pendientes := map[[32]byte]string{}, map[[32]byte]cadena.Accion{}
	apuntar := func(a *acciones.Accion) {
		if a == nil {
			return
		}
		if c, id, err := a.ParaElContrato(d.red); err == nil {
			motivos[id], pendientes[id] = a.Motivo, c
		}
	}
	apuntar(mia)
	for _, v := range vistos {
		for _, a := range v.Acciones {
			apuntar(a.Accion)
		}
	}
	liq, numeros := common.HexToAddress(d.red.Contratos.Liquidador), func(l []int) string { return strings.ReplaceAll(strings.Trim(fmt.Sprint(l), "[]"), " ", ", ") }
	var r []vistaAccion
	for _, a := range l {
		delete(pendientes, a.ID)
		estado := a.Estado(ahora, d.red.Perfil.Dia)
		x := vistaAccion{ID: acciones.Texto(a.ID), Estado: estado, Que: acciones.Describir(d.red, a.Accion), Motivo: motivos[a.ID], Firme: a.Firme, detalle: d.contarAnunciada(a, estado)}
		if a.EnPie(ahora, d.red.Perfil.Dia) {
			x.Desde, x.Hasta = a.Cuando, a.Hasta(d.red.Perfil.Dia)
			x.Vetan = acciones.Buscar(vistos, nil, titulares, a.ID, cadena.ResumenDeVeto(d.red.CadenaID, liq, a.ID), true).Puestos()
			if len(x.Vetan) > 0 {
				x.detalle += fmt.Sprintf(" La vetan %d de los %d puestos que hacen falta: %s.", len(x.Vetan), tipos.Veto, numeros(x.Vetan))
			}
		}
		r = append(r, x)
	}
	n := len(r)
	for id, c := range pendientes {
		resumen, err := cadena.ResumenDeAccion(d.red.CadenaID, liq, c)
		if err != nil || ahora > c.Caduca {
			continue
		}
		x := vistaAccion{ID: acciones.Texto(id), Estado: porFirmar, Que: acciones.Describir(d.red, c), Motivo: motivos[id], Firme: c.Firme, Caduca: c.Caduca,
			Firman: acciones.Buscar(vistos, nil, titulares, id, resumen, false).Puestos()}
		x.detalle = fmt.Sprintf("Sin anunciar. La firman %d de los %d puestos que hacen falta", len(x.Firman), faltan(c.Firme))
		if len(x.Firman) > 0 {
			x.detalle += ": " + numeros(x.Firman)
		}
		x.detalle += ". Se puede anunciar hasta el " + acciones.Fecha(c.Caduca) + "."
		r = append(r, x)
	}
	slices.SortFunc(r[n:], func(a, b vistaAccion) int { return strings.Compare(a.ID, b.ID) })
	return r, nil
}

func accionVer(ctx context.Context, args []string) error {
	o := opcionesAccion("ver", false)
	enJSON := o.fs.Bool("json", false, "escribe el resultado para que lo lea otro programa")
	s, err := leerMezcladas(o.fs, args)
	if err != nil {
		return err
	}
	if len(s) > 1 {
		return malUso("sobra «%s»", s[1])
	}
	d, err := o.decisor(ctx, false)
	if err != nil {
		return err
	}
	var mia *acciones.Accion
	solo := ""
	if len(s) == 1 {
		x, _, err := d.anunciada(ctx, s[0])
		if err != nil {
			return err
		}
		solo = acciones.Texto(x.ID)
		if a, err := leerAccion(s[0]); err == nil {
			mia = &a
		}
	}
	l, err := d.vistas(ctx, mia)
	if err != nil {
		return err
	}
	if solo != "" {
		l = slices.DeleteFunc(l, func(x vistaAccion) bool { return x.ID != solo })
	}
	if *enJSON {
		b, err := json.MarshalIndent(map[string]any{"acciones": append([]vistaAccion{}, l...)}, "", " ")
		if err == nil {
			fmt.Println(string(b))
		}
		return err
	}
	if len(l) == 0 && solo != "" {
		return errors.New("esa acción no está anunciada y ningún puesto la enseña")
	}
	fmt.Println(d.red.Perfil.Aviso)
	if len(l) == 0 {
		fmt.Println("Los puestos no han anunciado ninguna decisión.")
	}
	for _, x := range l {
		fmt.Printf("\n%s\n  %s\n", x.ID, x.Que)
		if x.Motivo != "" {
			fmt.Printf("  Motivo: %s\n", x.Motivo)
		}
		fmt.Printf("  %s\n", x.detalle)
		if x.Firme && x.Estado != cadena.AccionHecha {
			fmt.Println("  Confirma algo que ya se vetó: no se puede parar.")
		}
	}
	return nil
}
