// Package appbuild holds the steps of make's build of the app that are
// more than a compiler run: what a machine is missing, the speech library
// carried beside each program, and the macOS bundle. The release tool
// runs them, see Steps, and the release tool counts this package, and
// what it imports, as part of what the app is built from, so a change to
// a step builds the app the step makes. See
// docs/decisions/2026-11-29-the-build-steps-are-part-of-the-app.md.
package appbuild

import "io"

// A Step is one step of the build: the arguments make gives it, the system
// and the processor it runs on, and where it says what it did.
type Step func(args []string, goos, goarch string, out io.Writer) error

// Steps are the steps of the build by the command make runs each under.
var Steps = map[string]Step{
	"toolchain": func(args []string, goos, _ string, out io.Writer) error {
		return toolchainCommand(args, thisMachine(goos), out)
	},
	"carry-libs": func(args []string, goos, goarch string, _ io.Writer) error {
		return carryLibsCommand(args, goos, goarch)
	},
	"bundle": func(args []string, goos, _ string, out io.Writer) error {
		return bundleCommand(args, goos, out)
	},
}
