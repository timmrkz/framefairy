package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

// toolStore is what keeping the tool asks of GitHub.
type toolStore interface {
	// assets are the files of the release.
	assets() ([]asset, error)
	// upload puts a file into the release, in place of one of the same
	// name, and makes the release first if there is none.
	upload(name string, data []byte) error
	// remove takes a file away from the release.
	remove(a asset) error
}

// keepTool puts main's new builds of the tool into the release
// release-tool, by name, and takes every other file away, like the
// builds named by a key from before. What makes a job trust a build is
// main's signature and its fingerprint, see self.go, never which file the
// release holds. See docs/decisions/2026-11-25-the-release-tool-keys-itself.md.
func keepTool(gh toolStore, builds map[string][]byte, out io.Writer) error {
	names := slices.Sorted(maps.Keys(builds))
	for _, name := range names {
		if err := gh.upload(name, builds[name]); err != nil {
			return err
		}
		fmt.Fprintf(out, "Kept %s in the release release-tool.\n", name)
	}
	all, err := gh.assets()
	if err != nil {
		return err
	}
	var errs []error
	for _, a := range all {
		if !slices.Contains(names, a.name) {
			errs = append(errs, gh.remove(a))
		}
	}
	return errors.Join(errs...)
}

// toolPrefix starts the name of every build of the tool in the release
// release-tool. The rest is the runner it is for, the way runner.os and
// runner.arch name it, framefairy-release-Linux-X64, which is the name
// .github/actions/release-tool downloads on that runner.
const toolPrefix = "framefairy-release-"

// keepCommand keeps the builds, for release-tool.yml on main. Each -as
// is name=file, so the workflow says which build is kept under which
// name, and a runner with none of its own builds the tool itself.
func keepCommand(args []string, gh toolStore, out io.Writer) error {
	fs := flag.NewFlagSet("keep", flag.ContinueOnError)
	files := map[string]string{}
	fs.Func("as", "name=file, a build and the name it is kept under, like framefairy-release-Linux-X64=built/framefairy-release", func(v string) error {
		name, file, ok := strings.Cut(v, "=")
		if !ok || !strings.HasPrefix(name, toolPrefix) || len(name) == len(toolPrefix) || file == "" {
			return fmt.Errorf("-as %q is no %s<system>-<processor>=file", v, toolPrefix)
		}
		files[name] = file
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("keep needs a build, -as name=file")
	}
	builds := map[string][]byte{}
	for name, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		builds[name] = data
	}
	return keepTool(gh, builds, out)
}
