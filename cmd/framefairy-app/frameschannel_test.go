package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"framefairy/engine"
)

// The video preview reaches Go by a second channel beside the bindings,
// the /frames routes, which the window fetches with its own types in
// frontend/src/lib/frames/. A route renamed, a parameter Go no longer
// reads or a field of an answer renamed compiles on both sides, and the
// video preview reads nothing, until a walk happens to look at it. These
// tests hold the second channel the way TestTheInterfaceReadsTheFieldsGoSends
// holds the first.

// framesAnswers are what the routes answer as JSON, each Go type with
// the type the window reads it as. The dress goes with every frame and
// in the header X-Frame-Dress of /frames/dress, see writeDress.
var framesAnswers = []struct {
	route string
	g     reflect.Type
	ts    string
}{
	{"/frames/play", reflect.TypeFor[playStarted](), "PlayStarted"},
	{"/frames/play/loop", reflect.TypeFor[playLooped](), "Looped"},
	{"/frames/play/take", reflect.TypeFor[playTaken](), "Taken"},
	{"/frames/captions/words", reflect.TypeFor[[][]engine.WordFrame](), "WordFrame[][]"},
	{"/frames/dress", reflect.TypeFor[sentDress](), "FrameDress"},
}

// On the real disk: what is read is the window's own source.
func TestTheVideoPreviewReadsTheFieldsTheFramesRoutesAnswer(t *testing.T) {
	var all strings.Builder
	all.WriteString(apiText(t))
	const dir = "../../frontend/src/lib/frames"
	names, err := filepath.Glob(filepath.Join(dir, "*.ts"))
	if err != nil || len(names) < 5 {
		t.Fatalf("found only %d files in %s: %v", len(names), dir, err)
	}
	for _, name := range names {
		if strings.HasSuffix(name, ".test.ts") {
			continue
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all.WriteString("\n" + string(body))
	}
	c := &channel{side: "lib/frames/", ts: readTS(all.String()), seen: map[string]bool{}, nullSeen: map[string]bool{}}
	for _, a := range framesAnswers {
		c.check(a.g, a.ts, a.route, true)
	}
	// Each file is a module of its own, so two may declare one name, but
	// not a name an answer is read as, which would then be held to
	// whichever was read last.
	for _, name := range c.ts.twice {
		for key := range c.seen {
			if strings.Contains(key, "|"+name+"|") {
				c.errorf("api.ts and lib/frames/ declare %s twice, so which one an answer is held to depends on the order they are read in", name)
				break
			}
		}
	}
	for _, e := range c.errs {
		t.Error(e)
	}
}

// On the real disk: what is read is the source of both sides.
func TestEveryFramesRouteTheWindowAsksForIsOneGoAnswers(t *testing.T) {
	served := framesServed(t)
	if len(served) < 15 {
		t.Fatalf("found only %d routes in serveFrames, the reading is wrong: %v", len(served), served)
	}
	asked := map[string]string{}
	for name, text := range framesTexts(t) {
		for _, m := range framesPath.FindAllStringSubmatch(text, -1) {
			asked[m[1]] = name
		}
	}
	for _, route := range slices.Sorted(maps.Keys(asked)) {
		if !served[route] {
			t.Errorf("%s asks for %s, which serveFrames does not answer", asked[route], route)
		}
	}
	for _, route := range slices.Sorted(maps.Keys(served)) {
		if _, ok := asked[route]; !ok {
			t.Errorf("serveFrames answers %s, which the window never asks for", route)
		}
	}
	for _, a := range framesAnswers {
		if !served[a.route] {
			t.Errorf("framesAnswers names %s, which serveFrames does not answer", a.route)
		}
	}
}

// A parameter the window sends that Go reads nowhere is one renamed on
// either side: the window sends the old name, or Go reads a new one.
//
// On the real disk: what is read is the source of both sides.
func TestEveryParameterTheWindowSendsToTheFramesRoutesIsReadByGo(t *testing.T) {
	read := framesParamsRead(t)
	sent := map[string]string{}
	texts := framesTexts(t)
	for _, name := range slices.Sorted(maps.Keys(texts)) {
		for _, key := range framesParamsSent(texts[name], texts) {
			sent[key] = name
		}
	}
	if len(sent) < 30 {
		t.Fatalf("found only %d parameters the window sends, the reading is wrong: %v", len(sent), slices.Sorted(maps.Keys(sent)))
	}
	for _, key := range slices.Sorted(maps.Keys(sent)) {
		if !read[key] {
			t.Errorf("%s sends the parameter %q to a /frames route, which Go reads nowhere", sent[key], key)
		}
	}
}

// framesPath is a route of the video preview as the window writes it in
// a string.
var framesPath = regexp.MustCompile("[\"'`](/frames/[a-z/]*[a-z])[?\"'`]")

// framesTexts are the window's files that talk to the /frames routes,
// without their comments and tests, by their path under frontend/src.
func framesTexts(t *testing.T) map[string]string {
	t.Helper()
	const root = "../../frontend/src"
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := filepath.Ext(path)
		if (ext != ".ts" && ext != ".svelte") || strings.Contains(filepath.Base(path), ".test.") {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := withoutComments(string(body))
		if framesPath.MatchString(text) {
			rel, _ := filepath.Rel(root, path)
			out[rel] = text
		}
		return nil
	})
	if err != nil {
		t.Fatalf("reading the window's source: %v", err)
	}
	if len(out) < 5 {
		t.Fatalf("found only %d files of the window that ask for /frames, the reading is wrong", len(out))
	}
	return out
}

