//go:build !windows

// Package e2e exercises the single-machine loop (M1, scenarios S1/S2/S5):
// node + host + screen rules + actions, driven through the real binary.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// fakeClaude mimics Claude Code's permission prompt and idle footer so the
// built-in claude rule pack can recognise it.
const fakeClaude = `#!/bin/bash
echo "Bash(rm -rf build/)"
echo "Do you want to proceed?"
echo "❯ 1. Yes"
echo "  2. No"
IFS= read -r -n 1 key
# Like a real TUI, remove the answered dialog from the screen.
printf '\r\033[3A\033[J'
echo "approved: $key"
echo "? for shortcuts"
IFS= read -r line
echo "got: $line"
exit 3
`

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestSingleMachineLoop(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	// Keep socket paths short (sun_path is ~104 bytes on macOS).
	home, err := os.MkdirTemp("/tmp", "trn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)

	bin := filepath.Join(home, "tenrein")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	realDir := filepath.Join(home, "real")
	os.MkdirAll(realDir, 0o755)
	if err := os.WriteFile(filepath.Join(realDir, "claude"), []byte(fakeClaude), 0o755); err != nil {
		t.Fatal(err)
	}

	env := append(os.Environ(), "TENREIN_HOME="+home, "PATH="+realDir+":"+os.Getenv("PATH"))
	run := func(args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = env
		out, err := c.CombinedOutput()
		return string(out), err
	}

	nodeCmd := exec.Command(bin, "node", "run")
	nodeCmd.Env = env
	nodeLog := &syncBuf{}
	nodeCmd.Stdout, nodeCmd.Stderr = nodeLog, nodeLog
	if err := nodeCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		nodeCmd.Process.Signal(os.Interrupt)
		nodeCmd.Wait()
		if t.Failed() {
			t.Logf("node log:\n%s", nodeLog.String())
		}
	}()

	// Launch the fake harness through the host under a real PTY.
	hostCmd := exec.Command(bin, "host", "--", "claude")
	hostCmd.Env = env
	ptmx, err := pty.StartWithSize(hostCmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()
	screen := &syncBuf{}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				screen.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	list := func() []proto.Instance {
		out, err := run("ls", "--json")
		if err != nil {
			return nil
		}
		var l []proto.Instance
		_ = json.Unmarshal([]byte(out), &l)
		return l
	}
	waitFor := func(what string, cond func([]proto.Instance) bool) []proto.Instance {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			if l := list(); cond(l) {
				return l
			}
			time.Sleep(200 * time.Millisecond)
		}
		hostLog, _ := os.ReadFile(filepath.Join(home, "logs", "host.log"))
		socks, _ := filepath.Glob(filepath.Join(home, "run", "h", "*"))
		t.Fatalf("timeout waiting for %s; instances=%+v\nsockets=%v\nhost.log:\n%s\nscreen:\n%s", what, list(), socks, hostLog, screen.String())
		return nil
	}

	// S1/S2: the prompt is recognised as WAITING_APPROVAL.
	l := waitFor("WAITING_APPROVAL", func(l []proto.Instance) bool {
		return len(l) == 1 && l[0].State.Status == state.WaitingApproval
	})
	in := l[0]
	if in.Harness != "claude" || in.AttachLevel != proto.AttachHost || in.Adapter != "claude" {
		t.Fatalf("instance metadata: %+v", in)
	}

	// Snapshot shows the prompt.
	out, err := run("show", in.ID)
	if err != nil || !strings.Contains(out, "Do you want to proceed?") {
		t.Fatalf("show: %v\n%s", err, out)
	}

	// S2: approve → the claude pack sends "1".
	if out, err := run("approve", in.ID, "--rev", fmt.Sprint(in.State.Rev)); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	// A second approve is rejected as already handled (FR-ACT-10).
	if out, err := run("approve", in.ID); err == nil {
		t.Fatalf("second approve should fail:\n%s", out)
	}
	waitFor("approved output + IDLE_DONE", func(l []proto.Instance) bool {
		return strings.Contains(screen.String(), "approved: 1") && len(l) == 1 && l[0].State.Status == state.IdleDone
	})

	// Send a message; the fake harness echoes it and exits with code 3.
	if out, err := run("send", in.ID, "hello", "world"); err != nil {
		t.Fatalf("send: %v\n%s", err, out)
	}
	l = waitFor("STOPPED", func(l []proto.Instance) bool {
		return len(l) == 1 && l[0].State.Status == state.Stopped
	})
	if l[0].ExitCode == nil || *l[0].ExitCode != 3 {
		t.Fatalf("exit code: %+v", l[0].ExitCode)
	}
	if !strings.Contains(screen.String(), "got: hello world") {
		t.Fatalf("screen:\n%s", screen.String())
	}
	if err := hostCmd.Wait(); err == nil || hostCmd.ProcessState.ExitCode() != 3 {
		t.Fatalf("host must propagate exit code 3, got %v", err)
	}

	// History and audit were recorded.
	out, _ = run("history", in.ID, "--json")
	var h []proto.HistoryEntry
	_ = json.Unmarshal([]byte(out), &h)
	if len(h) < 3 {
		t.Fatalf("history too short: %s", out)
	}
	out, _ = run("audit", "--json")
	var a []proto.AuditEntry
	_ = json.Unmarshal([]byte(out), &a)
	verbs := map[string]bool{}
	for _, e := range a {
		verbs[e.Verb+":"+e.Result] = true
	}
	if !verbs["approve:ok"] || !verbs["approve:error"] || !verbs["send:ok"] {
		t.Fatalf("audit: %s", out)
	}
}

// TestPassthroughNonInteractive checks FR-SHIM-06: without a TTY the host
// is bypassed and stdio/exit code are preserved exactly.
func TestPassthroughNonInteractive(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "trn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	bin := filepath.Join(home, "tenrein")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	realDir := filepath.Join(home, "real")
	shimDir := filepath.Join(home, "bin")
	os.MkdirAll(realDir, 0o755)
	os.MkdirAll(shimDir, 0o755)
	os.WriteFile(filepath.Join(realDir, "codex"), []byte("#!/bin/sh\ncat\necho \"args:$*\"\nexit 7\n"), 0o755)
	if err := os.Symlink(bin, filepath.Join(shimDir, "codex")); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(filepath.Join(shimDir, "codex"), "-p", "x y")
	c.Env = append(os.Environ(), "TENREIN_HOME="+home, "PATH="+shimDir+":"+realDir+":"+os.Getenv("PATH"))
	c.Stdin = strings.NewReader("piped\n")
	out, err := c.Output()
	if c.ProcessState.ExitCode() != 7 {
		t.Fatalf("exit code %d (%v)", c.ProcessState.ExitCode(), err)
	}
	if string(out) != "piped\nargs:-p x y\n" {
		t.Fatalf("output %q", out)
	}
}
