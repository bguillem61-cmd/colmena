package asiento

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"colmena/interno/libro"
	"colmena/interno/libro/redfalsa"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// reglasPropias da a cada puesto las suyas, como en la red de verdad: lo que sabe uno no lo sabe otro.
func reglasPropias(_ *redfalsa.Opciones, b *banco) {
	b.conf = func(i int, c *Config) { c.Reglas = b.reglasNuevas() }
}

func (b *banco) reglasNuevas() *libro.Reglas {
	red := b.r.Red
	red.Puertas = []string{b.srv[0].URL} // el sitio donde se encuentran quienes no se conocen: una puerta
	g, _, err := libro.Cargar(red, b.r.FCampana, b.r.FManifiesto, b.r.FBanco)
	if err != nil {
		b.t.Fatal(err)
	}
	return g
}

// ocupar pone a otra cuenta en un puesto, como haría el contrato, y arranca su programa con el disco vacío.
// Devuelve la clave de quien estaba.
func (b *banco) ocupar(i int, nombre string) *ecdsa.PrivateKey {
	b.t.Helper()
	k := redfalsa.Clave(nombre)
	if err := b.mem.Sentar(context.Background(), i, redfalsa.Dir(k)); err != nil {
		b.t.Fatal(err)
	}
	if b.mano[i].Load() != nil {
		b.cerrar(i)
	}
	antes, conf := b.r.Puestos[i], b.conf
	b.r.Puestos[i] = k
	b.conf = func(j int, c *Config) {
		if conf != nil {
			conf(j, c)
		}
		c.Datos = filepath.Join(b.dir, fmt.Sprintf("puesto%d-%s", j+1, nombre))
	}
	b.abrir(i)
	b.conf = conf
	b.apagado[i].Store(false)
	return antes
}

func (b *banco) anunciar(i int) {
	b.t.Helper()
	if _, _, err := b.as[i].sil.Anunciar(context.Background(), b.r.Puestos[i], i, b.srv[i].URL); err != nil {
		b.t.Fatal(err)
	}
}

func (b *banco) firmaDe(k *ecdsa.PrivateKey, f tipos.Final, ms int64) tipos.Sobre {
	return redfalsa.Cerrar(k, tipos.TAcuse, tipos.Acuse{V: 1, Red: b.r.Red.Contratos.Liquidador, T: f.T, ID: f.ID, Ms: ms})
}

// final pregunta a un puesto si tiene algo como final y con cuántos acuses.
func (b *banco) final(i int, id string) (bool, int) {
	g, err := b.as[i].alm.registro(id)
	if err != nil {
		return false, 0
	}
	return g.Final, len(g.Acuses)
}

