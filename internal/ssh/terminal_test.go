package ssh

import (
	"io"
	"strings"
	"testing"

	"charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/Pieczasz/tty-cards/internal/db"
)

type terminalSession struct {
	ssh.Session
	environ []string
	term    string
}

func (s terminalSession) Environ() []string { return s.environ }

func (s terminalSession) Pty() (ssh.Pty, <-chan ssh.Window, bool) {
	return ssh.Pty{Term: s.term, Window: ssh.Window{Width: 80, Height: 24}}, nil, true
}

func TestClientTerminal_PassesOnOnlyTheColorSettings(t *testing.T) {
	t.Parallel()

	sent := []string{"LANG=en_US.UTF-8", "COLORTERM=truecolor", "PATH=/tmp", "NO_COLOR=1", "COLORTERM_X=1", "", "COLORTERM"}

	got := clientTerminal{terminalSession{environ: sent}}.Environ()

	assert.Equal(t, []string{"COLORTERM=truecolor", "NO_COLOR=1", "COLORTERM"}, got)
	assert.Equal(t, "LANG=en_US.UTF-8", sent[0], "the session keeps its own list")
}

func TestClientTerminal_KeepsOnlyAPlainTerminalName(t *testing.T) {
	t.Parallel()

	tests := map[string]string{
		"xterm-256color":        "xterm-256color",
		"screen.xterm-256color": "screen.xterm-256color",
		"rxvt-unicode+24bit":    "rxvt-unicode+24bit",
		"vt100_x":               "vt100_x",
		"":                      "",
		strings.Repeat("x", 64): strings.Repeat("x", 64),
		strings.Repeat("x", 65): fallbackTerm,
		"a/b":                   fallbackTerm,
		`a\b`:                   fallbackTerm,
		"..":                    fallbackTerm,
		"xterm\x00":             fallbackTerm,
		"xterm mono":            fallbackTerm,
		"xtérm":                 fallbackTerm,
	}
	for asked, want := range tests {
		t.Run(asked, func(t *testing.T) {
			t.Parallel()

			pty, _, ok := clientTerminal{terminalSession{term: asked}}.Pty()

			assert.True(t, ok)
			assert.Equal(t, want, pty.Term)
			assert.Equal(t, ssh.Window{Width: 80, Height: 24}, pty.Window)
		})
	}
}

func TestNewServer_AClientsOtherVariablesDoNotReachTheProgram(t *testing.T) {
	t.Parallel()

	addr, _ := startInProcessServer(t, &db.User{Username: "someone"})
	session := newSession(t, dialInProcess(t, addr, "someone"))
	screen, err := session.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, session.Setenv("SSH_TTY", "/dev/pts/1"))
	require.NoError(t, session.RequestPty("xterm", 40, 80, gossh.TerminalModes{}))
	require.NoError(t, session.Shell())

	// Bubble Tea sends this query unless its environment has SSH_TTY.
	awaitOutput(t, screen, "\x1b[?2026$p")
}

func awaitOutput(t *testing.T, screen io.Reader, want string) {
	t.Helper()
	within(t, "the program's first output", func() {
		var seen strings.Builder
		chunk := make([]byte, 4096)
		for !strings.Contains(seen.String(), want) {
			n, err := screen.Read(chunk)
			if err != nil {
				t.Errorf("the session ended without writing %q: %v", want, err)
				return
			}
			seen.Write(chunk[:n])
		}
	})
}
