package ssh

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type chunkedReader struct {
	data []byte
	size int
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data[:min(r.size, len(r.data))])
	r.data = r.data[n:]
	return n, nil
}

func decodeThroughGuard(t *testing.T, input []byte, chunkSize int) []uv.Event {
	t.Helper()
	guard := newInputGuard(&chunkedReader{data: bytes.Clone(input), size: chunkSize}, nil)
	events := make(chan uv.Event)
	decoded := make(chan []uv.Event)
	go func() {
		var got []uv.Event
		for e := range events {
			got = append(got, e)
		}
		decoded <- got
	}()
	err := uv.NewTerminalReader(guard, "xterm-256color").StreamEvents(t.Context(), events)
	close(events)
	if err != nil {
		require.ErrorIs(t, err, errInputOverBudget)
	}
	return <-decoded
}

func TestInputGuard_DropsEightBitBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		chunks []inputChunk
		want   string
	}{
		{name: "ascii passes untouched", chunks: []inputChunk{{data: "a\x1b[A\r\x7f"}}, want: "a\x1b[A\r\x7f"},
		{name: "eight-bit bytes are cut out of a read", chunks: []inputChunk{{data: "a\x80b\xffc"}}, want: "abc"},
		{
			name:   "a read left empty waits for the next one",
			chunks: []inputChunk{{data: "\xc5\xbc"}, {data: "\xff"}, {data: "ok"}},
			want:   "ok",
		},
		{name: "input that ends on a dropped read still ends", chunks: []inputChunk{{data: "x"}, {data: "\xe2\x82\xac"}}, want: "x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := &scriptedInput{chunks: tt.chunks, clock: time.Unix(0, 0)}
			g, trips := guardOver(in)

			var got strings.Builder
			buf := make([]byte, 4096)
			for {
				n, err := g.Read(buf)
				got.Write(buf[:n])
				if err != nil {
					require.ErrorIs(t, err, io.EOF)
					break
				}
				require.Positive(t, n, "a read came back empty with no error")
			}
			assert.Equal(t, tt.want, got.String())
			assert.Zero(t, *trips)
		})
	}
}

func TestInputGuard_DroppedBytesStillSpendTheBudget(t *testing.T) {
	t.Parallel()
	in := &scriptedInput{chunks: repeatChunks(2560, inputChunk{data: strings.Repeat("\xff", 4096)}), clock: time.Unix(0, 0)}
	g, trips := guardOver(in)

	got, err := drainGuard(g)

	require.ErrorIs(t, err, errInputOverBudget)
	assert.Empty(t, got)
	assert.Equal(t, 1, *trips)
	assert.LessOrEqual(t, in.reads*4096, inputBurstBytes+4096)
}

func FuzzInputGuardDecoder(f *testing.F) {
	seeds := []string{
		"a", "\x1b[A", "\x1b[200~hello\x1b[201~", "\x1b[1;2;3;4;5;6_",
		"\x1b[0;0;55357;1;0;1_\x1b[0;0;56832;1;0;1_", "\x1b]11;rgb:0000/0000/0000\x07", "\x1bP1+r5463=1\x1b\\",
		"\x1b_Gi=31;OK\x1b\\", "\x1b[?62;4c", "\x1b[<0;10;10M", "\x1b[27;5;13~", "\x1b[97;5u", "\x1b[?2026;2$y",
		"\x1b[4;600;800t", "\x1b[8;40;120t", "\xff\xfe", "\x1bO", "\x1b[", "\x1b]", "\x1bP", "\x1b[57358;1:3u",
		"\x1b[1;1:2:3;4u", "\x1b[M !!", "\x1b[M", "\x8f\x90\x9d\x9e\x9f", "\x1b[200~\x1b[0;0;13;1;0;1_\x1b[201~",
	}
	for _, seed := range seeds {
		f.Add([]byte(seed), uint8(0))
	}
	f.Fuzz(func(t *testing.T, input []byte, chunkSize uint8) {
		decodeThroughGuard(t, input, max(len(input), 1))
		decodeThroughGuard(t, input, int(chunkSize)%7+1)
	})
}
