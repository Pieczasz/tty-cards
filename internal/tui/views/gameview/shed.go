package gameview

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type ShedTable struct {
	Session
	Picker    ChoicePicker
	Pack      components.Pack
	standings []game.Standing
}

type ShedMoves struct {
	Wild func(deck.Card) bool
	Play func(card deck.Card, choice deck.Suit) game.Action
	Draw game.Action
}

func (t *ShedTable) Sync(fn func(*game.State)) {
	t.Session.Sync(fn)
	if !t.Base.MyTurn {
		t.Picker.Open = false
	}
	if t.Base.Phase == game.Finished {
		t.standings = t.Bound.Standings()
	}
}

func (t *ShedTable) Handle(msg tea.Msg, sync func(), moves ShedMoves) tea.Cmd {
	return t.Dispatch(msg, sync, func(key string) tea.Cmd { return t.handleKey(key, moves) })
}

func (t *ShedTable) handleKey(key string, moves ShedMoves) tea.Cmd {
	if key == components.KeyEsc && t.Picker.Open {
		t.Picker.Open = false
		return nil
	}
	if cmd, ok := t.HandleLeaveKey(key); ok {
		return cmd
	}
	if dx, dy, ok := components.ArrowStep(key); ok {
		t.step(dx, dy)
		return nil
	}

	switch {
	case key == components.KeyEnter:
		t.play(moves)
	case key == "d" && !t.Picker.Open:
		t.SubmitOnTurn(moves.Draw)
	case !t.Picker.Open:
		t.selectDigit(key)
	}
	return nil
}

func (t *ShedTable) step(dx, dy int) {
	if t.Picker.Step(dx, dy) {
		t.releaseEnter()
		return
	}
	t.moveCursor(dx)
}

func (t *ShedTable) play(moves ShedMoves) {
	card, ok := t.SelectedCard()
	if !t.Base.MyTurn || !ok || t.moveNotShownYet {
		return
	}

	if t.Picker.Open {
		if choice, picked := t.Picker.Pick(); picked {
			t.SubmitOnTurn(moves.Play(card, choice))
		}
		return
	}

	if moves.Wild(card) {
		t.Picker.Show()
		t.holdEnter()
		return
	}
	t.SubmitOnTurn(moves.Play(card, deck.NoSuit))
}

func (t *ShedTable) handLayout() (rows int, miniPiles bool) {
	g := t.Global
	if t.Picker.Open {
		return stripRowsBesidePicker(g.Width, g.Height), false
	}
	return HandLayout(g.Width, g.Height, len(t.Base.Hand), len(t.Base.Opponents))
}

func stripRowsBesidePicker(width, height int) int {
	if !IsCompact(width, height) {
		return unlimitedRows
	}
	return min(HandRows(width, height), components.FanRows)
}

func (t *ShedTable) RenderPiles(discard deck.Card) string {
	theme := t.Global.Palette()
	if _, mini := t.handLayout(); !mini {
		full := RenderPiles(theme, t.Base.DeckSize, components.RenderPackCard(theme, t.Pack, discard))
		if t.fitsBetweenTheSides(styles.Width(full)) {
			return full
		}
	}
	return RenderMiniPiles(theme, t.Base.DeckSize, components.RenderPackMiniCard(theme, t.Pack, discard))
}

func (t *ShedTable) fitsBetweenTheSides(width int) bool {
	g := t.Global
	if width <= g.Width-2*maxSideWidth(g.Width) {
		return true
	}
	left, right := FitOpponentSides(g.Palette(), t.Base, maxSideWidth(g.Width), g.Height, IsCompact(g.Width, g.Height))
	return width <= g.Width-2*SideWidth(g.Width, left, right)
}

func (t *ShedTable) RenderTable(center string) tea.View {
	if screen, ok := t.Overlay(); ok {
		return tea.NewView(screen)
	}
	if t.Base.Phase != game.Playing {
		return tea.NewView(t.renderOffTable())
	}
	if t.Picker.Open {
		center = t.Picker.Render(t.Global.Palette())
	}

	term := t.Global.Terminal
	top := RenderOpponentTop(term.Palette(), t.Base, term.Width, IsCompact(term.Width, term.Height))
	return tea.NewView(RenderBands(term, top, t.renderHero(), t.keyHints(), func(height int) string {
		left, right := t.renderSides(styles.Width(center), height)
		return RenderTableRow(term.Width, height, left, styles.MarginTop(1, center), right)
	}))
}

func (t *ShedTable) renderSides(centerWidth, height int) (left, right string) {
	pickerNeedsTheRow := t.Picker.Open && !t.fitsBetweenTheSides(centerWidth)
	if pickerNeedsTheRow {
		return "", ""
	}
	term := t.Global.Terminal
	return FitOpponentSides(term.Palette(), t.Base, SideRoom(term.Width, centerWidth), height, IsCompact(term.Width, term.Height))
}

func (t *ShedTable) keyHints() []styles.Hint {
	switch {
	case t.Picker.Open:
		return pickerKeyHints
	case !t.Base.MyTurn:
		return WaitingKeyHints
	}
	return handKeyHints
}

func (t *ShedTable) renderOffTable() string {
	switch {
	case t.Base.Phase != game.Finished:
		return RenderWaitingScreen(t.Global.Terminal)
	case finale.Wanted(t.Base.EndReason):
		return renderShedResult(t.Global.Terminal, t.Base, t.standings, t.HeroID())
	}
	var h HandOver
	h.ApplyMatchEnd(t.Base, true)
	return RenderHandOver(t.Global.Terminal, h)
}

func (t *ShedTable) renderHero() string {
	rows, _ := t.handLayout()
	return t.RenderHero(Hand{Pack: t.Pack}, rows)
}
