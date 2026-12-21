package hearts

import (
	"cmp"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

func sortHands(players []*game.Player) {
	for _, p := range players {
		slices.SortFunc(p.Cards, bySuitThenRank)
	}
}

func bySuitThenRank(a, b deck.Card) int {
	return cmp.Or(cmp.Compare(a.Suit, b.Suit), cmp.Compare(deck.RankValue(a.Rank), deck.RankValue(b.Rank)))
}

func findTwoOfClubs(state *game.State) int {
	for i, p := range state.Players {
		if slices.Contains(p.Cards, twoOfClubs) {
			return i
		}
	}
	return 0
}

func passRecipient(from int, dir PassDirection, n int) int {
	switch dir {
	case PassLeft:
		return game.SeatAt(from+1, n)
	case PassRight:
		return game.SeatAt(from-1, n)
	case PassAcross:
		return game.SeatAt(from+2, n)
	case PassNone:
	}
	return from
}

func deliverPasses(state *game.State, extra *State) {
	n := len(state.Players)
	for i, p := range state.Players {
		recipient := state.Players[passRecipient(i, extra.PassDirection, n)]
		recipient.Cards = append(recipient.Cards, extra.PendingPasses[p.ID]...)
	}
	sortHands(state.Players)
}

func nextUnpassedSeat(state *game.State, extra *State, from int) int {
	return game.NextSeat(from, len(state.Players), func(seat int) bool {
		return !extra.passed(state.Players[seat].ID)
	})
}

func handHasSuit(hand []deck.Card, suit deck.Suit) bool {
	return slices.ContainsFunc(hand, func(c deck.Card) bool { return c.Suit == suit })
}

func onlyHearts(hand []deck.Card) bool {
	return len(hand) > 0 &&
		!slices.ContainsFunc(hand, func(c deck.Card) bool { return c.Suit != deck.Hearts })
}

func isPenaltyCard(c deck.Card) bool {
	return c.Suit == deck.Hearts || c == queenOfSpades
}

func hasNonPenaltyCard(hand []deck.Card) bool {
	return slices.ContainsFunc(hand, func(c deck.Card) bool { return !isPenaltyCard(c) })
}

func trickWinner(state *game.State, extra *State) int {
	bestValue := -1
	winnerSeat := extra.TrickLeader
	for seat, p := range state.Players {
		card, ok := extra.TrickCards[p.ID]
		if !ok || card.Suit != extra.LedSuit {
			continue
		}
		if v := deck.RankValue(card.Rank); v > bestValue {
			bestValue = v
			winnerSeat = seat
		}
	}
	return winnerSeat
}

func trickPoints(cards map[string]deck.Card) int {
	pts := 0
	for _, c := range cards {
		if c.Suit == deck.Hearts {
			pts++
		}
		if c == queenOfSpades {
			pts += queenOfSpadesPoints
		}
	}
	return pts
}

func scoreHand(state *game.State, extra *State) {
	extra.MoonShooter = moonShooter(state.Players, extra.HandPoints)
	if extra.MoonShooter != "" {
		state.Logger().Info("hearts moon shot",
			"hand", extra.HandNumber, "shooter", extra.MoonShooter, "points_each", PointsPerHand)
	}
	for _, p := range state.Players {
		extra.CumulativeScores[p.ID] += extra.chargedPoints(p.ID)
	}
	state.Logger().Info("hearts hand scored",
		"hand", extra.HandNumber,
		"pass_direction", extra.PassDirection.String(),
		"hand_points", extra.HandPoints,
		"totals", extra.CumulativeScores)
}

func moonShooter(players []*game.Player, handPoints map[string]int) string {
	for _, p := range players {
		if handPoints[p.ID] == PointsPerHand {
			return p.ID
		}
	}
	return ""
}

func threeMostDangerous(hand []deck.Card) []deck.Card {
	if len(hand) <= CardsToPass {
		return slices.Clone(hand)
	}
	mostDangerousFirst := slices.SortedFunc(slices.Values(hand), func(a, b deck.Card) int {
		return cmp.Or(cmp.Compare(passDanger(b), passDanger(a)), cmp.Compare(a.Suit, b.Suit))
	})
	return mostDangerousFirst[:CardsToPass]
}

func passDanger(c deck.Card) int {
	const spadeTier, heartTier = 100, 50
	switch {
	case c == queenOfSpades:
		return spadeTier + 2
	case c.Suit == deck.Spades && (c.Rank == deck.Ace || c.Rank == deck.King):
		return spadeTier + deck.RankValue(c.Rank) - deck.RankValue(deck.King)
	case c.Suit == deck.Hearts:
		return heartTier + deck.RankValue(c.Rank)
	default:
		return deck.RankValue(c.Rank)
	}
}

func firstLegalCard(extra *State, p *game.Player) (deck.Card, bool) {
	for _, c := range p.Cards {
		if validatePlayCard(extra, p.Cards, c) == nil {
			return c, true
		}
	}
	return deck.Card{}, false
}
