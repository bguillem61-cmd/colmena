// Package certificado vigila que un servidor tenga el suyo. Lo usan la puerta (interno/puerta) y el servidor que todavía no está en ninguna red (interno/cuidador).
package certificado

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/caddyserver/certmagic"
)

// Cuánto se espera antes de mirar si falta, y cuánto como mucho entre una petición y la siguiente. La autoridad deja fallar cinco veces por hora con un mismo nombre. Variables para probarlo.
var Primera, Ultima = 2 * time.Minute, time.Hour

// Vigilar mira cada rato si hay certificado para un nombre y, si falta, lo vuelve a pedir. La biblioteca (certmagic) repite sola lo que falla en la autoridad, pero no lo que falla aquí: si al encender falla el disco
// un momento, lo apunta y no vuelve a probar, y ese servidor se queda sin https hasta que alguien lo reinicie. dice recibe lo que hay que contar mientras falte, y vacío cuando ya lo hay.
func Vigilar(ctx context.Context, tiene *certmagic.Cache, k *certmagic.Config, nombre string, dice func(texto string)) {
	espera := Primera
	for luego := time.Now().Add(espera); dormir(ctx, time.Until(luego)); {
		if !Vale(tiene, nombre) {
			espera = min(2*espera, Ultima)
			luego = time.Now().Add(espera)
			dice(fmt.Sprintf("todavía no tengo certificado para %s, y sin él no se puede entrar por ahí. Lo pido otra vez ahora y, si no llega, a las %s (UTC). Si no llega nunca, mira que el puerto 80 esté abierto para todo el mundo",
				nombre, luego.UTC().Format("15:04")))
			c, fin := context.WithDeadline(ctx, luego) // si la biblioteca ya lo está pidiendo, espera detrás de ella, sin pedir dos veces
			if k.ObtainCertAsync(c, nombre) == nil {
				k.CacheManagedCertificate(c, nombre)
			}
			fin()
		}
		if Vale(tiene, nombre) { // las renovaciones las repite ella cada diez minutos
			dice("")
			luego = time.Now().Add(Ultima)
		}
	}
}

// Vale dice si hay certificado para ese nombre y no ha caducado.
func Vale(tiene *certmagic.Cache, nombre string) bool {
	return slices.ContainsFunc(tiene.AllMatchingCertificates(nombre), func(c certmagic.Certificate) bool { return !c.Expired() })
}

// AlPrincipio contesta por http mientras no haya ningún certificado: mandar a https a quien acaba de montar el servidor solo le enseñaría un error del navegador.
func AlPrincipio(hay func() bool, luego http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hay() {
			luego.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("Este servidor está encendido, pero todavía no tiene su certificado, y sin él no se puede entrar.\nLo pide él solo. Al encenderlo tarda un minuto o dos; si no se lo dan, lo vuelve a pedir, como mucho una hora después.\n"))
	})
}

func dormir(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
