package naming_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// docs/ARCHITECTURE.md is read before a change, so a path it names that
// is not there sends a session to look for code that moved. Every path in
// backticks that names a folder or a file of the repository has to exist.
// A name with no folder in it, like `api.ts`, and a placeholder, like
// `<video>.framefairy/` or `~/.framefairy/`, are not paths of the
// repository. A drawing it shows, `![...](diagrams/app.svg)`, has to be
// there too, or the reader sees a broken picture where the layers were.
//
// On the real disk: what is read is the repository's own source.
func TestTheArchitectureNamesWhatIsThere(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	doc, err := os.ReadFile(filepath.Join(root, "docs", "ARCHITECTURE.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(doc)
	named := regexp.MustCompile("`([^`<~ ]+/[^`< ]*)`").FindAllStringSubmatch(text, -1)
	if len(named) == 0 {
		t.Fatal("docs/ARCHITECTURE.md names no path, so this test reads it wrong")
	}
	for _, m := range named {
		path := m[1]
		if strings.HasPrefix(path, "/") || strings.HasPrefix(path, ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("docs/ARCHITECTURE.md names %s, which is not in the repository", path)
		}
	}
	shown := regexp.MustCompile(`!\[[^\]]*\]\(([^)]+)\)`).FindAllStringSubmatch(text, -1)
	if len(shown) == 0 {
		t.Fatal("docs/ARCHITECTURE.md shows no drawing, so this test reads it wrong")
	}
	for _, m := range shown {
		if _, err := os.Stat(filepath.Join(root, "docs", filepath.FromSlash(m[1]))); err != nil {
			t.Errorf("docs/ARCHITECTURE.md shows docs/%s, which is not in the repository", m[1])
		}
	}
}

// The drawings in docs/diagrams/ are the bird's eye view a person reads
// first, so a folder they name that has moved sends them to the wrong
// place. Every word of a drawing's text with a slash in it is a path from
// the top of the repository and has to exist, so a folder renamed at the
// top fails here too. A drawing names a folder inside a box without a
// slash, `frames`, never as `frames/`.
//
// On the real disk: what is read is the repository's own source.
func TestTheDrawingsNameWhatIsThere(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	drawings, err := filepath.Glob(filepath.Join(root, "docs", "diagrams", "*.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if len(drawings) == 0 {
		t.Fatal("docs/diagrams/ has no drawing, so this test reads the wrong folder")
	}
	texts := regexp.MustCompile(`<text[^>]*>([^<]*)</text>`)
	paths := regexp.MustCompile(`[a-z][a-z0-9_.-]*/[A-Za-z0-9_./-]*`)
	checked := 0
	for _, name := range drawings {
		svg, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range texts.FindAllStringSubmatch(string(svg), -1) {
			for _, path := range paths.FindAllString(m[1], -1) {
				checked++
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
					t.Errorf("%s names %s, which is not in the repository", filepath.Base(name), path)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no drawing names a path, so this test reads them wrong")
	}
}

// A chip of a drawing names what is in the box it stands in: a file of
// the box's folder by its name without the ending, or, in the engine's
// small packages, something the package declares. A chip that groups
// some says what they have in common first, `updates: building, trial`,
// and one that explains a file names it first, `sent.ts: states made
// whole`. The names were read by nobody once, and two that had been
// removed stood in the drawings for weeks, while files added since were
// in none.
//
// On the real disk: what is read is the repository's own source.
func TestTheChipsOfADrawingNameWhatIsThere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		drawing, box string
		// there says whether the box's folder holds what a chip names.
		there func(dir, name string) bool
		// whole says every file of the folder is named, too.
		whole bool
	}{
		{"app-go.svg", "cmd/framefairy-app/", hasFile, true},
		{"interface.svg", "frontend/src/screens/", hasFile, true},
		{"interface.svg", "frontend/src/components/", hasFile, false},
		{"interface.svg", "frontend/src/lib/", hasFile, false},
		{"engine.svg", "engine/upload/", declares, false},
		{"engine.svg", "engine/runlog/", declares, false},
		{"engine.svg", "engine/tool/", declares, false},
		{"engine.svg", "engine/fileio/", declares, false},
		{"engine.svg", "engine/num/", declares, false},
		{"engine.svg", "engine/runes/", declares, false},
		{"engine.svg", "engine/timed/", declares, false},
	} {
		dir := filepath.Join("..", "..", filepath.FromSlash(c.box))
		chips := chipsIn(t, c.drawing, c.box)
		if len(chips) == 0 {
			t.Errorf("%s has no chip in a box called %s, so this test reads it wrong", c.drawing, c.box)
		}
		named := map[string]bool{}
		for _, chip := range chips {
			if chip == "and smaller ones" {
				continue
			}
			names := []string{chip}
			if first, rest, grouped := strings.Cut(chip, ": "); grouped {
				names = []string{first}
				if !c.there(dir, first) {
					names = strings.Split(rest, ", ")
				}
			}
			for _, name := range names {
				named[name] = true
				if !c.there(dir, name) {
					t.Errorf("%s names %s in %s, which is not there", c.drawing, name, c.box)
				}
			}
		}
		if !c.whole {
			continue
		}
		for _, name := range sourcesIn(t, dir) {
			if !named[name] {
				t.Errorf("%s does not name %s, which is in %s", c.drawing, name, c.box)
			}
		}
	}
}

// The list of the engine's files in docs/ENGINE.md, The code, names every
// one of them and none that is gone. The files that are one system's own,
// like keys_darwin.go, go with the file they belong to.
//
// On the real disk: what is read is the repository's own source.
func TestTheEnginesFilesAreAllInItsDoc(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..")
	doc, err := os.ReadFile(filepath.Join(root, "docs", "ENGINE.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, code, _ := strings.Cut(string(doc), "\n## The code\n")
	_, code, _ = strings.Cut(code, "\n```\n")
	list, _, ended := strings.Cut(code, "\n```\n")
	if !ended {
		t.Fatal("docs/ENGINE.md has no list of files under The code, so this test reads it wrong")
	}
	dir := filepath.Join(root, "engine")
	named := map[string]bool{}
	for _, name := range regexp.MustCompile(`\b\w+\.go\b`).FindAllString(list, -1) {
		named[strings.TrimSuffix(name, ".go")] = true
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("docs/ENGINE.md lists %s, which is not in engine/", name)
		}
	}
	for _, name := range sourcesIn(t, dir) {
		if !named[name] {
			t.Errorf("docs/ENGINE.md does not list engine/%s.go under The code", name)
		}
	}
}

// chipsIn is the text of every chip in the box of a drawing that names
// the folder.
//
// On the real disk: what is read is the repository's own source.
func chipsIn(t *testing.T, drawing, folder string) []string {
	t.Helper()
	svg, err := os.ReadFile(filepath.Join("..", "..", "docs", "diagrams", drawing))
	if err != nil {
		t.Fatal(err)
	}
	type rect struct{ x, y, w, h float64 }
	number := func(s string) float64 {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			t.Fatalf("%s: %v", drawing, err)
		}
		return f
	}
	var boxes []rect
	for _, m := range regexp.MustCompile(`<rect class="box" x="([\d.]+)" y="([\d.]+)" width="([\d.]+)" height="([\d.]+)"`).FindAllStringSubmatch(string(svg), -1) {
		boxes = append(boxes, rect{number(m[1]), number(m[2]), number(m[3]), number(m[4])})
	}
	folders, chips := map[rect]string{}, map[rect][]string{}
	for _, m := range regexp.MustCompile(`<text class="([pc])" x="([\d.]+)" y="([\d.]+)">([^<]*)</text>`).FindAllStringSubmatch(string(svg), -1) {
		x, y := number(m[2]), number(m[3])
		for _, b := range boxes {
			if x < b.x || x > b.x+b.w || y < b.y || y > b.y+b.h {
				continue
			}
			if m[1] == "p" {
				folders[b] = m[4]
			} else {
				chips[b] = append(chips[b], m[4])
			}
		}
	}
	for b, name := range folders {
		if name == folder {
			return chips[b]
		}
	}
	return nil
}

// hasFile says whether dir holds a source file or a folder called name.
//
// On the real disk: what is read is the repository's own source.
func hasFile(dir, name string) bool {
	for _, ending := range []string{"", ".go", ".ts", ".svelte.ts", ".svelte"} {
		if _, err := os.Stat(filepath.Join(dir, name+ending)); err == nil {
			return true
		}
	}
	return false
}

// declares says whether the package in dir declares name.
//
// On the real disk: what is read is the repository's own source.
func declares(dir, name string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	declared := regexp.MustCompile(`(?m)^(func (\([^)]*\) )?|type |var |const |\t)` + regexp.QuoteMeta(name) + `\b`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		if src, err := os.ReadFile(file); err == nil && declared.Match(src) {
			return true
		}
	}
	return false
}

// sourcesIn is the name of every source file in dir, without its ending,
// but for the tests and for the files that are one system's own, which go
// with the file they belong to.
//
// On the real disk: what is read is the repository's own source.
func sourcesIn(t *testing.T, dir string) []string {
	t.Helper()
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	own := regexp.MustCompile(`_(darwin|other|unix|windows|outside)$`)
	var names []string
	for _, f := range files {
		name, ending, _ := strings.Cut(f.Name(), ".")
		if f.IsDir() || (ending != "go" && ending != "svelte") || strings.HasSuffix(name, "_test") || own.MatchString(name) {
			continue
		}
		names = append(names, name)
	}
	return names
}