// Un puesto cambia de manos en mitad de una época. El nuevo no firma nada hasta copiar lo que hay; después
// trabaja como los demás, la época se paga entera y cualquiera saca las mismas cuentas desde cero.
func TestPuestoCambiaEnMediaEpoca(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	g := b.r.Reglas
	ctx := context.Background()
	nodos := b.nodos(4)
	desde, hasta := g.Turnos(0)
	medio := desde + 3
	var antes []string
	for x := desde; x < medio; x++ {
		antes = append(antes, b.turno(x, nodos, 1)...)
	}
	b.reloj.en(g.InicioTurno(medio)+4, 0)
	viejo := b.ocupar(4, "nueva")
	b.anunciar(4)
	corte := b.reloj.ahora().Unix()
	b.reloj.mas(time.Second)

	// Recién sentado: dice quién es y dónde está, pero todavía no firma.
	s := nodos[0].Recibo(medio, 1)
	if c, e := b.post(4, "/v1/objetos", cuerpoSobre{s}, nil); c != 503 || e.Error != "preparando" {
		t.Fatalf("sin copiar no puede firmar: %d %s", c, e.Error)
	}
	if c, d := b.get(0, "/v1/sillas"); c != 200 || !strings.Contains(string(d), sobre.Dir(redfalsa.Dir(redfalsa.Clave("nueva")))) {
		t.Fatalf("su anuncio no ha llegado a los demás: %d %s", c, d)
	}
	b.pasos(2, time.Second)
	for _, id := range antes {
		if ok, _ := b.final(4, id); !ok {
			t.Fatal("firma sin haber copiado lo que ya era final")
		}
	}
	x := b.acuses(s, 4)
	if len(x.Acuses) != 1 {
		t.Fatal("ya con todo copiado, firma")
	}
	if a, err := b.as[0].r.LeerAcuse(x.Acuses[0]); err != nil || a.Puesto != 4 || a.Quien != redfalsa.Dir(redfalsa.Clave("nueva")) {
		t.Fatal(err)
	}
	for x := medio; x < hasta; x++ {
		b.turno(x, nodos, 1)
	}

	// Quien dejó el puesto intenta seguir contando: con la hora de ahora, y con una de cuando lo tenía.
	r := nodos[1].Recibo(hasta-1, 1)
	otro := b.r.Final(r, g.InicioTurno(hasta)*1000-500, 0, 1, 2, 3, 5)
	for _, ms := range []int64{g.InicioTurno(hasta)*1000 - 500, corte*1000 - 1, corte * 1000} {
		f := otro
		f.Acuses = append(f.Acuses[:5:5], b.firmaDe(viejo, f, ms))
		if _, err := b.as[6].r.Comprobar(libro.Pieza{Final: f, Sobre: r}); err == nil {
			t.Fatalf("cinco acuses y uno de quien ya no está no hacen seis (%d)", ms)
		}
	}
	f := otro
	f.Acuses = append(f.Acuses[:5:5], b.firmaDe(b.r.Puestos[4], f, g.InicioTurno(hasta)*1000-500))
	if _, err := b.as[6].r.Comprobar(libro.Pieza{Final: f, Sobre: r}); err != nil {
		t.Fatal("con el de quien sí está, sí:", err)
	}
	b.madurar(0)
	b.hastaPagada(0, 60)
	if r := b.iguales(0); r.Recibos != 28 || len(r.Pagos) != 4 {
		t.Fatalf("recibos %d, pagos %d", r.Recibos, len(r.Pagos))
	}
	// Desde cero, sin saber nada: la historia la lee en la cadena.
	c := b.comprobador()
	if c.Reglas = b.reglasNuevas(); c.Reglas.Sillas().Numero() != 9 {
		t.Fatal("debía empezar conociendo solo red.json")
	}
	if r, err := c.Epoca(ctx, 0); err != nil || !r.Coincide || r.Estado != CompPagada {
		t.Fatalf("%v %+v", err, r)
	}
	if c.Reglas.Sillas().Numero() != 10 {
		t.Fatal("no ha leído los cambios")
	}
}

// Quien ocupa un puesto dos meses después de que se fuera su dueño compara con los demás todas las semanas que hay sin pagar. Los que ya no existen no rechazan: no contestan. Se espera a cada uno una vez, no
// una por semana.
func TestLosMudosNoRetrasanAlNuevo(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	b.conf = func(_ int, c *Config) { c.Tiempos.Firmar, c.Tiempos.Peticion = time.Second, time.Second }
	nodos := b.nodos(3)
	b.epoca(0, nodos)
	desde, _ := b.r.Reglas.Turnos(9)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+2, 0)
	for _, i := range []int{6, 7, 8} {
		b.mudo[i].Store(true)
	}
	b.ocupar(2, "nueva")
	b.anunciar(2)
	antes := b.esperan[7].Load()
	f, err := b.as[2].mirarCadena(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := b.as[2].preparar(t.Context(), f); err != nil || !b.as[2].lista.Load() {
		t.Fatalf("no se ha puesto al día: %v %s", err, js(b.as[2].Estado().Problemas))
	}
	if n := b.esperan[7].Load() - antes; n > 4 {
		t.Errorf("a uno que no contesta se le ha esperado %d veces", n)
	}
	// A quien se le acaba el tiempo a él no le han dejado de contestar los demás.
	b.reloj.mas(time.Duration(b.r.Red.Perfil.Dia) * time.Second)
	c, fin := context.WithTimeout(t.Context(), time.Nanosecond)
	b.as[2].copiarEpoca(c, 0)
	fin()
	if n := b.as[2].copiarEpoca(t.Context(), 0); n != 5 {
		t.Errorf("contestan cinco y cuenta %d", n)
	}
	// Y si vuelve, se le vuelve a preguntar enseguida.
	for _, i := range []int{6, 7, 8} {
		b.mudo[i].Store(false)
	}
	b.reloj.mas(time.Duration(b.r.Red.Perfil.Dia) * time.Second)
	if n := b.as[2].copiarEpoca(t.Context(), 0); n != 8 {
		t.Errorf("han vuelto todos y contestan %d", n)
	}
}

