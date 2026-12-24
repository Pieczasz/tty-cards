package gametest

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
	"testing/cryptotest"

	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

type ForeignAction struct{}

func (ForeignAction) Name() string { return "gametest.ForeignAction" }

// SeedDeals lets rapid replay every deal and first seat. It seeds the whole process, so its test cannot be parallel.
func SeedDeals(t *testing.T, rt *rapid.T) {
	t.Helper()
	cryptotest.SetGlobalRandom(t, rapid.Uint64().Draw(rt, "deal seed"))
}

type TB interface {
	require.TestingT
	Helper()
}

func Extra[E any](t TB, s *game.State) E {
	t.Helper()
	e, ok := s.Extra.(E)
	require.True(t, ok, "state.Extra is %T, not %T", s.Extra, e)
	return e
}

type LogSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *LogSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p) //nolint:wrapcheck // bytes.Buffer never fails a write
}

const SinkLobby = "TESTLOBBY"

func (s *LogSink) Logger() *slog.Logger {
	h := slog.NewJSONHandler(s, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(h).With("lobby", SinkLobby, "game", "test")
}

func (s *LogSink) Records(t TB) []map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	dec := json.NewDecoder(bytes.NewReader(s.buf.Bytes()))
	for dec.More() {
		var rec map[string]any
		require.NoError(t, dec.Decode(&rec))
		out = append(out, rec)
	}
	return out
}
