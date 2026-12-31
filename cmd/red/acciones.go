package main

// Las decisiones de los puestos que lleva este servidor: firmar lo que permite su dueño, enseñar lo firmado, hacerlo cuando acaba su
// aviso, contar lo que nadie de aquí conoce y, si se le ha pedido, vetarlo. Las órdenes para personas están en accion.go.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"colmena/interno/acciones"
	"colmena/interno/cadena"
	"colmena/interno/cuidador"
	"colmena/interno/puerta/enlace"
	"colmena/interno/tipos"
	"colmena/interno/versiones"
	"colmena/interno/vigencias"

	"github.com/ethereum/go-ethereum/common"
)

// carpetaDecisiones es donde guarda lo que ha firmado cada puesto: con sus datos si la llave es del servidor, y con su cartera si es
// de una persona. Allí la encuentra también «red silla accion firmar».
func (g *gestorSillas) carpetaDecisiones(k llaveSilla, datos string) string {
	if k.numero < 0 {
		return deCartera(k.cartera, g.s.o.red.Contratos.Liquidador)
	}
	return filepath.Join(datos, "acciones")
}

func deCartera(dir, liquidador string) string {
	return filepath.Join(dir, strings.ToLower(strings.TrimPrefix(liquidador, "0x"))[:10], "acciones")
}

// conMesa añade a las rutas de un puesto lo que ha firmado fuera de los pagos.
func conMesa(h http.Handler, m *acciones.Mesa) http.Handler {
	if m == nil {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/acciones" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			m.ServeHTTP(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// nuevaMesa prepara la de un puesto. Si lo que firmó no se puede leer, el puesto sigue con los pagos pero no firma nada más.
func (g *gestorSillas) nuevaMesa(i int, k llaveSilla, datos string) *acciones.Mesa {
	c := acciones.Config{Red: g.s.o.red, Clave: k.clave, Dir: g.carpetaDecisiones(k, datos), Cadena: g.s.cadena, Traer: g.traer(), Nota: g.s.repetirNota,
		NoFirma: func(id, que string, porque error) {
			g.s.reg.Warn(fmt.Sprintf("el puesto %d todavía no firma una decisión; lo vuelve a intentar solo", i+1), "decision", que, "porque", porque, "id", id)
		}}
	if q := g.s.aprendido; q != nil { // y de lo aprendido, lo mismo
		c.Mejora, c.Paso, c.DeLaSemana, c.Suma, c.HuellaDe = q.Comprobar, g.s.pasoComprobado, g.s.notaDe, g.s.queSuma, g.s.huellaDe
		c.Atras = func(_ context.Context, carrera, apunte string, f func(string) bool) error {
			if p := g.uno(); p != nil {
				return p.Atras(carrera, apunte, "", f)
			}
			return errors.New("no hay ningún puesto abierto")
		}
	}
	if g.s.examenes != nil {
		c.NotaSola = g.esLaNotaQueToca
	}
	if q := g.s.custodia; q != nil { // de una versión, lo que ha conseguido su propia puerta: así no se baja todo otra vez por cada puesto
		c.Traer, c.Hay = q.Traer(c.Traer), q.Hay
	}
	m, err := acciones.NuevaMesa(c)
	if err != nil {
		g.s.reg.Error("este puesto no firmará decisiones: no puedo leer lo que ya había firmado", "puesto", i+1, "error", err)
		return nil
	}
	return m
}

func (g *gestorSillas) traer() vigencias.Traer {
	return g.s.bajadas.Traer
}

// decidir repasa las decisiones mientras viva el servidor.
func (g *gestorSillas) decidir(ctx context.Context) error {
	cada := time.Minute
	if g.s.o.red.Perfil.Nombre == "local" {
		cada = 2 * time.Second
	} else { // en una red de prueba con días cortos no hay tanto tiempo
		cada = min(cada, max(time.Duration(g.s.o.red.Perfil.Dia)*time.Second/8, 5*time.Second))
	}
	ultimo := ""
	for ctx.Err() == nil {
		dice := ""
		if err := g.vueltaDecisiones(ctx); err != nil && ctx.Err() == nil {
			dice = err.Error()
		}
		if dice != ultimo && dice != "" {
			g.s.reg.Warn("no puedo repasar las decisiones de los puestos; lo vuelvo a intentar", "error", dice)
		}
		ultimo = dice
		select {
		case <-ctx.Done():
		case <-time.After(cada):
		}
	}
	return nil
}

func leerDecisiones(datos string) (d acciones.Decisiones, err error) {
	b, err := os.ReadFile(filepath.Join(datos, cuidador.FicheroDecisiones))
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &d)
	}
	if err != nil {
		err = fmt.Errorf("no entiendo lo que permite mi dueño (%s): %w", cuidador.FicheroDecisiones, err)
	}
	return d, err
}

