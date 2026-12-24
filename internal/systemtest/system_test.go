// Package systemtest drives the catalog, lobby manager and game engine end to end through their public APIs.
package systemtest

import (
	"slices"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	pokerSlug  = "poker"
	pokerGame  = "Poker"
	maxActions = 60
)

func TestSystemRankedGameWithMidGameLeave(t *testing.T) {
	t.Parallel()
	manager, repo := newManager(t)
	leader := newPlayer(testutil.UID(1), "alice")
	guests := []*game.Player{newPlayer(testutil.UID(2), "bob"), newPlayer(testutil.UID(3), "carol"), newPlayer(testutil.UID(4), "dave")}
	all := slices.Concat([]*game.Player{leader}, guests)

	l := seatPlayers(t, manager, []*game.Player{leader},
		lobby.WithCardGame(pokerSlug), lobby.WithMaxPlayers(2), lobby.WithPrivate(true))
	require.Equal(t, leader, l.Snapshot().Leader.Player)
	openAsPublicRankedTableOfFour(t, l, leader)
	require.Error(t, l.SetMaxPlayers(guests[0], 9), "only the leader may change settings")

	joinGuests(t, manager, l, guests)
	require.Equal(t, 4, l.Snapshot().Players())
	assert.Contains(t, browseCodes(manager, leader), l.Code(), "a public waiting lobby is listed")

	engine := startGame(t, manager, l, all)
	assert.NotNil(t, l.ActiveGame(), "a started lobby is in game")
	assert.NotContains(t, browseCodes(manager, leader), l.Code(),
		"and stops being offered to anyone browsing for a seat")

	startingChips := chipsInPlay(t, engine)
	require.Positive(t, startingChips)
	require.True(t, actOnce(engine), "the first player to act should have a legal move")
	leaver := guests[0]
	manager.LeaveLobby(leaver)
	assert.False(t, seatedAt(l, leaver), "leaving removes the player from the lobby")
	assert.Equal(t, startingChips, chipsInPlay(t, engine), "a mid-hand disconnect must not create or destroy chips")

	playOutMatch(t, engine)
	assert.Equal(t, startingChips, chipsInPlay(t, engine), "chips survive the whole match")
	assertLeaverStillPlaces(t, engine, leaver)

	match := repo.awaitOnlyMatch(t, manager, rankedMatch, pokerGame)
	assert.ElementsMatch(t, userIDs(all), match.userIDs(), "every player is ranked, including the one who left mid-hand")
}

func openAsPublicRankedTableOfFour(t *testing.T, l *lobby.Lobby, leader *game.Player) {
	t.Helper()
	require.NoError(t, l.SetMaxPlayers(leader, 4))
	require.NoError(t, l.SetPrivate(leader, false))
	require.NoError(t, l.SetRanked(leader, true))
	assert.Equal(t, 4, l.Snapshot().Limit)
	assert.False(t, l.Snapshot().Private)
	assert.True(t, l.Snapshot().Ranked)
}

func assertLeaverStillPlaces(t *testing.T, engine *game.Engine, leaver *game.Player) {
	t.Helper()
	standings := standingIDs(engine)
	assert.NotEmpty(t, standings, "a finished hand ranks its players")
	assert.Contains(t, standings, leaver.ID, "a player who left still places")
}

func browseCodes(manager *lobby.Manager, p *game.Player) []string {
	entries := manager.BrowseLobbies(p, lobby.BrowseFilter{})
	codes := make([]string, 0, len(entries))
	for _, e := range entries {
		codes = append(codes, e.Code)
	}
	return codes
}

func standingIDs(engine *game.Engine) []string {
	standings := engine.Standings()
	ids := make([]string, len(standings))
	for i, s := range standings {
		ids[i] = s.Player.ID
	}
	return ids
}
