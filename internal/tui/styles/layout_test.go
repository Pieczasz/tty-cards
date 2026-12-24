package styles_test

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClamp(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		width, height int
		in            string
		want          string
	}{
		{name: "content that already fits is untouched", width: 10, height: 3, in: "ab\ncd", want: "ab\ncd"},
		{name: "overwide lines are cut, not wrapped", width: 3, height: 0, in: "abcdef\nghijkl", want: "abc\nghi"},
		{name: "zero width leaves the columns alone", width: 0, height: 0, in: "abcdef", want: "abcdef"},
		{name: "zero height is unbounded", width: 0, height: 0, in: "a\nb\nc\nd", want: "a\nb\nc\nd"},
		{name: "negative height is unbounded too", width: 0, height: -1, in: "a\nb\nc\nd", want: "a\nb\nc\nd"},
		{name: "surplus rows are dropped from the top", width: 0, height: 2, in: "table\nboard\nhand", want: "board\nhand"},
		{name: "exactly the height is kept whole", width: 0, height: 3, in: "table\nboard\nhand", want: "table\nboard\nhand"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, styles.Clamp(tt.width, tt.height, tt.in))
		})
	}
}

func TestClamp_KeepsTheHeroesHand(t *testing.T) {
	t.Parallel()

	screen := make([]string, 0, 40)
	for i := range 40 {
		screen = append(screen, fmt.Sprintf("row%02d", i))
	}
	got := styles.Clamp(80, 5, strings.Join(screen, "\n"))

	lines := strings.Split(got, "\n")
	require.Len(t, lines, 5)
	assert.Equal(t, "row39", lines[len(lines)-1], "the bottom row is the hand and must survive")
	assert.Equal(t, "row35", lines[0], "the rows that go are the ones off the top")
}

func TestPlace_IsExactlyTheRequestedSize(t *testing.T) {
	t.Parallel()

	hPositions := map[string]lg.Position{"left": lg.Left, "center": lg.Center, "right": lg.Right}
	vPositions := map[string]lg.Position{"top": lg.Top, "center": lg.Center, "bottom": lg.Bottom}

	for hName, hPos := range hPositions {
		for vName, vPos := range vPositions {
			t.Run(hName+"/"+vName, func(t *testing.T) {
				t.Parallel()

				got := styles.Place(40, 9, hPos, vPos, "short\nlines")
				assert.Equal(t, 40, lg.Width(got), "the placed area is exactly as wide as asked")
				assert.Equal(t, 9, lg.Height(got), "the placed area is exactly as tall as asked")

				assert.Equal(t, 40, lg.Width(styles.PadHorizontal(40, hPos, "short\nlines")))
				assert.Equal(t, 9, lg.Height(styles.PadVertical(9, vPos, "short\nlines")))
			})
		}
	}
}

func TestPadHorizontal_PastThePadCache(t *testing.T) {
	t.Parallel()

	for _, width := range []int{511, 512, 513, 1024} {
		t.Run(fmt.Sprintf("width=%d", width), func(t *testing.T) {
			t.Parallel()
			for _, pos := range []lg.Position{lg.Left, lg.Center, lg.Right} {
				got := styles.PadHorizontal(width, pos, "x")
				assert.Equal(t, width, lg.Width(got), "a gap wider than the cache still pads to width")
				assert.Equal(t, lg.PlaceHorizontal(width, pos, "x"), got)
			}
		})
	}
}

func TestPadTruncate_NeverSplitsAMultibyteRune(t *testing.T) {
	t.Parallel()

	const name = "日本語テスト"

	for _, width := range []int{1, 2, 3, 4, 5, 6, 7, 12} {
		t.Run(fmt.Sprintf("width=%d", width), func(t *testing.T) {
			t.Parallel()

			got := styles.PadTruncate(name, width)
			assert.True(t, utf8.ValidString(got), "a truncated name must still be valid UTF-8")
			assert.Equal(t, width, lg.Width(got), "the column is measured in terminal cells")
		})
	}

	assert.Equal(t, name, styles.PadTruncate(name, 12), "an exactly-fitting value is returned unchanged")
	assert.Empty(t, styles.PadTruncate(name, 0), "no column, no content")
	assert.Empty(t, styles.PadTruncate(name, -5), "a negative width is not a wider column")
	assert.Equal(t, "日 ", styles.PadTruncate(name, 3),
		"three cells is all ellipsis, so the value wins instead")
}

