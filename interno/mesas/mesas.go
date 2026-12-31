// Paquete mesas: dónde hay una mesa de una carrera abierta. Lo dice la propia mesa en un anuncio firmado, sin pedir permiso a nadie, y las
// puertas se lo copian unas a otras, igual que hacen con quien contesta a personas (interno/contestadores), pero más sencillo:
//
//   - El anuncio lo firma la cuenta de la mesa. Vale 40 minutos, se renueva cada diez y el más nuevo de la misma carrera sustituye al anterior: una cuenta puede llevar varias, cada una de una IA.
//   - Lleva el identificador de su carrera, que es el resumen de sus ajustes: quien entra comprueba que la mesa enseña justo esa.
//   - Que una mesa esté en la lista no la hace de fiar. Nadie decide por ella: solo ahorra buscarla en el contrato Registro.
package mesas

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

const (
	Tipo    = "mesa" // del sobre
	Vale    = 40 * time.Minute
	Renovar = 10 * time.Minute

	maxAnuncio    = 700 // letras del cuerpo: con la dirección más larga que se admite sobran
	maxURL        = 200
	adelanto      = 2 * time.Minute
	maxTodas      = 400
	porRed        = 4   // cuentas distintas anunciadas desde una misma red
	porCuenta     = 4   // carreras de una misma cuenta: la de la red y las de unas cuantas aspirantes
	porPuerta     = 100 // copiadas de un mismo servidor
	maxRespuesta  = 1 << 20
	copiasALaVez  = 6
	malasPorCopia = 8
)

// cuerpo de un anuncio. El orden de los campos es el acordado: se firma tal cual.
type cuerpo struct {
	V       int    `json:"v"`
	Red     string `json:"red"` // dirección del Liquidador, en minúsculas
	Carrera string `json:"carrera"`
	URL     string `json:"url"`
	Ms      int64  `json:"ms"`
}

// Anuncio ya comprobado.
type Anuncio struct {
	Cuenta  string
	Carrera string
	URL     string
	Ms      int64
	Sobre   tipos.Sobre
}

// Error de un anuncio que no vale, con el código HTTP con el que se contesta.
type Error struct {
	Codigo, Texto string
	Estado        int
}

func (e *Error) Error() string { return e.Texto }

func no(estado int, codigo, f string, a ...any) error {
	return &Error{Codigo: codigo, Texto: fmt.Sprintf(f, a...), Estado: estado}
}

func (a Anuncio) vigente(ahora time.Time) bool { return ahora.Sub(time.UnixMilli(a.Ms)) < Vale }

var reCarrera = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Direccion dice si una dirección puede ser la de una mesa: http o https, con un nombre o un número de internet y sin nada más. No pregunta a nadie.
func Direccion(s string, local bool) bool {
	u, err := url.Parse(s)
	if err != nil || len(s) > maxURL || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.String() != s {
		return false
	}
	h := u.Hostname()
	if ip, err := netip.ParseAddr(h); err == nil {
		return local || !enlace.EsInterna(ip)
	}
	return local && h == "localhost" || strings.Contains(h, ".") && !strings.HasSuffix(h, ".local") && !strings.HasSuffix(h, ".internal") && !strings.HasSuffix(h, ".lan")
}

// Revisar comprueba un anuncio. Lo hacen igual las puertas y quien busca una mesa.
func Revisar(red perfil.Red, s tipos.Sobre, ahora time.Time) (Anuncio, error) {
	if len(s.C) > maxAnuncio {
		return Anuncio{}, no(http.StatusRequestEntityTooLarge, "tamano", "Ese anuncio es demasiado grande.")
	}
	var c cuerpo
	a, err := sobre.AbrirEn(s, Tipo, &c)
	if err != nil {
		return Anuncio{}, no(http.StatusBadRequest, "mensaje", "El anuncio no se entiende o no está bien firmado.")
	}
	b, err := json.Marshal(c)
	switch {
	case err != nil || string(b) != string(a.Cuerpo) || c.V != 1 || !reCarrera.MatchString(c.Carrera):
		return Anuncio{}, no(http.StatusBadRequest, "forma", "El anuncio no está escrito en la forma acordada.")
	case c.Red != strings.ToLower(red.Contratos.Liquidador):
		return Anuncio{}, no(http.StatusConflict, "otra_red", "Ese anuncio es de otra red.")
	case time.UnixMilli(c.Ms).After(ahora.Add(adelanto)):
		return Anuncio{}, no(http.StatusConflict, "hora", "Ese anuncio lleva una hora que todavía no ha llegado.")
	case ahora.Sub(time.UnixMilli(c.Ms)) >= Vale:
		return Anuncio{}, no(http.StatusConflict, "caducado", "Ese anuncio ha caducado: valen 40 minutos.")
	case !Direccion(c.URL, red.Perfil.Nombre == "local"):
		return Anuncio{}, no(http.StatusUnprocessableEntity, "direccion", "A esa dirección no se puede llegar desde internet.")
	}
	return Anuncio{Cuenta: sobre.Dir(a.Quien), Carrera: c.Carrera, URL: c.URL, Ms: c.Ms, Sobre: s}, nil
}

