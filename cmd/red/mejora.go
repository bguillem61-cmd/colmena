package main

// «red silla accion redactar mejora»: que lo aprendido en una carrera pase a ser el modelo de todos.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/carreras"
	"colmena/interno/mejoras"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// nuevaMejora son las opciones con las que se redacta una.
type nuevaMejora struct{ carrera, direccion, desde *string }

// redactarMejora saca lo aprendido en una carrera, lo pasa al fichero que abre el motor y prepara el cambio de modelo: su ficha, sus campañas, la vigencia y la acción.
// Comprueba aquí lo mismo que comprobará cada puesto, y avisa de lo que falte.
func (d *decisor) redactarMejora(ctx context.Context, x acciones.Accion, o nuevaMejora, salida string) error {
	if *o.carrera == "" {
		return malUso("falta --carrera: su identificador, la carpeta de una de sus mesas o la dirección de una mesa")
	}
	l, err := vigencias.Cargar(ctx, d.red, d.c, d.traer())
	if err != nil {
		return err
	}
	donde := strings.TrimRight(*o.direccion, "/")
	if donde == "" { // en una puerta cada fichero está también con su sha256 por nombre
		if donde, err = d.unaPuerta(ctx); err != nil {
			return err
		}
	}
	ahora, _, err := mejoras.Ficha(ctx, d.traer(), l.Ultima())
	if err != nil {
		return err
	}
	h, sabe, n, err := d.loAprendidoEn(ctx, *o.carrera, ahora.Parche.Sigue())
	if err != nil {
		return err
	}
	fmt.Printf("Carrera %s «%s», hasta su paso %d: lo aprendido entonces es %s.\n", h.Conf.ID, h.Conf.Nombre, h.Paso, sobre.ID(sabe))
	m, err := mejoras.De(ctx, d.traer(), l.Ultima(), sabe, donde)
	if err != nil {
		return err
	}
	v := vigencias.Vigencia{V: 1, Red: x.Red, N: l.Siguiente(), Desde: l.PrimerTurno(x.Caduca.Unix()), Trabajos: m.Trabajos}
	if *o.desde != "" {
		t, err := time.Parse(time.DateOnly, *o.desde)
		if err != nil {
			return malUso("--desde es un día escrito como 2027-01-31")
		}
		v.Desde = l.TurnoDesde(t.Unix())
	}
	sha := sobre.ID(v.Fichero())
	m.Ficheros[sha] = v.Fichero()
	x.Vigencia = &acciones.Vigencia{Numero: v.N, Sha256: sha, Direccion: donde + "/" + sha}
	t, err := x.Explicar(d.red)
	if err != nil {
		return err
	}
	if salida == "" {
		salida = fmt.Sprintf("mejora-%d", v.N)
	}
	todos := map[string][]byte{"accion.json": x.Fichero()}
	for sha, b := range m.Ficheros {
		todos[filepath.Join("publicar", sha)] = b
	}
	if err := escribirNuevos(salida, todos); err != nil {
		return err
	}
	p := m.Modelo.Parche
	fmt.Printf("%s\nDesde el turno %d, que empieza el %s, el modelo %s llevará sumado lo aprendido: %s, de %d bytes y sha256 %s.\n", t, v.Desde, acciones.Fecha(l.Inicio(v.Desde)), m.Modelo.Modelo.Nombre, p.Archivo, p.Bytes, p.Sha256)
	if n != nil {
		fmt.Printf("Lo examinó la nota de la semana %d: con seguridad, mejora al menos %d,%03d puntos de cada 100.\n", n.Semana, n.Mejora/1000, n.Mejora%1000)
	}
	fmt.Printf("\nAntes de pedir firmas, publica los %d ficheros de %s, con esos mismos nombres, en %s\nSi es la puerta de un servidor tuyo, basta con copiarlos en la carpeta %s de sus datos.\n\n", len(m.Ficheros), filepath.Join(salida, "publicar"), donde, filepath.Join(filepath.Base(filepath.Dir(deCartera("x", d.red.Contratos.Liquidador))), "ficheros"))
	// Lo que se va a publicar todavía no está en internet.
	traer := func(ctx context.Context, sha, donde string) ([]byte, error) {
		if b, hay := m.Ficheros[sha]; hay {
			return b, nil
		}
		return d.traer()(ctx, sha, donde)
	}
	k, err := l.Revisar(ctx, v, x.Caduca.Unix(), traer)
	if err == nil {
		err = acciones.RevisarMejora(ctx, acciones.Config{Red: d.red, Cadena: d.c, Traer: traer, Paso: d.pasoDe}, l, v, k[0].Manifiesto)
	}
	if err != nil {
		fmt.Printf("OJO: ahora mismo los puestos no la firmarían solos: %v.\n\n", err)
	}
	comoSigue(filepath.Join(salida, "accion.json"))
	return nil
}

