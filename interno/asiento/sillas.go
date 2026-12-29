package asiento

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"colmena/interno/sillas"
	"colmena/interno/tipos"

	"github.com/ethereum/go-ethereum/common"
	bolt "go.etcd.io/bbolt"
)

// Las sillas cambian de manos: aquí está lo que un puesto hace por eso. Quién ocupa cada una lo dice el
// contrato; en qué dirección está, el anuncio firmado de su titular.

// ErrSillaPerdida: el contrato dice que otra cuenta ocupa ahora este puesto. Quien lo lleva debe cerrarlo.
var ErrSillaPerdida = errors.New("otra cuenta ocupa ahora este puesto: lo que firme esta clave ya no vale")

var errSinDireccion = errors.New("no sé la dirección de ese puesto")

// seguirSillas enlaza este puesto con la historia de las sillas. Si nadie le da un seguidor lleva uno propio.
func (a *Asiento) seguirSillas() error {
	a.sil = a.c.Sillas
	if a.sil == nil {
		a.silMio = true
		c := sillas.Config{Red: a.c.Red, HTTP: a.http, Registro: a.c.Registro, Ahora: a.c.Ahora}
		if a.c.Cadena != nil {
			c.Cadena = a.c.Cadena
		}
		var err error
		if a.sil, err = sillas.Nuevo(c); err != nil {
			return err
		}
		if a.c.Cadena != nil {
			ctx, fin := context.WithTimeout(context.Background(), a.t.Peticion)
			defer fin()
			if err := a.sil.Refrescar(ctx); err != nil {
				a.c.Registro.Warn("arranco sin poder leer en la cadena quién ocupa cada puesto", "error", err)
			}
		}
	}
	a.sil.AlCambiar(a.r.PonerSillas)
	return nil
}

// base es la dirección de otro puesto. Vacía si su titular no la ha anunciado.
func (a *Asiento) base(i int) string {
	if u, hay := a.c.Otros[i]; hay {
		return strings.TrimRight(u, "/")
	}
	return a.sil.URL(i)
}

// ocupa dice si una cuenta es la titular de una silla según lo último que se sabe de la cadena.
func (a *Asiento) ocupa(quien common.Address, i int) bool {
	return a.r.Sillas().Titular(i).Quien == quien
}

// perdida dice si este puesto ya es de otra cuenta.
func (a *Asiento) perdida() bool { return !a.ocupa(a.dir, a.yo) }

// puedeFirmar se mira antes de firmar cualquier cosa. ms es la hora que llevará la firma, o 0 si no lleva.
func (a *Asiento) puedeFirmar(ms int64) error {
	if a.perdida() {
		return no(http.StatusConflict, "silla", "Este puesto lo ocupa ahora otra cuenta.")
	}
	if ms > 0 {
		if i, ok := a.r.Sillas().De(a.dir, ms/1000); !ok || i != a.yo {
			return no(http.StatusServiceUnavailable, "silla", "Este puesto acaba de cambiar de manos.").en(2 * time.Second)
		}
	}
	if !a.lista.Load() {
		return no(http.StatusServiceUnavailable, "preparando", "Este puesto acaba de cambiar de manos y está copiando los datos de los demás.").en(5 * time.Second)
	}
	return nil
}

const marcaPreparada = "preparada"

// leerPreparada: los nueve primeros titulares empiezan con la red y no tienen nada que copiar. Quien se
// sienta después debe copiar antes de firmar, y se apunta en el disco para no repetirlo en cada arranque.
func (a *Asiento) leerPreparada() error {
	n, err := a.alm.contador(marcaPreparada)
	if err != nil {
		return err
	}
	a.lista.Store(n > 0 || a.r.Sillas().Titular(a.yo).Primero)
	return nil
}

