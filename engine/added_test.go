package engine

import (
	"testing"

	"github.com/spf13/afero"
)

// added makes the work folder of a video, as adding the video does. Nothing
// that works on a video makes it, see MakeDir.
func added(t testing.TB, fsys afero.Fs, source string) {
	t.Helper()
	if err := fsys.MkdirAll(WorkDir(source), 0o755); err != nil {
		t.Fatal(err)
	}
}

// addedProject is the project of a video that was added.
func addedProject(t testing.TB, e *Engine, source string, base Options) *Project {
	t.Helper()
	added(t, e.Files, source)
	return NewProject(e, source, base)
}
