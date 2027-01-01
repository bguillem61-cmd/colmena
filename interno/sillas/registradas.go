package sillas

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/cerrojo"
	"colmena/interno/puerta/enlace"
)

// Las puertas del contrato Registro. Si no queda ninguna de red.json, por aquí se entra en la red. Pero apuntar una dirección cuesta céntimos y
// cualquiera puede apuntar miles que no contestan. Por eso no se dan las primeras de la lista, sino las que de verdad saludan: se leen todas (o
// una muestra, si son muchísimas), se prueban muchas a la vez con poca espera y se recuerda cuáles no contestan, también en el disco: durante un
// día solo se vuelve a ellas si no hay otras. Llenar la lista solo hace esperar un poco, y una sola vez, a quien no conoce ninguna otra puerta.

const (
	maxLeidas     = 3000 // con más, una muestra al azar, cada vez otra
	probarALaVez  = 100
	esperaPrimera = 1500 * time.Millisecond // la mayoría saluda en mucho menos
	esperaSegunda = 6 * time.Second         // si no ha contestado ninguna, puede que esta conexión sea lenta
	mudaDura      = 24 * time.Hour          // después se la vuelve a probar como a las demás
	maxMudas      = 20000
)

// dePrueba: en una red de prueba, con máquinas alquiladas que no tienen certificado, «p8101.1-2-3-4.sslip.io» es http://1-2-3-4.sslip.io:8101.
var dePrueba = regexp.MustCompile(`^p([0-9]{2,5})\.([0-9]{1,3}(?:-[0-9]{1,3}){3}\.sslip\.io)$`)

// anunciadas da las direcciones https de las puertas del Registro, si hay cadena. En la red de pruebas de una sola máquina no hay nombres ni
// certificados: «p8101.127-0-0-1.local» es http://127.0.0.1:8101.
func (s *Seguidor) anunciadas(ctx context.Context) ([]string, error) {
	if s.c.Cadena == nil {
		return nil, nil
	}
	l, err := puertasDe(ctx, s.c.Cadena, maxLeidas)
	if err != nil && len(l) == 0 {
		return nil, err
	}
	var r []string
	for _, x := range l {
		// La clave de una puerta es la dirección con la que firma. En la misma lista se apuntan las mesas de entrenamiento, con el identificador de su
		// carrera (mejora/enjambre/encontrar.py): a esas no se les pregunta.
		if [12]byte(x.Clave[:12]) != [12]byte{} {
			continue
		}
		if u, err := PorDonde(x.Dominio, s.local); err == nil && x.Dominio != "" {
			r = append(r, u)
		}
	}
	slices.Sort(r)
	return slices.Compact(r), nil
}

// PorDonde es la dirección por la que se entra en una puerta apuntada con ese nombre.
func PorDonde(dominio string, local bool) (string, error) {
	u := "https://" + dominio
	if p, es := strings.CutSuffix(dominio, ".127-0-0-1.local"); es && local {
		u = "http://127.0.0.1:" + strings.TrimPrefix(p, "p")
	} else if m := dePrueba.FindStringSubmatch(dominio); m != nil && local {
		u = "http://" + m[2] + ":" + m[1]
	}
	return enlace.LimpiarPuerta(u, local)
}

