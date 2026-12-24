package components

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var unoColours = []deck.Suit{logic.ColorRed, logic.ColorYellow, logic.ColorGreen, logic.ColorBlue}

var unoFaces = []struct {
	rank   deck.Rank
	centre string
}{
	{logic.Zero, "0"}, {logic.One, "1"}, {deck.Two, "2"}, {deck.Five, "5"}, {deck.Nine, "9"},
	{logic.Skip, "S K I P"}, {logic.Reverse, "REV"}, {logic.DrawTwo, "+ 2"},
}

func background(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func foreground(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("38;2;%d;%d;%d", r>>8, g>>8, b>>8)
}

func toneOf(t *styles.Theme, suit deck.Suit) color.Color {
	tone, _ := unoTone(t, suit)
	return tone
}

func TestRenderUnoCard_IsDrawnInItsColourWithItsFaceAndNoSuit(t *testing.T) {
	t.Parallel()

	for _, dark := range []bool{true, false} {
		theme := styles.NewTheme(dark)
		for _, colour := range unoColours {
			for _, face := range unoFaces {
				card := deck.Card{Rank: face.rank, Suit: colour}
				out := RenderPackCard(theme, UnoPack, card)
				plain := tuitest.StripANSI(out)
				name := fmt.Sprintf("%s (dark=%v)", UnoText(card), dark)

				lines := strings.Split(plain, "\n")
				require.Len(t, lines, FaceHeight+3, name)
				assert.Truef(t, strings.HasPrefix(lines[2], "│"+UnoText(card)+" "), "%s: the corner reads %q", name, lines[2])
				assert.Truef(t, strings.HasSuffix(lines[8], " "+UnoText(card)+"│"), "%s: the far corner reads %q", name, lines[8])
				assert.Containsf(t, plain, face.centre, "%s: the face is missing", name)
				assert.NotRegexpf(t, "[♠♥♦♣]", plain, "%s: an Uno card has no suit pips", name)
				assert.Containsf(t, out, background(toneOf(theme, colour)), "%s: the card is not painted its colour", name)
				for _, other := range unoColours {
					if other != colour {
						assert.NotContainsf(t, out, background(toneOf(theme, other)), "%s carries another colour", name)
					}
				}
			}
		}
	}
}

func TestRenderUnoCard_NoTwoFacesReadTheSameWithoutColour(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	seen := map[string]string{}
	for _, card := range allUnoCards() {
		plain := tuitest.StripANSI(RenderPackCard(theme, UnoPack, card))
		assert.Empty(t, seen[plain], "%s is drawn like another card", UnoText(card))
		seen[plain] = UnoText(card)
	}
}

func TestRenderUnoCard_AnUnplayedWildShowsEveryColour(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for rank, face := range map[deck.Rank]string{logic.Wild: "W I L D", logic.WildDrawFour: "W+4"} {
		out := RenderPackCard(theme, UnoPack, deck.Card{Rank: rank})
		assert.Contains(t, tuitest.StripANSI(out), face)
		for _, colour := range unoColours {
			assert.Contains(t, out, foreground(toneOf(theme, colour)), "%s lacks one of the four colours", face)
			assert.NotContains(t, out, background(toneOf(theme, colour)), "%s in hand has no colour yet", face)
		}
	}
}

func TestRenderUnoCard_APlayedWildShowsTheChosenColour(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	for _, colour := range unoColours {
		out := RenderPackCard(theme, UnoPack, deck.Card{Rank: logic.Wild, Suit: colour})
		assert.Contains(t, tuitest.StripANSI(out), "W I L D")
		assert.Contains(t, out, background(toneOf(theme, colour)))
	}
}

func TestRenderUnoCard_TheTextIsCentred(t *testing.T) {
	t.Parallel()
	for _, card := range allUnoCards() {
		row := unoFaceCells(card)[unoTextRow]
		mirrored := slices.Clone(row)
		slices.Reverse(mirrored)
		for col := range row {
			assert.Equal(t, row[col] == " ", mirrored[col] == " ", "%s is off centre: %q", UnoText(card), strings.Join(row, ""))
		}
	}
}

func TestRenderUnoCard_WildSpellsTheFourColours(t *testing.T) {
	t.Parallel()
	text := centredText(unoCentre(logic.Wild))
	var inks []deck.Suit
	for col, glyph := range text {
		if glyph != " " {
			inks = append(inks, wildInk(unoTextRow, col, text))
		}
	}
	assert.Equal(t, wildTextInks, inks)
}

func allUnoCards() []deck.Card {
	cards := []deck.Card{{Rank: logic.Wild}, {Rank: logic.WildDrawFour}}
	for _, colour := range unoColours {
		cards = append(cards, deck.Card{Rank: logic.Wild, Suit: colour}, deck.Card{Rank: logic.WildDrawFour, Suit: colour})
		for _, rank := range []deck.Rank{logic.Zero, logic.One, deck.Two, deck.Three, deck.Four, deck.Five, deck.Six,
			deck.Seven, deck.Eight, deck.Nine, logic.Skip, logic.Reverse, logic.DrawTwo} {
			cards = append(cards, deck.Card{Rank: rank, Suit: colour})
		}
	}
	return cards
}

func TestRenderUnoCard_SharesTheFrenchCardsFootprint(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	french := RenderCard(theme, deck.Card{Rank: deck.Ace, Suit: deck.Spades})

	for _, card := range allUnoCards() {
		out := RenderPackCard(theme, UnoPack, card)
		assert.Equal(t, lg.Width(french), lg.Width(out), "%s is the wrong width", UnoText(card))
		assert.Equal(t, lg.Height(french), lg.Height(out), "%s is the wrong height", UnoText(card))
	}
}

func TestRenderFan_AnUnoFanHasTheFrenchFansShapeAndShowsEveryCorner(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	hand := allUnoCards()[:12]

	for tuck := minTuckWidth; tuck <= WidestTuck; tuck++ {
		for _, picked := range []map[int]struct{}{nil, Selection(3)} {
			uno := RenderFan(theme, UnoPack, hand, picked, tuck)
			french := RenderFan(theme, FrenchPack, testHand(len(hand)), picked, tuck)
			assert.Equal(t, lg.Width(french), lg.Width(uno), "tuck %d", tuck)
			assert.Equal(t, lg.Height(french), lg.Height(uno), "tuck %d", tuck)

			corners := strings.Split(tuitest.StripANSI(uno), "\n")[1]
			for _, card := range hand {
				assert.Contains(t, corners, "│"+UnoText(card)+" ", "tuck %d hides a corner", tuck)
			}
		}
	}
}

func TestRenderPackCard_TheTwoPacksDoNotShareACacheEntry(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	card := deck.Card{Rank: deck.Two, Suit: logic.ColorRed}

	assert.NotEqual(t, RenderCard(theme, card), RenderPackCard(theme, UnoPack, card))
	assert.Equal(t, RenderCard(theme, card), RenderPackCard(theme, FrenchPack, card))
	assert.NotEqual(t, RenderFan(theme, FrenchPack, []deck.Card{card}, nil, minTuckWidth),
		RenderFan(theme, UnoPack, []deck.Card{card}, nil, minTuckWidth))
	assert.Equal(t, unoFaceRows(theme, card, faceWidth, true), faceRows(theme, UnoPack, card, faceWidth, true))
}

func TestUnoText_NamesColourAndFace(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		card deck.Card
		want string
	}{
		{deck.Card{Rank: deck.Seven, Suit: logic.ColorRed}, "R7"},
		{deck.Card{Rank: logic.Zero, Suit: logic.ColorBlue}, "B0"},
		{deck.Card{Rank: logic.Skip, Suit: logic.ColorYellow}, "YSK"},
		{deck.Card{Rank: logic.Reverse, Suit: logic.ColorGreen}, "GRV"},
		{deck.Card{Rank: logic.DrawTwo, Suit: logic.ColorGreen}, "G+2"},
		{deck.Card{Rank: logic.Wild}, "W"},
		{deck.Card{Rank: logic.WildDrawFour}, "W+4"},
		{deck.Card{Rank: logic.Wild, Suit: logic.ColorBlue}, "BW"},
		{deck.Card{Rank: logic.WildDrawFour, Suit: logic.ColorRed}, "R+4"},
	} {
		assert.Equal(t, tc.want, UnoText(tc.card))
	}
}

func TestUnoTextForms_FitTheStripAndTheMiniCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	mini := lg.Width(RenderMiniCard(theme, deck.Card{Rank: deck.Ten, Suit: deck.Hearts}))

	cards := allUnoCards()
	strip := tuitest.StripANSI(Strip{Pack: UnoPack, Cards: cards, Cursor: 4}.Render(theme))
	for _, card := range cards {
		assert.LessOrEqual(t, lg.Width(UnoText(card)), stripLabelWidth, UnoText(card))
		assert.Contains(t, strip, UnoText(card))
		out := RenderPackMiniCard(theme, UnoPack, card)
		assert.Equal(t, mini, lg.Width(out), UnoText(card))
		assert.Contains(t, tuitest.StripANSI(out), UnoText(card)+"]")
	}
	assert.Equal(t, len(cards)*stripCellWidth, lg.Width(strip), "every cell is one width")
	assert.Contains(t, strip, ">"+UnoText(cards[4]), "the cursor is marked")
	assert.Contains(t, Strip{Pack: UnoPack, Cards: cards[2:3], Cursor: -1}.Render(theme), background(theme.UnoRed),
		"the strip keeps the card's colour")
}
