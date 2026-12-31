package asiento

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"colmena/interno/azar"
	"colmena/interno/cadena"
	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/perfil"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"

	bolt "go.etcd.io/bbolt"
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

// falsear hace que un puesto enseñe otras cuentas de una época pagada, con los puntos cambiados.
func (b *banco) falsear(i int, e uint32) {
	h := b.as[i].Rutas()
	k := http.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != fmt.Sprintf("/v1/epocas/%d/resumen", e) {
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

// porDiez multiplica por diez todos los puntos de unas cuentas. Los pagos salen iguales.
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
// repasa. Le basta con que las enseñe uno, aunque los demás mientan: solo valen si dan la raíz que está en la cadena.
func TestHistoriaDesdeCero(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos, e := b.conHistoria(5)
	buena, err := b.as[7].historia(context.Background(), e)
	if err != nil || buena == nil || buena.Epoca != 0 || len(buena.Puntos) != 5 {
		t.Fatalf("%+v %v", buena, err)
	}
	for i := range 9 {
		if i != 7 {
			b.falsear(i, 0)
		}
	}
	_, falsas := b.get(3, "/v1/epocas/0/resumen")
	raiz, _ := b.mem.Raiz(context.Background(), 0)
	bien, _, _ := b.as[7].alm.epoca(0)
	if r, err := libro.LeerResumen(falsas); err != nil || r.Raiz() == raiz || r.Puntos != 10*bien.Puntos {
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
	// Desde fuera tampoco engañan: basta con preguntar a uno que diga la verdad.
	c := b.comprobador(b.srv[3].URL, b.srv[4].URL, b.srv[2].URL)
	c.Reglas = b.reglasNuevas()
	if v, err := c.Epoca(context.Background(), e); err != nil || !v.Coincide || len(v.Avisos) != 0 {
		t.Fatalf("%v %+v", err, v)
	}
}

// vaciar quita a un puesto las cuentas de una época pagada y sus trabajos, como si nunca los hubiera visto.
func (b *banco) vaciar(e uint32, puestos ...int) {
	b.t.Helper()
	for _, i := range puestos {
		a := b.as[i]
		if _, err := a.alm.podarParte(e, 1<<20); err != nil {
			b.t.Fatal(err)
		}
		for _, d := range a.alm.datosDe(e) {
			if err := a.alm.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bTextos).Delete(junta(n32(e), d)) }); err != nil {
				b.t.Fatal(err)
			}
		}
		if err := errors.Join(a.alm.cambiarEpoca(e, func(s *estadoEpoca) { *s = estadoEpoca{} }), a.alm.ponerContador("pagadas", uint64(e))); err != nil {
			b.t.Fatal(err)
		}
		a.historias, a.leidos.l = historias{}, nil
	}
}

