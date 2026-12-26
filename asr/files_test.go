package asr

import (
	"slices"
	"testing"

	"framefairy/engine"
)

// What the app downloads is what the recogniser opens. One file short, and
// a model that was just downloaded would not load.
func TestTheDownloadBringsEveryFileOfTheModel(t *testing.T) {
	t.Parallel()
	for _, m := range engine.SpeechModels() {
		for _, name := range Files {
			if !slices.ContainsFunc(m.Files, func(f engine.SpeechFile) bool { return f.Name == name }) {
				t.Errorf("%s is downloaded without its %s", m.Name, name)
			}
		}
	}
}
