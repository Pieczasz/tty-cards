package game

import (
	"log/slog"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEngine_ARulesErrorFromASubmittedMoveIsLoggedOnceWithItsCause(t *testing.T) {
	t.Parallel()
	records := &countingHandler{}
	engine := NewEngine(&applyFailsRules{&timeoutRules{}}, []*Player{{ID: "a"}, {ID: "b"}}, WithLogger(records.logger()))
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	require.ErrorContains(t, engine.SubmitAction(engine.CurrentPlayerID(), namedAction{name: "boom"}), "rules bug")

	assert.Equal(t, EndReasonRulesError, engine.EndReason())
	require.Len(t, records.messages(), 1, "the operator must learn why the table ended")
	assert.Contains(t, records.messages()[0], "rules bug")
}

type countingHandler struct {
	mu  sync.Mutex
	got []string
}

func (h *countingHandler) Write(p []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.got = append(h.got, string(p))
	return len(p), nil
}

func (h *countingHandler) logger() *slog.Logger { return slog.New(slog.NewTextHandler(h, nil)) }

func (h *countingHandler) messages() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}