func TestRenderTooSmall_NamesBothSizes(t *testing.T) {
	t.Parallel()

	out := styles.NewTheme(true).RenderTooSmall(40, 12)

	assert.Contains(t, out, "Terminal too small")
	assert.Contains(t, out, fmt.Sprintf("need %d x %d", styles.MinWidth, styles.MinHeight))
	assert.Contains(t, out, "have 40 x 12", "the current size is what tells the player how far off they are")
}

func TestRenderTooSmall_FillsTheTerminal(t *testing.T) {
	t.Parallel()

	for _, size := range []struct{ w, h int }{{w: 63, h: 19}, {w: 40, h: 12}, {w: 200, h: 60}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			t.Parallel()
			out := styles.NewTheme(true).RenderTooSmall(size.w, size.h)
			assert.Equal(t, size.w, lg.Width(out), "the prompt is exactly as wide as the terminal")
			assert.Equal(t, size.h, lg.Height(out), "the prompt is exactly as tall as the terminal")
		})
	}
}

func TestRenderTooSmall_SurvivesAnUnknownSize(t *testing.T) {
	t.Parallel()

	for _, size := range []struct{ w, h int }{{w: 0, h: 0}, {w: -1, h: -1}, {w: 0, h: 40}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			t.Parallel()
			out := styles.NewTheme(true).RenderTooSmall(size.w, size.h)
			assert.NotEmpty(t, out, "an unknown size still renders the prompt rather than nothing")
			assert.GreaterOrEqual(t, lg.Width(out), max(size.w, 1))
			assert.GreaterOrEqual(t, lg.Height(out), max(size.h, 1))
		})
	}
}

func TestTitleHeightBudget(t *testing.T) {
	t.Parallel()

	for h := range 400 {
		require.GreaterOrEqualf(t, styles.TitleHeightBudget(h), 1,
			"TitleHeightBudget(%d) left no room for even a plain title", h)
		if h > 0 {
			require.GreaterOrEqualf(t, styles.TitleHeightBudget(h), styles.TitleHeightBudget(h-1),
				"the title budget shrank going from %d to %d rows", h-1, h)
		}
	}

	assert.Greater(t, styles.TitleHeightBudget(60), styles.TitleHeightBudget(styles.MinHeight),
		"a taller terminal earns a taller banner")
}

func TestRenderMainLayout_HonoursAvailableContentHeight(t *testing.T) {
	t.Parallel()

	theme := styles.NewTheme(true)
	header := "tty cards - the lobby you are in, the game you picked and the seat you hold"
	footer := "n - New Game | f - Join Game | p - Profile | t - Leaderboard | ctrl+c - Quit"

	sizes := []struct{ w, h int }{{w: 64, h: 20}, {w: 80, h: 24}, {w: 120, h: 50}, {w: 200, h: 60}}
	for _, size := range sizes {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			t.Parallel()

			budget := styles.AvailableContentHeight(size.w, size.h, header, footer)
			lines := make([]string, 0, budget)
			for i := range budget {
				lines = append(lines, fmt.Sprintf("content row %d", i))
			}

			out := theme.RenderMainLayout(size.w, size.h, header, strings.Join(lines, "\n"), footer)
			assert.LessOrEqual(t, lg.Height(out), size.h, "the frame is taller than the terminal")
			assert.LessOrEqual(t, lg.Width(out), size.w, "the frame is wider than the terminal")
		})
	}
}

func TestRenderMainLayout_SurvivesDegenerateSizes(t *testing.T) {
	t.Parallel()

	theme := styles.NewTheme(true)
	for _, size := range []struct{ w, h int }{{w: 0, h: 0}, {w: 1, h: 1}, {w: 10, h: 3}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			t.Parallel()
			assert.NotPanics(t, func() {
				theme.RenderMainLayout(size.w, size.h, "", "", "")
			})
		})
	}
}
