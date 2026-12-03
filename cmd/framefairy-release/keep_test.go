package main

import (
	"io"
	"slices"
	"testing"
)

// toolRelease is the release release-tool as a test needs it.
type toolRelease struct {
	files []asset
	data  map[string][]byte
}

func (r *toolRelease) assets() ([]asset, error) { return slices.Clone(r.files), nil }

func (r *toolRelease) upload(name string, data []byte) error {
	r.files = slices.DeleteFunc(r.files, func(a asset) bool { return a.name == name })
	r.files = append(r.files, asset{name: name})
	r.data[name] = data
	return nil
}

func (r *toolRelease) remove(a asset) error {
	r.files = slices.DeleteFunc(r.files, func(b asset) bool { return b.name == a.name })
	delete(r.data, a.name)
	return nil
}

// The builds kept in the release replace the ones there, and take the
// builds named by a key from before away, and the build of a runner no
// job takes any more, so the release holds the files the jobs download,
// one for each runner.
func TestKeepingABuildLeavesItAlone(t *testing.T) {
	t.Parallel()
	const linux, intel = "framefairy-release-Linux-X64", "framefairy-release-macOS-X64"
	r := &toolRelease{
		files: []asset{{name: linux}, {name: "framefairy-release-macOS-ARM64"}, {name: "framefairy-release-0123456789abcdef"}},
		data:  map[string][]byte{linux: []byte("older"), "framefairy-release-macOS-ARM64": []byte("no job takes it"), "framefairy-release-0123456789abcdef": []byte("keyed")},
	}
	if err := keepTool(r, map[string][]byte{linux: []byte("newer"), intel: []byte("for an Intel Mac")}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(r.files) != 2 || string(r.data[linux]) != "newer" || string(r.data[intel]) != "for an Intel Mac" {
		t.Errorf("the release holds %v, want only the two new builds", r.files)
	}
}

// keep takes a build only under a name the action can download, and
// refuses before it reads a file or asks GitHub anything.
func TestKeepRefusesANameNoRunnerDownloads(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		nil,
		{"-as", "framefairy-release=built/framefairy-release"},
		{"-as", "framefairy-release-="},
		{"-as", "other-Linux-X64=built/framefairy-release"},
		{"-as", "framefairy-release-Linux-X64"},
	} {
		r := &toolRelease{data: map[string][]byte{}}
		if err := keepCommand(args, r, io.Discard); err == nil {
			t.Errorf("keep %q kept something", args)
		}
		if len(r.files) != 0 {
			t.Errorf("keep %q uploaded %v", args, r.files)
		}
	}
}
