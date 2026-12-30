package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"colmena/interno/app"
	"colmena/interno/asiento"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

func init() {
	ordenes["comprobar"] = orden{"rehace las cuentas de una época con los trabajos firmados y las compara con la cadena", correrComprobar}
}

// errNoCoincide: se ha podido comprobar y no sale lo mismo. Salida 1, como cualquier otro fallo.
var errNoCoincide = errors.New("las cuentas no coinciden")

func correrComprobar(ctx context.Context, args []string) error {
	op := opciones("comprobar")
	epoca := op.Int64("epoca", -1, "número de la época; sin él, la última pagada")
	rutaRed := op.String("red", "", "fichero red.json distinto del que trae el programa")
	puesto := op.String("puesto", "", "dirección de un puesto concreto (o varias separadas por comas); vacío = los nueve de la red")
	puerta := op.String("puerta", "", "otra puerta de la red (o varias separadas por comas), por si ya no contesta ninguna de red.json")
	ficheros := op.String("ficheros", "", "carpeta con el manifiesto, la campaña y el banco; vacío = se bajan de una puerta")
	cuenta := op.String("cuenta", "", "explica además qué pasó con los trabajos de esta cuenta de cobro")
	detalle := op.Bool("detalle", false, "enseña todos los trabajos y por qué valen o no")
	guardar := op.String("guardar", "", "escribe en este fichero el resumen rehecho aquí")
	enJSON := op.Bool("json", false, "escribe solo el resultado, en JSON")
	if err := leer(op, args); err != nil {
		return err
	}
	if op.NArg() > 0 {
		return malUso("sobra «%s»", op.Arg(0))
	}
	if *epoca > 1<<32-1 || *epoca < -1 {
		return malUso("la época debe ser un número desde 0")
	}
	var quien common.Address
	if *cuenta != "" {
		if !common.IsHexAddress(*cuenta) {
			return malUso("«%s» no es una dirección", *cuenta)
		}
		quien = common.HexToAddress(*cuenta)
	}
	red, err := abrirRed(*rutaRed)
	if err != nil {
		return err
	}
	di := func(s string) { fmt.Println("  " + s) }
	if *enJSON {
		di = func(string) {}
	}
	c, lector, err := nuevoComprobador(ctx, red, *ficheros, porComas(*puerta), porComas(*puesto), di)
	if err != nil {
		return err
	}
	e := uint32(*epoca)
	if *epoca < 0 {
		hay, ult, err := lector.UltimaFinalizada(ctx)
		if err != nil {
			return fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		if !hay {
			return errors.New("todavía no se ha pagado ninguna época; indica una con --epoca")
		}
		e = ult
	}
	if !*enJSON {
		fmt.Printf("Rehago las cuentas de la época %d (%s) sin fiarme de nadie.\n", e, red.Perfil.Aviso)
	}
	r, err := c.Epoca(ctx, e)
	if err != nil {
		return err
	}
	if *guardar != "" {
		if err := os.WriteFile(*guardar, r.Cuentas.Resumen, 0o644); err != nil {
			return fmt.Errorf("no puedo escribir %s: %w", *guardar, err)
		}
	}
	if *enJSON {
		b, err := json.Marshal(map[string]any{"epoca": r.Epoca, "estado": r.Estado, "coincide": r.Coincide, "recibos": r.Recibos, "repasos": r.Repasos,
			"cuentas": r.Cuentas.Nodos, "fichas": r.Cuentas.Puntos, "u": r.Cuentas.Unidades.String(), "uso": r.Cuentas.Uso.String(),
			"raiz": "0x" + hex.EncodeToString(r.Cuentas.Raiz[:]), "datos": hex.EncodeToString(r.Cuentas.Datos[:]), "en_cadena": "0x" + hex.EncodeToString(r.EnCadena[:]),
			"olvidados": len(r.Olvidados), "avisos": r.Avisos, "detalle": r.Detalle})
		if err != nil {
			return err
		}
		fmt.Println(string(b))
	} else {
		for _, a := range r.Avisos {
			fmt.Println("  Aviso: " + a)
		}
		contarCuentas(ctx, lector, r)
		if *detalle || *cuenta != "" {
			contarTrabajos(r.Cuentas, *detalle, quien)
		}
		fmt.Println()
		switch {
		case r.Coincide:
			fmt.Println("COINCIDE. " + r.Detalle)
		case r.Estado == asiento.CompAbierta:
			fmt.Println("SIN COMPARAR. " + r.Detalle)
		default:
			fmt.Println("NO COINCIDE. " + r.Detalle)
		}
	}
	switch {
	case r.Coincide:
		return nil
	case r.Estado == asiento.CompAbierta:
		return fmt.Errorf("la época %d todavía no está publicada", e)
	}
	return fmt.Errorf("época %d: %w", e, errNoCoincide)
}

// nuevoComprobador reúne lo que hace falta para rehacer cuentas: reglas, azar público y cadena, solo de lectura.
// otras son puertas que no están en red.json. Si no contesta ninguna, se buscan más en el contrato Registro.
func nuevoComprobador(ctx context.Context, red perfil.Red, carpeta string, otras, puestos []string, di func(string)) (*asiento.Comprobador, cadena.Cadena, error) {
	h := enlace.NuevoHTTP(red.Perfil.Nombre == "local")
	for i, u := range otras {
		var err error
		if otras[i], err = enlace.LimpiarPuerta(u, red.Perfil.Nombre == "local"); err != nil {
			return nil, nil, malUso("--puerta: %v", err)
		}
	}
	k, err := cadena.Abrir(ctx, red, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("no puedo leer los contratos: %w", err)
	}
	sil, err := vivas.Nuevo(vivas.Config{Red: red, Cadena: k, HTTP: h, Puertas: func() []string { return otras }})
	if err != nil {
		return nil, nil, err
	}
	buscadas := false
	buscarMas := func() bool { // dice si ha encontrado puertas nuevas; solo mira una vez
		if buscadas {
			return false
		}
		buscadas = true
		l, err := sil.PuertasAnunciadas(ctx)
		if err != nil || len(l) == 0 {
			return false
		}
		di(fmt.Sprintf("Las puertas que conozco no bastan: pruebo las %d que se anuncian en el contrato Registro", len(l)))
		otras = append(otras, l...)
		return true
	}
	traer := func(que, sha string) ([]byte, error) {
		if carpeta != "" {
			return ficheroLocal(carpeta, que, sha)
		}
		err := errors.New("red.json no trae ninguna puerta")
		for mirar := true; mirar; mirar = buscarMas() {
			for _, p := range slices.Concat(otras, red.Puertas) {
				var b []byte
				if _, err = enlace.PedirBytes(ctx, h, "GET", strings.TrimRight(p, "/")+"/v1/ficheros/"+strings.ToLower(sha), nil, &b, 256<<20); err != nil {
					continue
				}
				if strings.EqualFold(sobre.ID(b), sha) {
					return b, nil
				}
				err = fmt.Errorf("%s da un fichero que no es el acordado", p)
			}
		}
		return nil, fmt.Errorf("no consigo %s: %w", que, err)
	}
	campana, err := traer("la campaña", red.Campana)
	if err != nil {
		return nil, nil, err
	}
	man, err := traer("el manifiesto del modelo", red.Manifiesto)
	if err != nil {
		return nil, nil, err
	}
	var camp tipos.Campana
	if err := json.Unmarshal(campana, &camp); err != nil {
		return nil, nil, fmt.Errorf("la campaña no se entiende: %w", err)
	}
	banco, err := traer("el banco de ejercicios", camp.Banco)
	if err != nil {
		return nil, nil, err
	}
	reglas, _, err := libro.Cargar(red, campana, man, banco)
	if err != nil {
		return nil, nil, err
	}
	vig := vigencias.NuevoSeguidor(red, k, func(ctx context.Context, sha, donde string) ([]byte, error) {
		if donde != "" {
			return vigencias.DePuertas(h, nil)(ctx, sha, donde)
		}
		return traer("un fichero de los que han aprobado los puestos", sha)
	}, "", nil)
	vig.Seguir(reglas)
	di("Campaña, modelo y banco de ejercicios: sus resúmenes son los de la red")
	az, err := enlace.AbrirAzar(red)
	if err != nil {
		return nil, nil, err
	}
	if len(puestos) == 0 { // los que haya ahora: quién lo dice la cadena y dónde, el anuncio firmado de cada uno
		if err := sil.Refrescar(ctx); err != nil {
			return nil, nil, fmt.Errorf("no puedo leer quién ocupa cada puesto: %w", err)
		}
		for mirar := true; mirar && len(puestos) == 0; mirar = buscarMas() {
			sil.Copiar(ctx)
			for i := range tipos.NumPuestos {
				if u := sil.URL(i); u != "" {
					puestos = append(puestos, u)
				}
			}
		}
		if len(puestos) == 0 {
			return nil, nil, errors.New("no sé en qué dirección está ningún puesto: indica con --puerta una puerta de la red que funcione")
		}
	}
	return &asiento.Comprobador{Reglas: reglas, Vigencias: vig, Cadena: k, Azar: az, Puestos: puestos, HTTP: h, Aviso: di}, k, nil
}

// ficheroLocal busca en una carpeta el fichero con ese resumen, se llame como se llame.
func ficheroLocal(carpeta, que, sha string) ([]byte, error) {
	l, err := os.ReadDir(carpeta)
	if err != nil {
		return nil, fmt.Errorf("no puedo leer %s: %w", carpeta, err)
	}
	for _, x := range l {
		if i, err := x.Info(); err != nil || !i.Mode().IsRegular() || i.Size() > 256<<20 {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(carpeta, x.Name())); err == nil && strings.EqualFold(sobre.ID(b), sha) {
			return b, nil
		}
	}
	return nil, fmt.Errorf("en %s no está %s (resumen %.12s…)", carpeta, que, sha)
}

func contarCuentas(ctx context.Context, l cadena.Lector, r *asiento.Comprobacion) {
	k := r.Cuentas
	if k.Motivo != "" { // no cobró nadie: lo dice el resultado
		return
	}
	simbolo := ""
	if m, err := l.Moneda(ctx); err == nil {
		simbolo = " " + m.Simbolo
	}
	total := new(big.Int).Mul(k.Unidades, big.NewInt(20))
	fmt.Printf("  Monedas nuevas: %s%s. Para quienes trabajaron, %s; el resto, para la empresa (10 %%) y el fondo común (5 %%).\n",
		enMonedas(total), simbolo, enMonedas(new(big.Int).Mul(k.Unidades, big.NewInt(17))))
	if k.Uso.Sign() > 0 {
		fmt.Printf("  Gastado en preguntas: %s%s, de lo que se destruye %s.\n", enMonedas(k.Uso), simbolo, enMonedas(k.Quema))
	}
}

// enMonedas escribe una cantidad de 18 decimales con cuatro como mucho.
func enMonedas(n *big.Int) string {
	e, r := new(big.Int).QuoRem(n, big.NewInt(1e18), new(big.Int))
	d := strings.TrimRight(fmt.Sprintf("%018s", r.String())[:4], "0")
	if d == "" {
		if r.Sign() > 0 && e.Sign() == 0 {
			return "menos de 0,0001"
		}
		return e.String()
	}
	return e.String() + "," + d
}

func contarTrabajos(k *libro.Cuentas, todos bool, quien common.Address) {
	n := 0
	for _, f := range k.Filas {
		if !todos && (f.SinCuenta || f.Cuenta != quien) {
			continue
		}
		n++
		que := "Trabajo"
		if f.Tipo == tipos.TDictamen {
			que = "Repaso"
		}
		linea := fmt.Sprintf("  %s %.10s… turno %d: %d puntos", que, f.ID, f.Turno, f.Puntos)
		if f.PorQueCero != "" {
			linea += " (" + f.PorQueCero + ")"
		}
		fmt.Println(linea)
	}
	if !todos {
		if n == 0 {
			fmt.Println("  Esa cuenta no tiene trabajos con seis acuses en esta época.")
		}
		for _, p := range k.Pagos {
			if p.Cuenta == quien {
				fmt.Printf("  A esa cuenta le tocan %s por %d puntos.\n", enMonedas(new(big.Int).Add(p.Nuevas, p.Uso)), p.Puntos)
			}
		}
	}
}

// comprobarCuentas es lo mismo para la página del programa (app.Config.Comprobar). Sin época, la última pagada.
func comprobarCuentas(ctx context.Context, red perfil.Red, epoca *uint32) (app.ResultadoCuentas, error) {
	c, l, err := nuevoComprobador(ctx, red, "", nil, nil, func(string) {})
	if err != nil {
		return app.ResultadoCuentas{}, err
	}
	var e uint32
	if epoca != nil {
		e = *epoca
	} else {
		hay, u, err := l.UltimaFinalizada(ctx)
		if err != nil {
			return app.ResultadoCuentas{}, fmt.Errorf("no puedo leer la cadena: %w", err)
		}
		if !hay {
			return app.ResultadoCuentas{}, errors.New("todavía no se ha pagado ninguna época")
		}
		e = u
	}
	r, err := c.Epoca(ctx, e)
	if err != nil {
		return app.ResultadoCuentas{}, err
	}
	return app.ResultadoCuentas{Epoca: e, Coincide: r.Coincide, Recibos: r.Recibos, Cuentas: r.Cuentas.Nodos, Detalle: r.Detalle}, nil
}
