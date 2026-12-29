//go:build !unix

package motor

// SinVolcados no hace nada aquí: Windows solo guarda copias de la memoria si alguien lo ha pedido.
func SinVolcados() {}
