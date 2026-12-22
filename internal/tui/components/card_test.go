package components

import (
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderCard_CacheKeyCoversTheWholePalette(t *testing.T) {
	t.Parallel()

	card := deck.Card{Rank: deck.Queen, Suit: deck.Hearts}

	dark := RenderCard(styles.NewTheme(true), card, false)
	light := RenderCard(styles.NewTheme(false), card, false)
	assert.NotEqual(t, dark, light, "the two modes must not share a cache entry")

	assert.Equal(t, dark, RenderCard(styles.NewTheme(true), card, false))
	assert.Equal(t, light, RenderCard(styles.NewTheme(false), card, false))
}

func TestRenderCard_SelectionIsNotCachedOverTheUnselectedCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	card := deck.Card{Rank: deck.Ace, Suit: deck.Spades}

	assert.NotEqual(t, RenderCard(theme, card, false), RenderCard(theme, card, true),
		"a selected card is lifted and recoloured, so it cannot reuse the plain one")
}

func TestRenderCard_EveryCardIsDistinct(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	seen := make(map[string]deck.Card)
	for _, c := range deck.Standard() {
		rendered := RenderCard(theme, c, false)
		if previous, clash := seen[rendered]; clash {
			t.Fatalf("%v and %v render identically", previous, c)
		}
		seen[rendered] = c
	}
	require.Len(t, seen, len(deck.Standard()))
}

func TestRenderCard_HitMatchesMiss(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	card := deck.Card{Rank: deck.Seven, Suit: deck.Clubs}

	first := RenderCard(theme, card, false)
	for range 5 {
		assert.Equal(t, first, RenderCard(theme, card, false))
	}
	assert.Equal(t, renderCard(theme, FrenchPack, card, false), first, "the cached value is what the renderer produced")
}

func TestFaceCells_PipCountMatchesTheRank(t *testing.T) {
	t.Parallel()

	counts := map[deck.Rank]int{
		deck.Ace: 1, deck.Two: 2, deck.Three: 3, deck.Four: 4, deck.Five: 5,
		deck.Six: 6, deck.Seven: 7, deck.Eight: 8, deck.Nine: 9, deck.Ten: 10,
	}
	for rank, want := range counts {
		rows := faceCells(deck.Card{Rank: rank, Suit: deck.Spades}, "♠")
		pips := 0
		for _, row := range rows[1 : len(rows)-1] {
			for _, cell := range row {
				if cell == "♠" {
					pips++
				}
			}
		}
		assert.Equalf(t, want, pips, "rank %v", rank)
	}
}

func TestFaceCells_EveryRowIsFaceWidth(t *testing.T) {
	t.Parallel()

	for _, c := range append(deck.Standard(), deck.Card{Rank: deck.Joker}) {
		suit, _ := suitStyle(styles.NewTheme(true), c.Suit)
		rows := faceCells(c, suit)
		require.Lenf(t, rows, FaceHeight, "%v row count", c)
		for i, row := range rows {
			assert.Lenf(t, row, faceWidth, "%v row %d", c, i)
		}
	}
}

func TestRenderCard_AnUnsuitedCardDrawsNoPip(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	joker := tuitest.StripANSI(RenderCard(theme, deck.Card{Rank: deck.Joker}, false))
	spade := tuitest.StripANSI(RenderCard(theme, deck.Card{Rank: deck.Joker, Suit: deck.Spades}, false))

	assert.Contains(t, spade, "♠")
	for _, glyph := range []string{"♠", "♥", "♦", "♣"} {
		assert.NotContains(t, joker, glyph)
	}
	assert.Equal(t, lg.Width(spade), lg.Width(joker))
	assert.Equal(t, lg.Height(spade), lg.Height(joker))
}

func TestFaceCells_CourtCardsCarryArtAndTheirSuit(t *testing.T) {
	t.Parallel()

	for _, rank := range []deck.Rank{deck.Jack, deck.Queen, deck.King} {
		rows := faceCells(deck.Card{Rank: rank, Suit: deck.Hearts}, "H")
		var art strings.Builder
		for _, row := range rows[1 : len(rows)-1] {
			art.WriteString(strings.Join(row, ""))
		}
		assert.Containsf(t, art.String(), "%", "%v should be drawn with art", rank)
		assert.Containsf(t, art.String(), "H", "%v should still show its suit", rank)

		suitCol := -1
		for _, row := range rows[1 : len(rows)-1] {
			for col, cell := range row {
				if cell == "H" {
					suitCol = col
				}
			}
		}
		assert.Equalf(t, centreColumn, suitCol, "%v suit column", rank)
	}
}