// Firmar escribe el anuncio de una mesa. firma pone la firma de su cuenta a un texto (sobre.FirmarTexto): así la clave puede estar en otro sitio.
func Firmar(red perfil.Red, carrera, dir string, ahora time.Time, firma func(string) (string, error)) (tipos.Sobre, error) {
	b, err := json.Marshal(cuerpo{1, strings.ToLower(red.Contratos.Liquidador), carrera, dir, ahora.UnixMilli()})
	if err != nil {
		return tipos.Sobre{}, err
	}
	f, err := firma(tipos.VersionProtocolo + Tipo + "\n" + sobre.ID(b))
	if err != nil {
		return tipos.Sobre{}, err
	}
	s := tipos.Sobre{T: Tipo, C: sobre.B64.EncodeToString(b), F: f}
	_, err = Revisar(red, s, ahora)
	return s, err
}

// Respuesta de GET /v1/mesas. Con los sobres basta: Direcciones es lo mismo ya abierto, para quien solo quiere entrar.
type Respuesta struct {
	Sobres      []tipos.Sobre `json:"sobres"`
	Direcciones []string      `json:"mesas"`
}

type ficha struct {
	a      Anuncio
	origen string
}

// Lista son las mesas que conoce una puerta. Solo está en memoria: si se apaga, las mesas y las demás puertas se las vuelven a dar.
type Lista struct {
	Red     perfil.Red
	HTTP    *http.Client
	Puertas func() []string // de cuáles se copian
	Ahora   func() time.Time

	mu sync.Mutex
	m  map[string]ficha // por cuenta y carrera
}

func (a Anuncio) clave() string { return a.Cuenta + " " + a.Carrera }

// Poner apunta un anuncio que llega desde origen. Dice si ha cambiado algo.
func (l *Lista) Poner(s tipos.Sobre, origen string) (bool, error) {
	ahora := l.Ahora()
	a, err := Revisar(l.Red, s, ahora)
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]ficha{}
	}
	v, ya := l.m[a.clave()]
	if ya && v.a.Ms >= a.Ms {
		if v.a.Sobre == s {
			return false, nil
		}
		return false, no(http.StatusConflict, "viejo", "Ya hay un anuncio más nuevo de esa mesa.")
	}
	if ya && esCopia(origen) {
		origen = v.origen // quien ya estaba no cambia de sitio porque lo repita otra puerta
	}
	if !ya || v.origen != origen {
		for c, f := range l.m {
			if !f.a.vigente(ahora) {
				delete(l.m, c)
			}
		}
		de, tope := map[string]bool{}, porRed
		if esCopia(origen) {
			tope = porPuerta
		}
		if l.Red.Perfil.Nombre == "local" {
			tope = maxTodas
		}
		suyas, vieja := 0, ""
		for c, f := range l.m {
			if f.a.Cuenta == a.Cuenta {
				if suyas++; vieja == "" || f.a.Ms < l.m[vieja].a.Ms {
					vieja = c
				}
			} else if f.origen == origen {
				de[f.a.Cuenta] = true
			}
		}
		if !ya && suyas >= porCuenta {
			delete(l.m, vieja)
		}
		switch {
		case len(de) >= tope:
			return false, no(http.StatusTooManyRequests, "por_red", "Desde ahí ya hay apuntadas todas las mesas que se admiten.")
		case len(l.m) >= maxTodas && !ya && !l.hacerSitio(origen):
			return false, no(http.StatusTooManyRequests, "lista_llena", "Esta puerta ya tiene todas las mesas que le caben. Prueba en otra o más tarde.")
		}
	}
	l.m[a.clave()] = ficha{a, origen}
	return true, nil
}

