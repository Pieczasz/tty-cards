package poker

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
)

func handOverText(m *model) string {
	m.handComplete = true
	return tuitest.StripANSI(m.View().Content)
}

func TestHandOver_LeadsWithWhoWonWhatAndHow(t *testing.T) {
	t.Parallel()
	main := logic.PotResult{Amount: 1600, Winners: []string{"frank"}, Hand: "flush"}
	tests := []struct {
		name    string
		winners []string
		hand    string
		pots    []logic.PotResult
		want    string
	}{
		{name: "a pot won face-down", winners: []string{"alice"}, want: "alice wins the hand"},
		{
			name: "a showdown", winners: []string{"frank"}, hand: "flush", pots: []logic.PotResult{main},
			want: "frank wins the hand (1600) with a flush",
		},
		{
			name: "a chop", winners: []string{"alice", "bob"}, hand: "two pair",
			pots: []logic.PotResult{{Amount: 300, Winners: []string{"alice", "bob"}, Hand: "two pair"}},
			want: "alice and bob split the pot (300) with two pair",
		},
		{
			name: "a short stack takes the main pot",
			pots: []logic.PotResult{main, {Amount: 900, Winners: []string{"bob"}, Hand: "two pair"}},
			want: "frank wins the main pot (1600) with a flush · bob wins the side pot (900) with two pair",
		},
		{
			name: "side pots are numbered",
			pots: []logic.PotResult{main, {Amount: 900, Winners: []string{"bob"}}, {Amount: 200, Winners: []string{"carol"}}},
			want: "frank wins the main pot (1600) with a flush · bob wins side pot 1 (900) · carol wins side pot 2 (200)",
		},
		{
			name: "every pot to the same player reads as one", winners: []string{"frank"}, hand: "flush",
			pots: []logic.PotResult{main, {Amount: 900, Winners: []string{"frank"}}},
			want: "frank wins the hand (2500) with a flush",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := tableOf(200, 60, 4)
			m.handWinners, m.winningHand, m.potResults = tt.winners, tt.hand, tt.pots

			assert.Contains(t, handOverText(m), "  "+tt.want+"  ")
		})
	}
}

func TestHandOver_GivesUpDetailInOrderWhenTheLineIsTooNarrow(t *testing.T) {
	t.Parallel()
	long := []string{"sixteen_chars_aa", "sixteen_chars_bb", "sixteen_chars_cc", "sixteen_chars_dd"}
	tests := []struct {
		name    string
		winners []string
		want    string
	}{
		{name: "the hand goes before a name is cut", winners: long[:2], want: "sixteen_chars_aa and sixteen_chars_bb split the pot"},
		{name: "winners too many to name are counted", winners: long, want: "4 players split the pot with a flush"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := tableOf(styles.MinWidth, styles.MinHeight, 4)
			m.handWinners, m.winningHand = tt.winners, "flush"

			assert.Contains(t, handOverText(m), "  "+tt.want+"  ")
		})
	}
}

func TestHandOver_StacksThePotsThatDoNotFitOnOneLine(t *testing.T) {
	t.Parallel()
	m := tableOf(80, 24, 4)
	m.potResults = []logic.PotResult{
		{Amount: 1600, Winners: []string{"frank_1999"}, Hand: "three of a kind"},
		{Amount: 900, Winners: []string{"carol_the_great_"}, Hand: "straight flush"},
	}

	out := handOverText(m)

	assert.Contains(t, out, "frank_1999 wins the main pot (1600) with three of a kind")
	assert.Contains(t, out, "carol_the_great_ wins the side pot (900) with a straight flush")
}

