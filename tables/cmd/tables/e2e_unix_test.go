//go:build unix

package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/vt"
	"github.com/creack/pty"
)

// TestTUIInATerminal runs the real binary in a pseudo-terminal on the
// example tables, types keys into it, and reads the screen back through a
// terminal emulator: search, roll, open the tree, re-roll a part, quit.
func TestTUIInATerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	bin := filepath.Join(t.TempDir(), "tables")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	examples, _ := filepath.Abs("../../examples")
	cmd := exec.Command(bin, "--dir", examples, "--seed", "3")
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 30, Cols: 100})
	if err != nil {
		t.Fatal(err)
	}
	term := vt.NewEmulator(100, 30)
	var mu sync.Mutex
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			if n > 0 {
				mu.Lock()
				_, _ = term.Write(buf[:n])
				mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { _, _ = io.Copy(tty, term) }()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = tty.Close() })

	screen := func() string { mu.Lock(); defer mu.Unlock(); return term.String() }
	see := func(want ...string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			s := screen()
			ok := true
			for _, w := range want {
				ok = ok && strings.Contains(s, w)
			}
			if ok {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %q; screen:\n%s", want, s)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	typ := func(s string) { _, _ = tty.WriteString(s) }

	see("Tables", "treasure-gem", "seed 3", "? help")
	typ("/treasure")
	see("/ treasure", "Tables 3/18")
	typ("\r\r")
	see("Rolled on treasure", "History 1", "treasure 1d100=")
	typ("\t\t") // to the tree
	see("r re-roll part")
	typ("r")
	see("Re-rolled treasure")
	t.Logf("screen after a roll and a re-roll:\n%s", screen())
	typ("?")
	see("re-roll that part only")
	typ(" q")
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("q didn't quit; screen:\n%s", screen())
	}
}
