//go:build windows

package app

import (
	"context"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procLastInput  = user32.NewProc("GetLastInputInfo")
	procTick       = kernel32.NewProc("GetTickCount")
	procPower      = kernel32.NewProc("GetSystemPowerStatus")
	procExecState  = kernel32.NewProc("SetThreadExecutionState")
	procMemoria    = kernel32.NewProc("GlobalMemoryStatusEx")
	procConsoleWin = kernel32.NewProc("GetConsoleWindow")
)

type ultimaEntrada struct {
	tamano uint32
	hora   uint32
}

type estadoEnergia struct {
	enchufe      byte // 0 no, 1 sí, 255 no se sabe
	bateria      byte // 128 = no tiene batería
	porCiento    byte
	ahorro       byte
	segundos     uint32
	segundosLlen uint32
}

func leerSenales(context.Context) Senales {
	var s Senales
	e := ultimaEntrada{}
	e.tamano = uint32(unsafe.Sizeof(e))
	if r, _, _ := procLastInput.Call(uintptr(unsafe.Pointer(&e))); r != 0 {
		t, _, _ := procTick.Call()
		// Resta de 32 bits: sigue bien cuando el contador da la vuelta (cada 49 días).
		s.Uso, s.Inactivo = UsoConocido, time.Duration(uint32(t)-e.hora)*time.Millisecond
	}
	var p estadoEnergia
	if r, _, _ := procPower.Call(uintptr(unsafe.Pointer(&p))); r != 0 {
		switch {
		case p.enchufe == 1, p.bateria == 128:
			s.Energia = Enchufado
		case p.enchufe == 0:
			s.Energia = ConBateria
		}
	}
	return s
}
