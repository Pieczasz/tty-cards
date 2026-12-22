package tuitest

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOuterFrame(t *testing.T) {
	t.Parallel()
	whole := "\n ╭────╮ \n │    │ \n │ hi │ \n │ yo │ \n ╰────╯ \n"
	assert.Equal(t, Frame{Top: 1, Bottom: 5, Left: 1, Right: 6, FirstRow: 3, LastRow: 4, Whole: true}, OuterFrame(whole))
	for name, screen := range map[string]string{
		"no bottom border": " ╭────╮ \n │ hi │ ",
		"a ragged side":    " ╭────╮ \n │ hi  │ \n ╰────╯ ",
		"nothing drawn":    "  \n  ",
	} {
		assert.False(t, OuterFrame(screen).Whole, name)
	}
}

func TestLooseSuitRow(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 1, LooseSuitRow("♥\u00a0x\n\x1b[31m♠\x1b[m x"))
	assert.Equal(t, -1, LooseSuitRow("[ 5♥][10♠]\n♥\u00a0Hearts"))
}