// Si nadie tiene las cuentas de las que sale quién repasa, basta con que una persona las devuelva: se comprueban con la
// cadena, y las que no son no entran.
func TestCualquieraDevuelveLasCuentas(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(4)
	_, c := b.get(5, "/v1/epocas/0/cola")
	var cola enlace.ConCola
	if err := json.Unmarshal(c, &cola); err != nil || !strings.HasPrefix(cola.Cola, "rv1/cola ") {
		t.Fatalf("%v %s", err, c)
	}
	b.vaciar(0, todos()...)
	a := b.as[4]
	if h, err := a.historia(context.Background(), e); !errors.Is(err, errSinHistoria) {
		t.Fatalf("sin las cuentas no se sabe quién repasa: %+v %v", h, err)
	}
	if n, err := a.puntosDe(context.Background(), 0); err == nil {
		t.Fatalf("ni con qué puntos se pagó, y dice %d", n)
	}
	if s, _, err := a.alm.epoca(0); err != nil || s.Estado != "" {
		t.Fatalf("ha dejado de buscarlas: %+v %v", s, err)
	}
	if h, err := a.historiaEstimada(context.Background(), e); err != nil || h != nil {
		t.Fatalf("%+v %v", h, err)
	}
	for nombre, x := range map[string]string{"otros puntos": string(porDiez([]byte(cola.Cola))), "basura": "hola\n", "nada": ""} {
		if c, z := b.post(4, "/v1/epocas/0/cola", enlace.ConCola{Cola: x}, nil); c != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %+v", nombre, c, z)
		}
	}
	if c, z := b.post(4, "/v1/epocas/1/cola", cola, nil); c != http.StatusUnprocessableEntity {
		t.Errorf("de otra época: %d %+v", c, z)
	}
	if c, z := b.post(4, "/v1/epocas/0/cola", cola, nil); c != 200 {
		t.Fatalf("%d %+v", c, z)
	}
	// Con que la tenga uno la tienen todos, y con ella se repasa, se cierra la época siguiente y se cobra.
	b.pasos(3, 2*time.Second)
	b.turnoRepasado(e, nodos)
	b.madurar(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if r.Ref != 0 || r.Perdida || r.Repasos == 0 || len(r.Pagos) != 4 {
		t.Fatalf("%+v", r)
	}
	for i := range 9 {
		if _, d := b.get(i, "/v1/colas"); !strings.Contains(string(d), "[0,") {
			t.Errorf("el puesto %d enseña %s", i+1, d)
		}
	}
	var otra map[string]bool
	if c, _ := b.post(4, "/v1/epocas/0/cola", cola, &otra); c != 200 || otra["nuevo"] {
		t.Fatalf("la segunda vez no hace falta: %d %v", c, otra)
	}
}

