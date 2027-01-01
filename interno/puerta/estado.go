package puerta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/sorteo"
	"colmena/interno/tipos"
)

// cuentaHoy son números de esta puerta desde las 00:00 UTC. Nunca hay contenido.
type cuentaHoy struct {
	Tareas    int64 `json:"tareas"`
	Repasos   int64 `json:"repasos"`
	Fichas    int64 `json:"fichas"`
	Preguntas int64 `json:"preguntas"`
}

type hoy struct {
	mu  sync.Mutex
	dia string
	n   cuentaHoy
}

func (h *hoy) sumar(ahora time.Time, f func(*cuentaHoy)) {
	h.cambiarDeDia(ahora)
	h.mu.Lock()
	f(&h.n)
	h.mu.Unlock()
}

func (h *hoy) cambiarDeDia(ahora time.Time) {
	d := ahora.UTC().Format(time.DateOnly)
	h.mu.Lock()
	if d != h.dia {
		h.dia, h.n = d, cuentaHoy{}
	}
	h.mu.Unlock()
}

func (h *hoy) leer() cuentaHoy { h.mu.Lock(); defer h.mu.Unlock(); return h.n }

// suceso es una avería vista por esta puerta.
type suceso struct {
	Ms    int64  `json:"ms"`
	FinMs *int64 `json:"fin_ms"`
	Texto string `json:"texto"`
	clave string
}

type sucesos struct {
	mu sync.Mutex
	v  []suceso
}

func (s *sucesos) abrir(clave, texto string, ahora time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.v {
		if x.clave == clave && x.FinMs == nil {
			return
		}
	}
	s.v = append(s.v, suceso{Ms: ahora.UnixMilli(), Texto: texto, clave: clave})
	if len(s.v) > 50 {
		s.v = slices.Delete(s.v, 0, len(s.v)-50)
	}
}

func (s *sucesos) cerrar(clave string, ahora time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.v {
		if s.v[i].clave == clave && s.v[i].FinMs == nil {
			f := ahora.UnixMilli()
			s.v[i].FinMs = &f
		}
	}
}

func (s *sucesos) lista() []suceso {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := slices.Clone(s.v)
	slices.Reverse(r)
	return noNula(r)
}

type estadoGuardado struct {
	mu    sync.Mutex
	b     []byte
	hasta time.Time

	altasMu    sync.Mutex
	altasTurno uint64
	altas      *ordenadores
}

type ordenadores struct {
	Nuestros int `json:"nuestros"`
	Otros    int `json:"otros"`
}

// ensenan son los que enseñan al modelo: no se dan de alta, se ven en los registros de la carrera.
type ensenan struct {
	Nuestros int   `json:"nuestros"`
	Otros    int   `json:"otros"`
	Paso     int   `json:"paso"`
	Ms       int64 `json:"ms"`
}

func (p *Puerta) getSalud(w http.ResponseWriter, r *http.Request) {
	escribirBytes(w, r, http.StatusOK, "text/plain; charset=utf-8", []byte("ok"))
}

func (p *Puerta) getHola(w http.ResponseWriter, r *http.Request) {
	reto := r.URL.Query().Get("reto")
	if len(reto) < 16 || len(reto) > 64 || strings.Trim(reto, "0123456789abcdef") != "" {
		p.falla(w, r, http.StatusBadRequest, "reto", "El reto debe tener entre 16 y 64 letras hexadecimales.")
		return
	}
	nombre := ""
	if r.URL.Query().Get("nombre") != "" { // los programas de antes no admiten datos que no conocen
		nombre = miNombre(r)
	}
	s, err := enlace.FirmarHola(p.c.Clave, p.red, nombre, reto, p.c.Version, p.ahora())
	if err != nil {
		p.falla(w, r, http.StatusInternalServerError, "firma", "Esta puerta no ha podido firmar.")
		return
	}
	escribirJSON(w, r, http.StatusOK, enlace.ConSobre{Sobre: s})
}

func (p *Puerta) getRed(w http.ResponseWriter, r *http.Request) {
	modelo := strings.ToLower(p.c.Red.Manifiesto)
	if p.c.Modelo != nil {
		modelo = p.c.Modelo()
	}
	escribirJSON(w, r, http.StatusOK, map[string]any{"red": p.c.Red, "modelo": modelo, "ahora_ms": p.ahora().UnixMilli(), "turno": p.turno(), "version": p.c.Version})
}

