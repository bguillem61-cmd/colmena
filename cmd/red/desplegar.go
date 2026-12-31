package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"colmena/interno/aspirantes"
	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/copia"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/web"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["desplegar"] = orden{"crea los contratos en la cadena (uso interno)", correrDesplegar}
}

// Puntos de acceso públicos, cada uno de una entidad distinta.
var rpcPublicos = []string{"https://arb1.arbitrum.io/rpc", "https://arbitrum-one-rpc.publicnode.com", "https://arbitrum.drpc.org"}

const fraseDefinitivo = "entiendo que nadie podra cambiarlo ni deshacerlo y que ya ha pasado las revisiones"

const porQueNoDefinitivo = `el perfil «definitivo» crea la moneda de verdad y no se hace por accidente.
  - Nadie, tampoco quien la crea, podrá cambiarla, pararla ni borrarla después.
  - Nace cerrada: no se puede enviar de una persona a otra. Se abre sola al año, o antes si lo decide la empresa, y no se
    puede volver a cerrar.
  - La dirección de la empresa no se podrá cambiar nunca. Tiene que ser una cartera de contrato con varias firmas, que sí puede
    cambiar de llaves: con una llave normal, quien la robara se llevaría su 10 % para siempre.
  - Los contratos no los ha revisado nadie de fuera. Antes hace falta esa revisión, un ensayo completo
    y una consulta legal sobre lo que se va a hacer.
  - Si solo quieres probar, usa --perfil ensayo-publico: no vale nada y deja de funcionar en una fecha fija.
Si de verdad ya se ha hecho todo eso, repite la orden añadiendo:
  --confirmo-definitivo "` + fraseDefinitivo + `"`

// lista es una opción que se puede repetir o separar con comas.
type lista []string

func (l *lista) String() string { return strings.Join(*l, ",") }
func (l *lista) Set(s string) error {
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			*l = append(*l, x)
		}
	}
	return nil
}

