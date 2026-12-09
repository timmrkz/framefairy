package engine

import (
	"container/list"
	"slices"
	"strconv"
	"strings"

	"framefairy/internal/framewire"
)

// lookWindowBytes is how much of the frames the schedule sent the window
// keeps: about 40 frames at 1512 by 850, a big window's video preview,
// and more of smaller ones. One limit, the schedule's, see windowFrames.
const lookWindowBytes = 192 << 20

// windowFrames are the frames the window keeps of what the schedule sent
// it, the one used last at the front, within lookWindowBytes. The
// schedule is their one owner: it names them in every answer, see Keeps,
// and the window keeps those and no others, see app.ts. So the planner
// knows what the window holds without being told, and never counts a
// frame the window let go of, see
// docs/decisions/2026-12-08-go-names-the-frames-the-window-keeps.md.
// The window keeps a frame by its place in the grid, one size at a time,
// and so do these. A window the schedule does not know by its name holds
// nothing. The cards' frames are not among them: the window keeps those
// for as long as their cards are there.
type windowFrames struct {
	// most is lookWindowBytes, and less in a test.
	most  int
	name  string
	order list.List
	at    map[int]*list.Element
	bytes int
	// n grows with every change, so the window applies the newest of two
	// answers that crossed on the way, see Keeps.
	n uint64
}

type windowFrame struct {
	grid  framewire.Grid
	frame int
	w, h  int
}

func (f windowFrame) bytes() int { return f.w * f.h * 4 }

// of makes these the frames of the window of this name: a window not
// seen before holds nothing.
func (k *windowFrames) of(name string) {
	if k.at != nil && k.name == name {
		return
	}
	k.name = name
	k.forget()
}

// forget is the window holding nothing.
func (k *windowFrames) forget() {
	k.order.Init()
	k.at = map[int]*list.Element{}
	k.bytes = 0
	k.n++
}

// has says the window keeps this frame at this size.
func (k *windowFrames) has(grid framewire.Grid, w, h, frame int) bool {
	e, ok := k.at[frame]
	return ok && e.Value.(windowFrame) == windowFrame{grid: grid, frame: frame, w: w, h: h}
}

// sent counts a frame sent to the window of this name as kept by it,
// the one used last, and lets the ones used longest ago go until the
// rest fit. A frame for a window these are not of, a request that waited
// while the video preview opened again, is no frame of the window now.
func (k *windowFrames) sent(window string, grid framewire.Grid, w, h, frame int) {
	if k.at == nil {
		k.name = window
		k.forget()
	}
	if window != k.name {
		return
	}
	f := windowFrame{grid: grid, frame: frame, w: w, h: h}
	if e, ok := k.at[frame]; ok {
		if e.Value.(windowFrame) == f {
			k.order.MoveToFront(e)
			return
		}
		k.remove(e)
	}
	k.at[frame] = k.order.PushFront(f)
	k.bytes += f.bytes()
	for k.bytes > k.most && k.order.Len() > 1 {
		k.remove(k.order.Back())
	}
	k.n++
}

// used makes a frame the window keeps the one used last.
func (k *windowFrames) used(grid framewire.Grid, w, h, frame int) {
	if k.has(grid, w, h, frame) {
		k.order.MoveToFront(k.at[frame])
	}
}

// lost takes out a frame the window does not keep after all: it asked
// for it, or the answer that carried it was never written.
func (k *windowFrames) lost(frame int) {
	if e, ok := k.at[frame]; ok {
		k.remove(e)
		k.n++
	}
}

func (k *windowFrames) remove(e *list.Element) {
	f := e.Value.(windowFrame)
	k.order.Remove(e)
	delete(k.at, f.frame)
	k.bytes -= f.bytes()
}

// frames are the frames the window keeps, in order.
func (k *windowFrames) frames() []int {
	out := make([]int, 0, len(k.at))
	for f := range k.at {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

// Keeps is what the window keeps of the frames the schedule sent it, as
// every answer names it: N grows with every change, and the window keeps
// the frames of the newest it has had and no others. Frames are in order.
type Keeps struct {
	N      uint64
	Frames []int
}

// Text writes the frames as runs, 33-52,90, which is what the window
// reads, see pull.ts.
func (k Keeps) Text() string {
	var b strings.Builder
	for i := 0; i < len(k.Frames); {
		j := i
		for j+1 < len(k.Frames) && k.Frames[j+1] == k.Frames[j]+1 {
			j++
		}
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(k.Frames[i]))
		if j > i {
			b.WriteByte('-')
			b.WriteString(strconv.Itoa(k.Frames[j]))
		}
		i = j + 1
	}
	return b.String()
}

// Keeps is what the window keeps now, which an answer names, see
// windowFrames.
func (s *Schedule) Keeps() Keeps {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Keeps{N: s.window.n, Frames: s.window.frames()}
}

// Lost takes out frames an answer carried that was never written: the
// window does not keep them.
func (s *Schedule) Lost(seen []Seen) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range seen {
		s.window.lost(f.Frame)
	}
}
