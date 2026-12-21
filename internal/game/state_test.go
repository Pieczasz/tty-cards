package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type tableState struct{ hand int }

func TestExtraOf_ReturnsTheStateTheRulesStored(t *testing.T) {
	t.Parallel()
	stored := &tableState{hand: 3}
	state := &State{Extra: stored}

	assert.Same(t, stored, ExtraOf[tableState](state))
}

func TestExtraOf_PanicsOnAStateTheRulesDidNotStore(t *testing.T) {
	t.Parallel()
	state := &State{Extra: "another game's state"}

	assert.PanicsWithValue(t, "state.Extra is string, the rules expect *game.tableState", func() {
		ExtraOf[tableState](state)
	})
}