func (p *Puerta) getFichero(w http.ResponseWriter, r *http.Request) {
	sha := strings.ToLower(r.PathValue("sha"))
	f, ok := p.fich.leer(sha)
	if !ok && p.darDeDisco(w, r, sha) {
		return
	}
	if !ok {
		f.claro, ok = p.aspirantes.Fichero(sha)
		f.tipo = "application/json; charset=utf-8"
	}
	if !ok {
		p.falla(w, r, http.StatusNotFound, "fichero", "Esta puerta no tiene ese fichero.")
		return
	}
	c := w.Header()
	c.Set("Cache-Control", "public, max-age=31536000, immutable")
	c.Set("Etag", `"`+sha+`"`)
	if strings.Contains(r.Header.Get("If-None-Match"), sha) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	b := f.claro
	c.Add("Vary", "Accept-Encoding")
	c.Set("Content-Type", f.tipo)
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute + time.Duration(len(b)>>15)*time.Second)) // como en darDeDisco
	if r.Header.Get("Range") != "" {                                                                                    // sigue una bajada cortada
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
		return
	}
	if len(f.gz) > 0 && admiteGzip(r) {
		c.Set("Content-Encoding", "gzip")
		b = f.gz
	}
	c.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	w.Write(b)
}

func (p *Puerta) getCuentas(w http.ResponseWriter, r *http.Request) {
	dir := strings.ToLower(r.PathValue("dir"))
	if !enlace.EsDir(dir) {
		p.falla(w, r, http.StatusBadRequest, "direccion", "Esa dirección no es válida.")
		return
	}
	if p.c.Cuentas != nil {
		ctx, fin := context.WithTimeout(r.Context(), 20*time.Second)
		defer fin()
		v, err := p.c.Cuentas(ctx, dir)
		if err != nil && !errors.Is(err, ErrSinPuesto) {
			p.reg.Warn("no se han podido leer unas cuentas", "error", err)
			p.falla(w, r, http.StatusBadGateway, "cuentas", "Ahora no se pueden leer las cuentas. Prueba otra vez en un momento.")
			return
		}
		if err == nil {
			b, err := json.Marshal(v)
			if err != nil {
				p.falla(w, r, http.StatusInternalServerError, "interno", "No se ha podido escribir la respuesta.")
				return
			}
			// El crédito no lo decide un solo puesto, aunque sea de casa.
			escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", p.pagos.ponerCredito(ctx, dir, b))
			return
		}
	}
	// Los puestos calculan lo mismo: vale lo que más puestos repiten igual, letra por letra.
	votos := map[string]int{}
	mejor := ""
	contestan := 0
	p.repartir(r.Context(), p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var b []byte
		err := p.pedir(ctx, i, http.MethodGet, "/v1/cuentas/"+dir, nil, &b, 4<<20)
		return b, err
	}, func(_ int, v any, err error) bool {
		b, _ := v.([]byte)
		if err != nil || !json.Valid(b) {
			return false
		}
		contestan++
		k := string(sinCredito(b)) // eso se decide aparte
		if votos[k]++; votos[k] > votos[mejor] {
			mejor = k
		}
		return votos[mejor] >= tipos.Quorum
	})
	if contestan == 0 {
		p.falla(w, r, http.StatusBadGateway, "cuentas", "Ahora no se pueden leer las cuentas. Prueba otra vez en un momento.")
		return
	}
	w.Header().Set("X-Puestos-Iguales", strconv.Itoa(votos[mejor]))
	escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", p.pagos.ponerCredito(r.Context(), dir, []byte(mejor)))
}

// getEstado: datos de la página Estado, según web/API_ESTADO.md. Lo que no se sabe no se envía.
func (p *Puerta) getEstado(w http.ResponseWriter, r *http.Request) {
	ahora := p.ahora()
	p.estado.mu.Lock()
	if p.estado.b == nil || ahora.After(p.estado.hasta) {
		if b, err := json.Marshal(p.hacerEstado(r.Context(), ahora)); err == nil {
			p.estado.b, p.estado.hasta = b, ahora.Add(2*time.Second)
		}
	}
	b := p.estado.b
	p.estado.mu.Unlock()
	escribirBytes(w, r, http.StatusOK, "application/json; charset=utf-8", b)
}