const dePuerta = "puerta "

func esCopia(origen string) bool { return strings.HasPrefix(origen, dePuerta) }

// hacerSitio quita una mesa del sitio del que más han venido, si son más que las del que llega: llenar la lista desde un sitio no deja fuera a los demás.
func (l *Lista) hacerSitio(origen string) bool {
	n := map[string]int{}
	for _, f := range l.m {
		n[f.origen]++
	}
	peor, cual := "", 0
	for o, x := range n {
		if x > cual {
			peor, cual = o, x
		}
	}
	if cual <= n[origen]+1 {
		return false
	}
	for c, f := range l.m {
		if f.origen == peor {
			delete(l.m, c)
			return true
		}
	}
	return false
}

// Ver da las vigentes, cada vez en otro orden: ninguna puede ponerse la primera.
func (l *Lista) Ver() Respuesta {
	ahora, r := l.Ahora(), Respuesta{Sobres: []tipos.Sobre{}, Direcciones: []string{}}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.m {
		if f.a.vigente(ahora) {
			r.Sobres = append(r.Sobres, f.a.Sobre)
			r.Direcciones = append(r.Direcciones, f.a.URL)
		}
	}
	rand.Shuffle(len(r.Sobres), func(i, j int) {
		r.Sobres[i], r.Sobres[j] = r.Sobres[j], r.Sobres[i]
		r.Direcciones[i], r.Direcciones[j] = r.Direcciones[j], r.Direcciones[i]
	})
	return r
}

// Correr copia de otras puertas hasta que se cancele ctx.
func (l *Lista) Correr(ctx context.Context) {
	cada := time.Minute
	if l.Red.Perfil.Nombre == "local" {
		cada = 2 * time.Second
	}
	for ctx.Err() == nil {
		l.Copiar(ctx)
		t := time.NewTimer(cada*3/4 + rand.N(cada/2))
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// Copiar pide sus mesas a unas cuantas puertas al azar. Cada anuncio se comprueba como si llegara de fuera.
func (l *Lista) Copiar(ctx context.Context) {
	if l.Puertas == nil {
		return
	}
	us := slices.Clone(l.Puertas())
	rand.Shuffle(len(us), func(i, j int) { us[i], us[j] = us[j], us[i] })
	var g sync.WaitGroup
	for _, u := range us[:min(len(us), copiasALaVez)] {
		g.Go(func() {
			c, fin := context.WithTimeout(ctx, 10*time.Second)
			defer fin()
			var r Respuesta
			con, dir := enlace.VerDireccion(c, u)
			if _, err := enlace.Pedir(con, l.HTTP, http.MethodGet, strings.TrimRight(u, "/")+"/v1/mesas", nil, &r, maxRespuesta); err != nil {
				return
			}
			origen, malas := dePuerta+enlace.Servidor(u, dir()), 0
			for _, s := range r.Sobres[:min(len(r.Sobres), maxTodas)] {
				_, err := l.Poner(s, origen)
				var e *Error
				if errors.As(err, &e) && e.Estado != http.StatusTooManyRequests && e.Codigo != "viejo" && e.Codigo != "caducado" {
					if malas++; malas >= malasPorCopia {
						return // enseña anuncios que no valen
					}
				}
			}
		})
	}
	g.Wait()
}

// Anunciar entrega un anuncio a unas cuantas puertas. Dice en cuántas ha entrado y, si no ha entrado en ninguna, por qué.
func Anunciar(ctx context.Context, h *http.Client, puertas []string, s tipos.Sobre) (n int, err error) {
	var mu sync.Mutex
	var g sync.WaitGroup
	for _, u := range puertas[:min(len(puertas), 8)] {
		g.Go(func() {
			c, fin := context.WithTimeout(ctx, 10*time.Second)
			defer fin()
			_, e := enlace.Pedir(c, h, http.MethodPost, strings.TrimRight(u, "/")+"/v1/mesas", enlace.ConSobre{Sobre: s}, nil, 64<<10)
			mu.Lock()
			defer mu.Unlock()
			if e == nil {
				n++
			} else {
				err = e
			}
		})
	}
	g.Wait()
	if n > 0 {
		err = nil
	}
	return n, err
}
