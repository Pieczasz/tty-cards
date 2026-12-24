package poker

import (
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"

	tea "charm.land/bubbletea/v2"
)

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.Dispatch(msg, m.syncState, m.handleKey)
	return m, cmd
}

func (m *model) handleKey(key string) tea.Cmd {
	if m.answerAllInPrompt(key) || m.closeRaisePrompt(key) {
		return nil
	}
	if cmd, ok := m.HandleLeaveKey(key); ok {
		return cmd
	}
	m.handleTableKey(key)
	return nil
}

func (m *model) answerAllInPrompt(key string) bool {
	if m.pendingAllIn == nil {
		return false
	}
	action := m.pendingAllIn
	m.pendingAllIn = nil
	if components.IsYes(key) {
		m.submit(action)
	}
	return true
}

func (m *model) closeRaisePrompt(key string) bool {
	if key != components.KeyEsc || !m.raising {
		return false
	}
	m.raising = false
	return true
}

func (m *model) handleTableKey(key string) {
	if m.MoveNotShownYet() {
		return
	}
	switch key {
	case "f", "c":
		if !m.raising {
			m.answerTheBet(key)
		}
	case "a":
		m.askBeforeGoingAllIn()
	case "r":
		m.beginRaise()
	case "1", "2", "3", "4":
		m.addChip(key)
	case "[", "h", components.KeyLeft:
		m.stepRaise(-1)
	case "]", "l", components.KeyRight:
		m.stepRaise(+1)
	case components.KeyEnter:
		m.confirm()
	}
}

func (m *model) answerTheBet(key string) {
	switch {
	case key == "f" && m.canFold():
		m.submit(logic.ActionFold{})
	case key == "c" && m.canCheck():
		m.submit(logic.ActionCheck{})
	case key == "c" && m.canCall():
		m.submitOrAsk(logic.ActionCall{}, m.wholeStack(m.currentBet))
	}
}

func (m *model) askBeforeGoingAllIn() {
	if !m.canAllIn() {
		return
	}
	m.raising = false
	m.pendingAllIn = logic.ActionAllIn{}
}

func (m *model) submitOrAsk(action game.Action, shoves bool) {
	if !shoves {
		m.submit(action)
		return
	}
	m.raising = false
	m.pendingAllIn = action
}

func (m *model) addChip(key string) {
	if !m.raising {
		return
	}
	value, ok := chipForKey(key)
	if !ok {
		return
	}
	m.raiseAmount = m.clampRaise(m.raiseAmount + value)
}

func (m *model) stepRaise(direction int) {
	if !m.raising {
		return
	}
	step := smallestChip()
	switch {
	case direction >= 0:
		m.raiseAmount += step
	case m.raiseAmount > step:
		m.raiseAmount -= step
	}
	m.raiseAmount = m.clampRaise(m.raiseAmount)
}

func (m *model) confirm() {
	if m.canDeal() {
		m.submit(logic.ActionNextHand{})
		return
	}
	if m.raising && m.Base.MyTurn {
		amount := m.raiseAmount
		m.raising = false
		m.submitOrAsk(logic.ActionRaiseTo{Amount: amount}, m.wholeStack(amount))
	}
}

func (m *model) beginRaise() {
	if m.raising || !m.canRaise() {
		return
	}
	m.raising = true
	m.raiseAmount = m.raiseMin
}

func (m *model) submit(action game.Action) {
	if m.HeroID() == "" || !m.Base.MyTurn {
		return
	}
	if m.Submit(action) == nil {
		m.raising = false
	}
}

var _ router.Closer = (*model)(nil)