func correrDesplegar(ctx context.Context, args []string) error {
	fs := opciones("desplegar")
	var rpc lista
	nombrePerfil := fs.String("perfil", "", "local, ensayo-cerrado, ensayo-publico o definitivo")
	fs.Var(&rpc, "rpc", "direcciones para hablar con la cadena, separadas por comas (normal: tres públicas)")
	clave := fs.String("clave-fichero", "", "fichero con la clave que paga la comisión; no conserva ningún permiso")
	asientos := fs.String("asientos", "", "las nueve cuentas de los puestos, en orden y separadas por comas, o un fichero con una por línea")
	aceptan := fs.String("aceptan", "", "en vez de --asientos: carpeta con el resultado de «red silla sorteo». Los puestos son de los nueve primeros que lo han aceptado con su firma y cuyo servidor contesta ahora; sus llaves solo las tienen ellos, así que no hay --copia")
	empieza := fs.Int64("empieza-en", 0, "dentro de cuántos días del contrato empieza la primera semana, de 1 a 60: lo que tienen los nueve para dar su primera señal. Normal: en unos minutos")
	presencia := fs.String("comprobar-presencia", "", "red.json de una red recién creada: no crea nada, solo dice si sus nueve puestos han dado señal desde entonces")
	ia := fs.String("ia", "", "con qué IA nace la red, de las que trae el programa: su nombre o el principio de su sha256. Normal: la de siempre")
	meta := fs.Int64("meta-ensenar", 0, "solo en una prueba: fichas que hay que enseñar en una semana para que se reparta toda su parte. 0 = en esa prueba no se paga por enseñar")
	empresa := fs.String("empresa", "", "cuenta que recibe lo que libera la bóveda y puede adelantar la apertura; en el definitivo, una cartera de contrato")
	salida := fs.String("salida", "", "fichero nuevo donde se guardan las direcciones (formato red.json)")
	confirmo := fs.String("confirmo-definitivo", "", "frase exacta, solo para --perfil definitivo")
	nombre := fs.String("nombre", "", "nombre de la moneda, solo para --perfil definitivo")
	simbolo := fs.String("simbolo", "", "símbolo de la moneda, solo para --perfil definitivo")
	dura := fs.Int64("dura-dias", 0, "solo con --perfil local: simula una moneda de ensayo que termina a los tantos días")
	cerrada := fs.Int64("cerrada-dias", 0, "solo con --perfil local: la moneda nace cerrada y se abre sola a los tantos días del contrato, como mucho 365")
	dia := fs.Int64("dia", 0, "cuántos segundos dura un día del contrato. Con --perfil ensayo-cerrado, de 12 (normal) a 600 y múltiplo de 6; con --perfil local, de 3 (normal) a 60 y múltiplo de 3")
	rutaCopia := fs.String("copia", "", "copia de las llaves de los nueve puestos (ensayo.py copia-llaves); obligatoria para el definitivo si no es con --aceptan")
	trabajo := fs.String("trabajo", "", "el manifiesto, la campaña y el banco de ejercicios de la red, separados por comas (con --ia, solo la campaña y el banco): si con ellos no se abriera un puesto, no se crea nada; obligatorio para el definitivo")
	si := fs.Bool("si", false, "no preguntar antes de gastar")
	estimar := fs.Bool("solo-estimar", false, "dice lo que costaría y no envía nada")
	seguir := fs.String("liquidador", "", "sigue un despliegue que se quedó a medias, desde este Liquidador")
	fuente := fs.String("publicar-fuente", "", "carpeta contratos: publica también su código en Sourcify, un archivo público")
	ya := fs.String("contratos", "", "con --publicar-fuente: no crea nada, solo publica el código de los contratos de este fichero")
	if err := leer(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return malUso("sobra «%s»", fs.Arg(0))
	}
	if *ya != "" {
		if *fuente == "" {
			return malUso("--contratos solo sirve con --publicar-fuente")
		}
		return publicarFuente(ctx, *fuente, *ya)
	}
	if *presencia != "" {
		return comprobarPresencia(ctx, *presencia)
	}
	p, hay := perfil.Perfiles[*nombrePerfil]
	if !hay {
		return malUso("elige un perfil con --perfil: local, ensayo-cerrado, ensayo-publico o definitivo")
	}
	definitivo := p.Nombre == "definitivo"
	if *dura != 0 {
		if p.Nombre != "local" || *dura < 0 || *dura > 3650 {
			return malUso("--dura-dias solo se usa con --perfil local y va de 1 a 3650")
		}
		p.DuracionDias = *dura
	}
	if *cerrada != 0 {
		if p.Nombre != "local" || *cerrada < 0 || *cerrada > 365 || *dura != 0 {
			return malUso("--cerrada-dias solo se usa con --perfil local, va de 1 a 365 y no vale con --dura-dias")
		}
		p.CerradaDia = *cerrada
	}
	if *dia != 0 {
		switch {
		case p.Nombre == "ensayo-cerrado" && *dia >= 12 && *dia <= 600 && *dia%6 == 0:
			p.Dia, p.RondasTurno = *dia, uint64(7**dia/6) // dos turnos por semana, como siempre: con la IA de verdad, 42 segundos no dan para nada
		case p.Nombre == "local" && *dia >= 3 && *dia <= 60 && *dia%3 == 0:
			p.Dia, p.RondasTurno = *dia, uint64(2**dia/3)
		default:
			return malUso("--dia va de 12 a 600 y es múltiplo de 6 con --perfil ensayo-cerrado, y de 3 a 60 y múltiplo de 3 con --perfil local")
		}
	}
	switch {
	case definitivo && *confirmo != fraseDefinitivo:
		return errors.New(porQueNoDefinitivo)
	case definitivo && (*nombre == "" || *simbolo == ""):
		return malUso("faltan --nombre y --simbolo")
	case !definitivo && *confirmo != "":
		return malUso("--confirmo-definitivo solo se usa con --perfil definitivo")
	case !definitivo && (*nombre != "" || *simbolo != ""):
		n, _ := p.Moneda()
		return malUso("en una prueba el nombre no se elige: siempre es «%s»", n)
	case !definitivo:
		*nombre, *simbolo = p.Moneda() // ya dice que no vale nada
	}
	deCual, err := iaDeNacer(*ia)
	if err != nil {
		return err
	}
	if err := ponerEnsenar(&p, *meta, deCual); err != nil {
		return err
	}
	cfg := cadena.ConfigDespliegue{Perfil: p, RPC: rpc, CadenaID: cadena.CadenaArbitrum, Nombre: *nombre, Simbolo: *simbolo,
		Avisar: func(s string) { fmt.Println(s) }}
	if len(cfg.RPC) == 0 {
		if p.Nombre == "local" {
			return malUso("falta --rpc: el perfil local usa una cadena de tu propio ordenador")
		}
		cfg.RPC = rpcPublicos
	}
	if definitivo && servidoresDistintos(cfg.RPC) < 3 {
		return errors.New("para el definitivo hacen falta al menos tres puntos de acceso de sitios distintos en --rpc: nadie debe fiarse de uno solo")
	}
	if p.Nombre == "local" {
		for _, r := range cfg.RPC {
			if !enEsteOrdenador(r) {
				return malUso("el perfil local es una simulación: solo vale con una cadena de tu propio ordenador (127.0.0.1)")
			}
		}
	}
	if *fuente != "" && p.Nombre == "local" {
		return malUso("no se publica el código de una simulación local")
	}
	switch {
	case *aceptan != "" && (*asientos != "" || *rutaCopia != ""):
		return malUso("con --aceptan sobran --asientos y --copia: los nueve salen del sorteo, y sus llaves solo las tienen ellos")
	case *empieza < 0 || *empieza > 60:
		return malUso("--empieza-en va de 1 a 60 días del contrato")
	case *empieza > 0: // se cuenta desde ahora: lo que tarde en crearse no se lo quita a nadie
		cfg.Genesis = time.Now().Unix() + *empieza*p.Dia
	}
	quienes := *asientos + *aceptan
	for _, f := range [][2]string{{*clave, "--clave-fichero"}, {quienes, "--asientos o --aceptan"}, {*empresa, "--empresa"}} {
		if f[0] == "" {
			return malUso("falta %s", f[1])
		}
	}
	if *salida == "" && !*estimar {
		return malUso("falta --salida: sin guardar las direcciones, el gasto se perdería")
	}
	if cfg.Clave, err = leerClave(*clave, definitivo); err != nil {
		return err
	}
	if cfg.Empresa, err = direccionEscrita(*empresa); err != nil {
		return malUso("--empresa: %v", err)
	}
	red := perfil.Red{V: 1, Perfil: p, CadenaID: cfg.CadenaID, RPC: cfg.RPC,
		Puertas: []string{}, Contestadores: []perfil.Contestador{}, CuentasEmpresa: []string{sobre.Dir(cfg.Empresa)}, Arbitros: []string{}, Azar: "drand"}
	if deCual != nil {
		red.Aspirante = deCual.ID()
	}
	if *aceptan != "" {
		err = nacerCon(ctx, *aceptan, &red)
	} else {
		red.Puestos, err = leerAsientos(*asientos)
		for _, x := range red.Puestos { // los elige quien crea la red, no un sorteo: que se diga
			if !slices.Contains(red.CuentasEmpresa, x.Dir) {
				red.CuentasEmpresa = append(red.CuentasEmpresa, x.Dir)
			}
		}
	}
	if err != nil {
		return err
	}
	for i, x := range red.Puestos {
		cfg.Asientos[i] = common.HexToAddress(x.Dir)
	}
	if *rutaCopia != "" || definitivo && !*estimar && *aceptan == "" {
		if err := copiaDe(*rutaCopia, red.Puestos); err != nil {
			return err
		}
	}
	if *trabajo != "" || (definitivo || *aceptan != "") && !*estimar {
		b, err := leerTrabajoDeRed(*trabajo, deCual)
		if err == nil {
			err = seAbrenCon(b)
		}
		if err != nil {
			return err
		}
		if *aceptan != "" { // nadie más va a completar red.json, y los nueve necesitan estos ficheros para abrir su puesto
			red.Manifiesto, red.Campana = sobre.ID(b[0]), sobre.ID(b[1])
			if err := dejarFicheros(filepath.Join(*aceptan, "ficheros"), b); err != nil {
				return err
			}
		}
	}
	if *seguir != "" {
		if cfg.Liquidador, err = direccionEscrita(*seguir); err != nil {
			return malUso("--liquidador: %v", err)
		}
	}
	fmt.Printf("Perfil %s: %s\n", p.Nombre, p.Aviso)
	if *estimar {
		e, err := cadena.EstimarDespliegue(ctx, cfg)
		if err != nil {
			return err
		}
		contarEstimacion(cfg, e)
		return nil
	}
	if definitivo {
		if l := huecosLegales(web.Dist); len(l) > 0 {
			return fmt.Errorf("la página que lleva este programa, la que enseñarán los servidores de la red, no dice quién responde: le falta %s. No se ha creado nada", strings.Join(l, ", "))
		}
	}
	// El fichero se reserva antes de gastar: descubrir después que no se puede escribir saldría caro.
	if err := reservar(*salida); err != nil {
		return err
	}
	hecho := false
	defer func() {
		if !hecho {
			os.Remove(*salida)
		}
	}()
	cfg.Confirmar = func(e cadena.Estimacion) error {
		contarEstimacion(cfg, e)
		if *si || p.Nombre == "local" {
			return nil
		}
		return preguntarSi("¿Crear los contratos y gastar esa comisión?")
	}
	k, inf, err := cadena.Desplegar(ctx, cfg)
	for _, t := range inf.Transacciones {
		fmt.Printf("  transacción %s (bloque %d, %d de gas): %s\n", t.Tx, t.Bloque, t.Gas, cadena.Ether(t.Coste()))
	}
	if len(inf.Transacciones) > 0 {
		fmt.Printf("Coste real: %s\n", cadena.Ether(inf.Coste))
	}
	red.Contratos = k
	if err != nil {
		if k.Liquidador != "" { // algo se ha creado ya: que no se pierda
			medias := *salida + ".a-medias"
			if e := escribirJSON(medias, red); e != nil {
				return fmt.Errorf("%w; además no puedo guardar lo que ya se ha creado (Liquidador %s): %w", err, k.Liquidador, e)
			}
			return fmt.Errorf("%w\nLo que ya existe está apuntado en %s. Si es un corte de red, repite la orden añadiendo --liquidador %s", err, medias, k.Liquidador)
		}
		return err
	}
	for _, s := range inf.Comprobado {
		fmt.Println("  comprobado: " + s)
	}
	if inf.SoloUno {
		fmt.Println("AVISO: solo se ha usado un punto de acceso a la cadena; nadie más ha confirmado estos datos.")
	}
	hecho = true
	if err := errors.Join(escribirJSON(*salida, red), escribirJSON(informeDe(*salida), inf)); err != nil {
		return fmt.Errorf("los contratos están creados pero no puedo guardar sus direcciones: %w\nApúntalas: %+v", err, k)
	}
	fmt.Printf("Guardado en %s\n", *salida)
	if *aceptan != "" {
		fmt.Printf(`Falta que los nueve estén de verdad. Cada uno, con ese fichero y los de %s:
  red servidor --red red.json --ficheros ficheros --cartera CARPETA     (manda él la primera señal del puesto)
Antes del %s, mira si la han dado los nueve: red desplegar --comprobar-presencia %s
Si falta alguno, no uses esta red: crea otra con el siguiente del sorteo.
`, filepath.Join(*aceptan, "ficheros"), fechaCorta(k.Genesis), *salida)
	}
	if *fuente != "" {
		return publicarFuente(ctx, *fuente, *salida)
	}
	return nil
}

