//go:build !unix

package claves

import "os"

func mismoDueno(*os.File, string) error { return nil } // en Windows los permisos los da la carpeta
