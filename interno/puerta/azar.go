package puerta

import (
	"context"
	"encoding/hex"
	"net/http"
	"strconv"
	"time"

	"colmena/interno/azar"
	"colmena/interno/libro"
)

// Una puerta da también el azar público del que sale el orden de los nueve puestos, para quien enseña en casa y no llega a drand: sin él elegiría carrera por lo que dicen sus mesas. Va como lo da drand, con su firma, y quien lo recibe la comprueba
// (enlace.ConPuertas).

// getAzar da una ronda, si es de las que dicen el orden de la semana de ahora, de la de antes o de la siguiente. Con cualquier otra, se podría poner a la puerta a pedir rondas sin parar.
func (p *Puerta) getAzar(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseUint(r.PathValue("ronda"), 10, 64)
	if err != nil || p.c.Azar == nil || !p.esDelOrden(n) {
		p.falla(w, r, http.StatusNotFound, "ronda", "De esa ronda no sale el orden de los puestos de estas semanas, o todavía no ha salido.")
		return
	}
	ctx, fin := context.WithTimeout(r.Context(), 8*time.Second)
	defer fin()
	v, err := p.c.Azar.Pedir(ctx, n)
	if err != nil || len(v.Firma) == 0 { // el de las pruebas de una sola máquina no lleva firma: nadie lo podría comprobar
		p.falla(w, r, http.StatusServiceUnavailable, "azar", "Esta puerta no consigue ahora el azar público. Prueba con otra.")
		return
	}
	escribirJSON(w, r, http.StatusOK, map[string]any{"round": v.Ronda, "signature": hex.EncodeToString(v.Firma)})
}

func (p *Puerta) esDelOrden(n uint64) bool {
	reglas, ahora := &libro.Reglas{Red: p.c.Red}, p.ahora().Unix()
	hoy := max(0, ahora+reglas.CortesiaCarreras()-p.c.Red.Contratos.Genesis) / p.c.Red.Perfil.Epoca()
	for e := max(0, hoy-1); e <= hoy+1; e++ {
		if n == reglas.RondaDelOrden(uint32(e)) {
			return azar.Instante(n) <= ahora
		}
	}
	return false
}