// Con menos de otros cinco puestos contestando, el recién sentado no puede saber si le falta algo: no firma.
func TestPuestoNuevoEsperaALosDemas(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(3)
	desde, _ := b.r.Reglas.Turnos(0)
	b.turno(desde, nodos, 1)
	b.ocupar(2, "nueva")
	b.anunciar(2)
	for _, i := range []int{5, 6, 7, 8} {
		b.apagado[i].Store(true)
	}
	b.reloj.en(b.r.Reglas.InicioTurno(desde+2)+2, 0)
	b.pasos(3, time.Second)
	s := nodos[0].Recibo(desde+2, 1)
	if c, e := b.post(2, "/v1/objetos", cuerpoSobre{s}, nil); c != 503 || e.Error != "preparando" {
		t.Fatalf("%d %s", c, e.Error)
	}
	if l := js(b.as[2].Estado().Problemas); !strings.Contains(string(l), "aún no puedo firmar") {
		t.Fatalf("debe decir por qué no firma: %s", l)
	}
	b.apagado[5].Store(false)
	b.pasos(3, time.Second)
	if f := b.acuses(s, 2); len(f.Acuses) != 1 {
		t.Fatal("con cinco de los otros ya puede")
	}
	// Y no lo repite al arrancar otra vez, aunque los demás no estén.
	b.cerrar(2)
	datos, conf := b.as[2].c.Datos, b.conf
	b.conf = func(i int, c *Config) { conf(i, c); c.Datos = datos }
	b.apagado[5].Store(true)
	b.abrir(2)
	if f := b.acuses(nodos[1].Recibo(desde+2, 1), 2); len(f.Acuses) != 1 {
		t.Fatal("ya estaba preparado")
	}
}

// Un acuse con una hora imposible no puede quitar el sitio a uno bueno del mismo puesto. Si pudiera, quien
// tiene o tuvo una silla borraría el trabajo de cualquiera.
func TestAcuseImposibleNoBorraTrabajo(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(3)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	s := nodos[0].Recibo(desde, 1)
	f := b.acuses(s, todos()...)
	f.Acuses = f.Acuses[:6] // justo seis
	for i := range b.as {
		if c, e := b.post(i, "/v1/finales", f, nil); c != 200 {
			t.Fatalf("%d %s", c, e.Error)
		}
	}
	malo := f
	for _, k := range todos() {
		for _, ms := range []int64{1, g.InicioEpoca(0) * 1000, g.InicioTurno(desde)*1000 - libro.Adelanto - 1, g.LimiteRecibo(desde)*1000 + 1} {
			if ms == g.InicioEpoca(0)*1000 && g.InicioEpoca(0) >= g.InicioTurno(desde) {
				ms -= libro.Adelanto + 1
			}
			malo.Acuses = append(malo.Acuses[:6:6], b.firmaDe(b.r.Puestos[k], f, ms))
			for i := range b.as {
				if c, e := b.post(i, "/v1/finales", malo, nil); c != 200 {
					t.Fatalf("el resto de la entrega es buena: %d %s", c, e.Error)
				}
			}
		}
	}
	for i := range b.as {
		if ok, n := b.final(i, f.ID); !ok || n < 6 || n > 7 { // los seis y, si le falta, el suyo
			t.Fatalf("el puesto %d lo ha perdido: final %v con %d acuses", i+1, ok, n)
		}
	}
	// Tampoco sirve para quien baja la pieza de un puesto que le añade basura.
	if _, err := g.Comprobar(libro.Pieza{Final: malo, Sobre: s}); err != nil {
		t.Fatal(err)
	}
}

