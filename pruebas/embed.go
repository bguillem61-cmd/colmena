// Paquete pruebas: solo para que contable2.py viaje dentro del programa. Lo usan mejora/enjambre/encontrar.py, para leer la cadena, y
// mejora/premios, para repetir las cuentas con un programa escrito aparte.
package pruebas

import _ "embed"

// Contable2 es pruebas/contable2.py.
//
//go:embed contable2.py
var Contable2 []byte
