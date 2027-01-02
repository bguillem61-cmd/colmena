package main

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/claves"
	"colmena/interno/cuidador"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// La lista pública de puertas la puede llenar cualquiera de anuncios inventados. Aunque ya no se consiga leer entera, una puerta de verdad se sigue apuntando antes de que caduque su sitio, y sin gastar una comisión
// cada vez que mira.
func TestUnaPuertaSeApuntaAunqueNoSeLeaLaLista(t *testing.T) {
	const dia = 86400
	yo := cadena.AnuncioPuerta{Quien: common.HexToAddress("0x1"), Clave: [32]byte{31: 7}, Dominio: "puerta.ejemplo"}
	con := func(caduca int64, f func(*cadena.AnuncioPuerta)) []cadena.AnuncioPuerta {
		x := yo
		if x.Caduca = caduca; f != nil {
			f(&x)
		}
		return []cadena.AnuncioPuerta{{Quien: common.HexToAddress("0x2"), Dominio: "otra.ejemplo", Caduca: 1e9}, x}
	}
	const ahora = 1000 * dia
	for _, x := range []struct {
		que     string
		l       []cadena.AnuncioPuerta
		aMedias bool
		ultima  int64
		toca    bool
	}{
		{"está y le queda tiempo", con(ahora+31*dia, nil), false, 0, false},
		{"está, aunque no se haya leído entera", con(ahora+31*dia, nil), true, 0, false},
		{"le quedan menos de treinta días", con(ahora+30*dia, nil), false, 0, true},
		{"ha cambiado de nombre", con(ahora+80*dia, func(a *cadena.AnuncioPuerta) { a.Dominio = "antes.ejemplo" }), false, 0, true},
		{"ha cambiado de clave", con(ahora+80*dia, func(a *cadena.AnuncioPuerta) { a.Clave = [32]byte{} }), false, 0, true},
		{"no está", con(0, nil)[:1], false, 0, true},
		{"no se lee entera y no sabe si está", nil, true, 0, true},
		{"no se lee entera y se apuntó hace poco", nil, true, ahora - 40*dia, false},
		{"no se lee entera y se apuntó hace mucho", nil, true, ahora - 46*dia, true},
	} {
		if toca := tocaApuntarse(x.l, x.aMedias, yo, ahora, dia, x.ultima); toca != x.toca {
			t.Errorf("%s: %v", x.que, toca)
		}
	}
}

// Quien encuentre esta puerta en la lista pública entra por el nombre con el que se ha apuntado: tiene que haber certificado de ese nombre. Los de su dirección siguen, y con el nuevo no se presenta a las demás, que
// puede que todavía no lleve aquí.
func TestElNombreDeLaListaTambienPideCertificado(t *testing.T) {
	ip := func() (string, error) { return "1.2.3.4", nil }
	sinIP := func() (string, error) { return "", cuidador.ErrLaLlevaOtro }
	for _, x := range []struct {
		que           string
		o             opcionesServidor
		ip            func() (string, error)
		piden, suyos  string
		ipCertificado string
	}{
		{"además de los de su dirección", opcionesServidor{ip: "auto", anunciarse: "a.ejemplo"}, ip, "1-2-3-4.sslip.io 1-2-3-4.nip.io a.ejemplo", "1-2-3-4.sslip.io 1-2-3-4.nip.io", "1.2.3.4"},
		{"no se pide dos veces", opcionesServidor{ip: "auto", anunciarse: "1-2-3-4.sslip.io"}, ip, "1-2-3-4.sslip.io 1-2-3-4.nip.io", "1-2-3-4.sslip.io 1-2-3-4.nip.io", "1.2.3.4"},
		{"con --nombres", opcionesServidor{ip: "no", nombres: []string{"Otro.ejemplo"}, anunciarse: "a.ejemplo"}, ip, "Otro.ejemplo a.ejemplo", "Otro.ejemplo", ""},
		{"detrás de un router, es el único", opcionesServidor{ip: "auto", anunciarse: "a.ejemplo"}, sinIP, "a.ejemplo", "a.ejemplo", ""},
		{"sin --anunciar, como antes", opcionesServidor{ip: "auto"}, ip, "1-2-3-4.sslip.io 1-2-3-4.nip.io", "1-2-3-4.sslip.io 1-2-3-4.nip.io", "1.2.3.4"},
	} {
		c, suyos, err := x.o.paraCertificado(x.ip)
		if err != nil || strings.Join(c.Nombres, " ") != x.piden || strings.Join(suyos, " ") != x.suyos || c.IP != x.ipCertificado {
			t.Errorf("%s: %v %v %v %v", x.que, c.Nombres, suyos, c.IP, err)
		}
	}
	if _, _, err := (opcionesServidor{ip: "auto"}).paraCertificado(sinIP); err == nil || !strings.Contains(err.Error(), "--nombres 1-2-3-4.sslip.io") {
		t.Errorf("sin dirección pública hay que decir qué escribir: %v", err)
	}
	if _, _, err := (opcionesServidor{ip: "auto"}).paraCertificado(func() (string, error) { return "", errors.New("network is unreachable") }); err == nil || !strings.Contains(err.Error(), "no tiene conexión a internet") || strings.Contains(err.Error(), "router") {
		t.Errorf("sin internet la culpa no es del router: %v", err)
	}
	for _, x := range [][2]string{{"Puerta.Ejemplo.org", "puerta.ejemplo.org"}, {"https://puerta.ejemplo.org/", "puerta.ejemplo.org"}, {"", ""}, {"1-2-3-4.sslip.io", "1-2-3-4.sslip.io"}} {
		if n, err := leerAnunciar(x[0]); err != nil || n != x[1] {
			t.Errorf("%q: %q %v", x[0], n, err)
		}
	}
	for _, x := range []string{"1.2.3.4", "puerta", "puerta.ejemplo.org:8443", "https://puerta.ejemplo.org/x", "-a.ejemplo", "a-.ejemplo", "a..ejemplo", "ñ.ejemplo", "a.b.1c", "a.ejemplo."} {
		if n, err := leerAnunciar(x); err == nil { // el contrato no lo admitiría, y se intentaría para siempre
			t.Errorf("admite %q como %q", x, n)
		}
	}
}

