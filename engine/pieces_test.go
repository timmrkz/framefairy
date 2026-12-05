package engine

import (
	"fmt"
	"testing"

	"framefairy/engine/timed"
)

// A clip on its way says the pieces it keeps before its crop is placed,
// and the app draws its frame from them. A piece too short to keep was
// said on its way and left out as the clip was written, so the frame
// jumped as it landed, issue #1088. What it says is what it writes.
func TestAPieceTooShortToKeepIsLeftOutOnItsWayToo(t *testing.T) {
	spans := []timed.Span{{Start: 10, End: 14}, {Start: 14.5, End: 14.7}, {Start: 15, End: 20}, {Start: 21, End: 21.25}}
	got := fmt.Sprint(keptPieces(spans))
	if want := fmt.Sprint([]timed.Span{{Start: 10, End: 14}, {Start: 15, End: 20}, {Start: 21, End: 21.25}}); got != want {
		t.Errorf("kept %s, want %s", got, want)
	}
}
