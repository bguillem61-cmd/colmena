package carreras

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"colmena/interno/aprendido"
	"colmena/interno/premios"
)

// Lo que aprende una carrera, como fichero. Lo da cualquiera de sus mesas mientras está encendida, y no hay que fiarse de ella: la huella de cada paso está en la
// cadena de apuntes firmados.

// Hasta es un paso de una carrera: hasta dónde había llegado su cadena, y la forma de lo que se aprende en ella.
type Hasta struct {
	Conf   premios.Conf
	Paso   int // cuántos pasos se habían cerrado
	Apunte string
	Fin    bool // con él acabó la carrera
	Visto
	formas map[string][2]int
}

// hastaDe mira el último paso de una cadena, o el que se diga.
func hastaDe(ajustes []byte, r *premios.Registros, apunte string) (h Hasta, err error) {
	var x struct {
		Formas map[string][2]int `json:"formas"`
	}
	if err := json.Unmarshal(ajustes, &x); err != nil {
		return h, errors.New("los ajustes de la carrera no dicen bien qué forma tiene lo que se aprende")
	}
	h.Conf, h.formas = r.Conf, x.Formas
	for _, e := range r.Cadena {
		if e.Paso {
			h.Paso, h.Apunte, h.Fin, h.Visto = h.Paso+1, e.ID, e.Fin, Visto{e.Ms, e.Huella, r.Conf.ParteDe}
		}
		if e.ID == apunte {
			if !e.Paso {
				return h, errors.New("ese apunte no cierra ningún paso")
			}
			return h, nil
		}
	}
	switch {
	case apunte != "":
		return h, premios.ErrOtraCadena
	case h.Paso == 0:
		return h, errors.New("esa carrera no ha dado todavía ningún paso")
	}
	return h, nil
}

// vale dice si unos números son los que había aprendido la carrera en ese paso, y los escribe como fichero.
func (h Hasta) vale(plano []byte) ([]byte, error) {
	if x := sha256.Sum256(plano); hex.EncodeToString(x[:]) != h.Huella {
		return nil, errors.New("eso no es lo que había aprendido la carrera en ese paso: su huella es otra")
	}
	return aprendido.DePlano(h.formas, plano)
}

func (h Hasta) ocupa() (n int) {
	for _, f := range h.formas {
		n += 4 * f[0] * f[1]
	}
	return n
}

// copia es donde deja una mesa lo aprendido hasta un paso. Lo puede leer cualquiera.
func (h Hasta) copia() string {
	return fmt.Sprintf("copias/paso-%05d/anadido/adapter_model.safetensors", h.Paso)
}

