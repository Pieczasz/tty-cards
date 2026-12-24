package profile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"uuid"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errQuery = errors.New("query failed")

func loaded(t *testing.T, msg profileLoadedMsg) *model {
	t.Helper()
	global := router.GlobalContext{Theme: styles.NewTheme(true), Width: 100, Height: 40,
		Games: catalog.Modules(catalog.Games)}
	updated, _ := New(global, nil).Update(msg)
	m, ok := updated.(*model)
	require.True(t, ok)
	return m
}

func alice() *db.User {
	return &db.User{ID: testutil.UID(1),
		Username: "alice",
		Rankings: []db.Ranking{{Elo: 1600, Game: db.Game{Slug: "poker", Name: "Poker"}}},
	}
}

func TestUpdate_AFailedHistoryKeepsTheProfile(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{user: alice(), historyErr: errQuery})

	require.NotNil(t, m.userProfile, "the profile query succeeded")
	out := tuitest.StripANSI(m.renderContent(20))

	assert.Contains(t, out, "Profile for: alice")
	assert.Contains(t, out, "Poker", "the rankings came back with the profile")
	assert.Contains(t, out, "1600")
	assert.Contains(t, out, "Unable to load match history.", "and the half that failed says so")
	assert.NotContains(t, out, "Unable to load profile")
}

func TestUpdate_AFailedProfileIsStillAnErrorScreen(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{err: errQuery})

	assert.Contains(t, m.renderContent(20), "Unable to load profile")
}

func assertFarewell(t *testing.T, cmd tea.Cmd, notice string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		r := router.New(router.GlobalContext{Width: 80, Height: 24})
		_, pause := r.Update(cmd())
		require.NotNil(t, pause)
		assert.Contains(t, tuitest.StripANSI(r.View().Content), notice, "the notice is on screen before the session ends")

		start := time.Now()
		_, quit := r.Update(pause())
		assert.GreaterOrEqual(t, time.Since(start), time.Second, "too short a pause to read the notice")
		require.NotNil(t, quit)
		assert.IsType(t, tea.QuitMsg{}, quit(), "then the session ends through the normal quit path")
	})
}

func TestRenderConfirm_TheAnonymisedNameIsASentence(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{user: alice()})
	m.global.Player = lobby.NewPlayer(alice())
	m.phase = deleteConfirming

	out := tuitest.StripANSI(m.renderConfirm())

	lines := strings.Split(out, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "- your past matches stay, shown as") })
	require.GreaterOrEqual(t, at, 0, out)
	require.Less(t, at+1, len(lines), out)
	assert.Equal(t, "  "+db.AnonymisedUsername(alice().ID), strings.TrimRight(lines[at+1], " "), "the name follows its sentence")
	assert.NotContains(t, out, "kept as")
}

func TestRenderContent_SaysWhenThereAreNoMatchesRatherThanAnError(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{user: alice()})

	out := tuitest.StripANSI(m.renderContent(20))
	assert.Contains(t, out, "No matches yet.", "with every filter at All there is no filter to blame")

	m.resultIdx = 1
	assert.Contains(t, tuitest.StripANSI(m.renderContent(20)), "No matches for this filter.")
	assert.NotContains(t, out, "Unable to load match history.")
}

func gameFilterIndex(m *model, name string) int {
	return slices.IndexFunc(m.gameFilters, func(g game.Module) bool { return g.Name == name })
}

func TestFilteredHistory_MatchesARenamedGameBySlug(t *testing.T) {
	t.Parallel()
	history := []db.MatchParticipant{
		{Placement: 1, Match: db.Match{Game: db.Game{Slug: "uno", Name: "Uno (old name)"}}},
	}
	m := loaded(t, profileLoadedMsg{user: alice(), history: history})

	m.gameFilterIdx = gameFilterIndex(m, "Uno")
	require.NotEqual(t, -1, m.gameFilterIdx)
	assert.Len(t, m.filteredHistory(), 1)
}

