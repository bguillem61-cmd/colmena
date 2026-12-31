package carreras

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"colmena/interno/aprendido"
	"colmena/interno/azar"
	"colmena/interno/examenes"
	"colmena/interno/notas"
	"colmena/interno/premios"
	"colmena/interno/premios/falsa"
	"colmena/interno/sobre"

	"github.com/ethereum/go-ethereum/crypto"
)

type azarFijo struct{}

func (azarFijo) Pedir(_ context.Context, ronda uint64) (azar.Valor, error) {
	return azar.Valor{Ronda: ronda, Azar: [32]byte{0xab}}, nil
}

func paquete(ficheros ...string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	t := tar.NewWriter(z)
	for _, f := range ficheros {
		x := []byte("de " + f)
		if err := t.WriteHeader(&tar.Header{Name: f, Mode: 0o644, Size: int64(len(x)), Typeflag: tar.TypeReg}); err != nil {
			panic(err)
		}
		t.Write(x)
	}
	t.Close()
	z.Close()
	return b.Bytes()
}

// unAprendido es un añadido de una sola matriz con esos números.
func unAprendido(n ...float32) []byte {
	h := fmt.Sprintf(`{"base_model.model.model.layers.0.mlp.gate_proj.lora_A.weight":{"dtype":"F32","shape":[1,%d],"data_offsets":[0,%d]}}`, len(n), 4*len(n))
	b := append(binary.LittleEndian.AppendUint64(nil, uint64(len(h))), h...)
	for _, x := range n {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
	}
	return b
}

func huellaDe(b []byte) string {
	h, err := aprendido.Huella(b)
	if err != nil {
		panic(err)
	}
	return h
}

