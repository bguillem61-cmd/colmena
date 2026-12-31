//go:build pruebas

package sillas

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"colmena/interno/cadena"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"

	"github.com/ethereum/go-ethereum/common"
)

// registroFalso es un contrato Registro con lo que se le ponga.
type registroFalso struct{ l []cadena.AnuncioPuerta }

func (r *registroFalso) Ahora(context.Context) (int64, error)                  { return time.Now().Unix(), nil }
func (r *registroFalso) Cambios(context.Context) ([]cadena.CambioSilla, error) { return nil, nil }
func (r *registroFalso) Puertas(context.Context, int) ([]cadena.AnuncioPuerta, error) {
	return r.l, nil
}
func (r *registroFalso) apunta(url string) {
	r.l = append(r.l, cadena.AnuncioPuerta{Quien: common.Address{1}, Dominio: "p" + url[strings.LastIndexByte(url, ':')+1:] + ".127-0-0-1.local"})
}

// Con dos mil direcciones falsas apuntadas antes, unas que no existen y otras que se quedan calladas, se encuentra a las honradas. La segunda vez
// no se pierde el tiempo con las que callaron, aunque el programa se haya cerrado.
func TestRegistroLlenoDeFalsas(t *testing.T) {
	red := perfil.Red{V: 1, Perfil: perfil.Perfiles["local"]}
	red.Contratos.Liquidador = "0x00000000000000000000000000000000000000aa"
	for i := range 9 {
		red.Puestos = append(red.Puestos, perfil.Puesto{Dir: fmt.Sprintf("0x%040x", i+1)})
	}
	r := &registroFalso{}
	callada, err := net.Listen("tcp", "127.0.0.1:0") // acepta la conexión y no dice nada
	if err != nil {
		t.Fatal(err)
	}
	defer callada.Close()
	var tocadas atomic.Int64
	go func() {
		for {
			c, err := callada.Accept()
			if err != nil {
				return
			}
			tocadas.Add(1)
			defer c.Close()
		}
	}()
	r.apunta("http://" + callada.Addr().String())
	for i := range 2000 { // puertos en los que no hay nadie
		r.apunta(fmt.Sprintf("http://127.0.0.1:%d", 1+i%1000+20000*(i/1000)))
	}
	r.l = append(r.l, cadena.AnuncioPuerta{Dominio: ""}, cadena.AnuncioPuerta{Dominio: "-"})
	puerta := func(suNombre bool, k string) string {
		clave := falsos.Clave()
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			nombre := q.Host
			if !suNombre {
				nombre = "otra.example"
			}
			x, _ := enlace.FirmarHola(clave, k, nombre, q.URL.Query().Get("reto"), "x", time.Now())
			json.NewEncoder(w).Encode(enlace.ConSobre{Sobre: x})
		}))
		t.Cleanup(s.Close)
		r.apunta(s.URL)
		return s.URL
	}
	puerta(false, red.Contratos.Liquidador) // repite el saludo de otra
	puerta(true, "0x00000000000000000000000000000000000000bb")
	buenas := map[string]bool{puerta(true, red.Contratos.Liquidador): true, puerta(true, red.Contratos.Liquidador): true}
	puerta(true, red.Contratos.Liquidador)
	r.l[len(r.l)-1].Clave = [32]byte{7} // una mesa de entrenamiento, apuntada con el identificador de su carrera: aunque salude bien no es una puerta
	mudas := filepath.Join(t.TempDir(), "mudas.json")
	for vez := range 2 {
		s, err := Nuevo(Config{Red: red, Cadena: r, SoloHistoria: true, Mudas: mudas})
		if err != nil {
			t.Fatal(err)
		}
		ini := time.Now()
		l, err := s.PuertasAnunciadas(context.Background()) // busca doce y solo hay dos: hay que mirarlas todas
		if err != nil || len(l) != 2 || !buenas[l[0]] || !buenas[l[1]] || l[0] == l[1] {
			t.Fatal(err, l)
		}
		t.Logf("vez %d: %.1f s", vez+1, time.Since(ini).Seconds())
		if d := time.Since(ini); vez == 1 && (d > time.Second || tocadas.Load() != 1) {
			t.Fatalf("la segunda vez ha tardado %s y ha vuelto a esperar a la callada (%d)", d, tocadas.Load())
		}
	}
	// Sin tiempo para todas, da lo que haya; y sin ninguna viva, nada.
	r.l = r.l[:1500]
	s, _ := Nuevo(Config{Red: red, Cadena: r, SoloHistoria: true})
	c, fin := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer fin()
	if l, err := s.PuertasAnunciadas(c); err != nil || len(l) != 0 {
		t.Fatal(err, l)
	}
}

// En una red de prueba, una máquina alquilada no tiene certificado y su nombre lleva dentro el puerto. En las de verdad, siempre https.
func TestPuertaDePruebaSinCertificado(t *testing.T) {
	for nombre, quiero := range map[string]string{"local": "http://1-2-3-4.sslip.io:8101", "definitivo": "https://p8101.1-2-3-4.sslip.io"} {
		red := perfil.Red{V: 1, Perfil: perfil.Perfiles[nombre]}
		red.Contratos.Liquidador = "0x00000000000000000000000000000000000000aa"
		for i := range 9 {
			red.Puestos = append(red.Puestos, perfil.Puesto{Dir: fmt.Sprintf("0x%040x", i+1)})
		}
		s := &Seguidor{c: Config{Red: red, Cadena: &registroFalso{l: []cadena.AnuncioPuerta{{Quien: common.Address{1}, Dominio: "p8101.1-2-3-4.sslip.io"}}}}, local: nombre == "local"}
		l, err := s.anunciadas(t.Context())
		if err != nil || len(l) != 1 || l[0] != quiero {
			t.Errorf("%s: %v %v, y quería %s", nombre, l, err, quiero)
		}
	}
}
