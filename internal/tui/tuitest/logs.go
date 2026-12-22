package tuitest

import (
	"context"
	"log"
	"log/slog"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

type Record struct {
	Level   slog.Level
	Message string
	Ctx     context.Context //nolint:containedctx // the context is what a test inspects
}

type Logs struct {
	mu      sync.Mutex
	records []Record
}

// slog.Default is process-wide, so a test calling CaptureLogs cannot run in parallel.
func CaptureLogs(t *testing.T) *Logs {
	t.Helper()
	logs := &Logs{}
	original, out, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(logs))
	// SetDefault repoints the log package too, and restoring the slog handler does not point it back.
	t.Cleanup(func() {
		slog.SetDefault(original)
		log.SetOutput(out)
		log.SetFlags(flags)
	})
	return logs
}

func (l *Logs) AtLeast(level slog.Level) []Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Record
	for _, r := range l.records {
		if r.Level >= level {
			out = append(out, r)
		}
	}
	return out
}

func (l *Logs) Enabled(context.Context, slog.Level) bool { return true }

func (l *Logs) Handle(ctx context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, Record{Level: r.Level, Message: r.Message, Ctx: ctx})
	return nil
}

func (l *Logs) WithAttrs([]slog.Attr) slog.Handler { return l }

func (l *Logs) WithGroup(string) slog.Handler { return l }

func TracedContext(t *testing.T) context.Context {
	t.Helper()
	return trace.ContextWithSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1}, TraceFlags: trace.FlagsSampled,
	}))
}

func (r Record) SameTrace(ctx context.Context) bool {
	want := trace.SpanContextFromContext(ctx)
	return want.IsValid() && r.Ctx != nil && trace.SpanContextFromContext(r.Ctx).TraceID() == want.TraceID()
}
