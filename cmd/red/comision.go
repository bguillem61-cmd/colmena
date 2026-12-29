package main

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/perfil"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func init() {
	ordenes["repartir-comision"] = orden{"rellena de ETH las carteras de servicio de los servidores (uso interno)", correrRepartirComision}
}

// cuentasPrevistas es a cuántas personas por época se cuenta con entregar lo suyo si no se dice otra cosa.
const cuentasPrevistas = 10

func correrRepartirComision(ctx context.Context, args []string) error {
	fs := opciones("repartir-comision")
	var rpc, a lista
	fs.Var(&rpc, "rpc", "direcciones para hablar con la cadena, separadas por comas (normal: tres públicas)")
	id := fs.Int64("cadena", cadena.CadenaArbitrum, "número de la cadena")
	clave := fs.String("clave-fichero", "", "fichero con la clave de la cartera que paga")
	fs.Var(&a, "a", "cuentas que se rellenan, separadas por comas")
	hasta := fs.String("hasta", "", "ETH que debe tener cada una, por ejemplo 0,0005; sin esto se calcula con --red o --perfil")
	rutaRed := fs.String("red", "", "red.json: calcula lo que falta para llegar hasta el final de esa red (si no termina, para sus próximas 52 épocas)")
	nombrePerfil := fs.String("perfil", "", "lo mismo antes de crear los contratos: ensayo-cerrado o ensayo-publico")
	cuentas := fs.Int64("cuentas", cuentasPrevistas, "personas a las que se cuenta con entregar lo suyo en cada época")
	mirar := fs.Bool("mirar", false, "no paga nada: solo dice qué tiene cada una y si le llega. Sale con 1 si alguna no llega")
	si := fs.Bool("si", false, "enviar de verdad; sin esto solo se enseña lo que se haría")
	if err := leer(fs, args); err != nil {
		return err
	}
	switch {
	case fs.NArg() > 0:
		return malUso("sobra «%s»", fs.Arg(0))
	case len(a) == 0 || *clave == "" && !*mirar:
		return malUso("faltan --clave-fichero o --a")
	case *hasta == "" && *rutaRed == "" && *nombrePerfil == "" || *mirar && *hasta != "":
		return malUso("di cuánto: --red (o --perfil si aún no hay contratos) para llegar hasta el final, o --hasta con una cantidad")
	case len(rpc) == 0 && *id != cadena.CadenaArbitrum:
		return malUso("falta --rpc")
	case len(rpc) == 0:
		rpc = rpcPublicos
	}
	var v *big.Int
	var prev cadena.Prevision
	var cuando string
	if *hasta != "" {
		var err error
		if v, err = leerCantidad(*hasta); err != nil {
			return malUso("--hasta: %v", err)
		}
	} else {
		p, fin, err := hastaCuando(*rutaRed, *nombrePerfil, time.Now().Unix())
		if err != nil {
			return err
		}
		// Los nueve puestos se reparten por igual entre los servidores: cada cartera hace su parte.
		prev = cadena.Prever(p, fin, time.Now().Unix(), (9+len(a)-1)/len(a), nil)
		v = prev.Con(*cuentas)
		cuando = hastaDonde(p, fin, prev.Epocas)
		fmt.Printf("%s: se cuenta %s. Cada cartera necesita %s para publicar su parte y %s para entregar además lo suyo a %d personas en cada época.\n",
			p.Nombre, cuando, cadena.Ether(prev.Reserva), cadena.Ether(v), *cuentas)
	}
	var l []common.Address
	for _, x := range a {
		d, err := direccionEscrita(x)
		if err != nil {
			return malUso("--a, %s: %v", x, err)
		}
		l = append(l, d)
	}
	if *mirar {
		return mirarComisiones(ctx, rpc, *id, l, prev, *cuentas, cuando)
	}
	k, err := leerClave(*clave, false)
	if err != nil {
		return err
	}
	p, err := cadena.PlanearComision(ctx, rpc, *id, crypto.PubkeyToAddress(k.PublicKey), l, v)
	if err != nil {
		return err
	}
	fmt.Printf("Paga %s, que tiene %s\n", p.Paga.Hex(), cadena.Ether(p.Saldo))
	for _, x := range p.Rellenos {
		que := "ya tiene bastante"
		if x.Manda.Sign() > 0 {
			que = "se le mandan " + cadena.Ether(x.Manda)
		}
		fmt.Printf("  %s tiene %s: %s\n", x.Cuenta.Hex(), cadena.Ether(x.Tiene), que)
	}
	if p.Total.Sign() == 0 {
		fmt.Println("No hace falta mandar nada.")
		return nil
	}
	fmt.Printf("Total: %s, más %s de comisión como mucho.\n", cadena.Ether(p.Total), cadena.Ether(p.Comision))
	if !*si {
		if p.Saldo.Cmp(p.Necesario) < 0 {
			fmt.Printf("A quien paga le faltan %s.\n", cadena.Ether(p.Falta()))
		}
		fmt.Println("No se ha enviado nada. Para enviarlo, repite la orden con --si.")
		return nil
	}
	r, err := cadena.RepartirComision(ctx, rpc, *id, k, l, v)
	for _, x := range r {
		fmt.Printf("  enviado: transacción %s, comisión %s\n", x.Tx, cadena.Ether(x.Coste()))
	}
	if err != nil {
		var dudosa *cadena.ErrSinConfirmar
		if errors.As(err, &dudosa) {
			return fmt.Errorf("%w. Al repetirla, esta orden vuelve a mirar los saldos", err)
		}
		return err
	}
	fmt.Println("Hecho.")
	return nil
}

