package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/copia"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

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
	empresa := fs.String("empresa", "", "cuenta que recibe lo que libera la bóveda y puede adelantar la apertura; en el definitivo, una cartera de contrato")
	salida := fs.String("salida", "", "fichero nuevo donde se guardan las direcciones (formato red.json)")
	confirmo := fs.String("confirmo-definitivo", "", "frase exacta, solo para --perfil definitivo")
	nombre := fs.String("nombre", "", "nombre de la moneda, solo para --perfil definitivo")
	simbolo := fs.String("simbolo", "", "símbolo de la moneda, solo para --perfil definitivo")
	dura := fs.Int64("dura-dias", 0, "solo con --perfil local: simula una moneda de ensayo que termina a los tantos días")
	cerrada := fs.Int64("cerrada-dias", 0, "solo con --perfil local: la moneda nace cerrada y se abre sola a los tantos días del contrato, como mucho 365")
	dia := fs.Int64("dia", 0, "cuántos segundos dura un día del contrato. Con --perfil ensayo-cerrado, de 12 (normal) a 600 y múltiplo de 6; con --perfil local, de 3 (normal) a 60 y múltiplo de 3")
	rutaCopia := fs.String("copia", "", "copia de las llaves de los nueve puestos (ensayo.py copia-llaves); obligatoria para el definitivo")
	trabajo := fs.String("trabajo", "", "el manifiesto, la campaña y el banco de ejercicios de la red, separados por comas: si con ellos no se abriera un puesto, no se crea nada; obligatorio para el definitivo")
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
	for _, f := range [][2]string{{*clave, "--clave-fichero"}, {*asientos, "--asientos"}, {*empresa, "--empresa"}} {
		if f[0] == "" {
			return malUso("falta %s", f[1])
		}
	}
	if *salida == "" && !*estimar {
		return malUso("falta --salida: sin guardar las direcciones, el gasto se perdería")
	}
	var err error
	if cfg.Clave, err = leerClave(*clave, definitivo); err != nil {
		return err
	}
	if cfg.Empresa, err = direccionEscrita(*empresa); err != nil {
		return malUso("--empresa: %v", err)
	}
	puestos, err := leerAsientos(*asientos)
	if err != nil {
		return err
	}
	for i, x := range puestos {
		cfg.Asientos[i] = common.HexToAddress(x.Dir)
	}
	if *rutaCopia != "" || definitivo && !*estimar {
		if err := copiaDe(*rutaCopia, puestos); err != nil {
			return err
		}
	}
	if *trabajo != "" || definitivo && !*estimar {
		if err := seAbrenCon(*trabajo); err != nil {
			return err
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
	red := perfil.Red{V: 1, Perfil: p, CadenaID: cfg.CadenaID, RPC: cfg.RPC, Contratos: k, Puestos: puestos,
		Puertas: []string{}, Contestadores: []perfil.Contestador{}, CuentasEmpresa: []string{sobre.Dir(cfg.Empresa)}, Arbitros: []string{}, Azar: "drand"}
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

// seAbrenCon mira que un puesto pueda abrirse con el modelo y los ejercicios que va a llevar la red. Los contratos no se pueden corregir, y esto solo se notaba después.
func seAbrenCon(rutas string) error {
	if rutas == "" {
		return errors.New("falta --trabajo: el manifiesto, la campaña y el banco de ejercicios de la red. Hay que ver que los puestos se abren con ellos antes de crear algo que no se puede corregir")
	}
	l := strings.Split(rutas, ",")
	if len(l) != 3 {
		return malUso("--trabajo necesita tres ficheros separados por comas: el manifiesto, la campaña y el banco de ejercicios")
	}
	var b [3][]byte
	for i, r := range l {
		var err error
		if b[i], err = os.ReadFile(strings.TrimSpace(r)); err != nil {
			return fmt.Errorf("--trabajo: %w", err)
		}
	}
	if _, err := libro.CargarTrabajo(sobre.ID(b[1]), sobre.ID(b[0]), 1000, b[1], b[0], b[2]); err != nil {
		return fmt.Errorf("con esos ejercicios no se abriría ninguno de los nueve puestos: %w. No se ha creado nada", err)
	}
	return nil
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
