package recovers

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// reason is what the comment of a goroutine with no recover starts with,
// followed by why.
const reason = "No recover"

// guards are the functions of the engine that run work behind a recover,
// see engine/safely.go.
var guards = []string{"safely", "together"}

// Every goroutine the engine starts runs its work behind a recover, or
// says why it needs none. A panic on one that has none ends the app, with
// everything it does. One was guarded where it had happened, and the next
// goroutine written came without, issues #604 and #1100.
//
// On the real disk: what this reads is the engine's own source.
func TestEveryGoroutineOfTheEngineRecovers(t *testing.T) {
	root, err := filepath.Abs("../../engine")
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name, err := filepath.Rel(filepath.Dir(root), path)
		if err != nil {
			return err
		}
		bare, err := bareGoroutines(name, src)
		if err != nil {
			return err
		}
		read++
		for _, at := range bare {
			t.Errorf("%s starts a goroutine with no recover. Run its work through safely or together, see engine/safely.go, or say why it needs none in a comment that starts with %q", at, reason)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 50 {
		t.Fatalf("read %d files of the engine, which has far more", read)
	}
}

// The check names a goroutine started bare, however it is started, and
// takes a recover, a guard and a reason. A reason counts for the goroutine
// it stands at alone, and a recover or a guard only for the work it is
// round: three goroutines whose neighbour had one passed before.
func TestTheCheckNamesABareGoroutine(t *testing.T) {
	const src = `package engine

func start() {
	go func() { work() }()
	go work()
	wg.Go(func() { work() })
	wg.Go(work)
	go func() {
		// No recover: it only waits.
		<-done
	}()
	go func() { <-done }() // No recover: it only waits.
	go work()
	// No recover: work has one,
	// for each frame.
	go work()
	go work()
	go func() { ended(s.safely("the work", work)) }()
	go func() {
		defer func() { caught = recover() }()
		work()
	}()
	// A recover in what it calls is not seen here.
	go func() {
		unsafely()
	}()
	play.Go()
	go func() {
		work()
		go func() { <-done }() // No recover: it only waits.
	}()
	go func() {
		work()
		// No recover: it only waits.
		go func() { <-done }()
	}()
	go func() {
		work()
		_ = safely("the rest", rest)
	}()
	go func() {
		_ = safely("the work", work)
		rest()
	}()
	go func() {
		work()
		defer func() { caught = recover() }()
	}()
	go func() {
		// No recover: it only waits.
		<-done
		go work()
	}()
	go func() {
		defer close(out)
		at := piece{len(samples)}
		defer func() { caught = recover() }()
		work(at)
	}()
}
`
	got, err := bareGoroutines("engine/made.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, line := range []int{4, 5, 6, 7, 13, 17, 24, 28, 32, 37, 41, 45, 52} {
		want = append(want, fmt.Sprintf("engine/made.go:%d", line))
	}
	if !slices.Equal(got, want) {
		t.Errorf("named %v, want %v", got, want)
	}
}

// bareGoroutines are the places in a file that start a goroutine with
// neither a recover nor a reason: a go statement, or a function handed to
// a Go method, as sync.WaitGroup has. A Go method that is handed nothing
// starts none, like that of a play.
func bareGoroutines(name string, src []byte) ([]string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	line := func(p token.Pos) int { return files.Position(p).Line }
	var bare []string
	ast.Inspect(file, func(n ast.Node) bool {
		if work := started(n); work != nil && !recovers(work) && !givesReason(file, line, n) {
			bare = append(bare, fmt.Sprintf("%s:%d", name, line(n.Pos())))
		}
		return true
	})
	return bare, nil
}

// started is what the goroutine n starts runs, or nil where n starts none.
func started(n ast.Node) ast.Expr {
	switch n := n.(type) {
	case *ast.GoStmt:
		return n.Call.Fun
	case *ast.CallExpr:
		if of, ok := n.Fun.(*ast.SelectorExpr); ok && of.Sel.Name == "Go" && len(n.Args) == 1 {
			return n.Args[0]
		}
	}
	return nil
}

// recovers says whether a function written out where the goroutine starts
// does its work behind a recover: it defers one before it calls anything,
// or every statement that calls something hands it to one of the guards.
func recovers(work ast.Expr) bool {
	body, ok := work.(*ast.FuncLit)
	if !ok {
		return false
	}
	guarded := false
	for _, s := range body.Body.List {
		if d, ok := s.(*ast.DeferStmt); ok {
			if f, ok := d.Call.Fun.(*ast.FuncLit); ok && holds(f.Body, "recover") {
				return true
			}
			continue
		}
		switch {
		case holds(s, guards...):
			guarded = true
		case calls(s):
			return false
		}
	}
	return guarded
}

// holds says whether n calls one of the functions named, itself and not
// in a function written out in it, which may never run or run elsewhere.
func holds(n ast.Node, names ...string) bool {
	return anyCall(n, func(name string) bool { return slices.Contains(names, name) })
}

// calls says whether n calls anything but len, which cannot panic.
func calls(n ast.Node) bool {
	return anyCall(n, func(name string) bool { return name != "len" })
}

// anyCall says whether n itself makes a call that is one, by the name of
// what it calls, or "" for one with none.
func anyCall(n ast.Node, one func(name string) bool) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			name := ""
			switch f := n.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				name = f.Sel.Name
			}
			found = found || one(name)
		}
		return !found
	})
	return found
}

// givesReason says whether a comment that starts with the reason stands
// on a line of its own right above the goroutine, on its first line, or
// inside it. One that belongs to another goroutine is not this one's
// reason: behind the one on the line above, or in one started inside.
func givesReason(file *ast.File, line func(token.Pos) int, n ast.Node) bool {
	for _, c := range file.Comments {
		if !strings.HasPrefix(c.Text(), reason) {
			continue
		}
		above := line(c.End()) == line(n.Pos())-1 && !shares(file, line, c)
		in := line(n.Pos()) <= line(c.Pos()) && line(c.Pos()) <= line(n.End())
		if above || in && !inside(n, line, c) {
			return true
		}
	}
	return false
}

// shares says whether a comment stands behind code on its first line.
func shares(file *ast.File, line func(token.Pos) int, c *ast.CommentGroup) bool {
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil || found {
			return false
		}
		switch n.(type) {
		case *ast.Comment, *ast.CommentGroup:
			return false
		}
		found = n.End() <= c.Pos() && line(n.End()) == line(c.Pos())
		return !found
	})
	return found
}

// inside says whether a comment belongs to a goroutine started in n: it
// stands in it, on its lines or right above it, and n starts before.
func inside(n ast.Node, line func(token.Pos) int, c *ast.CommentGroup) bool {
	found := false
	ast.Inspect(n, func(in ast.Node) bool {
		if in != nil && in != n && started(in) != nil && line(in.Pos()) > line(n.Pos()) {
			found = found || line(in.Pos())-1 <= line(c.End()) && line(c.Pos()) <= line(in.End())
		}
		return !found
	})
	return found
}
