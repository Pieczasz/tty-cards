package main

import (
	"context"
	"log/slog"
	"os"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel"
)

func installLogging(level slog.Level) {
	stderr := slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	// Stderr only: sent over OTLP too, an export failure would be the next failing export's payload.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.New(stderr).Error("telemetry export failed", "error", err)
	}))
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		stderr,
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
