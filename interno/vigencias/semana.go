package vigencias

// PrimeroDeSemana es el primer turno de la primera semana de la red que no empieza antes de ese: ahí puede empezar una vigencia que cambia de IA.
func (l Lista) PrimeroDeSemana(turno uint64) uint64 {
	genesis, dura := l.red.Contratos.Genesis, l.red.Perfil.Epoca()
	for e := max(l.Inicio(turno)-genesis, 0) / dura; ; e++ {
		if t := l.TurnoDesde(genesis + e*dura); t >= turno {
			return t
		}
	}
}

// IA es el nombre de la IA a la que se enseña con una vigencia; vacío, la de siempre.
func (l Lista) IA(v Vigencia) string { return l.ia(v) }
