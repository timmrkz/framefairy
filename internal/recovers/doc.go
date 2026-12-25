// Package recovers holds the check that keeps a panic on a goroutine of
// the engine from ending the app. No recover of whoever started a
// goroutine reaches it, so every one the engine starts runs its work
// behind a recover of its own, safely or together in engine/safely.go for
// most, or says in a comment that starts with "No recover" why it needs
// none, right above it or in it. A recover counts when it is deferred
// before anything is called, and safely and together when all that is
// called goes through them. The check is a test, so it runs wherever the tests run, in make
// test and in CI.
package recovers
