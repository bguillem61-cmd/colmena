//go:build windows || linux

package app

import (
	"image"
	"runtime"
	"slices"
	"time"

	"fyne.io/systray"
)

// ponerIcono pone el icono junto al reloj y devuelve cómo quitarlo.
func (a *App) ponerIcono() (quitar func()) {
	if !hayBandeja() {
		a.mu.Lock()
		a.sinIcono = true
		a.mu.Unlock()
		return func() {}
	}
	fin := make(chan struct{})
	go func() {
		runtime.LockOSThread() // Windows: la ventana y sus mensajes son de un solo hilo
		defer runtime.UnlockOSThread()
		defer close(fin)
		systray.SetTitle(Nombre) // en Linux, con qué nombre sale en la lista de iconos del escritorio
		systray.Run(a.menu, nil)
	}()
	return func() {
		systray.Quit()
		select {
		case <-fin:
		case <-time.After(2 * time.Second):
		}
	}
}

// iconoBandeja da el dibujo en el formato de cada sistema. Windows toma del .ico, según la pantalla, uno del doble de
// tamaño del que enseña.
func iconoBandeja(m marca) []byte {
	if runtime.GOOS != "windows" {
		// La biblioteca le cambia el color a los puntos medio transparentes: aquí no los hay. Los bordes suaves los
		// pone el escritorio al reducir el dibujo, que va grande para eso.
		im := dibujarMarca(96, m, tintasMarca[m])
		for i := 3; i < len(im.Pix); i += 4 {
			im.Pix[i] = im.Pix[i] >> 7 * 255
		}
		return aPNG(im)
	}
	var ims []*image.NRGBA
	for _, l := range []int{16, 20, 24, 32, 40, 48, 64} {
		ims = append(ims, dibujarMarca(l, m, tintasMarca[m]))
	}
	return ico(ims)
}

// menu pone las opciones y vuelve enseguida: en Linux el menú no se enseña hasta que esta función acaba.
func (a *App) menu() {
	systray.SetIcon(iconoBandeja(marcaParado))
	systray.SetTooltip(Nombre)
	estado := systray.AddMenuItem("Abriendo…", "")
	estado.Disable()
	systray.AddSeparator()
	abrir := systray.AddMenuItem("Abrir la página", "")
	boton := systray.AddMenuItem("Empezar", "")
	boton.Hide() // lo enseña atender si se puede ayudar
	systray.AddSeparator()
	salir := systray.AddMenuItem("Cerrar el programa", "")
	systray.SetOnTapped(a.abrirPagina)
	go a.atender(estado, abrir, boton, salir)
}

// atender pone al día el menú y hace lo que la persona pulse.
func (a *App) atender(estado, abrir, boton, salir *systray.MenuItem) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	visto, puesta, encendido, puede := "", marcaParado, false, false
	for vuelta := 0; ; vuelta++ {
		e := a.Estado()
		if s := Frase(e); s != visto {
			visto = s
			estado.SetTitle(recortarLetras(s, 140))
			systray.SetTooltip(recortarLetras(Nombre+". "+s, 120))
		}
		if si := slices.Contains(e.Funciones, "trabajar"); si != puede { // la cartera se puede recuperar sin cerrar el programa
			if puede = si; si {
				boton.Show()
			} else {
				boton.Hide()
			}
		}
		// Las primeras veces se pone aunque no cambie: si el icono llega justo mientras Linux prepara la bandeja, la biblioteca lo pierde.
		if m := marcaDe(e); m != puesta || vuelta < 3 {
			puesta = m
			systray.SetIcon(iconoBandeja(m))
		}
		if e.Encendido != encendido {
			encendido = e.Encendido
			if encendido {
				boton.SetTitle("Parar")
			} else {
				boton.SetTitle("Empezar")
			}
		}
		select {
		case <-t.C:
		case <-abrir.ClickedCh:
			a.abrirPagina()
		case <-boton.ClickedCh:
			if encendido {
				_ = a.Parar()
			} else if err := a.Empezar(false, ""); err != nil {
				a.abrirPagina() // falta aceptar el aviso u otra cosa que se explica en la página
			}
		case <-salir.ClickedCh:
			a.salir()
			return
		case <-a.ctx.Done():
			return
		}
	}
}