// Si a los 12 DIA no las ha devuelto nadie, la red sigue sin ellas y lo dice: no repasa nadie y solo cuenta lo que digan los
// árbitros. Si aparecen más tarde, valen desde entonces.
func TestCuentasPerdidasParaSiempre(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(4)
	_, c := b.get(5, "/v1/epocas/0/cola")
	b.vaciar(0, todos()...)
	desde, hasta := b.r.Reglas.Turnos(e)
	for x := desde; x < hasta; x++ {
		b.reloj.en(b.r.Reglas.InicioTurno(x+1)-1, 0)
		for _, n := range nodos {
			b.entregar(n.Recibo(x, 1))
		}
		b.sorteado(x)
		for _, n := range nodos[1:] { // del primero no dice nada ningún árbitro
			b.confirmar(n.Recibo(x, 1))
		}
	}
	b.madurar(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if r.Ref != 0 || !r.Perdida || r.Repasos != 0 || len(r.Pagos) != 3 {
		t.Fatalf("ref %d, perdida %v, repasos %d, cobran %d", r.Ref, r.Perdida, r.Repasos, len(r.Pagos))
	}
	v, err := b.comprobador().Epoca(context.Background(), e)
	if err != nil || !v.Coincide {
		t.Fatalf("%v %+v", err, v)
	}
	// Alguien vuelve de vacaciones con ellas. Lo pagado no cambia, y desde fuera sigue saliendo lo mismo.
	var cola enlace.ConCola
	json.Unmarshal(c, &cola)
	if c, z := b.post(6, "/v1/epocas/0/cola", cola, nil); c != 200 {
		t.Fatalf("%d %+v", c, z)
	}
	if _, d := b.get(6, "/v1/colas"); !strings.Contains(string(d), "[0,") {
		t.Fatalf("no las ha apuntado: %s", d)
	}
	b.pasos(3, time.Minute)
	if h, err := b.as[2].historia(context.Background(), e+1); err != nil || h == nil || h.Perdida || len(h.Puntos) != 4 {
		t.Fatalf("%v %+v", err, h)
	}
	if v, err := b.comprobador().Epoca(context.Background(), e); err != nil || !v.Coincide {
		t.Fatalf("%v %+v", err, v)
	}
}

// No se dan por perdidas de golpe ni sin preguntar a bastantes, tampoco si a todos se les ha estropeado el disco a la vez.
func TestNoSePierdenDeGolpe(t *testing.T) {
	b := nuevoBanco(t)
	b.conHistoria(3)
	b.vaciar(0, todos()...)
	for _, a := range b.as {
		a.alm.cambiarEpoca(0, func(s *estadoEpoca) { s.Estado, s.Datos = ePagada, strings.Repeat("ab", 32) })
	}
	a, ctx, dia := b.as[2], context.Background(), time.Duration(b.r.Red.Perfil.Dia)*time.Second
	mirar := func(cuando string, quiero error) {
		t.Helper()
		if _, err := a.cuentasPagadas(ctx, 0); !errors.Is(err, quiero) {
			t.Fatalf("%s: %v", cuando, err)
		}
	}
	mirar("al momento", errSinHistoria)
	b.reloj.mas(11 * dia)
	mirar("a los 11 DIA", errSinHistoria)
	b.reloj.mas(2 * dia)
	for i := 4; i < 9; i++ {
		b.apagado[i].Store(true)
	}
	mirar("a los 13 DIA, con pocos", errSinHistoria)
	b.apagado[4].Store(false)
	b.apagado[5].Store(false)
	mirar("a los 13 DIA, con seis", errPerdidas)
}

// conRaiz es una cadena en la que todas las épocas están pagadas con unas cuentas que no tiene nadie.
type conRaiz struct{ cadena.Cadena }

func (conRaiz) Raiz(context.Context, uint32) ([32]byte, error) { return [32]byte{1}, nil }

// Si faltan las cuentas de varias épocas, el plazo corre a la vez para todas: son 12 DIA en total y no 12 por cada una. Si no, tras perderlo todo se
// tardaría meses en volver a pagar.
func TestVariasPerdidasALaVez(t *testing.T) {
	b := nuevoBanco(t)
	b.conHistoria(3)
	b.vaciar(0, todos()...)
	a, ctx, dia := b.as[2], context.Background(), time.Duration(b.r.Red.Perfil.Dia)*time.Second
	a.c.Cadena = conRaiz{a.c.Cadena}
	a.alm.ponerContador("pagadas", 0)
	if err := a.pagadas(ctx, foto{proxima: 4}); !errors.Is(err, errNoAparecen) {
		t.Fatalf("al momento: %v", err)
	}
	b.reloj.mas(12*dia + time.Second)
	if err := a.pagadas(ctx, foto{proxima: 4}); err != nil {
		t.Fatalf("a los 12 DIA: %v", err)
	}
	for e := range uint32(4) {
		if s, _, err := a.alm.epoca(e); err != nil || s.Estado != ePagada || s.Motivo != "sus cuentas no las conserva nadie" {
			t.Fatalf("época %d: %+v %v", e, s, err)
		}
	}
}

// Si contestan pocos no se decide nada: mejor no saberlo que equivocarse.
func TestHistoriaSinBastantesPuestos(t *testing.T) {
	b := nuevoBanco(t)
	_, e := b.conHistoria(3)
	ctx := context.Background()
	b.vaciar(0, 2)
	for i := 4; i < 9; i++ {
		b.apagado[i].Store(true)
	}
	for _, i := range []int{0, 1, 3} {
		b.vaciar(0, i)
	}
	b.as[2].historia(ctx, e)
	b.reloj.mas(13 * time.Duration(b.r.Red.Perfil.Dia) * time.Second)
	if h, err := b.as[2].historia(ctx, e); !errors.Is(err, errSinHistoria) {
		t.Fatalf("con cuatro puestos no se pueden dar por perdidas: %+v %v", h, err)
	}
	if s, _, err := b.as[2].alm.epoca(0); err != nil || s.Estado != "" {
		t.Fatalf("con cuatro puestos ha dejado de buscarlas: %+v %v", s, err)
	}
	if c, d := b.get(2, fmt.Sprintf("/v1/repasos/%d/0x%040x", func() uint64 { d, _ := b.r.Reglas.Turnos(e); return d }(), 1)); c == 200 {
		t.Fatalf("sin saberlo no se ofrece ningún repaso: %d %s", c, d)
	}
	b.apagado[4].Store(false)
	if h, err := b.as[2].historia(ctx, e); err != nil || h.Perdida || len(h.Puntos) != 3 {
		t.Fatalf("basta con que las enseñe uno: %+v %v", h, err)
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

// Las épocas en las que nadie trabajó se cierran, pero no cambian la historia: vale la última que pagó a alguien.
func TestHistoriaTrasUnParon(t *testing.T) {
	b := nuevoBanco(t)
	nodos := b.conMonedas(3)
	e := uint32(12)
	for k := uint32(1); k <= e-libro.EpocasHistoria; k++ {
		b.madurar(k)
		b.alDia(k + 1)
	}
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
			bytes += len(s.C)/4*3 + porGuardado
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
	// Los repasos de quien no está ni apuntado tampoco gastan el último sitio: se inventan sin trabajar.
	if c, z := b.post(0, "/v1/objetos", cuerpoSobre{b.r.Repaso(b.r.Nodo("nadie").K, tipos.TDictamen, o, q.J, q.A, libro.Bien)}, nil); c != http.StatusTooManyRequests || z.Error != "lleno" {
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

// Las primeras seis semanas de una red todos los ordenadores son nuevos. Una avalancha no puede llenar en medio día el disco de un servidor pequeño: tiene que dar tiempo a poner uno mayor.
func TestUnaAvalanchaNoLlenaElDiscoEnUnDia(t *testing.T) {
	b := nuevoBanco(t)
	a, p := b.as[0], perfil.Perfiles["definitivo"]
	a.c.Red.Perfil.Dia, a.c.Red.Perfil.RondasTurno, a.l = p.Dia, p.RondasTurno, LimitesNormales(p)
	const GB = int64(1 << 30)
	dura := func(libre int64, puestos int) (dias int) {
		a.vecMu.Lock()
		clear(a.vecinos)
		for i := 1; i < puestos; i++ {
			a.vecinos[i] = nil
		}
		a.vecMu.Unlock()
		for ; libre >= int64(a.l.MinNuevos) && dias < 1000; dias++ {
			a.disco.libre.Store(libre)
			libre -= a.topeNuevos() * int64(puestos) * 144
		}
		return dias
	}
	if d := dura(19*GB, 3); d < 15 {
		t.Errorf("un servidor de 25 GB con tres puestos se llena en %d días", d)
	}
	if d := dura(19*GB, 1); d < 15 {
		t.Errorf("con uno solo, en %d", d)
	}
	if d := dura(380*GB, 3); d < 15 {
		t.Errorf("uno de 400 GB, en %d", d)
	}
	for libre, quiero := range map[int64]int64{0: a.l.SinHistoria, 2000 * GB: a.l.SinHistoria, 5 * GB: tipos.MaxRecibo + porGuardado, GB: tipos.MaxRecibo + porGuardado} {
		if a.disco.libre.Store(libre); a.topeNuevos() != quiero {
			t.Errorf("con %d bytes libres deja %d por turno", libre, a.topeNuevos())
		}
	}
	a.l.SinHistoria = 0
	if a.topeNuevos() != 0 {
		t.Error("sin tope, pone uno")
	}
	// Y cuando no cabe más lo dice, y se le olvida al rato.
	c := nuevoBanco(t)
	nodos := c.nodos(2)
	desde, _ := c.r.Reglas.Turnos(0)
	x := c.as[0]
	x.l.MinLibre, x.l.MinNuevos, x.l.SinHistoria = 1, 0, 64<<20
	x.disco.cuando.Store(1 << 62) // que no lo mida: el disco de esta prueba es de mentira
	x.disco.libre.Store(1)
	c.reloj.en(c.r.Reglas.InicioTurno(desde+1)-1, 0)
	x.cuotas.deja(desde, "sin historia", tipos.MaxRecibo, 0)
	x.cuotas.deja(desde, "sin historia", tipos.MaxRecibo, 1<<40)
	if n, z := c.post(0, "/v1/objetos", cuerpoSobre{nodos[0].Recibo(desde, 1)}, nil); n != http.StatusTooManyRequests || z.Error != "lleno" {
		t.Fatalf("%d %+v", n, z)
	}
	dice := func() bool { return strings.Contains(string(js(x.Estado().Problemas)), "hace falta un disco mayor") }
	if !dice() {
		t.Error("no avisa de que no cabe: ", string(js(x.Estado().Problemas)))
	}
	c.reloj.en(c.r.Reglas.InicioTurno(desde+10), 0)
	x.disco.cuando.Store(0)
	x.hayDisco(true)
	if dice() {
		t.Error("lo sigue diciendo cuando ya ha pasado")
	}
}

// Las altas se guardan siempre y se tienen en la memoria. Una avalancha no puede llenar con ellas la de un servidor pequeño, que ya no podría volver a arrancar: llegadas a su parte entran despacio, y las de quien
// ya trabaja tienen otro sitio.
func TestLasAltasNoLlenanLaMemoria(t *testing.T) {
	const caben = 30
	b := nuevoBanco(t, func(_ *redfalsa.Opciones, b *banco) {
		b.conf = func(_ int, c *Config) { c.Memoria = 16 * memoriaPorAlta * caben }
	})
	desde, _ := b.r.Reglas.Turnos(0)
	entran := func(que string, turno uint64) (n int) {
		for i := range 40 {
			if c, _ := b.post(0, "/v1/objetos", cuerpoSobre{b.r.Nodo(fmt.Sprint(que, i)).Alta(turno, 4)}, nil); c == http.StatusOK {
				n++
			}
		}
		return n
	}
	a := b.as[0]
	normal := int64(a.l.AltasTurno)
	avisa := func() bool { return strings.Contains(string(js(a.Estado().Problemas)), "hace falta más memoria") }
	antes := func(turno uint64) { b.reloj.en(b.r.Reglas.InicioTurno(turno)-libro.MargenAlta-1, 0) }
	antes(desde + 1)
	if n := a.topeAltas(false); n != normal || avisa() {
		t.Error("sin altas ya van despacio: ", n)
	}
	for i := range caben { // las que cuentan son las que tienen los seis acuses: las demás no están en la memoria
		if f := b.entregar(b.r.Nodo(fmt.Sprint("uno", i)).Alta(desde+1, 4)); len(f.Acuses) != 9 {
			t.Fatalf("la %d no entra: %d acuses", i, len(f.Acuses))
		}
	}
	antes(desde + 20)
	if n, m := entran("dos", desde+20), entran("uno", desde+20); n != 1 || m != cambiosPorAlta || !avisa() {
		t.Errorf("con su parte llena entran en un turno %d nuevas y %d cambios, y avisa: %v", n, m, avisa())
	}
	if n := a.topeAltas(true); n != normal*altasDeSobra {
		t.Error("lo que llena la gente nueva frena a quien ya trabaja: ", n)
	}
	// Cuanto menos sitio queda, menos entran; y nunca 0, que sería no poner tope.
	mitad := func(m int64) int64 { a.c.Memoria = m; return a.topeAltas(false) }
	const mucha = 16 * memoriaPorAlta
	turnos := diasDeAltas * b.r.Red.Perfil.Dia / (int64(b.r.Red.Perfil.RondasTurno) * azar.Periodo)
	n := int64(a.altas.Cuantas())
	if x := mitad(mucha * n); x != max(1, n/turnos/(1+cambiosPorAlta)) || mitad(mucha*n/2) != 1 || mitad(mucha*n/10) != 1 || mitad(mucha*n+mucha) != normal {
		t.Errorf("con %d altas entran %d, %d y %d", n, x, mitad(mucha*n/2), mitad(mucha*n+mucha))
	}
	if a.c.Memoria = mucha * n / 2; a.topeAltas(true) >= normal*altasDeSobra {
		t.Error("quien ha cobrado una vez puede mandar altas sin tope")
	}
	if a.c.Memoria = mucha*n + mucha; a.topeAltas(false) != normal || avisa() {
		t.Error("ya hay sitio otra vez y lo sigue diciendo")
	}
	a.c.Memoria = mucha * n * 2
	a.vecMu.Lock()
	a.vecinos[4], a.vecinos[7] = nil, nil
	a.vecMu.Unlock()
	if a.topeAltas(false) == normal {
		t.Error("no cuenta que los tres puestos comparten la memoria")
	}
	if a.c.Memoria = 0; a.topeAltas(false) != normal {
		t.Error("sin saber la memoria, van despacio")
	}
}

// Las cuentas de una semana se hacen con todos sus trabajos en la memoria. Si llega más gente de la que aguanta el servidor, se rechazan los que sobran y se dice, en vez de caerse una y otra vez. A quien ya trabaja no se
// le rechaza nada.
func TestLosTrabajosCabenEnLaMemoria(t *testing.T) {
	b := nuevoBanco(t)
	nodos, e := b.conHistoria(3)
	desde, _ := b.r.Reglas.Turnos(e)
	alDia := b.r.Red.Perfil.Dia / (int64(b.r.Red.Perfil.RondasTurno) * azar.Periodo)
	var nuevos []*redfalsa.Nodo
	for i := range 12 {
		x := b.r.Nodo(fmt.Sprint("nuevo", i))
		if f := b.entregar(x.Alta(desde, 4)); len(f.Acuses) != 9 {
			t.Fatalf("el alta %d no entra", i)
		}
		nuevos = append(nuevos, x)
	}
	a := b.as[0]
	conSitioPara := func(n int64) int64 { // deja sitio en la memoria para que cada día entren n por turno
		a.c.Memoria = (a.alm.cuantosFinales(e) + int64(a.altas.Cuantas())/2 + n*alDia) * memoriaPorTrabajo / (tipos.NumPuestos / 3)
		return a.topeTrabajos(e)
	}
	avisa := func() bool { return strings.Contains(string(js(a.Estado().Problemas)), "hace falta más memoria") }
	if n := conSitioPara(5); n != 5 || avisa() {
		t.Fatalf("caben 5 por turno y sale %d", n)
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)-1, 0)
	entran := 0
	for _, x := range nuevos {
		if c, z := b.post(0, "/v1/objetos", cuerpoSobre{x.Recibo(desde, 1)}, nil); c == http.StatusOK {
			entran++
		} else if c != http.StatusTooManyRequests || z.Error != "lleno" {
			t.Fatalf("%d %+v", c, z)
		}
	}
	if entran != 5 || !avisa() {
		t.Errorf("caben 5 por turno y entran %d; avisa: %v", entran, avisa())
	}
	for _, x := range nodos {
		if c, z := b.post(0, "/v1/objetos", cuerpoSobre{x.Recibo(desde, 1)}, nil); c != http.StatusOK {
			t.Fatalf("a quien ya trabaja se le rechaza: %d %+v", c, z)
		}
	}
	// Cuando deja de pasar, deja de decirse.
	a.l.MinLibre = 1
	b.reloj.en(b.r.Reglas.InicioTurno(desde+9), 0)
	if a.disco.cuando.Store(0); a.hayDisco(false) != nil || avisa() {
		t.Error("ya no se rechaza nada y lo sigue diciendo: ", string(js(a.Estado().Problemas)))
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde+1)-1, 0)
	// Los que ya están cuentan: cada vez entran menos, y nunca 0, que sería no poner tope.
	antes := a.alm.cuantosFinales(e)
	for _, x := range nodos {
		b.entregar(x.Recibo(desde, 1))
	}
	if n := a.alm.cuantosFinales(e); n != antes+int64(len(nodos)) {
		t.Errorf("había %d, llegan %d y dice que hay %d", antes, len(nodos), n)
	}
	if a.c.Memoria = memoriaPorTrabajo; a.topeTrabajos(e) != 1 {
		t.Error("sin sitio, el tope es ", a.topeTrabajos(e))
	}
	if a.c.Memoria = 0; a.topeTrabajos(e) != 0 {
		t.Error("sin saber la memoria hay tope")
	}
}

// Si las altas guardadas ya no caben en la memoria, el servidor arranca igual con las que caben y sigue dando acuses. Lo que no hace es firmar cuentas ni frenar las de otros: le saldrían mal.
func TestUnServidorConDemasiadasAltasArranca(t *testing.T) {
	const caben = 10
	b := nuevoBanco(t)
	desde, _ := b.r.Reglas.Turnos(0)
	for i := range caben * 2 {
		b.entregar(b.r.Nodo(fmt.Sprint(i)).Alta(desde, 4))
	}
	otra := func(memoria int64) *Asiento {
		b.cerrar(0)
		b.conf = func(i int, c *Config) { c.Memoria = memoria }
		b.abrir(0)
		return b.as[0]
	}
	todas := func(a *Asiento) error { return a.puedeFirmar(0) }
	if a := otra(2 * 3 * memoriaPorAlta * caben * 2); a.altas.Cuantas() != caben*2 || todas(a) != nil {
		t.Fatalf("caben las %d y carga %d: %v", caben*2, a.altas.Cuantas(), todas(a))
	}
	a := otra(2 * 3 * memoriaPorAlta * caben)
	if a.altas.Cuantas() != caben || todas(a) == nil || !strings.Contains(string(js(a.Estado().Problemas)), "no caben 10 altas") {
		t.Fatalf("carga %d y firma cuentas: %v. %s", a.altas.Cuantas(), todas(a) == nil, js(a.Estado().Problemas))
	}
	if err := a.puedeFirmar(b.reloj.ahora().UnixMilli()); err != nil {
		t.Fatal("ya no da acuses: ", err)
	}
	if a := otra(0); a.altas.Cuantas() != caben*2 || todas(a) != nil {
		t.Fatal("con más memoria no vuelve a tenerlas todas")
	}
}

// De un ordenador que se enciende y se apaga cada día queda en la memoria lo que hace falta para las semanas que siguen aquí, y no todas las altas de su vida.
func TestLasAltasViejasNoOcupanMemoria(t *testing.T) {
	b := nuevoBanco(t)
	a, x := b.as[0], b.r.Nodo("uno")
	desde, hasta := b.r.Reglas.Turnos(0)
	for i := range uint64(6) {
		b.reloj.en(b.r.Reglas.InicioTurno(desde+i)-libro.MargenAlta-1, 0)
		b.entregar(x.Alta(desde+i, 1+int(i)))
	}
	b.reloj.en(b.r.Reglas.InicioTurno(hasta+1)-libro.MargenAlta-1, 0)
	b.entregar(x.Alta(hasta+1, 9))
	otra := func() *Asiento { b.cerrar(0); b.abrir(0); return b.as[0] }
	if a = otra(); a.altas.Cuantas() != 7 {
		t.Fatalf("la semana sigue aquí y ya faltan altas suyas: %d", a.altas.Cuantas())
	}
	antes, _ := a.misFinales(1)
	if err := a.alm.cambiarEpoca(0, func(s *estadoEpoca) { s.Borrada = true }); err != nil {
		t.Fatal(err)
	}
	a = otra()
	if ahora, _ := a.misFinales(1); a.altas.Cuantas() != 2 || fmt.Sprint(antes) != fmt.Sprint(ahora) {
		t.Fatalf("quedan %d altas en la memoria; para la semana siguiente hacen falta %v y hay %v", a.altas.Cuantas(), antes, ahora)
	}
	// Y las del disco, que son todas, no cuentan como que no caben: en una red con años serían muchas más.
	b.conf = func(_ int, c *Config) { c.Memoria = 2 * 3 * memoriaPorAlta * 3 }
	if a = otra(); a.altasQueCaben() != 3 || a.altas.Cuantas() != 2 || a.faltanAltas() {
		t.Fatalf("caben %d, hacen falta 2 y carga %d; dice que faltan: %v", a.altasQueCaben(), a.altas.Cuantas(), a.faltanAltas())
	}
}
