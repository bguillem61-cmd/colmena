//go:build pruebas

package falsos

import (
	"encoding/json"
	"math/big"
	"net/http"
	"strings"
	"sync"

	"colmena/interno/libro"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// recargado es lo que cada cuenta ha pasado al uso de la IA. Lo comparten los nueve puestos, como la cadena.
type recargado struct {
	mu sync.Mutex
	m  map[string]*big.Int
}

// Recargar pone a una cuenta estas monedas recargadas, en unidades mínimas.
func (r *Red) Recargar(cuenta string, n *big.Int) {
	r.cargado.mu.Lock()
	defer r.cargado.mu.Unlock()
	if r.cargado.m == nil {
		r.cargado.m = map[string]*big.Int{}
	}
	r.cargado.m[strings.ToLower(cuenta)] = n
}

func (r *Red) cargadoDe(cuenta string) *big.Int {
	r.cargado.mu.Lock()
	defer r.cargado.mu.Unlock()
	if n := r.cargado.m[strings.ToLower(cuenta)]; n != nil {
		return new(big.Int).Set(n)
	}
	return new(big.Int)
}

// queda es lo recargado menos los vales que este puesto ha aceptado. Con el candado tomado.
func (p *Puesto) queda(cuenta string) *big.Int {
	n := p.r.cargadoDe(cuenta)
	for _, o := range p.leido {
		if o.Tipo == tipos.TVale && sobre.Dir(o.Quien) == strings.ToLower(cuenta) {
			n.Sub(n, new(big.Int).Mul(big.NewInt(o.Vale.Fichas), libro.WeiPorFicha))
		}
	}
	return n
}

// valeSinCredito dice si un vale pasa de lo que le queda a su cuenta. Con el candado tomado.
func (p *Puesto) valeSinCredito(o *libro.Objeto) bool {
	return o.Tipo == tipos.TVale && p.queda(sobre.Dir(o.Quien)).Cmp(new(big.Int).Mul(big.NewInt(o.Vale.Fichas), libro.WeiPorFicha)) < 0
}

func (p *Puesto) creditos(w http.ResponseWriter, r *http.Request) {
	if x := p.DiceCredito.Load(); x != nil { // un puesto que miente
		json.NewEncoder(w).Encode(enlace.CreditoVisto{Credito: x})
		return
	}
	p.mu.Lock()
	n := p.queda(r.PathValue("dir"))
	p.mu.Unlock()
	if n.Sign() < 0 {
		n.SetInt64(0)
	}
	s := n.String()
	json.NewEncoder(w).Encode(enlace.CreditoVisto{Credito: &s})
}

func (p *Puesto) vales(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, o := range p.leido {
		if o.Tipo == tipos.TVale && sobre.Dir(o.Quien) == strings.ToLower(r.PathValue("cuenta")) && o.Vale.Pregunta == r.PathValue("pregunta") {
			_, final := p.fin[id]
			json.NewEncoder(w).Encode(enlace.ValeVisto{ID: id, Final: final})
			return
		}
	}
	p.mal(w, http.StatusNotFound, "no_esta", "no lo tengo")
}

func (p *Puesto) cuentas(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{"pendiente_fichas": 7, "estimado": "0", "listo": "0", "cobrado": "0", "pagos": []any{}, "credito": "123"})
}
