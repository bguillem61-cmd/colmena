package app

import "time"

// Motivos de pausa. La web pone la frase (web/API_LOCAL.md, apartado 3).
const (
	PausaEnUso    = "en_uso"
	PausaSinLuz   = "sin_enchufe"
	PausaPorChat  = "chat"
	PausaPorCalor = "calor"
)

// Decision: si se puede trabajar ahora y, si no, por qué. Nunca hay pausa sin motivo.
type Decision struct {
	Trabajar bool
	Despacio bool   // trabaja a medio gas para no molestar
	Motivo   string // vacío si se trabaja
	SigueEn  *int   // segundos que faltan, si se sabe
	Libre    bool   // nadie usa el ordenador: vuelve el modo normal
}

// Decidir aplica las reglas de pausa. ya = la persona ha pulsado «Seguir ahora, más despacio».
func Decidir(s Senales, a Ajustes, ya bool) Decision {
	espera := time.Duration(a.MinutosLibre) * time.Minute
	libre := s.Uso == SinPersona || s.Uso == UsoConocido && s.Inactivo >= espera
	switch {
	case a.SoloEnchufado && s.Energia == ConBateria:
		return Decision{Motivo: PausaSinLuz, Libre: libre}
	case s.MuyCalor:
		return Decision{Motivo: PausaPorCalor, Libre: libre}
	case !a.PausaEnUso, libre:
		return Decision{Trabajar: true, Libre: libre}
	case ya, s.Uso == UsoDesconocido:
		return Decision{Trabajar: true, Despacio: true}
	}
	d := Decision{Motivo: PausaEnUso}
	if s.Inactivo >= 5*time.Second {
		n := int((espera - s.Inactivo + time.Second - 1) / time.Second)
		d.SigueEn = &n
	}
	return d
}