func TestHandOver_ListsEverySeatInOneAlignedTable(t *testing.T) {
	t.Parallel()
	m := tableOf(120, 40, 4)
	m.handWinners = []string{"carol_the_great_"}
	m.seats[1].Name, m.seats[1].Hand = "carol_the_great_", "two pair"
	m.seats[1].Chips, m.seats[1].ChipsAtDeal = 1250, 1000
	m.seats[1].Hole = []deck.Card{{Rank: deck.Ten, Suit: deck.Hearts}, {Rank: deck.Nine, Suit: deck.Spades}}
	m.seats[2].Folded, m.seats[2].Chips, m.seats[2].ChipsAtDeal = true, 950, 1000
	m.seats[3].Chips, m.seats[3].ChipsAtDeal = 0, 200

	out := handOverText(m)

	assert.Regexp(t, `player +cards +hand +result +chips`, out)
	assert.Regexp(t, `carol_the_great_ +\[10♥\]\[ 9♠\] +two pair +\+250 +1250`, out)
	assert.Regexp(t, `player_2 +folded -50 +950`, out)
	assert.Regexp(t, `player_3 +out -200 +0`, out)
	ends := map[int]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		if row := strings.TrimRight(strings.TrimSuffix(strings.TrimRight(line, " "), "│"), " "); strings.HasSuffix(row, "1250") ||
			strings.HasSuffix(row, " 950") || strings.HasSuffix(row, "-200     0") {
			ends[lg.Width(row)] = true
		}
	}
	assert.Len(t, ends, 1, "the chips end in the same column")
	assert.NotContains(t, out, "◆", "chip stacks are noise on a result screen")
}

func TestHandOver_ANameIsCutOnlyWhenTheRowHasNoRoom(t *testing.T) {
	t.Parallel()
	const hero, name = 0, "sixteen_chars_aa"
	for _, size := range tuitest.GallerySizes {
		for _, change := range []uint{1000, 9000} {
			m := tableOf(size.Width, size.Height, 9)
			m.seats[hero].Name, m.seats[hero].Hole = "sixteen_chars_me", nil
			m.seats[1].Name, m.seats[1].ChipsAtDeal, m.seats[1].Folded = name, change, true
			for i := range m.seats[1:] {
				m.seats[i+1].Hand = "three of a kind"
			}
			assert.Contains(t, handOverText(m), name, "%dx%d", size.Width, size.Height)
			assert.Contains(t, handOverText(m), "sixteen_chars_me (you)", "%dx%d", size.Width, size.Height)
		}
	}
	cut, _ := resultTable{rows: []resultRow{{cells: resultCells{name, "", "", "folded -7915", "1085"}}}}.fit(30)
	assert.Less(t, cut[playerColumn].Width, len(name))
}

func TestHandOver_SitsInTheSameBoxAsTheLobby(t *testing.T) {
	t.Parallel()
	screens := map[string]func(*model){
		"hand over":    func(m *model) { m.handComplete = true },
		"busiest hand": func(m *model) { m.handComplete = true; crowdTheResult(m) },
		"match over":   func(m *model) { finishMatch(t, m) },
		"busiest match": func(m *model) {
			crowdTheResult(m)
			finishMatch(t, m, "p1")
		},
	}
	for _, size := range tuitest.GallerySizes {
		for themeName, theme := range tuitest.GalleryThemes {
			g := router.GlobalContext{Theme: theme, Width: size.Width, Height: size.Height}
			lobby := tuitest.OuterFrame(views.RenderCenteredLayout(g.Terminal, "title", "", "hints"))
			for seats := logic.MinPlayers; seats <= logic.MaxPlayers; seats++ {
				for name, setup := range screens {
					m := tableOf(size.Width, size.Height, seats)
					m.Global.Theme = theme
					setup(m)
					at := fmt.Sprintf("%s %s %dx%d %d seats", name, themeName, size.Width, size.Height, seats)
					assert.Equal(t, lobby, tuitest.OuterFrame(m.View().Content), at)
				}
			}
		}
	}
}

func TestHandOver_DrawsTheLargestBoardThatFits(t *testing.T) {
	t.Parallel()
	const miniTen = "[10♠]"

	for _, size := range []struct {
		width, height int
		minis         bool
	}{{120, 50, false}, {80, 24, true}} {
		m := tableOf(size.width, size.height, 3)
		m.handComplete = true

		out := tuitest.StripANSI(m.View().Content)

		assert.Contains(t, out, "♠", "%dx%d shows no board:\n%s", size.width, size.height, out)
		assert.Equal(t, size.minis, strings.Contains(out, miniTen), "%dx%d:\n%s", size.width, size.height, out)
	}
}
