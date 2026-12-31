package motor

import (
	"testing"

	"colmena/interno/tipos"
)

// El modelo grande va entero a una tarjeta de 24 GB libre, sin sus especialistas a una de 12, y si no cabe de ninguna forma, al procesador.
func TestDondeCabeElModeloDeEspecialistas(t *testing.T) {
	var man tipos.Manifiesto
	man.Modelo.Bytes, man.Modelo.Especialistas, man.Modelo.Memoria = 22360456160, 19671285760, 24500000000
	man.Parche = &tipos.Parche{Bytes: 38374432}
	g := func(texto, clase string, libre int64) Grafica {
		return Grafica{ID: "Vulkan0", Texto: texto, Clase: clase, Total: libre << 20, Libre: libre << 20}
	}
	for _, c := range []struct {
		nombre      string
		l           []Grafica
		fuera, cabe bool
	}{
		{"RTX 4090 libre", []Grafica{g("NVIDIA GeForce RTX 4090", "vulkan-nvidia", 23800)}, false, true},
		{"RTX 3060 de 12 GB", []Grafica{g("NVIDIA GeForce RTX 3060", "vulkan-nvidia", 11800)}, true, true},
		{"RTX 4090 ocupada", []Grafica{g("NVIDIA GeForce RTX 4090", "vulkan-nvidia", 15000)}, true, true},
		{"tarjeta de 4 GB", []Grafica{g("NVIDIA GeForce GTX 1650", "vulkan-nvidia", 3900)}, false, false},
		{"la que va dentro del procesador", []Grafica{g("Intel(R) UHD Graphics 770", "vulkan-intel", 30000)}, false, false},
		{"Radeon de verdad", []Grafica{g("AMD Radeon RX 7900 XTX (RADV NAVI31)", "vulkan-amd", 24400)}, false, true},
		{"Radeon de portátil", []Grafica{g("AMD Radeon 780M Graphics (RADV PHOENIX)", "vulkan-amd", 30000)}, false, false},
		{"Mac con 36 GB", []Grafica{g("Apple M4 Max", "metal", 27648)}, false, true},
		{"la grande y la pequeña", []Grafica{g("NVIDIA GeForce RTX 3060", "vulkan-nvidia", 11800), g("NVIDIA GeForce RTX 3090", "vulkan-nvidia", 24000)}, false, true},
		{"ninguna", nil, false, false},
	} {
		x, fuera, cabe := dondeCabe(c.l, man)
		if fuera != c.fuera || cabe != c.cabe {
			t.Errorf("%s: fuera %v, cabe %v", c.nombre, fuera, cabe)
		}
		if c.nombre == "la grande y la pequeña" && x.Libre != 24000<<20 {
			t.Errorf("%s: ha elegido %s", c.nombre, x.Texto)
		}
	}
	man.Modelo.Especialistas = 0 // un modelo normal no se parte
	if _, _, cabe := dondeCabe([]Grafica{g("NVIDIA GeForce RTX 3060", "vulkan-nvidia", 11800)}, man); cabe {
		t.Error("un modelo sin especialistas no puede ir a medias")
	}
	if VarianteMotor(man) != "" {
		t.Error("el modelo de siempre usa el motor de siempre")
	}
}

func TestMemoriaConTarjeta(t *testing.T) {
	var man tipos.Manifiesto
	man.Modelo.Bytes, man.Modelo.Especialistas, man.Modelo.Memoria = 22360456160, 19671285760, 24500000000
	l := leerNvidia("NVIDIA GeForce RTX 3060, 12288, 11900\n\nraro\n")
	if len(l) != 1 || l[0].Libre != 11900<<20 {
		t.Fatalf("nvidia-smi mal leído: %+v", l)
	}
	e := Equipo{SO: "linux", Arq: "amd64", RAM: 16 << 30}
	if e.Apto(man) == nil {
		t.Error("con 16 GB y sin tarjeta no se puede")
	}
	if e.Graficas = l; e.Apto(man) == nil {
		t.Error("con 16 GB no caben los especialistas en la memoria")
	}
	if e.RAM = 32 << 30; e.Apto(man) != nil {
		t.Errorf("con 32 GB y 12 de tarjeta sí: %v", e.Apto(man))
	}
	if e.Graficas, e.RAM = leerNvidia("NVIDIA GeForce RTX 3090, 24576, 24100"), 16<<30; e.Apto(man) != nil {
		t.Errorf("con 24 GB de tarjeta bastan 16 de memoria: %v", e.Apto(man))
	}
}
