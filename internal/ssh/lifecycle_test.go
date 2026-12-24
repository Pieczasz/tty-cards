package ssh

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2/testsession"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func release(tracker *SessionTracker, userID uuid.UUID, gen uint64) bool {
	return tracker.ReleaseWith(userID, gen, func() {})
}

type recordingCloser struct{ closed *bool }

func (c recordingCloser) Close() { *c.closed = true }

func TestSessionState_IsPerChannelNotPerConnection(t *testing.T) {
	t.Parallel()

	tracker := NewSessionTracker(0)
	user := &db.User{ID: testutil.UID(11), Username: "shared"}
	gen, err := tracker.Connect(user.ID, nil, nil)
	require.NoError(t, err)
	deps := Deps{LobbyManager: lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games)), Tracker: tracker}
	reg := &sessionRegistry{}

	accepted := &stubSession{}
	rejected := &stubSession{}

	modelClosed := false
	reg.store(accepted, &sessionState{
		player: lobby.NewPlayer(user),
		gen:    gen,
		model:  recordingCloser{closed: &modelClosed},
	})
	reg.store(rejected, &sessionState{})

	reg.closeSessionModel(rejected)
	reg.releaseSession(rejected, deps)

	assert.False(t, modelClosed, "the rejected channel closed the accepted channel's view")
	assert.Equal(t, 1, tracker.Count(), "and freed the accepted channel's session slot")
}

func TestReleaseSession_GivesUpTheSeatBeforeTheSlot(t *testing.T) {
	t.Parallel()

	manager := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))
	host := &db.User{ID: testutil.UID(1), Username: "host"}
	guest := &db.User{ID: testutil.UID(2), Username: "guest"}
	guestPlayer := lobby.NewPlayer(guest)

	table, err := manager.CreateLobby(lobby.NewPlayer(host), lobby.WithCardGame(catalog.Games[0].Slug))
	require.NoError(t, err)
	_, err = manager.JoinLobbyByCode(t.Context(), table.Code(), guestPlayer)
	require.NoError(t, err)

	tracker := NewSessionTracker(0)
	oldGen, err := tracker.Connect(guest.ID, nil, nil)
	require.NoError(t, err)
	deps := Deps{LobbyManager: manager, Tracker: tracker}
	reg := &sessionRegistry{}

	reconnected := make(chan struct{})
	displaced := make(chan struct{})
	reconnect := func() {
		defer close(reconnected)
		_, err := tracker.Connect(guest.ID, nil, nil)
		if err != nil {
			t.Errorf("displace reconnect failed: %v", err)
			return
		}
		close(displaced)
		manager.ResumePlayer(t.Context(), guestPlayer)
		if resumed := manager.FindLobbyByPlayer(guestPlayer); resumed != table {
			t.Errorf("takeover did not resume the waiting seat: got %v", resumed)
		}
	}

	srv := &ssh.Server{
		Handler: sessionLifecycle(deps, reg, unlimitedStarts())(func(s ssh.Session) {
			st, ok := reg.load(s)
			require.True(t, ok)
			st.player = lobby.NewPlayer(guest)
			st.gen = oldGen
			go reconnect()
			<-displaced
		}),
	}
	_, _ = testsession.New(t, srv, nil).Output("")

	<-reconnected
	assert.True(t, seatedAt(table, guestPlayer), "the reconnected session lost the seat it just took")
	assert.Equal(t, table, manager.FindLobbyByPlayer(guestPlayer), "and the index disagrees with the roster")
}

func TestWaitSessions_HoldsWhileAHandlerIsTearingDown(t *testing.T) {
	t.Parallel()
	reg := &sessionRegistry{}
	server := &Server{sessions: reg}
	entered, finish := make(chan struct{}), make(chan struct{})
	srv := &ssh.Server{Handler: sessionLifecycle(Deps{}, reg, unlimitedStarts())(func(ssh.Session) {
		close(entered)
		<-finish
	})}
	session := testsession.New(t, srv, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = session.Output("")
	}()
	<-entered

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, server.WaitSessions(ctx), context.DeadlineExceeded,
		"the drain moved on while a session handler was still running")

	close(finish)
	require.NoError(t, server.WaitSessions(t.Context()))
	<-done
}

func TestWaitSessions_ASessionArrivingDuringTheDrainIsRefused(t *testing.T) {
	t.Parallel()
	reg := &sessionRegistry{}
	require.NoError(t, (&Server{sessions: reg}).WaitSessions(t.Context()))

	var ran atomic.Bool
	srv := &ssh.Server{Handler: sessionLifecycle(Deps{}, reg, unlimitedStarts())(func(ssh.Session) { ran.Store(true) })}
	out, _ := testsession.New(t, srv, nil).CombinedOutput("")

	assert.False(t, ran.Load(), "a session started after the drain began")
	assert.Contains(t, string(out), "restarting")
}

