package gameview

import (
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type Results func() map[string]int

type ending struct {
	flavour finale.Flavour
	results Results
	synced  bool
	played  bool
	showing bool
	show    finale.Model
}

func (s *Session) OnMatchEnd(results Results) {
	s.ending.results = results
}

// A view that opens on a table already over (a reconnect) missed the moment: it never plays the finale.
func (s *Session) noteFirstSync() {
	if !s.ending.synced {
		s.ending.synced = true
		s.ending.played = s.Base.Phase == game.Finished
	}
}

func (s *Session) startFinale() tea.Cmd {
	if s.ending.played || s.Bound == nil || s.Base.Phase != game.Finished || !finale.Wanted(s.Base.EndReason) {
		return nil
	}
	s.ending.played, s.ending.showing = true, true
	s.ending.show = finale.New(s.finaleMatch(), s.Global.Palette(), s.Global.Width, s.Global.Height)
	return s.ending.show.Init()
}

func (s *Session) finaleMatch() finale.Match {
	results := s.cardsLeft()
	if s.ending.results != nil {
		results = s.ending.results()
	}
	standings := s.Bound.Standings()
	m := finale.Match{
		Flavour: s.ending.flavour, Game: s.gameName(), Viewer: -1, Players: make([]finale.Player, len(standings)),
	}
	seed := make([]string, 0, len(standings)+1)
	seed = append(seed, s.slug)
	for i, st := range standings {
		m.Players[i] = finale.Player{Name: st.Player.Name, Place: st.Place, Result: results[st.Player.ID], Left: st.Left}
		if st.Player.ID == s.HeroID() {
			m.Viewer = i
		}
		seed = append(seed, st.Player.ID)
	}
	m.Seed = finale.SeedFrom(seed...)
	return m
}

func (s *Session) cardsLeft() map[string]int {
	left := make(map[string]int, len(s.Base.Seats))
	for _, seat := range s.Base.Seats {
		left[seat.ID] = seat.HandSize
	}
	return left
}

func (s *Session) routeToFinale(msg tea.Msg) (tea.Cmd, bool) {
	if _, over := msg.(finale.ContinueMsg); over {
		s.ending.showing = false
		s.holdEnter()
		return nil, true
	}
	if !s.ending.showing {
		return nil, false
	}
	show, cmd, consumed := s.ending.show.Update(msg)
	s.ending.show = show
	return cmd, consumed
}

func (s *Session) FinaleShowing() bool {
	return s.ending.showing
}

func (s *Session) Overlay() (string, bool) {
	if s.ending.showing {
		return s.ending.show.View(), true
	}
	return s.LeaveConfirmScreen()
}

func (s *Session) gameName() string {
	for _, g := range s.Global.Games {
		if g.Slug == s.slug {
			return g.Name
		}
	}
	return s.slug
}
