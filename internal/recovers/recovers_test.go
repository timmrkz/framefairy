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
// takes a recover, a guard and a reason.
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
}
`
	got, err := bareGoroutines("engine/made.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"engine/made.go:4", "engine/made.go:5", "engine/made.go:6", "engine/made.go:7", "engine/made.go:16", "engine/made.go:23"}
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
		var work ast.Expr
		switch n := n.(type) {
		case *ast.GoStmt:
			work = n.Call.Fun
		case *ast.CallExpr:
			if of, ok := n.Fun.(*ast.SelectorExpr); !ok || of.Sel.Name != "Go" || len(n.Args) != 1 {
				return true
			}
			work = n.Args[0]
		default:
			return true
		}
		if !recovers(work) && !givesReason(file, line, n) {
			bare = append(bare, fmt.Sprintf("%s:%d", name, line(n.Pos())))
		}
		return true
	})
	return bare, nil
}

// recovers says whether a function written out where the goroutine starts
// calls recover, or one of the guards.
func recovers(work ast.Expr) bool {
	body, ok := work.(*ast.FuncLit)
	if !ok {
		return false
	}
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			switch f := call.Fun.(type) {
			case *ast.Ident:
				found = found || f.Name == "recover" || slices.Contains(guards, f.Name)
			case *ast.SelectorExpr:
				found = found || slices.Contains(guards, f.Sel.Name)
			}
		}
		return !found
	})
	return found
}

// givesReason says whether a comment that starts with the reason stands
// right above the goroutine, on its first line, or inside it.
func givesReason(file *ast.File, line func(token.Pos) int, n ast.Node) bool {
	for _, c := range file.Comments {
		if !strings.HasPrefix(c.Text(), reason) {
			continue
		}
		if line(c.End()) == line(n.Pos())-1 || line(n.Pos()) <= line(c.Pos()) && line(c.Pos()) <= line(n.End()) {
			return true
		}
	}
	return false
}