func TestSessionTracker_RefusesBeyondCapacityWithDistinctError(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(2)
	_, err := tracker.Connect(testutil.UID(1), nil, nil)
	require.NoError(t, err)
	gen, err := tracker.Connect(testutil.UID(2), nil, nil)
	require.NoError(t, err)
	_, err = tracker.Connect(testutil.UID(3), nil, nil)
	require.ErrorIs(t, err, errServerFull)

	gen1, err := tracker.Connect(testutil.UID(1), nil, nil)
	require.NoError(t, err)
	gen2, err := tracker.Connect(testutil.UID(1), nil, nil)
	require.NoError(t, err)
	assert.NotEqual(t, gen1, gen2)
	assert.False(t, release(tracker, testutil.UID(1), gen1), "stale generation must not free the slot")
	assert.Equal(t, 2, tracker.Count())
	assert.True(t, release(tracker, testutil.UID(1), gen2))

	assert.True(t, release(tracker, testutil.UID(2), gen))
	_, err = tracker.Connect(testutil.UID(3), nil, nil)
	require.NoError(t, err, "capacity frees with the seat")
}

func TestSessionTracker_ReleaseWithFreesTheSlotWhenTheTeardownPanics(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(0)
	user := testutil.UID(51)
	gen, err := tracker.Connect(user, nil, nil)
	require.NoError(t, err)
	require.Equal(t, 1, tracker.Count())

	assert.Panics(t, func() {
		tracker.ReleaseWith(user, gen, func() { panic("disconnect") })
	})
	assert.Equal(t, 0, tracker.Count(), "a panicking teardown still frees the slot")
	_, err = tracker.Connect(user, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, tracker.Count())
}

func TestSessionTracker_ReleaseWithHoldsOffTheReconnect(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(0)
	user := testutil.UID(21)
	gen, err := tracker.Connect(user, nil, nil)
	require.NoError(t, err)

	inTeardown, finish := make(chan struct{}), make(chan struct{})
	released := make(chan bool, 1)
	go func() {
		released <- tracker.ReleaseWith(user, gen, func() { close(inTeardown); <-finish })
	}()
	<-inTeardown

	reconnected := make(chan struct{})
	go func() {
		_, _ = tracker.Connect(user, nil, nil)
		close(reconnected)
	}()
	select {
	case <-reconnected:
		t.Fatal("the reconnect ran while the old session was still tearing down")
	case <-time.After(50 * time.Millisecond):
	}
	close(finish)
	<-reconnected
	assert.True(t, <-released)
	assert.Equal(t, 1, tracker.Count(), "the reconnect's slot survived the teardown")

	ran := false
	assert.False(t, tracker.ReleaseWith(user, gen, func() { ran = true }), "a stale generation freed the slot")
	assert.False(t, ran, "and ran its teardown against the live session's seat")
}

func TestSessionTracker_ATeardownDoesNotHoldOffOtherAccounts(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(0)
	gen, err := tracker.Connect(testutil.UID(41), nil, nil)
	require.NoError(t, err)

	inTeardown, finish := make(chan struct{}), make(chan struct{})
	released := make(chan struct{})
	go func() {
		tracker.ReleaseWith(testutil.UID(41), gen, func() { close(inTeardown); <-finish })
		close(released)
	}()
	<-inTeardown

	connected := make(chan error, 1)
	go func() {
		_, err := tracker.Connect(testutil.UID(42), nil, nil)
		connected <- err
	}()
	select {
	case err := <-connected:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("another account's login waited for this account's teardown")
	}
	close(finish)
	<-released
	assert.Equal(t, 1, tracker.Count())
}

func TestSessionTracker_ForgetsAnAccountOnceItsSessionEnds(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(1)
	gen, err := tracker.Connect(testutil.UID(51), nil, nil)
	require.NoError(t, err)
	_, err = tracker.Connect(testutil.UID(52), nil, nil)
	require.ErrorIs(t, err, errServerFull)
	require.True(t, release(tracker, testutil.UID(51), gen))

	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	assert.Empty(t, tracker.accounts, "a released or refused account kept its entry")
}

func TestSessionTracker_CountDoesNotWaitForATeardown(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(0)
	gen, err := tracker.Connect(testutil.UID(31), nil, nil)
	require.NoError(t, err)
	_, err = tracker.Connect(testutil.UID(32), nil, nil)
	require.NoError(t, err)

	inTeardown, finish := make(chan struct{}), make(chan struct{})
	released := make(chan struct{})
	go func() {
		tracker.ReleaseWith(testutil.UID(31), gen, func() { close(inTeardown); <-finish })
		close(released)
	}()
	<-inTeardown

	counted := make(chan int, 1)
	go func() { counted <- tracker.Count() }()
	select {
	case n := <-counted:
		assert.Equal(t, 2, n, "the slot being torn down is still held until the teardown ends")
	case <-time.After(time.Second):
		t.Fatal("Count waited for the teardown holding the tracker lock")
	}
	close(finish)
	<-released
	assert.Equal(t, 1, tracker.Count())
}

