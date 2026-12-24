package ssh

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/observability"

	"charm.land/ssh"
	"charm.land/wish/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func (reg *sessionRegistry) reportPanic(s ssh.Session) {
	r := recover()
	if r == nil {
		return
	}
	reg.recordSessionPanic(s, r)
	notifySessionPanic(s)
	panic(r)
}

const panicNotice = "\r\nAn unexpected internal error occurred. The administrators have been notified.\r\n"

func notifySessionPanic(s ssh.Session) {
	if w := s.Stderr(); w != nil {
		_, _ = io.WriteString(w, panicNotice)
	}
}

const (
	restartNotice     = "The server is restarting. Please reconnect in a moment."
	sessionRateNotice = "Too many sessions from your network. Please try again in a minute."
)

func sessionLifecycle(deps Deps, reg *sessionRegistry, starts sessionStarts) wish.Middleware {
	return func(sh ssh.Handler) ssh.Handler {
		return func(s ssh.Session) {
			// First, before anything can refuse the session: an unread resize wedges the connection.
			s = takeWindowChanges(s)
			release, ok := reg.live.Enter()
			if !ok {
				observability.SSHSession(s.Context(), "rejected_draining")
				wish.Fatalln(s, restartNotice)
				return
			}
			defer release()
			if !starts.allow(s) {
				wish.Fatalln(s, sessionRateNotice)
				return
			}
			st := reg.startSession(s)
			// These run bottom to top: recoverSession has to follow every step that can panic, and finishSession reports what it caught.
			defer reg.finishSession(s, st)
			defer reg.recoverSession(s)
			defer reg.releaseSession(s, deps)
			defer reg.closeSessionModel(s)
			defer reg.leaveSizes(s)

			sh(s)
		}
	}
}

type resizingSession struct {
	ssh.Session
	pty   ssh.Pty
	ok    bool
	winch <-chan ssh.Window
}

// As it was at the start: the library writes a new size into its own copy unlocked, and every later one arrives on winch.
func (s *resizingSession) Pty() (ssh.Pty, <-chan ssh.Window, bool) { return s.pty, s.winch, s.ok }

func takeWindowChanges(s ssh.Session) ssh.Session {
	pty, in, ok := s.Pty()
	if in == nil {
		return s
	}
	// Never closed: steerProgram selects on it, and a closed channel would feed it zero sizes forever.
	latest := make(chan ssh.Window, 1)
	go keepLatest(in, latest)
	return &resizingSession{Session: s, pty: pty, ok: ok, winch: latest}
}

func keepLatest(in <-chan ssh.Window, latest chan ssh.Window) {
	for w := range in {
		select {
		case <-latest:
		default:
		}
		latest <- w
	}
}

func (reg *sessionRegistry) startSession(s ssh.Session) *sessionState {
	pty, _, _ := s.Pty()
	tracer := otel.Tracer("tty-cards/ssh")
	//nolint:spancheck // the span outlives this function: finishSession ends it, and release runs after that
	ctx, _ := tracer.Start(s.Context(), "ssh.session",
		trace.WithAttributes(
			// Neither address nor username: the log line with this trace's id carries the network, and the two stores must not name who used it.
			attribute.String("client_version", printableVersion(s.Context())),
			attribute.Int("terminal.width", pty.Window.Width),
			attribute.Int("terminal.height", pty.Window.Height),
		))

	st := &sessionState{
		traceCtx: ctx, started: time.Now(),
		messages: newTokenBucket(terminalMessagesPerSecond, terminalMessageBurst),
	}
	reg.store(s, st)

	slog.InfoContext(ctx, "ssh session connected",
		"client_net", clientNet(s.RemoteAddr()),
		"client_version", printableVersion(s.Context()),
	)
	return st
}

func (reg *sessionRegistry) finishSession(s ssh.Session, st *sessionState) {
	defer reg.delete(s)
	if st.endRun != nil {
		defer st.endRun()
	}

	outcome, elapsed := st.endedAs(), time.Since(st.started)

	observability.SSHSessionEnded(st.traceCtx, elapsed, outcome)
	slog.InfoContext(st.traceCtx, "ssh session disconnected",
		"client_net", clientNet(s.RemoteAddr()),
		"client_version", printableVersion(s.Context()),
		"duration_seconds", elapsed.Seconds(),
		"outcome", outcome,
	)

	trace.SpanFromContext(st.traceCtx).End()
}

// The client picks these bytes: a C1 control or a bidi override would act on the terminal an operator reads the log in.
func printableVersion(ctx ssh.Context) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return '?'
		}
		return r
	}, ctx.ClientVersion())
}

func (st *sessionState) endedAs() string {
	switch {
	case st.panicked:
		return "panic"
	case st.input != nil && st.input.tripped.Load():
		return "input_limit"
	case st.outcome == "":
		return "normal"
	}
	return st.outcome
}

func (reg *sessionRegistry) recoverSession(s ssh.Session) {
	r := recover()
	if r == nil {
		return
	}
	reg.recordSessionPanic(s, r)
	wish.Fatalf(s, "%s", panicNotice)
}

func (reg *sessionRegistry) recordSessionPanic(s ssh.Session, r any) {
	err := fmt.Errorf("panic during ssh session: %v", r)
	var ctx context.Context = s.Context()
	if st, ok := reg.load(s); ok {
		st.panicked = true
		ctx = st.traceCtx
	}
	span := trace.SpanFromContext(ctx)
	span.RecordError(err, trace.WithStackTrace(true))
	span.SetStatus(codes.Error, "panic during ssh session")
	observability.SSHPanicRecovered(ctx)
	slog.ErrorContext(ctx, "critical panic recovered during ssh session",
		"panic", r,
		"stack", string(debug.Stack()),
		"remote_addr", addrString(s.RemoteAddr()),
	)
}

func (reg *sessionRegistry) leaveSizes(s ssh.Session) {
	st, ok := reg.load(s)
	if !ok || st.program.Load() == nil {
		return
	}
	if st.size.budget.leave(st.size.held) || st.size.held > 0 {
		reg.retier()
	}
}

func (reg *sessionRegistry) closeSessionModel(s ssh.Session) {
	if st, ok := reg.load(s); ok && st.model != nil {
		st.model.Close()
	}
}

func (reg *sessionRegistry) releaseSession(s ssh.Session, deps Deps) {
	st, ok := reg.load(s)
	if !ok || st.player == nil {
		return
	}
	deps.Tracker.ReleaseWith(st.player.UserID, st.gen, func() {
		deps.LobbyManager.DisconnectPlayer(st.traceCtx, st.player)
	})
}
