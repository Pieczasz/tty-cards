package router

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type countingModel struct{ inits *int }

func (m countingModel) Init() tea.Cmd                       { *m.inits++; return nil }
func (m countingModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m countingModel) View() tea.View                      { return tea.NewView("counting") }

func TestRouter_InitArmsTheFirstViewExactlyOnce(t *testing.T) {
	t.Parallel()

	var inits int
	r := New(GlobalContext{})
	r.Register(RouteHome, func(GlobalContext, Payload) tea.Model { return countingModel{inits: &inits} })

	r.Init()

	assert.Equal(t, 1, inits)
	require.NotNil(t, r.active, "Init is what puts a view on screen")
	assert.Equal(t, RouteHome, r.activeKey)
}

func TestRouter_GotoArmsTheViewExactlyOnce(t *testing.T) {
	t.Parallel()

	var home, next int
	r := New(GlobalContext{})
	r.Register(RouteHome, func(GlobalContext, Payload) tea.Model { return countingModel{inits: &home} })
	r.Register("next", func(GlobalContext, Payload) tea.Model { return countingModel{inits: &next} })

	r.Init()
	r.Update(ChangeViewMsg{ViewName: "next"})

	assert.Equal(t, 1, home)
	assert.Equal(t, 1, next)
}
