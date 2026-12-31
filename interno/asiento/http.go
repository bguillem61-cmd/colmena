package asiento

import (
	"compress/gzip"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
)

const (
	maxNormal    = 64 << 10
	maxPropuesta = 96 << 20 // la lista de un millón de finales
)

// Rutas del puesto sin prefijo. El servidor las pone bajo /a1 … /a9.
func (a *Asiento) Rutas() http.Handler {
	m := http.NewServeMux()
	grandes := enlace.NuevasGrandes()
	m.HandleFunc("POST /v1/objetos", a.postObjetos)
	m.HandleFunc("GET /v1/objetos/{id}", a.getObjeto)
	m.HandleFunc("POST /v1/finales", a.postFinales)
	m.HandleFunc("GET /v1/finales", a.getFinales)
	m.HandleFunc("GET /v1/finales/{id}", a.getFinal)
	m.HandleFunc("GET /v1/acuses", a.getAcuses)
	m.HandleFunc("GET /v1/repasos/{turno}/{nodo}", a.getRepasos)
	m.HandleFunc("GET /v1/altas", a.getAltas)
	m.HandleFunc("GET /v1/sillas", a.getSillas)
	m.HandleFunc("POST /v1/sillas", a.postSillas)
	m.HandleFunc("POST /v1/propuestas", a.postPropuestas)
	m.HandleFunc("POST /v1/vetos", a.postVetos)
	m.HandleFunc("GET /v1/epocas", a.getEpocas)
	m.HandleFunc("GET /v1/epocas/{e}/resumen", a.getResumen)
	m.HandleFunc("GET /v1/epocas/{e}/cola", a.getCola)
	m.HandleFunc("POST /v1/epocas/{e}/cola", a.postCola)
	m.HandleFunc("GET /v1/colas", a.getColas)
	m.HandleFunc("GET /v1/arbitrajes/{e}/{nodo}", grandes.Pasa(a.getArbitrajes, func(w http.ResponseWriter, r *http.Request) {
		a.negar(w, r, no(http.StatusServiceUnavailable, "ocupado", "Este puesto está atendiendo a demasiados a la vez.").en(2*time.Second))
	}))
	m.HandleFunc("GET /v1/epocas/{e}/propuesta", a.getPropuesta)
	m.HandleFunc("GET /v1/epocas/{e}/paquete", a.getPaquete)
	m.HandleFunc("GET /v1/cuentas/{dir}", a.getCuenta)
	m.HandleFunc("GET /v1/creditos/{dir}", a.getCredito)
	m.HandleFunc("GET /v1/vales/{cuenta}/{pregunta}", a.getVale)
	if a.c.Carreras != nil {
		a.c.Carreras.Rutas(m)
	}
	m.HandleFunc("GET /v1/estado", func(w http.ResponseWriter, r *http.Request) { escribir(w, r, http.StatusOK, a.Estado()) })
	m.HandleFunc("GET /v1/salud", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if x := recover(); x != nil {
				if x == http.ErrAbortHandler {
					panic(x)
				}
				a.reg.Error("una petición ha hecho fallar al puesto", "ruta", r.URL.Path, "fallo", fmt.Sprint(x), "donde", string(debug.Stack()))
				a.negar(w, r, no(http.StatusInternalServerError, "fallo", "Este puesto ha tenido un fallo."))
			}
		}()
		c := w.Header()
		c.Set("Access-Control-Allow-Origin", "*") // todo lo que enseña un puesto es público
		c.Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			c.Set("Access-Control-Allow-Headers", "content-type")
			c.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			c.Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if a.cerrado.Load() {
			a.negar(w, r, no(http.StatusServiceUnavailable, "cerrado", "Este puesto se está apagando.").en(5*time.Second))
			return
		}
		if !a.limite.deja(r) {
			a.negar(w, r, no(http.StatusTooManyRequests, "despacio", "Demasiadas peticiones seguidas.").en(2*time.Second))
			return
		}
		if _, patron := m.Handler(r); patron == "" {
			estado, codigo, texto := http.StatusNotFound, "ruta", "Este puesto no tiene esa dirección."
			if q := (&http.Request{Method: otro(r.Method), URL: r.URL, Host: r.Host}); func() bool { _, p := m.Handler(q); return p != "" }() {
				estado, codigo, texto = http.StatusMethodNotAllowed, "metodo", "Esa dirección no admite ese tipo de petición."
			}
			a.negar(w, r, no(estado, codigo, "%s", texto))
			return
		}
		m.ServeHTTP(w, r)
	})
}

