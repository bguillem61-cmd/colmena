package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/puerta/enlace"
	vivas "colmena/interno/sillas"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

// La lista pública de puertas es el contrato Registro: por ella se entra en la red si un día no contesta ninguna de las que trae el programa. Apuntarse cuesta una comisión, y solo sirve si por ese nombre
// se entra. Por eso se pide también su certificado (servidor.go) y no se paga hasta ver que lleva a este servidor.

// nombreDeLista es lo que admite el contrato: partes de letras minúsculas, cifras y guiones, y la última empieza por letra, para que no quepa una dirección numérica, que señalaría una casa.
var nombreDeLista = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z](?:[a-z0-9-]*[a-z0-9])?$`)

// leerAnunciar admite también la dirección entera, que es como la enseña el navegador.
func leerAnunciar(s string) (string, error) {
	n := strings.ToLower(strings.TrimSpace(s))
	if n == "" {
		return "", nil
	}
	n = strings.TrimRight(strings.TrimPrefix(n, "https://"), "/")
	if len(n) > 253 || !nombreDeLista.MatchString(n) {
		return "", malUso("--anunciar «%s»: tiene que ser un nombre de internet, como puerta.ejemplo.org. Si no tienes ninguno, vale 1-2-3-4.sslip.io, con los números de tu dirección", s)
	}
	return n, nil
}

// tocaApuntarse dice si hay que apuntar esta puerta otra vez. l es lo que se ha podido leer de la lista, y aMedias, si ha faltado algo. Cada anuncio inventado cuesta céntimos: con muchos puede que no se lea entera nunca, y
// si hiciera falta, a los 90 DIA habrían desaparecido de ella todas las puertas de verdad. ultima es cuándo se apuntó desde que está encendida; 0 = ninguna vez.
func tocaApuntarse(l []cadena.AnuncioPuerta, aMedias bool, yo cadena.AnuncioPuerta, ahora, dia, ultima int64) bool {
	if i := slices.IndexFunc(l, func(a cadena.AnuncioPuerta) bool { return a.Quien == yo.Quien }); i >= 0 {
		return l[i].Dominio != yo.Dominio || l[i].Clave != yo.Clave || l[i].Caduca <= ahora+30*dia
	}
	return !aMedias || ultima == 0 || ahora > ultima+45*dia
}

// listaPublica es lo que hace falta del contrato Registro para apuntarse en él.
type listaPublica interface {
	Ahora(ctx context.Context) (int64, error)
	Puertas(ctx context.Context, max int) ([]cadena.AnuncioPuerta, error)
	AnunciarPuerta(ctx context.Context, clave [32]byte, dominio string) (string, error)
}

// apuntarse apunta esta puerta si toca, y solo si traeAqui no dice nada en contra. Devuelve cuándo lo ha hecho, o ultima si no hacía falta.
func apuntarse(ctx context.Context, k listaPublica, yo cadena.AnuncioPuerta, dia, ultima int64, traeAqui func(context.Context) error) (cuando int64, tx string, err error) {
	ahora, err := k.Ahora(ctx)
	if err != nil {
		return ultima, "", err
	}
	lee, basta := context.WithTimeout(ctx, 100*time.Second) // que quede tiempo para apuntarse
	l, mal := k.Puertas(lee, 100000)
	basta()
	if !tocaApuntarse(l, mal != nil, yo, ahora, dia, ultima) {
		return ultima, "", nil
	}
	if err := traeAqui(ctx); err != nil {
		return ultima, "", err
	}
	if tx, err = k.AnunciarPuerta(ctx, yo.Clave, yo.Dominio); err != nil {
		return ultima, "", err
	}
	return ahora, tx, nil
}

// mantenerAnuncio tiene al día el nombre de esta puerta en la lista pública: caduca a los 90 DIA. entradas es por dónde se entra además, para decirlo junto.
func (s *servidor) mantenerAnuncio(ctx context.Context, entradas string) error {
	local, dia, nombre := s.o.red.Perfil.Nombre == "local", s.o.red.Perfil.Dia, s.o.anunciarse
	base, err := vivas.PorDonde(nombre, local)
	if err != nil {
		return err
	}
	yo := cadena.AnuncioPuerta{Quien: crypto.PubkeyToAddress(s.claves.Servicio.PublicKey), Dominio: nombre}
	copy(yo.Clave[12:], crypto.PubkeyToAddress(s.claves.Puerta.PublicKey).Bytes())
	h, ultima := enlace.NuevoHTTP(local), int64(0)
	uno := func() error {
		c, fin := context.WithTimeout(ctx, 3*time.Minute)
		defer fin()
		x, err := s.cadena.abrir(c)
		if err != nil {
			return err
		}
		k, ok := x.(listaPublica)
		if !ok {
			return errors.New("esta red no tiene lista pública de puertas")
		}
		var tx string
		if ultima, tx, err = apuntarse(c, k, yo, dia, ultima, func(c context.Context) error { return s.traeAqui(c, h, base) }); tx != "" {
			s.reg.Info("puerta apuntada en la lista pública de la red", "nombre", nombre, "tx", tx)
		}
		return err
	}
	for plazo := time.Now().Add(2 * time.Minute); s.cifrada != nil && !s.cifrada(nombre) && time.Now().Before(plazo); { // al encender, el certificado tarda un poco
		if !dormir(ctx, 2*time.Second) {
			return nil
		}
	}
	for fallos := 0; ctx.Err() == nil; {
		espera := min(max(time.Duration(dia)*time.Second, 30*time.Second), 24*time.Hour)
		if err := uno(); err == nil {
			fallos = 0
			s.avisar("lista pública de puertas", "")
			s.dice.di("Se entra por " + entradas + ". En la lista pública de la red está como " + nombre + ".")
		} else if ctx.Err() == nil {
			espera = min(espera, time.Minute<<min(fallos, 4))
			fallos++
			s.avisar("lista pública de puertas", fmt.Sprintf("esta puerta todavía no está en la lista pública de la red: %v. Lo vuelvo a intentar solo", err))
		}
		dormir(ctx, espera)
	}
	return nil
}

// traeAqui mira que por esa dirección se llegue a este mismo servidor, como llegará quien la lea en la lista. nil = sí.
func (s *servidor) traeAqui(ctx context.Context, h *http.Client, base string) error {
	c, fin := context.WithTimeout(ctx, 20*time.Second)
	defer fin()
	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	nombre := u.Hostname()
	x, err := enlace.Hola(c, h, base, strings.ToLower(s.o.red.Contratos.Liquidador), time.Now)
	switch {
	case err == nil && x.Dir != sobre.Dir(crypto.PubkeyToAddress(s.claves.Puerta.PublicKey)):
		return fmt.Errorf("por %s se entra en otro servidor de la red, no en este", nombre)
	case err == nil && !x.SuNombre:
		return fmt.Errorf("por %s se llega aquí, pero este servidor recibe otro nombre, y los demás no se fiarían. Si tienes delante otro programa, dile que no cambie el nombre (la cabecera Host)", nombre)
	case err == nil:
		return nil
	}
	donde := "la dirección de internet de este ordenador"
	if s.ip != "" {
		donde = s.ip
	}
	l, _ := net.DefaultResolver.LookupHost(ctx, nombre)
	switch {
	case len(l) == 0:
		return fmt.Errorf("el nombre %s no lleva a ningún sitio. En la página donde lo compraste, dile que lleve a %s", nombre, donde)
	case errors.As(err, new(*url.Error)) && s.cifrada != nil && s.cifrada(nombre):
		return nil // no ha contestado nadie. En algunas redes un ordenador no puede entrar en sí mismo por su dirección pública, y tener el certificado prueba lo mismo: para darlo han entrado aquí desde internet
	case s.ip != "" && !slices.Contains(l, s.ip):
		return fmt.Errorf("el nombre %s lleva a %s, y tiene que llevar a %s. Se cambia en la página donde lo compraste", nombre, strings.Join(l, " y "), donde)
	}
	return fmt.Errorf("por %s no se entra en este servidor. Mira que los puertos 80 y 443 estén abiertos para todo el mundo y, si tienes un router, que los mande a este ordenador", nombre)
}