func (g *gestorSillas) vueltaDecisiones(ctx context.Context) error {
	g.mu.RLock()
	abiertas := g.abiertas
	g.mu.RUnlock()
	d, err := leerDecisiones(g.s.o.datos)
	var fallos []error
	var vistos [tipos.NumPuestos]acciones.Visto
	if err == nil {
		d.MejorasSolas, d.NotasSolas = g.s.o.mejorasSolas, g.s.examenes != nil
		if d.MejorasSolas || d.NotasSolas {
			vistos = acciones.Preguntar(ctx, enlace.NuevoHTTP(g.s.o.red.Perfil.Nombre == "local"), g.s.sil.URL)
			notas, e := g.notasSolas(ctx, vistos, abiertas)
			mejoras, e2 := g.solas(ctx, vistos)
			d.Solas = append(notas, mejoras...)
			fallos = append(fallos, e, e2)
		}
		fallos = append(fallos, g.ofrecerFicheros(ctx, d), g.aceptarPuestos(ctx, d))
	}
	vetadas, listas := map[[32]byte]bool{}, map[[32]byte]cadena.Accion{}
	for _, a := range abiertas {
		if a == nil || a.mesa == nil {
			continue
		}
		var r acciones.Repaso
		err := err // sin saber qué permite su dueño no se firma ni se veta nada
		if err == nil {
			c, fin := context.WithTimeout(ctx, 10*time.Minute)
			r, err = a.mesa.Vuelta(c, d, g.s.o.vetar)
			fin()
			if ctx.Err() != nil { // el servidor se está apagando
				return nil
			}
		}
		if err != nil {
			fallos = append(fallos, err)
			r.Avisos = []string{"no puedo repasar las decisiones de los puestos: " + err.Error()}
		}
		for _, x := range r.Listas {
			if t := g.nadieLaTiene(x); t != "" {
				r.Avisos = append(r.Avisos, t)
				fallos = append(fallos, errors.New(t))
				continue
			}
			listas[x.Sal] = x
		}
		a.p.Avisar("acciones", strings.Join(r.Avisos, ". "))
		for _, id := range r.Vetadas {
			vetadas[id] = true
		}
	}
	for id := range vetadas {
		fallos = append(fallos, g.enviarVeto(ctx, id, abiertas))
	}
	for _, a := range listas {
		fallos = append(fallos, g.hacer(ctx, a))
	}
	for _, a := range d.Solas {
		fallos = append(fallos, g.anunciarMejora(ctx, a, vistos, abiertas))
	}
	return errors.Join(fallos...)
}

