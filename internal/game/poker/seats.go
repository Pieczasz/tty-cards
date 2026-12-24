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
	Hand        string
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
		if view := extra.seatView(leaver, viewer); !view.Folded {
			seats = append(seats, view)
		}
	}
	return seats
}

func seatedView(state *game.State, extra *State, i int, viewer string) SeatView {
	s := extra.seatView(state.Players[i], viewer)
	s.IsDealer = s.PlayerID == extra.dealt.dealer
	s.IsSB = s.PlayerID == extra.dealt.smallBlind
	s.IsBB = s.PlayerID == extra.dealt.bigBlind
	s.IsTurn = state.Phase == game.Playing && state.CurrentTurn == i && !extra.HandComplete()
	return s
}

func (s *State) seatView(p *game.Player, viewer string) SeatView {
	seat := s.seatOrZero(p.ID)
	view := SeatView{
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
	shownDown := s.ReachedShowdown && !view.Folded
	if view.IsHero || shownDown {
		view.Hole = slices.Clone(p.Cards)
	}
	if shownDown {
		view.Hand = handName(p, s.Table)
	}
	return view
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
		held := handName(w, s.Table)
		if i > 0 && held != hand {
			return ""
		}
		hand = held
	}
	return hand
}

func handName(p *game.Player, board []deck.Card) string {
	return classifyHand(slices.Concat(p.Cards, board)).Rank.String()
}