// Una nota solo sale si se examina lo que aprendió esa carrera, las preguntas son de después de lo aprendido, el examen es el que se publicó y la cuenta da lo mismo.
func TestRepetirUnaNota(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("el programa de mentira es un guion de sh")
	}
	d := t.TempDir()
	guion := filepath.Join(d, "python")
	// Dice lo que haya en el fichero «dice» y sale con lo que ponga «sale», pero solo si le llega lo que tiene que llegarle.
	os.WriteFile(guion, fmt.Appendf(nil, `#!/bin/sh
test "$1 $3 $4 $6 $8" = "-s premios.nota comprobar --ronda --azar" || { echo "mal llamado: $*" >&2; exit 9; }
test "$7" = "100" && test "$9" = "ab%s" && test "$(cat "$5/respuestas/base/respuestas.jsonl")" = "de respuestas/base/respuestas.jsonl" || { echo "NO SALE: no es ese examen" >&2; exit 1; }
test -z "$SECRETO" || { echo "ve los secretos" >&2; exit 9; }
cat %s/dice; cat %s/error >&2; exit $(cat %s/sale)
`, strings.Repeat("00", 31), d, d, d), 0o755)
	t.Setenv("SECRETO", "clave")
	contesta := func(dice, falla, sale string) {
		for n, x := range map[string]string{"dice": dice, "error": falla, "sale": sale} {
			os.WriteFile(filepath.Join(d, n), []byte(x), 0o644)
		}
	}
	bueno := paquete(deUnExamen...)
	da, sabe := bueno, unAprendido(1, 2)
	v := Visto{azar.Instante(100)*1000 - 1, huellaDe(sabe), strings.Repeat("c", 64)}
	usaba := []string{"", strings.Repeat("d", 64)} // esa semana cambió: antes, el modelo tal cual. La carrera seguía a otra y partió de algo que no usaba la red
	r := Repetidor{Azar: azarFijo{}, Usaba: func(context.Context, uint32) ([]string, error) { return usaba, nil }, Preparar: func(context.Context) (Entorno, error) { return Entorno{Python: guion, Codigo: d}, nil },
		Traer: func(_ context.Context, sha, donde string) ([]byte, error) {
			if donde == "https://red.ejemplo/notas/7/"+sobre.ID(sabe) {
				return sabe, nil
			}
			return da, nil
		},
		Paso: func(context.Context, string, string) (Visto, error) { return v, nil }}
	n := notas.Nota{Ronda: 100, Examen: sobre.ID(bueno), Mejora: 4210, Antes: usaba[1], Despues: sobre.ID(sabe), Donde: "https://red.ejemplo/notas/7/examen.tar.gz"}
	mira := func(que, dice string) {
		t.Helper()
		err := r.Repetir(t.Context(), n)
		if dice == "" && err != nil || dice != "" && (err == nil || !strings.Contains(err.Error(), dice)) {
			t.Errorf("%s: %v", que, err)
		}
	}
	contesta("Preparando…\n"+`{"mejora": 4210, "preguntas": 1500}`+"\n", "", "0")
	mira("la buena", "")
	v.Ms++
	mira("la ronda sale justo al acabar", "antes de acabar lo que se examina")
	v.Ms--
	n.Antes = v.ParteDe
	mira("compara con algo que no usaba la red", "lo de antes no es lo que usaba la red esa semana")
	n.Antes = ""
	mira("compara con lo que se usaba al empezar la semana", "")
	n.Antes = usaba[1]
	v.Huella = huellaDe(unAprendido(1, 3))
	mira("examina algo que no salió de la carrera", "no es lo que había aprendido esa carrera en ese paso")
	v.Huella = huellaDe(sabe)
	sabe = append(sabe, 0)
	mira("da otro fichero", "no consigo lo que se ha examinado")
	n.Despues = sobre.ID(sabe)
	mira("no es un añadido", "no es un añadido como los que salen de una carrera")
	sabe = sabe[:len(sabe)-1]
	n.Despues = sobre.ID(sabe)
	contesta(`{"mejora": 4209}`, "", "0")
	mira("sale otra mejora", "dice que mejora 4210 milésimas, y al repetir la cuenta salen 4209")
	contesta(`{}`, "", "0")
	mira("no dice la mejora", "no dice cuánto mejora")
	contesta("", "NO SALE: las preguntas no son las que salen de esa ronda\n", "1")
	if err := r.Repetir(t.Context(), n); !errors.Is(err, ErrNota) || !strings.Contains(err.Error(), "las preguntas no son") {
		t.Error(err)
	}
	var m Memoria
	veces, traer := 0, r.Traer
	r.Traer = func(ctx context.Context, sha, donde string) ([]byte, error) {
		if sha == n.Examen {
			veces++
		}
		return traer(ctx, sha, donde)
	}
	for range 3 {
		if err := m.Repetir(t.Context(), r, n); !errors.Is(err, ErrNota) {
			t.Error(err)
		}
	}
	if otra := n; veces != 1 {
		t.Errorf("la misma nota se ha mirado %d veces", veces)
	} else if otra.Mejora++; !errors.Is(m.Repetir(t.Context(), r, otra), ErrNota) || veces != 2 {
		t.Error("otra nota no se ha mirado")
	}
	contesta("", "Traceback\nMemoryError\n", "1")
	for range 2 {
		if otra := n; m.Repetir(t.Context(), r, func() notas.Nota { otra.Semana = 99; return otra }()) == nil {
			t.Error("vale sin haberla podido mirar")
		}
	}
	if veces != 4 {
		t.Errorf("un fallo de aquí se da por visto: %d veces", veces)
	}
	if err := r.Repetir(t.Context(), n); err == nil || errors.Is(err, ErrNota) {
		t.Error("un fallo del programa no es culpa de la nota:", err)
	}
	contesta(`{"mejora": 4210}`, "", "0")
	da = paquete(deUnExamen[1:]...)
	mira("otro paquete", "su sha256 es otro")
	for que, x := range map[string][]string{"faltan": deUnExamen[1:], "algo que no toca": append([]string{"../../fuera.txt"}, deUnExamen...), "dos veces": append([]string{deUnExamen[0]}, deUnExamen...)} {
		da = paquete(x...)
		n.Examen = sobre.ID(da)
		mira(que, map[string]string{"faltan": "le faltan ficheros"}[que]+map[bool]string{true: "", false: "algo que no toca"}[que == "faltan"])
	}
	da = []byte("no es un paquete")
	n.Examen = sobre.ID(da)
	mira("basura", "bien comprimido")
	if _, err := os.Stat(filepath.Join(filepath.Dir(os.TempDir()), "fuera.txt")); err == nil {
		t.Error("se ha escrito fuera de su carpeta")
	}
}

