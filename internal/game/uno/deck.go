package uno

import "github.com/Pieczasz/tty-cards/internal/deck"

const (
	ColorRed    = deck.Hearts
	ColorYellow = deck.Diamonds
	ColorGreen  = deck.Clubs
	ColorBlue   = deck.Spades
	ColorWild   = deck.NoSuit
)

const (
	Zero         = deck.Zero
	One          = deck.One
	Skip         = deck.Skip
	Reverse      = deck.Reverse
	DrawTwo      = deck.DrawTwo
	Wild         = deck.Wild
	WildDrawFour = deck.WildDrawFour
)

const (
	deckSize        = 108
	wildsOfEachKind = 4
)

func initialDeck() []deck.Card {
	colors := []deck.Suit{ColorRed, ColorYellow, ColorGreen, ColorBlue}
	twicePerColor := []deck.Rank{
		One, deck.Two, deck.Three, deck.Four, deck.Five, deck.Six, deck.Seven, deck.Eight, deck.Nine,
		Skip, Reverse, DrawTwo,
	}

	cards := make([]deck.Card, 0, deckSize)
	for _, color := range colors {
		cards = append(cards, deck.Card{Rank: Zero, Suit: color})
		for _, rank := range twicePerColor {
			card := deck.Card{Rank: rank, Suit: color}
			cards = append(cards, card, card)
		}
	}
	for range wildsOfEachKind {
		cards = append(cards,
			deck.Card{Rank: Wild, Suit: ColorWild},
			deck.Card{Rank: WildDrawFour, Suit: ColorWild},
		)
	}
	return cards
}
