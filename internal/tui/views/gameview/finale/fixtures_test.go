package finale

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

type scenario struct {
	name          string
	match         Match
	width, height int
	dark          bool
}

func pokerSix() Match {
	return Match{
		Flavour: pokerLook, Game: "Poker", Viewer: 0, Seed: SeedFrom("poker-six"),
		Players: []Player{
			{Name: "nova", Place: 1, Result: 4820, Rated: true, RatingDelta: 24},
			{Name: "alice", Place: 2, Result: 2310, Rated: true, RatingDelta: 9},
			{Name: "bob_the_builder", Place: 3, Result: 1175, Rated: true, RatingDelta: -3},
			{Name: "carol", Place: 4, Result: 640, Rated: true, RatingDelta: -8},
			{Name: "dave", Place: 5, Result: 55, Rated: true, RatingDelta: -11},
			{Name: "eve", Place: 6, Result: 0, Rated: true, RatingDelta: -14, Left: true},
		},
	}
}

func unoFour() Match {
	return Match{
		Flavour: unoLook, Game: "Uno", Viewer: 2, Seed: SeedFrom("uno-four"),
		Players: []Player{
			{Name: "marta", Place: 1, Result: 0},
			{Name: "kuba", Place: 2, Result: 3},
			{Name: "nova", Place: 3, Result: 5},
			{Name: "ola", Place: 4, Result: 11},
		},
	}
}

func unoTen() Match {
	names := []string{"marta", "kuba", "nova", "ola", "deleted_0123456789abcdef0123456789abcdef", "zed", "x", "longname_sixteen", "tom", "ann"}
	players := make([]Player, len(names))
	for i, n := range names {
		players[i] = Player{Name: n, Place: i + 1, Result: i * 3}
	}
	players[9].Left = true
	return Match{Flavour: unoLook, Game: "Uno", Viewer: 7, Seed: SeedFrom("uno-ten"), Players: players}
}

func heartsFour() Match {
	return Match{
		Flavour: suitsLook, Game: "Hearts", Viewer: 1, Seed: SeedFrom("hearts-four"),
		Players: []Player{
			{Name: "alice", Place: 1, Result: 38},
			{Name: "nova", Place: 2, Result: 61},
			{Name: "bob", Place: 3, Result: 77},
			{Name: "carol", Place: 4, Result: 104},
		},
	}
}

func ginTwo() Match {
	return Match{
		Flavour: suitsLook, Game: "Gin Rummy", Viewer: 0, Seed: SeedFrom("gin-two"),
		Players: []Player{
			{Name: "nova", Place: 1, Result: 112},
			{Name: "alice", Place: 2, Result: 64},
		},
	}
}

func ginForfeit() Match {
	m := ginTwo()
	m.Players[1].Left = true
	return m
}

func sharedFirst() Match {
	return Match{
		Flavour: suitsLook, Game: "Crazy Eights", Viewer: 1, Seed: SeedFrom("tie"),
		Players: []Player{
			{Name: "alice", Place: 1, Result: 2},
			{Name: "nova", Place: 1, Result: 2},
			{Name: "bob", Place: 3, Result: 6},
		},
	}
}

var previews = []scenario{
	{name: "poker6-120x40", match: pokerSix(), width: 120, height: 40, dark: true},
	{name: "uno4-120x40", match: unoFour(), width: 120, height: 40, dark: true},
	{name: "hearts4-80x24", match: heartsFour(), width: 80, height: 24, dark: true},
	{name: "gin2-64x20", match: ginTwo(), width: 64, height: 20, dark: true},
	{name: "poker6-120x40-light", match: pokerSix(), width: 120, height: 40},
	{name: "uno10-200x60", match: unoTen(), width: 200, height: 60, dark: true},
	{name: "gin-forfeit-80x24", match: ginForfeit(), width: 80, height: 24, dark: true},
	{name: "tie-80x24-light", match: sharedFirst(), width: 80, height: 24},
}

var allMatches = []Match{pokerSix(), unoFour(), unoTen(), heartsFour(), ginTwo(), ginForfeit(), sharedFirst()}

func (sc scenario) model() Model {
	return New(sc.match, styles.NewTheme(sc.dark), sc.width, sc.height)
}

func framesOf(m Model) []string {
	frames := []string{m.View()}
	for !m.Done() {
		m.frame++
		frames = append(frames, m.View())
	}
	return frames
}

var (
	pokerLook = Flavour{Unit: Chips, Glyphs: []string{"●"}, Inks: suitInks, Trophy: deck.Card{Rank: deck.Ace, Suit: deck.Spades}}
	unoLook   = Flavour{Unit: Cards, Glyphs: []string{"■"}, Inks: suitInks, Trophy: deck.Card{Rank: deck.Wild, Suit: deck.NoSuit}, Pack: components.UnoPack}
	suitsLook = Suits(Points, deck.Card{Rank: deck.Ace, Suit: deck.Hearts})
)
