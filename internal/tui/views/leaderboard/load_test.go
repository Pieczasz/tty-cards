package leaderboard

import (
	"context"
	"errors"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func queriedSlugs(queried *[]string) fakeUsers {
	return fakeUsers{best: func(_ context.Context, limit int, slug string) ([]db.Ranking, error) {
		*queried = append(*queried, slug)
		return rankings(limit), nil
	}}
}

func TestUpdate_FilterKeysHeldWhileAQueryIsInFlightStartNoSecondQuery(t *testing.T) {
	t.Parallel()
	var queried []string
	m := New(router.GlobalContext{
		Width: 100, Height: 40,
		Games:       []game.Module{{Name: "Poker", Slug: "poker"}, {Name: "Uno", Slug: "uno"}},
		Leaderboard: queriedSlugs(&queried),
	})
	first := m.Init()
	require.NotNil(t, first)

	for range 100 {
		var cmd tea.Cmd
		m, cmd = m.Update(tuitest.Key("g"))
		assert.Nil(t, cmd, "a query is already in flight")
	}
	require.Equal(t, "poker", m.(*model).gameFilter(), "the filter still follows the key")

	m, reload := m.Update(first())
	require.NotNil(t, reload, "the answer for a filter cycled past is followed by the current one")
	m, _ = m.Update(reload())

	assert.Equal(t, []string{"", "poker"}, queried)
	assert.False(t, m.(*model).loading)
	assert.Len(t, m.(*model).rankings, maxRowsPerPage)
}

func TestGoPage_PageKeysHeldWhileAFetchIsInFlightStartNoSecondFetch(t *testing.T) {
	t.Parallel()
	var queried []string
	m := board(t, boardRows(t))
	m.global.Leaderboard = queriedSlugs(&queried)

	_, fetch := m.Update(tuitest.Key("down"))
	require.NotNil(t, fetch)
	for range 100 {
		_, cmd := m.Update(tuitest.Key("down"))
		assert.Nil(t, cmd, "a fetch is already in flight")
	}
	m.Update(fetch())

	assert.Len(t, queried, 1)
	assert.Equal(t, 1, m.page)
}

func failedBoard(t *testing.T, repo fakeUsers) *model {
	t.Helper()
	m := board(t, 0)
	m.global.Leaderboard = repo
	m.Update(loadedMsg{err: errors.New("connection refused"), limit: maxRowsPerPage})
	require.Error(t, m.err)
	return m
}

func TestUpdate_TheLeaderboardKeyRetriesAFailedLoadOnceAtATime(t *testing.T) {
	t.Parallel()
	var queried []string
	m := failedBoard(t, queriedSlugs(&queried))

	_, retry := m.Update(tuitest.Key("t"))
	require.NotNil(t, retry)
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "Loading leaderboard")
	for range 100 {
		_, again := m.Update(tuitest.Key("t"))
		if again != nil {
			assert.IsType(t, router.ChangeViewMsg{}, again(), "a retry is already in flight")
		}
	}
	m.Update(retry())

	assert.Equal(t, []string{""}, queried)
	require.NoError(t, m.err)
	assert.Len(t, m.rankings, maxRowsPerPage)
}

func TestView_OnlyAFailedLoadOffersTheRetry(t *testing.T) {
	t.Parallel()

	assert.Contains(t, tuitest.StripANSI(failedBoard(t, fakeUsers{}).View().Content), "t retry")
	assert.NotContains(t, tuitest.StripANSI(board(t, 5).View().Content), "retry")
}
