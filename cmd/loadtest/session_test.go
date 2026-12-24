package main

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestRefusalsAreNamed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "auth refused", err: dialError(errors.New("ssh: handshake failed: ssh: unable to authenticate")), want: "RATE_LIMIT_CONNECTIONS"},
		{name: "dial timeout", err: dialError(&net.OpError{Op: "dial", Err: timeoutError{}}), want: "MAX_CONNECTIONS"},
		{name: "other dial error", err: dialError(errors.New("connection refused")), want: "dial/auth: connection refused"},
		{name: "registration budget", err: endedError("too many new accounts from your network; please try again later\n"), want: "REGISTRATION_LIMIT"},
		{name: "name taken", err: endedError("that name is taken; put another one in front of the @\n"), want: "-prefix"},
		{name: "server full", err: endedError("The server is full right now. Please try again in a few minutes.\n"), want: "MAX_CONNECTIONS"},
		{name: "silent hang-up", err: endedError(""), want: "no message"},
		{name: "anything else is quoted", err: endedError("\nboom\nmore"), want: "server: boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, tt.err.Error(), tt.want)
		})
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestDial_GivesUpOnAServerThatNeverSpeaks(t *testing.T) {
	t.Parallel()
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = silent.Close() })

	_, err = dial(silent.Addr().String(), &ssh.ClientConfig{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 100 * time.Millisecond})

	assert.ErrorIs(t, dialError(err), errDialTimeout)
}
