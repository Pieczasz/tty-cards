package ginrummy

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/tui/router"

	tea "charm.land/bubbletea/v2"
)

var _ router.Closer = (*model)(nil)

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.Dispatch(msg, m.syncState, m.handleKey)
	return m, cmd
}

func (m *model) handleKey(key string) tea.Cmd {
	if cmd, ok := m.HandleLeaveKey(key); ok {
		return cmd
	}
	if m.HandleCursorKey(key) {
		return nil
	}

	switch key {
	case "s":
		m.submitOnTurn(logic.ActionDrawStock{})
	case "t":
		m.submitOnTurn(logic.ActionDrawDiscard{})
	case "k":
		m.handleKnock()
	case "enter":
		m.handleEnter()
	}
	return nil
}

func (m *model) handleEnter() {
	if m.phase == logic.PhaseHandOver && !m.matchComplete {
		m.submitOnTurn(logic.ActionNextHand{})
		return
	}
	if card, ok := m.discardCandidate(); ok {
		m.submit(logic.ActionDiscard{Card: card})
	}
}

func (m *model) handleKnock() {
	if card, ok := m.discardCandidate(); ok {
		m.submit(logic.ActionKnock{Discard: card})
	}
}

func (m *model) discardCandidate() (deck.Card, bool) {
	if !m.Base.MyTurn || m.phase != logic.PhaseAwaitingDiscard {
		return deck.Card{}, false
	}
	return m.SelectedCard()
}

func (m *model) submitOnTurn(action game.Action) {
	if m.Base.MyTurn {
		m.submit(action)
	}
}

func (m *model) submit(action game.Action) {
	if m.Submit(action) == nil {
		m.syncState()
	}
}
