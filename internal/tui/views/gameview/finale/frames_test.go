package finale

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func assertFits(t *testing.T, frame string, width, height int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	require.Len(t, lines, height, "a frame fills the terminal's rows exactly")
	for i, line := range lines {
		require.Equal(t, width, lg.Width(line), "row %d is the terminal's width", i)
	}
}

func finalPlain(m Match, dark bool, width, height int) string {
	md := New(m, styles.NewTheme(dark), width, height)
	md.frame = lastFrame
	return tuitest.StripANSI(md.View())
}

var finalSizes = append(append([]tuitest.Size(nil), tuitest.FitSizes...),
	tuitest.Size{Name: "a large terminal", Width: 120, Height: 40},
	tuitest.Size{Name: "a huge terminal", Width: 200, Height: 60},
)

func TestFinalFrame_FitsAndSaysWhoPlacedWhere(t *testing.T) {
	t.Parallel()
	for _, size := range finalSizes {
		for _, dark := range []bool{true, false} {
			for _, m := range allMatches {
				name := fmt.Sprintf("%s/%s/dark=%t", size.Name, m.Game, dark)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					md := New(m, styles.NewTheme(dark), size.Width, size.Height)
					md.frame = lastFrame
					frame := md.View()
					assertFits(t, frame, size.Width, size.Height)
					assertReadable(t, md.outcome, tuitest.StripANSI(frame))
				})
			}
		}
	}
}

func assertReadable(t *testing.T, o outcome, plain string) {
	t.Helper()
	assert.Contains(t, plain, "enter continue", "the way out is shown")
	assert.NotContains(t, plain, "any key skip")
	for _, s := range o.ranked[:min(podiumSlots, len(o.ranked))] {
		assert.Contains(t, plain, styles.Ordinal(s.Place), "places are words, not only colours")
		assert.Contains(t, plain, o.result(s))
	}
	for _, w := range o.winners() {
		if !w.viewer {
			assert.Contains(t, plain, w.Name, "the winner is named in text")
		}
	}
	if slices.ContainsFunc(o.winners(), isViewer) && len(o.winners()) == 1 {
		assert.Contains(t, plain, "You won")
	}
	if line := o.viewerLine(); line != "" {
		assert.Contains(t, plain, line)
	}
}

func TestFinalFrame_ThePodiumColumnsAreFilled(t *testing.T) {
	t.Parallel()
	md := New(pokerSix(), styles.NewTheme(true), 120, 40)
	md.frame = lastFrame
	rows := parseStyled(md.View())
	podium := md.scene.podium
	require.Len(t, podium.columns, podiumSlots)
	for _, c := range podium.columns {
		require.Positive(t, c.height)
		for y := podium.floorY - c.height; y < podium.floorY; y++ {
			for _, drawn := range rows[y][c.x : c.x+c.w] {
				require.Equal(t, md.pens.podium[c.step].fill, drawn.pen, "%s's column, row %d", c.Name, y)
			}
		}
	}
}

func TestFinalFrame_UnoViewerInThirdIsToldSo(t *testing.T) {
	t.Parallel()
	plain := finalPlain(unoFour(), true, 120, 40)
	assert.Contains(t, plain, "marta won Uno · 4 players")
	assert.Contains(t, plain, "You finished 3rd of 4")
	assert.Contains(t, plain, "nova (you)")
	assert.Contains(t, plain, "4th  ola  11 cards")
}

func TestFinalFrame_ForfeitNamesTheLeaver(t *testing.T) {
	t.Parallel()
	plain := finalPlain(ginForfeit(), true, 80, 24)
	assert.Contains(t, plain, "alice left the table")
	assert.Contains(t, plain, "left", "the leaver's result is the word, not a score")
}

func TestFinalFrame_SharedFirstIsATie(t *testing.T) {
	t.Parallel()
	plain := finalPlain(sharedFirst(), true, 80, 24)
	assert.Contains(t, plain, "alice and you share first")
	assert.Equal(t, 2, strings.Count(plain, "1st"))
}