// Un puesto se entera tarde de que otro ha cambiado de manos: lo que aceptó mientras tanto del dueño
// anterior deja de contar, y lo que se queda sin seis deja de ser final.
func TestSeEnteraTardeDelCambio(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(3)
	g := b.r.Reglas
	desde, _ := g.Turnos(0)
	b.reloj.en(g.InicioTurno(desde)+3, 0)
	viejo := b.ocupar(8, "nueva")
	b.reloj.en(g.InicioTurno(desde+1)-1, 0)
	f := b.acuses(nodos[0].Recibo(desde, 1), 0, 1, 2, 3, 4)
	f.Acuses = append(f.Acuses, b.firmaDe(viejo, f, b.reloj.ahora().UnixMilli()))
	if b.as[0].r.Sillas().Numero() != 9 || b.as[8].r.Sillas().Numero() != 10 {
		t.Fatal("el puesto 1 aún no lo sabe y el nuevo sí")
	}
	if c, _ := b.post(0, "/v1/finales", f, nil); c != 200 {
		t.Fatal("con lo que sabe, son seis")
	}
	if ok, _ := b.final(0, f.ID); !ok {
		t.Fatal("para él es final")
	}
	if c, _ := b.post(8, "/v1/finales", f, nil); c == 200 {
		t.Fatal("quien lo sabe no lo acepta")
	}
	b.as[0].Paso(context.Background())
	if ok, n := b.final(0, f.ID); ok || n != 5 {
		t.Fatalf("al enterarse debe quitarlo: final %v con %d", ok, n)
	}
	ids, _ := b.as[0].alm.lista(bFinales, 0, 0, 1000)
	for _, id := range ids {
		if id == f.ID {
			t.Fatal("sigue en la lista de finales")
		}
	}
	// Con el acuse de quien lo ocupa de verdad vuelve a serlo.
	f.Acuses = append(f.Acuses[:5:5], b.firmaDe(b.r.Puestos[8], f, g.InicioTurno(desde+1)*1000-1))
	if c, _ := b.post(0, "/v1/finales", f, nil); c != 200 {
		t.Fatal("con seis de verdad vuelve a ser final")
	}
	if ok, n := b.final(0, f.ID); !ok || n != 6 {
		t.Fatal(ok, n)
	}
}

// Quien pierde su puesto deja de firmar y su programa se para solo.
func TestQuienPierdeElPuestoSePara(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	nodos := b.nodos(3)
	desde, _ := b.r.Reglas.Turnos(0)
	b.reloj.en(b.r.Reglas.InicioTurno(desde)+3, 0)
	ctx, fin := context.WithTimeout(context.Background(), 30*time.Second)
	defer fin()
	hecho := make(chan error, 1)
	go func() { hecho <- b.as[3].Correr(ctx) }()
	if err := b.mem.Sentar(ctx, 3, redfalsa.Dir(redfalsa.Clave("nueva"))); err != nil {
		t.Fatal(err)
	}
	b.reloj.mas(time.Second)
	if err := <-hecho; !errors.Is(err, ErrSillaPerdida) {
		t.Fatalf("debía pararse al perder el puesto: %v", err)
	}
	if c, e := b.post(3, "/v1/objetos", cuerpoSobre{nodos[0].Recibo(desde, 1)}, nil); c != http.StatusConflict || e.Error != "silla" {
		t.Fatalf("ya no firma: %d %s", c, e.Error)
	}
	// Y no puede volver a abrirse con esa clave.
	b.cerrar(3)
	c := b.as[3].c
	c.Sillas, c.Reglas = nil, b.reglasNuevas()
	if a, err := Nuevo(c); err == nil {
		a.Cerrar()
		t.Fatal("ha abierto un puesto que es de otro")
	}
}

// guardar apunta los finales de una época con sus objetos, como hace cada voluntario con lo suyo.
func (b *banco) guardar(e uint32, m map[string]enlace.FinalCompleto) {
	b.t.Helper()
	ids, _ := b.as[0].alm.lista(bFinales, e, 0, 1<<20)
	for _, id := range ids {
		r, err1 := b.as[0].alm.registro(id)
		s, err2 := b.as[0].alm.sobre(id)
		if err := errors.Join(err1, err2); err != nil {
			b.t.Fatal(err)
		}
		m[id] = enlace.FinalCompleto{Final: b.as[0].alm.final(r), Sobre: &s}
	}
}

