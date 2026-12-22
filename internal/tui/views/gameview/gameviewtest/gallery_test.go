package gameviewtest_test

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"github.com/stretchr/testify/require"
)

type scene struct {
	slug  string
	seats int
	end   func(t *testing.T, tb table)
}

var scenes = map[string]scene{
	"crazy-eights-forfeits": {"crazy_eights", 4, everyoneElseLeaves},
	"poker-won":             {"poker", 6, theLastPokerHandIsCalledDown},
	"poker-forfeits":        {"poker", 4, everyoneElseLeaves},
	"uno-won":               {"uno", 4, aliceShedsHerLastUnoCard},
	"hearts-won":            {"hearts", 4, aliceShootsTheMoonPastAHundred},
	"gin-rummy-forfeit":     {"gin_rummy", 2, everyoneElseLeaves},
}

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	for name, sc := range scenes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g.Shoot(t, "finale", name, func(theme *styles.Theme, width, height int) string {
				tb := seat(t, gameEntry(t, sc.slug), sc.seats)
				tb.global.Theme, tb.global.Width, tb.global.Height = theme, width, height
				m := tb.open(t)
				m.Watch(func() { sc.end(t, tb) })
				m.Skip(t)
				return m.View().Content
			})
		})
	}
}

const stillFrames = 30

var previewDir = flag.String("finale.preview", "", "write every frame from the last move to the results of each scene under this directory")

func TestPreview_WritesTheWholeEnding(t *testing.T) {
	t.Parallel()
	if *previewDir == "" {
		t.Skip("pass -finale.preview=DIR to write the preview frames")
	}
	for name, sc := range scenes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tb := seat(t, gameEntry(t, sc.slug), sc.seats)
			m := tb.open(t)
			frames := []string{m.View().Content}
			m.Watch(func() { sc.end(t, tb) })
			for frames = append(frames, m.View().Content); m.NextFrame(); {
				frames = append(frames, m.View().Content)
			}
			frames = append(frames, slices.Repeat(frames[len(frames)-1:], stillFrames)...)
			m.Continue(t)
			writeFrames(t, filepath.Join(*previewDir, name), append(frames, m.View().Content))
		})
	}
}

func writeFrames(t *testing.T, dir string, frames []string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o750))
	for i, frame := range frames {
		require.NoError(t, os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.ansi", i)), []byte(frame), 0o600))
	}
}