func TestFinalFrame_TenPlayersAtTheMinimumStillListsOrCountsEveryone(t *testing.T) {
	t.Parallel()
	m := New(unoTen(), styles.NewTheme(true), styles.MinWidth, styles.MinHeight)
	m.frame = lastFrame
	plain := tuitest.StripANSI(m.View())
	g := m.scene.rest
	assert.Equal(t, len(m.outcome.ranked)-podiumSlots, len(g.entries)+g.hidden, "nobody silently disappears")
	if g.hidden > 0 {
		assert.Contains(t, plain, fmt.Sprintf("+%d more", g.hidden))
	}
}

func TestEveryFrame_AMatchWithoutStandingsStillEnds(t *testing.T) {
	t.Parallel()
	frames := framesOf(New(Match{Flavour: pokerLook, Game: "Poker", Viewer: -1}, styles.NewTheme(true), 80, 24))
	for _, frame := range frames {
		assertFits(t, frame, 80, 24)
	}
	assert.Contains(t, frames[len(frames)-1], "Poker · 0 players")

	justAfterImpact := tuitest.StripANSI(frames[int(impact/frameInterval)+1])
	assert.NotContains(t, justAfterImpact, "●", "nobody won, so nothing bursts out of the podium")
	assert.NotContains(t, justAfterImpact, "─", "there is no podium to stand on")
}

func TestEveryFrame_FitsTheTerminal(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(7, 11))
	for i := range 40 {
		m := randomMatch(rng)
		w, h := styles.MinWidth+rng.IntN(160), styles.MinHeight+rng.IntN(50)
		t.Run(fmt.Sprintf("%d-%s-%dx%d", i, m.Game, w, h), func(t *testing.T) {
			t.Parallel()
			for f, frame := range framesOf(New(m, styles.NewTheme(i%2 == 0), w, h)) {
				lines := strings.Split(frame, "\n")
				require.Len(t, lines, h, "frame %d", f)
				for y, line := range lines {
					require.Equal(t, w, lg.Width(line), "frame %d row %d", f, y)
				}
			}
		})
	}
}

var looks = []Flavour{pokerLook, unoLook, suitsLook}

func randomMatch(rng *rand.Rand) Match {
	n := 1 + rng.IntN(10)
	players := make([]Player, n)
	place := 1
	for i := range players {
		if i > 0 && rng.IntN(4) > 0 {
			place = i + 1
		}
		players[i] = Player{
			Name: randomName(rng), Place: place, Result: rng.IntN(100000), Left: rng.IntN(6) == 0,
		}
	}
	return Match{
		Flavour: looks[rng.IntN(len(looks))], Game: "Some Game", Players: players,
		Viewer: rng.IntN(n+1) - 1, Seed: rng.Uint64(),
	}
}

func randomName(rng *rand.Rand) string {
	names := []string{"x", "alice", "longname_sixteen", "deleted_0123456789abcdef0123456789abcdef", "Zoë", "名前"}
	return names[rng.IntN(len(names))]
}

func TestEveryFrame_ASuitKeepsItsColour(t *testing.T) {
	t.Parallel()
	for _, dark := range []bool{true, false} {
		theme := styles.NewTheme(dark)
		wrong := map[string]string{
			"♠": boldFg(theme.SuitRed), "♣": boldFg(theme.SuitRed),
			"♥": boldFg(theme.SuitDark), "♦": boldFg(theme.SuitDark),
		}
		for i, frame := range framesOf(New(heartsFour(), theme, 120, 40)) {
			for _, row := range parseStyled(frame) {
				for _, c := range row {
					require.False(t, c.pen != "" && c.pen == wrong[c.glyph], "frame %d draws %s in the other colour", i, c.glyph)
				}
			}
		}
	}
}
