package ssh

import (
	"context"
	"io"
	"sync"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// typing decodes a session's keys itself and hands them over with Send: unlike Bubble Tea's reader, it stops with the program.
type typing struct {
	keys io.Reader
	term string
	send func(tea.Msg)
}

// Read never returns a byte: Bubble Tea starts it with the program and learns from it how the input ended.
func (t *typing) Read([]byte) (int, error) {
	events := make(chan uv.Event)
	var sending sync.WaitGroup
	sending.Go(func() {
		for event := range events {
			t.send(event)
		}
	})
	err := uv.NewTerminalReader(t.keys, t.term).StreamEvents(context.Background(), events)
	close(events)
	sending.Wait()
	if err == nil {
		err = io.EOF
	}
	return 0, err
}
