package ginrummy

import (
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

func deadwoodAfterLayoffs(deadwood []deck.Card, knockerMelds [][]deck.Card) int {
	remaining, _ := applyLayoffs(deadwood, knockerMelds)
	return sumDeadwood(remaining)
}

func applyLayoffs(
	opponentDeadwood []deck.Card, knockerMelds [][]deck.Card,
) (remaining, laidOff []deck.Card) {
	melds := cloneMelds(knockerMelds)
	remaining = slices.Clone(opponentDeadwood)

	for anotherPass := true; anotherPass; {
		anotherPass = false
		for i := 0; i < len(remaining); {
			meld, ok := findAttach(remaining[i], melds)
			if !ok {
				i++
				continue
			}
			melds[meld] = append(melds[meld], remaining[i])
			laidOff = append(laidOff, remaining[i])
			remaining = slices.Delete(remaining, i, i+1)
			anotherPass = true
		}
	}
	return remaining, laidOff
}

func findAttach(card deck.Card, melds [][]deck.Card) (int, bool) {
	runsBeforeSets := []func(deck.Card, []deck.Card) bool{extendsRun, extendsSet}
	for _, extends := range runsBeforeSets {
		if i := slices.IndexFunc(melds, func(meld []deck.Card) bool { return extends(card, meld) }); i >= 0 {
			return i, true
		}
	}
	return 0, false
}

func extendsSet(card deck.Card, meld []deck.Card) bool {
	return isSet(meld) && len(meld) < maxSetSize && card.Rank == meld[0].Rank
}

func extendsRun(card deck.Card, meld []deck.Card) bool {
	if !isRun(meld) {
		return false
	}
	lowest, highest := slices.MinFunc(meld, byRunOrder), slices.MaxFunc(meld, byRunOrder)
	if card.Suit != lowest.Suit {
		return false
	}
	order := deck.RunOrder(card.Rank)
	return order == deck.RunOrder(lowest.Rank)-1 || order == deck.RunOrder(highest.Rank)+1
}
