package asiento

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// sinArbitro es un turno entero en el que solo repasan los voluntarios con historia.
func (b *banco) sinArbitro(t uint64, nodos []*redfalsa.Nodo, huecos int) {
	b.t.Helper()
	b.reloj.en(b.r.Reglas.InicioTurno(t+1)-1, 0)
	for _, n := range nodos {
		b.entregar(n.Recibo(t, huecos))
	}
	b.sorteado(t)
	b.repasar(t, nodos, deAcuerdo)
}

func (b *banco) turnoRepasado(e uint32, nodos []*redfalsa.Nodo) {
	b.t.Helper()
	desde, hasta := b.r.Reglas.Turnos(e)
	for t := desde; t < hasta; t++ {
		b.sinArbitro(t, nodos, 1)
	}
}

// Con trabajo pagado siete épocas antes ya no hace falta el árbitro: se repasan unos a otros, cobran los tres que
// miran cada trabajo y todos los puestos, y cualquiera desde fuera, sacan las mismas cuentas.
func TestRepasanLosQueTienenHistoria(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(5)
	nuevo := b.r.Nodo("recién llegado")
	desde, _ := b.r.Reglas.Turnos(e)
	b.entregar(nuevo.Alta(desde, 4))
	b.turnoRepasado(e, append(nodos, nuevo))
	if c, d := b.get(0, fmt.Sprintf("/v1/repasos/%d/%s", desde, sobre.Dir(nuevo.Dir()))); c != 200 || string(d) != `{"repasos":[]}` {
		t.Fatalf("a quien no tiene historia no le toca ninguno: %d %s", c, d)
	}
	b.madurar(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if r.Recibos != 42 || r.Ref != 0 || len(r.Pagos) != 6 || r.Repasos < 100 || r.Repasos > 126 {
		t.Fatalf("recibos %d, historia %d, cobran %d, repasos %d", r.Recibos, r.Ref, len(r.Pagos), r.Repasos)
	}
	for k, l := range b.filas(e) {
		if k[0] == 'r' && puntosFila(l) == "0" {
			t.Fatal("un trabajo repasado por tres no ha cobrado", l)
		}
	}
	v, err := b.comprobador().Epoca(context.Background(), e)
	if err != nil || !v.Coincide || len(v.Avisos) != 0 || v.Repasos != r.Repasos {
		t.Fatalf("%v %+v", err, v)
	}
}

// falsear hace que un puesto enseñe otras cuentas de una época pagada: la misma raíz, pero con los puntos cambiados.
func (b *banco) falsear(i int, e uint32) {
	h := b.as[i].Rutas()
	k := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != fmt.Sprintf("/v1/epocas/%d/resumen", e) || r.URL.Query().Get("datos") != "" {
			h.ServeHTTP(w, r)
			return
		}
		q := r.Clone(r.Context())
		q.Header.Del("Accept-Encoding")
		x := &recogida{cab: http.Header{}}
		h.ServeHTTP(x, q)
		w.Write(porDiez(x.b.Bytes()))
	}))
	b.mano[i].Store(&k)
}

// porDiez multiplica por diez todos los puntos de unas cuentas. Los pagos y la raíz salen iguales.
func porDiez(t []byte) []byte {
	l := strings.Split(string(t), "\n")
	for i := range l {
		c := strings.Split(l[i], " ")
		switch {
		case c[0] == "p":
			c[2] += "0"
		case c[0] == "r" || c[0] == "d":
			c[5] += "0"
		}
		l[i] = strings.ReplaceAll(strings.Join(c, " "), " 00", " 0")
	}
	return []byte(strings.Join(l, "\n"))
}

