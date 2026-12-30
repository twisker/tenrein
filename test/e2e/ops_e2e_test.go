//go:build !windows

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// fakeQuotaClaude simulates hitting a quota limit on first run, then
// resuming cleanly with --continue and a new CLAUDE_CONFIG_DIR after switch.
const fakeQuotaClaude = `#!/bin/bash
echo "DIR=${CLAUDE_CONFIG_DIR:-default} ARGS=$*"
if [ "$1" = "--continue" ]; then
  echo "? for shortcuts"
  IFS= read -r line
  echo "resumed: $line"
  exit 0
fi
echo "5-hour limit reached ∙ resets 3pm"
sleep 30
`

func TestAccountSwitchInPlace(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	home, err := os.MkdirTemp("/tmp", "trn-s3-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)

	bin := filepath.Join(home, "tenrein")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	realDir := filepath.Join(home, "real")
	_ = os.MkdirAll(realDir, 0o755)
	_ = os.WriteFile(filepath.Join(realDir, "claude"), []byte(fakeQuotaClaude), 0o755)

	env := append(os.Environ(), "TENREIN_HOME="+home, "PATH="+realDir+":"+os.Getenv("PATH"))
	run := func(args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = env
		out, err := c.CombinedOutput()
		return string(out), err
	}

	nodeCmd := exec.Command(bin, "node", "run")
	nodeCmd.Env = env
	if err := nodeCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = nodeCmd.Process.Signal(os.Interrupt)
		_ = nodeCmd.Wait()
	}()

	// Add a backup profile without interactive login.
	if out, err := run("account", "add", "claude", "--name", "backup", "--no-login"); err != nil {
		t.Fatalf("account add: %v\n%s", err, out)
	}

	// Start fake claude in a host PTY.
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

	// Wait for BLOCKED_QUOTA.
	var inst proto.Instance
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if out, err := run("ls", "--json"); err == nil {
			var list []proto.Instance
			if json.Unmarshal([]byte(out), &list) == nil && len(list) == 1 && list[0].State.Status == state.BlockedQuota {
				inst = list[0]
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if inst.ID == "" {
		t.Fatalf("did not reach BLOCKED_QUOTA; screen:\n%s", screen.String())
	}

	// Switch account in place!
	if out, err := run("switch", inst.ID, "backup", "-y"); err != nil {
		t.Fatalf("switch: %v\n%s", err, out)
	}

	// Wait for hostCmd to finish (the restarted claude receives auto "continue" and exits 0).
	doneCh := make(chan error, 1)
	go func() { doneCh <- hostCmd.Wait() }()
	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("host exited with error: %v\nscreen:\n%s", err, screen.String())
		}
	case <-time.After(15 * time.Second):
		_ = hostCmd.Process.Kill()
		t.Fatalf("timed out waiting for restarted claude to finish; screen:\n%s", screen.String())
	}

	out := screen.String()
	if !strings.Contains(out, "profiles/claude/backup") || !strings.Contains(out, "ARGS=--continue") || !strings.Contains(out, "resumed: continue") {
		t.Fatalf("in-place switch output missing expected markers:\n%s", out)
	}
}

const fakeCodexHandoff = `#!/bin/bash
echo "codex ready"
IFS= read -r prompt
echo "received: $prompt"
sleep 5
`

func TestCrossHarnessHandoff(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	home, err := os.MkdirTemp("/tmp", "trn-s4-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)

	bin := filepath.Join(home, "tenrein")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	realDir := filepath.Join(home, "real")
	_ = os.MkdirAll(realDir, 0o755)
	_ = os.WriteFile(filepath.Join(realDir, "claude"), []byte(fakeQuotaClaude), 0o755)
	_ = os.WriteFile(filepath.Join(realDir, "codex"), []byte(fakeCodexHandoff), 0o755)

	env := append(os.Environ(), "TENREIN_HOME="+home, "PATH="+realDir+":"+os.Getenv("PATH"))
	run := func(args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = env
		out, err := c.CombinedOutput()
		return string(out), err
	}

	nodeCmd := exec.Command(bin, "node", "run")
	nodeCmd.Env = env
	if err := nodeCmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = nodeCmd.Process.Signal(os.Interrupt)
		_ = nodeCmd.Wait()
	}()

	hostCmd := exec.Command(bin, "host", "--", "claude")
	hostCmd.Env = env
	ptmx, err := pty.StartWithSize(hostCmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = hostCmd.Process.Kill()
		_ = hostCmd.Wait()
		_ = ptmx.Close()
	}()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := ptmx.Read(buf); err != nil {
				return
			}
		}
	}()

	var src proto.Instance
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if out, err := run("ls", "--json"); err == nil {
			var list []proto.Instance
			if json.Unmarshal([]byte(out), &list) == nil && len(list) == 1 && list[0].State.Status == state.BlockedQuota {
				src = list[0]
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if src.ID == "" {
		t.Fatal("claude did not hit BLOCKED_QUOTA")
	}

	// Execute handoff from claude to codex!
	out, err := run("handoff", src.ID, "--to", "codex", "-y", "--json")
	if err != nil {
		t.Fatalf("handoff: %v\n%s", err, out)
	}
	var hres proto.HandoffResult
	if err := json.Unmarshal([]byte(out), &hres); err != nil || !hres.OK || hres.NewInstanceID == "" {
		t.Fatalf("handoff result = %s", out)
	}
	// Verify task.md, git.txt, context.json were written.
	for _, f := range []string{"task.md", "git.txt", "context.json"} {
		if _, err := os.Stat(filepath.Join(hres.BundleDir, f)); err != nil {
			t.Fatalf("missing bundle file %s: %v", f, err)
		}
	}

	// Wait until the spawned headless codex instance shows the injected handoff prompt on screen!
	deadline = time.Now().Add(10 * time.Second)
	gotPrompt := false
	for time.Now().Before(deadline) {
		if sout, err := run("show", hres.NewInstanceID); err == nil && strings.Contains(sout, "received: Handoff from claude") {
			gotPrompt = true
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if !gotPrompt {
		sout, _ := run("show", hres.NewInstanceID)
		t.Fatalf("new codex instance did not receive handoff prompt:\n%s", sout)
	}
}
