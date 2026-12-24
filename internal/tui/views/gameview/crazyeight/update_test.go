package crazyeight

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleEnter_AnEightOpensThePickerAndTheNextEnterCommits(t *testing.T) {
	t.Parallel()
	m := &model{Picker: suitPicker}
	m.Base.MyTurn = true
	m.Base.Hand = []deck.Card{{Rank: deck.Eight, Suit: deck.Spades}}

	_, _ = m.Update(tuitest.Key("enter"))
	require.True(t, m.Picker.Open, "an eight asks which suit it becomes")
	require.Equal(t, 0, m.Picker.Cursor, "the picker opens on the first suit")

	_, _ = m.Update(tuitest.Key("down"))
	require.Equal(t, 2, m.Picker.Cursor)
	_, _ = m.Update(tuitest.Key("enter"))
	assert.False(t, m.Picker.Open, "committing closes the picker whatever the engine says")
	assert.Error(t, m.ActionErr)
}
