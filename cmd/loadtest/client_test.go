package main

import (
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	charmssh "charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDrain(t *testing.T) {
	t.Parallel()

	t.Run("counts every byte and times the first", func(t *testing.T) {
		t.Parallel()
		done := make(chan drainResult, 1)
		var sink strings.Builder
		drain(iotest.OneByteReader(strings.NewReader("frame")), time.Now().Add(-time.Second), &sink, done)

		res := <-done
		assert.Equal(t, int64(5), res.bytes)
		assert.Equal(t, 5, res.reads, "every read is a burst of output the server pushed")
		assert.Equal(t, "frame", sink.String(), "the screen sees every byte")
		assert.GreaterOrEqual(t, res.firstFrame, time.Second)
		require.ErrorIs(t, res.err, io.EOF)
	})

	t.Run("no output means no first frame", func(t *testing.T) {
		t.Parallel()
		done := make(chan drainResult, 1)
		drain(strings.NewReader(""), time.Now(), io.Discard, done)

		res := <-done
		assert.Zero(t, res.firstFrame, "a session that never drew must not report a latency")
		assert.Zero(t, res.bytes)
	})

	t.Run("a transport error is reported, not swallowed", func(t *testing.T) {
		t.Parallel()
		reset := errors.New("connection reset")
		done := make(chan drainResult, 1)
		drain(iotest.ErrReader(reset), time.Now(), io.Discard, done)

		assert.ErrorIs(t, (<-done).err, reset)
	})
}

func refusingServer(t *testing.T, message string) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	srv := &charmssh.Server{
		PublicKeyHandler: func(charmssh.Context, charmssh.PublicKey) bool { return true },
		Handler: func(s charmssh.Session) {
			_, _ = io.WriteString(s.Stderr(), message)
			_ = s.Exit(1)
		},
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String()
}

func TestClient_NamesTheServersRefusal(t *testing.T) {
	t.Parallel()
	for range 20 {
		addr := refusingServer(t, "too many new accounts from your network; please try again later\n")
		r := &runner{cfg: config{addr: addr, journey: "idle", prefix: "t", menuSize: playerTermSize}, results: &results{}}

		r.client(0, role{}, make(chan struct{}))

		require.Equal(t, map[string]int{errRegistration.Error(): 1}, r.results.errs)
	}
}