// Un puesto que ha perdido el disco, u otro que acaba de ocupar el sitio, no tiene las cuentas de las que sale quién
// repasa. Las pide, y uno que mienta con los puntos no lo engaña aunque la raíz de sus pagos sea la buena.
func TestHistoriaDesdeCero(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos, e := b.conHistoria(5)
	buena, err := b.as[7].historia(context.Background(), e)
	if err != nil || buena == nil || buena.Epoca != 0 || len(buena.Puntos) != 5 {
		t.Fatalf("%+v %v", buena, err)
	}
	b.falsear(3, 0) // el primero al que preguntaría el puesto 3
	_, falsas := b.get(3, "/v1/epocas/0/resumen")
	raiz, _ := b.mem.Raiz(context.Background(), 0)
	bien, _, _ := b.as[7].alm.epoca(0)
	if r, err := libro.LeerResumen(falsas); err != nil || r.Raiz() != raiz || r.Puntos != 10*bien.Puntos {
		t.Fatalf("la trampa de la prueba no funciona: %v", err)
	}
	mirar := func(i int, porque string) {
		t.Helper()
		b.as[i].t.Copiar = 0
		b.pasos(1, time.Second)
		h, sabe := b.as[i].historiaSabida(e)
		if !sabe || h == nil || h.Epoca != 0 || fmt.Sprint(h.Puntos) != fmt.Sprint(buena.Puntos) {
			t.Fatalf("%s: %v %+v, debía ser %+v; %+v", porque, sabe, h, buena, b.as[i].Estado().Problemas)
		}
		if s, _, _ := b.as[i].alm.epoca(0); s.Puntos != bien.Puntos {
			t.Fatalf("%s: enseña %d puntos", porque, s.Puntos)
		}
	}
	b.cerrar(2)
	if err := os.RemoveAll(b.as[2].c.Datos); err != nil {
		t.Fatal(err)
	}
	b.abrir(2)
	// Con ellos sale el divisor de la época siguiente: equivocarse aquí sería vetar unas cuentas buenas.
	if n, err := b.as[2].puntosDe(context.Background(), 0); err != nil || n != bien.Puntos {
		t.Fatalf("para la época siguiente usaría %d puntos y son %d (%v)", n, bien.Puntos, err)
	}
	mirar(2, "sin disco")
	b.ocupar(1, "nueva")
	b.anunciar(1)
	mirar(1, "recién sentado")
	// Y con lo que han copiado firman como los demás: hacen falta los seis que quedan.
	b.turnoRepasado(e, nodos)
	for _, i := range []int{0, 7, 8} {
		b.apagado[i].Store(true)
	}
	b.madurar(e)
	b.hastaPagada(e, 200)
	if r := b.iguales(e); r.Recibos != 35 || len(r.Pagos) != 5 || r.Repasos < 60 {
		t.Fatalf("recibos %d, cobran %d, repasos %d", r.Recibos, len(r.Pagos), r.Repasos)
	}
	// Desde fuera tampoco engaña: se avisa de que hay dos versiones y vale la que cuadra con la cadena, se pregunte a quien se pregunte.
	c := b.comprobador(b.srv[3].URL, b.srv[4].URL)
	c.Reglas = b.reglasNuevas()
	if v, err := c.Epoca(context.Background(), e); err != nil || !v.Coincide || len(v.Avisos) != 1 || !strings.Contains(v.Avisos[0], "2 versiones") {
		t.Fatalf("%v %+v", err, v)
	}
}