// DeCarpeta lee una carrera de la carpeta de una mesa: hasta dónde llegó, o hasta el apunte que se diga, y lo que había aprendido entonces.
func DeCarpeta(dir, apunte string) (h Hasta, sabe []byte, err error) {
	b, err := os.ReadFile(filepath.Join(dir, premios.FAjustes))
	if err != nil {
		return h, nil, err
	}
	r, err := premios.Abrir(dir, apunte)
	if err != nil {
		return h, nil, err
	}
	if h, err = hastaDe(b, r, apunte); err != nil {
		return h, nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(h.copia()))); err == nil && h.Es(b) == nil {
		return h, b, nil
	}
	// La copia se hace cada varios pasos y al acabar. Si no está, el estado que guarda la mesa después de cada uno.
	var e struct {
		Paso    int    `json:"paso"`
		Archivo string `json:"archivo"`
	}
	if b, err = os.ReadFile(filepath.Join(dir, "estado.json")); err == nil {
		err = json.Unmarshal(b, &e)
	}
	if err == nil && (e.Paso != h.Paso || !strings.HasPrefix(e.Archivo, "estado-") || strings.ContainsAny(e.Archivo, `/\`)) {
		err = fmt.Errorf("la mesa va por el paso %d", e.Paso)
	}
	if err == nil {
		b, err = os.ReadFile(filepath.Join(dir, e.Archivo+"-pub.npy")) // una cabecera corta y, detrás, los números
	}
	if n := h.ocupa(); err == nil && len(b) > n {
		if sabe, err = h.vale(b[len(b)-n:]); err == nil {
			return h, sabe, nil
		}
	}
	return h, nil, errors.Join(fmt.Errorf("en %s no está lo aprendido en el paso %d", dir, h.Paso), err)
}

// En mira una carrera en quien la guarde: una mesa, o la puerta de un puesto (con /v1/carrera/ID detrás). Baja su cadena comprobando que cada apunte vaya firmado y
// siga al anterior, hasta el que se diga o hasta el final. id puede ir vacío: la que tenga esa mesa.
func En(ctx context.Context, h *http.Client, base, id, apunte string) (Hasta, error) {
	g := &Guarda{l: LimitesNormales}
	f := fuente{g: g, http: h, base: base}
	b, err := f.pedir(ctx, "/config", maxAjustes)
	if err != nil {
		return Hasta{}, err
	}
	conf, err := premios.LeerConf(b)
	if err == nil && id != "" && conf.ID != id { // esa mesa va ya por otra carrera, pero puede que guarde la que se busca
		if b, err = f.pedir(ctx, "/config?c="+id, maxAjustes); err == nil {
			conf, err = premios.LeerConf(b)
		}
	}
	if err != nil || id != "" && conf.ID != id {
		return Hasta{}, errors.Join(errors.New("eso no es la carrera que dice"), err)
	}
	r := &premios.Registros{Conf: conf}
	for {
		l, err := f.apuntes(ctx, conf.ID, len(r.Cadena))
		if err != nil {
			return Hasta{}, err
		}
		for _, e := range l {
			if err := r.Seguir(e); err != nil {
				return Hasta{}, err
			}
			if e.Linea = nil; e.ID == apunte {
				return hastaDe(b, r, apunte)
			}
		}
		if len(l) == 0 {
			return hastaDe(b, r, apunte)
		}
	}
}

// DeMesa pide a una mesa lo que había aprendido la carrera en ese paso.
func (h Hasta) DeMesa(ctx context.Context, c *http.Client, base string) ([]byte, error) {
	f := fuente{g: &Guarda{l: LimitesNormales}, http: c, base: base}
	max := int64(h.ocupa()) + 1<<20
	b, err := f.pedir(ctx, fmt.Sprintf("/anadido?c=%s&paso=%d", h.Conf.ID, h.Paso), max)
	if err == nil {
		if len(b) < 4 || int64(binary.LittleEndian.Uint32(b)) > int64(len(b)-4) {
			return nil, errors.New("no se entiende lo que da esa mesa")
		}
		return h.vale(b[4+binary.LittleEndian.Uint32(b):])
	}
	b, err2 := f.pedir(ctx, "/fichero?ruta="+h.copia()+"&c="+h.Conf.ID, max) // de los pasos de hace rato, y de las carreras de antes, solo quedan las copias
	if err2 != nil {
		return nil, errors.Join(err, err2)
	}
	return h.Limpio(b)
}

// Limpio da un fichero con lo que había aprendido la carrera en ese paso, escrito como lo escribe su mesa: así a todos les sale el mismo, se lo dé quien se lo dé.
func (h Hasta) Limpio(sabe []byte) ([]byte, error) {
	plano, err := aprendido.Numeros(sabe)
	if err != nil {
		return nil, err
	}
	return h.vale(plano)
}

// HastaDe mira una carrera de las que se guardan aquí, hasta uno de sus apuntes.
func (g *Guarda) HastaDe(id, apunte string) (Hasta, error) {
	k := g.carrera(id)
	if k == nil {
		return Hasta{}, fmt.Errorf("%w: no conozco esa carrera", premios.ErrFaltan)
	}
	b, err := os.ReadFile(filepath.Join(k.dir, premios.FAjustes))
	if err != nil {
		return Hasta{}, err
	}
	return hastaDe(b, k.registros(), apunte)
}

// Es dice si un fichero es justo lo que había aprendido la carrera en ese paso.
func (h Hasta) Es(sabe []byte) error {
	x, err := aprendido.Huella(sabe)
	if err == nil && x != h.Huella {
		err = errors.New("eso no es lo que había aprendido la carrera en ese paso: su huella es otra")
	}
	return err
}

// ClienteDeMesas es con el que se habla con una mesa, que va por http y con su número. Fuera de las pruebas de una sola máquina no se conecta con direcciones internas.
func ClienteDeMesas(local bool) *http.Client { return clienteDeMesas(local) }