// PuertasAnunciadas busca, entre las del Registro, unas cuantas que saluden con su firma y su nombre, a ser posible de servidores distintos
// (Config.Bastan). Que una esté ahí no la hace de fiar. Si se acaba el tiempo da las que haya encontrado; la próxima vez sigue por las que falten.
func (s *Seguidor) PuertasAnunciadas(ctx context.Context) ([]string, error) {
	todas, err := s.anunciadas(ctx)
	if err != nil {
		return nil, err
	}
	bastan := s.c.Bastan
	if bastan == 0 {
		bastan = 12
	}
	s.busca.Lock()
	defer s.busca.Unlock()
	mudas := s.leerMudas()
	ahora := s.ahora()
	callada := func(u string) bool { return ahora.Sub(time.Unix(mudas[u], 0)).Abs() < mudaDura }
	var orden, calladas []string
	for _, u := range enlace.Variadas(todas, nil) {
		if callada(u) {
			calladas = append(calladas, u)
		} else {
			orden = append(orden, u)
		}
	}
	r := s.probar(ctx, orden, bastan, esperaPrimera, mudas)
	if len(r) == 0 && ctx.Err() == nil { // no hay otra: también las que callaron, y con más paciencia
		r = s.probar(ctx, append(calladas, orden...), bastan, esperaSegunda, mudas)
	}
	if !errors.Is(ctx.Err(), context.Canceled) { // el programa se cierra: no se sabe nada de las que quedaban a medias
		s.guardarMudas(mudas, todas)
	}
	return r, nil
}

// probar saluda a muchas a la vez, por orden, hasta tener bastantes. Apunta en mudas las que no contestan.
func (s *Seguidor) probar(ctx context.Context, us []string, bastan int, espera time.Duration, mudas map[string]int64) (r []string) {
	ctx, fin := context.WithCancel(ctx)
	defer fin()
	cola := make(chan string)
	var g sync.WaitGroup
	var mu sync.Mutex
	servidores := map[string]int{}
	for range min(probarALaVez, len(us)) {
		g.Go(func() {
			for u := range cola {
				c, soltar := context.WithTimeout(ctx, espera)
				x, err := enlace.Hola(c, s.http, u, s.red, s.ahora)
				soltar()
				mu.Lock()
				switch {
				case err == nil && x.SuNombre:
					delete(mudas, u)
					if servidores[x.Servidor]++; servidores[x.Servidor] <= 2 {
						r = append(r, u)
					}
					if len(servidores) >= bastan {
						fin()
					}
				case ctx.Err() == nil:
					mudas[u] = s.ahora().Unix()
				}
				mu.Unlock()
			}
		})
	}
	for _, u := range us {
		select {
		case cola <- u:
			continue
		case <-ctx.Done():
		}
		break
	}
	close(cola)
	g.Wait()
	return enlace.Variadas(r, nil)
}

type mudasGuardadas struct {
	Red   string           `json:"red"`
	Mudas map[string]int64 `json:"mudas"` // cuándo no contestó, en segundos unix
}

func (s *Seguidor) leerMudas() map[string]int64 {
	if s.c.Mudas == "" {
		if s.mudas == nil {
			s.mudas = map[string]int64{}
		}
		return s.mudas
	}
	var x mudasGuardadas
	if b, err := os.ReadFile(s.c.Mudas); err == nil && json.Unmarshal(b, &x) == nil && x.Red == s.red && x.Mudas != nil {
		return x.Mudas
	}
	return map[string]int64{}
}

// guardarMudas conserva solo las que siguen apuntadas y no hace mucho que callaron.
func (s *Seguidor) guardarMudas(m map[string]int64, todas []string) {
	ahora := s.ahora()
	estan := map[string]bool{}
	for _, u := range todas {
		estan[u] = true
	}
	maps.DeleteFunc(m, func(u string, t int64) bool {
		return ahora.Sub(time.Unix(t, 0)).Abs() > mudaDura || !estan[u] && len(m) > maxMudas
	})
	if s.c.Mudas == "" {
		return
	}
	b, err := json.Marshal(mudasGuardadas{s.red, m})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.c.Mudas), 0o700)
	}
	if err == nil {
		var soltar func()
		if soltar, err = cerrojo.Esperar(s.c.Mudas+".cerrojo", time.Second); err == nil {
			defer soltar()
			err = errors.Join(os.WriteFile(s.c.Mudas+".nueva", b, 0o600), os.Rename(s.c.Mudas+".nueva", s.c.Mudas))
		}
	}
	if err != nil {
		s.reg.Debug("no puedo recordar qué puertas no contestan", "error", err)
	}
}