func TestFilteredHistory_WinsAndGame(t *testing.T) {
	t.Parallel()
	history := []db.MatchParticipant{
		{Placement: 1, Match: db.Match{Game: db.Game{Slug: "uno", Name: "Uno"}, Ranked: true}},
		{Placement: 2, Match: db.Match{Game: db.Game{Slug: "uno", Name: "Uno"}, Ranked: true}},
		{Placement: 1, Match: db.Match{Game: db.Game{Slug: "poker", Name: "Poker"}, Ranked: true}},
	}
	m := loaded(t, profileLoadedMsg{user: alice(), history: history})

	m.gameFilterIdx = gameFilterIndex(m, "Uno")
	require.NotEqual(t, -1, m.gameFilterIdx)
	m.resultIdx = slices.Index(m.resultFilters, filterWins)

	filtered := m.filteredHistory()
	require.Len(t, filtered, 1)
	assert.Equal(t, 1, filtered[0].Placement)
	assert.Equal(t, "Uno", filtered[0].Match.Game.Name)
}

func TestRenderContent_FilterDoesNotResizeLayout(t *testing.T) {
	t.Parallel()
	history := []db.MatchParticipant{
		{Placement: 1, EloDelta: 12, Match: db.Match{Game: db.Game{Slug: "uno", Name: "Uno"}, Ranked: true}},
	}
	m := loaded(t, profileLoadedMsg{user: alice(), history: history})

	base := tuitest.StripANSI(m.renderContent(20))
	m.gameFilterIdx = gameFilterIndex(m, "Crazy Eights")
	require.NotEqual(t, -1, m.gameFilterIdx)
	m.resultIdx = slices.Index(m.resultFilters, filterLosses)
	filtered := tuitest.StripANSI(m.renderContent(20))

	assert.Equal(t, lg.Width(base), lg.Width(filtered),
		"cycling game/result filters must not change the profile width")
}

func TestView_FitsTheTerminal(t *testing.T) {
	t.Parallel()

	user := alice()
	user.Rankings = make([]db.Ranking, 0, 5)
	for _, g := range []string{"Poker", "Hearts", "Uno", "Gin Rummy", "Crazy Eights"} {
		user.Rankings = append(user.Rankings, db.Ranking{Elo: 1600, Game: db.Game{Name: g}})
	}
	history := make([]db.MatchParticipant, 0, 50)
	for i := range 50 {
		history = append(history, db.MatchParticipant{
			Placement: (i % 4) + 1,
			Match:     db.Match{Game: db.Game{Slug: "poker", Name: "Poker"}, Ranked: true},
		})
	}

	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			global := router.GlobalContext{
				Theme: styles.NewTheme(true), Width: size.Width, Height: size.Height,
				Player: lobby.NewPlayer(&db.User{ID: testutil.UID(99), Username: "alice"}),
			}
			updated, _ := New(global, nil).Update(profileLoadedMsg{user: user, history: history})
			m, ok := updated.(*model)
			require.True(t, ok)

			states := map[string]*model{"tables": m}
			refused := *m
			refused.notice = "Leave your lobby before deleting your account."
			states["refused"] = &refused
			confirming := *m
			confirming.phase = deleteConfirming
			states["confirming"] = &confirming
			typo := confirming
			typo.typed = "DELETEDEL"
			typo.notice = "Type DELETE exactly, then press enter."
			states["confirming with a notice"] = &typo
			running := *m
			running.phase = deleteRunning
			states["deleting"] = &running
			done := *m
			done.phase = deleteDone
			states["deleted"] = &done

			for name, state := range states {
				out := state.View().Content
				assert.LessOrEqual(t, lg.Height(out), size.Height, "%s is taller than the terminal", name)
				assert.LessOrEqual(t, lg.Width(out), size.Width, "%s is wider than the terminal", name)
			}
		})
	}
}

type fakeUsers struct {
	profile       func(ctx context.Context, userID uuid.UUID) (*db.User, error)
	history       func(ctx context.Context, userID uuid.UUID, limit int) ([]db.MatchParticipant, error)
	deleteAccount func(ctx context.Context, userID uuid.UUID) error
}

func (f fakeUsers) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	return f.deleteAccount(ctx, userID)
}

func (f fakeUsers) UserProfile(ctx context.Context, userID uuid.UUID) (*db.User, error) {
	return f.profile(ctx, userID)
}

func (f fakeUsers) UserMatchHistory(ctx context.Context, userID uuid.UUID, limit int) ([]db.MatchParticipant, error) {
	return f.history(ctx, userID, limit)
}