func otro(m string) string {
	if m == http.MethodGet {
		return http.MethodPost
	}
	return http.MethodGet
}

func admiteGzip(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
}

func escribir(w http.ResponseWriter, r *http.Request, estado int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":"fallo","detalle":"respuesta imposible"}`, http.StatusInternalServerError)
		return
	}
	escribirBytes(w, r, estado, "application/json; charset=utf-8", b)
}

func escribirBytes(w http.ResponseWriter, r *http.Request, estado int, tipo string, b []byte) {
	c := w.Header()
	c.Set("Content-Type", tipo)
	c.Add("Vary", "Accept-Encoding")
	if len(b) > 2048 && admiteGzip(r) {
		c.Set("Content-Encoding", "gzip")
		b = comprimirGzip(b)
	}
	c.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(estado)
	if r.Method != http.MethodHead {
		w.Write(b)
	}
}

func (a *Asiento) negar(w http.ResponseWriter, r *http.Request, err error) {
	var z *Rechazo
	if !errors.As(err, &z) {
		a.reg.Error("error sin explicar", "ruta", r.URL.Path, "error", err)
		z = no(http.StatusInternalServerError, "fallo", "Este puesto ha tenido un fallo.")
	}
	if z.Espera > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int((z.Espera+time.Second-1)/time.Second)))
	}
	escribir(w, r, z.Estado, cuerpoError{Error: z.Codigo, Detalle: z.Detalle, IDs: z.IDs})
}

// Lo que puede enviar una red de origen que no es de los servidores de esta red. Por una puerta que monte
// cualquiera pasan los trabajos de muchos.
const (
	enviosPorRed = 4                  // a la vez
	datosPorRed  = 1 << 20            // bytes ya abiertos por segundo
	datosSeguido = 20 * int(maxSobre) // y de golpe
)

// nuevaEntrada reparte la memoria de los cuerpos. Casi dos tercios son para los servidores de la red, que
// traen los trabajos de todos y las propuestas: un ataque de fuera no les cierra el paso.
func nuevaEntrada(l Limites, ahora func() time.Time) *enlace.Entrada {
	t := l.EnVuelo / 8
	return enlace.NuevaEntrada(enlace.ConfigEntrada{
		Propios: enlace.Sitio{Llegando: 2 * t, Abriendo: 3 * t},
		Otros:   enlace.Sitio{Llegando: t, Abriendo: 2 * t},
		Origen:  enlace.Sitio{Llegando: t / 2, Abriendo: t},
		Envios:  enviosPorRed, Ritmo: datosPorRed, Seguido: datosSeguido, Plazo: 5 * time.Second, Espera: l.Espera, Ahora: ahora,
	})
}

// bases son las direcciones de los nueve puestos.
func (a *Asiento) bases() (l []string) {
	for i := range tipos.NumPuestos {
		l = append(l, a.base(i))
	}
	return l
}

