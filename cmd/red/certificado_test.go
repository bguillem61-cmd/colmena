package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

type queAvisa struct {
	piezaPuesto
	dicho map[string]string
}

func (p queAvisa) Avisar(asunto, texto string) { p.dicho[asunto] = texto }

// Un servidor sin certificado se lo cuenta a quien lo lleva: en la página Estado si tiene algún puesto, y si no, en el registro. Cuando llega, deja de decirlo.
func TestElCertificadoQueFaltaSeCuenta(t *testing.T) {
	var reg bytes.Buffer
	s := &servidor{reg: slog.New(slog.NewTextHandler(&reg, nil))}
	s.gestor = &gestorSillas{s: s}
	s.avisarCertificado("a.sslip.io", "todavía no tengo certificado")
	s.avisarCertificado("a.sslip.io", "")
	if n := strings.Count(reg.String(), "level=WARN"); n != 1 || !strings.Contains(reg.String(), "todavía no tengo certificado") {
		t.Errorf("sin puestos va al registro, una vez: %s", &reg)
	}
	p := queAvisa{dicho: map[string]string{}}
	s.gestor.abiertas[4] = &sillaAbierta{p: p}
	s.avisarCertificado("a.sslip.io", "todavía no tengo certificado")
	if p.dicho["certificado de a.sslip.io"] == "" {
		t.Error("con un puesto no sale en la página Estado")
	}
	s.avisarCertificado("a.sslip.io", "")
	if x, hay := p.dicho["certificado de a.sslip.io"]; !hay || x != "" {
		t.Error("ya hay certificado y lo sigue diciendo")
	}
}