func TestLoadProfile(t *testing.T) {
	t.Parallel()

	t.Run("both queries land in one message", func(t *testing.T) {
		t.Parallel()
		var gotLimit int
		repo := fakeUsers{
			profile: func(_ context.Context, id uuid.UUID) (*db.User, error) {
				assert.Equal(t, testutil.UID(1), id)
				return alice(), nil
			},
			history: func(_ context.Context, id uuid.UUID, limit int) ([]db.MatchParticipant, error) {
				assert.Equal(t, testutil.UID(1), id)
				gotLimit = limit
				return []db.MatchParticipant{{Placement: 1}}, nil
			},
		}

		msg, ok := loadProfile(t.Context(), repo, testutil.UID(1))().(profileLoadedMsg)
		require.True(t, ok)

		assert.Equal(t, historyFetchLimit, gotLimit)
		require.NotNil(t, msg.user)
		assert.Len(t, msg.history, 1)
		assert.NoError(t, msg.err)
		assert.NoError(t, msg.historyErr)
	})

	t.Run("a failed profile short-circuits the history query", func(t *testing.T) {
		t.Parallel()
		repo := fakeUsers{
			profile: func(context.Context, uuid.UUID) (*db.User, error) { return nil, errQuery },
			history: func(context.Context, uuid.UUID, int) ([]db.MatchParticipant, error) {
				t.Error("history must not be queried once the profile failed")
				return nil, nil
			},
		}

		msg, ok := loadProfile(t.Context(), repo, testutil.UID(1))().(profileLoadedMsg)
		require.True(t, ok)

		require.ErrorIs(t, msg.err, errQuery)
		assert.Nil(t, msg.user)
	})

	t.Run("a failed history keeps the profile", func(t *testing.T) {
		t.Parallel()
		repo := fakeUsers{
			profile: func(context.Context, uuid.UUID) (*db.User, error) { return alice(), nil },
			history: func(context.Context, uuid.UUID, int) ([]db.MatchParticipant, error) {
				return nil, errQuery
			},
		}

		msg, ok := loadProfile(t.Context(), repo, testutil.UID(1))().(profileLoadedMsg)
		require.True(t, ok)

		require.NoError(t, msg.err)
		require.ErrorIs(t, msg.historyErr, errQuery)
		require.NotNil(t, msg.user)
	})
}

func TestInit(t *testing.T) {
	t.Parallel()

	t.Run("no user yet means no query", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, New(router.GlobalContext{}, nil).Init())
	})

	t.Run("a signed-in user loads their own profile", func(t *testing.T) {
		t.Parallel()
		var gotID uuid.UUID
		repo := fakeUsers{
			profile: func(_ context.Context, id uuid.UUID) (*db.User, error) {
				gotID = id
				return alice(), nil
			},
			history: func(context.Context, uuid.UUID, int) ([]db.MatchParticipant, error) { return nil, nil },
		}
		user := alice()

		cmd := New(router.GlobalContext{Player: lobby.NewPlayer(user)}, repo).Init()
		require.NotNil(t, cmd)
		_, ok := cmd().(profileLoadedMsg)

		require.True(t, ok)
		assert.Equal(t, user.ID, gotID, "the profile shown is always the session's own")
	})
}

func TestUpdate_CyclesFilters(t *testing.T) {
	t.Parallel()

	m := loaded(t, profileLoadedMsg{user: alice()})
	require.Equal(t, 0, m.gameFilterIdx)

	for i := 1; i <= len(m.gameFilters); i++ {
		next, cmd := m.Update(tuitest.Key("g"))
		m = next.(*model)
		assert.Nil(t, cmd, "cycling a filter is local; it must not re-query")
		assert.Equal(t, i%len(m.gameFilters), m.gameFilterIdx)
	}

	for i := 1; i <= len(m.resultFilters); i++ {
		next, _ := m.Update(tuitest.Key("r"))
		m = next.(*model)
		assert.Equal(t, i%len(m.resultFilters), m.resultIdx)
	}
}