// cuerpo lee una petición JSON, comprimida o no, sin pasar nunca de max bytes ya descomprimida. Devuelve
// también cuándo terminó de llegar y cómo devolver la memoria reservada.
func (a *Asiento) cuerpo(w http.ResponseWriter, r *http.Request, max int64, v any) (llegada time.Time, soltar func(), ok bool) {
	// Las puertas de red.json ya limitan a los suyos. Un puesto puede ser de cualquiera: tiene su sitio para las
	// propuestas, pero se le mide.
	casa := enlace.EsDeCasa(r) || a.casa.Es(r)
	c, err := a.entrada.Leer(w, r, enlace.Envio{Max: max, Origen: enlace.Origen(r), Propio: casa || a.pares.Es(r), Libre: casa})
	if err == nil {
		if json.Unmarshal(c.B, v) == nil {
			c.B = nil
			return c.Llegada, c.Soltar, true
		}
		c.Soltar()
		a.negar(w, r, no(http.StatusBadRequest, "json", "La petición no es JSON correcto."))
		return llegada, nil, false
	}
	switch {
	case errors.Is(err, enlace.ErrOcupado):
		err = no(http.StatusServiceUnavailable, "ocupado", "Este puesto está atendiendo a demasiados a la vez.").en(2 * time.Second)
	case errors.Is(err, enlace.ErrDespacio):
		err = no(http.StatusTooManyRequests, "despacio", "Demasiados datos seguidos.").en(2 * time.Second)
	case errors.Is(err, enlace.ErrGrande):
		err = no(http.StatusRequestEntityTooLarge, "grande", "Lo que has enviado es demasiado grande.")
	case errors.Is(err, enlace.ErrComprimido), errors.Is(err, enlace.ErrCompresion):
		err = no(http.StatusBadRequest, "gzip", "El cuerpo no está bien comprimido.")
	default:
		err = no(http.StatusBadRequest, "cuerpo", "El cuerpo no ha llegado entero.")
	}
	a.negar(w, r, err)
	return llegada, nil, false
}

func (a *Asiento) postObjetos(w http.ResponseWriter, r *http.Request) {
	var c cuerpoSobre
	llegada, soltar, ok := a.cuerpo(w, r, maxSobre, &c)
	if !ok {
		return
	}
	defer soltar()
	s, err := a.Recibir(r.Context(), c.Sobre, llegada)
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, cuerpoAcuse{s})
}

func (a *Asiento) postFinales(w http.ResponseWriter, r *http.Request) {
	var f enlace.FinalCompleto
	max := int64(maxNormal)
	if enlace.TraeObjeto(r.URL) {
		max = maxSobre
	}
	_, soltar, ok := a.cuerpo(w, r, max, &f)
	if !ok {
		return
	}
	defer soltar()
	n, err := a.guardarCompleto(r.Context(), f, true)
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, map[string]any{"id": f.ID, "acuses": n})
}

// maduroMs es cuándo se puede enseñar un trabajo. Antes, otro podría copiarlo y entregarlo como suyo.
func (a *Asiento) maduroMs(o *libro.Objeto) int64 {
	switch o.Tipo {
	case tipos.TRecibo, tipos.TDictamen:
		l, _ := a.r.Plazo(o)
		return l + 1
	}
	return 0
}

func (a *Asiento) getObjeto(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	g, err := a.alm.registro(id)
	if err != nil {
		a.negar(w, r, a.falta(err))
		return
	}
	if falta := a.maduroMs(g.O) - a.ahora().UnixMilli(); falta > 0 {
		a.negar(w, r, no(http.StatusTooEarly, codPronto, "Ese trabajo se enseña cuando acabe su plazo de entrega.").en(time.Duration(falta)*time.Millisecond))
		return
	}
	s, err := a.alm.sobre(id)
	if err != nil {
		a.negar(w, r, a.falta(err))
		return
	}
	escribir(w, r, http.StatusOK, s)
}

func (a *Asiento) falta(err error) error {
	if errors.Is(err, errNoEsta) {
		return no(http.StatusNotFound, "no_esta", "Este puesto no tiene eso.")
	}
	return a.averiado(err)
}

func numero(r *http.Request, clave string, bits int) (uint64, bool) {
	s := r.URL.Query().Get(clave)
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, bits)
	return n, err == nil
}