// unaPuerta da la carpeta de ficheros de la primera puerta que conteste.
func (d *decisor) unaPuerta(ctx context.Context) (string, error) {
	err := errors.New("no conozco ninguna puerta")
	for _, u := range d.sil.Puertas() {
		c, fin := context.WithTimeout(ctx, 10*time.Second)
		_, err = enlace.Hola(c, d.h, u, strings.ToLower(d.red.Contratos.Liquidador), time.Now)
		if fin(); err == nil {
			return strings.TrimRight(u, "/") + "/v1/ficheros", nil
		}
	}
	return "", fmt.Errorf("di con --direccion dónde vas a publicar los ficheros: no contesta ninguna puerta (%w)", err)
}

// loAprendidoEn busca una carrera y lo que había aprendido: en el paso que examinó su nota o, si no tiene, en el último. que es su identificador, la carpeta de una de
// sus mesas o la dirección de una. ahora es lo aprendido que usa la red.
func (d *decisor) loAprendidoEn(ctx context.Context, que, ahora string) (h carreras.Hasta, sabe []byte, n *notas.Aprobada, err error) {
	local := d.red.Perfil.Nombre == "local"
	mesa, carpeta, id := carreras.ClienteDeMesas(local), "", strings.ToLower(que)
	var mesas []string
	switch {
	case strings.HasPrefix(que, "http://") || strings.HasPrefix(que, "https://"):
		mesas, id = []string{strings.TrimRight(que, "/")}, ""
		if h, err = carreras.En(ctx, http.DefaultClient, mesas[0], "", ""); err != nil { // la ha escrito una persona: puede estar en su casa
			return h, nil, nil, fmt.Errorf("esa mesa no enseña su carrera: %w", err)
		}
		id, mesa = h.Conf.ID, http.DefaultClient
	case !enlace.EsID(id):
		carpeta = que
		b, err := os.ReadFile(filepath.Join(carpeta, premios.FAjustes))
		if err != nil {
			return h, nil, nil, malUso("--carrera: «%s» no es el identificador de una carrera ni la carpeta de una mesa", que)
		}
		c, err := premios.LeerConf(b)
		if err != nil {
			return h, nil, nil, err
		}
		id = c.ID
	}
	con := acciones.Config{Red: d.red, Cadena: d.c, Traer: d.traer()}
	if d.red.Perfil.Ensenar.Parte > 0 { // la última que sirva; si no sirve ninguna, la última, y después se dice por qué no
		for _, sirve := range []func(notas.Nota) bool{func(n notas.Nota) bool { return n.Mejora > 0 && n.Antes == ahora }, func(n notas.Nota) bool { return n.Mejora > 0 }, func(notas.Nota) bool { return true }} {
			if n, err = acciones.NotaDe(ctx, con, func(n notas.Nota) bool { return n.Carrera == id && sirve(n) }); err == nil {
				break
			} else if !errors.Is(err, acciones.ErrSinNota) {
				return h, nil, nil, err
			}
		}
	}
	apunte := ""
	if n != nil {
		apunte = n.Apunte
	}
	if carpeta != "" {
		h, sabe, err = carreras.DeCarpeta(carpeta, apunte)
		return h, sabe, n, err
	}
	if len(mesas) == 0 {
		mesas = d.mesas(ctx)
	}
	if h, err = d.carreraEn(ctx, mesa, mesas, id, apunte); err != nil {
		return h, nil, n, err
	}
	var fallos []error
	if n != nil {
		sabe, err = vigencias.Pedir(ctx, d.traer(), n.Despues, "")
		if err != nil {
			sabe, err = vigencias.Pedir(ctx, d.traer(), n.Despues, vigencias.Junto(n.Donde, n.Despues))
		}
		if err == nil {
			return h, sabe, n, h.Es(sabe)
		}
		fallos = append(fallos, err)
	}
	for _, u := range mesas {
		if sabe, err = h.DeMesa(ctx, mesa, u); err == nil {
			return h, sabe, n, nil
		}
		fallos = append(fallos, fmt.Errorf("%s: %w", u, err))
	}
	return h, nil, n, fmt.Errorf("he encontrado la carrera, pero nadie da lo que aprendió: %w", errors.Join(fallos...))
}

