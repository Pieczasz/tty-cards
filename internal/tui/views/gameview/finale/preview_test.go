package finale

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var previewDir = flag.String("finale.preview", "", "write every frame of every preview scenario as .ansi files under this directory")

func TestPreview_WritesEveryFrame(t *testing.T) {
	t.Parallel()
	if *previewDir == "" {
		t.Skip("pass -finale.preview=DIR to write the preview frames")
	}
	for _, sc := range previews {
		dir := filepath.Join(*previewDir, sc.name)
		require.NoError(t, os.MkdirAll(dir, 0o750))
		for i, frame := range framesOf(sc.model()) {
			name := filepath.Join(dir, fmt.Sprintf("%03d.ansi", i))
			require.NoError(t, os.WriteFile(name, []byte(frame), 0o600))
		}
	}
}
