package nodo

import (
	"crypto/ecdh"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"colmena/interno/cifrado"
	"colmena/interno/puerta/enlace"
	"colmena/interno/sobre"
	"colmena/interno/tipos"
)

// disco guarda las pruebas de todo lo que hace el nodo. Cada fichero se escribe entero y de golpe: un
// corte de luz deja el anterior o el nuevo, nunca uno a medias.
//
//	alta.json               última alta firmada y sus acuses
//	turno.json              tareas terminadas del turno en curso
//	hoy.json                cuenta del día, para enseñarla
//	ficheros/<sha256>       manifiesto, campaña y banco
//	pendientes/<...>        recibos y dictámenes a los que aún les falta algo
//	pruebas/<época>/<...>   recibos y dictámenes terminados, con sus acuses, comprimidos
type disco struct {
	dir string
	mu  sync.Mutex
}

func abrirDisco(dir string) (*disco, error) {
	d := &disco{dir: filepath.Join(dir, "nodo")}
	for _, x := range []string{d.dir, d.ruta("ficheros"), d.ruta("pruebas"), d.ruta("pendientes")} {
		if err := os.MkdirAll(x, 0o700); err != nil {
			return nil, fmt.Errorf("no puedo escribir en la carpeta de datos: %w", err)
		}
	}
	return d, nil
}

func (d *disco) ruta(p ...string) string { return filepath.Join(append([]string{d.dir}, p...)...) }

func escribir(ruta string, b []byte) error {
	t, err := os.CreateTemp(filepath.Dir(ruta), ".nuevo-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if e := t.Sync(); err == nil {
		err = e
	}
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(t.Name(), ruta)
}

func (d *disco) escribirJSON(ruta string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return escribir(ruta, b)
}

func leerJSON(ruta string, v any) error {
	b, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// claveX lee o crea la clave de cifrado de un equipo que contesta.
func (d *disco) claveX() (*ecdh.PrivateKey, error) {
	r := d.ruta("clave_x")
	b, err := os.ReadFile(r)
	if errors.Is(err, os.ErrNotExist) {
		k, err := cifrado.NuevaClave()
		if err != nil {
			return nil, err
		}
		return k, escribir(r, []byte(sobre.B64.EncodeToString(k.Bytes())))
	}
	if err != nil {
		return nil, err
	}
	x, err := sobre.B64.DecodeString(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, errors.New("la clave de cifrado guardada está dañada")
	}
	return ecdh.X25519().NewPrivateKey(x)
}

func (d *disco) cuentaDelDia(dia string) CuentaDelDia {
	var c CuentaDelDia
	if leerJSON(d.ruta("hoy.json"), &c) != nil || c.Dia != dia {
		return CuentaDelDia{Dia: dia}
	}
	return c
}

// cuentaDeSiempre: quien ya trabajaba con un programa de antes, que no la llevaba, empieza por lo de hoy.
func (d *disco) cuentaDeSiempre(hoy CuentaDelDia) CuentaDelDia {
	var c CuentaDelDia
	if leerJSON(d.ruta("siempre.json"), &c) != nil || c.Dia == "" {
		return hoy
	}
	return c
}

func (d *disco) guardarCuenta(hoy, siempre CuentaDelDia) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.escribirJSON(d.ruta("hoy.json"), hoy) // son solo para enseñarlas: si falla no se pierde nada importante
	d.escribirJSON(d.ruta("siempre.json"), siempre)
}

// prueba es un objeto firmado con lo que demuestra que llegó a tiempo.
type prueba struct {
	Sobre      tipos.Sobre `json:"sobre"`
	Turno      uint64      `json:"turno"`
	Epoca      uint32      `json:"epoca"`
	Final      tipos.Final `json:"final"`       // incompleto mientras faltan acuses
	Limite     int64       `json:"limite_ms"`   // hasta cuándo dan acuse los puestos
	Cierre     int64       `json:"cierre_ms"`   // hasta cuándo aceptan un objeto ya final
	Guardado   int         `json:"guardado_en"` // puestos que tienen el objeto final
	Abandonada string      `json:"abandonada,omitempty"`
}

func (p *prueba) id() string {
	b, _ := sobre.B64.DecodeString(p.Sobre.C)
	return sobre.ID(b)
}

func (p *prueba) esFinal() bool { return len(p.Final.Acuses) >= tipos.Quorum }
func (p *prueba) terminada() bool {
	return p.Abandonada != "" || p.esFinal() && p.Guardado >= tipos.Quorum
}
func (p *prueba) nombre() string {
	return fmt.Sprintf("%d-%s-%s.json", p.Turno, p.Sobre.T, p.id()[:16])
}

// guardarPrueba escribe una prueba: en «pendientes» mientras le falte algo y en «pruebas» al terminar.
func (d *disco) guardarPrueba(p *prueba) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	pend := d.ruta("pendientes", p.nombre())
	if !p.terminada() {
		return d.escribirJSON(pend, p)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	dir := d.ruta("pruebas", strconv.FormatUint(uint64(p.Epoca), 10))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := escribir(filepath.Join(dir, p.nombre()+".gz"), enlace.Comprimir(b)); err != nil {
		return err
	}
	if err := os.Remove(pend); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// leerPendientes devuelve lo que quedó a medias. Lo dañado se aparta con otro nombre.
func (d *disco) leerPendientes() []*prueba {
	rs, _ := filepath.Glob(d.ruta("pendientes", "*.json"))
	var v []*prueba
	for _, r := range rs {
		var p prueba
		if err := leerJSON(r, &p); err != nil || p.Sobre.C == "" {
			os.Rename(r, r+".danado")
			continue
		}
		v = append(v, &p)
	}
	return v
}

// rutasPruebas son los ficheros de las pruebas de una época, ya terminadas.
func (d *disco) rutasPruebas(epoca uint32) ([]string, error) {
	return filepath.Glob(d.ruta("pruebas", strconv.FormatUint(uint64(epoca), 10), "*.json.gz"))
}

func leerPrueba(ruta string) (*prueba, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := enlace.Descomprimir(f, 16<<20)
	var p prueba
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if err != nil {
		return nil, fmt.Errorf("prueba dañada %s: %w", filepath.Base(ruta), err)
	}
	return &p, nil
}

// borrarEpoca elimina las pruebas de una época vieja, ya cobrada.
func (d *disco) borrarEpoca(e uint32) error {
	return os.RemoveAll(d.ruta("pruebas", strconv.FormatUint(uint64(e), 10)))
}

func (d *disco) fichero(sha string) ([]byte, bool) {
	if !enlace.EsID(sha) {
		return nil, false
	}
	b, err := os.ReadFile(d.ruta("ficheros", sha))
	return b, err == nil && sobre.ID(b) == sha
}

func (d *disco) guardarFichero(sha string, b []byte) error {
	return escribir(d.ruta("ficheros", sha), b)
}