func TestUpdate_KeysTheViewDoesNotOwn(t *testing.T) {
	t.Parallel()

	t.Run("navigation reaches the shared handler", func(t *testing.T) {
		t.Parallel()
		m := loaded(t, profileLoadedMsg{user: alice()})

		_, cmd := m.Update(tuitest.Key("t"))

		require.NotNil(t, cmd)
		msg, ok := cmd().(router.ChangeViewMsg)
		require.True(t, ok)
		assert.Equal(t, router.RouteLeaderboard, msg.ViewName)
	})

	t.Run("an unbound key does nothing", func(t *testing.T) {
		t.Parallel()
		m := loaded(t, profileLoadedMsg{user: alice()})

		next, cmd := m.Update(tuitest.Key("z"))

		assert.Nil(t, cmd)
		assert.Zero(t, next.(*model).gameFilterIdx)
	})

	t.Run("a resize updates this view's context", func(t *testing.T) {
		t.Parallel()
		m := loaded(t, profileLoadedMsg{user: alice()})

		next, cmd := m.Update(tea.WindowSizeMsg{Width: 130, Height: 60})

		assert.Nil(t, cmd)
		assert.Equal(t, 130, next.(*model).global.Width)
		assert.Equal(t, 60, next.(*model).global.Height)
	})
}

func TestRankingRows_TruncatesInsideItsBudget(t *testing.T) {
	t.Parallel()

	user := alice()
	user.Rankings = nil
	for _, g := range []string{"Poker", "Hearts", "Uno", "Gin Rummy", "Crazy Eights"} {
		user.Rankings = append(user.Rankings, db.Ranking{Elo: 1500, Game: db.Game{Name: g}})
	}
	m := loaded(t, profileLoadedMsg{user: user})

	t.Run("everything fits", func(t *testing.T) {
		t.Parallel()
		rows := m.rankingRows(5)
		assert.Len(t, rows, 6, "one header plus every ranking")
		assert.NotContains(t, strings.Join(rows, "\n"), "... and more")
	})

	t.Run("more than fits", func(t *testing.T) {
		t.Parallel()
		rows := m.rankingRows(3)
		assert.Len(t, rows, 4, "one header plus two rankings plus the truncation line")
		assert.Equal(t, "... and more", rows[len(rows)-1])
		assert.Contains(t, tuitest.StripANSI(rows[1]), "Poker")
	})

	t.Run("nothing to show says so", func(t *testing.T) {
		t.Parallel()
		empty := loaded(t, profileLoadedMsg{user: &db.User{Username: "newbie"}})
		rows := empty.rankingRows(5)
		require.Len(t, rows, 2)
		assert.Contains(t, rows[1], "No ratings yet.")
	})
}

func TestHistoryRows_TruncatesInsideItsBudget(t *testing.T) {
	t.Parallel()

	history := make([]db.MatchParticipant, 0, 10)
	for i := range 10 {
		history = append(history, db.MatchParticipant{
			Placement: i + 1, Match: db.Match{Game: db.Game{Slug: "poker", Name: "Poker"}, Ranked: true},
		})
	}
	m := loaded(t, profileLoadedMsg{user: alice(), history: history})

	rows := m.historyRows(4)

	assert.Len(t, rows, 5, "one header plus three matches plus the truncation line")
	assert.Equal(t, "... and more", rows[len(rows)-1])
	assert.Contains(t, tuitest.StripANSI(rows[1]), "1st place")
	assert.Contains(t, tuitest.StripANSI(rows[3]), "3rd place")
}

func TestFilteredHistory(t *testing.T) {
	t.Parallel()

	history := []db.MatchParticipant{
		{Placement: 1, Match: db.Match{Game: db.Game{Slug: "uno", Name: "Uno"}, Ranked: true}},
		{Placement: 2, Match: db.Match{Game: db.Game{Slug: "uno", Name: "Uno"}, Ranked: true}},
		{Placement: 4, Match: db.Match{Game: db.Game{Slug: "poker", Name: "Poker"}}},
		{Placement: db.Unplaced, Match: db.Match{Game: db.Game{Slug: "hearts", Name: "Hearts"}, Ranked: true}},
	}

	tests := []struct {
		name   string
		game   string
		result string
		want   int
	}{
		{name: "no filters keeps everything", game: filterAllGames, result: filterAllResults, want: 4},
		{name: "wins only", game: filterAllGames, result: filterWins, want: 1},
		{name: "losses only", game: filterAllGames, result: filterLosses, want: 2},
		{name: "one game", game: "Uno", result: filterAllResults, want: 2},
		{name: "both filters at once", game: "Uno", result: filterLosses, want: 1},
		{name: "an interrupted match is listed", game: "Hearts", result: filterAllResults, want: 1},
		{name: "an interrupted match is not a win", game: "Hearts", result: filterWins, want: 0},
		{name: "an interrupted match is not a loss", game: "Hearts", result: filterLosses, want: 0},
		{name: "a game never played", game: "Gin Rummy", result: filterAllResults, want: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := loaded(t, profileLoadedMsg{user: alice(), history: history})
			m.gameFilterIdx = gameFilterIndex(m, tt.game)
			require.NotEqual(t, -1, m.gameFilterIdx)
			m.resultIdx = slices.Index(m.resultFilters, tt.result)
			require.NotEqual(t, -1, m.resultIdx)

			assert.Len(t, m.filteredHistory(), tt.want)
		})
	}
}