// preparar copia lo que tienen los demás de las épocas que aún se pueden pagar. Hasta que no contestan los
// que hacen falta para llegar a seis, este puesto no firma nada: si alguno sabe de un trabajo, aquí también.
func (a *Asiento) preparar(ctx context.Context, f foto) error {
	if a.lista.Load() {
		return nil
	}
	a.sil.Copiar(ctx) // para conocer a los demás, sus direcciones
	actual, ok := a.r.EpocaEn(a.ahora().Unix())
	if !ok {
		actual = 0
	}
	// Desde la última pagada, porque sus puntos cuentan en la siguiente, hasta la que viene, que ya puede tener altas.
	for e := max(int64(f.proxima)-1, 0); e <= int64(actual)+1; e++ {
		if n := a.copiarEpoca(ctx, uint32(e)); n+1 < tipos.Quorum {
			a.problema("preparando", fmt.Sprintf("acabo de ocupar este puesto y aún no puedo firmar: contestan %d de los otros y hacen falta %d", n, tipos.Quorum-1), nil)
			return nil
		}
	}
	if err := a.alm.ponerContador(marcaPreparada, 1); err != nil {
		return err
	}
	a.lista.Store(true)
	a.resuelto("preparando")
	a.reg.Info("datos copiados de los demás: este puesto ya firma")
	return nil
}

// ponerSillasAlDia lee la historia de las sillas, si la lleva este puesto, y vuelve a mirar lo guardado
// cuando hay un cambio que no se conocía.
func (a *Asiento) ponerSillasAlDia(ctx context.Context) error {
	if a.silMio && a.c.Cadena != nil {
		c, fin := context.WithTimeout(ctx, a.t.Peticion)
		err := a.sil.Refrescar(c)
		fin()
		if err != nil {
			return fmt.Errorf("no puedo leer en la cadena quién ocupa cada puesto: %w", err)
		}
	}
	return a.revisarGuardado(ctx)
}

// revisarGuardado: un cambio de silla se sabe unos segundos después de que ocurra. Mientras tanto se pueden
// haber guardado acuses de quien ya no la ocupaba: se quitan, y lo que se quede sin seis deja de ser final.
func (a *Asiento) revisarGuardado(ctx context.Context) error {
	n := a.r.Sillas().Numero()
	if a.cambios == n {
		return nil
	}
	if a.cambios == 0 { // recién arrancado
		v, err := a.alm.contador("cambios")
		if err != nil {
			return err
		}
		if int(v) == n {
			a.cambios = n
			return nil
		}
	}
	quitados := 0
	for _, e := range a.abiertas() {
		if err := ctx.Err(); err != nil {
			return err
		}
		k, err := a.alm.revisarEpoca(e, a.ahora().UnixMilli())
		if err != nil {
			return err
		}
		quitados += k
	}
	if quitados > 0 {
		altas, err := a.alm.leerAltas()
		if err != nil {
			return err
		}
		a.altasMu.Lock()
		a.altas = altas
		a.altasMu.Unlock()
		a.altasV.Add(1)
		a.reg.Info("un puesto ha cambiado de manos: he quitado acuses que firmó después quien lo dejó", "objetos", quitados)
	}
	a.cambios = n
	return a.alm.ponerContador("cambios", uint64(n))
}