type listaFalsa struct {
	l       []cadena.AnuncioPuerta
	pagadas []string
}

func (k *listaFalsa) Ahora(context.Context) (int64, error) { return 1000 * 86400, nil }
func (k *listaFalsa) Puertas(context.Context, int) ([]cadena.AnuncioPuerta, error) {
	return k.l, nil
}
func (k *listaFalsa) AnunciarPuerta(_ context.Context, clave [32]byte, dominio string) (string, error) {
	k.pagadas = append(k.pagadas, dominio)
	return "0x1", nil
}

// Apuntarse cuesta dinero, y un nombre que no lleva aquí no le sirve a nadie: no se paga hasta entrar por él en este mismo servidor.
func TestNoSePagaPorUnNombreQueNoLlevaAqui(t *testing.T) {
	red := perfil.Red{V: 1, Perfil: perfil.Perfiles["local"]}
	red.Contratos.Liquidador = "0x" + strings.Repeat("ab", 20)
	clave := func() *ecdsa.PrivateKey {
		k, err := crypto.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	// una puerta que saluda con esa clave y con el nombre que le den; vacío, con el que la han llamado
	puerta := func(k *ecdsa.PrivateKey, nombre string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := nombre
			if n == "" {
				n = r.Host
			}
			x, err := enlace.FirmarHola(k, red.Contratos.Liquidador, n, r.URL.Query().Get("reto"), "prueba", time.Now())
			if err != nil {
				t.Error(err)
			}
			json.NewEncoder(w).Encode(enlace.ConSobre{Sobre: x})
		}))
		t.Cleanup(s.Close)
		return s.URL
	}
	web := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(web.Close)
	nadie := httptest.NewServer(nil)
	nadie.Close()
	mia := clave()
	si, no := func(string) bool { return true }, func(string) bool { return false }
	for _, x := range []struct {
		que, base string
		cifrada   func(string) bool
		dice      string // vacío = se apunta
	}{
		{"lleva aquí", puerta(mia, ""), no, ""},
		{"lleva a otra puerta", puerta(clave(), ""), si, "otro servidor de la red"},
		{"otro programa le cambia el nombre", puerta(mia, "otro.ejemplo"), no, "recibe otro nombre"},
		{"lleva a una página cualquiera", web.URL, si, "no se entra en este servidor"},
		{"no contesta nadie", nadie.URL, no, "no se entra en este servidor"},
		{"no puede entrar en sí mismo, pero le han dado el certificado", nadie.URL, si, ""},
		{"el cifrado lo pone otro programa", nadie.URL, nil, "no se entra en este servidor"},
		{"el nombre no existe", "https://no-existe.invalid", si, "no lleva a ningún sitio"},
	} {
		s := &servidor{o: opcionesServidor{red: red}, claves: &claves.Claves{Puerta: mia}, cifrada: x.cifrada}
		k := &listaFalsa{}
		cuando, tx, err := apuntarse(t.Context(), k, cadena.AnuncioPuerta{Quien: common.HexToAddress("0x1"), Dominio: "a.ejemplo"}, 86400, 0, func(c context.Context) error { return s.traeAqui(c, enlace.NuevoHTTP(true), x.base) })
		if x.dice == "" {
			if err != nil || tx == "" || cuando != 1000*86400 || !slices.Equal(k.pagadas, []string{"a.ejemplo"}) {
				t.Errorf("%s: tenía que apuntarse: %v %v", x.que, k.pagadas, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), x.dice) || len(k.pagadas) != 0 || cuando != 0 {
			t.Errorf("%s: no tenía que pagar: %v %v", x.que, k.pagadas, err)
		}
	}
}
