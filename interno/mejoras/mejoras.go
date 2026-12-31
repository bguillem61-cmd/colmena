// Paquete mejoras: lo que ha aprendido la red en una carrera pasa a ser el modelo de todos.
//
// Es un cambio de modelo como los demás (interno/vigencias): lo mismo que hay ahora, con otra cosa sumada. Aquí está cómo se hace y qué tiene que cumplir. No depende
// de quién lo haga ni dónde: de los mismos datos salen siempre los mismos ficheros, byte a byte. Por eso cada puesto lo comprueba haciéndolo otra vez.
package mejoras

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"colmena/interno/aprendido"
	"colmena/interno/descarga"
	"colmena/interno/perfil"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
	"colmena/interno/vigencias"
)

const (
	etiqueta   = "experimental"
	maxFuentes = 8
)

// Hecha es una mejora ya preparada.
type Hecha struct {
	Trabajos []vigencias.Trabajo
	Modelo   tipos.Manifiesto
	Ficheros map[string][]byte // todo lo que hay que publicar para que la usen los demás, por su sha256
}

// De prepara la mejora de una vigencia: su mismo modelo y sus mismos trabajos, sumando lo que dice sabe, que es lo aprendido tal como salió de la carrera. donde es la
// carpeta de internet en la que se va a poder bajar todo, cada fichero con su sha256 por nombre.
func De(ctx context.Context, traer vigencias.Traer, u vigencias.Vigencia, sabe []byte, donde string) (h Hecha, err error) {
	ahora, crudo, err := Ficha(ctx, traer, u)
	if err != nil {
		return h, err
	}
	motor, err := aSuMotor(sabe, ahora)
	if err != nil {
		return h, err
	}
	p := tipos.Parche{Tipo: "lora", Archivo: otroNombre(ahora), Bytes: int64(len(motor)), Sha256: sobre.ID(motor), Escala: "1.0", Fuentes: []string{donde + "/" + sobre.ID(motor)},
		Etiqueta: etiqueta, Aprendido: sobre.ID(sabe)}
	if ahora.Parche.Sigue() == p.Aprendido {
		return h, errors.New("eso es justo lo que ya usa la red")
	}
	h.Ficheros = map[string][]byte{p.Sha256: motor, p.Aprendido: sabe}
	man, err := cambiar(crudo, "parche", p)
	if err != nil {
		return h, err
	}
	return h, h.poner(ctx, traer, u, man)
}

// poner la ficha de un modelo a los trabajos de una vigencia.
func (h *Hecha) poner(ctx context.Context, traer vigencias.Traer, u vigencias.Vigencia, man []byte) error {
	h.Ficheros[sobre.ID(man)] = man
	if err := json.Unmarshal(man, &h.Modelo); err != nil {
		return err
	}
	for _, t := range u.Trabajos {
		c, err := vigencias.Pedir(ctx, traer, t.Campana, "")
		if err == nil {
			c, err = cambiar(c, "manifiesto", sobre.ID(man))
		}
		if err != nil {
			return fmt.Errorf("la campaña de ahora: %w", err)
		}
		t.Campana, t.Manifiesto = sobre.ID(c), sobre.ID(man)
		h.Ficheros[t.Campana] = c
		h.Trabajos = append(h.Trabajos, t)
	}
	return nil
}

// Ficha del modelo de una vigencia: todos sus trabajos usan el mismo.
func Ficha(ctx context.Context, traer vigencias.Traer, v vigencias.Vigencia) (m tipos.Manifiesto, crudo []byte, err error) {
	if crudo, err = vigencias.Pedir(ctx, traer, v.Trabajos[0].Manifiesto, ""); err != nil {
		return m, nil, fmt.Errorf("no consigo la ficha del modelo: %w", err)
	}
	return m, crudo, json.Unmarshal(crudo, &m)
}