// nadieLaTiene dice por qué no se hace la aprobación de una versión del programa que ya está lista: en los 7 DIA de su aviso esta puerta no ha
// conseguido todos sus paquetes. Si se aprobara, dejaría de ofrecerse la anterior y nadie podría instalar la nueva.
func (g *gestorSillas) nadieLaTiene(a cadena.Accion) string {
	v, es := versiones.DeAccion(g.s.o.red, a)
	if !es || g.s.custodia == nil || g.s.custodia.Entera(v.Sha256) {
		return ""
	}
	id, _ := cadena.IDDeAccion(a)
	return fmt.Sprintf("no hago la aprobación de la versión nº %d del programa, que ya está lista: mi puerta no ha conseguido todos sus paquetes y puede que nadie pueda instalarla. "+
		"Si es así, hay que pararla antes de que la haga otro: red silla accion vetar %s", v.N, acciones.Texto(id))
}

// aceptarPuestos dice al contrato que sí cuando su dueño permite sentar a una llave de este servidor: a quien no lo dice no se le puede
// nombrar. Así se pasan los puestos de un servidor a otro con llaves nuevas.
func (g *gestorSillas) aceptarPuestos(ctx context.Context, d acciones.Decisiones) error {
	var fallos []error
	for _, b := range d.Permitidas {
		a, err := acciones.Leer(b)
		if err != nil || a.Puesto == nil {
			continue
		}
		k, mia := g.llaves[common.HexToAddress(a.Puesto.Entra)]
		c, _, err := a.ParaElContrato(g.s.o.red)
		if !mia || err != nil {
			continue
		}
		ahora, err := g.s.cadena.Ahora(ctx)
		if err == nil && ahora > c.Caduca {
			continue
		}
		if err == nil {
			err = g.s.cadena.ProbarAccion(ctx, c)
			if no, si := cadena.EsRechazo(err); si && no.Nombre != "SinConsentimiento" {
				continue // ya ha dicho que sí, o ya ocupa el puesto
			} else if si {
				if _, err = g.s.conCuenta(ctx, k.clave, func(c cadena.Cadena) (string, error) { return c.Presente(ctx) }); err == nil {
					g.s.reg.Info("una llave de este servidor acepta ocupar un puesto", "puesto", a.Puesto.Numero, "cuenta", a.Puesto.Entra)
				}
			}
		}
		if err != nil {
			fallos = append(fallos, fmt.Errorf("no puedo aceptar el puesto %d para una llave de este servidor: %w", a.Puesto.Numero, err))
		}
	}
	return errors.Join(fallos...)
}

// hacer una acción que conoce un puesto de aquí y cuyo aviso ya ha acabado: así nadie tiene que acordarse de la fecha. Que el contrato
// diga que no es normal, porque entre dos cambios de puesto pasan 7 DIA y un pago espera a que se abra la moneda: se vuelve a probar.
func (g *gestorSillas) hacer(ctx context.Context, a cadena.Accion) error {
	c, fin := context.WithTimeout(ctx, 3*time.Minute)
	defer fin()
	tx, err := g.s.cadena.HacerAccion(c, a)
	if _, no := cadena.EsRechazo(err); no {
		return nil
	}
	if err != nil {
		return fmt.Errorf("no puedo hacer una acción que ya está lista: %w", err)
	}
	if tx != "" {
		g.s.reg.Info("acción del Fondo hecha", "que", acciones.Describir(g.s.o.red, a), "tx", tx)
		g.s.sil.Mirar() // quizá ha cambiado quién ocupa un puesto
	}
	return nil
}

