package puerta

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"colmena/interno/certificado"

	"github.com/caddyserver/certmagic"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// ConfigTLS dice para qué nombres y dirección se piden certificados.
type ConfigTLS struct {
	Dir      string   // carpeta donde se guardan; es la misma del servidor en espera, para no pedirlos dos veces
	Nombres  []string // certificado normal, de 90 días
	IP       string   // certificado de unos 6 días para la dirección; vacío = no se pide
	HTTPS    string   // ":443"
	HTTP     string   // ":80"
	Registro *slog.Logger
	// Avisa recibe lo que le pasa al certificado de un nombre mientras falte, y vacío cuando ya lo hay; nil = solo al registro.
	Avisa func(nombre, texto string)
}

// Entrada es el puerto cifrado de un servidor, que sabe qué certificados tiene ya.
type Entrada struct {
	net.Listener
	vale func(nombre string) bool
}

// TieneCertificado dice si ya hay uno que valga para ese nombre. Para darlo, la autoridad ha tenido que entrar aquí por él desde internet.
func (e *Entrada) TieneCertificado(nombre string) bool { return e.vale(nombre) }

// EscucharTLS abre los puertos y se ocupa de los certificados. Son dos independientes: si falla el de la
// dirección, los nombres siguen funcionando, y al revés. Los que falten se piden por detrás, con reintentos.
func EscucharTLS(ctx context.Context, c ConfigTLS) (*Entrada, error) {
	tc, reto, parar, vale, err := certificados(ctx, c)
	if err != nil {
		return nil, err
	}
	l80, err := net.Listen("tcp", c.HTTP)
	if err != nil {
		parar()
		return nil, NoSeAbre(c.HTTP, err)
	}
	l, err := net.Listen("tcp", c.HTTPS)
	if err != nil {
		l80.Close()
		parar()
		return nil, NoSeAbre(c.HTTPS, err)
	}
	s := &http.Server{Handler: reto(http.HandlerFunc(aHTTPS)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8 << 10}
	go s.Serve(l80)
	go func() { <-ctx.Done(); s.Close(); parar() }()
	return &Entrada{tls.NewListener(l, tc), vale}, nil
}

// PuertoOcupado dice que ese puerto ya lo usa otro programa.
type PuertoOcupado string

func (p PuertoOcupado) Error() string {
	s := "el puerto " + string(p) + " ya lo usa otro programa de este ordenador. Ciérralo y vuelve a probar."
	if runtime.GOOS == "linux" {
		s += " Para ver cuál es: sudo ss -ltnp 'sport = :" + string(p) + "'"
	}
	return s
}

// enUsoWindows es lo que dice Windows (WSAEADDRINUSE). Allí syscall.EADDRINUSE es otro número, y no coincidía nunca.
const enUsoWindows = syscall.Errno(10048)

// NoSeAbre dice por qué no se ha podido escuchar en dir y qué se puede hacer: el sistema lo cuenta en inglés y no dice ninguna de las dos cosas.
func NoSeAbre(dir string, err error) error {
	_, puerto, e := net.SplitHostPort(dir)
	switch {
	case e == nil && errors.Is(err, os.ErrPermission):
		return fmt.Errorf("el sistema no deja abrir el puerto %s sin permiso de administrador: escribe la misma orden con sudo delante", puerto)
	case e == nil && (errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, enUsoWindows)):
		return PuertoOcupado(puerto)
	}
	return fmt.Errorf("no puedo escuchar en %s: %w", dir, err)
}

// aHTTPS manda a la dirección segura. Solo se repite el nombre si es un nombre normal.
func aHTTPS(w http.ResponseWriter, r *http.Request) {
	h := r.Host
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	if h == "" || strings.ContainsAny(h, "/\\@?#%\"' <>") || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Usa https.", http.StatusBadRequest)
		return
	}
	w.Header().Set("Connection", "close")
	http.Redirect(w, r, "https://"+h+r.URL.RequestURI(), http.StatusMovedPermanently)
}

