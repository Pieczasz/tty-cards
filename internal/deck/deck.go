package deck

import (
	"crypto/rand"
	mrand "math/rand/v2"
	"slices"
)

type Pile struct {
	cards []Card
}

func New(cards []Card) *Pile {
	return &Pile{
		cards: slices.Clone(cards),
	}
}

func (p *Pile) Shuffle() {
	var seed [32]byte
	_, _ = rand.Read(seed[:])
	mrand.New(mrand.NewChaCha8(seed)).Shuffle(len(p.cards), func(i, j int) { //nolint:gosec // G404: seeded from crypto/rand just above
		p.cards[i], p.cards[j] = p.cards[j], p.cards[i]
	})
}

func (p *Pile) Peek() (Card, bool) {
	if p.IsEmpty() {
		return Card{}, false
	}
	return p.cards[len(p.cards)-1], true
}

func (p *Pile) Draw() (Card, bool) {
	top, ok := p.Peek()
	if ok {
		p.cards = p.cards[:len(p.cards)-1]
	}
	return top, ok
}

func (p *Pile) DrawN(cardsToDraw int) ([]Card, bool) {
	if cardsToDraw < 0 || cardsToDraw > len(p.cards) {
		return nil, false
	}

	splitIdx := len(p.cards) - cardsToDraw
	topmostFirst := slices.Clone(p.cards[splitIdx:])
	slices.Reverse(topmostFirst)
	p.cards = p.cards[:splitIdx]
	return topmostFirst, true
}

func (p *Pile) Add(cards ...Card) {
	p.cards = append(p.cards, cards...)
}

func (p *Pile) Size() int {
	return len(p.cards)
}

func (p *Pile) IsEmpty() bool {
	return len(p.cards) == 0
}

func (p *Pile) Cards() []Card {
	return slices.Clone(p.cards)
}

const standardDeckSize = 52

func Standard() []Card {
	cards := make([]Card, 0, standardDeckSize)
	for s := Spades; s <= Clubs; s++ {
		for r := Ace; r <= King; r++ {
			cards = append(cards, Card{Rank: r, Suit: s})
		}
	}
	return cards
}
