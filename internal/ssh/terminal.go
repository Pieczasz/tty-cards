package ssh

import (
	"slices"
	"strings"

	"charm.land/ssh"
)

const (
	fallbackTerm = "xterm"
	maxTermName  = 64
)

var colorVariables = []string{
	"CLICOLOR", "CLICOLOR_FORCE", "COLORTERM", "NO_COLOR", "TERM_PROGRAM", "WT_SESSION",
}

// The terminal libraries trust their environment, as a local program may. Here a stranger wrote it.
type clientTerminal struct{ ssh.Session }

func (t clientTerminal) Environ() []string {
	return slices.DeleteFunc(slices.Clone(t.Session.Environ()), func(variable string) bool {
		name, _, _ := strings.Cut(variable, "=")
		return !slices.Contains(colorVariables, name)
	})
}

func (t clientTerminal) Pty() (ssh.Pty, <-chan ssh.Window, bool) {
	pty, resizes, ok := t.Session.Pty()
	pty.Term = termName(pty.Term)
	return pty, resizes, ok
}

func termName(asked string) string {
	if len(asked) > maxTermName || strings.HasPrefix(asked, ".") || strings.ContainsFunc(asked, notInATermName) {
		return fallbackTerm
	}
	return asked
}

func notInATermName(r rune) bool {
	switch {
	case 'a' <= r && r <= 'z', 'A' <= r && r <= 'Z', '0' <= r && r <= '9':
		return false
	}
	return !strings.ContainsRune("+-._", r)
}
