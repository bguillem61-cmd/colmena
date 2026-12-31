package premios

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

// Carreras inventadas que cumplen todas las reglas de la carrera (mejora/premios/pruebas/sorteos.py), y lo que dijo la propia cadena: a qué aportes les llegó el sorteo y no les tocó
// repaso. Con RED_SORTEOS se miran otras, miles.
func TestElSorteoDeLosRepasosEsElDeLaCarrera(t *testing.T) {
	f, err := os.Open(cmp.Or(os.Getenv("RED_SORTEOS"), "testdata/sorteos.jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	s := bufio.NewScanner(z)
	s.Buffer(nil, 64<<20)
	carreras, libres := 0, 0
	for ; s.Scan(); carreras++ {
		var x struct {
			Conf    string
			Apuntes []struct {
				ID, Quien string
				C         objeto
			}
			SinTocar []string `json:"sin_tocar"`
		}
		if err := json.Unmarshal(s.Bytes(), &x); err != nil {
			t.Fatal(err)
		}
		conf, err := LeerConf([]byte(x.Conf))
		if err != nil {
			t.Fatal(err)
		}
		r := &Registros{Conf: conf}
		for _, y := range x.Apuntes {
			e, err := leerCuerpo(&Apunte{ID: y.ID, Quien: common.HexToAddress(y.Quien), Anterior: palabra(y.C["anterior"]), Paso: true}, y.C)
			if err == nil {
				err = r.Seguir(e)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if da := slices.Sorted(maps.Keys(r.SinTocar())); !slices.Equal(da, x.SinTocar) {
			t.Errorf("en la carrera %d: %d aportes, y son %d", carreras+1, len(da), len(x.SinTocar))
		}
		libres += len(x.SinTocar)
	}
	if s.Err() != nil || carreras == 0 || libres == 0 {
		t.Fatal(s.Err(), carreras, libres)
	}
	t.Logf("%d carreras, con %d aportes a los que no les tocó", carreras, libres)
}
