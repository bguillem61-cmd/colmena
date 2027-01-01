package cuidador

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"colmena/interno/certificado"
	"colmena/interno/claves"

	"github.com/caddyserver/certmagic"
)

// Certificados prepara Let's Encrypt para los nombres dados. Los datos quedan en disco para no pedir
// certificados de más. Devuelve el escuchador TLS ya listo y sirve en el 80 la comprobación y la redirección.
func Certificados(ctx context.Context, dir string, nombres []string) (net.Listener, error) {
	if len(nombres) == 0 {
		return nil, errors.New("hace falta al menos un nombre para el certificado")
	}
	certmagic.DefaultACME.Agreed = true
	certmagic.DefaultACME.Email = ""
	certmagic.Default.Storage = &certmagic.FileStorage{Path: dir}
	var cm *certmagic.Config
	tiene := certmagic.NewCache(certmagic.CacheOptions{GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) { return cm, nil }})
	cm = certmagic.New(tiene, certmagic.Default)
	acme := certmagic.NewACMEIssuer(cm, certmagic.DefaultACME)
	cm.Issuers = []certmagic.Issuer{acme}
	red := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
	})
	hay := func() bool {
		return slices.ContainsFunc(nombres, func(n string) bool { return certificado.Vale(tiene, n) })
	}
	s80 := &http.Server{Addr: ":80", Handler: acme.HTTPChallengeHandler(certificado.AlPrincipio(hay, red)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	go func() {
		if err := s80.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("puerto 80: %v", err)
		}
	}()
	go func() { <-ctx.Done(); s80.Close(); tiene.Stop() }()
	if err := cm.ManageAsync(ctx, nombres); err != nil {
		return nil, err
	}
	for _, n := range nombres {
		go certificado.Vigilar(ctx, tiene, cm, n, func(texto string) {
			if texto != "" {
				log.Print(texto)
			}
		})
	}
	tc := cm.TLSConfig()
	tc.NextProtos = append([]string{"h2", "http/1.1"}, tc.NextProtos...)
	return tlsEscucha(":443", tc)
}

// Alta es lo que enseña un servidor recién encendido mientras no hay contratos: sus direcciones
// públicas, autenticadas con el código de un solo uso con el que se creó la máquina.
type Alta struct {
	Publicas claves.Publicas `json:"publicas"`
	Ms       int64           `json:"ms"`
	Sello    string          `json:"sello"` // HMAC-SHA256(código, json de publicas + ms)
}

func SelloAlta(codigo string, p claves.Publicas, ms int64) string {
	b, _ := json.Marshal(struct {
		P  claves.Publicas `json:"p"`
		Ms int64           `json:"ms"`
	}{p, ms})
	return sello(codigo, b)
}

func sello(codigo string, b []byte) string {
	m := hmac.New(sha256.New, []byte(codigo))
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}

// RutaAlta enseña las direcciones de este servidor, también cuando ya está en una red: una máquina hecha de nuevo entra en ella
// nada más nacer y hay que poder reconocerla.
func RutaAlta(id, codigo string, k *claves.Claves) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		p, ms := k.Publicas(id), time.Now().UnixMilli()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(Alta{p, ms, SelloAlta(codigo, p, ms)})
	}
}

// FicheroCopia es donde un servidor da la copia cerrada de las llaves de sus puestos (interno/copia).
const FicheroCopia = "copia-llaves.json"

// RutaCopia la da solo a quien conoce el código con el que se creó la máquina. Está cerrada, pero si la pudiera bajar cualquiera
// bastaría con robar las 12 palabras. El código no viaja: la petición trae la hora sellada con él y la respuesta sale sellada.
func RutaCopia(codigo string, copia []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hora := r.URL.Query().Get("ms")
		ms, err := strconv.ParseInt(hora, 10, 64)
		if err != nil || time.Since(time.UnixMilli(ms)).Abs() > 2*time.Minute ||
			!hmac.Equal([]byte(r.URL.Query().Get("sello")), []byte(sello(codigo, []byte("pide la copia|"+hora)))) {
			http.Error(w, "La copia de las llaves solo se da a quien creó este servidor.", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Sello", sello(codigo, append([]byte("da la copia|"), copia...)))
		w.Write(copia)
	}
}

// RutasEspera sirve la salud, el alta, la copia de las llaves (nil = no hay) y por qué orden va este servidor.
func RutasEspera(id, codigo, datos string, k *claves.Claves, copia []byte) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/salud", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /"+FicheroOrden, func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(datos, FicheroOrden))
	})
	mux.HandleFunc("GET /v1/alta", RutaAlta(id, codigo, k))
	if copia != nil {
		mux.HandleFunc("GET /"+FicheroCopia, RutaCopia(codigo, copia))
	}
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("Servidor encendido. Todavía no forma parte de ninguna red.\n"))
	})
	return mux
}