// enviarVeto junta los vetos de los nueve puestos y, si llegan, para la acción. Si faltan, los demás tendrán los suyos más tarde.
func (g *gestorSillas) enviarVeto(ctx context.Context, id [32]byte, abiertas [tipos.NumPuestos]*sillaAbierta) error {
	s := g.s
	c, fin := context.WithTimeout(ctx, 3*time.Minute)
	defer fin()
	titulares, err := s.cadena.Asientos(c)
	if err != nil {
		return err
	}
	var aqui []acciones.Apunte
	for _, a := range abiertas {
		if a != nil && a.mesa != nil {
			aqui = append(aqui, a.mesa.Apuntes()...)
		}
	}
	vistos := acciones.Preguntar(c, enlace.NuevoHTTP(s.o.red.Perfil.Nombre == "local"), s.sil.URL)
	resumen := cadena.ResumenDeVeto(s.o.red.CadenaID, common.HexToAddress(s.o.red.Contratos.Liquidador), id)
	f := acciones.Buscar(vistos, aqui, titulares, id, resumen, true)
	if f.Cuantas() < tipos.Veto {
		return nil
	}
	tx, err := s.cadena.VetarAccion(c, id, f.De)
	if err != nil {
		return fmt.Errorf("no puedo parar la acción %s: %w", acciones.Texto(id), err)
	}
	if tx != "" {
		s.reg.Warn("acción del Fondo parada", "accion", acciones.Texto(id), "vetos", fmt.Sprint(f.Puestos()), "tx", tx)
	}
	return nil
}

// ofrecerFicheros hace que la puerta de este servidor dé los ficheros de las vigencias que permite su dueño: antes de aprobar una
// tiene que poder bajarlos cualquiera. Quedan en el disco para siempre, porque hacen falta mientras alguien trabaje con ella.
func (g *gestorSillas) ofrecerFicheros(ctx context.Context, d acciones.Decisiones) error {
	dir := filepath.Join(g.s.carpetaRed(), "ficheros")
	if g.ofrecidos == nil {
		g.ofrecidos, g.deCarpeta = map[string]bool{}, map[string]bool{}
	}
	ofrecerCarpeta(g.s.puerta, dir, g.deCarpeta) // también lo que haya dejado ahí su dueño: así una puerta sirve para publicar
	var fallos []error
	quiero := slices.Clone(d.Solas)
	for _, b := range d.Permitidas {
		if a, err := acciones.Leer(b); err == nil {
			quiero = append(quiero, a)
		}
	}
	for _, a := range quiero {
		if a.Vigencia == nil || g.ofrecidos[a.Vigencia.Sha256] {
			continue
		}
		f, err := ficherosDe(ctx, g.s.puerta.Fichero, g.traer(), *a.Vigencia)
		if err == nil {
			err = os.MkdirAll(dir, 0o700)
		}
		for sha, b := range f {
			if err == nil {
				err = escribirBytes(filepath.Join(dir, sha), b)
			}
			if err == nil {
				g.s.puerta.Ofrecer(b)
			}
		}
		if err != nil {
			fallos = append(fallos, fmt.Errorf("no consigo todos los ficheros de la vigencia %d: %w", a.Vigencia.Numero, err))
			continue
		}
		g.ofrecidos[a.Vigencia.Sha256] = true
		g.s.reg.Info("esta puerta ya da los ficheros de una vigencia", "numero", a.Vigencia.Numero, "ficheros", len(f))
	}
	return errors.Join(fallos...)
}

// ficherosDe reúne el fichero de una vigencia y todos los que nombra: de aquí, de las puertas o de donde se publicó. Allí cada uno
// está junto al de la vigencia y se llama como su sha256.
func ficherosDe(ctx context.Context, aqui func(string) ([]byte, bool), traer vigencias.Traer, a acciones.Vigencia) (map[string][]byte, error) {
	buscar := func(ctx context.Context, sha, donde string) ([]byte, error) {
		if b, hay := aqui(sha); hay {
			return b, nil
		}
		if b, err := traer(ctx, sha, ""); err == nil {
			return b, nil
		}
		return traer(ctx, sha, donde)
	}
	b, err := vigencias.Pedir(ctx, buscar, a.Sha256, a.Direccion)
	if err != nil {
		return nil, err
	}
	v, err := vigencias.Leer(b)
	if err != nil {
		return nil, err
	}
	f, err := v.Ficheros(ctx, func(ctx context.Context, sha, _ string) ([]byte, error) {
		return buscar(ctx, sha, vigencias.Junto(a.Direccion, sha))
	})
	if err != nil {
		return nil, err
	}
	f[a.Sha256] = b
	return f, nil
}
