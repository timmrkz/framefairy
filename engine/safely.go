package engine

import (
	"fmt"
	"runtime/debug"
	"sync"
)

// safely runs work and turns a panic in it into its error, which says
// what went wrong, and tells it with the stack. Work on a goroutine of
// its own that reads what nobody checked, or decides from it, runs
// through it: no recover of whoever started the goroutine reaches it, and
// a panic there ended the whole app, with every job in it, issues #604
// and #1100. internal/recovers holds every goroutine of the engine to it.
func safely(what string, tell func(line string, stack []byte), work func() error) (err error) {
	defer func() {
		if caught := recover(); caught != nil {
			err = fmt.Errorf("%s stopped unexpectedly: %v", what, caught)
			tell(err.Error(), debug.Stack())
		}
	}()
	return work()
}

// together runs work for every number below n, each on a goroutine of
// its own, and waits for all of them. A panic in one goes on in the
// goroutine that waits, to the recover of its job, once the others are
// done, and tell hears the stack of where it was.
func together(n int, tell func(line string, stack []byte), work func(i int)) {
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		caught any
	)
	for i := range n {
		wg.Go(func() {
			defer func() {
				if c := recover(); c != nil {
					tell(fmt.Sprint(c), debug.Stack())
					mu.Lock()
					defer mu.Unlock()
					caught = c
				}
			}()
			work(i)
		})
	}
	wg.Wait()
	if caught != nil {
		panic(caught)
	}
}

// wentWrong tells the log of a panic where it was, for what the person
// running it is told in a line, see safely and together.
func (e *Engine) wentWrong(line string, stack []byte) {
	e.Log.Detail("%s, at\n%s", line, stack)
}