// revisarEpoca vuelve a asentar los objetos de una época que llevan acuses que ya no cuentan.
func (m *almacen) revisarEpoca(e uint32, ahora int64) (n int, err error) {
	finales, _ := m.lista(bFinales, e, 0, 1<<31-1)
	mios, _ := m.lista(bMios, e, 0, 1<<31-1)
	vistos := map[string]bool{}
	var malos []string
	for _, l := range [][]string{finales, mios} {
		regs, err := m.registros(l)
		if err != nil {
			return 0, err
		}
		for _, id := range l {
			if g := regs[id]; g != nil && !vistos[id] {
				vistos[id] = true
				if m.sanear(g) {
					malos = append(malos, id)
				}
			}
		}
	}
	for _, id := range malos {
		err := m.db.Update(func(tx *bolt.Tx) error {
			var g registro
			hay, err := leerJSON(tx, bFichas, idBytes(id), &g)
			if err != nil || !hay || !m.sanear(&g) {
				return err
			}
			if _, err := m.asentar(tx, &g, ahora); err != nil {
				return err
			}
			return ponerJSON(tx, bFichas, idBytes(id), &g)
		})
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// --- Anuncios ---

func (a *Asiento) getSillas(w http.ResponseWriter, r *http.Request) {
	escribir(w, r, http.StatusOK, a.sil.Lista())
}

func (a *Asiento) postSillas(w http.ResponseWriter, r *http.Request) {
	var c cuerpoSobre
	_, soltar, ok := a.cuerpo(w, r, maxNormal, &c)
	if !ok {
		return
	}
	defer soltar()
	ctx, fin := context.WithTimeout(r.Context(), a.t.Peticion)
	defer fin()
	nuevo, err := a.sil.Poner(ctx, c.Sobre)
	var e *sillas.Error
	switch {
	case errors.As(err, &e):
		a.negar(w, r, no(e.Estado, e.Codigo, "%s", e.Texto))
	case err != nil:
		a.negar(w, r, err)
	default:
		escribir(w, r, http.StatusOK, map[string]bool{"nuevo": nuevo})
	}
}

// --- Épocas pagadas cuyas cuentas nadie enseña ---

// perdidasPara dice si ya no merece la pena seguir buscando las cuentas de una época pagada: la red cambió
// de manos y ha pasado el plazo para volver a reunir sus trabajos.
func (a *Asiento) perdidasPara(e uint32, ahora int64) bool {
	_, si := a.r.Reabierta(e)
	return si && ahora >= a.r.CuentasDesde(e)
}

// rehacerPagada intenta rehacer las cuentas de una época ya pagada con los trabajos que han vuelto a
// entregar sus autores. Solo valen si dan exactamente la raíz que está en la cadena.
func (a *Asiento) rehacerPagada(ctx context.Context, e uint32, raiz [32]byte) ([]byte, error) {
	k, _, _, err := a.calcularMias(ctx, e)
	if err != nil {
		return nil, err
	}
	if k.Raiz != raiz && len(k.Usados) > 0 { // quizá alguien ha recargado desde entonces
		if k, err = a.conLoSabido(ctx, e); err != nil {
			return nil, err
		}
	}
	if !k.HayInforme() || k.Raiz != raiz {
		return nil, fmt.Errorf("con los trabajos que hay salen otras cuentas (%d recibos y repasos)", len(k.Filas))
	}
	if err := errors.Join(a.alm.ponerTexto(e, k.Datos, k.Resumen), a.alm.ponerGastos(e, k.Datos, k.Usados)); err != nil {
		return nil, err
	}
	// Si este puesto vio en la cadena con qué cuentas se pagaba, vale aquello: lo recargado pudo leerse en otro momento.
	if _, hay := a.alm.dicho(e, raiz); !hay {
		if err := a.alm.ponerDicho(e, raiz, k.Datos); err != nil {
			return nil, err
		}
	}
	a.reg.Info("cuentas de una época pagada rehechas con los trabajos de sus autores: dan lo mismo que la cadena", "epoca", e)
	return k.Datos[:], nil
}

// completas recuerda de qué épocas pagadas está aquí todo lo que nombran sus cuentas. Contarlo cuesta: mientras
// falte algo solo se repite de vez en cuando.
type completas struct {
	mu   sync.Mutex
	si   map[uint32]bool
	otra map[uint32]time.Time
}

// sobra dice si ya no sirve de nada que entreguen trabajos de una época: está pagada, este puesto tiene sus cuentas
// y todos los trabajos que nombran, así que cualquiera puede rehacerlas aquí; o los borró por viejos.
func (a *Asiento) sobra(e uint32) bool {
	s, _, err := a.alm.epoca(e)
	if err != nil || s.Estado != ePagada || s.Datos == "" {
		return false
	}
	if s.Borrada {
		return true
	}
	c := &a.completas
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.si[e] || a.ahora().Before(c.otra[e]) {
		return c.si[e]
	}
	if c.si == nil {
		c.si, c.otra = map[uint32]bool{}, map[uint32]time.Time{}
	}
	ini := time.Now()
	datos, err := hex.DecodeString(s.Datos)
	t, hay := a.alm.texto(e, datos)
	if err != nil || !hay {
		return false
	}
	var ids []string
	for l := range bytes.Lines(t) {
		if len(l) > 66 && (l[0] == 'r' || l[0] == 'd') && l[1] == ' ' {
			ids = append(ids, string(l[2:66]))
		}
	}
	f, err := a.faltan(ids)
	c.si[e] = err == nil && len(f) == 0
	c.otra[e] = a.ahora().Add(max(a.t.Copiar, 20*time.Since(ini)))
	return c.si[e]
}