// getFinales: sin «desde», la lista completa de lo que hace falta para rehacer una época, con las altas
// que valen en ella. Con «desde», solo lo que este puesto ha sabido después de ese lugar.
func (a *Asiento) getFinales(w http.ResponseWriter, r *http.Request) {
	e, ok := numero(r, "epoca", 32)
	if !ok {
		a.negar(w, r, no(http.StatusBadRequest, "epoca", "Falta el número de la época."))
		return
	}
	desde, _ := numero(r, "desde", 64)
	max := 1<<31 - 1
	if desde > 0 {
		max = porLista
	}
	ids, sigue := a.alm.lista(bFinales, uint32(e), desde, max)
	if desde == 0 {
		todos, err := a.misFinales(uint32(e))
		if err != nil {
			a.negar(w, r, a.averiado(err))
			return
		}
		ids = todos
	}
	if t := r.URL.Query().Get("tipo"); t != "" {
		regs, err := a.alm.registros(ids)
		if err != nil {
			a.negar(w, r, a.averiado(err))
			return
		}
		ids = slices.DeleteFunc(ids, func(id string) bool { return regs[id] == nil || regs[id].O.Tipo != t })
	}
	if ids == nil {
		ids = []string{}
	}
	escribir(w, r, http.StatusOK, listaIDs{IDs: ids, Sigue: sigue})
}

func (a *Asiento) getFinal(w http.ResponseWriter, r *http.Request) {
	g, err := a.alm.registro(r.PathValue("id"))
	if err == nil && !g.Final {
		err = errNoEsta
	}
	if err != nil {
		a.negar(w, r, a.falta(err))
		return
	}
	escribir(w, r, http.StatusOK, a.alm.final(g))
}

// getAcuses enseña a los demás puestos a qué objetos he dado acuse, por orden.
func (a *Asiento) getAcuses(w http.ResponseWriter, r *http.Request) {
	e, ok := numero(r, "epoca", 32)
	if !ok {
		a.negar(w, r, no(http.StatusBadRequest, "epoca", "Falta el número de la época."))
		return
	}
	desde, _ := numero(r, "desde", 64)
	ids, sigue := a.alm.lista(bMios, uint32(e), desde, porLista)
	regs, err := a.alm.registros(ids)
	if err != nil {
		a.negar(w, r, a.averiado(err))
		return
	}
	l := listaAcuses{Acuses: []acusePublico{}, Sigue: sigue}
	for _, id := range ids {
		if g := regs[id]; g != nil {
			if v := g.de(a.yo); v != nil {
				l.Acuses = append(l.Acuses, acusePublico{ID: id, T: g.O.Tipo, Ms: v.Ms, F: v.F})
			}
		}
	}
	escribir(w, r, http.StatusOK, l)
}

func (a *Asiento) getRepasos(w http.ResponseWriter, r *http.Request) {
	turno, err := strconv.ParseUint(r.PathValue("turno"), 10, 48)
	if err != nil || !common.IsHexAddress(r.PathValue("nodo")) {
		a.negar(w, r, no(http.StatusBadRequest, "ruta", "Turno o dirección no válidos."))
		return
	}
	ctx, fin := context.WithTimeout(r.Context(), a.t.Peticion)
	defer fin()
	l, err := a.Repasos(ctx, turno, common.HexToAddress(r.PathValue("nodo")))
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, map[string]any{"repasos": l})
}

func (a *Asiento) getAltas(w http.ResponseWriter, r *http.Request) {
	t, ok := numero(r, "turno", 48)
	if !ok {
		t = a.r.TurnoEn(a.ahora().Unix())
	}
	escribir(w, r, http.StatusOK, map[string]any{"turno": t, "altas": a.Altas(t)})
}

func (a *Asiento) postPropuestas(w http.ResponseWriter, r *http.Request) {
	var c cuerpoSobre
	_, soltar, ok := a.cuerpo(w, r, maxPropuesta, &c)
	if !ok {
		return
	}
	defer soltar()
	f, err := a.FirmarPropuesta(r.Context(), c.Sobre, r.URL.Query().Get("firme") == "1")
	if err != nil {
		var z *Rechazo
		if errors.As(err, &z) {
			a.reg.Warn("no firmo una propuesta", "motivo", z.Detalle)
		}
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, cuerpoFirma{"0x" + hex.EncodeToString(f)})
}

