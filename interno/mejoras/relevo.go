package mejoras

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"colmena/interno/aspirantes"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// DeOtra prepara el paso a una aspirante (interno/aspirantes): su modelo, con lo que ha aprendido, hace los mismos trabajos que hace ahora el de la red, y desde entonces se le enseña a ella. Lo demás, como De.
func DeOtra(ctx context.Context, traer vigencias.Traer, u vigencias.Vigencia, a aspirantes.Aspirante, sabe []byte, donde string) (h Hecha, err error) {
	m, err := a.Modelo()
	if err != nil {
		return h, err
	}
	motor, err := aSuMotor(sabe, m)
	if err != nil {
		return h, err
	}
	p := tipos.Parche{Tipo: "lora", Archivo: nombreDeOtra(a), Bytes: int64(len(motor)), Sha256: sobre.ID(motor), Escala: "1.0", Fuentes: []string{donde + "/" + sobre.ID(motor)}, Etiqueta: etiqueta, Aprendido: sobre.ID(sabe)}
	if h, err = conSuModelo(ctx, traer, u, a, p); err != nil {
		return h, err
	}
	h.Ficheros[p.Sha256], h.Ficheros[p.Aprendido] = motor, sabe
	return h, nil
}

// nombreDeOtra es el del fichero con lo aprendido por una aspirante. No puede ser el del que se usa ahora: durante el cambio hacen falta los dos.
func nombreDeOtra(a aspirantes.Aspirante) string { return "red-" + a.ID()[:8] + "-1.gguf" }

func conSuModelo(ctx context.Context, traer vigencias.Traer, u vigencias.Vigencia, a aspirantes.Aspirante, p tipos.Parche) (h Hecha, err error) {
	man, err := cambiar([]byte(a.Manifiesto), "parche", p)
	if err != nil {
		return h, err
	}
	h.Ficheros = map[string][]byte{}
	if err := h.poner(ctx, traer, u, man); err != nil {
		return h, err
	}
	i := slices.IndexFunc(h.Trabajos, func(t vigencias.Trabajo) bool { return t.Tipo == vigencias.Intentos })
	if i < 0 {
		return h, errors.New("la vigencia de ahora no tiene ningún trabajo que sepa hacer este programa")
	}
	for j := range h.Trabajos {
		h.Trabajos[j].Aspirante = ""
	}
	h.Trabajos[i].Aspirante = a.ID()
	return h, nil
}

// SoloElRelevo comprueba que una vigencia sea, letra por letra, la que escribiría DeOtra, menos dónde se publica lo aprendido: así quien la propone no cuela nada más. Que el fichero del motor salga de lo aprendido
// lo mira Comprobar.
func SoloElRelevo(ctx context.Context, traer vigencias.Traer, u, v vigencias.Vigencia, a aspirantes.Aspirante) error {
	nuevo, _, err := Ficha(ctx, traer, v)
	if err != nil {
		return err
	}
	p := nuevo.Parche
	if p == nil || p.Tipo != "lora" || p.Escala != "1.0" || p.Etiqueta != etiqueta || p.Archivo != nombreDeOtra(a) || len(p.Fuentes) < 1 || len(p.Fuentes) > maxFuentes {
		return fmt.Errorf("lo aprendido no está puesto en la ficha como toca: su fichero se tiene que llamar «%s»", nombreDeOtra(a))
	}
	h, err := conSuModelo(ctx, traer, u, a, *p)
	if err != nil {
		return err
	}
	if !slices.Equal(h.Trabajos, v.Trabajos) {
		return errors.New("cambia algo más que la IA: con esa aspirante, los trabajos y la ficha del modelo serían otros")
	}
	return nil
}
