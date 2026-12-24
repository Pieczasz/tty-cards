package components

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMiniCards_ShareOneFootprint(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	want := lg.Width(MiniCardSlot(theme))
	assert.Equal(t, want, lg.Width(MiniCardBack(theme)), "a face-down card is the same width as an empty slot")

	for _, card := range deck.Standard() {
		assert.Equalf(t, want, lg.Width(RenderMiniCard(theme, card)),
			"%v is a different width from the slot it lands in", card)
	}
}

func TestRenderMiniCard_NamesTheCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	tests := []struct {
		name string
		card deck.Card
		want string
	}{
		{name: "ace of hearts", card: deck.Card{Rank: deck.Ace, Suit: deck.Hearts}, want: "[ A♥]"},
		{name: "a ten keeps both digits", card: deck.Card{Rank: deck.Ten, Suit: deck.Spades}, want: "[10♠]"},
		{name: "king of diamonds", card: deck.Card{Rank: deck.King, Suit: deck.Diamonds}, want: "[ K♦]"},
		{name: "queen of clubs", card: deck.Card{Rank: deck.Queen, Suit: deck.Clubs}, want: "[ Q♣]"},
		{name: "an unknown suit is still drawn", card: deck.Card{Rank: deck.Two}, want: "[ 2?]"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tuitest.StripANSI(RenderMiniCard(theme, tt.card)))
		})
	}
}

func TestMiniCardBack_IsNotAnEmptySlot(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	assert.Equal(t, "[???]", tuitest.StripANSI(MiniCardBack(theme)))
	assert.Equal(t, "[   ]", tuitest.StripANSI(MiniCardSlot(theme)))
}

func TestCardSlotWidth_SumsToTheRenderedFan(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for _, n := range []int{1, 2, 3, 5, 7, 13} {
		for _, maxWidth := range []int{0, 40, 64, 80, 100, 120, 200} {
			tuck, fits := FanTuck(n, 1, maxWidth)
			if !fits {
				continue
			}
			t.Run(fmt.Sprintf("cards=%d/width=%d/tuck=%d", n, maxWidth, tuck), func(t *testing.T) {
				t.Parallel()

				hand := testHand(n)
				for _, selected := range []int{-1, 0, n / 2, n - 1} {
					sum := 0
					for i := range n {
						sum += CardSlotWidth(i, n, tuck, Selection(selected))
					}
					assert.Equalf(t, sum, lg.Width(RenderFan(theme, FrenchPack, hand, Selection(selected), tuck)),
						"the slot widths and the fan disagree with card %d picked out", selected)
				}
			})
		}
	}
}

func TestCardSlotWidth_SumsToTheRenderedFanWithSeveralPicked(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	selections := []map[int]struct{}{
		{},
		{0: {}},
		{0: {}, 2: {}, 4: {}},
		{6: {}},
	}

	for _, n := range []int{1, 5, 7, 13} {
		for _, maxWidth := range []int{0, 64, 100, 200} {
			tuck, fits := FanTuck(n, 1, maxWidth)
			if !fits {
				continue
			}
			t.Run(fmt.Sprintf("cards=%d/width=%d/tuck=%d", n, maxWidth, tuck), func(t *testing.T) {
				t.Parallel()

				hand := testHand(n)
				for i, selected := range selections {
					sum := 0
					for card := range n {
						sum += CardSlotWidth(card, n, tuck, selected)
					}
					assert.Equalf(t, sum, lg.Width(RenderFan(theme, FrenchPack, hand, selected, tuck)),
						"selection %d disagrees with what was drawn", i)
				}
			})
		}
	}
}

func TestRenderFan_ClosesEveryStagedCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	hand := testHand(7)
	flat := tuitest.StripANSI(RenderFan(theme, FrenchPack, hand, map[int]struct{}{1: {}, 3: {}}, WidestTuck))
	assert.Equal(t, 3, strings.Count(flat, "╮"), "two staged cards plus the rightmost one")

	assert.Empty(t, RenderFan(theme, FrenchPack, nil, nil, WidestTuck), "no cards, nothing to draw")
}

func TestFanTuck_GivesUpWhenNoFanFits(t *testing.T) {
	t.Parallel()

	_, fits := FanTuck(13, 1, 40)
	assert.False(t, fits, "no tuck fits thirteen cards in forty columns")

	for _, tc := range []struct {
		name        string
		n, maxWidth int
	}{
		{name: "an unlimited width tucks nothing", n: 5, maxWidth: styles.Unlimited},
		{name: "an empty hand tucks nothing", n: 0, maxWidth: 80},
		{name: "neither does a nonsensical one", n: -1, maxWidth: 80},
	} {
		tuck, fits := FanTuck(tc.n, 1, tc.maxWidth)
		assert.True(t, fits, tc.name)
		assert.Equal(t, WidestTuck, tuck, tc.name)
	}
}

