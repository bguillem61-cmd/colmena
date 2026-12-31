package acciones

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"colmena/interno/aprendido"
	"colmena/interno/notas"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

// semanasDeNota son las que se miran hacia atrás para encontrar la nota de lo que se quiere sumar al modelo.
const semanasDeNota = 60

// RevisarMejora mira lo que un cambio de modelo le suma al de todos. En una red que paga por enseñar solo puede ser algo que haya aprendido ella: con una nota
// aprobada que diga que mejora, y con el fichero que abre el motor llevando justo esos números. La nota ya comprobó que salió de una carrera (carreras.Repetidor).
func RevisarMejora(ctx context.Context, con Config, l vigencias.Lista, nuevo tipos.Manifiesto) error {
	p := nuevo.Parche
	if con.Red.Perfil.Ensenar.Parte == 0 || p == nil {
		return nil
	}
	b, err := vigencias.Pedir(ctx, con.Traer, l.Ultima().Trabajos[0].Manifiesto, "")
	if err != nil {
		return fmt.Errorf("no consigo la ficha del modelo de ahora: %w", err)
	}
	var antes tipos.Manifiesto
	if err := json.Unmarshal(b, &antes); err != nil {
		return err
	}
	q := antes.Parche
	mismo := strings.EqualFold(antes.Modelo.Sha256, nuevo.Modelo.Sha256)
	switch {
	case q != nil && mismo && strings.EqualFold(q.Sha256, p.Sha256) && q.Tipo == p.Tipo && q.Escala == p.Escala && q.Sigue() == p.Sigue():
		return nil // sigue la misma
	case !mismo:
		return errors.New("cambia a la vez el modelo y lo aprendido, que era para el de antes: primero uno y después lo otro")
	case p.Aprendido == "":
		return errors.New("la ficha no dice de qué fichero salió lo que se le suma al modelo")
	case p.Tipo != "lora" || p.Escala != "1" && p.Escala != "1.0":
		return errors.New("lo aprendido se suma tal cual, y la ficha dice otra cosa")
	case q != nil && p.Archivo == q.Archivo: // durante el cambio hacen falta los dos: uno taparía al otro
		return fmt.Errorf("lo aprendido se llama igual que lo de ahora, «%s»: hay que ponerle otro nombre", p.Archivo)
	}
	n, err := notaDe(ctx, con, strings.ToLower(p.Aprendido))
	if err != nil {
		return err
	}
	if n.Mejora <= 0 {
		return fmt.Errorf("según la nota de la semana %d, con eso el modelo no mejora", n.Semana)
	}
	err = errors.New("la ficha no dice de dónde bajarlo")
	var motor, suyo []byte
	for _, u := range p.Fuentes {
		var e1, e2 error
		motor, e1 = vigencias.Pedir(ctx, con.Traer, strings.ToLower(p.Sha256), u)
		suyo, e2 = vigencias.Pedir(ctx, con.Traer, strings.ToLower(p.Aprendido), vigencias.Junto(u, strings.ToLower(p.Aprendido)))
		if err = errors.Join(e1, e2); err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("no consigo lo aprendido, o el fichero del motor: %w", err)
	}
	if int64(len(motor)) != p.Bytes {
		return fmt.Errorf("la ficha dice que el fichero del motor ocupa %d bytes y son %d", p.Bytes, len(motor))
	}
	return aprendido.Iguales(suyo, motor)
}

// notaDe busca la nota aprobada en la que se examinó un fichero.
func notaDe(ctx context.Context, con Config, sha string) (*notas.Aprobada, error) {
	ahora, err := con.Cadena.Ahora(ctx)
	if err != nil {
		return nil, err
	}
	c, p := con.Red.Contratos, con.Red.Perfil
	hoy := max(ahora-c.Genesis, 0) / p.Epoca()
	for e := hoy; e >= 0 && e > hoy-semanasDeNota; e-- {
		n, _, err := notas.DeLaSemana(ctx, con.Red, con.Cadena, con.Traer, uint32(e), c.Genesis+(e+1)*p.Epoca()+diasMadurez*p.Dia)
		if err != nil {
			return nil, err
		}
		if n != nil && n.Despues == sha {
			return n, nil
		}
	}
	return nil, errors.New("eso no lo ha examinado nadie: hace falta que los puestos aprueben antes su nota")
}
