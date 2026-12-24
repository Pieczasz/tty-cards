package uno

import (
	"strconv"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleEnter_AWildOpensThePickerAndTheNextEnterCommits(t *testing.T) {
	t.Parallel()

	for _, rank := range []deck.Rank{logic.Wild, logic.WildDrawFour} {
		t.Run(strconv.Itoa(int(rank)), func(t *testing.T) {
			t.Parallel()
			m := &model{Picker: colorPicker}
			m.Base.MyTurn = true
			m.Base.Hand = []deck.Card{{Rank: rank}}

			_, _ = m.Update(tuitest.Key("enter"))
			require.True(t, m.Picker.Open, "a wild asks which colour it becomes")
			require.Equal(t, 0, m.Picker.Cursor, "the picker opens on the first colour")

			_, _ = m.Update(tuitest.Key("down"))
			_, _ = m.Update(tuitest.Key("right"))
			require.Equal(t, 3, m.Picker.Cursor)
			_, _ = m.Update(tuitest.Key("enter"))
			assert.False(t, m.Picker.Open, "committing closes the picker whatever the engine says")
			assert.Error(t, m.ActionErr)
		})
	}
}