func TestResultPlain(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		h    db.MatchParticipant
		want string
	}{
		{name: "casual", h: db.MatchParticipant{EloDelta: 12}, want: "casual game"},
		{name: "gain", h: db.MatchParticipant{EloDelta: 12, Match: db.Match{Ranked: true}}, want: "+12"},
		{name: "loss", h: db.MatchParticipant{EloDelta: -8, Match: db.Match{Ranked: true}}, want: "-8"},
		{name: "a ranked draw", h: db.MatchParticipant{Match: db.Match{Ranked: true}}, want: "+0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, eloChangePlain(tt.h))
		})
	}
}

func TestPlacementPlain(t *testing.T) {
	t.Parallel()

	for placement, want := range map[int]string{
		1: "1st place", 2: "2nd place", 3: "3rd place", 4: "4th place", 10: "10th place",
		11: "11th place", 12: "12th place", 13: "13th place", 21: "21st place", 22: "22nd place",
		23: "23rd place", db.Unplaced: "unfinished",
	} {
		assert.Equal(t, want, placementPlain(placement))
		assert.LessOrEqual(t, len(want), colPlace, "the placement cell is fixed-width")
	}
}

func typeWord(t *testing.T, m *model, word string) *model {
	t.Helper()
	for _, r := range word {
		next, cmd := m.Update(tuitest.Key(string(r)))
		assert.Nil(t, cmd, "typing into the confirmation must not issue a command")
		var ok bool
		m, ok = next.(*model)
		require.True(t, ok)
	}
	return m
}

func deletingModel(t *testing.T, err error) (*model, *int) {
	t.Helper()
	calls := 0
	repo := fakeUsers{deleteAccount: func(_ context.Context, id uuid.UUID) error {
		calls++
		assert.Equal(t, testutil.UID(1), id, "a session may only erase its own account")
		return err
	}}
	global := router.GlobalContext{
		Theme: styles.NewTheme(true), Width: 100, Height: 40,
		Player: lobby.NewPlayer(alice()),
	}
	updated, _ := New(global, repo).Update(profileLoadedMsg{user: alice()})
	m, ok := updated.(*model)
	require.True(t, ok)
	return m, &calls
}

