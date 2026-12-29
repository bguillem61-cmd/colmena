package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"colmena/interno/app"
	"colmena/interno/cadena"
	"colmena/interno/cartera"
	"colmena/interno/motor"
	"colmena/interno/perfil"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/common"
)

// cadenaConMonedas es la cadena de memoria con saldo de sobra para cualquiera.
type cadenaConMonedas struct{ *cadena.Memoria }

func (cadenaConMonedas) Saldo(context.Context, common.Address) (*big.Int, error) {
	return new(big.Int).Mul(big.NewInt(1000), big.NewInt(1e18)), nil
}

func redDeUnaPuerta(puerta string) *perfil.Red {
	r := &perfil.Red{V: 1, CadenaID: 42161, Perfil: perfil.Perfiles["local"], Puertas: []string{puerta}}
	r.Contratos.Liquidador, r.Azar = sobre.Dir(common.HexToAddress("0x11")), "drand"
	for i := range 9 {
		r.Puestos = append(r.Puestos, perfil.Puesto{Dir: sobre.Dir(common.BigToAddress(big.NewInt(int64(100 + i))))})
	}
	return r
}

// pagosDePrueba es una cartera con monedas delante de una puerta de mentira.
func pagosDePrueba(t *testing.T, puerta http.HandlerFunc) *pagosApp {
	t.Helper()
	k, err := cartera.Crear(filepath.Join(t.TempDir(), cartera.Fichero), "")
	ok(t, err)
	s := httptest.NewServer(puerta)
	t.Cleanup(s.Close)
	ahora := time.Now().Unix()
	c := cadena.ConfigMemoria{CadenaID: 42161, Nombre: "ENSAYO SIN VALOR", Simbolo: "ENSAYO", Empresa: common.HexToAddress("0xe0"),
		Ahora: ahora, Genesis: ahora + 1, Dia: 86400, Fin: ahora + 90*86400}
	for i := range c.Asientos {
		c.Asientos[i] = common.BigToAddress(big.NewInt(int64(100 + i)))
	}
	m, err := cadena.NuevaMemoria(c)
	ok(t, err)
	red := redDeUnaPuerta(s.URL)
	return &pagosApp{red: red, dinero: &lectorDinero{red: red, c: cadenaConMonedas{m}}, cartera: func() *cartera.Cartera { return k }}
}

// Si no se sabe cómo ha acabado una recarga, pulsar otra vez repite la misma orden, que la red solo hace una vez.
func TestRepetirUnaRecargaNoGastaElDoble(t *testing.T) {
	var numeros []string
	estado := http.StatusBadGateway
	g := pagosDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Numero, Valor string }
		_ = json.NewDecoder(r.Body).Decode(&q)
		numeros = append(numeros, q.Valor+" "+q.Numero)
		w.WriteHeader(estado)
		_, _ = w.Write([]byte(`{"tx":"0x1","error":"corte","detalle":"se ha cortado"}`))
	})
	recargar := func(monedas int, e int) bool {
		estado = e
		_, err := g.Recargar(context.Background(), monedas)
		return err == nil
	}
	if recargar(5, http.StatusBadGateway) {
		t.Fatal("la puerta ha fallado y no lo dice")
	}
	if !recargar(5, http.StatusOK) || numeros[0] != numeros[1] {
		t.Fatalf("ha firmado otra recarga de la misma cantidad sin saber si la primera llegó: %v", numeros)
	}
	if !recargar(5, http.StatusOK) || numeros[1] == numeros[2] {
		t.Fatal("una recarga ya hecha no se repite: la siguiente es otra")
	}
	if recargar(5, http.StatusBadGateway) || !recargar(20, http.StatusOK) || numeros[3] == numeros[4] {
		t.Fatal("otra cantidad es otra recarga")
	}
	if recargar(5, http.StatusBadGateway) || numeros[3] != numeros[5] {
		t.Fatalf("la de 5 seguía en duda y ha firmado otra: %v", numeros)
	}
	// Que una puerta diga que no, no demuestra que otra no la haya hecho.
	if recargar(1, http.StatusConflict) || !recargar(1, http.StatusOK) || numeros[6] != numeros[7] {
		t.Fatalf("ha firmado otra recarga con la primera sin aclarar: %v", numeros)
	}
}

