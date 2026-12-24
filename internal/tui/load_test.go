package tui

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"

	"uuid"
)

const repositoryLatency = 50 * time.Millisecond

type slowRepository struct {
	calls, running, peak atomic.Int64
}

func (r *slowRepository) roundTrip() {
	r.calls.Add(1)
	r.peak.Store(max(r.peak.Load(), r.running.Add(1)))
	defer r.running.Add(-1)
	time.Sleep(repositoryLatency)
}

func (r *slowRepository) UserProfile(_ context.Context, id uuid.UUID) (*db.User, error) {
	r.roundTrip()
	return &db.User{ID: id, Username: "alice"}, nil
}

func (r *slowRepository) UserMatchHistory(context.Context, uuid.UUID, int) ([]db.MatchParticipant, error) {
	r.roundTrip()
	return nil, nil
}

func (r *slowRepository) DeleteAccount(context.Context, uuid.UUID) error { return nil }

func (r *slowRepository) BestPlayers(context.Context, string, int) ([]db.Ranking, error) {
	r.roundTrip()
	return nil, nil
}

type session struct {
	root    *router.Router
	results chan tea.Msg
}

func slowSession(t *testing.T, repo *slowRepository) *session {
	t.Helper()
	root := New(Deps{
		SessionCtx:   t.Context(),
		Player:       lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "alice"}),
		Profiles:     repo,
		Leaderboard:  repo,
		LobbyManager: lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games)),
		Games:        catalog.Games,
	})
	root.Global.Width, root.Global.Height = 120, 50
	root.Goto(router.RouteHome, router.Payload{})
	t.Cleanup(root.Close)
	return &session{root: root, results: make(chan tea.Msg, 16)}
}

func (s *session) press(keys ...string) {
	for _, key := range keys {
		s.handle(tuitest.Key(key))
		s.settle()
	}
}

func (s *session) handle(msg tea.Msg) {
	_, cmd := s.root.Update(msg)
	s.run(cmd)
}

func (s *session) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, inner := range msg {
				s.run(inner)
			}
		default:
			s.results <- msg
		}
	}()
}

func (s *session) settle() {
	for {
		synctest.Wait()
		select {
		case msg := <-s.results:
			s.handle(msg)
		default:
			return
		}
	}
}

func (s *session) waitForLoads() {
	time.Sleep(time.Second)
	s.settle()
}

func TestSession_HoldingAScreensOwnShortcutLoadsItOnce(t *testing.T) {
	t.Parallel()

	for key, wantCalls := range map[string]int64{"p": 2, "t": 1} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				repo := &slowRepository{}
				s := slowSession(t, repo)

				for range 3000 {
					s.press(key)
				}
				s.waitForLoads()
				for range 3000 {
					s.press(key)
				}
				s.waitForLoads()

				assert.Equal(t, wantCalls, repo.calls.Load(), "one load of the screen, however long the key is held")
				assert.EqualValues(t, 1, repo.peak.Load())
			})
		})
	}
}

func TestSession_AlternatingShortcutsNeverLoadConcurrently(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		repo := &slowRepository{}
		s := slowSession(t, repo)

		for range 1500 {
			s.press("p", "t")
		}
		s.waitForLoads()

		assert.EqualValues(t, 1, repo.peak.Load(), "one session held more than one pool connection")
		assert.EqualValues(t, 3, repo.calls.Load(), "the first screen's two reads and the last screen's one")
	})
}