func (p *Puerta) hacerEstado(ctx context.Context, ahora time.Time) map[string]any {
	turno := p.turno()
	e := map[string]any{
		"v": 1, "version": p.c.Version, "ahora_ms": ahora.UnixMilli(), "turno": turno,
		"puerta":      map[string]any{"dir": p.dir, "responsable": nulo(p.c.Responsable), "pais": nulo(p.c.Pais), "desde_ms": p.desde.UnixMilli()},
		"hoy":         p.hoy.leer(),
		"incidencias": p.sucesos.lista(),
	}
	if g := p.c.Red.Contratos.Genesis; g > 0 {
		if ep, hay := sorteo.EpocaDe(turno, p.c.Red.Perfil.RondasTurno, g, p.c.Red.Perfil.Dia); hay {
			e["epoca"] = ep
		}
	}
	p.estado.altasMu.Lock()
	if p.estado.altas != nil && p.estado.altasTurno+2 >= turno {
		e["ordenadores"] = *p.estado.altas
	}
	p.estado.altasMu.Unlock()
	if p.c.Ensenan != nil {
		if cuentas, paso, ms := p.c.Ensenan(); ms > 0 {
			x := ensenan{Paso: paso, Ms: ms}
			for _, c := range cuentas {
				if slices.ContainsFunc(p.c.Red.CuentasEmpresa, func(y string) bool { return strings.EqualFold(y, c.Hex()) }) {
					x.Nuestros++
				} else {
					x.Otros++
				}
			}
			e["ensenan"] = x
		}
	}

	ps, ajenos := p.estadoPuestos()
	e["puestos"], e["control"] = ps, controlDe(ajenos, p.sil.Aviso())
	otras := p.sil.Contestan()
	e["puertas"] = noNula(otras[:min(len(otras), 50)])

	cs := []map[string]any{}
	c := p.correo
	c.mu.Lock()
	for _, x := range p.c.Red.Contestadores {
		n := strings.ToLower(x.Nodo)
		b := c.buzones[n]
		en := c.enLinea(b, ahora)
		m := map[string]any{"nodo": n, "en_linea": en, "espera_s": nil}
		if en {
			_, seg := c.lugar(&pregunta{nodo: n}, ahora)
			m["espera_s"] = seg + int((time.Duration(len(b.cola)) * b.media).Seconds())
		}
		cs = append(cs, m)
	}
	c.mu.Unlock()
	e["contestadores"] = cs
	if p.c.Epocas != nil {
		ctx, fin := context.WithTimeout(ctx, 3*time.Second)
		defer fin()
		if v, err := p.c.Epocas(ctx); err == nil {
			e["epocas"] = v
		}
	}
	return e
}