// framesServed are the routes serveFrames answers, the cases of its
// switch.
func framesServed(t *testing.T) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "frames.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "serveFrames" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if cc, ok := n.(*ast.CaseClause); ok {
				for _, e := range cc.List {
					if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						route, _ := strconv.Unquote(lit.Value)
						out[route] = true
					}
				}
			}
			return true
		})
	}
	return out
}

// framesParamsRead are the parameters Go reads of a request anywhere in
// the app: the names handed to Get or Has, or to a get of a function
// handed q.Get, a name a map of them is indexed by, and the names of a
// list of them ranged over, like dressWords.
func framesParamsRead(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	lists := map[string][]string{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.VAR {
				continue
			}
			for _, s := range g.Specs {
				v := s.(*ast.ValueSpec)
				for i, val := range v.Values {
					if words := stringsOf(val); words != nil {
						lists[v.Names[i].Name] = words
					}
				}
			}
		}
	}
	out := map[string]bool{}
	literal := func(e ast.Expr) {
		if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, _ := strconv.Unquote(lit.Value)
			out[s] = true
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if len(n.Args) == 0 {
					return true
				}
				switch fun := n.Fun.(type) {
				case *ast.SelectorExpr:
					if fun.Sel.Name == "Get" || fun.Sel.Name == "Has" {
						literal(n.Args[0])
					}
				case *ast.Ident:
					if fun.Name == "get" {
						literal(n.Args[0])
					}
				}
			case *ast.IndexExpr:
				literal(n.Index)
			case *ast.RangeStmt:
				if id, ok := n.X.(*ast.Ident); ok {
					for _, w := range lists[id.Name] {
						out[w] = true
					}
				}
			}
			return true
		})
	}
	if len(out) < 30 {
		t.Fatalf("found only %d parameters Go reads, the reading is wrong", len(out))
	}
	return out
}

// stringsOf are the strings of a list written out, or nil for anything
// else.
func stringsOf(e ast.Expr) []string {
	cl, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var out []string
	for _, el := range cl.Elts {
		lit, ok := el.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return nil
		}
		s, _ := strconv.Unquote(lit.Value)
		out = append(out, s)
	}
	return out
}

var (
	paramSet      = regexp.MustCompile(`\.(?:set|append)\("(\w+)"`)
	paramInURL    = regexp.MustCompile(`[?&](\w+)=\$\{`)
	paramsBuilt   = regexp.MustCompile(`new URLSearchParams\(\{`)
	paramsSpread  = regexp.MustCompile(`^\.\.\.\s*(\w+)\(`)
	paramShortcut = regexp.MustCompile(`^\w+$`)
)

// framesParamsSent are the parameters a file of the window sends by name:
// those set on a URLSearchParams, written into a route's address, or the
// keys of an object a URLSearchParams is made of, and of the objects
// spread into it, written there or returned by a function of the files
// that talk to the routes. Keys spread from a map, like the drafts of
// the captions, are not named, and are not read here.
func framesParamsSent(text string, all map[string]string) []string {
	var out []string
	for _, m := range paramSet.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	for _, m := range paramInURL.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	for _, m := range paramsBuilt.FindAllStringIndex(text, -1) {
		out = append(out, objectKeys(text, m[1]-1, all, 0)...)
	}
	return out
}

// objectKeys are the keys of the object literal whose brace is at open,
// and of the objects spread into it.
func objectKeys(text string, open int, all map[string]string, depth int) []string {
	if depth > 4 {
		return nil
	}
	end := closing(text, open)
	var out []string
	for _, part := range split(text[open+1 : end]) {
		switch {
		case strings.HasPrefix(part, "..."):
			if m := paramsSpread.FindStringSubmatch(part); m != nil {
				out = append(out, returnedKeys(m[1], all, depth+1)...)
				continue
			}
			for i := 0; i < len(part); i++ {
				if part[i] == '{' {
					out = append(out, objectKeys(part, i, all, depth+1)...)
					i = closing(part, i)
				}
			}
		case paramShortcut.MatchString(part):
			out = append(out, part)
		default:
			if key, _, ok := strings.Cut(part, ":"); ok {
				out = append(out, strings.Trim(strings.TrimSpace(key), `"'`))
			}
		}
	}
	return out
}

// returnedKeys are the keys of the object the function name returns,
// written out in its first return, in any of the files.
func returnedKeys(name string, all map[string]string, depth int) []string {
	for _, text := range all {
		i := strings.Index(text, fmt.Sprintf("function %s(", name))
		if i < 0 {
			continue
		}
		r := strings.Index(text[i:], "return {")
		if r < 0 {
			return nil
		}
		return objectKeys(text, i+r+len("return "), all, depth)
	}
	return nil
}
