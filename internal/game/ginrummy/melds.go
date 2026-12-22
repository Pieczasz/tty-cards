package ginrummy

import (
	"cmp"
	"math"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

func Deadwood(hand []deck.Card) int {
	_, _, points := bestMeldSplit(hand)
	return points
}

func deadwoodPoints(c deck.Card) int { return deck.PipValue(c.Rank) }

func sumDeadwood(cards []deck.Card) int {
	total := 0
	for _, c := range cards {
		total += deadwoodPoints(c)
	}
	return total
}

func byRunOrder(a, b deck.Card) int {
	return cmp.Compare(deck.RunOrder(a.Rank), deck.RunOrder(b.Rank))
}

func bySuitThenRunOrder(a, b deck.Card) int {
	return cmp.Or(cmp.Compare(a.Suit, b.Suit), byRunOrder(a, b))
}

func sortHand(hand []deck.Card) {
	slices.SortFunc(hand, bySuitThenRunOrder)
}

func bestMeldSplit(hand []deck.Card) (melds [][]deck.Card, deadwood []deck.Card, deadwoodPts int) {
	best, points := cheapestSplit(hand, func(s split) int { return sumDeadwood(s.deadwood()) })
	return best.meldCards(), best.deadwood(), points
}

func bestDefenderSplit(hand []deck.Card, knockerMelds [][]deck.Card) (deadwood []deck.Card, pointsAfterLayoffs int) {
	best, points := cheapestSplit(hand, func(s split) int {
		return deadwoodAfterLayoffs(s.deadwood(), knockerMelds)
	})
	return best.deadwood(), points
}

func bestKnockerSplit(hand, defender []deck.Card) (melds [][]deck.Card, deadwood []deck.Card, deadwoodPts int) {
	least := Deadwood(hand)
	best, _ := cheapestSplit(hand, func(s split) int {
		if sumDeadwood(s.deadwood()) > least {
			return disqualified
		}
		_, defenderLeft := bestDefenderSplit(defender, s.meldCards())
		return -defenderLeft
	})
	return best.meldCards(), best.deadwood(), least
}

type split struct {
	hand  []deck.Card
	melds []uint16
}

func (s split) meldCards() [][]deck.Card {
	melds := make([][]deck.Card, 0, len(s.melds))
	for _, mask := range s.melds {
		meld := cardsIn(s.hand, mask)
		slices.SortStableFunc(meld, byRunOrder)
		melds = append(melds, meld)
	}
	return melds
}

func (s split) deadwood() []deck.Card {
	var melded uint16
	for _, mask := range s.melds {
		melded |= mask
	}
	return cardsIn(s.hand, ^melded)
}

func cardsIn(hand []deck.Card, mask uint16) []deck.Card {
	cards := make([]deck.Card, 0, len(hand))
	for i, card := range hand {
		if mask&(1<<i) != 0 {
			cards = append(cards, card)
		}
	}
	return cards
}

func maskOf(indexes []int) uint16 {
	var mask uint16
	for _, i := range indexes {
		mask |= 1 << i
	}
	return mask
}

const disqualified = math.MaxInt

type splitSearch struct {
	hand       []deck.Card
	candidates []uint16
	cost       func(split) int
	best       split
	lowestCost int
}

func cheapestSplit(hand []deck.Card, cost func(split) int) (best split, lowestCost int) {
	search := splitSearch{
		hand:       hand,
		candidates: generateMeldMasks(hand),
		cost:       cost,
		best:       split{hand: hand},
		lowestCost: disqualified,
	}
	search.extend(nil, 0, 0)
	return search.best, search.lowestCost
}

func (s *splitSearch) extend(melds []uint16, melded uint16, nextCandidate int) {
	if cost := s.cost(split{hand: s.hand, melds: melds}); cost < s.lowestCost {
		s.lowestCost = cost
		s.best = split{hand: s.hand, melds: slices.Clone(melds)}
	}
	for i := nextCandidate; i < len(s.candidates); i++ {
		if meld := s.candidates[i]; melded&meld == 0 {
			s.extend(append(melds, meld), melded|meld, i+1)
		}
	}
}

func generateMeldMasks(cards []deck.Card) []uint16 {
	masks := append(setMasks(cards), runMasks(cards)...)
	// Sorted because map order would pick a different split of equal cost on every run.
	slices.Sort(masks)
	return masks
}

func setMasks(cards []deck.Card) []uint16 {
	byRank := map[deck.Rank][]int{}
	for i, c := range cards {
		byRank[c.Rank] = append(byRank[c.Rank], i)
	}
	var out []uint16
	for _, idxs := range byRank {
		for size := minMeldSize; size <= min(len(idxs), maxSetSize); size++ {
			for _, combo := range combinations(idxs, size) {
				out = append(out, maskOf(combo))
			}
		}
	}
	return out
}

func runMasks(cards []deck.Card) []uint16 {
	bySuit := map[deck.Suit][]int{}
	for i, c := range cards {
		bySuit[c.Suit] = append(bySuit[c.Suit], i)
	}
	out := make([]uint16, 0, len(cards))
	for _, idxs := range bySuit {
		slices.SortFunc(idxs, func(a, b int) int { return byRunOrder(cards[a], cards[b]) })
		out = append(out, runMasksInSuit(cards, idxs)...)
	}
	return out
}

func runMasksInSuit(cards []deck.Card, idxs []int) []uint16 {
	var out []uint16
	start := 0
	for start < len(idxs) {
		end := start + 1
		for end < len(idxs) &&
			deck.RunOrder(cards[idxs[end]].Rank) == deck.RunOrder(cards[idxs[end-1]].Rank)+1 {
			end++
		}
		out = append(out, subRunMasks(idxs[start:end])...)
		start = end
	}
	return out
}

func subRunMasks(consecutive []int) []uint16 {
	var out []uint16
	for i := range consecutive {
		for j := i + minMeldSize; j <= len(consecutive); j++ {
			out = append(out, maskOf(consecutive[i:j]))
		}
	}
	return out
}

func combinations(items []int, k int) [][]int {
	var out [][]int
	var walk func(start int, cur []int)
	walk = func(start int, cur []int) {
		if len(cur) == k {
			out = append(out, slices.Clone(cur))
			return
		}
		for i := start; i < len(items); i++ {
			walk(i+1, append(cur, items[i]))
		}
	}
	walk(0, nil)
	return out
}

func isSet(meld []deck.Card) bool {
	if len(meld) < minMeldSize || len(meld) > maxSetSize {
		return false
	}
	rank := meld[0].Rank
	for _, c := range meld[1:] {
		if c.Rank != rank {
			return false
		}
	}
	return true
}

func isRun(meld []deck.Card) bool {
	if len(meld) < minMeldSize {
		return false
	}
	sorted := slices.SortedFunc(slices.Values(meld), byRunOrder)

	suit := sorted[0].Suit
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Suit != suit {
			return false
		}
		if deck.RunOrder(sorted[i].Rank) != deck.RunOrder(sorted[i-1].Rank)+1 {
			return false
		}
	}
	return true
}
