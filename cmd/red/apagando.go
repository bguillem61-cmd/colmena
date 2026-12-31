package main

import (
	"context"
	"log/slog"
	"strings"
)

// callaAlApagar es un registro que, cuando el servidor ya se está apagando, no enseña como un fallo lo que se queda a medias por eso.
type callaAlApagar struct {
	slog.Handler
	ctx context.Context
}

func (h callaAlApagar) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn && h.ctx.Err() != nil {
		cortado := strings.Contains(r.Message, context.Canceled.Error())
		r.Attrs(func(a slog.Attr) bool {
			cortado = cortado || strings.Contains(a.Value.String(), context.Canceled.Error())
			return !cortado
		})
		if cortado {
			return nil
		}
	}
	return h.Handler.Handle(ctx, r)
}

func (h callaAlApagar) WithAttrs(l []slog.Attr) slog.Handler {
	return callaAlApagar{h.Handler.WithAttrs(l), h.ctx}
}

func (h callaAlApagar) WithGroup(n string) slog.Handler {
	return callaAlApagar{h.Handler.WithGroup(n), h.ctx}
}
