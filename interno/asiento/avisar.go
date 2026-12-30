package asiento

// Avisar apunta entre los problemas de este puesto algo que ha visto otra pieza del servidor. Sin texto, ya está resuelto.
func (a *Asiento) Avisar(asunto, texto string) {
	if texto == "" {
		a.resuelto(asunto)
	} else {
		a.problema(asunto, texto, nil)
	}
}
