package engine

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"framefairy/engine/fileio"
)

// ---------------------------------------------------------------------------
// A llama-server left behind
//
// The app stops its model when it quits. An app that crashes, or is killed
// from the Activity Monitor, stops nothing, and llama-server goes on holding
// the model in memory, 16 GB of a 32 GB machine, until the machine is
// restarted. Nothing on screen says so, and the next search loads a second
// copy beside it.
//
// So a running server is written down, its process, its port, its model
// and the process that started it, one note per server, and the note goes
// when the server is stopped. The command line and the app both start
// servers, so a note is a leftover only once the program that started it
// has gone: a server the command line is using right now is not the app's
// to stop, however it looks. A note whose owner has gone is a server a
// run left behind. It is stopped if it is still running and is exactly
// that server, the same process with the same port and the same model.
// Anything else under that number is somebody else's and is left alone.
// ---------------------------------------------------------------------------

type serverNote struct {
	PID   int    `json:"pid"`
	Port  int    `json:"port"`
	Model string `json:"model"`
	// Owner is the process that started the server. A note from before
	// there was one has none, and counts as a run that has gone.
	Owner int `json:"owner,omitempty"`
}

// serverNotes are the notes a machine writes of the servers it started,
// kept on it, see Machine.notes.
type serverNotes struct {
	mu sync.Mutex
	// dir is where the notes live, one file a server, in the home folder
	// when it is empty. A test puts them in a folder of its own.
	dir func() string
	// interrupt asks a server left behind to stop, with os.Interrupt when
	// it is empty. A test hears through it which servers were asked, so a
	// server that must be left alone is proven never asked, rather than
	// seen still running a moment later.
	interrupt func(proc *os.Process) error
}

// serverNoteDir is where the notes of the servers m started live.
func (m *Machine) serverNoteDir() string {
	if m.notes.dir != nil {
		return m.notes.dir()
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".framefairy", "llama-servers")
}

// interrupt asks a server left behind to stop.
func (m *Machine) interrupt(proc *os.Process) error {
	if m.notes.interrupt != nil {
		return m.notes.interrupt(proc)
	}
	return proc.Signal(os.Interrupt)
}

// noteFile is the note of the server with this process number.
func noteFile(dir string, pid int) string {
	return filepath.Join(dir, strconv.Itoa(pid)+".json")
}

// noteServer writes down a server that has just started, owned by this
// process unless the note says otherwise.
func (m *Machine) noteServer(n serverNote) {
	m.notes.mu.Lock()
	defer m.notes.mu.Unlock()
	dir := m.serverNoteDir()
	if dir == "" {
		return
	}
	if n.Owner == 0 {
		n.Owner = os.Getpid()
	}
	body, err := json.Marshal(n)
	if err != nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755) //nolint:forbidigo // the app's own folder
	_ = fileio.WriteAtomic(disk, noteFile(dir, n.PID), body)
}

// forgetServer takes the note away once that server has stopped.
func (m *Machine) forgetServer(pid int) {
	m.notes.mu.Lock()
	defer m.notes.mu.Unlock()
	if dir := m.serverNoteDir(); dir != "" {
		_ = os.Remove(noteFile(dir, pid))
	}
}

func readServerNote(path string) (serverNote, bool) {
	var n serverNote
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &n) != nil || n.PID <= 0 {
		return n, false
	}
	return n, true
}

// StopLeftoverServer stops the llama-servers that runs gone before left
// running, if there are any, and says whether it stopped one. The app
// calls it when it starts, before it loads a model of its own.
func (m *Machine) StopLeftoverServer() bool {
	if runtime.GOOS == "windows" {
		return false
	}
	m.notes.mu.Lock()
	var left []serverNote
	if dir := m.serverNoteDir(); dir != "" {
		paths, _ := filepath.Glob(filepath.Join(dir, "*.json"))
		// The one note of the versions before a note had an owner.
		paths = append(paths, filepath.Join(filepath.Dir(dir), "llama-server.json"))
		for _, path := range paths {
			n, ok := readServerNote(path)
			if ok && n.Owner != 0 && alive(n.Owner) {
				continue
			}
			_ = os.Remove(path)
			if ok {
				left = append(left, n)
			}
		}
	}
	m.notes.mu.Unlock()
	stopped := false
	for _, n := range left {
		if m.stopServer(n) {
			stopped = true
		}
	}
	return stopped
}

// stopServer stops the server a note names, if it is still that server.
func (m *Machine) stopServer(n serverNote) bool {
	if !isThatServer(n) {
		return false
	}
	proc, err := os.FindProcess(n.PID)
	if err != nil {
		return false
	}
	_ = m.interrupt(proc)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !isThatServer(n) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = proc.Kill()
	return true
}

// alive says whether a process with this number is running. A number the
// system has given to another program since reads as alive too, which
// leaves a leftover running rather than stopping a server in use.
func alive(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}

// isThatServer says whether the process under the note's number is still
// the server the note was written for: its command line holds the same
// port and the same model. A number the system has since given to another
// program does not. The command line is compared as a whole, so a model
// path with a space in it still matches.
func isThatServer(n serverNote) bool {
	out, err := exec.Command("ps", "-p", strconv.Itoa(n.PID), "-o", "args=").Output()
	if err != nil {
		return false
	}
	line := " " + strings.TrimSpace(string(out)) + " "
	return strings.Contains(line, " --port "+strconv.Itoa(n.Port)+" ") &&
		strings.Contains(line, " -m "+n.Model+" ")
}