func TestStrip_MarksStagedCardsApartFromTheCursor(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	hand := testHand(4)
	out := tuitest.StripANSI(Strip{Cards: hand, Staged: map[int]struct{}{0: {}}, Cursor: 1}.Render(theme))

	assert.Contains(t, out, "*", "a staged card is starred")
	assert.Contains(t, out, ">", "the cursor is an arrow")
	assert.Equal(t, 1, strings.Count(out, "*"))
	assert.Equal(t, 1, strings.Count(out, ">"))
	assert.NotContains(t, out, "\n", "an unbounded width keeps the hand on one row")

	assert.Empty(t, Strip{Cards: nil, MaxWidth: 20}.Render(theme), "no cards, nothing to draw")
}

func TestStrip_ScrollsToTheCursorPastMaxRows(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	hand := testHand(10)

	for cursor := -1; cursor < len(hand); cursor++ {
		out := tuitest.StripANSI(Strip{Cards: hand, Cursor: cursor, MaxWidth: 8, MaxRows: 2}.Render(theme))
		assert.Len(t, strings.Split(out, "\n"), 2, "cursor %d: the strip outgrew its rows", cursor)
		if cursor >= 0 {
			assert.Contains(t, out, ">", "cursor %d scrolled out of view", cursor)
		}
	}
	assert.Equal(t, tuitest.StripANSI(Strip{Cards: hand, MaxWidth: 10}.Render(theme)),
		tuitest.StripANSI(Strip{Cards: hand, MaxWidth: 10, MaxRows: 5}.Render(theme)), "a strip that fits is not cut")
}

func TestStrip_CountsTheCardsItScrolledAway(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	hand := testHand(45)
	const maxWidth, maxRows = 62, 2
	marker := regexp.MustCompile(`([↑↓])(\d+)`)

	for cursor := range hand {
		out := tuitest.StripANSI(Strip{Cards: hand, Cursor: cursor, MaxWidth: maxWidth, MaxRows: maxRows}.Render(theme))
		hidden := map[string]int{}
		for _, m := range marker.FindAllStringSubmatch(out, -1) {
			hidden[m[1]], _ = strconv.Atoi(m[2])
		}
		shown := strings.Count(out, "♠") + strings.Count(out, "♥") + strings.Count(out, "♦") + strings.Count(out, "♣")

		assert.Equal(t, len(hand), shown+hidden["↑"]+hidden["↓"], "cursor %d: %q", cursor, out)
		assert.LessOrEqual(t, lg.Width(out), maxWidth, "cursor %d: the marker overran the strip", cursor)
		assert.Contains(t, out, ">", "cursor %d scrolled out of view", cursor)
	}
	assert.Contains(t, tuitest.StripANSI(Strip{Cards: hand, MaxWidth: maxWidth, MaxRows: maxRows}.Render(theme)), "↓",
		"the start of a long hand says more follow")
	assert.NotRegexp(t, marker, tuitest.StripANSI(Strip{Cards: testHand(24), MaxWidth: maxWidth, MaxRows: maxRows}.Render(theme)),
		"a strip that fits has nothing to mark")
}

func TestStrip_AlwaysFitsAtLeastOneCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	out := tuitest.StripANSI(Strip{Cards: testHand(3), MaxWidth: 1}.Render(theme))
	assert.Len(t, strings.Split(out, "\n"), 3, "one card per row when nothing else fits")
}

func TestTable_PadsShortPagesToAFixedHeight(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	tbl := Table{Cols: []Column{{Title: "Player", Width: 10}, {Title: "Elo", Width: 5}}, PadTo: 6}

	for _, rowCount := range []int{0, 1, 5, 6} {
		t.Run(fmt.Sprintf("rows=%d", rowCount), func(t *testing.T) {
			t.Parallel()

			rows := make([]string, 0, rowCount)
			for i := range rowCount {
				rows = append(rows, tbl.Cells(fmt.Sprintf("p%d", i), "1500"))
			}
			lines := strings.Split(tuitest.StripANSI(tbl.Render(theme, rows)), "\n")
			require.Len(t, lines, 2+tbl.PadTo, "header, rule and a fixed number of data rows")
			for i, line := range lines {
				assert.Equalf(t, tbl.Width(), lg.Width(line), "row %d is a different width", i)
			}
		})
	}

	over := make([]string, 0, 9)
	for i := range 9 {
		over = append(over, tbl.Cells(fmt.Sprintf("p%d", i)))
	}
	assert.Len(t, strings.Split(tuitest.StripANSI(tbl.Render(theme, over)), "\n"), 2+9,
		"more rows than PadTo are all shown")
}

func TestTable_HeaderIsTitlesAndARule(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	tbl := Table{Cols: []Column{{Title: "Game", Width: 8}, {Title: "Mode", Width: 6}}, Lead: "> "}
	lines := strings.Split(tuitest.StripANSI(tbl.Header(theme)), "\n")

	require.Len(t, lines, 2)
	assert.Equal(t, "> Game     | Mode  ", lines[0], "titles are padded into their own columns")
	assert.Equal(t, "> "+strings.Repeat("-", tbl.Width()-2), lines[1], "the rule spans the columns, not the lead")
	assert.Equal(t, tbl.Width(), lg.Width(lines[0]))
	assert.Equal(t, tbl.Width(), lg.Width(lines[1]))
}