func certificados(ctx context.Context, c ConfigTLS) (*tls.Config, func(http.Handler) http.Handler, func(), func(nombre string) bool, error) {
	var nombres []string
	for _, n := range c.Nombres {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			nombres = append(nombres, n)
		}
	}
	if c.IP != "" {
		if a, err := netip.ParseAddr(c.IP); err != nil || a.IsPrivate() || a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() {
			return nil, nil, nil, nil, errors.New("para una dirección interna no se puede pedir un certificado")
		}
	}
	if len(nombres) == 0 && c.IP == "" {
		return nil, nil, nil, nil, errors.New("hace falta al menos un nombre o una dirección pública para el certificado")
	}
	reg := zap.New(aSlog(c.Registro))
	sitio := &certmagic.FileStorage{Path: c.Dir}
	var normal, corto *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{Logger: reg, GetConfigForCert: func(x certmagic.Certificate) (*certmagic.Config, error) {
		for _, n := range x.Names {
			if n == c.IP && corto != nil {
				return corto, nil
			}
		}
		return normal, nil
	}})
	nueva := func(perfil string, renovar float64) (*certmagic.Config, *certmagic.ACMEIssuer) {
		k := certmagic.New(cache, certmagic.Config{Storage: sitio, Logger: reg, RenewalWindowRatio: renovar, DefaultServerName: primeroNoVacio(c.IP, nombres)})
		a := certmagic.NewACMEIssuer(k, certmagic.ACMEIssuer{CA: certmagic.LetsEncryptProductionCA, Agreed: true, Profile: perfil, Logger: reg})
		k.Issuers = []certmagic.Issuer{a}
		return k, a
	}
	var acmes []*certmagic.ACMEIssuer
	var a *certmagic.ACMEIssuer
	normal, a = nueva("", 0)
	acmes = append(acmes, a)
	if c.IP != "" {
		// Dura unos 6 días: se renueva a la mitad para tener margen si la autoridad falla unos días.
		corto, a = nueva("shortlived", 0.5)
		acmes = append(acmes, a)
	}
	if len(nombres) > 0 {
		if err := normal.ManageAsync(ctx, nombres); err != nil {
			cache.Stop()
			return nil, nil, nil, nil, fmt.Errorf("certificados: %w", err)
		}
	}
	if c.IP != "" {
		if err := corto.ManageAsync(ctx, []string{c.IP}); err != nil && c.Registro != nil {
			c.Registro.Warn("no se puede pedir el certificado de la dirección; siguen los nombres", "error", err)
		}
	}
	vigila := func(k *certmagic.Config, n string) {
		certificado.Vigilar(ctx, cache, k, n, func(texto string) {
			if c.Avisa != nil {
				c.Avisa(n, texto)
			} else if c.Registro != nil && texto != "" {
				c.Registro.Warn(texto)
			}
		})
	}
	todos := slices.Clone(nombres)
	for _, n := range nombres {
		go vigila(normal, n)
	}
	if c.IP != "" {
		todos = append(todos, c.IP)
		go vigila(corto, c.IP)
	}
	tc := normal.TLSConfig()
	tc.NextProtos = append([]string{"h2", "http/1.1"}, tc.NextProtos...)
	tc.MinVersion = tls.VersionTLS12
	vale := func(n string) bool { return certificado.Vale(cache, n) }
	reto := func(h http.Handler) http.Handler {
		h = certificado.AlPrincipio(func() bool { return slices.ContainsFunc(todos, vale) }, h)
		for _, a := range acmes {
			h = a.HTTPChallengeHandler(h)
		}
		return h
	}
	return tc, reto, cache.Stop, vale, nil
}

func primeroNoVacio(ip string, nombres []string) string {
	if ip != "" {
		return ip
	}
	return nombres[0]
}

// aSlog pasa los avisos de la biblioteca de certificados a nuestro registro, sin direcciones de visitantes.
func aSlog(r *slog.Logger) zapcore.Core {
	if r == nil {
		return zapcore.NewNopCore()
	}
	e := zap.NewProductionEncoderConfig()
	e.TimeKey, e.LevelKey, e.CallerKey, e.StacktraceKey = "", "", "", ""
	return zapcore.NewCore(zapcore.NewConsoleEncoder(e), zapcore.AddSync(escritorRegistro{r}), zapcore.WarnLevel)
}

type escritorRegistro struct{ r *slog.Logger }

var _ io.Writer = escritorRegistro{}

func (e escritorRegistro) Write(b []byte) (int, error) {
	e.r.Warn("certificados: " + strings.TrimSpace(esDireccion.ReplaceAllString(string(b), "(dirección)")))
	return len(b), nil
}