func TestUpdate_DeleteAccountFlow(t *testing.T) {
	t.Parallel()

	t.Run("x opens the confirmation and explains what it does", func(t *testing.T) {
		t.Parallel()
		m, calls := deletingModel(t, nil)

		next, cmd := m.Update(tuitest.Key("x"))
		m, ok := next.(*model)
		require.True(t, ok)

		assert.Nil(t, cmd, "opening the confirmation asks the database nothing")
		assert.Equal(t, deleteConfirming, m.phase)
		out := tuitest.StripANSI(m.renderContent(20))
		assert.Contains(t, out, "SSH keys removed")
		assert.Contains(t, out, "ratings removed")
		assert.Contains(t, out, db.AnonymisedUsername(alice().ID), "the name past matches will show")
		assert.Contains(t, out, "cannot be undone")
		assert.Contains(t, out, deleteConfirmWord)
		assert.Zero(t, *calls)
	})

	t.Run("the confirmation swallows the view's other keys", func(t *testing.T) {
		t.Parallel()
		m, _ := deletingModel(t, nil)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), "gr")

		assert.Equal(t, "gr", m.typed)
		assert.Zero(t, m.gameFilterIdx, "a typed letter must not cycle the game filter")
		assert.Zero(t, m.resultIdx)
	})

	t.Run("the wrong word does not delete anything", func(t *testing.T) {
		t.Parallel()
		m, calls := deletingModel(t, nil)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), "delete")

		after, cmd := m.Update(tuitest.Key("enter"))
		m, ok := after.(*model)
		require.True(t, ok)

		assert.Nil(t, cmd, "a mistyped confirmation must not reach the repository")
		assert.Zero(t, *calls)
		assert.Equal(t, deleteConfirming, m.phase, "the player stays in the confirmation")
		assert.Contains(t, m.notice, deleteConfirmWord)
	})

	t.Run("backspace corrects a typo", func(t *testing.T) {
		t.Parallel()
		m, _ := deletingModel(t, nil)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), "DELETX")

		after, _ := m.Update(tuitest.Key("backspace"))
		m, ok := after.(*model)
		require.True(t, ok)
		m = typeWord(t, m, "E")

		assert.Equal(t, deleteConfirmWord, m.typed)
	})

	t.Run("the exact word deletes and ends the session", func(t *testing.T) {
		t.Parallel()
		m, calls := deletingModel(t, nil)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), deleteConfirmWord)

		after, cmd := m.Update(tuitest.Key("enter"))
		require.NotNil(t, cmd, "the confirmed word has to issue the delete")
		m, ok := after.(*model)
		require.True(t, ok)
		assert.Equal(t, deleteRunning, m.phase, "running until the query answers")

		msg, ok := cmd().(accountDeletedMsg)
		require.True(t, ok)
		require.NoError(t, msg.err)
		assert.Equal(t, 1, *calls)

		done, quit := m.Update(msg)
		m, ok = done.(*model)
		require.True(t, ok)
		assert.Equal(t, deleteDone, m.phase)
		require.NotNil(t, quit)
		assert.Contains(t, tuitest.StripANSI(m.renderContent(20)), "deleted")
		assertFarewell(t, quit, "Your account has been deleted. Goodbye.")
	})

	t.Run("a failed delete keeps the session", func(t *testing.T) {
		t.Parallel()
		m, _ := deletingModel(t, errQuery)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), deleteConfirmWord)
		after, cmd := m.Update(tuitest.Key("enter"))
		require.NotNil(t, cmd)

		done, quit := after.(*model).Update(cmd())
		m, ok := done.(*model)
		require.True(t, ok)

		assert.Nil(t, quit, "a failed erasure must not end the session")
		assert.Equal(t, deleteConfirming, m.phase)
		assert.Contains(t, m.notice, "Could not delete")
		assert.Empty(t, m.typed, "the word is retyped rather than resubmitted by accident")
	})

	t.Run("the running delete swallows every key until it answers", func(t *testing.T) {
		t.Parallel()
		m, calls := deletingModel(t, nil)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), deleteConfirmWord)
		after, cmd := m.Update(tuitest.Key("enter"))
		require.NotNil(t, cmd)
		m = after.(*model)

		for _, k := range []tea.KeyPressMsg{tuitest.Key("esc"), tuitest.Key("q"), tuitest.Key("t"), tuitest.Key("enter")} {
			after, swallowed := m.Update(k)
			m = after.(*model)
			assert.Nil(t, swallowed, "%q must not act while the delete runs", k.String())
		}
		assert.Equal(t, deleteRunning, m.phase)
		assert.Zero(t, *calls, "nothing issued a second delete")

		done, quit := m.Update(cmd())
		assert.Equal(t, deleteDone, done.(*model).phase)
		require.NotNil(t, quit)
	})

	t.Run("esc cancels", func(t *testing.T) {
		t.Parallel()
		m, calls := deletingModel(t, nil)
		next, _ := m.Update(tuitest.Key("x"))
		m = typeWord(t, next.(*model), deleteConfirmWord)

		after, cmd := m.Update(tuitest.Key("esc"))
		m, ok := after.(*model)
		require.True(t, ok)

		assert.Nil(t, cmd, "esc out of the confirmation is not navigation")
		assert.Equal(t, deleteIdle, m.phase)
		assert.Empty(t, m.typed, "a cancelled confirmation does not remember the word")
		assert.Zero(t, *calls)
		assert.Contains(t, tuitest.StripANSI(m.renderContent(20)), "Profile for: alice")
	})
}

func TestDeleteAccount_OutlivesTheSession(t *testing.T) {
	t.Parallel()

	var seen error
	repo := fakeUsers{deleteAccount: func(ctx context.Context, _ uuid.UUID) error {
		seen = ctx.Err()
		_, hasDeadline := ctx.Deadline()
		assert.True(t, hasDeadline, "the erasure is still bounded by the request timeout")
		return seen
	}}
	session, endSession := context.WithCancel(t.Context())
	cmd := deleteAccount(session, repo, testutil.UID(1))
	endSession()

	msg, ok := cmd().(accountDeletedMsg)
	require.True(t, ok)
	require.NoError(t, msg.err)
	assert.NoError(t, seen)
}