// carreraEn mira una carrera en los puestos y en las mesas. Sin apunte, se queda con quien la tenga acabada y, si no, con quien la lleve más lejos.
func (d *decisor) carreraEn(ctx context.Context, mesa *http.Client, mesas []string, id, apunte string) (h carreras.Hasta, err error) {
	type sitio struct {
		c    *http.Client
		base string
	}
	var l []sitio
	if d.sil.Refrescar(ctx) == nil {
		d.sil.Copiar(ctx)
	}
	for i := range tipos.NumPuestos {
		if u := d.sil.URL(i); u != "" {
			l = append(l, sitio{d.h, u + "/v1/carrera/" + id})
		}
	}
	for _, u := range mesas {
		l = append(l, sitio{mesa, u})
	}
	var fallos []error
	for _, s := range l {
		x, err := carreras.En(ctx, s.c, s.base, id, apunte)
		if err != nil {
			fallos = append(fallos, fmt.Errorf("%s: %w", s.base, err))
			continue
		}
		if x.Paso > h.Paso {
			h = x
		}
		if apunte != "" || x.Fin {
			return h, nil
		}
	}
	if h.Paso == 0 {
		return h, fmt.Errorf("no encuentro esa carrera en ningún puesto ni en ninguna mesa: %w", errors.Join(fallos...))
	}
	return h, nil
}

// mesas que se conocen: las de red.json y las que digan las puertas.
func (d *decisor) mesas(ctx context.Context) []string {
	l := slices.Clone(d.red.Mesas)
	for _, p := range d.sil.Puertas() {
		var r struct {
			Mesas []string `json:"mesas"`
		}
		c, fin := context.WithTimeout(ctx, 10*time.Second)
		_, err := enlace.Pedir(c, d.h, http.MethodGet, strings.TrimRight(p, "/")+"/v1/mesas", nil, &r, 1<<20)
		if fin(); err == nil {
			l = append(l, r.Mesas[:min(len(r.Mesas), 50)]...)
		}
	}
	for i := range l {
		l[i] = strings.TrimRight(l[i], "/")
	}
	slices.Sort(l)
	return slices.Compact(l)
}

// pasoDe pregunta a los puestos qué había aprendido una carrera al cerrar un paso.
func (d *decisor) pasoDe(ctx context.Context, carrera, apunte string) (carreras.Visto, error) {
	if err := d.sil.Refrescar(ctx); err != nil {
		return carreras.Visto{}, err
	}
	d.sil.Copiar(ctx)
	var l []string
	for i := range tipos.NumPuestos {
		l = append(l, d.sil.URL(i))
	}
	return pasoEn(ctx, d.h, l, carrera, apunte)
}
