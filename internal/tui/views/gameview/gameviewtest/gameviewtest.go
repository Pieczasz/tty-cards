// Package gameviewtest drives a table view through the end of a match the way a live session sees it.
package gameviewtest

import (
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
)

type tableView interface {
	tea.Model
	Listen() tea.Cmd
	FinaleShowing() bool
}

type Seat struct {
	tableView

	tick tea.Cmd
}

func Sit(tb testing.TB, m tea.Model) *Seat {
	tb.Helper()
	view, ok := m.(tableView)
	require.True(tb, ok, "%T is not a table view", m)
	return &Seat{tableView: view}
}

func (s *Seat) Watch(happen func()) {
	happen()
	_, cmd := s.Update(s.Listen()())
	if s.FinaleShowing() {
		s.tick = lastOf(cmd)
	}
}

// The other commands of the batch wait on the table's feed, so only the finale's own tick may run here.
func lastOf(cmd tea.Cmd) tea.Cmd {
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		return nil
	}
	return batch[len(batch)-1]
}

func (s *Seat) Screen() string {
	return tuitest.StripANSI(s.View().Content)
}

func (s *Seat) NextFrame() bool {
	if s.tick == nil {
		return false
	}
	_, s.tick = s.Update(s.tick())
	return true
}

func (s *Seat) Skip(tb testing.TB) {
	tb.Helper()
	require.True(tb, s.FinaleShowing(), "the finale is not on screen")
	for !strings.Contains(s.Screen(), "enter continue") {
		require.True(tb, s.NextFrame(), "the finale stopped before its last frame")
		_, _ = s.Update(tuitest.Key("x"))
	}
	require.True(tb, s.FinaleShowing(), "a skip lands on the last frame, it does not leave the finale")
}

func (s *Seat) Continue(tb testing.TB) {
	tb.Helper()
	s.Skip(tb)
	_, cmd := s.Update(tuitest.Key("enter"))
	require.NotNil(tb, cmd, "enter on the last frame leaves the finale")
	msg := cmd()
	require.IsType(tb, finale.ContinueMsg{}, msg)
	_, _ = s.Update(msg)
	require.False(tb, s.FinaleShowing())
}