func contarEstimacion(cfg cadena.ConfigDespliegue, e cadena.Estimacion) {
	fmt.Printf("Moneda: %s (%s)\n", cfg.Nombre, cfg.Simbolo)
	fmt.Printf("Empieza: %s\n", fechaCorta(e.Genesis))
	if e.Fin != 0 {
		fmt.Printf("Deja de funcionar: %s\n", fechaCorta(e.Fin))
	} else {
		fmt.Println("Sin fecha final.")
	}
	if e.Apertura != 0 {
		fmt.Printf("Nace cerrada: nadie podrá enviarla a otra persona hasta el %s. Solo la empresa puede adelantarlo, con %s de aviso.\n",
			fechaCorta(e.Apertura), sieteDias(cfg.Perfil))
	}
	fmt.Printf("Paga la comisión: %s, que tiene %s\n", e.Quien.Hex(), cadena.Ether(e.Saldo))
	fmt.Printf("Coste previsto: unos %s (%d de gas a %s gwei). Como mucho: %s\n", cadena.Ether(e.Previsto), e.Gas, gwei(e.Precio), cadena.Ether(e.Maximo))
}

func gwei(n *big.Int) string {
	return cadena.Unidades(new(big.Int).Mul(n, big.NewInt(1_000_000_000)), 4)
}

