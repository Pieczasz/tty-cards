// Package deck is the cards, suits, ranks and piles every game shares.
package deck

import "slices"

type Card struct {
	Rank Rank
	Suit Suit
}

type Suit uint8

const (
	NoSuit Suit = iota
	Spades
	Hearts
	Diamonds
	Clubs
)

type Rank uint8

const (
	Ace Rank = iota + 1
	Two
	Three
	Four
	Five
	Six
	Seven
	Eight
	Nine
	Ten
	Jack
	Queen
	King
	Joker
)

const firstUnoRank = 20

const (
	Zero Rank = iota + firstUnoRank
	One
	Skip
	Reverse
	DrawTwo
	Wild
	WildDrawFour
)

var AllRanks = []Rank{
	Ace, Two, Three, Four, Five, Six, Seven, Eight, Nine, Ten, Jack, Queen, King, Joker,
	Zero, One, Skip, Reverse, DrawTwo, Wild, WildDrawFour,
}

const (
	aceHighValue  = 14
	courtPipValue = 10
)

func RankValue(r Rank) int {
	if r == Ace {
		return aceHighValue
	}
	return RunOrder(r)
}

func RunOrder(r Rank) int {
	if r < Ace || r > King {
		return 0
	}
	return int(r)
}

func PipValue(r Rank) int {
	return min(RunOrder(r), courtPipValue)
}

func RemoveOne(hand []Card, card Card) []Card {
	return RemoveEach(hand, []Card{card})
}

func RemoveEach(hand []Card, cards []Card) []Card {
	out := slices.Clone(hand)
	for _, c := range cards {
		if i := slices.Index(out, c); i >= 0 {
			out = slices.Delete(out, i, i+1)
		}
	}
	return out
}

func IsSuit(s Suit) bool {
	return s >= Spades && s <= Clubs
}
