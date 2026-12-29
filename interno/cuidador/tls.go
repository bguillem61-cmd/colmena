package cuidador

import (
	"crypto/tls"
	"net"
)

func tlsEscucha(dir string, c *tls.Config) (net.Listener, error) {
	l, err := net.Listen("tcp", dir)
	if err != nil {
		return nil, err
	}
	return tls.NewListener(l, c), nil
}
