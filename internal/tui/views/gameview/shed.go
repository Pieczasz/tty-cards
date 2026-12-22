package gameview

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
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
	case key == "d" && t.Base.MyTurn && !t.Picker.Open:
		_ = t.Submit(moves.Draw)
	case !t.Picker.Open:
		t.selectDigit(key)
	}
	return nil
}

func (t *ShedTable) step(dx, dy int) {
	if !t.Picker.Step(dx, dy) {
		t.moveCursor(dx)
	}
}

func (t *ShedTable) play(moves ShedMoves) {
	card, ok := t.SelectedCard()
	if !t.Base.MyTurn || !ok {
		return
	}

	if t.Picker.Open {
		if choice, picked := t.Picker.Pick(); picked {
			_ = t.Submit(moves.Play(card, choice))
		}
		return
	}

	if moves.Wild(card) {
		t.Picker.Show()
		return
	}
	_ = t.Submit(moves.Play(card, deck.NoSuit))
}

func (t *ShedTable) handLayout() (rows int, miniPiles bool) {
	g := t.Global
	if t.Picker.Open {
		return stripRowsBesidePicker(g.Width, g.Height), false
	}
	return HandLayout(g.Width, g.Height, len(t.Base.Hand))
}

func stripRowsBesidePicker(width, height int) int {
	if !IsCompact(width, height) {
		return 0
	}
	return min(HandRows(width, height), components.FanRows)
}

func (t *ShedTable) RenderPiles(discard deck.Card) string {
	theme := t.Global.Palette()
	if _, mini := t.handLayout(); !mini {
		full := RenderPiles(theme, t.Base.DeckSize, components.RenderPackCard(theme, t.Pack, discard, false))
		if t.fitsBetweenTheSides(lg.Width(full)) {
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
	left, right := FitOpponentSides(g.Palette(), t.Base, g.Width, g.Height, IsCompact(g.Width, g.Height))
	return width <= g.Width-2*SideWidth(g.Width, left, right)
}

func (t *ShedTable) RenderTable(center string) tea.View {
	if screen, ok := t.Overlay(); ok {
		return tea.NewView(screen)
	}
	g := t.Global
	if t.Base.Phase != game.Playing {
		return tea.NewView(t.renderOffTable())
	}

	minimalSeats := IsCompact(g.Width, g.Height)
	top := RenderOpponentTop(g.Palette(), t.Base, g.Width, minimalSeats)
	if t.Picker.Open {
		center = t.Picker.Render(g.Palette())
	}

	pickerNeedsTheRow := t.Picker.Open && !t.fitsBetweenTheSides(lg.Width(center))
	return tea.NewView(RenderBands(g, top, t.renderHero(), t.keyHints(), func(height int) string {
		left, right := FitOpponentSides(g.Palette(), t.Base, g.Width, height, minimalSeats)
		if pickerNeedsTheRow {
			left, right = "", ""
		}
		return RenderTableRow(g.Width, height, left, styles.MarginTop(1, center), right)
	}))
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
		return RenderWaitingScreen(t.Global, t.Base.Phase, t.Base.WinnerName)
	case endsWithStandings(t.Base.EndReason):
		return renderShedResult(t.Global, t.Base, t.standings, t.HeroID())
	}
	var h HandOver
	h.ApplyMatchEnd(t.Base.EndReason, true, t.Base.Phase, t.Base.WinnerName, nil)
	return RenderHandOver(t.Global, h)
}

func endsWithStandings(reason game.EndReason) bool {
	return reason == game.EndReasonWin || reason == game.EndReasonForfeit
}

func (t *ShedTable) renderHero() string {
	g := t.Global
	status := RenderStatus(g.Palette(), t.Base.CurrentPlayerName, t.Base.MyTurn, t.Base.TurnRemaining)
	rows, _ := t.handLayout()
	hand := RenderHand(g.Palette(), Hand{Pack: t.Pack, Cards: t.Base.Hand, Cursor: t.Selected}, HandWidth(g.Width), rows)
	return RenderHeroBand(g.Palette(), t.ActionErr, status, hand)
}
