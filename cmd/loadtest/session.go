package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

type session struct {
	*ssh.Session
	conn    *ssh.Client
	connect time.Duration
}

func (s *session) close() {
	_ = s.Close()
	_ = s.conn.Close()
}

var (
	errAuthRefused = errors.New("dial/auth: refused at auth; the server accepts any key, so this is its per-network " +
		"limit (raise RATE_LIMIT_CONNECTIONS or lengthen -ramp)")
	errDialTimeout = errors.New("dial/auth: timed out; the listener stops accepting past 2*MAX_CONNECTIONS " +
		"sockets, or the server is overloaded")
	errRegistration = errors.New("session refused: registration budget spent (raise REGISTRATION_LIMIT, REGISTRATION_LIMIT_WIDE " +
		"and REGISTRATION_GLOBAL_LIMIT past -sessions on the server under test)")
	errNameTaken  = errors.New("session refused: username taken (use a new -prefix per run on the same database)")
	errServerFull = errors.New("session refused: server full (MAX_CONNECTIONS sessions already open)")
)

func dialError(err error) error {
	if strings.Contains(err.Error(), "unable to authenticate") {
		return errAuthRefused
	}
	if netErr, ok := errors.AsType[net.Error](err); ok && netErr.Timeout() {
		return errDialTimeout
	}
	return fmt.Errorf("dial/auth: %w", err)
}

func endedError(stderr string) error {
	switch {
	case strings.Contains(stderr, "too many new accounts"):
		return errRegistration
	case strings.Contains(stderr, "that name is taken"):
		return errNameTaken
	case strings.Contains(stderr, "server is full"):
		return errServerFull
	case strings.TrimSpace(stderr) == "":
		return errors.New("session ended by the server before the hold ended, no message")
	}
	line, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	return errors.New("session ended by the server: " + line)
}

func throwawayIdentity(user string) (*ssh.ClientConfig, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("keygen: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, fmt.Errorf("signer: %w", err)
	}

	return &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // G106: a load tool against a server we just started
		Timeout:         30 * time.Second,
	}, nil
}

// ClientConfig.Timeout bounds only the TCP connect, not the handshake.
func dial(addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	dialer := net.Dialer{Timeout: cfg.Timeout}
	conn, err := dialer.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func (r *runner) openSession(i int, size termSize) (*session, error) {
	cfg, err := throwawayIdentity(fmt.Sprintf("%s_%04d", r.cfg.prefix, i))
	if err != nil {
		return nil, err
	}

	dialStart := time.Now()
	conn, err := dial(r.cfg.addr, cfg)
	if err != nil {
		return nil, dialError(err)
	}
	connect := time.Since(dialStart)

	sess, err := conn.NewSession()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("new session: %w", err)
	}
	s := &session{Session: sess, conn: conn, connect: connect}

	if err := sess.RequestPty("xterm-256color", size.rows, size.cols, ssh.TerminalModes{
		ssh.ECHO: 0, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		s.close()
		return nil, fmt.Errorf("request pty: %w", err)
	}
	return s, nil
}

func startShell(sess *session) (io.Reader, io.WriteCloser, *syncBuffer, error) {
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stderr := &syncBuffer{}
	sess.Stderr = stderr
	if err := sess.Shell(); err != nil {
		return nil, nil, nil, fmt.Errorf("shell: %w", err)
	}
	return stdout, stdin, stderr, nil
}

const (
	exitWait        = 2 * time.Second
	stderrKeptBytes = 4096
)

func waitExit(sess *session) {
	done := make(chan struct{})
	go func() {
		_ = sess.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(exitWait):
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() < stderrKeptBytes {
		b.buf.Write(p)
	}
	return len(p), nil
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
