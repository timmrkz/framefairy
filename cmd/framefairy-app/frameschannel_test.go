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
	texts := framesTexts(t)
	for _, name := range slices.Sorted(maps.Keys(texts)) {
		all.WriteString("\n" + texts[name])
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

// A parameter the window sends to a route that Go does not read for that
// route is one renamed on either side: the window sends the old name, or
// Go reads a new one. What Go reads for a route is what the case of
// serveFrames reads, and every function of the app it reaches. What the
// window sends to it is what the function that asks for it names,
// with what it hands its parameters to, like dressing.
//
// On the real disk: what is read is the source of both sides.
func TestEveryParameterTheWindowSendsToARouteIsReadThere(t *testing.T) {
	read := framesParamsRead(t)
	texts := framesTexts(t)
	sent := 0
	for _, name := range slices.Sorted(maps.Keys(texts)) {
		text := texts[name]
		for _, m := range framesPath.FindAllStringSubmatchIndex(text, -1) {
			route := text[m[2]:m[3]]
			keys, ok := read[route]
			if !ok {
				// TestEveryFramesRouteTheWindowAsksForIsOneGoAnswers says so.
				continue
			}
			for _, key := range framesParamsSent(enclosing(text, m[0]), texts) {
				sent++
				if !keys[key] {
					t.Errorf("%s sends the parameter %q to %s, which Go does not read there", name, key, route)
				}
			}
		}
	}
	if sent < 60 {
		t.Fatalf("found only %d parameters the window sends, the reading is wrong", sent)
	}
}

// A header the window reads that Go never sets is one renamed on either
// side, and it reads as nothing: a frame that failed shows as one that
// came. A header Go sets that the window never reads is one the window
// stopped reading, or never did. The app's log reads them too, which
// takes nothing away from either list.
//
// On the real disk: what is read is the source of both sides.
func TestTheWindowReadsTheHeadersTheFramesRoutesSet(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]string{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range headerSet.FindAllStringSubmatch(string(body), -1) {
			set[m[1]] = name
		}
	}
	read := map[string]string{}
	for name, text := range framesTexts(t) {
		for _, m := range headerRead.FindAllStringSubmatch(text, -1) {
			read[m[1]] = name
		}
	}
	if len(set) < 5 || len(read) < 5 {
		t.Fatalf("found %d headers Go sets and %d the window reads, the reading is wrong", len(set), len(read))
	}
	for _, h := range slices.Sorted(maps.Keys(read)) {
		if _, ok := set[h]; !ok {
			t.Errorf("%s reads the header %s, which Go never sets", read[h], h)
		}
	}
	for _, h := range slices.Sorted(maps.Keys(set)) {
		if _, ok := read[h]; !ok {
			t.Errorf("%s sets the header %s, which the window never reads", set[h], h)
		}
	}
}

var (
	headerSet  = regexp.MustCompile(`Header\(\)\.Set\("(X-[A-Za-z-]+)"`)
	headerRead = regexp.MustCompile(`headers\.get\("(X-[A-Za-z-]+)"\)`)
)

// enclosing is the function of the window's file that the place at is in:
// the block that opens on a line of its own at the top or one step in,
// where the files are formatted to write a function or a method.
func enclosing(text string, at int) string {
	for i := at; i > 0; {
		i = strings.LastIndex(text[:i], "\n")
		if i < 0 {
			break
		}
		line := text[i+1:]
		line = line[:strings.IndexByte(line+"\n", '\n')]
		trimmed := strings.TrimRight(line, " ")
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent > 2 || !strings.HasSuffix(trimmed, "{") {
			continue
		}
		open := i + 1 + len(trimmed) - 1
		if end := closing(text, open); end > at {
			return text[i+1 : end+1]
		}
	}
	return text
}

// framesPath is a route of the video preview as the window writes it in
// a string.
var framesPath = regexp.MustCompile("[\"'`](/frames/[a-z/]*[a-z])[?\"'`]")