// relevo apaga los nueve puestos para siempre y, en ese momento, sienta a siete personas nuevas sin nada.
func (b *banco) relevo(unix int64) {
	b.t.Helper()
	for i := range b.as {
		b.cerrar(i)
		b.apagado[i].Store(true)
	}
	b.reloj.en(unix, 0)
	for i := range 7 {
		b.ocupar(i, fmt.Sprintf("nueva%d", i))
	}
	b.pasos(1, 5*time.Second) // todos leen en la cadena que han cambiado los siete
	for i := range 7 {
		b.anunciar(i)
	}
	b.pasos(3, time.Second)
}

// Si nadie conserva los trabajos de una época que ya se pagó, sus cuentas se dan por perdidas, todos los
// puestos igual, y la red sigue: la siguiente se paga y cualquiera saca lo mismo.
func TestRelevoConCuentasPerdidas(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	ctx := context.Background()
	g := b.r.Reglas
	nodos := b.nodos(3)
	altas, trabajo := map[string]enlace.FinalCompleto{}, map[string]enlace.FinalCompleto{}
	b.guardar(0, altas) // las altas, que se apuntan en la época 0, sí las tienen
	b.epoca(0, nodos)
	b.epoca(1, nodos)
	b.guardar(1, trabajo)
	b.madurar(0)
	b.hastaPagada(0, 60)
	b.relevo(b.reloj.ahora().Unix() + 70*b.r.Red.Perfil.Dia)
	n := 0
	for _, m := range []map[string]enlace.FinalCompleto{altas, trabajo} {
		for _, f := range m {
			if c, x := b.post(n%7, "/v1/finales?con=objeto", f, nil); c != 200 {
				t.Fatalf("%d %s", c, x.Error)
			}
			n++
		}
	}
	b.reloj.en(b.as[0].r.CuentasDesde(1)+1, 0)
	b.hastaPagada(1, 200)
	r := b.iguales(1)
	if r.Recibos != 21 || r.Divisor != max(r.Puntos, b.r.Red.Perfil.MetaFichas) {
		t.Fatalf("recibos %d, puntos %d, divisor %d", r.Recibos, r.Puntos, r.Divisor)
	}
	for i := range 7 {
		if s, _, err := b.as[i].alm.epoca(0); err != nil || s.Estado != ePagada || s.Datos != "" || s.Puntos != 0 || s.Motivo == "" {
			t.Fatalf("puesto %d: %v %+v", i+1, err, s)
		}
	}
	c := b.comprobador(b.srv[2].URL)
	c.Reglas = b.reglasNuevas()
	x, err := c.Epoca(ctx, 1)
	if err != nil || !x.Coincide || len(x.Avisos) == 0 || !strings.Contains(strings.Join(x.Avisos, " "), "nadie enseña") {
		t.Fatalf("%v %+v", err, x)
	}
	if _, si := g.Reabierta(1); si {
		t.Fatal("la historia de cada uno es suya: estas reglas no han leído la cadena")
	}
}