func (a *Asiento) postVetos(w http.ResponseWriter, r *http.Request) {
	var c cuerpoVeto
	_, soltar, ok := a.cuerpo(w, r, maxNormal, &c)
	if !ok {
		return
	}
	defer soltar()
	f, err := a.FirmarVeto(r.Context(), strings.TrimPrefix(strings.ToLower(c.ID), "0x"))
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, cuerpoFirma{"0x" + hex.EncodeToString(f)})
}

func (a *Asiento) deEpoca(w http.ResponseWriter, r *http.Request) (uint32, bool) {
	e, err := strconv.ParseUint(r.PathValue("e"), 10, 32)
	if err != nil {
		a.negar(w, r, no(http.StatusBadRequest, "epoca", "El número de la época no es válido."))
		return 0, false
	}
	return uint32(e), true
}

func (a *Asiento) getEpocas(w http.ResponseWriter, r *http.Request) {
	v, err := a.Epocas(r.Context())
	if err != nil {
		a.negar(w, r, a.averiado(err))
		return
	}
	escribir(w, r, http.StatusOK, map[string]any{"epocas": v})
}

func (a *Asiento) getResumen(w http.ResponseWriter, r *http.Request) {
	e, ok := a.deEpoca(w, r)
	if !ok {
		return
	}
	t, err := a.Resumen(e, r.URL.Query().Get("datos"))
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribirBytes(w, r, http.StatusOK, "text/plain; charset=utf-8", t)
}

// getCola da lo que hace falta guardar de las cuentas de una época pagada: con esto cualquiera puede devolvérselas a los
// puestos si las pierden.
func (a *Asiento) getCola(w http.ResponseWriter, r *http.Request) {
	e, ok := a.deEpoca(w, r)
	if !ok {
		return
	}
	s, _, err := a.alm.epoca(e)
	if err == nil && (s.Estado != ePagada || s.Datos == "") {
		err = no(http.StatusNotFound, "sin_cuentas", "Este puesto no tiene las cuentas de esa época, o todavía no está pagada.")
	}
	if err != nil {
		a.negar(w, r, err)
		return
	}
	t, hay := a.colas.Load(s.Datos)
	if !hay {
		b, err := a.Resumen(e, s.Datos)
		if err != nil {
			a.negar(w, r, err)
			return
		}
		t = libro.Cola(b)
		a.colas.Store(s.Datos, t) // ocupan muy poco y recortar unas grandes cuesta
	}
	escribir(w, r, http.StatusOK, enlace.ConCola{Cola: string(t.([]byte))})
}

func (a *Asiento) postCola(w http.ResponseWriter, r *http.Request) {
	e, ok := a.deEpoca(w, r)
	if !ok {
		return
	}
	var c enlace.ConCola
	_, soltar, ok := a.cuerpo(w, r, enlace.MaxCola, &c)
	if !ok {
		return
	}
	defer soltar()
	nuevo, err := a.GuardarCola(r.Context(), e, []byte(c.Cola))
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, map[string]bool{"nuevo": nuevo})
}

func (a *Asiento) getColas(w http.ResponseWriter, r *http.Request) {
	l, err := a.ConCuentas()
	if err != nil {
		a.negar(w, r, a.averiado(err))
		return
	}
	escribir(w, r, http.StatusOK, enlace.Colas{Epocas: l})
}

// maxArbitrajes de un ordenador en una época que se enseñan de una vez.
const maxArbitrajes = 2000