type panicModel struct{ on string }

func (m panicModel) Init() tea.Cmd {
	if m.on == "init" {
		panic("init boom")
	}
	return nil
}

func (m panicModel) Update(tea.Msg) (tea.Model, tea.Cmd) {
	if m.on == "update" {
		panic("update boom")
	}
	return m, nil
}

func (m panicModel) View() tea.View {
	if m.on == "view" {
		panic("view boom")
	}
	return tea.NewView("")
}

func TestReportingModel_RecordsPanicsAndLetsThemUnwind(t *testing.T) {
	t.Parallel()

	for _, method := range []string{"init", "update", "view"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			s := &stubSession{}
			st := &sessionState{traceCtx: t.Context()}
			reg := &sessionRegistry{}
			reg.store(s, st)

			m := reportingModel{Model: panicModel{on: method}, session: s, reg: reg}
			require.Panics(t, func() {
				switch method {
				case "init":
					m.Init()
				case "update":
					m.Update(nil)
				case "view":
					m.View()
				}
			}, "the panic still unwinds, so bubbletea ends the program")

			assert.True(t, st.panicked, "the session is marked as having panicked")
		})
	}
}

func TestReportingModel_PassesThroughWhenNothingPanics(t *testing.T) {
	t.Parallel()

	s := &stubSession{}
	reg := &sessionRegistry{}
	reg.store(s, &sessionState{traceCtx: t.Context()})

	m := reportingModel{Model: panicModel{on: "none"}, session: s, reg: reg}

	assert.Nil(t, m.Init())
	got, cmd := m.Update(nil)
	assert.Nil(t, cmd)
	assert.IsType(t, reportingModel{}, got, "the wrapper survives an update")
}

type countingCloser struct {
	closed atomic.Int32
	err    error
}

func (c *countingCloser) Close() error {
	c.closed.Add(1)
	return c.err
}

type recordingSession struct {
	mu    sync.Mutex
	calls []bool
}

func (d *recordingSession) Displace(withConnection bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, withConnection)
}

func (d *recordingSession) displacements() []bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

func TestSessionTracker_ConnectDisplacesTheOldSession(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(1)
	connA, connB := &countingCloser{}, &countingCloser{}
	first, second, third := &recordingSession{}, &recordingSession{}, &recordingSession{}

	gen1, err := tracker.Connect(testutil.UID(7), connA, first)
	require.NoError(t, err)
	assert.Empty(t, first.displacements(), "nothing is displaced yet")

	gen2, err := tracker.Connect(testutil.UID(7), connB, second)
	require.NoError(t, err)
	assert.NotEqual(t, gen1, gen2)
	assert.Equal(t, []bool{true}, first.displacements(), "a login on another connection ends the old one's too")
	assert.Empty(t, second.displacements(), "the live session is left alone")

	gen3, err := tracker.Connect(testutil.UID(7), connB, third)
	require.NoError(t, err)
	assert.Equal(t, []bool{false}, second.displacements(), "the shared connection carries the replacement")
	assert.Equal(t, []bool{true}, first.displacements(), "a session is displaced once")
	assert.Zero(t, connA.closed.Load()+connB.closed.Load(), "the session closes its own connection, once its terminal is restored")
	assert.Equal(t, 1, tracker.Count(), "displacement does not grow the count")

	assert.False(t, release(tracker, testutil.UID(7), gen1), "the displaced generation frees nothing")
	assert.False(t, release(tracker, testutil.UID(7), gen2), "the displaced generation frees nothing")
	assert.True(t, release(tracker, testutil.UID(7), gen3))
}

func TestDisplacement_HangsUpOnceAndOnlyItsOwnConnection(t *testing.T) {
	t.Parallel()
	for _, withConn := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			sess, conn := &countingCloser{}, &countingCloser{}
			ended := 0
			d := &displacement{session: sess, conn: conn, endRun: func() { ended++ }}

			d.Displace(withConn)
			assert.Equal(t, 1, ended, "the program is told to end at once")
			assert.Zero(t, sess.closed.Load(), "the channel stays open for the terminal's restore")

			d.hangUp()
			d.hangUp()
			time.Sleep(displacedCloseAfter)
			synctest.Wait()

			assert.Equal(t, int32(1), sess.closed.Load(), "the session is closed exactly once")
			want := int32(0)
			if withConn {
				want = 1
			}
			assert.Equal(t, want, conn.closed.Load(), "withConnection=%v", withConn)
		})
	}
}