// Entregar puede tardar minutos y sigue aunque se cierre la página. Pulsar otra vez mientras tanto (otra pestaña, o la
// misma recargada) tampoco puede firmar una segunda: iría a otra puerta y se harían las dos.
func TestPulsarDosVecesRecargarNoGastaElDoble(t *testing.T) {
	numeros, sigue := make(chan string, 2), make(chan struct{})
	g := pagosDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Numero string }
		_ = json.NewDecoder(r.Body).Decode(&q)
		numeros <- q.Numero
		<-sigue
		_, _ = w.Write([]byte(`{"tx":"0x1"}`))
	})
	fin := make(chan error, 2)
	pulsar := func() { _, err := g.Recargar(context.Background(), 5); fin <- err }
	go pulsar()
	primera := <-numeros
	go pulsar()
	segunda := <-numeros
	close(sigue)
	if err := errors.Join(<-fin, <-fin); err != nil {
		t.Fatal(err)
	}
	if primera != segunda {
		t.Fatalf("ha firmado dos recargas a la vez: %s y %s", primera, segunda)
	}
}

// Palabras de ejemplo que conoce todo el mundo, y la cuenta que da con ellas cualquier otra cartera.
const (
	palabrasPublicas = "test test test test test test test test test test test junk"
	cuentaPublica    = "0xf39fd6e51aad88f6f4ce6ab8827279cfffb92266"
)

