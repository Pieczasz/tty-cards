package gameview

import (
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchOverTitle(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "MATCH COMPLETE - alice wins", MatchOverTitle("alice"))
	assert.Equal(t, "MATCH COMPLETE", MatchOverTitle(""), "a match with no winner names nobody")
}

func TestRenderHandOver_DrawsEveryPartInOrder(t *testing.T) {
	t.Parallel()
	h := HandOver{
		Title:    "HAND 3 COMPLETE",
		Subtitle: "bob took it",
		Rows:     []string{"alice  12", "bob     4"},
		Hints:    []styles.Hint{{Key: "enter", Label: "next hand"}},
	}

	out := tuitest.StripANSI(RenderHandOver(testContext(80, 24), h, drawn("moon shot")))

	at := -1
	for _, part := range []string{h.Title, h.Subtitle, "moon shot", h.Rows[0], h.Rows[1], "enter next hand"} {
		i := strings.Index(out, part)
		require.GreaterOrEqualf(t, i, 0, "%q is missing from the hand-over screen", part)
		assert.Greaterf(t, i, at, "%q is out of order", part)
		at = i
	}
}

func TestRenderHandOver_RowsShareALeftEdge(t *testing.T) {
	t.Parallel()
	rows := []string{"alice      112", "bo 4"}

	lines := strings.Split(tuitest.StripANSI(RenderHandOver(testContext(80, 24), HandOver{Title: "T", Rows: rows})), "\n")

	var starts []int
	for _, line := range lines {
		for _, row := range rows {
			if i := strings.Index(line, row); i >= 0 {
				starts = append(starts, i)
			}
		}
	}
	require.Len(t, starts, len(rows))
	assert.Equal(t, starts[0], starts[1], "every standings row starts in the same column")
}

func TestRenderHandOver_OmitsEmptyOptionalParts(t *testing.T) {
	t.Parallel()
	g := testContext(80, 24)
	bare := HandOver{Title: "T", Rows: []string{"row"}, Hints: []styles.Hint{{Label: "hint"}}}
	withBody := bare
	withBody.Subtitle = "sub"

	assert.Equal(t, writtenRows(RenderHandOver(g, bare))+2, writtenRows(RenderHandOver(g, withBody, drawn("body"))),
		"an empty part leaves no trace")
	assert.Equal(t, lg.Height(strings.TrimSpace(RenderHandOver(g, bare))),
		lg.Height(strings.TrimSpace(RenderHandOver(g, withBody, drawn("body")))), "the box is the same whatever it holds")
}

func drawn(body string) HandOverBody { return func() string { return body } }

func writtenRows(frame string) int {
	written := 0
	for line := range strings.SplitSeq(tuitest.StripANSI(frame), "\n") {
		if strings.Trim(line, " │") != "" {
			written++
		}
	}
	return written
}

func TestRenderHandOver_ShedsATallBodyBeforeTheHeadline(t *testing.T) {
	t.Parallel()
	h := HandOver{
		Title: "HAND 3 COMPLETE", Subtitle: "KNOCK",
		Rows: []string{"alice 40", "bob 22"}, Hints: []styles.Hint{{Key: "enter", Label: "deal next hand"}},
	}

	tall := drawn("card art" + strings.Repeat("\n|", 25))

	out := tuitest.StripANSI(RenderHandOver(testContext(80, 24), h, tall))
	for _, part := range []string{h.Title, h.Subtitle, h.Rows[0], "enter deal next hand"} {
		assert.Contains(t, out, part)
	}
	assert.NotContains(t, out, "card art")
	assert.Contains(t, tuitest.StripANSI(RenderHandOver(testContext(80, 50), h, tall)), "card art",
		"a body that fits is kept")
}

func TestRenderHandOver_FitsTheTerminal(t *testing.T) {
	t.Parallel()
	h := HandOver{
		Title: "MATCH COMPLETE - somebody wins", Subtitle: "sub",
		Rows: []string{"alice 1", "bob 2", "carol 3", "dave 4"}, Hints: LobbyHints,
	}
	for _, size := range []struct{ w, h int }{{20, 6}, {40, 12}, {80, 24}, {120, 50}} {
		out := RenderHandOver(testContext(size.w, size.h), h, drawn("a body line"))
		assert.LessOrEqualf(t, lg.Width(out), size.w, "%dx%d", size.w, size.h)
		assert.LessOrEqualf(t, lg.Height(out), size.h, "%dx%d", size.w, size.h)
	}
}
