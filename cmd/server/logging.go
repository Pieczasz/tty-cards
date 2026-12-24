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
	otel.SetErrorHandler(telemetryFailureHandler())
	slog.SetDefault(slog.New(slog.NewMultiHandler(
		stderr,
		levelGate{Handler: otelslog.NewHandler("tty-cards"), level: level},
	)))
}

// Stderr only: sent over OTLP too, an export failure would be the next failing export's payload.
// Without a time, because Alloy drops a stderr record that opens with one as a duplicate of its OTLP copy.
func telemetryFailureHandler() otel.ErrorHandlerFunc {
	stderrOnly := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{ReplaceAttr: withoutTime}))
	return func(err error) { stderrOnly.Error("telemetry export failed", "error", err) }
}

func withoutTime(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 0 && attr.Key == slog.TimeKey {
		return slog.Attr{}
	}
	return attr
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