func TestTable_CellsPadsMissingAndElidesOversizedValues(t *testing.T) {
	t.Parallel()

	tbl := Table{Cols: []Column{{Title: "Game", Width: 8}, {Title: "Mode", Width: 6}}, Lead: "| "}

	tests := []struct {
		name   string
		values []string
		want   string
	}{
		{name: "one value per column", values: []string{"Poker", "Casual"}, want: "| Poker    | Casual"},
		{name: "a missing value leaves its column blank", values: []string{"Poker"}, want: "| Poker    |       "},
		{name: "no values at all", want: "|          |       "},
		{name: "an oversized value is elided", values: []string{"Crazy Eights", "Ranked"}, want: "| Crazy... | Ranked"},
		{name: "extra values are ignored", values: []string{"Uno", "Ranked", "spare"}, want: "| Uno      | Ranked"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := tbl.Cells(tt.values...)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tbl.Width(), lg.Width(got), "every row is exactly the table's width")
		})
	}
}

func TestStepCursor_ClampsWhereCycleIndexWraps(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                    string
		index, delta, maxOrN    int
		wantStepped, wantCycled int
	}{
		{name: "forward inside the list", index: 0, delta: 1, maxOrN: 3, wantStepped: 1, wantCycled: 1},
		{name: "off the end clamps but cycles", index: 2, delta: 1, maxOrN: 3, wantStepped: 3, wantCycled: 0},
		{name: "off the front clamps but cycles", index: 0, delta: -1, maxOrN: 3, wantStepped: 0, wantCycled: 2},
		{name: "a delta larger than the list", index: 0, delta: 7, maxOrN: 3, wantStepped: 3, wantCycled: 1},
		{name: "a large negative delta", index: 0, delta: -7, maxOrN: 3, wantStepped: 0, wantCycled: 2},
		{name: "an empty list has nowhere to be", index: 0, delta: 1, maxOrN: 0, wantStepped: 0, wantCycled: 0},
		{name: "a negative bound is still not a negative index", index: 4, delta: -1, maxOrN: -1, wantStepped: 0, wantCycled: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.wantStepped, StepCursor(tt.index, tt.delta, tt.maxOrN), "StepCursor clamps")
			assert.Equal(t, tt.wantCycled, CycleIndex(tt.index, tt.delta, tt.maxOrN), "CycleIndex wraps")
		})
	}
}

func TestCursorHelpers_NeverLeaveTheList(t *testing.T) {
	t.Parallel()

	for _, n := range []int{0, 1, 3, 8} {
		for _, index := range []int{-4, 0, 1, 7, 99} {
			for _, delta := range []int{-9, -1, 0, 1, 9} {
				stepped := StepCursor(index, delta, n-1)
				assert.GreaterOrEqual(t, stepped, 0, "StepCursor(%d,%d,%d)", index, delta, n-1)
				assert.LessOrEqual(t, stepped, max(n-1, 0), "StepCursor(%d,%d,%d)", index, delta, n-1)

				cycled := CycleIndex(index, delta, n)
				assert.GreaterOrEqual(t, cycled, 0, "CycleIndex(%d,%d,%d)", index, delta, n)
				assert.Less(t, cycled, max(n, 1), "CycleIndex(%d,%d,%d)", index, delta, n)
			}
		}
	}
}

func testHand(n int) []deck.Card {
	hand := make([]deck.Card, 0, max(n, 0))
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	for i := range n {
		hand = append(hand, deck.Card{
			Rank: deck.AllRanks[i%len(deck.AllRanks)],
			Suit: suits[(i/len(deck.AllRanks))%len(suits)],
		})
	}
	return hand
}

func TestStrip_TheCursorMarkerSitsAgainstItsOwnCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	seven, nine, ten := deck.Card{Rank: deck.Seven, Suit: deck.Hearts}, deck.Card{Rank: deck.Nine, Suit: deck.Hearts}, deck.Card{Rank: deck.Ten, Suit: deck.Hearts}

	out := tuitest.StripANSI(Strip{Cards: []deck.Card{seven, nine}, Cursor: 1}.Render(theme))
	assert.NotContains(t, out, "♥>", "the marker is glued to the card before it: %q", out)
	assert.Regexp(t, `7♥[ \x{a0}]+>9♥`, out)

	out = tuitest.StripANSI(Strip{Cards: []deck.Card{seven, ten}, Cursor: 1}.Render(theme))
	assert.Regexp(t, `7♥[ \x{a0}]+>10♥`, out, "a two-digit rank keeps the gap too")
}

func TestStrip_ACursorOnAStagedCardShowsBoth(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	hand := testHand(4)

	out := tuitest.StripANSI(Strip{Cards: hand, Staged: Selection(1, 2), Cursor: 1}.Render(theme))
	assert.Contains(t, out, ">2♠*", "the cursor is lost on a staged card: %q", out)
	assert.Contains(t, out, " 3♠*", "the other staged card is still starred")
	assert.Equal(t, 1, strings.Count(out, ">"))
}
