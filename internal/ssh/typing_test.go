package ssh

import (
	"context"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type endsAtTheFirstKey struct{ end context.CancelFunc }

func (endsAtTheFirstKey) Init() tea.Cmd  { return nil }
func (endsAtTheFirstKey) View() tea.View { return tea.NewView("") }
func (m endsAtTheFirstKey) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, typed := msg.(tea.KeyPressMsg); typed {
		m.end()
	}
	return m, nil
}

func TestTyping_KeysLeftWhenTheProgramEndsHoldNothingUp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		running, end := context.WithCancel(t.Context())
		keys := io.MultiReader(strings.NewReader(strings.Repeat("j", 200)), iotest.ErrReader(io.EOF))
		input := &typing{keys: keys, term: "xterm-256color"}
		program := tea.NewProgram(endsAtTheFirstKey{end}, tea.WithContext(running), tea.WithInput(input),
			tea.WithOutput(io.Discard), tea.WithWindowSize(80, 24), tea.WithoutSignalHandler())
		input.send = program.Send

		_, err := program.Run()

		require.ErrorIs(t, err, tea.ErrProgramKilled)
		synctest.Wait()
	})
}

func TestTyping_HandsOverEveryKeyInOrderAndThenHowTheInputEnded(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]error{"hung up": io.EOF, "over budget": errInputOverBudget} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var typed strings.Builder
			input := &typing{
				keys: io.MultiReader(strings.NewReader("join me"), iotest.ErrReader(end)), term: "xterm-256color",
				send: func(msg tea.Msg) { typed.WriteString(msg.(interface{ String() string }).String()) },
			}

			_, err := input.Read(nil)

			require.ErrorIs(t, err, end)
			assert.Equal(t, "joinspaceme", typed.String())
		})
	}
}