// framesTexts are the window's files that talk to the /frames routes,
// without their comments, by their path: the video preview's own folder,
// and the loudness the clip timeline draws. A file elsewhere that asks
// for a route leaves that route asked for by none of them, which
// TestEveryFramesRouteTheWindowAsksForIsOneGoAnswers says. ci.yml's
// filter goread names the same files, so a change to them runs this.
//
// On the real disk: what is read is the window's own source.
func framesTexts(t *testing.T) map[string]string {
	t.Helper()
	names, err := filepath.Glob("../../frontend/src/lib/frames/*.ts")
	if err != nil || len(names) < 5 {
		t.Fatalf("found only %d files of the video preview: %v", len(names), err)
	}
	out := map[string]string{}
	for _, name := range append(names, "../../frontend/src/lib/loudness.ts") {
		if strings.HasSuffix(name, ".test.ts") {
			continue
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		out[strings.TrimPrefix(name, "../../")] = withoutComments(string(body))
	}
	return out
}

// framesServed are the routes serveFrames answers, the cases of its
// switch.
//
// On the real disk: what is read is the app's own source.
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

// framesParamsRead are the parameters Go reads for each route: in its
// case of serveFrames and in every function of the app it reaches, by its
// name. Read are the names handed to Get or Has, or to a get of a
// function handed q.Get, a name a map of them is indexed by, and the names
// of a list of them ranged over, like dressWords.
//
// On the real disk: what is read is the app's own source.
func framesParamsRead(t *testing.T) map[string]map[string]bool {
	t.Helper()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	funcs := map[string][]*ast.FuncDecl{}
	lists := map[string][]string{}
	var serve *ast.FuncDecl
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				funcs[d.Name.Name] = append(funcs[d.Name.Name], d)
				if d.Name.Name == "serveFrames" {
					serve = d
				}
			case *ast.GenDecl:
				if d.Tok != token.VAR {
					continue
				}
				for _, s := range d.Specs {
					v := s.(*ast.ValueSpec)
					for i, val := range v.Values {
						if words := stringsOf(val); words != nil {
							lists[v.Names[i].Name] = words
						}
					}
				}
			}
		}
	}
	if serve == nil {
		t.Fatal("no serveFrames in the app")
	}
	// What a piece of code reads, and the functions it calls by name.
	readIn := func(n ast.Node, keys map[string]bool, calls map[string]bool) {
		literal := func(e ast.Expr) {
			if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				s, _ := strconv.Unquote(lit.Value)
				keys[s] = true
			}
		}
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				var name string
				switch fun := n.Fun.(type) {
				case *ast.SelectorExpr:
					name = fun.Sel.Name
				case *ast.Ident:
					name = fun.Name
				}
				calls[name] = true
				if len(n.Args) > 0 && (name == "Get" || name == "Has" || name == "get") {
					literal(n.Args[0])
				}
			case *ast.IndexExpr:
				literal(n.Index)
			case *ast.RangeStmt:
				if id, ok := n.X.(*ast.Ident); ok {
					for _, w := range lists[id.Name] {
						keys[w] = true
					}
				}
			}
			return true
		})
	}
	out := map[string]map[string]bool{}
	ast.Inspect(serve.Body, func(n ast.Node) bool {
		cc, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		keys, calls := map[string]bool{}, map[string]bool{}
		for _, s := range cc.Body {
			readIn(s, keys, calls)
		}
		for seen := map[string]bool{}; ; {
			more := false
			for name := range calls {
				if seen[name] {
					continue
				}
				seen[name], more = true, true
				for _, fn := range funcs[name] {
					readIn(fn.Body, keys, calls)
				}
			}
			if !more {
				break
			}
		}
		for _, e := range cc.List {
			if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				route, _ := strconv.Unquote(lit.Value)
				out[route] = keys
			}
		}
		return false
	})
	if len(out) < 15 {
		t.Fatalf("found only %d routes in serveFrames, the reading is wrong", len(out))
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
	paramsHanded  = regexp.MustCompile(`\.(\w+)\(q\)`)
	paramDeleted  = regexp.MustCompile(`\.delete\("(\w+)"`)
	paramsEntries = regexp.MustCompile(`Object\.entries\((\w+)\(`)
)

// framesParamsSent are the parameters a file of the window sends by name:
// those set on a URLSearchParams, written into a route's address, or the
// keys of an object a URLSearchParams is made of, and of the objects
// spread into it, written there or returned by a function of the files
// that talk to the routes. Keys spread from a map, like the drafts of
// the captions, are not named, and are not read here.
func framesParamsSent(text string, all map[string]string) []string {
	return framesParamsSentFrom(text, all, 0)
}

func framesParamsSentFrom(text string, all map[string]string, depth int) []string {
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
	for _, m := range paramsEntries.FindAllStringSubmatch(text, -1) {
		out = append(out, returnedKeys(m[1], all, 1)...)
	}
	for _, m := range paramsHanded.FindAllStringSubmatch(text, -1) {
		if body := handedTo(m[1], all); body != "" && depth < 4 {
			out = append(out, framesParamsSentFrom(body, all, depth+1)...)
		}
	}
	for _, m := range paramDeleted.FindAllStringSubmatch(text, -1) {
		out = slices.DeleteFunc(out, func(k string) bool { return k == m[1] })
	}
	return out
}

// handedTo is the method or function of the window named name that is
// handed the parameters of a request, q, to add to them, or "".
func handedTo(name string, all map[string]string) string {
	head := regexp.MustCompile(`(?m)^\s*(?:async\s+|function\s+)?` + regexp.QuoteMeta(name) + `\(q: URLSearchParams\)[^{]*\{`)
	for _, text := range all {
		if m := head.FindStringIndex(text); m != nil {
			return text[m[1]-1 : closing(text, m[1]-1)+1]
		}
	}
	return ""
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