func TestDisplacement_AWedgedProgramIsHungUpOnAfterTheBound(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		sess, conn := &countingCloser{}, &countingCloser{}
		d := &displacement{session: sess, conn: conn, endRun: func() {}}

		d.Displace(true)
		time.Sleep(displacedCloseAfter - time.Millisecond)
		synctest.Wait()
		assert.Zero(t, sess.closed.Load())

		time.Sleep(time.Millisecond)
		synctest.Wait()
		assert.Equal(t, int32(1), sess.closed.Load())
		assert.Equal(t, int32(1), conn.closed.Load())
	})
}

func TestSessionTracker_WhileLiveRunsOnlyForTheLiveGeneration(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(0)
	userID := testutil.UID(61)
	displaced, err := tracker.Connect(userID, nil, nil)
	require.NoError(t, err)
	live, err := tracker.Connect(userID, nil, nil)
	require.NoError(t, err)

	ran := 0
	assert.False(t, tracker.whileLive(userID, displaced, func() { ran++ }))
	assert.Zero(t, ran, "a displaced session acted on the seat its replacement holds")
	assert.False(t, tracker.whileLive(testutil.UID(62), live, func() { ran++ }))
	assert.True(t, tracker.whileLive(userID, live, func() { ran++ }))
	assert.Equal(t, 1, ran)
	assert.Equal(t, 1, tracker.Count(), "running under the slot gave it up")
	assert.True(t, release(tracker, userID, live))
}

func TestSessionTracker_WhileLiveHoldsOffTheReconnect(t *testing.T) {
	t.Parallel()
	tracker := NewSessionTracker(0)
	userID := testutil.UID(63)
	gen, err := tracker.Connect(userID, nil, nil)
	require.NoError(t, err)

	resuming, resumed := make(chan struct{}), make(chan struct{})
	go tracker.whileLive(userID, gen, func() {
		close(resuming)
		<-resumed
	})
	<-resuming
	reconnected := make(chan struct{})
	go func() {
		defer close(reconnected)
		_, _ = tracker.Connect(userID, nil, nil)
	}()

	select {
	case <-reconnected:
		t.Fatal("a reconnect took the slot while the seat was being resumed")
	case <-time.After(50 * time.Millisecond):
	}
	close(resumed)
	<-reconnected
}

type panickingCloser struct{}

func (panickingCloser) Close() { panic("close") }

//nolint:paralleltest // swaps the process-wide logger
func TestSessionLifecycle_APanicAnywhereInTheTeardownIsReportedAndFreesTheSlot(t *testing.T) {
	user := &db.User{ID: testutil.UID(120), Username: "faller"}
	manager := func() *lobby.Manager { return lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games)) }

	for _, tt := range []struct {
		name   string
		lobby  *lobby.Manager
		during func(st *sessionState)
		frame  string
	}{
		{name: "in the session", lobby: manager(), during: func(*sessionState) { panic("session") }, frame: "lifecycle_test.go"},
		{name: "closing the model", lobby: manager(), during: func(st *sessionState) { st.model = panickingCloser{} }, frame: "panickingCloser.Close"},
		{name: "releasing the seat", lobby: nil, during: func(*sessionState) {}, frame: "DisconnectPlayer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			recorder := tracetest.NewSpanRecorder()
			prev := otel.GetTracerProvider()
			otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
			t.Cleanup(func() { otel.SetTracerProvider(prev) })
			tracker, reg := NewSessionTracker(0), &sessionRegistry{}
			srv := &ssh.Server{Handler: sessionLifecycle(Deps{LobbyManager: tt.lobby, Tracker: tracker}, reg, unlimitedStarts())(
				func(s ssh.Session) {
					st, _ := reg.load(s)
					st.player = lobby.NewPlayer(user)
					st.gen, _ = tracker.Connect(user.ID, nil, nil)
					tt.during(st)
				})}

			out, _ := testsession.New(t, srv, nil).CombinedOutput("")
			require.NoError(t, (&Server{sessions: reg}).WaitSessions(t.Context()))

			assert.Contains(t, string(out), "unexpected internal error", "the player was not told")
			assert.Zero(t, tracker.Count(), "the account's slot is still taken")
			assert.Equal(t, map[slog.Level]int{slog.LevelError: 1}, logs.levels("critical panic recovered during ssh session"))
			assert.Contains(t, logs.attr("critical panic recovered during ssh session", "stack"), tt.frame, "the log does not say where it panicked")
			require.Len(t, recorder.Ended(), 1)
			assert.Equal(t, codes.Error, recorder.Ended()[0].Status().Code, "the span ended before the panic was recorded")
			for _, a := range recorder.Ended()[0].Attributes() {
				assert.NotContains(t, a.Value.String(), user.Username, "the trace names the player")
			}
		})
	}
}
