//go:build !windows

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestMultiMachineDecentralizedMesh(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	base, err := os.MkdirTemp("/tmp", "trn-m2-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)

	bin := filepath.Join(base, "tenrein")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	realDir := filepath.Join(base, "real")
	_ = os.MkdirAll(realDir, 0o755)
	_ = os.WriteFile(filepath.Join(realDir, "claude"), []byte(fakeClaude), 0o755)

	ctlHome := filepath.Join(base, "ctl")
	nodeAHome := filepath.Join(base, "nodeA")
	nodeBHome := filepath.Join(base, "nodeB")
	laptop2Home := filepath.Join(base, "laptop2")
	for _, d := range []string{ctlHome, nodeAHome, nodeBHome, laptop2Home} {
		_ = os.MkdirAll(d, 0o700)
	}

	// Configure Node A (port 17433) and Node B (port 17435) on loopback manual provider.
	_ = os.WriteFile(filepath.Join(nodeAHome, "config.toml"), []byte("[node]\nname = \"node-a\"\n[network]\nprovider = \"manual\"\nport = 17433\nlisten_addrs = [\"127.0.0.1\"]\n"), 0o600)
	_ = os.WriteFile(filepath.Join(nodeBHome, "config.toml"), []byte("[node]\nname = \"node-b\"\n[network]\nprovider = \"manual\"\nport = 17435\nlisten_addrs = [\"127.0.0.1\"]\n"), 0o600)
	_ = os.WriteFile(filepath.Join(ctlHome, "config.toml"), []byte("[node]\nname = \"ctl\"\n[network]\nprovider = \"manual\"\n"), 0o600)

	runIn := func(home string, args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = append(os.Environ(), "TENREIN_HOME="+home, "PATH="+realDir+":"+os.Getenv("PATH"))
		out, err := c.CombinedOutput()
		return string(out), err
	}

	// 1. Controller initializes root key + admin device cert.
	if out, err := runIn(ctlHome, "key", "init", "--no-passphrase"); err != nil {
		t.Fatalf("key init: %v\n%s", err, out)
	}

	// 2. Pair Node A online via `node join` + `node approve`.
	pairNode := func(home, name, pairPort, ctrlAddr string) {
		joinCmd := exec.Command(bin, "node", "join", "--name", name, "--port", pairPort)
		joinCmd.Env = append(os.Environ(), "TENREIN_HOME="+home)
		joinBuf := &syncBuf{}
		joinCmd.Stdout, joinCmd.Stderr = joinBuf, joinBuf
		if err := joinCmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if joinCmd.ProcessState == nil {
				_ = joinCmd.Process.Kill()
			}
		}()

		reCode := regexp.MustCompile(`TRN1-[A-Za-z0-9_-]+`)
		var code string
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if m := reCode.FindString(joinBuf.String()); m != "" {
				code = m
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if code == "" {
			t.Fatalf("did not see pairing code for %s:\n%s", name, joinBuf.String())
		}
		if out, err := runIn(ctlHome, "node", "approve", code, "--addr", ctrlAddr); err != nil {
			t.Fatalf("approve %s: %v\n%s", name, err, out)
		}
		if err := joinCmd.Wait(); err != nil {
			t.Fatalf("join %s wait: %v\n%s", name, err, joinBuf.String())
		}
	}

	pairNode(nodeAHome, "node-a", "17434", "127.0.0.1:17433")
	pairNode(nodeBHome, "node-b", "17436", "127.0.0.1:17435")

	// 3. Start Node A and Node B daemons (mTLS enabled).
	startNode := func(home string) (*exec.Cmd, *syncBuf) {
		c := exec.Command(bin, "node", "run")
		c.Env = append(os.Environ(), "TENREIN_HOME="+home)
		buf := &syncBuf{}
		c.Stdout, c.Stderr = buf, buf
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = c.Process.Signal(os.Interrupt)
			_ = c.Wait()
			if t.Failed() {
				t.Logf("node (%s) log:\n%s", home, buf.String())
			}
		})
		return c, buf
	}
	startNode(nodeAHome)
	startNode(nodeBHome)

	// Wait until controller sees both nodes online over mTLS.
	waitOnline := func() {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			out, err := runIn(ctlHome, "node", "list", "--json")
			if err == nil && strings.Count(out, `"ONLINE"`) >= 2 {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		out, _ := runIn(ctlHome, "node", "list")
		t.Fatalf("nodes did not come online:\n%s", out)
	}
	waitOnline()

	// 4. Start fake Claude on Node A under host PTY.
	hostCmd := exec.Command(bin, "host", "--", "claude")
	hostCmd.Env = append(os.Environ(), "TENREIN_HOME="+nodeAHome, "PATH="+realDir+":"+os.Getenv("PATH"))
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

	// Controller (stateless, no local node running) sees Node A's WAITING_APPROVAL over mTLS.
	var target proto.Instance
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		out, err := runIn(ctlHome, "ls", "--json")
		if err == nil {
			var list []proto.Instance
			if json.Unmarshal([]byte(out), &list) == nil && len(list) == 1 && list[0].State.Status == state.WaitingApproval {
				target = list[0]
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if target.ID == "" {
		out, _ := runIn(ctlHome, "ls")
		t.Fatalf("controller did not see WAITING_APPROVAL remotely:\n%s", out)
	}

	// 5. Scenario S6: brand-new laptop2 gets a read-only cert + NO roster, only knows Node B addr;
	// it bootstraps the full roster from Node B and sees Node A's instance!
	certDir := filepath.Join(laptop2Home, "keys")
	issueOut, err := runIn(ctlHome, "cert", "issue", "laptop2", "--scopes", "read", "--out", certDir, "--json")
	if err != nil {
		t.Fatalf("cert issue: %v\n%s", err, issueOut)
	}
	var issued struct {
		Cert struct {
			ID string `json:"id"`
		} `json:"cert"`
	}
	_ = json.Unmarshal([]byte(issueOut), &issued)
	// Remove roster.json so laptop2 truly has to discover it from Node B.
	_ = os.Remove(filepath.Join(certDir, "roster.json"))
	_ = os.WriteFile(filepath.Join(laptop2Home, "config.toml"), []byte("[node]\nname = \"laptop2\"\n[network]\nprovider = \"manual\"\nport = 17435\nremote_nodes = [\"127.0.0.1:17435\"]\n"), 0o600)

	if out, err := runIn(laptop2Home, "node", "list"); err != nil || !strings.Contains(out, "node-a") || !strings.Contains(out, "node-b") {
		t.Fatalf("laptop2 should bootstrap full roster from node-b:\n%v\n%s", err, out)
	}
	if out, err := runIn(laptop2Home, "ls"); err != nil || !strings.Contains(out, "node-a/claude@") {
		t.Fatalf("laptop2 should see node-a's instance:\n%v\n%s", err, out)
	}
	// Read-only laptop2 must NOT be able to approve.
	if out, err := runIn(laptop2Home, "approve", target.ID); err == nil {
		t.Fatalf("read-only laptop2 should be forbidden from approve:\n%s", out)
	}

	// Admin controller approves remotely over mTLS.
	if out, err := runIn(ctlHome, "approve", "node-a/claude@e2e"); err != nil {
		t.Fatalf("remote approve: %v\n%s", err, out)
	}

	// 6. Revoke laptop2 cert and verify it is immediately blocked on Node A.
	if out, err := runIn(ctlHome, "cert", "revoke", issued.Cert.ID); err != nil {
		t.Fatalf("cert revoke: %v\n%s", err, out)
	}
	if out, err := runIn(laptop2Home, "show", target.ID); err == nil {
		t.Fatalf("revoked laptop2 should fail to access node-a:\n%s", out)
	}

	// Finish fake Claude cleanly.
	_, _ = runIn(ctlHome, "send", target.ID, "bye")
	_ = hostCmd.Wait()
}