// Con la misma raíz caben muchas versiones con los puntos cambiados. Si el puesto ya sabe cuál es la buena, haber
// guardado antes otra no lo confunde.
func TestVersionesConLaMismaRaiz(t *testing.T) {
	b := nuevoBanco(t)
	b.conHistoria(3)
	ctx, a := context.Background(), b.as[2]
	raiz, _ := b.mem.Raiz(ctx, 0)
	dicho, hay := a.alm.dicho(0, raiz)
	texto, esta := a.alm.texto(0, dicho[:])
	bien, _, _ := a.alm.epoca(0)
	if !hay || !esta || bien.Puntos == 0 {
		t.Fatal("el puesto debía saber cuál es la buena")
	}
	delante := 0
	for range 12 {
		texto = porDiez(texto)
		r, err := libro.LeerResumen(texto)
		if err != nil || r.Raiz() != raiz {
			t.Fatalf("la trampa de la prueba no funciona: %v", err)
		}
		if err := a.alm.ponerTexto(0, r.Datos, texto); err != nil {
			t.Fatal(err)
		}
		delante += max(0, bytes.Compare(dicho[:], r.Datos[:]))
	}
	if delante == 0 {
		t.Fatal("la prueba no sirve: ninguna versión falsa va por delante de la buena")
	}
	if err := a.apuntarPagada(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := a.alm.epoca(0); s.Puntos != bien.Puntos {
		t.Fatalf("enseña %d puntos y son %d", s.Puntos, bien.Puntos)
	}
}

// Si contestan pocos no se decide nada, y con un empate tampoco: mejor no saberlo que equivocarse.
func TestHistoriaSinBastantesPuestos(t *testing.T) {
	b := nuevoBanco(t)
	_, e := b.conHistoria(3)
	ctx := context.Background()
	b.cerrar(2)
	if err := os.RemoveAll(b.as[2].c.Datos); err != nil {
		t.Fatal(err)
	}
	b.abrir(2)
	for i := 4; i < 9; i++ {
		b.apagado[i].Store(true)
	}
	if h, err := b.as[2].historia(ctx, e); err == nil {
		t.Fatalf("con tres puestos no se puede saber: %+v", h)
	}
	if c, d := b.get(2, fmt.Sprintf("/v1/repasos/%d/0x%040x", func() uint64 { d, _ := b.r.Reglas.Turnos(e); return d }(), 1)); c == 200 {
		t.Fatalf("sin saberlo no se ofrece ningún repaso: %d %s", c, d)
	}
	for i := 4; i < 9; i++ {
		b.apagado[i].Store(i == 8)
		if i%2 == 0 {
			b.falsear(i, 0)
		}
	}
	b.falsear(0, 0) // mienten el 1, el 5 y el 7; dicen la verdad el 2, el 4, el 6 y el 8
	b.apagado[1].Store(true)
	if h, err := b.as[2].historia(ctx, e); err == nil {
		t.Fatalf("tres contra tres no decide nada: %+v", h)
	}
	b.apagado[1].Store(false)
	if h, err := b.as[2].historia(ctx, e); err != nil || len(h.Puntos) != 3 {
		t.Fatalf("cuatro contra tres: %v", err)
	}
}

// Una época sin cerrar de la que depende quién repasa: no se ofrece nada hasta saberlo.
func TestHistoriaSinCerrar(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	b.epoca(1, nodos)
	b.madurar(0)
	b.hastaPagada(0, 60)
	e := uint32(libro.EpocasHistoria + 1) // depende de la época 1, que se podría pagar todavía
	a := b.as[4]
	if _, err := a.historia(context.Background(), e); !errors.Is(err, errSinHistoria) {
		t.Fatalf("%v", err)
	}
	if h, err := a.historiaEstimada(context.Background(), e); err != nil || h == nil || h.Epoca != 0 {
		t.Fatalf("para enseñar cuentas provisionales vale la última que se sabe: %v %+v", err, h)
	}
	desde, _ := b.r.Reglas.Turnos(e)
	b.madurar(1)
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)+20, 0)
	if c, d := b.get(4, fmt.Sprintf("/v1/repasos/%d/%s", desde, sobre.Dir(nodos[0].Dir()))); c != http.StatusTooEarly || !bytes.Contains(d, []byte("sin_historia")) {
		t.Fatalf("%d %s", c, d)
	}
	b.hastaPagada(1, 200)
	if h, err := a.historia(context.Background(), e); err != nil || h.Epoca != 1 {
		t.Fatalf("%v %+v", err, h)
	}
}