// hastaCuando dice con qué reloj va una red y cuándo termina; 0 = nunca.
func hastaCuando(ruta, nombre string, ahora int64) (perfil.Perfil, int64, error) {
	if ruta != "" {
		r, err := abrirRed(ruta)
		return r.Perfil, r.Contratos.Fin, err
	}
	p, hay := perfil.Perfiles[nombre]
	if !hay {
		return p, 0, malUso("no conozco el perfil «%s»", nombre)
	}
	if p.DuracionDias == 0 {
		return p, 0, nil
	}
	return p, ahora + p.DuracionDias*86400, nil
}

// hastaDonde dice para cuánto se calcula el dinero. Una moneda que no termina no tiene «hasta el final»: en la prueba
// cerrada, 52 épocas son poco más de una hora.
func hastaDonde(p perfil.Perfil, fin, epocas int64) string {
	if fin != 0 {
		return fmt.Sprintf("hasta el final, que son %d épocas", epocas)
	}
	n, que := epocas*p.Epoca()/60, "minutos"
	if n > 2*24*60 {
		n, que = n/(24*60), "días"
	}
	return fmt.Sprintf("solo para %d épocas más, unos %d %s: esta moneda no termina", epocas, n, que)
}

// comoVa dice si a una cartera le llega el dinero: para publicar y, además, para seguir entregando lo suyo a la gente.
// Lo segundo se acaba mucho antes, y con ello también las recargas.
func comoVa(p cadena.Prevision, saldo *big.Int, cuentas int64) (que string, publica, entrega bool) {
	publica, entrega = saldo.Cmp(p.Reserva) >= 0, int64(p.Cobros(saldo)) >= cuentas
	comodo := p.Con(cuentas)
	falta := cadena.Ether(new(big.Int).Sub(comodo, saldo))
	switch {
	case !publica:
		return "AVISO: NO LE LLEGA PARA PUBLICAR. Le faltan " + falta, false, false
	case !entrega:
		return fmt.Sprintf("AVISO: le llega para publicar, pero en la próxima época solo puede entregar lo suyo a %d personas. Le faltan %s", p.Cobros(saldo), falta), true, false
	}
	que = fmt.Sprintf("le llega; en la próxima época puede entregar lo suyo a %d personas", p.Cobros(saldo))
	if saldo.Cmp(comodo) < 0 {
		que += ". Para llegar así, le faltan " + falta
	}
	return que, true, true
}

func mirarComisiones(ctx context.Context, rpc []string, id int64, l []common.Address, p cadena.Prevision, cuentas int64, cuando string) error {
	saldos, err := cadena.SaldosComision(ctx, rpc, id, l)
	if err != nil {
		return err
	}
	sinPublicar, sinEntregar := 0, 0
	for i, d := range l {
		que, publica, entrega := comoVa(p, saldos[i], cuentas)
		if !publica {
			sinPublicar++
		} else if !entrega {
			sinEntregar++
		}
		fmt.Printf("  %s tiene %s: %s\n", d.Hex(), cadena.Ether(saldos[i]), que)
	}
	switch {
	case sinPublicar > 0:
		return fmt.Errorf("a %d de %d carteras no les llega el dinero de las comisiones (%s)", sinPublicar, len(l), cuando)
	case sinEntregar > 0:
		return fmt.Errorf("a %d de %d carteras ya casi no les llega para entregar pagos ni recargas: solo les queda lo de publicar", sinEntregar, len(l))
	}
	return nil
}

// Fondos dice cuánto tiene la cartera de servicio y a cuánto está la comisión. Los puestos lo usan para no gastar en
// cobros de otros lo que hace falta para publicar.
func (p *cadenaPerezosa) Fondos(ctx context.Context) (cadena.Fondos, error) {
	c, err := p.abrir(ctx)
	if err != nil {
		return cadena.Fondos{}, err
	}
	x, ok := c.(*cadena.Cliente)
	if !ok {
		return cadena.Fondos{}, errors.New("conexión a la cadena desconocida")
	}
	return x.Fondos(ctx)
}

// comisionLibre es lo que la cartera de servicio puede gastar en recargas de otras personas: lo que sobra tras
// guardar lo de publicar y pagar hasta el final los puestos que lleva este servidor.
func (s *servidor) comisionLibre(ctx context.Context) (*big.Int, error) {
	f, err := s.cadena.Fondos(ctx)
	if err != nil {
		return nil, err
	}
	p := cadena.Prever(s.o.red.Perfil, s.o.red.Contratos.Fin, time.Now().Unix(), s.gestor.cuantas(), f.Precio)
	return new(big.Int).Sub(f.Saldo, p.Reserva), nil
}
