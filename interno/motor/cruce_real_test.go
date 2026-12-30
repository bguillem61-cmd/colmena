package motor

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"colmena/interno/tipos"
)

// TestRealCruce mide cuánto cambian las cuentas de un ordenador a otro con el mismo modelo, que es de donde salen los umbrales de su manifiesto.
//
//	MOTOR_ESCRIBIR=1 MOTOR_CRUCE=c.json MOTOR_BANCO=banco.jsonl …   escribe respuestas a los primeros ejercicios, con azar público
//	MOTOR_CRUCE=c.json …                                            en otro ordenador, las repasa; una línea por respuesta: «CRUCE {…}»
func TestRealCruce(t *testing.T) {
	f := os.Getenv("MOTOR_CRUCE")
	if f == "" {
		t.Skip("solo con MOTOR_CRUCE")
	}
	m, cfg := abrirReal(t)
	ctx, man := context.Background(), cfg.Manifiesto
	n, _ := strconv.Atoi(os.Getenv("MOTOR_CUANTAS"))
	largo, _ := strconv.Atoi(os.Getenv("MOTOR_FICHAS"))
	n, largo = max(n, 1), max(largo, 16)
	if os.Getenv("MOTOR_ESCRIBIR") == "1" {
		b, err := os.ReadFile(os.Getenv("MOTOR_BANCO"))
		if err != nil {
			t.Fatal(err)
		}
		j := juego{Motor: VersionMotor, Modelo: man.Modelo.Sha256}
		d := json.NewDecoder(bytes.NewReader(b))
		for i := 0; i < n && d.More(); i++ {
			var x tipos.Ejercicio
			if err := d.Decode(&x); err != nil {
				t.Fatal(err)
			}
			ms := []Mensaje{{"usuario", x.Enunciado}}
			if x.Sistema != "" {
				ms = []Mensaje{{"sistema", x.Sistema}, ms[0]}
			}
			e, err := Entrada(ctx, m, man, ms)
			if err != nil {
				t.Fatal(err)
			}
			q := Peticion{Entrada: e, MaxFichas: largo, Muestreo: muestreo(man, int64(1000+i), false)}
			r, err := m.Generar(ctx, q, nil)
			if err != nil {
				t.Fatal(err)
			}
			j.Casos = append(j.Casos, referencia{Entrada: e, TMil: q.Muestreo.TMil, MinPMil: q.Muestreo.MinPMil, K: q.Muestreo.K, Semilla: strconv.Itoa(1000 + i), Max: largo, Fichas: r.Fichas, Fin: r.Fin})
		}
		b, _ = json.Marshal(j)
		if err := os.WriteFile(f, b, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("escritas %d", len(j.Casos))
		return
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	var j juego
	if err := json.Unmarshal(b, &j); err != nil {
		t.Fatal(err)
	}
	var suma, peso int64
	for i, c := range j.Casos {
		s, _ := strconv.ParseInt(c.Semilla, 10, 64)
		v, err := m.Revisar(ctx, Peticion{Entrada: c.Entrada, MaxFichas: c.Max, Muestreo: Muestreo{TMil: c.TMil, MinPMil: c.MinPMil, K: c.K, Semilla: s}}, Respuesta{Fichas: c.Fichas, Fin: c.Fin, W: tipos.SinDicha})
		if err != nil {
			t.Fatal(err)
		}
		suma, peso = suma+v.SumaM, peso+v.SumaW
		t.Logf("CRUCE {\"i\":%d,\"n\":%d,\"m\":%d,\"w\":%d,\"d\":%d,\"r\":%d,\"marca\":%q}", i, v.N, v.SumaM, v.SumaW, v.MaxD, v.SumaM*1000/max(v.SumaW, 1), v.Marca)
	}
	t.Logf("CRUCE total: %d respuestas, r = %d milésimas, clase %s", len(j.Casos), suma*1000/max(peso, 1), m.Info().Clase)
}
