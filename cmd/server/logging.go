package main

import (
	"context"
	"log/slog"
	"os"

	"go.opentelemetry.io/contrib/bridges/otelslog"
)

func installLogging(level slog.Level) {
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level}),
		levelGate{Handler: otelslog.NewHandler("tty-cards"), level: level},
	)))
}

type levelGate struct {
	slog.Handler
	level slog.Level
}

func (g levelGate) Enabled(_ context.Context, l slog.Level) bool { return l >= g.level }

func (g levelGate) WithAttrs(attrs []slog.Attr) slog.Handler {
	return levelGate{Handler: g.Handler.WithAttrs(attrs), level: g.level}
}

func (g levelGate) WithGroup(name string) slog.Handler {
	return levelGate{Handler: g.Handler.WithGroup(name), level: g.level}
}