// Las épocas en las que nadie trabajó no cambian nada: vale la última pagada, aunque la cadena siga esperando por ellas.
func TestHistoriaTrasUnParon(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	e := uint32(12)
	b.madurar(e - 6)
	b.pasos(20, 2*time.Second)
	b.reloj.en(b.r.Reglas.InicioEpoca(e)-5, 0)
	b.pasos(2, 2*time.Second)
	for i, a := range b.as {
		if h, sabe := a.historiaSabida(e); !sabe || h == nil || h.Epoca != 0 {
			t.Fatalf("puesto %d: %v %+v %+v", i+1, sabe, h, a.Estado().Problemas)
		}
	}
	b.turnoRepasado(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 300)
	if r := b.iguales(e); r.Ref != 0 || r.Repasos == 0 {
		t.Fatalf("historia %d, repasos %d", r.Ref, r.Repasos)
	}
	if v, err := b.comprobador().Epoca(context.Background(), e); err != nil || !v.Coincide {
		t.Fatalf("%v %+v", err, v)
	}
}

// Nunca se ofrece para repasar lo que no cobra: ni lo de la empresa ni lo que cualquiera adivina. Ni a quien se ha ido.
func TestNoSeOfreceLoQueNoCobra(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(4)
	desde, _ := b.r.Reglas.Turnos(e)
	gratis := b.r.Nodo("de la empresa")
	gratis.Cuenta = b.r.Empresa
	b.entregar(gratis.Alta(desde, 4))
	b.entregar(nodos[3].Alta(desde+1, 0)) // tiene historia, pero ya no estará cuando toque repasar
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)-1, 0)
	bueno := b.entregar(nodos[0].Recibo(desde, 1)).ID
	b.entregar(gratis.Recibo(desde, 4))
	b.entregar(redfalsa.Cerrar(nodos[1].K, tipos.TRecibo, nodos[1].Trabajo(desde, 4, func(_ tipos.Ejercicio, j, a int) tipos.Intento {
		return tipos.Intento{F: make([]int32, 40), X: "eog", W: 2000}
	})))
	b.sorteado(desde)
	vistos := map[string]int{}
	b.repasar(desde, nodos, func(o *libro.Objeto, j, a int) (string, tipos.Revision) { vistos[o.ID]++; return deAcuerdo(o, j, a) })
	if len(vistos) != 1 || vistos[bueno] != 2 {
		t.Fatalf("se ofrecen %v; el único que cobra es %s", vistos, bueno)
	}
}

