//go:build pruebas

package puerta

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"colmena/interno/puerta/enlace"
	"colmena/interno/puerta/falsos"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// Los recibos por repasar llevan los acuses de los puestos que los ofrecen. Uno o dos puestos que mientan no
// mandan trabajo a nadie, y ninguno puede hacer pasar por suyo el acuse de otro.
func TestRepasosConAcuses(t *testing.T) {
	red := falsos.NuevaRed(1, 2, 1, 20)
	liq := red.Red.Contratos.Liquidador
	const turno = 7
	recibo := func() (tipos.Sobre, string) {
		k := falsos.Clave()
		s, _ := sobre.Cerrar(k, tipos.TRecibo, tipos.Recibo{V: 1, Red: liq, Nodo: falsos.Dir(k), Turno: turno})
		b, _ := sobre.B64.DecodeString(s.C)
		return s, sobre.ID(b)
	}
	claves := red.ClavesDePuestos()
	acuse := func(i int, id string) tipos.Sobre {
		s, _ := sobre.Cerrar(claves[i], tipos.TAcuse, tipos.Acuse{V: 1, Red: liq, T: tipos.TRecibo, ID: id, Ms: time.Now().UnixMilli()})
		return s
	}
	bueno, idBueno := recibo()
	dedos, idDos := recibo()
	var inventados []tipos.Sobre
	var ids []string
	for range 300 {
		s, id := recibo()
		inventados, ids = append(inventados, s), append(ids, id)
	}
	x := montar(t, red, func(c *Config) {
		for i := range tipos.NumPuestos {
			c.Puestos[i] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var l []enlace.Repaso
				switch {
				case i < 2: // mienten, contestan los primeros y llenan la lista
					l = append(l, enlace.Repaso{Recibo: dedos, Acuses: []tipos.Sobre{acuse(i, idDos)}})
					for j, s := range inventados[:255] {
						l = append(l, enlace.Repaso{Recibo: s, Acuses: []tipos.Sobre{acuse(i, ids[j])}, Puestos: 9})
					}
				case i == 2: // copia el acuse de otro puesto
					time.Sleep(50 * time.Millisecond)
					l = []enlace.Repaso{{Recibo: dedos, Acuses: []tipos.Sobre{acuse(1, idDos)}}, {Recibo: bueno, Acuses: []tipos.Sobre{acuse(0, idBueno)}}}
				case i == 3: // no lo demuestra, o demuestra otra cosa
					l = []enlace.Repaso{{Recibo: dedos}, {Recibo: bueno, Acuses: []tipos.Sobre{acuse(3, idDos)}}}
				default:
					time.Sleep(50 * time.Millisecond)
					l = []enlace.Repaso{{Recibo: bueno, Acuses: []tipos.Sobre{acuse(i, idBueno), acuse(1, idBueno)}}}
				}
				json.NewEncoder(w).Encode(enlace.RespuestaRepasos{Repasos: l})
			})
		}
	})
	r, ok := x.p.unirRepasos(context.Background(), turno, falsos.Dir(falsos.Clave()))
	if !ok || len(r.Repasos) != 1 {
		t.Fatalf("se ofrecen %d", len(r.Repasos))
	}
	y := r.Repasos[0]
	if y.Recibo != bueno || y.Puestos != 5 || len(y.Acuses) != 5 {
		t.Fatalf("%d puestos, %d acuses", y.Puestos, len(y.Acuses))
	}
	// Quien repasa lo comprueba por su cuenta con lo que recibe.
	ac := &enlace.Acuses{Red: liq, T: tipos.TRecibo, ID: idBueno, Puestos: Puestos(red.Red)}
	if ac.Suma(y.Acuses) != 5 {
		t.Fatal("acuses que no valen")
	}
}

// Que un ordenador no está de alta solo se le dice si lo dicen seis puestos: si no, bastaría con unos pocos que mintieran para tenerlo firmando altas sin parar.
func TestSinAltaLoDicenSeis(t *testing.T) {
	for dicen, quiero := range map[int]bool{0: false, 5: false, 6: true, 9: true} {
		x := montar(t, falsos.NuevaRed(1, 2, 1, 20), func(c *Config) {
			for i := range tipos.NumPuestos {
				c.Puestos[i] = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					json.NewEncoder(w).Encode(enlace.RespuestaRepasos{Repasos: []enlace.Repaso{}, SinAlta: i < dicen})
				})
			}
		})
		if r, ok := x.p.unirRepasos(context.Background(), 7, falsos.Dir(falsos.Clave())); !ok || r.SinAlta != quiero {
			t.Errorf("lo dicen %d puestos, y la puerta dice %v", dicen, r.SinAlta)
		}
	}
}
