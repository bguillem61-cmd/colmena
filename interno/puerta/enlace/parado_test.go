package enlace

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Con lo grande no hay plazo: mientras llegue se espera lo que haga falta, y si se para se corta.
func TestSinPararse(t *testing.T) {
	antes, minimo := ratoParado, minimoEnRato
	ratoParado, minimoEnRato = 100*time.Millisecond, 1000
	defer func() { ratoParado, minimoEnRato = antes, minimo }()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := range 12 {
			w.Write(make([]byte, 5000))
			w.(http.Flusher).Flush()
			if r.URL.Path == "/parada" && i == 5 {
				<-r.Context().Done()
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer s.Close()
	for ruta, llega := range map[string]bool{"/seguida": true, "/parada": false} {
		ctx, fin := SinPararse(t.Context())
		var b []byte
		t0 := time.Now()
		_, err := Pedir(ctx, http.DefaultClient, http.MethodGet, s.URL+ruta, nil, &b, 1<<20)
		fin()
		if (err == nil) != llega || llega && len(b) != 60000 || time.Since(t0) < 400*time.Millisecond && llega || time.Since(t0) > 3*time.Second {
			t.Errorf("%s: %d bytes en %v, %v", ruta, len(b), time.Since(t0), err)
		}
	}
}