// Una época se pagó con el divisor de la anterior, que tuvo más puntos, y las cuentas de la anterior se pierden para siempre. Con los trabajos que vuelven a entregar sus autores sale lo mismo que en la cadena, en los puestos y
// para cualquiera: los puntos que faltan se sacan de lo que se creó.
func TestRelevoSinLosPuntosDeLaAnterior(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	ctx := context.Background()
	nodos := b.nodos(3)
	altas, trabajo := map[string]enlace.FinalCompleto{}, map[string]enlace.FinalCompleto{}
	b.guardar(0, altas)
	b.epoca(0, nodos)
	desde, _ := b.r.Reglas.Turnos(1)
	for x := desde; x < desde+3; x++ {
		b.turno(x, nodos, 1)
	}
	b.pasos(2, time.Second)
	b.guardar(1, trabajo)
	b.madurar(0)
	b.hastaPagada(0, 60)
	b.madurar(1)
	b.hastaPagada(1, 60)
	if r := b.iguales(1); r.Divisor <= max(r.Puntos, b.r.Red.Perfil.MetaFichas) {
		t.Fatalf("la prueba no sirve: no mandan los puntos de la anterior: %d de %d", r.Puntos, r.Divisor)
	}
	b.relevo(b.reloj.ahora().Unix() + 70*b.r.Red.Perfil.Dia)
	n := 0
	for _, m := range []map[string]enlace.FinalCompleto{altas, trabajo} {
		for _, f := range m {
			if c, x := b.post(n%7, "/v1/finales?con=objeto", f, nil); c != 200 {
				t.Fatalf("%d %s", c, x.Error)
			}
			n++
		}
	}
	b.reloj.mas(13 * time.Duration(b.r.Red.Perfil.Dia) * time.Second)
	b.pasos(12, 2*time.Second)
	for i := range 7 {
		if s, _, err := b.as[i].alm.epoca(0); err != nil || s.Estado != ePagada || s.Datos != "" {
			t.Fatalf("la prueba no sirve: el puesto %d tiene las cuentas de la época 0: %v %+v", i+1, err, s)
		}
		if s, _, err := b.as[i].alm.epoca(1); err != nil || s.Estado != ePagada || s.Datos == "" {
			t.Fatalf("el puesto %d no ha rehecho las de la época 1: %v %+v", i+1, err, s)
		}
	}
	var urls []string // a cada uno le dieron una parte de los trabajos, y en cuanto uno rehízo las cuentas los demás dejaron de copiarlos
	for i := range 7 {
		urls = append(urls, b.srv[i].URL)
	}
	c := b.comprobador(urls...)
	c.Reglas = b.reglasNuevas()
	x, err := c.Epoca(ctx, 1)
	if err != nil || !x.Coincide || !strings.Contains(strings.Join(x.Avisos, " "), "se contó con que en la 0 hubo") {
		t.Fatalf("%v %+v", err, x)
	}
}

