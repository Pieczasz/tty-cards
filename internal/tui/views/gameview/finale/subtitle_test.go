package finale

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSubtitle_OneLineHoldsEveryTextThatFits(t *testing.T) {
	t.Parallel()
	lines := []textLine{{text: "bob won Uno · 2 players"}, {text: "You finished 2nd of 2"}, {text: "eve left the table"}}
	whole := "bob won Uno · 2 players · You finished 2nd of 2 · eve left the table"

	for _, tc := range []struct {
		name  string
		width int
		want  string
	}{
		{name: "an exact fit", width: 68, want: whole},
		{name: "one cell short drops the last text", width: 67, want: "bob won Uno · 2 players · You finished 2nd of 2"},
		{name: "a later text may fit where a longer one did not", width: 44, want: "bob won Uno · 2 players · eve left the table"},
		{name: "too narrow for the first text", width: 10, want: "bob won..."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := subtitle(lines, 1, tc.width)
			assert.Len(t, got, 1)
			assert.Equal(t, tc.want, got[0].text)
		})
	}
	assert.Len(t, subtitle(lines, 3, 80), 3, "nothing is joined while there is a row for each")
}