// getArbitrajes da lo que dicen los árbitros de los trabajos de un ordenador en una época, con sus acuses; con «desde», solo
// lo que ha llegado aquí a partir de esa hora (ms). Quien hizo el trabajo lo guarda: si los puestos cambian de manos,
// vuelve a entregarlo.
func (a *Asiento) getArbitrajes(w http.ResponseWriter, r *http.Request) {
	e, ok := a.deEpoca(w, r)
	if !ok {
		return
	}
	if !common.IsHexAddress(r.PathValue("nodo")) {
		a.negar(w, r, no(http.StatusBadRequest, "direccion", "Esa dirección no es válida."))
		return
	}
	desde, _ := strconv.ParseInt(r.URL.Query().Get("desde"), 10, 64)
	l := enlace.Piezas{Piezas: []enlace.FinalCompleto{}}
	for _, id := range a.alm.arbitrajesDe(e, common.HexToAddress(r.PathValue("nodo")), desde, maxArbitrajes) {
		g, err := a.alm.registro(id)
		if err != nil || !g.Final {
			continue
		}
		if s, err := a.alm.sobre(id); err == nil {
			l.Piezas = append(l.Piezas, enlace.FinalCompleto{Final: a.alm.final(g), Sobre: &s})
		}
	}
	escribir(w, r, http.StatusOK, l)
}

func (a *Asiento) getPropuesta(w http.ResponseWriter, r *http.Request) {
	e, ok := a.deEpoca(w, r)
	if !ok {
		return
	}
	d := r.URL.Query().Get("datos")
	if d == "" {
		s, _, err := a.alm.epoca(e)
		if err != nil {
			a.negar(w, r, a.averiado(err))
			return
		}
		d = s.Datos
	}
	b, err := hex.DecodeString(d)
	s, hay := a.alm.propuesta(e, b)
	if err != nil || !hay {
		a.negar(w, r, no(http.StatusNotFound, "no_esta", "Este puesto no tiene esa propuesta."))
		return
	}
	escribir(w, r, http.StatusOK, cuerpoSobre{s})
}

// getPaquete da de una vez todo lo que hace falta para rehacer una época, una pieza por línea.
func (a *Asiento) getPaquete(w http.ResponseWriter, r *http.Request) {
	e, ok := a.deEpoca(w, r)
	if !ok {
		return
	}
	if s, _, err := a.alm.epoca(e); err == nil && s.Borrada {
		a.negar(w, r, no(http.StatusGone, "borrada", "Este puesto ya ha borrado los mensajes de esa época. Conserva el resumen de sus cuentas."))
		return
	}
	ids, err := a.misFinales(e)
	if err != nil {
		a.negar(w, r, a.averiado(err))
		return
	}
	ahora := a.ahora().UnixMilli()
	c := w.Header()
	c.Set("Content-Type", "application/x-ndjson; charset=utf-8")
	var salida io.Writer = w
	if admiteGzip(r) {
		c.Set("Content-Encoding", "gzip")
		z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer z.Close()
		salida = z
	}
	ctl := http.NewResponseController(w)
	for _, id := range ids {
		if r.Context().Err() != nil {
			return
		}
		g, err := a.alm.registro(id)
		if err != nil || a.maduroMs(g.O) > ahora {
			continue
		}
		s, err := a.alm.sobre(id)
		if err != nil {
			continue
		}
		b, err := json.Marshal(libro.Pieza{Final: a.alm.final(g), Sobre: s})
		if err != nil {
			continue
		}
		ctl.SetWriteDeadline(time.Now().Add(time.Minute))
		if _, err := salida.Write(append(b, '\n')); err != nil {
			return
		}
	}
}

func (a *Asiento) getCuenta(w http.ResponseWriter, r *http.Request) {
	d := r.PathValue("dir")
	if !common.IsHexAddress(d) {
		a.negar(w, r, no(http.StatusBadRequest, "direccion", "Esa dirección no es válida."))
		return
	}
	v, err := a.Cuenta(r.Context(), common.HexToAddress(d))
	if err != nil {
		a.negar(w, r, err)
		return
	}
	escribir(w, r, http.StatusOK, v)
}
