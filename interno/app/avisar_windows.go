//go:build windows

package app

import "errors"

// AvisarSistema: en Windows basta con el icono y su texto; los avisos emergentes piden un registro
// del programa que aún no se hace.
func AvisarSistema(string, string) error { return errors.New("sin avisos emergentes en Windows") }
