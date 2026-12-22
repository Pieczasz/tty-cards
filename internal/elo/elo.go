// Package elo moves rating points between the seats of one table, pair by pair.
package elo

import (
	"cmp"
	"math"
	"slices"
)

const (
	DefaultRating float64 = 1500.0
	MinRating     float64 = 100.0
	maxRating     float64 = 4000.0

	kFactor float64 = 32.0
)

type Player struct {
	ID          string
	Rating      float64
	Place       int
	Provisional bool
	Left        bool
}

// CappedPairs reports the pairs that exchange nothing, by their index in the finish order.
type CappedPairs func(earlierIndex, laterIndex int) bool

func (capped CappedPairs) holds(a, b seat) bool {
	return capped != nil && capped(min(a.index, b.index), max(a.index, b.index))
}

type seat struct {
	Player

	index int
	delta float64
}

func (s seat) current() float64 { return s.Rating + s.delta }

func ToUint32(rating float64) uint32 {
	return uint32(math.Round(clampRating(rating)))
}

func Calculate(playersInFinishOrder []Player, capped CappedPairs) map[string]float64 {
	seats := seatsInFinishOrder(playersInFinishOrder)
	stake := stakePerPair(len(seats))
	for upper := range seats {
		for lower := upper + 1; lower < len(seats); lower++ {
			if !movesNothing(seats[upper], seats[lower], capped) {
				transfer(&seats[upper], &seats[lower], stake)
			}
		}
	}
	return ratingsByID(seats)
}

func seatsInFinishOrder(players []Player) []seat {
	seats := make([]seat, len(players))
	for i, player := range players {
		player.Rating = clampRating(player.Rating)
		seats[i] = seat{Player: player, index: i}
	}
	orderTiedSeatsDeterministically(seats)
	return seats
}

func orderTiedSeatsDeterministically(seats []seat) {
	for start := 0; start < len(seats); {
		end := start + 1
		for end < len(seats) && drew(seats[start].Player, seats[end].Player) {
			end++
		}
		slices.SortFunc(seats[start:end], func(a, b seat) int {
			return cmp.Or(cmp.Compare(b.Rating, a.Rating), cmp.Compare(a.ID, b.ID))
		})
		start = end
	}
}

func stakePerPair(seats int) float64 {
	return kFactor / float64(max(seats-1, 1))
}

func movesNothing(a, b seat, capped CappedPairs) bool {
	bothLeft := a.Left && b.Left
	return bothLeft || capped.holds(a, b)
}

func transfer(upper, lower *seat, stake float64) {
	moved := capTransfer(rawTransfer(upper.Player, lower.Player, stake), upper.current(), lower.current())
	up, down := unpaidAgainstProvisional(upper.Player, lower.Player, moved, -moved)
	upper.delta += unpaidToLeaver(upper.Player, up)
	lower.delta += unpaidToLeaver(lower.Player, down)
}

func rawTransfer(upper, lower Player, stake float64) float64 {
	score := 1.0
	if drew(upper, lower) {
		score = 0.5
	}
	return stake * (score - expectedScore(upper.Rating, lower.Rating))
}

func drew(a, b Player) bool {
	return a.Place != 0 && a.Place == b.Place
}

func expectedScore(ratingA, ratingB float64) float64 {
	return 1.0 / (1.0 + math.Pow(10.0, (ratingB-ratingA)/400.0))
}

func capTransfer(moved, gainsRating, losesRating float64) float64 {
	if moved < 0 {
		return -min(-moved, max(maxRating-losesRating, 0), max(gainsRating-MinRating, 0))
	}
	return min(moved, max(maxRating-gainsRating, 0), max(losesRating-MinRating, 0))
}

func unpaidAgainstProvisional(upper, lower Player, up, down float64) (float64, float64) {
	if upper.Provisional == lower.Provisional {
		return up, down
	}
	if !upper.Provisional {
		up = min(up, 0)
	}
	if !lower.Provisional {
		down = min(down, 0)
	}
	return up, down
}

func unpaidToLeaver(player Player, delta float64) float64 {
	if player.Left {
		return min(delta, 0)
	}
	return delta
}

func ratingsByID(seats []seat) map[string]float64 {
	ratings := make(map[string]float64, len(seats))
	for _, s := range seats {
		ratings[s.ID] = clampRating(s.current())
	}
	return ratings
}

func clampRating(rating float64) float64 {
	if math.IsNaN(rating) {
		return DefaultRating
	}
	return min(max(rating, MinRating), maxRating)
}
