package fileio

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packed is a tar.bz2 of entries. bzip2 has no writer in the standard
// library, so the system's is used and the test skips without it.
func packed(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	if _, err := exec.LookPath("bzip2"); err != nil {
		t.Skip("bzip2 is not installed")
	}
	var plain bytes.Buffer
	w := tar.NewWriter(&plain)
	for name, body := range entries {
		head := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if body == "" && strings.HasSuffix(name, "/") {
			head = &tar.Header{Name: name, Mode: 0o755, Typeflag: tar.TypeDir}
		}
		if err := w.WriteHeader(head); err != nil {
			t.Fatal(err)
		}
		if head.Typeflag == tar.TypeReg {
			if _, err := w.Write([]byte(body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bzip2", "-c")
	cmd.Stdin = &plain
	body, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// A tar can name anything it likes, including a way out of the folder it is
// being written into. Nothing from a network gets to choose where it lands.
//
// On the real disk: what is tested is that nothing is written outside a folder on the disk.
func TestAnArchiveCannotWriteOutsideWhereItIsPut(t *testing.T) {
	if _, err := exec.LookPath("bzip2"); err != nil {
		t.Skip("bzip2 is not installed")
	}
	root := t.TempDir()
	into := filepath.Join(root, "into")
	guard := filepath.Join(root, "guard.txt")
	if err := os.WriteFile(guard, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		"../guard.txt",
		"../../guard.txt",
		"a/../../guard.txt",
		"/tmp/framefairy-should-never-exist",
	} {
		t.Run(name, func(t *testing.T) {
			archive := filepath.Join(t.TempDir(), "a.tar.bz2")
			if err := os.WriteFile(archive,
				packed(t, map[string]string{name: "got out"}), 0o644); err != nil {
				t.Fatal(err)
			}
			err := UnpackTarBz2(context.Background(), archive, into)
			body, _ := os.ReadFile(guard)
			if string(body) != "untouched" {
				t.Fatalf("%s wrote over a file outside the folder", name)
			}
			if _, statErr := os.Stat("/tmp/framefairy-should-never-exist"); statErr == nil {
				os.Remove("/tmp/framefairy-should-never-exist")
				t.Fatalf("%s wrote an absolute path", name)
			}
			// Refusing is the wanted answer, and silently landing inside
			// the folder would be acceptable too. Writing outside is not,
			// and that is what the two checks above are for.
			_ = err
		})
	}
}

// A link is a way to point at something outside the folder without naming
// it in the header. What the build unpacks has none, so none is written.
//
// On the real disk: what is tested is that no link is written on the disk.
func TestLinksInAnArchiveAreNotWritten(t *testing.T) {
	if _, err := exec.LookPath("bzip2"); err != nil {
		t.Skip("bzip2 is not installed")
	}
	var plain bytes.Buffer
	w := tar.NewWriter(&plain)
	for _, h := range []*tar.Header{
		{Name: "tokens.txt", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg},
		{Name: "escape", Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		{Name: "escape2", Mode: 0o777, Typeflag: tar.TypeLink, Linkname: "tokens.txt"},
	} {
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			w.Write([]byte("ok"))
		}
	}
	w.Close()
	cmd := exec.Command("bzip2", "-c")
	cmd.Stdin = &plain
	body, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.tar.bz2")
	if err := os.WriteFile(archive, body, 0o644); err != nil {
		t.Fatal(err)
	}
	into := filepath.Join(dir, "into")
	if err := UnpackTarBz2(context.Background(), archive, into); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(into, "escape")); err == nil {
		t.Error("a symlink was written")
	}
	if _, err := os.Lstat(filepath.Join(into, "escape2")); err == nil {
		t.Error("a hard link was written")
	}
	if _, err := os.Stat(filepath.Join(into, "tokens.txt")); err != nil {
		t.Error("the ordinary file was thrown away with them")
	}
}
