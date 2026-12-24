package ssh

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type onDisplace func()

func (f onDisplace) Displace(bool) { f() }

func TestSessionModel_ASessionDisplacedBeforeItResumesDoesNotCancelTheHold(t *testing.T) {
	t.Parallel()
	manager := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))
	user := &db.User{ID: testutil.UID(9), Username: "twice"}
	player := lobby.NewPlayer(user)
	host := lobby.NewPlayer(&db.User{ID: testutil.UID(10), Username: "host"})
	table := startedTable(t, manager, host, player)

	tracker := NewSessionTracker(0)
	_, err := tracker.Connect(user.ID, nil, onDisplace(func() {
		newest, err := tracker.Connect(user.ID, nil, nil)
		require.NoError(t, err)
		tracker.ReleaseWith(user.ID, newest, func() { manager.DisconnectPlayer(t.Context(), player) })
	}))
	require.NoError(t, err)

	deps := newSessionDeps(t, stubUserRepo{user: user})
	deps.LobbyManager, deps.Tracker = manager, tracker
	s := &stubSession{addr: stubAddr{"10.0.0.2:1"}, pubKey: testPublicKey(t)}
	st := &sessionState{traceCtx: t.Context()}
	reg := &sessionRegistry{}
	reg.store(s, st)
	sessionModel(deps, reg, testBudget(100, 100, 100))(s)
	t.Cleanup(func() { st.model.Close() })

	manager.BeginShutdown()
	assert.False(t, seatedAt(table, player), "a session that no longer owns the slot cancelled the newer drop's hold: the seat is stranded")
	manager.LeaveLobby(host)
}
