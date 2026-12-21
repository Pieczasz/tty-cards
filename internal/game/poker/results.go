package poker

import (
	"slices"

	"github.com/Pieczasz/tty-cards/internal/game"
)

type Placing struct {
	SeatView

	Place int
	Left  bool
}

func MatchStandings(state *game.State, viewer string) []Placing {
	extra, ok := state.Extra.(*State)
	if !ok {
		return nil
	}
	ranked := rankPlayers(state, extra)
	out := make([]Placing, len(ranked))
	for i, s := range ranked {
		out[i] = Placing{SeatView: seatView(extra, s.Player, viewer), Place: s.Place, Left: hasLeft(state, s.Player)}
	}
	return out
}

func hasLeft(state *game.State, p *game.Player) bool {
	return slices.Contains(state.LeftPlayers, p)
}

func LeftThisHand(state *game.State) []string {
	extra, ok := state.Extra.(*State)
	if !ok {
		return nil
	}
	var names []string
	for _, p := range state.LeftPlayers {
		if extra.seatOrZero(p.ID).LeftAtHand == extra.HandNumber {
			names = append(names, p.DisplayName())
		}
	}
	return names
}

type PotResult struct {
	Amount  uint
	Winners []string
	Hand    string
}

func PotResults(state *game.State) []PotResult {
	extra, ok := state.Extra.(*State)
	if !ok || len(extra.PotWinners) != len(extra.Pots) {
		return nil
	}
	everyone := slices.Concat(state.Players, state.LeftPlayers)
	out := make([]PotResult, len(extra.Pots))
	for i, pot := range extra.Pots {
		out[i] = potResult(extra, everyone, pot, extra.PotWinners[i])
	}
	return out
}

func potResult(extra *State, everyone []*game.Player, pot Pot, winnerIDs []string) PotResult {
	result := PotResult{Amount: pot.Amount}
	for _, id := range winnerIDs {
		if p := playerByID(everyone, id); p != nil {
			result.Winners = append(result.Winners, p.DisplayName())
			if result.Hand == "" && len(pot.Eligible) > 1 {
				result.Hand = classifyHand(slices.Concat(p.Cards, extra.Table)).Rank.String()
			}
		}
	}
	return result
}

func playerByID(players []*game.Player, id string) *game.Player {
	if i := slices.IndexFunc(players, func(p *game.Player) bool { return p.ID == id }); i >= 0 {
		return players[i]
	}
	return nil
}

// CollectedPots splits the chips gathered in closed betting rounds into the main pot and side pots.
func CollectedPots(state *game.State) []uint {
	extra, ok := state.Extra.(*State)
	if !ok || extra.HandComplete() {
		return nil
	}
	collected := &State{Seats: make(map[string]*Seat, len(extra.Seats))}
	for id, seat := range extra.Seats {
		collected.Seats[id] = &Seat{Contributed: seat.Contributed - seat.Bet}
	}
	pots := buildSidePots(collected, contenders(state, extra))
	amounts := make([]uint, len(pots))
	for i, pot := range pots {
		amounts[i] = pot.Amount
	}
	return amounts
}
