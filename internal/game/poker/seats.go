package poker

import (
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

type SeatView struct {
	PlayerID    string
	Name        string
	Chips       uint
	ChipsAtDeal uint
	Bet         uint
	Folded      bool
	AllIn       bool
	IsDealer    bool
	IsSB        bool
	IsBB        bool
	IsTurn      bool
	IsHero      bool
	HandSize    int
	Hole        []deck.Card
}

func SeatsFor(state *game.State, viewer string) []SeatView {
	extra, ok := state.Extra.(*State)
	if !ok {
		return nil
	}
	seats := make([]SeatView, 0, len(state.Players)+len(state.LeftPlayers))
	for i := range state.Players {
		seats = append(seats, seatedView(state, extra, i, viewer))
	}
	return append(seats, leaversShownDown(state, extra, viewer)...)
}

func leaversShownDown(state *game.State, extra *State, viewer string) []SeatView {
	if !extra.ReachedShowdown {
		return nil
	}
	var seats []SeatView
	for _, leaver := range state.LeftPlayers {
		if view := seatView(extra, leaver, viewer); !view.Folded {
			seats = append(seats, view)
		}
	}
	return seats
}

func seatedView(state *game.State, extra *State, i int, viewer string) SeatView {
	s := seatView(extra, state.Players[i], viewer)
	s.IsDealer = s.PlayerID == extra.dealt.dealer
	s.IsSB = s.PlayerID == extra.dealt.smallBlind
	s.IsBB = s.PlayerID == extra.dealt.bigBlind
	s.IsTurn = state.Phase == game.Playing && state.CurrentTurn == i && !extra.HandComplete()
	return s
}

func seatView(extra *State, p *game.Player, viewer string) SeatView {
	seat := extra.seatOrZero(p.ID)
	s := SeatView{
		PlayerID:    p.ID,
		Name:        p.DisplayName(),
		Chips:       seat.Chips,
		ChipsAtDeal: seat.ChipsAtDeal,
		Bet:         seat.Bet,
		Folded:      seat.Folded,
		AllIn:       seat.AllIn,
		IsHero:      p.ID == viewer,
		HandSize:    len(p.Cards),
	}
	if s.IsHero || (extra.ReachedShowdown && !s.Folded) {
		s.Hole = slices.Clone(p.Cards)
	}
	return s
}

func CoWinners(state *game.State) []string {
	extra, ok := state.Extra.(*State)
	if !ok {
		return nil
	}
	var names []string
	for _, s := range rankPlayers(state, extra) {
		if s.Place != 1 {
			break
		}
		names = append(names, s.Player.DisplayName())
	}
	if len(names) < 2 {
		return nil
	}
	return names
}

func (s *State) WinnerNames() []string {
	names := make([]string, len(s.Winners))
	for i, w := range s.Winners {
		names[i] = w.DisplayName()
	}
	return names
}

func (s *State) WinningHand() string {
	if !s.ReachedShowdown {
		return ""
	}
	var hand string
	for i, w := range s.Winners {
		held := classifyHand(slices.Concat(w.Cards, s.Table)).Rank.String()
		if i > 0 && held != hand {
			return ""
		}
		hand = held
	}
	return hand
}
