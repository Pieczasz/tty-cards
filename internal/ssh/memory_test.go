package ssh

import (
	"context"
	"fmt"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

type usersByKey struct {
	db.Authenticator
	mu    sync.Mutex
	users map[string]*db.User
}

func (r *usersByKey) LoadUserByFingerprint(_ context.Context, fp string) (*db.User, *db.PublicSSHKey, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[fp]
	if !ok {
		u = &db.User{ID: testutil.UID(len(r.users) + 1), Username: "bench"}
		r.users[fp] = u
	}
	return u, &db.PublicSSHKey{}, nil
}

func (*usersByKey) UpdateUserActivity(context.Context, uuid.UUID, uint) error { return nil }

type countingDiscard struct{ n atomic.Int64 }

func (w *countingDiscard) Write(p []byte) (int, error) { w.n.Add(int64(len(p))); return len(p), nil }

func sessionHeap(tb testing.TB, addr string, tracker *SessionTracker, n int, size termSize) float64 {
	tb.Helper()
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	clients := make([]*gossh.Client, n)
	outs := make([]*countingDiscard, n)
	for i := range clients {
		clients[i] = dialInProcess(tb, addr, "bench")
		s, err := clients[i].NewSession()
		require.NoError(tb, err)
		outs[i] = &countingDiscard{}
		s.Stdout = outs[i]
		s.Stderr = io.Discard
		require.NoError(tb, s.RequestPty("xterm-256color", size.h, size.w, gossh.TerminalModes{}))
		require.NoError(tb, s.Shell())
	}
	require.Eventually(tb, func() bool {
		if tracker.Count() != n {
			return false
		}
		for _, o := range outs {
			if o.n.Load() == 0 {
				return false
			}
		}
		return true
	}, 10*time.Second, 10*time.Millisecond, "the sessions never drew a frame")
	time.Sleep(500 * time.Millisecond)

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	for _, c := range clients {
		_ = c.Close()
	}
	require.Eventually(tb, func() bool { return tracker.Count() == 0 }, 10*time.Second, 10*time.Millisecond)
	return float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)) / float64(n) / (1 << 20)
}

//nolint:paralleltest // measures the process heap, so nothing may run beside it
func TestSession_HeapIsBoundedByTheCellBudget(t *testing.T) {
	const n = 5
	top, floor := sizeTiers[len(sizeTiers)-1], sizeTiers[0]
	extra := 2 * (top.cells() - floor.cells())
	reg := newSessionRegistry(cellBudget, extra)
	addr, tracker := startServerWithRegistry(t, &usersByKey{users: map[string]*db.User{}}, reg)

	perSession := sessionHeap(t, addr, tracker, n, termSize{2000, 600})
	bound := (float64(n*floor.cells()+extra)*260/(1<<20) + n*0.5) / n
	t.Logf("%.2f MiB/session, bound %.2f MiB", perSession, bound)
	require.Less(t, perSession, bound, "the sessions hold more than the cell budget granted them")
}

func BenchmarkSessionMemory(b *testing.B) {
	for _, size := range sizeTiers {
		b.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(b *testing.B) {
			addr, tracker := startServerWith(b, &usersByKey{users: map[string]*db.User{}})
			for b.Loop() {
				b.ReportMetric(sessionHeap(b, addr, tracker, 20, size), "MiB/session")
			}
		})
	}
}
