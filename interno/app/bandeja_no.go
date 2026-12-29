//go:build !windows && !linux

package app

// ponerIcono: en macOS el icono junto al reloj necesita código de C, que esta versión no lleva. Cuando lo lleve, macOS
// quiere una plantilla: systray.SetTemplateIcon con dibujarMarca en negro, que ya deja transparente lo demás.
func (a *App) ponerIcono() (quitar func()) {
	a.mu.Lock()
	a.sinIcono = true
	a.mu.Unlock()
	return func() {}
}