// Una avalancha de identidades nuevas llena su sitio y no el de quien ya trabaja. Tampoco cuela repasos.
func TestAvalanchaDeNuevos(t *testing.T) {
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(_ int, c *Config) { c.Limites.AltasTurno, c.Limites.SinHistoria = 20, 20_000 }
	})
	nodos, e := b.conHistoria(3)
	desde, _ := b.r.Reglas.Turnos(e)
	entran := 0
	var nuevos []*redfalsa.Nodo
	for i := range 40 {
		x := b.r.Nodo(fmt.Sprintf("nuevo%d", i))
		if len(b.entregar(x.Alta(desde, 4)).Acuses) == 9 {
			entran++
			nuevos = append(nuevos, x)
		}
	}
	otro := b.r.Nodo("otro ordenador de quien ya trabaja")
	otro.Cuenta = nodos[0].Cuenta
	if f := b.entregar(otro.Alta(desde, 4)); entran != 20 || len(f.Acuses) != 9 {
		t.Fatalf("entran %d altas nuevas; la de quien ya trabaja lleva %d acuses", entran, len(f.Acuses))
	}
	// Quien ya está apuntado puede cambiar su alta, pero entre todos los nuevos tampoco pasan de un tope.
	cambios := 0
	for i := range uint64(5) {
		for _, x := range nuevos {
			if c, _ := b.post(0, "/v1/objetos", cuerpoSobre{x.Alta(desde+4+i, 3)}, nil); c == 200 {
				cambios++
			}
		}
	}
	if f := b.entregar(nodos[1].Alta(desde+4, 3)); cambios != 20*cambiosPorAlta || len(f.Acuses) != 9 {
		t.Fatalf("entran %d cambios de los nuevos; el de quien ya trabaja lleva %d acuses", cambios, len(f.Acuses))
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)-1, 0)
	bytes, negados := 0, 0
	for _, x := range nuevos {
		s := x.Recibo(desde, 4)
		if c, z := b.post(0, "/v1/objetos", cuerpoSobre{s}, nil); c == 200 {
			bytes += len(s.C) / 4 * 3
		} else if negados++; c != http.StatusTooManyRequests || z.Error != "lleno" {
			t.Fatalf("%d %+v", c, z)
		}
	}
	if bytes > 20_000 || bytes < 10_000 || negados == 0 {
		t.Fatalf("entran %d bytes y se niegan %d", bytes, negados)
	}
	for _, x := range append(nodos, otro) {
		if f := b.entregar(x.Recibo(desde, 4)); len(f.Acuses) != 9 {
			t.Fatalf("quien ya trabaja se queda sin sitio: %d acuses", len(f.Acuses))
		}
	}
	// Con el disco casi lleno ya no entra nada de los nuevos, y lo de quien ya trabaja sigue entrando. También si
	// todavía no se sabe la historia de esa época: basta con que conste en otra.
	for i := range b.as {
		b.as[i].l.MinLibre, b.as[i].l.MinNuevos, b.as[i].l.AltasTurno, b.as[i].l.SinHistoria = 1, 1<<62, 0, 0
		b.as[i].historias.mu.Lock()
		b.as[i].historias.m[e-1] = b.as[i].historias.m[e]
		delete(b.as[i].historias.m, e)
		b.as[i].historias.mu.Unlock()
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde+2)-1, 0)
	if c, z := b.post(0, "/v1/objetos", cuerpoSobre{nuevos[0].Recibo(desde+1, 1)}, nil); c != http.StatusTooManyRequests || z.Error != "lleno" {
		t.Fatalf("%d %+v", c, z)
	}
	if c, z := b.post(0, "/v1/objetos", cuerpoSobre{b.r.Nodo("aún más nuevo").Alta(desde+3, 4)}, nil); c != http.StatusTooManyRequests || z.Error != "lleno" {
		t.Fatalf("%d %+v", c, z)
	}
	tercero := b.r.Nodo("tercer ordenador de quien ya trabaja")
	tercero.Cuenta = nodos[0].Cuenta
	for _, s := range []tipos.Sobre{nodos[0].Recibo(desde+1, 4), tercero.Alta(desde+3, 1)} {
		if f := b.entregar(s); len(f.Acuses) != 9 {
			t.Fatalf("quien ya trabaja se queda sin sitio con el disco justo: %d acuses", len(f.Acuses))
		}
	}
	b.pasos(1, 0)
	b.sorteado(desde)
	o := b.r.Leer(nodos[1].Recibo(desde, 4))
	q := b.r.Sorteado(o)
	if c, z := b.post(0, "/v1/objetos", cuerpoSobre{b.r.Repaso(nuevos[0].K, tipos.TDictamen, o, q.J, q.A, libro.Bien)}, nil); c != http.StatusForbidden || z.Error != "sin_historia" {
		t.Fatalf("%d %+v", c, z)
	}
}

// Lo que puede ocupar en un día quien no tiene historia es lo mismo con el reloj del ensayo y con el definitivo, y en
// ningún perfil es tan poco que no quepa un recibo entero.
func TestSitioParaNuevos(t *testing.T) {
	for nombre, p := range perfil.Perfiles {
		l := LimitesNormales(p)
		if l.SinHistoria < 4*tipos.MaxRecibo || l.AltasTurno < 200 || l.MinNuevos <= l.MinLibre {
			t.Errorf("%s: %+v", nombre, l)
		}
		if turno := int64(p.RondasTurno) * azar.Periodo; turno >= 600 && (l.SinHistoria != turno*(64<<20)/600 || int64(l.AltasTurno) != turno*500/600) {
			t.Errorf("%s, con turnos de %d s: %+v", nombre, turno, l)
		}
	}
}
