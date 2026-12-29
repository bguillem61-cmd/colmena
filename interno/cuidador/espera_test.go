package cuidador

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/claves"
)

// También un servidor que todavía no está en ninguna red enseña por qué orden va, y nada más de su carpeta.
func TestEnEsperaEnsenaPorQueOrdenVa(t *testing.T) {
	d := t.TempDir()
	k, err := claves.AbrirOCrear(d, []int{0, 3, 6})
	if err != nil {
		t.Fatal(err)
	}
	h := RutasEspera("a", "codigo", d, k, nil)
	pedir := func(ruta string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ruta, nil))
		return w.Code, w.Body.String()
	}
	if n, _ := pedir("/orden.json"); n != http.StatusNotFound {
		t.Fatal("sin órdenes todavía no hay nada que enseñar:", n)
	}
	if err := os.WriteFile(filepath.Join(d, FicheroOrden), []byte(`{"num":4,"mala":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, s := pedir("/orden.json"); n != http.StatusOK || s != `{"num":4,"mala":0}` {
		t.Fatal(n, s)
	}
	for _, x := range []string{"/claves.json", "/copia-llaves.json"} {
		if n, _ := pedir(x); n != http.StatusNotFound {
			t.Fatal("las claves no se enseñan:", x, n)
		}
	}
}

// La copia de las llaves solo sale para quien conoce el código de la máquina, y sellada: ni la baja cualquiera ni se puede
// cambiar por el camino.
func TestLaCopiaSoloParaQuienCreoLaMaquina(t *testing.T) {
	h := RutaCopia("codigo", []byte(`{"v":1}`))
	pedir := func(codigo string, ms int64) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		u := fmt.Sprintf("/copia-llaves.json?ms=%d&sello=%s", ms, sello(codigo, fmt.Appendf(nil, "pide la copia|%d", ms)))
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, u, nil))
		return w
	}
	ahora := time.Now().UnixMilli()
	w := pedir("codigo", ahora)
	if w.Code != http.StatusOK || w.Body.String() != `{"v":1}` || w.Header().Get("X-Sello") != sello("codigo", []byte(`da la copia|{"v":1}`)) {
		t.Fatal(w.Code, w.Body, w.Header())
	}
	for que, w := range map[string]*httptest.ResponseRecorder{"otro código": pedir("otro", ahora), "una petición vieja": pedir("codigo", ahora-3*60000), "del futuro": pedir("codigo", ahora+3*60000)} {
		if w.Code != http.StatusForbidden || strings.Contains(w.Body.String(), "{") {
			t.Errorf("%s: %d %s", que, w.Code, w.Body)
		}
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/copia-llaves.json", nil))
	if w.Code != http.StatusForbidden {
		t.Error("sin sello:", w.Code)
	}
}
