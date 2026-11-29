# The build steps are part of the app

Builds on
[2026-11-25-the-release-tool-knows-what-the-app-is-built-from.md](2026-11-25-the-release-tool-knows-what-the-app-is-built-from.md)
and [2026-11-14-update-decisions-in-go.md](2026-11-14-update-decisions-in-go.md).

## The problem

The user asked to take over Speaker Trail's good ideas for its build and
its updates, all in one pull request. One of them: the shell scripts
`make` ran around the compiler became Go with tests. Those are the check
of what a machine is missing, the speech library carried beside each
program, and the macOS bundle. Speaker Trail made them commands of its
release tool, and so did the first version of this change.

The review of that version found what it broke. The release tool decides
whether a commit needs a build of the app by what the app is built from.
A shell script was not Go, so a change to one always built the app. The
same step as Go in the release tool is in a package no program of the
app imports, so a change to the Info.plist or to how the library is
carried built nothing, and main published no build with it. Speaker
Trail does not have the problem, because it builds for any change that
is not the docs.

What was measured, on the branch at 99108ea:

- A temporary test said `reaches` is false for `bundle.go`, `carry.go`
  and `toolchain.go` in `cmd/framefairy-release/`, and true for the old
  `scripts/bundle-macos.sh`.
- The release tool links `runtime/cgo` through `net` and `os/user`, and
  `make` turns cgo on for everything. With no C compiler, `go run` of
  the tool stopped before it could say a C compiler was missing.
- A `go run` of the tool that Go's cache serves takes 0.08 s, measured
  once here.

## Five simulations

1. **What changes together.** A step of the build changes the app as
   much as a line of the app does. So it belongs where the app is
   counted from. The steps move into one package, `internal/appbuild/`,
   which the release tool counts as the app beside the programs it
   ships, with everything the package imports. The release tool keeps
   running them for `make`, as one command line, the way Speaker Trail
   does. Names that cross: `appbuild.Steps`, a map of command to step,
   and `buildSteps`, the package's folder in `reach.go`. Next changes: a
   new step is an entry in `Steps`. Cost: one package, one root more in
   `appFrom`.
2. **Who may know about whom.** The release tool may know the app's
   build, not the other way round. The steps know nothing of releases,
   GitHub or signing, so they import nothing from the tool. What the
   tool and a step both need moves down into the step's package: the
   bundle's name, the program it opens, the engine's version as
   `engine/doc.go` says it, and the Info.plist the signer checks. The
   Mach-O programs the tests of both build move into
   `internal/machotest/`, a test helper like `internal/standin/`. This
   converges on the first.
3. **A program of its own.** The steps could be `cmd/framefairy-build`,
   a program `make` runs, counted as the app by name the way `linked`
   names the programs that ship. That keeps the release tool to
   releases. But the bundle and the signer share the Info.plist, the
   bundle's name and the engine's version, and a program cannot import
   another program, so those would be copied or moved into a third
   package anyway. Two command lines for one Makefile, and a second
   `go run` to build. It comes back to the first with one program more.
4. **Read what make runs.** The release tool could read the Makefile
   and count every `go run ./cmd/...` it finds. The record before this
   one turned that down: it is reading shell, and `make update-key`
   runs the release tool too, so the whole tool would count as the app,
   and every change to how the workflows decide would take a Mac for a
   build. A `go generate` line for each step does not fit either: the
   steps run after the compiler, on what it made, not before it.
5. **What a test has to hold.** The answer is only safe if a step can
   never live where the app is not counted from. So a test reads the
   Makefile: every command it runs through the release tool is a step in
   `appbuild.Steps`, apart from `key`, which builds nothing, and every
   step is run. `reach_test.go` and `needs_test.go` say that a change to
   a step reaches the app and needs a build, and that a change to the
   release tool alone does not. The tool runs with cgo off, so the
   toolchain check can name a missing C compiler, and `make` checks for
   Go itself before it runs the tool. This is the first with its tests.

## What converges

One package of steps that the release tool counts as the app and runs
for `make`: the first, the second and the fifth. The third gives the
same split as a second program, for a copy or a third package. The
fourth was turned down before and still would be.

## The decision

    Makefile:        $(RELEASE) toolchain | carry-libs | bundle
                     RELEASE = CGO_ENABLED=0 go run ./cmd/framefairy-release
                                  |
    framefairy-release main.go:   appbuild.Steps[command]
                                  |
    internal/appbuild:   toolchain, carry-libs, bundle, the bundle's
                         names, the Info.plist, the engine's version
                                  |
    engine/fileio:       UnpackTarBz2, which the engine's models use too

    reach.go appFrom:    the programs in linked, and internal/appbuild,
                         with everything they import

## What follows

- A change to a step builds the app, on a pull request and on main, as
  a change to the script did.
- A change to how the release tool decides, signs or lists builds still
  builds nothing. The tool now imports `internal/appbuild/` and
  `engine/fileio/`, so a change to either builds the tool in CI too,
  until main has a signed build of it.
- `make check` and `make` on a machine with no C compiler say so, and
  with no Go they say how to get it.
- It was wrong if a commit that changed what the bundle holds or how a
  program finds its libraries ever came with no build to try.
