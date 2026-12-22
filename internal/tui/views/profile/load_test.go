package profile

import (
	"context"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"uuid"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func failingProfile(queries *int) fakeUsers {
	return fakeUsers{
		profile: func(context.Context, uuid.UUID) (*db.User, error) {
			*queries++
			return nil, errQuery
		},
	}
}

func signedIn(repo fakeUsers) tea.Model {
	return New(router.GlobalContext{Player: lobby.NewPlayer(alice()), Profiles: repo})
}

func TestInit_ASecondLoadIsNotStartedWhileOneIsInFlight(t *testing.T) {
	t.Parallel()
	var queries int
	m := signedIn(failingProfile(&queries))

	require.NotNil(t, m.Init())
	for range 100 {
		assert.Nil(t, m.Init())
	}
}

func TestUpdate_TheProfileKeyRetriesAFailedLoadOnceAtATime(t *testing.T) {
	t.Parallel()
	var queries int
	m := signedIn(failingProfile(&queries))
	m, _ = m.Update(m.Init()())
	require.Equal(t, 1, queries)

	m, retry := m.Update(tuitest.Key("p"))
	require.NotNil(t, retry)
	for range 100 {
		var again tea.Cmd
		m, again = m.Update(tuitest.Key("p"))
		assert.Nil(t, again, "a retry is already in flight")
	}
	_, ok := retry().(profileLoadedMsg)

	require.True(t, ok)
	assert.Equal(t, 2, queries)
}

func TestUpdate_TheProfileKeyOnALoadedProfileQueriesNothing(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{user: alice()})

	_, cmd := m.Update(tuitest.Key("p"))

	require.NotNil(t, cmd)
	assert.Equal(t, router.ChangeViewMsg{ViewName: router.RouteProfile}, cmd(),
		"the router drops a navigation to the screen it is showing")
}