// La de una aspirante: sale de los exámenes que firman los que enseñan, y en ella no se puede decir otra cosa que lo que sale, ni compararla con lo que no toca.
func TestRepetirLaNotaDeUnaAspirante(t *testing.T) {
	const donde = "https://red.ejemplo/v1/ficheros/"
	ella, sabe, otra := falsa.IA("ella"), unAprendido(1, 2), strings.Repeat("7", 64)
	esta := map[string][]byte{sobre.ID(sabe): sabe, ella.ID(): ella.Fichero()}
	n := notas.Nota{V: 1, Red: "0x" + strings.Repeat("a1", 20), Semana: 3, Carrera: strings.Repeat("c", 64), Apunte: strings.Repeat("d", 64), Despues: sobre.ID(sabe), Ronda: 100, Mejora: 4000, Aspirante: ella.ID(), Supera: 7000, Respaldo: 900}
	e := examenes.Encargo{V: 1, Red: n.Red, Semana: n.Semana, Carrera: n.Carrera, Apunte: n.Apunte, Huella: huellaDe(sabe), Despues: n.Despues, Ronda: n.Ronda, Preguntas: 1, Aspirante: ella.ID(), Usa: strings.Repeat("d", 64), Respaldo: 900}
	junta := func(e examenes.Encargo) string {
		p := examenes.Paquete{Encargo: e, Examenes: map[string][]byte{}}
		for range 3 {
			k, _ := crypto.GenerateKey()
			c := strings.ToLower(crypto.PubkeyToAddress(k.PublicKey).Hex())
			r := `{"fichas":1,"final":"eog","texto":"x"}`
			b := fmt.Appendf(examenes.Cabeza{Encargo: e, Cuenta: c}.Linea(), "\n"+`{"id":"P-0001","partida":%s,"red":%s,"suya":%s}`+"\n", r, r, r)
			f := examenes.Firmado{Cuenta: c, Sha256: sobre.ID(b)}
			f.Firma, _ = sobre.FirmarTexto(k, examenes.TextoAFirmar(e, f.Sha256))
			p.Firmas, p.Examenes[c] = append(p.Firmas, f), b
		}
		slices.SortFunc(p.Firmas, func(a, b examenes.Firmado) int { return strings.Compare(a.Cuenta, b.Cuenta) })
		b, err := p.Fichero()
		if err != nil {
			t.Fatal(err)
		}
		esta[sobre.ID(b)] = b
		return sobre.ID(b)
	}
	r := Repetidor{Azar: azarFijo{}, Usaba: func(context.Context, uint32) ([]string, error) { return []string{"", e.Usa}, nil },
		Paso: func(context.Context, string, string) (Visto, error) {
			return Visto{azar.Instante(100)*1000 - 1, e.Huella, ""}, nil
		},
		Traer: func(_ context.Context, sha, _ string) ([]byte, error) {
			if b, hay := esta[sha]; hay {
				return b, nil
			}
			return nil, errors.New("no está")
		},
		Corregir: func(_ context.Context, _ [32]byte, l [][]byte) ([]examenes.Corregido, error) {
			return []examenes.Corregido{{Mejora: 4000, Supera: 9000}, {Mejora: 5000, Supera: 7000}}, nil
		}}
	n.Examen, n.Donde = junta(e), donde+"examen"
	if err := r.Repetir(t.Context(), n); err != nil {
		t.Fatal("la buena: ", err)
	}
	for que, x := range map[string]struct {
		f    func(*notas.Nota, *examenes.Encargo)
		dice string
	}{
		"supera más de lo que sale":             {func(n *notas.Nota, _ *examenes.Encargo) { n.Supera++ }, "supera a la IA de la red en 7001 milésimas"},
		"dice más respaldo que sus exámenes":    {func(n *notas.Nota, _ *examenes.Encargo) { n.Respaldo++ }, "no son de lo que dice la nota"},
		"empeora y no sale":                     {func(n *notas.Nota, _ *examenes.Encargo) { n.Empeora = true }, "no dice bien si empeora"},
		"partió de otra cosa":                   {func(n *notas.Nota, e *examenes.Encargo) { n.Antes, e.Antes = otra, otra }, "de lo que partió la aspirante"},
		"se la compara con lo que no usa nadie": {func(_ *notas.Nota, e *examenes.Encargo) { e.Usa = otra }, "no se la compara con lo que usaba la red"},
		"su fichero no lo da nadie":             {func(n *notas.Nota, e *examenes.Encargo) { n.Aspirante, e.Aspirante = otra, otra }, "no consigo el fichero de la aspirante"},
	} {
		m, d := n, e
		if x.f(&m, &d); d != e {
			m.Examen = junta(d)
		}
		if err := r.Repetir(t.Context(), m); err == nil || !strings.Contains(err.Error(), x.dice) {
			t.Errorf("%s: %v", que, err)
		}
	}
}

// Un paso se puede mirar en la puerta de cualquier puesto, y no vale que se lo invente.
func TestUnPasoEnLaPuertaDeOtro(t *testing.T) {
	c := deTresPasos(t, "una")
	mesa := httptest.NewServer(c)
	defer mesa.Close()
	g := guarda(t, &comprobadorFalso{}, func(x *Config) { x.Mesas = mesas(mesa.URL) })
	g.Paso(t.Context())
	m := http.NewServeMux()
	g.Rutas(m)
	s := httptest.NewServer(m)
	defer s.Close()
	u, _ := g.La(c.ID)
	dos := u.Registros.Cadena[1].ID
	quiero := Visto{2000, u.Registros.Cadena[1].Huella, ""}
	if v, err := PasoEn(t.Context(), http.DefaultClient, s.URL, c.ID, dos); err != nil || v != quiero || len(v.Huella) != 64 {
		t.Error(v, err)
	}
	if v, ok := g.PasoDe(c.ID, dos); !ok || v != quiero {
		t.Error(v, ok)
	}
	if _, err := PasoEn(t.Context(), http.DefaultClient, s.URL, c.ID, strings.Repeat("a", 64)); !errors.Is(err, premios.ErrOtraCadena) {
		t.Error(err)
	}
	otra := falsa.Nueva(t.TempDir(), "otra", quien("x"), "")
	if _, err := PasoEn(t.Context(), http.DefaultClient, s.URL, otra.ID, dos); err == nil {
		t.Error("da un paso de una carrera que no tiene")
	}
}
