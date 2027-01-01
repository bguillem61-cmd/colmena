package mesas

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/crypto"
)

var (
	red     = perfil.Red{Perfil: perfil.Perfiles["definitivo"], Contratos: perfil.Contratos{Liquidador: "0x" + strings.Repeat("Ab", 20)}}
	carrera = strings.Repeat("c", 64)
	ahora   = time.UnixMilli(1767000000000)
)

func clave(t *testing.T) *ecdsa.PrivateKey {
	k, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func con(k *ecdsa.PrivateKey) func(string) (string, error) {
	return func(s string) (string, error) { return sobre.FirmarTexto(k, s) }
}

func anuncio(t *testing.T, k *ecdsa.PrivateKey, url string, cuando time.Time) tipos.Sobre {
	t.Helper()
	s, err := Firmar(red, carrera, url, cuando, con(k))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func codigo(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Codigo
	}
	return fmt.Sprint(err)
}

func TestRevisar(t *testing.T) {
	k := clave(t)
	s := anuncio(t, k, "http://8.8.8.8:8080", ahora)
	a, err := Revisar(red, s, ahora.Add(Vale-time.Second))
	if err != nil || a.Cuenta != sobre.Dir(crypto.PubkeyToAddress(k.PublicKey)) || a.URL != "http://8.8.8.8:8080" || a.Carrera != carrera {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := Revisar(red, s, ahora.Add(Vale)); codigo(err) != "caducado" {
		t.Errorf("uno caducado: %v", err)
	}
	if _, err := Revisar(red, s, ahora.Add(-adelanto-time.Second)); codigo(err) != "hora" {
		t.Errorf("uno del futuro: %v", err)
	}
	otra := red
	otra.Contratos.Liquidador = "0x" + strings.Repeat("11", 20)
	if _, err := Revisar(otra, s, ahora); codigo(err) != "otra_red" {
		t.Errorf("de otra red: %v", err)
	}
	// Con la misma firma no se puede decir otra dirección: sale otra cuenta.
	b, _ := sobre.B64.DecodeString(s.C)
	s.C = sobre.B64.EncodeToString([]byte(strings.Replace(string(b), "8.8.8.8", "8.8.4.4", 1)))
	if x, err := Revisar(red, s, ahora); err == nil && x.Cuenta == a.Cuenta {
		t.Error("un anuncio cambiado conserva a quien lo firmó")
	}
	// Otra forma de escribir lo mismo, con su firma buena, tampoco: habría dos anuncios iguales y distintos.
	raro, _ := sobre.CerrarBytes(k, Tipo, []byte(strings.Replace(string(b), `"v":1`, `"v": 1`, 1)))
	if _, err := Revisar(red, raro, ahora); codigo(err) != "forma" {
		t.Errorf("con otra forma: %v", err)
	}
}

func TestDireccion(t *testing.T) {
	for _, u := range []string{"http://8.8.8.8:8080", "https://mesa.ejemplo.org", "http://[2a00:1450::1]:80"} {
		if !Direccion(u, false) {
			t.Errorf("%s tendría que valer", u)
		}
	}
	for _, u := range []string{"", "http://", "ftp://8.8.8.8", "http://127.0.0.1:80", "http://192.168.1.2:80", "http://10.0.0.1", "http://169.254.169.254", "http://localhost:80", "http://casa", "http://x.local",
		"http://a@8.8.8.8", "http://8.8.8.8/x", "http://8.8.8.8/", "http://8.8.8.8?x=1", "http://8.8.8.8#x", "http://" + strings.Repeat("a", 220) + ".org", "http://[::1]:8080"} {
		if Direccion(u, false) {
			t.Errorf("%s no tendría que valer", u)
		}
	}
	if !Direccion("http://127.0.0.1:80", true) {
		t.Error("en la red de pruebas de una sola máquina valen las de aquí")
	}
}

func lista() *Lista { return &Lista{Red: red, Ahora: func() time.Time { return ahora }} }

func TestTopesYRenovar(t *testing.T) {
	l := lista()
	k := clave(t)
	if n, err := l.Poner(anuncio(t, k, "http://8.8.8.8:8080", ahora), "1.2.3.0/24"); err != nil || !n {
		t.Fatal(n, err)
	}
	if n, err := l.Poner(anuncio(t, k, "http://8.8.8.8:8081", ahora.Add(time.Second)), "1.2.3.0/24"); err != nil || !n {
		t.Fatal(n, err)
	}
	if _, err := l.Poner(anuncio(t, k, "http://8.8.8.8:8080", ahora), "1.2.3.0/24"); codigo(err) != "viejo" {
		t.Errorf("uno más viejo: %v", err)
	}
	if v := l.Ver(); len(v.Direcciones) != 1 || v.Direcciones[0] != "http://8.8.8.8:8081" {
		t.Fatalf("%+v", v)
	}
	for i := range porRed + 2 {
		_, err := l.Poner(anuncio(t, clave(t), "http://8.8.8.8:8080", ahora), "1.2.3.0/24")
		if (err == nil) != (i < porRed-1) {
			t.Errorf("la número %d de una misma red: %v", i+2, err)
		}
	}
	// Las que ya estaban se renuevan aunque su red esté llena.
	if _, err := l.Poner(anuncio(t, k, "http://8.8.8.8:8082", ahora.Add(2*time.Second)), "1.2.3.0/24"); err != nil {
		t.Errorf("no deja renovar: %v", err)
	}
	if _, err := l.Poner(anuncio(t, clave(t), "http://8.8.8.8:8080", ahora), "9.9.9.0/24"); err != nil {
		t.Errorf("otra red: %v", err)
	}
	// Y al caducar dejan sitio.
	l.Ahora = func() time.Time { return ahora.Add(Vale + time.Minute) }
	if v := l.Ver(); len(v.Direcciones) != 0 {
		t.Errorf("se enseñan caducadas: %v", v.Direcciones)
	}
	if _, err := l.Poner(anuncio(t, clave(t), "http://8.8.8.8:8080", l.Ahora()), "1.2.3.0/24"); err != nil {
		t.Errorf("las caducadas siguen ocupando: %v", err)
	}
}

func TestLlenarlaNoDejaFueraALosDemas(t *testing.T) {
	l := lista()
	for i := range maxTodas {
		if _, err := l.Poner(anuncio(t, clave(t), "http://8.8.8.8:8080", ahora), fmt.Sprint("puerta mala-", i/porPuerta)); err != nil {
			t.Fatal(i, err)
		}
	}
	k := clave(t)
	if _, err := l.Poner(anuncio(t, k, "http://1.1.1.1:8080", ahora), "7.7.7.0/24"); err != nil {
		t.Fatalf("con la lista llena desde pocos sitios, no entra otro: %v", err)
	}
	if v := l.Ver(); len(v.Direcciones) != maxTodas || !strings.Contains(strings.Join(v.Direcciones, " "), "http://1.1.1.1:8080") {
		t.Errorf("%d mesas", len(v.Direcciones))
	}
}

func TestCopiarDeOtraPuerta(t *testing.T) {
	buena, mala := anuncio(t, clave(t), "http://1.1.1.1:8080", ahora), anuncio(t, clave(t), "http://2.2.2.2:8080", ahora)
	mala.F = buena.F // la firma es de otro texto
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/mesas" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(Respuesta{Sobres: []tipos.Sobre{mala, buena}, Direcciones: []string{"http://6.6.6.6"}})
	}))
	defer s.Close()
	l := lista()
	l.HTTP, l.Puertas = enlace.NuevoHTTP(true), func() []string { return []string{s.URL} }
	l.Copiar(context.Background())
	hay := l.Ver().Direcciones
	// La de la firma cambiada puede entrar a nombre de una cuenta cualquiera, que nadie tiene: no quita el sitio a la suya. Lo que no puede es
	// colarse lo que la puerta dice sin firma.
	if !strings.Contains(strings.Join(hay, " "), "http://1.1.1.1:8080") || strings.Contains(strings.Join(hay, " "), "6.6.6.6") {
		t.Fatalf("%v", hay)
	}
}

// Una misma cuenta lleva la mesa de la red y las de algunas aspirantes: ninguna tapa a otra, y no puede llenar la lista con carreras inventadas.
func TestVariasMesasDeUnaCuenta(t *testing.T) {
	l, k := lista(), clave(t)
	pon := func(i int, cuando time.Time) {
		t.Helper()
		s, err := Firmar(red, fmt.Sprintf("%064x", i), fmt.Sprintf("http://8.8.8.8:%d", 9000+i), cuando, con(k))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.Poner(s, "1.2.3.0/24"); err != nil {
			t.Fatal(err)
		}
	}
	pon(0, ahora.Add(-2*time.Minute))
	pon(1, ahora.Add(-time.Minute))
	if v := l.Ver(); len(v.Direcciones) != 2 {
		t.Fatalf("la segunda tapa a la primera: %v", v.Direcciones)
	}
	for i := range porCuenta + 3 {
		pon(i, ahora.Add(time.Duration(i)*time.Second))
	}
	if v := l.Ver(); len(v.Direcciones) != porCuenta || strings.Contains(strings.Join(v.Direcciones, " "), ":9000") {
		t.Errorf("de una cuenta quedan las %d más nuevas: %v", porCuenta, v.Direcciones)
	}
}