func TestRenderFan_OnlyTheTopCardClosesItsEdge(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	hand := []deck.Card{
		{Rank: deck.Five, Suit: deck.Diamonds},
		{Rank: deck.Seven, Suit: deck.Clubs},
		{Rank: deck.Three, Suit: deck.Hearts},
	}

	flat := tuitest.StripANSI(RenderFan(theme, FrenchPack, hand, nil, overlapWidth))
	assert.Equal(t, 1, strings.Count(flat, "╮"), "only the rightmost card closes")
	wantWidth := 0
	for i := range hand {
		wantWidth += CardSlotWidth(i, len(hand), overlapWidth, nil)
	}
	assert.Equal(t, wantWidth, lg.Width(flat), "the fan is as wide as it claims")

	picked := tuitest.StripANSI(RenderFan(theme, FrenchPack, hand, Selection(1), overlapWidth))
	assert.Equal(t, 2, strings.Count(picked, "╮"), "the picked card closes over its neighbour")

	assert.Empty(t, RenderFan(theme, FrenchPack, nil, nil, overlapWidth), "no cards, nothing to draw")
}

func TestRankLabels_CoversAllDeckRanks(t *testing.T) {
	t.Parallel()

	require.Len(t, rankLabels, len(deck.AllRanks), "rankLabels has entries deck.AllRanks does not")
	seen := make(map[string]deck.Rank, len(deck.AllRanks))
	for _, rank := range deck.AllRanks {
		label, ok := rankLabels[rank]
		require.Truef(t, ok, "rankLabels missing deck.Rank %d", rank)
		require.NotEmptyf(t, label, "rankLabels[%d] is empty", rank)

		prev, dup := seen[label]
		assert.Falsef(t, dup, "ranks %d and %d both render as %q", prev, rank, label)
		seen[label] = rank
	}
}

func TestEmptyCardSlot_HasACardsFootprint(t *testing.T) {
	t.Parallel()
	th := styles.NewTheme(true)
	card := RenderCard(th, deck.Card{Rank: deck.Queen, Suit: deck.Spades}, false)
	slot := EmptyCardSlot(th)
	assert.Equal(t, lg.Width(card), lg.Width(slot))
	assert.Equal(t, lg.Height(card), lg.Height(slot))
}

func TestFaceCells_EveryRankHasAFullFace(t *testing.T) {
	t.Parallel()
	for _, rank := range deck.AllRanks {
		rows := faceCells(deck.Card{Rank: rank, Suit: deck.Hearts}, "♥")
		require.Lenf(t, rows, FaceHeight, "%s has a face of %d rows", rankLabels[rank], len(rows))

		label := rankLabels[rank]
		assert.Truef(t, strings.HasPrefix(strings.Join(rows[0], ""), label), "%s: no top-left label", label)
		assert.Truef(t, strings.HasSuffix(strings.Join(rows[FaceHeight-1], ""), label), "%s: no bottom-right label", label)

		var art strings.Builder
		for _, row := range rows[1 : FaceHeight-1] {
			art.WriteString(strings.Join(row, ""))
		}
		assert.NotEmptyf(t, strings.TrimSpace(art.String()), "%s has a blank face", label)
		for _, row := range rows {
			assert.Lenf(t, row, faceWidth, "%s: a row is not %d cells", label, faceWidth)
		}
	}
}

func TestRenderFan_ACoveredCardNeverShowsHalfACornerRank(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	cover := deck.Card{Rank: deck.Two, Suit: deck.Spades}

	for _, rank := range deck.AllRanks {
		label := rankLabels[rank]
		for tuck := overlapWidth; tuck >= minTuckWidth; tuck-- {
			fan := RenderFan(theme, FrenchPack, []deck.Card{{Rank: rank, Suit: deck.Clubs}, cover}, nil, tuck)
			lines := strings.Split(tuitest.StripANSI(fan), "\n")
			corner := string([]rune(lines[FaceHeight])[1 : 1+tuck])

			shown := strings.TrimSpace(corner)
			assert.Truef(t, shown == "" || shown == label,
				"%s at tuck %d shows %q in its corner", label, tuck, shown)
		}
	}
}

func TestCards_DrawEverySuitAsOnePlainCodePoint(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	for _, suit := range []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs} {
		for _, rank := range deck.AllRanks[:13] {
			c := deck.Card{Rank: rank, Suit: suit}
			for _, drawn := range []string{RenderCard(theme, c, false), RenderCard(theme, c, true), RenderMiniCard(theme, c)} {
				assert.NotContains(t, drawn, "\ufe0e", "%v: terminals disagree on how wide a selector makes a glyph", c)
				assert.NotContains(t, drawn, "\ufe0f", "%v", c)
			}
		}
	}
}

func TestCards_NoSuitIsFollowedByAPlainSpace(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	for _, suit := range suits {
		for _, rank := range deck.AllRanks[:13] {
			c := deck.Card{Rank: rank, Suit: suit}
			drawn := RenderCard(theme, c, false) + RenderStrip(theme, FrenchPack, []deck.Card{c, c}, nil, 1, 40, 0)
			assert.NotRegexp(t, "[♠♥♦♣] ", tuitest.StripANSI(drawn), "%v: Ghostty slides the pip off its column", c)
		}
	}
}