// Usaba son los sha256 de lo aprendido que llevaba el modelo de todos en alguna parte de una semana, y de lo que ya se ha aprobado que lleve después. Con uno de esos se
// compara lo que se examina. «» es el modelo tal como lo dejó quien lo hizo.
func Usaba(ctx context.Context, red perfil.Red, l vigencias.Lista, traer vigencias.Traer, semana uint32) (r []string, err error) {
	valen, empieza := l.Valen(), red.Contratos.Genesis+int64(semana)*red.Perfil.Epoca()
	for i, v := range valen {
		if i+1 < len(valen) && l.Inicio(valen[i+1].Desde) <= empieza {
			continue // para entonces ya se usaba otra
		}
		m, _, err := Ficha(ctx, traer, v)
		if err != nil {
			return nil, err
		}
		r = append(r, m.Parche.Sigue())
	}
	return r, nil
}

func aSuMotor(sabe []byte, m tipos.Manifiesto) ([]byte, error) {
	x, err := aprendido.DeOrigen(m.Modelo.Origen)
	if err != nil {
		return nil, err
	}
	return aprendido.EnMotor(sabe, x)
}

// cambiar un solo campo de un fichero. Lo demás se queda como está, también lo que este programa no conozca.
func cambiar(b []byte, campo string, valor any) ([]byte, error) {
	x := map[string]json.RawMessage{}
	err := json.Unmarshal(b, &x)
	if err == nil {
		x[campo], err = json.Marshal(valor)
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(x)
}

var reNombre = regexp.MustCompile(`^(.*[^0-9])([0-9]{1,6})\.gguf$`)

// otroNombre para el fichero: mientras se cambia de uno a otro hacen falta los dos. red-grande-1.gguf, red-grande-2.gguf…
func otroNombre(ahora tipos.Manifiesto) string {
	p := ahora.Parche
	if p == nil {
		return "red-1.gguf"
	}
	if x := reNombre.FindStringSubmatch(p.Archivo); x != nil {
		n, _ := strconv.Atoi(x[2])
		return x[1] + strconv.Itoa(n+1) + ".gguf"
	}
	return strings.TrimSuffix(p.Archivo, ".gguf") + "-2.gguf"
}

// Suma dice si de una ficha a la siguiente cambia lo que se le suma al modelo.
func Suma(nuevo, antes tipos.Manifiesto) bool {
	a, b := nuevo.Parche, antes.Parche
	if a == nil {
		return false
	}
	return b == nil || !strings.EqualFold(nuevo.Modelo.Sha256, antes.Modelo.Sha256) || !strings.EqualFold(a.Sha256, b.Sha256) || a.Tipo != b.Tipo || a.Escala != b.Escala || a.Sigue() != b.Sigue()
}

// SoloEso comprueba que de una vigencia a la siguiente no cambia nada más que lo aprendido: ni el modelo, ni cómo se usa, ni los ejercicios, ni lo que vale cada uno. Y que
// lo aprendido está escrito como lo escribe De, menos dónde se publica: así nadie elige cómo se llama en el ordenador de los demás.
func SoloEso(ctx context.Context, traer vigencias.Traer, u, v vigencias.Vigencia) error {
	antes, _, err := Ficha(ctx, traer, u)
	if err != nil {
		return err
	}
	nuevo, crudo, err := Ficha(ctx, traer, v)
	if err != nil {
		return err
	}
	var x map[string]json.RawMessage
	var suyo bytes.Buffer
	b, err := json.Marshal(nuevo.Parche)
	if err != nil || json.Unmarshal(crudo, &x) != nil || json.Compact(&suyo, x["parche"]) != nil || !bytes.Equal(suyo.Bytes(), b) {
		return errors.New("lo aprendido no está escrito en la ficha en la forma acordada")
	}
	if p := nuevo.Parche; p == nil || p.Tipo != "lora" || p.Escala != "1.0" || p.Etiqueta != etiqueta || p.Archivo != otroNombre(antes) || len(p.Fuentes) < 1 || len(p.Fuentes) > maxFuentes {
		return fmt.Errorf("lo aprendido no está puesto en la ficha como toca: su fichero se tiene que llamar «%s»", otroNombre(antes))
	}
	if len(u.Trabajos) != len(v.Trabajos) {
		return errors.New("cambian también los trabajos que se hacen")
	}
	igual := func(a, b, menos string) error {
		x, err := abierto(ctx, traer, a, menos)
		if err != nil {
			return err
		}
		y, err := abierto(ctx, traer, b, menos)
		if err == nil && !reflect.DeepEqual(x, y) {
			err = fmt.Errorf("cambia algo más que lo aprendido: los ficheros %.12s… y %.12s… no dicen lo mismo en lo demás", a, b)
		}
		return err
	}
	for i, t := range v.Trabajos {
		antes := u.Trabajos[i]
		if t.Tipo != antes.Tipo || t.FactorMil != antes.FactorMil {
			return errors.New("cambia también lo que vale cada trabajo")
		}
		if err := errors.Join(igual(antes.Campana, t.Campana, "manifiesto"), igual(antes.Manifiesto, t.Manifiesto, "parche")); err != nil {
			return err
		}
	}
	return nil
}

func abierto(ctx context.Context, traer vigencias.Traer, sha, menos string) (map[string]any, error) {
	b, err := vigencias.Pedir(ctx, traer, sha, "")
	if err != nil {
		return nil, err
	}
	x := map[string]any{}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(&x); err != nil {
		return nil, err
	}
	delete(x, menos)
	return x, nil
}

// Revisar mira que lo que se le suma al modelo sea, byte a byte, lo que dice la ficha que se aprendió, y nada más. sabe es lo aprendido, tal como salió de la carrera.
func Revisar(nuevo, antes tipos.Manifiesto, sabe []byte) error {
	p := nuevo.Parche
	switch {
	case p.Tipo != "lora" || p.Escala != "1" && p.Escala != "1.0":
		return errors.New("lo aprendido se suma tal cual, y la ficha dice otra cosa")
	case antes.Parche != nil && p.Archivo == antes.Parche.Archivo: // durante el cambio hacen falta los dos: uno taparía al otro
		return fmt.Errorf("lo aprendido se llama igual que lo de ahora, «%s»: hay que ponerle otro nombre", p.Archivo)
	case strings.EqualFold(p.Archivo, nuevo.Modelo.Archivo) || !descarga.NombreValido(p.Archivo) || !strings.HasSuffix(p.Archivo, ".gguf"):
		return fmt.Errorf("lo aprendido no se puede llamar «%s»", p.Archivo)
	case sobre.ID(sabe) != strings.ToLower(p.Aprendido):
		return errors.New("eso no es lo aprendido que dice la ficha: su sha256 es otro")
	}
	b, err := aSuMotor(sabe, nuevo)
	if err != nil {
		return err
	}
	if sobre.ID(b) != strings.ToLower(p.Sha256) || int64(len(b)) != p.Bytes {
		return fmt.Errorf("el fichero del motor no lleva justo lo que se aprendió: haciéndolo otra vez salen %d bytes con el sha256 %.12s…, y la ficha dice %d y %.12s…", len(b), sobre.ID(b), p.Bytes, p.Sha256)
	}
	return nil
}

// Comprobar baja lo aprendido que nombra una ficha y el fichero del motor, y mira que sean lo mismo. Los dos tienen que poder bajarse: de las puertas o de donde dice la
// ficha, donde lo aprendido está al lado, con su sha256 por nombre. Da la huella de lo aprendido.
func Comprobar(ctx context.Context, traer vigencias.Traer, nuevo, antes tipos.Manifiesto) (string, error) {
	p := nuevo.Parche
	pedir := func(sha string) (b []byte, err error) {
		sha = strings.ToLower(sha)
		if b, err = vigencias.Pedir(ctx, traer, sha, ""); err == nil {
			return b, nil
		}
		for _, u := range p.Fuentes {
			b, e := vigencias.Pedir(ctx, traer, sha, vigencias.Junto(u, sha))
			if e != nil && sha == strings.ToLower(p.Sha256) {
				b, e = vigencias.Pedir(ctx, traer, sha, u)
			}
			if e == nil {
				return b, nil
			}
			err = errors.Join(err, e)
		}
		return nil, err
	}
	if _, err := pedir(p.Sha256); err != nil {
		return "", fmt.Errorf("no consigo el fichero del motor: %w", err)
	}
	sabe, err := pedir(p.Aprendido)
	if err != nil {
		return "", fmt.Errorf("no consigo lo aprendido: %w", err)
	}
	if err := Revisar(nuevo, antes, sabe); err != nil {
		return "", err
	}
	return aprendido.Huella(sabe)
}