func fechaCorta(t int64) string {
	return time.Unix(t, 0).UTC().Format("02-01-2006 15:04:05") + " (hora UTC)"
}

func informeDe(salida string) string { return strings.TrimSuffix(salida, ".json") + ".informe.json" }

func publicarFuente(ctx context.Context, dir, fichero string) error {
	b, err := os.ReadFile(fichero)
	if err != nil {
		return err
	}
	var red perfil.Red
	if err := json.Unmarshal(b, &red); err != nil {
		return fmt.Errorf("%s: %w", fichero, err)
	}
	var inf cadena.InformeDespliegue
	if b, err := os.ReadFile(informeDe(fichero)); err == nil {
		if err := json.Unmarshal(b, &inf); err != nil {
			return fmt.Errorf("%s: %w", informeDe(fichero), err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tx := map[common.Address]string{}
	for _, t := range inf.Transacciones {
		tx[t.Contrato] = t.Tx
	}
	fmt.Println("Publicando el código en Sourcify…")
	l, err := cadena.PublicarFuente(ctx, cadena.Sourcify, dir, red.CadenaID, red.Contratos,
		tx[common.HexToAddress(red.Contratos.Liquidador)], tx[common.HexToAddress(red.Contratos.Registro)])
	for _, x := range l {
		fmt.Printf("  %s %s: %s\n", x.Contrato, x.Direccion.Hex(), x.Detalle)
	}
	if err != nil {
		return fmt.Errorf("los contratos funcionan, pero no se ha publicado todo su código: %w\nPara repetir solo esto: red desplegar --publicar-fuente %s --contratos %s", err, dir, fichero)
	}
	return nil
}

// --- Piezas pequeñas que usan también las órdenes de la cartera ---

// leerTrabajoDeRed da el manifiesto, la campaña y el banco. Con --ia el manifiesto es el de esa IA, y la campaña se escribe para él: los ejercicios valen para cualquier modelo.
func leerTrabajoDeRed(rutas string, ia *aspirantes.Aspirante) (b [3][]byte, err error) {
	if rutas == "" {
		return b, errors.New("falta --trabajo: el manifiesto, la campaña y el banco de ejercicios de la red. Hay que ver que los puestos se abren con ellos antes de crear algo que no se puede corregir")
	}
	l := strings.Split(rutas, ",")
	if ia != nil {
		if len(l) != 2 {
			return b, malUso("con --ia, --trabajo son dos ficheros separados por comas: la campaña y el banco de ejercicios")
		}
		b[0], l = []byte(ia.Manifiesto), append([]string{""}, l...)
	} else if len(l) != 3 {
		return b, malUso("--trabajo necesita tres ficheros separados por comas: el manifiesto, la campaña y el banco de ejercicios")
	}
	for i, r := range l {
		if b[i] != nil {
			continue
		}
		if b[i], err = os.ReadFile(strings.TrimSpace(r)); err != nil {
			return b, fmt.Errorf("--trabajo: %w", err)
		}
	}
	if ia != nil {
		c, err := leerCampanaDe(b[1])
		if err != nil {
			return b, err
		}
		if c.Manifiesto != sobre.ID(b[0]) {
			c.Manifiesto = sobre.ID(b[0])
			if b[1], err = json.MarshalIndent(c, "", " "); err != nil {
				return b, err
			}
		}
	}
	return b, nil
}

// dejarFicheros los escribe con el nombre con el que los busca un servidor.
func dejarFicheros(dir string, b [3][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var fallos []error
	for i, n := range []string{"manifiesto.json", "campana.json", "banco.jsonl"} {
		fallos = append(fallos, escribirBytes(filepath.Join(dir, n), b[i]))
	}
	return errors.Join(fallos...)
}

// nacerCon pone en red.json a los nueve que han aceptado su puesto, sus servidores como primeras puertas y las cuentas que quedaron fuera del sorteo por ser de la empresa. Nadie tiene ningún otro papel:
// ni árbitros, ni equipos que contesten puestos a dedo. Desde la semana 0 se repasan unos a otros los que entraron en el sorteo, les tocara puesto o no: esa historia sale entera de su lista.
func nacerCon(ctx context.Context, carpeta string, red *perfil.Red) error {
	n, puestos, puertas, err := nacidos(ctx, carpeta)
	if err != nil {
		return err
	}
	if de := n.Datos.Regla.Perfil; de != red.Perfil.Nombre {
		return fmt.Errorf("ese sorteo es para una red «%s», y se iba a crear una «%s»", de, red.Perfil.Nombre)
	}
	if e := red.CuentasEmpresa[0]; slices.ContainsFunc(puestos, func(p perfil.Puesto) bool { return strings.EqualFold(p.Dir, e) }) {
		return errors.New("la cuenta de la empresa está entre los sorteados: tenía que estar en las «excluidas» de las reglas")
	}
	red.Puestos, red.Puertas, red.Azar = puestos, puertas, n.Datos.Regla.Azar
	for _, x := range n.Datos.Regla.Excluidas {
		if !slices.Contains(red.CuentasEmpresa, x) {
			red.CuentasEmpresa = append(red.CuentasEmpresa, x)
		}
	}
	puntos := map[string]int64{}
	for _, x := range n.Datos.Candidatos {
		puntos[x.Cuenta] = x.Unidades
	}
	b, err := libro.EscribirInicial(puntos)
	if err != nil {
		return err
	}
	red.Historia = sobre.ID(b)
	dir := filepath.Join(carpeta, "ficheros")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return escribirBytes(filepath.Join(dir, "historia.json"), b)
}

// iaDeNacer busca, entre las que trae el programa, la IA con la que va a nacer la red. nil = la de siempre.
func iaDeNacer(cual string) (*aspirantes.Aspirante, error) {
	if cual == "" {
		return nil, nil
	}
	var hay []string
	for _, a := range aspirantes.Dentro() {
		if strings.EqualFold(a.Nombre, cual) || len(cual) >= 8 && strings.HasPrefix(a.ID(), strings.ToLower(cual)) {
			return &a, nil
		}
		hay = append(hay, fmt.Sprintf("«%s» (%.8s)", a.Nombre, a.ID()))
	}
	return nil, malUso("--ia: este programa no trae «%s». Trae %s", cual, strings.Join(hay, " y "))
}

// ponerEnsenar deja escrito en el perfil qué carreras se pagan. En una red pública la parte y la meta son las suyas; en una prueba, la meta la dice quien la hace.
func ponerEnsenar(p *perfil.Perfil, meta int64, ia *aspirantes.Aspirante) error {
	switch {
	case meta < 0 || meta > 0 && p.Publico():
		return malUso("--meta-ensenar es solo para una prueba: en las demás redes la meta va en su perfil")
	case meta == 0 && ia == nil:
		return nil
	case meta == 0 && !p.Publico():
		return malUso("en una prueba, --ia va con --meta-ensenar")
	}
	x := perfil.Perfiles["definitivo"].Ensenar
	if !p.Publico() {
		p.Ensenar.Parte, p.Ensenar.Meta = x.Parte, meta
		p.Ensenar.Receta, p.Ensenar.Vocabulario = x.Receta, x.Vocabulario
	}
	if ia != nil {
		p.Ensenar.Receta, p.Ensenar.Vocabulario = ia.Receta, ia.Vocabulario
	}
	return nil
}

// seAbrenCon mira que un puesto pueda abrirse con el modelo y los ejercicios que va a llevar la red. Los contratos no se pueden corregir, y esto solo se notaba después.
func seAbrenCon(b [3][]byte) error {
	if _, err := libro.CargarTrabajo(sobre.ID(b[1]), sobre.ID(b[0]), 1000, b[1], b[0], b[2]); err != nil {
		return fmt.Errorf("con esos ejercicios no se abriría ninguno de los nueve puestos: %w. No se ha creado nada", err)
	}
	return nil
}

var reHueco = regexp.MustCompile(`\[(?:EMPRESA|COMPANY|NIF|TAX|DIRECCIÓN|ADDRESS|REGISTR|TELÉFONO|PHONE|CORREO|E-MAIL|PRIVACY E|SECURITY E)[A-ZÁÉÍÓÚÑ ,-]*\]`)

// huecosLegales son los datos de quién responde que siguen sin rellenar en una página construida.
func huecosLegales(dist fs.FS) (l []string) {
	fs.WalkDir(dist, ".", func(ruta string, _ fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(ruta, ".js") {
			b, _ := fs.ReadFile(dist, ruta)
			for _, x := range reHueco.FindAll(b, -1) {
				l = append(l, string(x))
			}
		}
		return nil
	})
	slices.Sort(l)
	return slices.Compact(l)
}

func servidoresDistintos(l []string) int {
	m := map[string]bool{}
	for _, x := range l {
		if u, err := url.Parse(x); err == nil && u.Host != "" {
			m[strings.ToLower(u.Host)] = true
		}
	}
	return len(m)
}

func enEsteOrdenador(s string) bool {
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

// leerClave lee una clave privada en hexadecimal. Avisa si otros pueden leer el fichero.
func leerClave(ruta string, exigir bool) (*ecdsa.PrivateKey, error) {
	s, err := os.Stat(ruta)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la clave: %w", err)
	}
	if runtime.GOOS != "windows" && s.Mode().Perm()&0o077 != 0 {
		t := fmt.Sprintf("otras personas de este ordenador pueden leer la clave de %s; arréglalo con: chmod 600 %s", ruta, ruta)
		if exigir {
			return nil, errors.New(t)
		}
		fmt.Fprintln(os.Stderr, "AVISO: "+t)
	}
	b, err := os.ReadFile(ruta)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer la clave: %w", err)
	}
	k, err := crypto.HexToECDSA(strings.TrimPrefix(strings.TrimSpace(string(b)), "0x"))
	if err != nil {
		return nil, fmt.Errorf("%s no contiene una clave: deben ser 64 cifras hexadecimales", ruta)
	}
	return k, nil
}

// direccionEscrita entiende una dirección tecleada. Si mezcla mayúsculas y minúsculas, estas sirven
// para descubrir letras cambiadas.
func direccionEscrita(s string) (common.Address, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "0x") || !common.IsHexAddress(s) {
		return common.Address{}, errors.New("eso no es una dirección: empieza por 0x y lleva 40 cifras detrás")
	}
	a := common.HexToAddress(s)
	if a == (common.Address{}) {
		return a, errors.New("la dirección está vacía")
	}
	if s[2:] != strings.ToLower(s[2:]) && s[2:] != strings.ToUpper(s[2:]) && s != a.Hex() {
		return a, errors.New("la dirección tiene alguna letra cambiada; cópiala otra vez entera")
	}
	return a, nil
}

// leerAsientos entiende «0x…,0x…» o un fichero con una línea «0x… [https://servidor/aN]» por puesto.
func leerAsientos(s string) ([]perfil.Puesto, error) {
	l := strings.Split(s, ",")
	if !strings.HasPrefix(strings.TrimSpace(s), "0x") {
		b, err := os.ReadFile(s)
		if err != nil {
			return nil, fmt.Errorf("--asientos: %w", err)
		}
		l = nil
		for _, x := range strings.Split(string(b), "\n") {
			if x = strings.TrimSpace(x); x != "" && !strings.HasPrefix(x, "#") {
				l = append(l, x)
			}
		}
	}
	if len(l) != 9 {
		return nil, malUso("--asientos: deben ser 9 cuentas y hay %d", len(l))
	}
	r := make([]perfil.Puesto, len(l))
	for i, x := range l {
		c := strings.Fields(x)
		if len(c) == 0 || len(c) > 2 {
			return nil, malUso("--asientos: no entiendo el puesto %d", i+1)
		}
		a, err := direccionEscrita(c[0])
		if err != nil {
			return nil, malUso("--asientos, puesto %d: %v", i+1, err)
		}
		r[i].Dir = sobre.Dir(a)
		if len(c) == 2 {
			r[i].URL = strings.TrimRight(c[1], "/")
		}
	}
	return r, nil
}

func reservar(ruta string) error {
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s ya existe y no lo voy a pisar: elige otro nombre en --salida", ruta)
	}
	if err != nil {
		return fmt.Errorf("no puedo escribir en --salida: %w", err)
	}
	return f.Close()
}

// escribirJSON guarda el fichero entero o nada.
func escribirJSON(ruta string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return escribirBytes(ruta, append(b, '\n'))
}

func escribirBytes(ruta string, b []byte) error {
	t, err := os.CreateTemp(filepath.Dir(ruta), ".red-*")
	if err != nil {
		return err
	}
	_, err = t.Write(b)
	if err = errors.Join(err, t.Chmod(0o644), t.Sync(), t.Close()); err == nil {
		err = os.Rename(t.Name(), ruta)
	}
	if err != nil {
		os.Remove(t.Name())
	}
	return err
}

// copiaDe comprueba que la copia guardada es la de las llaves de los puestos que van a ir en el contrato.
func copiaDe(ruta string, puestos []perfil.Puesto) error {
	if ruta == "" {
		return errors.New("falta --copia: sin copia de las llaves de los nueve puestos, perder dos servidores antes del primer pago dejaría la red sin pagos para siempre")
	}
	f, err := copia.Leer(ruta)
	if err != nil {
		return err
	}
	for i, p := range puestos {
		if !slices.Contains(f.Puestos()[i], strings.ToLower(p.Dir)) {
			return fmt.Errorf("la copia de las llaves no es la de estos puestos: no guarda la del %d", i+1)
		}
	}
	return nil
}

// preguntarSi espera un «sí» escrito por una persona.
func preguntarSi(pregunta string) error {
	if !cartera.EsPantalla(os.Stdin) {
		return malUso("hace falta que alguien lo confirme: añade --si si estás seguro")
	}
	fmt.Print(pregunta + " Escribe sí para seguir: ")
	s, err := cartera.LeerLinea(os.Stdin)
	if err != nil {
		return err
	}
	if s = strings.ToLower(strings.TrimSpace(s)); s != "sí" && s != "si" {
		return errors.New("no se ha hecho nada")
	}
	return nil
}