// Volver a la cartera de siempre desde la página, sin ventana de órdenes ni cerrar el programa: en un ordenador nuevo, con el
// fichero estropeado y con una contraseña que aquí no se puede escribir. La que había nunca se borra.
func TestRecuperarDesdeLaPagina(t *testing.T) {
	t.Setenv("RED_CONTRASENA", "")
	palabras := strings.Fields(palabrasPublicas)
	for que, poner := range map[string]func(ruta string) error{
		"ordenador nuevo": func(string) error { return nil }, // el programa crea una al abrirse
		"estropeada":      func(ruta string) error { return os.WriteFile(ruta, []byte("{"), 0o600) },
		"con contraseña":  func(ruta string) error { _, err := cartera.Crear(ruta, "una contraseña"); return err },
	} {
		t.Run(que, func(t *testing.T) {
			dir, registro := t.TempDir(), &bytes.Buffer{}
			ruta := filepath.Join(dir, cartera.Fichero)
			ok(t, poner(ruta))
			c := app.Config{Dir: dir, Registro: log.New(registro, "", 0), Red: redDeUnaPuerta("http://127.0.0.1:1")}
			conectar(&c)
			nueva := que == "ordenador nuevo"
			if _, err := c.Cartera(); (err == nil) != nueva || err != nil && (!strings.Contains(err.Error(), "12 palabras") || strings.Contains(err.Error(), "--")) {
				t.Fatal("la página no dice cómo arreglarlo, o manda a una ventana de órdenes:", err)
			}
			habia, err := os.ReadFile(ruta)
			ok(t, err)
			ficha, _ := cartera.Ver(ruta)

			// Mirar no toca nada.
			mal := slices.Clone(palabras)
			mal[2] = "testt"
			if r, err := c.Recuperar(mal, false); err != nil || !slices.Equal(r.Malas, []int{3}) || r.Cartera != nil {
				t.Fatalf("%+v %v", r, err)
			}
			if r, err := c.Recuperar(palabras[:11], false); err != nil || r.Malas != nil || r.Cartera != nil {
				t.Fatalf("con 11: %+v %v", r, err)
			}
			r, err := c.Recuperar(palabras, false)
			if err != nil || r.Cartera.Cuenta() != cuentaPublica || r.Apartada != "" || r.Anterior == nil {
				t.Fatalf("%+v %v", r, err)
			}
			if quiero := sobre.Dir(ficha.Cuenta); que != "estropeada" && *r.Anterior != quiero || que == "estropeada" && *r.Anterior != "" {
				t.Fatalf("dice que ahora está %q, y es %q", *r.Anterior, quiero)
			}
			if b, err := os.ReadFile(ruta); err != nil || !bytes.Equal(b, habia) {
				t.Fatal("solo por mirar ha cambiado la cartera", err)
			}

			// Al confirmar, la nueva queda puesta para ahora y para la próxima vez, y la otra al lado.
			if r, err = c.Recuperar(palabras, true); err != nil || r.Cartera.Cuenta() != cuentaPublica {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(filepath.Join(dir, r.Apartada)); err != nil || !bytes.Equal(b, habia) {
				t.Fatalf("la que había no está en %q: %v", r.Apartada, err)
			}
			if k, err := abrirCartera(dir); err != nil || sobre.Dir(k.Cuenta()) != cuentaPublica {
				t.Fatal(err)
			}
			if p, err := c.Pagos.(*pagosApp).pagador(); err != nil || p.Cuenta() != cuentaPublica {
				t.Fatal("los pagos no usan la cartera nueva:", err)
			}
			n, err := c.NuevoNodo(t.Context(), struct{ motor.Motor }{}, 1)
			ok(t, err)
			if e := n.(nodoApp).Nodo.Estado(); e.Cuenta != cuentaPublica || e.Nodo != r.Cartera.Nodo() {
				t.Fatalf("el trabajo es de otra cartera: cobra %s y firma %s", e.Cuenta, e.Nodo)
			}
			ok(t, os.RemoveAll(filepath.Join(dir, "nodo"))) // sus pruebas, vacías todavía
			// Las palabras no están en ningún fichero ni en el registro.
			l, err := os.ReadDir(dir)
			ok(t, err)
			for _, f := range l {
				b, err := os.ReadFile(filepath.Join(dir, f.Name()))
				ok(t, err)
				if bytes.Contains(b, []byte("junk")) {
					t.Fatal("las palabras están escritas en", f.Name())
				}
			}
			if len(l) != 2 || strings.Contains(registro.String(), "junk") {
				t.Fatal(l, registro.String())
			}
		})
	}
}

// Al cambiar de cartera no queda nada de la otra: ni su clave para firmar, ni una recarga suya que repetir.
func TestCambiarDeCarteraOlvidaLosPagosDeLaOtra(t *testing.T) {
	var de []string
	g := pagosDePrueba(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct{ De, Numero string }
		_ = json.NewDecoder(r.Body).Decode(&q)
		de = append(de, q.De+" "+q.Numero)
		w.WriteHeader(http.StatusBadGateway)
	})
	antes := g.cartera()
	if _, err := g.pagador(); err != nil || g.AMedias() {
		t.Fatal(err)
	}
	if _, err := g.Recargar(context.Background(), 5); err == nil || !g.AMedias() {
		t.Fatal("la recarga ha quedado en duda y no lo dice", err)
	}
	k, err := cartera.DePalabras(palabrasPublicas)
	ok(t, err)
	g.cartera = func() *cartera.Cartera { return k }
	if p, err := g.pagador(); err != nil || p.Cuenta() != cuentaPublica {
		t.Fatal("sigue pagando con la clave de antes", err)
	}
	if g.AMedias() {
		t.Fatal("la recarga en duda era de la otra cartera")
	}
	if _, err := g.Recargar(context.Background(), 5); err == nil {
		t.Fatal("la puerta falla siempre")
	}
	if len(de) != 2 || !strings.HasPrefix(de[0], sobre.Dir(antes.Cuenta())) || !strings.HasPrefix(de[1], cuentaPublica) {
		t.Fatalf("ha repetido la recarga de la otra cartera: %v", de)
	}
}
