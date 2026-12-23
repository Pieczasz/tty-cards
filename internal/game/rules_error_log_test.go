package game

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEngine_ARulesErrorFromASubmittedMoveIsLoggedOnceWithItsCause(t *testing.T) {
	t.Parallel()
	logs := &lockedBuffer{}
	engine := NewEngine(&applyFailsRules{&timeoutRules{}}, []*Player{{ID: "a"}, {ID: "b"}}, WithLogger(slog.New(slog.NewJSONHandler(logs, nil))))
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	require.ErrorContains(t, engine.SubmitAction(engine.CurrentPlayerID(), namedAction{name: "boom"}), "rules bug")

	assert.Equal(t, EndReasonRulesError, engine.EndReason())
	records := logs.records(t)
	require.Len(t, records, 1, "the operator must learn why the table ended")
	assert.Contains(t, records[0]["error"], "rules bug")
}
