package hearts

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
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
	case components.KeySpace:
		m.togglePassSelection()
	case components.KeyEnter:
		m.handleEnter()
	}
	return nil
}

func (m *model) togglePassSelection() {
	if m.handPhase != logic.PhasePassing || !m.Base.MyTurn {
		return
	}
	card, ok := m.SelectedCard()
	if !ok {
		return
	}
	if errors.Is(m.ActionErr, errNeedThreeCards) {
		m.ClearRefusal()
	}
	if _, staged := m.passSelected[card]; staged {
		delete(m.passSelected, card)
		return
	}
	if len(m.passSelected) < logic.CardsToPass {
		m.passSelected[card] = struct{}{}
	}
}

func (m *model) handleEnter() {
	if m.handPhase == logic.PhaseHandOver && !m.matchComplete {
		if m.Base.MyTurn {
			m.submit(logic.ActionNextHand{})
		}
		return
	}
	if !m.Base.MyTurn {
		return
	}
	if m.handPhase == logic.PhasePassing {
		m.submitPass()
		return
	}
	if card, ok := m.SelectedCard(); ok {
		m.submit(logic.ActionPlayCard{Card: card})
	}
}

var errNeedThreeCards = fmt.Errorf("select exactly %d cards (space to toggle)", logic.CardsToPass)

func (m *model) submitPass() {
	if len(m.passSelected) != logic.CardsToPass {
		m.Refuse(errNeedThreeCards)
		return
	}
	m.submit(logic.ActionPassCards{Cards: slices.Collect(maps.Keys(m.passSelected))})
}

func (m *model) submit(action game.Action) {
	if m.Submit(action) == nil {
		m.clearPassSelection()
	}
}