func TestUpdate_DeleteRefusedWhileSeated(t *testing.T) {
	t.Parallel()

	m, calls := deletingModel(t, nil)
	manager := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))
	_, err := manager.CreateLobby(m.global.Player, lobby.WithCardGame(catalog.Games[0].Slug))
	require.NoError(t, err)
	m.global.LobbyManager = manager

	next, cmd := m.Update(tuitest.Key("x"))
	m, ok := next.(*model)
	require.True(t, ok)

	assert.Nil(t, cmd)
	assert.Equal(t, deleteIdle, m.phase, "the confirmation must not even open")
	assert.Zero(t, *calls)
	out := tuitest.StripANSI(m.renderContent(20))
	assert.Contains(t, out, "Leave your lobby")
	assert.Contains(t, out, "Profile for: alice", "the refusal is a line, not a screen")

	after, _ := m.Update(tuitest.Key("g"))
	assert.Empty(t, after.(*model).notice)
}

func TestView_AdvertisesTheDeleteKey(t *testing.T) {
	t.Parallel()
	m, _ := deletingModel(t, nil)

	assert.Contains(t, tuitest.StripANSI(m.View().Content), "x delete account")
}

func TestView_TheConfirmationFooterOffersOnlyItsOwnKeys(t *testing.T) {
	t.Parallel()
	m, _ := deletingModel(t, nil)
	m.phase = deleteConfirming

	out := tuitest.StripANSI(m.View().Content)

	for _, swallowed := range []string{"g game", "r result", "x delete account", "esc back"} {
		assert.NotContains(t, out, swallowed, "the prompt takes this key as text")
	}
	assert.Contains(t, out, "enter delete · esc cancel")

	for _, phase := range []deletePhase{deleteRunning, deleteDone} {
		m.phase = phase
		out = tuitest.StripANSI(m.View().Content)
		assert.NotContains(t, out, "g game", "no key but quit does anything once the erasure runs")
		assert.NotContains(t, out, "esc", "it cannot be backed out of")
		assert.Contains(t, out, "ctrl+c quit")
	}
}

func TestRenderConfirm_KeepsThePromptAtTheMinimumSize(t *testing.T) {
	t.Parallel()

	global := router.GlobalContext{
		Theme: styles.NewTheme(true), Width: styles.MinWidth, Height: styles.MinHeight,
		Player: lobby.NewPlayer(&db.User{ID: testutil.UID(99)}),
	}
	m, ok := New(global, nil).(*model)
	require.True(t, ok)
	m.phase = deleteConfirming

	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, deleteConfirmWord, "the word to type must be on screen")
	assert.Contains(t, out, "esc cancel", "so must the way out")
	assert.Contains(t, out, "> ", "and the line being typed into")
	assert.Contains(t, out, db.AnonymisedUsername(testutil.UID(99)), "and the name that replaces theirs")
}

func TestRenderContent_StacksBothTablesOnANarrowTallTerminal(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{user: alice()})
	m.global.Width, m.global.Height = styles.MinWidth, 50

	out := tuitest.StripANSI(m.View().Content)

	rankings, history := strings.Index(out, "1600"), strings.Index(out, "Place")
	require.NotEqual(t, -1, rankings, "the rankings are still on screen")
	require.NotEqual(t, -1, history, "and so is the match history")
	assert.Less(t, rankings, history, "the rankings sit above the history")
	assert.LessOrEqual(t, lg.Width(out), m.global.Width)
}

func TestView_SaysItIsLoadingUntilTheProfileArrives(t *testing.T) {
	t.Parallel()
	m := New(router.GlobalContext{Theme: styles.NewTheme(true), Width: 100, Height: 40}, nil)

	assert.Contains(t, m.View().Content, "Loading profile...")
}

func TestUpdate_DeleteNeedsASignedInUser(t *testing.T) {
	t.Parallel()
	m := loaded(t, profileLoadedMsg{user: alice()})
	m.global.Player = nil

	_, cmd := m.Update(tuitest.Key("x"))

	assert.Nil(t, cmd)
	assert.Equal(t, deleteIdle, m.phase)
}