// Toda la red cambia de manos a la vez y los datos de antes ya no están en ningún puesto. Con las pruebas
// que guarda quien trabajó se paga lo pendiente, y hasta las cuentas de lo ya pagado se rehacen.
func TestRelevoEntero(t *testing.T) {
	b := nuevoBanco(t, reglasPropias)
	ctx := context.Background()
	g := b.r.Reglas
	nodos := b.nodos(4)
	guardado := map[string]enlace.FinalCompleto{} // lo que tiene cada voluntario en su disco
	b.epoca(0, nodos)
	b.guardar(0, guardado)
	b.madurar(0)
	b.hastaPagada(0, 60)
	raiz0, _ := b.mem.Raiz(ctx, 0)
	e := b.proxima()
	b.epoca(e, nodos)
	b.pasos(2, time.Second)
	b.guardar(e, guardado)
	b.relevo(g.InicioEpoca(e) + 80*b.r.Red.Perfil.Dia)
	ab := b.as[0].r
	if _, si := ab.Reabierta(e); !si || b.reloj.ahora().Unix() >= ab.EntregaHasta(e) {
		t.Fatal("la entrega debía estar abierta otra vez")
	}
	// Sin el objeto no se puede: nadie más lo tiene.
	for id, f := range guardado {
		if c, _ := b.post(0, "/v1/finales", f.Final, nil); c == 200 {
			t.Fatal("nadie le puede enseñar ese objeto", id)
		}
		break
	}
	n := 0
	for _, f := range guardado { // cada cosa a un solo puesto: los demás se la copian
		if c, x := b.post(n%7, "/v1/finales?con=objeto", f, nil); c != 200 {
			t.Fatalf("%d %s", c, x.Error)
		}
		n++
	}
	// Quien estaba antes intenta colar trabajo que no se hizo: seis de los de antes firman hoy un recibo viejo.
	desde, _ := g.Turnos(e)
	falso := b.r.Nodo("fantasma").Recibo(desde+1, 4)
	ff := b.r.Final(falso, b.reloj.ahora().UnixMilli())
	for i := range 6 {
		ff.Acuses[i] = b.firmaDe(redfalsa.Clave(fmt.Sprintf("asiento/puesto%d", i)), ff, b.reloj.ahora().UnixMilli())
	}
	if c, _ := b.post(1, "/v1/finales?con=objeto", enlace.FinalCompleto{Final: ff, Sobre: &falso}, nil); c == 200 {
		t.Fatal("ha entrado un trabajo inventado con firmas de hoy de quien ya no está")
	}
	// Nadie propone cuentas antes de que dé tiempo a todos.
	b.pasos(3, 2*time.Second)
	if p, _ := b.mem.Pendiente(ctx); p.Hay {
		t.Fatal("demasiado pronto")
	}
	// Las de lo ya pagado se rehacen en cuanto está todo, y entonces no hace falta que nadie mande más de esa época.
	var s0 estadoEpoca
	for i := 0; i < 25 && s0.Datos == ""; i++ {
		b.pasos(1, 2*time.Second)
		s0, _, _ = b.as[0].alm.epoca(0)
	}
	if s0.Estado != ePagada || s0.Datos == "" || b.reloj.ahora().Unix() >= ab.EntregaHasta(0) {
		t.Fatalf("las cuentas de la época 0 ya se podían rehacer: %+v", s0)
	}
	d0, _ := g.Turnos(0)
	colado := b.r.Nodo("colado").Recibo(d0+1, 1) // seis de los de antes, de acuerdo, lo firman con fecha de entonces
	fc := b.r.Final(colado, 1)
	for i := range 6 {
		fc.Acuses[i] = b.firmaDe(redfalsa.Clave(fmt.Sprintf("asiento/puesto%d", i)), fc, g.InicioTurno(d0+2)*1000-500)
	}
	sobra := func(i int, quiero int) {
		t.Helper()
		if c, x := b.post(i, "/v1/finales?con=objeto", enlace.FinalCompleto{Final: fc, Sobre: &colado}, nil); c != quiero || c != 200 && x.Error != "tarde" {
			t.Fatalf("puesto %d: %d %s, se esperaba %d", i+1, c, x.Error, quiero)
		}
	}
	sobra(0, http.StatusConflict)
	// A otro que tiene las cuentas pero no los trabajos sí se le pueden dar: sin ellos nadie podría rehacerlas allí.
	if err := b.as[1].apuntarPagada(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if n, err := b.as[1].alm.podarParte(0, 1<<20); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	for _, f := range guardado {
		if c, x := b.post(1, "/v1/finales?con=objeto", f, nil); c != 200 {
			t.Fatalf("%s: %d %s", f.T, c, x.Error)
		}
	}
	b.reloj.mas(time.Minute)
	sobra(1, http.StatusConflict)
	desdeCero := func(x uint32) {
		t.Helper()
		c := b.comprobador(b.srv[0].URL, b.srv[3].URL)
		c.Reglas = b.reglasNuevas()
		if r, err := c.Epoca(ctx, x); err != nil || !r.Coincide {
			t.Fatalf("época %d: %v %+v", x, err, r)
		}
	}
	b.iguales(0)
	desdeCero(0) // ahora: 30 DIA después de rehacerlas, sus trabajos se vuelven a borrar
	b.reloj.en(ab.CuentasDesde(e)+1, 0)
	b.alDia(e)
	b.hastaPagada(e, 200)
	r := b.iguales(e)
	if r.Recibos != 28 || len(r.Pagos) != 4 {
		t.Fatalf("recibos %d, pagos %d", r.Recibos, len(r.Pagos))
	}
	if x, _ := b.mem.Raiz(ctx, 0); x != raiz0 {
		t.Fatal("lo pagado no cambia")
	}
	if c, d := b.get(2, "/v1/epocas/0/resumen"); c != 200 {
		t.Fatalf("las cuentas de la época 0 no se han rehecho: %d %s", c, d)
	}
	b.iguales(0)
	desdeCero(e)
	// Y la red sigue: trabajo nuevo con los puestos nuevos.
	x := b.proxima()
	if a, _ := g.EpocaEn(b.reloj.ahora().Unix()); a >= x {
		x = a + 1
	}
	b.epoca(x, nodos)
	b.madurar(x)
	b.alDia(x)
	b.hastaPagada(x, 200)
	if r := b.iguales(x); r.Recibos != 28 {
		t.Fatalf("recibos %d", r.Recibos)
	}
}