func nulo(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// vigilarPuestos mira cada pocos segundos si los puestos contestan y, una vez por turno, cuántos
// ordenadores tienen alta activa. La lista de altas puede ser larga: no se pide más a menudo.
func (p *Puerta) vigilarPuestos(ctx context.Context) {
	cada := 15 * time.Second
	if p.c.Red.Perfil.Nombre == "local" {
		cada = 3 * time.Second
	}
	t := time.NewTicker(cada)
	defer t.Stop()
	empresa := map[string]bool{}
	for _, x := range p.c.Red.CuentasEmpresa {
		empresa[strings.ToLower(x)] = true
	}
	contado := uint64(0)
	for {
		p.repartir(ctx, p.l.Puestos, func(ctx context.Context, i int) (any, error) {
			var b []byte
			return nil, p.pedir(ctx, i, http.MethodGet, "/v1/salud", nil, &b, 4096)
		}, func(int, any, error) bool { return false })
		p.apuntarCaidas()
		if turno := p.turno(); turno != contado && p.contarOrdenadores(ctx, turno, empresa) {
			contado = turno
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Puerta) apuntarCaidas() {
	ahora := p.ahora()
	for i := range p.sillas {
		s := &p.sillas[i]
		s.mu.Lock()
		caida, clave := s.caidaDesde, "puesto"+strconv.Itoa(i)
		s.mu.Unlock()
		if caida.IsZero() {
			p.sucesos.cerrar(clave, ahora)
		} else if ahora.Sub(caida) > 2*time.Minute {
			p.sucesos.abrir(clave, fmt.Sprintf("El puesto %d de los que aprueban los pagos no contesta a esta entrada.", i+1), caida)
		}
	}
}

// contarOrdenadores se queda con el recuento que más puestos repiten.
func (p *Puerta) contarOrdenadores(ctx context.Context, turno uint64, empresa map[string]bool) bool {
	votos := map[ordenadores]int{}
	mejor, n := ordenadores{}, 0
	p.repartir(ctx, p.l.Puestos, func(ctx context.Context, i int) (any, error) {
		var x json.RawMessage
		err := p.pedir(ctx, i, http.MethodGet, "/v1/altas?turno="+strconv.FormatUint(turno, 10), nil, &x, 64<<20)
		return x, err
	}, func(i int, v any, err error) bool {
		if o, ok := contarAltas(v, empresa); err == nil && ok {
			if votos[o]++; votos[o] > n {
				mejor, n = o, votos[o]
			}
		}
		return n >= tipos.Quorum
	})
	if n == 0 {
		return false
	}
	p.estado.altasMu.Lock()
	p.estado.altas, p.estado.altasTurno = &mejor, turno
	p.estado.altasMu.Unlock()
	return true
}

// contarAltas entiende la lista de altas de un puesto: {"altas":[{"nodo","cuenta","huecos"}]} o la lista sola.
func contarAltas(v any, empresa map[string]bool) (ordenadores, bool) {
	b, _ := v.(json.RawMessage)
	var con struct {
		Altas []struct {
			Cuenta string `json:"cuenta"`
			Huecos *int   `json:"huecos"`
		} `json:"altas"`
	}
	if len(b) == 0 {
		return ordenadores{}, false
	}
	if b[0] == '[' {
		if json.Unmarshal(b, &con.Altas) != nil {
			return ordenadores{}, false
		}
	} else if json.Unmarshal(b, &con) != nil || con.Altas == nil {
		return ordenadores{}, false
	}
	var o ordenadores
	for _, a := range con.Altas {
		switch {
		case a.Huecos != nil && *a.Huecos < 1:
		case empresa[strings.ToLower(a.Cuenta)]:
			o.Nuestros++
		default:
			o.Otros++
		}
	}
	return o, true
}

// CuerpoDiag se firma con una clave de administrador (tipo «estado»).
type CuerpoDiag struct {
	V    int    `json:"v"`
	Red  string `json:"red"`
	Ms   int64  `json:"ms"`
	Dir  string `json:"dir"` // puerta a la que se pregunta: el permiso no vale en otra
	Para string `json:"para"`
}

// postDiag: diagnóstico de solo lectura, sin contenido ni direcciones de internet.
func (p *Puerta) postDiag(w http.ResponseWriter, r *http.Request) {
	var s enlace.ConSobre
	if !p.leerJSON(w, r, 4096, &s) {
		return
	}
	var cu CuerpoDiag
	a, err := sobre.AbrirEn(s.Sobre, tipos.TEstado, &cu)
	ahora := p.ahora()
	d := ahora.Sub(time.UnixMilli(cu.Ms))
	if err != nil || !slices.ContainsFunc(p.c.Administradores, func(x string) bool { return strings.EqualFold(x, sobre.Dir(a.Quien)) }) {
		p.falla(w, r, http.StatusForbidden, "permiso", "Esa clave no puede pedir el diagnóstico.")
		return
	}
	if !strings.EqualFold(cu.Red, p.red) || cu.Para != "diag" || !strings.EqualFold(cu.Dir, p.dir) || d > time.Minute || d < -time.Minute {
		p.falla(w, r, http.StatusConflict, "caducado", "Esa petición es de otra puerta, de otra red o está caducada.")
		return
	}
	if !p.vistos.poner(sobre.Dir(a.Quien)+a.ID, struct{}{}, ahora) {
		p.falla(w, r, http.StatusConflict, "repetido", "Esa petición ya se ha usado.")
		return
	}
	escribirJSON(w, r, http.StatusOK, p.Diagnostico())
}

// Diagnostico son números y las últimas líneas del registro: sin contenido ni direcciones de internet.
func (p *Puerta) Diagnostico() map[string]any {
	ahora := p.ahora()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	c := p.correo
	c.mu.Lock()
	preguntas, bytes := len(c.preguntas), c.bytes
	c.mu.Unlock()
	var diario []string
	if p.c.Diario != nil {
		diario = p.c.Diario()
	}
	var maquina any
	if p.c.Maquina != nil {
		maquina = p.c.Maquina()
	}
	return map[string]any{
		"maquina": maquina,
		"dir":     p.dir, "version": p.c.Version, "go": runtime.Version(), "ahora_ms": ahora.UnixMilli(),
		"en_marcha_s": int(ahora.Sub(p.desde).Seconds()), "gorrutinas": runtime.NumGoroutine(),
		"memoria": map[string]uint64{"en_uso": m.HeapInuse, "pedida": m.Sys},
		"sondeos": p.sondeos.Load(), "sin_probar": p.sinProbar.Load(), "flujos": p.flujos.Load(),
		"preguntas_en_memoria": preguntas, "bytes_en_memoria": bytes,
		"hoy": p.hoy.leer(), "incidencias": p.sucesos.lista(), "diario": noNula(diario),
	}
}

// FirmarDiag crea la petición de diagnóstico para una puerta.
func FirmarDiag(firmar func(tipo string, cuerpo any) (tipos.Sobre, error), red, dir string, ahora time.Time) ([]byte, error) {
	if firmar == nil {
		return nil, errors.New("falta la clave de administrador")
	}
	s, err := firmar(tipos.TEstado, CuerpoDiag{V: 1, Red: red, Ms: ahora.UnixMilli(), Dir: dir, Para: "diag"})
	if err != nil {
		return nil, err
	}
	return json.Marshal(enlace.ConSobre{Sobre: s})
}
