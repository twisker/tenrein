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

func TestOneLineInviteAndWhoami(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	base, err := os.MkdirTemp("/tmp", "trn-inv-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)

	bin := filepath.Join(base, "tenrein")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	ctlHome := filepath.Join(base, "ctl")
	workerHome := filepath.Join(base, "worker")
	for _, d := range []string{ctlHome, workerHome} {
		_ = os.MkdirAll(d, 0o700)
	}
	_ = os.WriteFile(filepath.Join(ctlHome, "config.toml"), []byte("[node]\nname = \"main-ctl\"\n[network]\nprovider = \"manual\"\n"), 0o600)
	_ = os.WriteFile(filepath.Join(workerHome, "config.toml"), []byte("[node]\nname = \"worker-1\"\n[network]\nprovider = \"manual\"\nport = 17443\nlisten_addrs = [\"127.0.0.1\"]\n"), 0o600)

	runIn := func(home string, args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = append(os.Environ(), "TENREIN_HOME="+home)
		out, err := c.CombinedOutput()
		return string(out), err
	}

	// 1. Initialize main controller via `tenrein setup --yes --controller`.
	setupOut, err := runIn(ctlHome, "setup", "--yes", "--controller", "--no-service", "--no-shims", "--no-hooks", "--no-easytier", "--json")
	if err != nil {
		t.Fatalf("setup --controller: %v\n%s", err, setupOut)
	}
	var setupRep struct {
		RootKeyID        string   `json:"root_key_id"`
		RootKeyExisted   bool     `json:"root_key_existed"`
		ControllerNodeID string   `json:"controller_node_id"`
		SkillsInstalled  []string `json:"skills_installed"`
		BackupReminder   []string `json:"backup_reminder"`
	}
	if err := json.Unmarshal([]byte(setupOut), &setupRep); err != nil {
		t.Fatalf("parse setup report: %v\n%s", err, setupOut)
	}
	if setupRep.RootKeyID == "" || setupRep.ControllerNodeID == "" || len(setupRep.BackupReminder) == 0 || len(setupRep.SkillsInstalled) == 0 {
		t.Fatalf("unexpected controller setup report: %+v", setupRep)
	}

	// Re-running setup --controller must be idempotent and preserve the existing root key.
	setupOut2, err := runIn(ctlHome, "setup", "--yes", "--controller", "--no-service", "--no-shims", "--no-hooks", "--no-easytier", "--json")
	if err != nil {
		t.Fatalf("re-run setup --controller: %v\n%s", err, setupOut2)
	}
	var setupRep2 struct {
		RootKeyID      string `json:"root_key_id"`
		RootKeyExisted bool   `json:"root_key_existed"`
	}
	_ = json.Unmarshal([]byte(setupOut2), &setupRep2)
	if !setupRep2.RootKeyExisted || setupRep2.RootKeyID != setupRep.RootKeyID {
		t.Fatalf("root key should be preserved on re-run: got %+v, want %s", setupRep2, setupRep.RootKeyID)
	}

	// 2. Controller whoami reports controller role + root_key_path.
	whoCtlOut, err := runIn(ctlHome, "whoami", "--json")
	if err != nil {
		t.Fatalf("ctl whoami: %v\n%s", err, whoCtlOut)
	}
	var whoCtl struct {
		Controlled  bool   `json:"controlled"`
		MachineRole string `json:"machine_role"`
		RootKeyPath string `json:"root_key_path"`
	}
	if err := json.Unmarshal([]byte(whoCtlOut), &whoCtl); err != nil {
		t.Fatalf("parse ctl whoami: %v\n%s", err, whoCtlOut)
	}
	if whoCtl.MachineRole != "controller" || whoCtl.Controlled || whoCtl.RootKeyPath == "" {
		t.Fatalf("unexpected ctl whoami: %+v", whoCtl)
	}

	// 3. Generate one-line invite on main controller.
	invOut, err := runIn(ctlHome, "node", "invite", "--name", "worker-1", "--addr", "127.0.0.1:17443", "--json")
	if err != nil {
		t.Fatalf("node invite: %v\n%s", err, invOut)
	}
	var invRep struct {
		NodeID        string `json:"node_id"`
		InviteCode    string `json:"invite_code"`
		Command       string `json:"command"`
		HarnessPrompt string `json:"harness_prompt"`
	}
	if err := json.Unmarshal([]byte(invOut), &invRep); err != nil {
		t.Fatalf("parse invite: %v\n%s", err, invOut)
	}
	if !strings.HasPrefix(invRep.InviteCode, "TRNINV1-") || !strings.Contains(invRep.HarnessPrompt, invRep.InviteCode) {
		t.Fatalf("invalid invite output: %+v", invRep)
	}

	// 4. Remote worker redeems the one-line invite in a single step.
	redeemOut, err := runIn(workerHome, "node", "redeem", invRep.InviteCode, "--port", "17443", "--no-service", "--no-setup", "--no-easytier", "--json")
	if err != nil {
		t.Fatalf("node redeem: %v\n%s", err, redeemOut)
	}

	// Start remote worker node daemon.
	workerNode := exec.Command(bin, "node", "run")
	workerNode.Env = append(os.Environ(), "TENREIN_HOME="+workerHome)
	nodeBuf := &syncBuf{}
	workerNode.Stdout, workerNode.Stderr = nodeBuf, nodeBuf
	if err := workerNode.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = workerNode.Process.Signal(os.Interrupt)
		_ = workerNode.Wait()
		if t.Failed() {
			t.Logf("worker node log:\n%s", nodeBuf.String())
		}
	})

	// Wait until controller sees worker-1 ONLINE over mTLS.
	deadline := time.Now().Add(10 * time.Second)
	online := false
	for time.Now().Before(deadline) {
		out, err := runIn(ctlHome, "node", "list", "--json")
		if err == nil && strings.Contains(out, `"worker-1"`) && strings.Contains(out, `"ONLINE"`) {
			online = true
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !online {
		out, _ := runIn(ctlHome, "node", "list")
		t.Fatalf("controller did not see worker-1 ONLINE over mTLS:\n%s", out)
	}

	// Single-instance check: starting a second node daemon in workerHome must fail.
	if out, err := runIn(workerHome, "node", "run"); err == nil {
		t.Fatalf("second node instance should fail on same machine, got success:\n%s", out)
	}

	// 5. Self-awareness on worker: outside host vs inside `tenrein host`.
	whoOut, err := runIn(workerHome, "whoami", "--json")
	if err != nil {
		t.Fatalf("worker whoami: %v\n%s", err, whoOut)
	}
	var whoWorker struct {
		Controlled  bool   `json:"controlled"`
		ControlMode string `json:"control_mode"`
		SessionID   string `json:"session_id"`
		MachineRole string `json:"machine_role"`
		NodeRunning bool   `json:"node_running"`
	}
	_ = json.Unmarshal([]byte(whoOut), &whoWorker)
	if whoWorker.MachineRole != "remote_node" || !whoWorker.NodeRunning || whoWorker.Controlled {
		t.Fatalf("unexpected unmanaged worker whoami: %+v", whoWorker)
	}

	// Run `tenrein whoami --json` INSIDE `tenrein host` to prove controlled self-detection!
	whoFile := filepath.Join(base, "hosted_whoami.json")
	hostCmd := exec.Command(bin, "host", "--", "/bin/sh", "-c", bin+" whoami --json > "+whoFile)
	hostCmd.Env = append(os.Environ(), "TENREIN_HOME="+workerHome)
	ptmx, err := pty.StartWithSize(hostCmd, &pty.Winsize{Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()
	go func() {
		buf := make([]byte, 4096)
		for {
			if _, err := ptmx.Read(buf); err != nil {
				return
			}
		}
	}()
	if err := hostCmd.Wait(); err != nil {
		t.Fatalf("hosted whoami wait: %v", err)
	}
	rawHosted, err := os.ReadFile(whoFile)
	if err != nil {
		t.Fatalf("read hosted whoami: %v", err)
	}
	var whoHosted struct {
		Controlled  bool   `json:"controlled"`
		ControlMode string `json:"control_mode"`
		SessionID   string `json:"session_id"`
		MachineRole string `json:"machine_role"`
		NodeRunning bool   `json:"node_running"`
	}
	if err := json.Unmarshal(rawHosted, &whoHosted); err != nil {
		t.Fatalf("parse hosted whoami: %v\n%s", err, rawHosted)
	}
	if !whoHosted.Controlled || whoHosted.ControlMode != "host" || whoHosted.SessionID == "" || whoHosted.MachineRole != "remote_node" || !whoHosted.NodeRunning {
		t.Fatalf("expected controlled remote_node inside host, got: %+v", whoHosted)
	}
}

func TestRemoteLaunchOverMTLS(t *testing.T) {
	if testing.Short() {
		t.Skip("e2e")
	}
	base, err := os.MkdirTemp("/tmp", "trn-m6-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)

	bin := filepath.Join(base, "tenrein")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/tenrein").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	realDir := filepath.Join(base, "real")
	projDir := filepath.Join(base, "proj-m6")
	_ = os.MkdirAll(realDir, 0o755)
	_ = os.MkdirAll(projDir, 0o755)
	_ = os.WriteFile(filepath.Join(realDir, "claude"), []byte(fakeClaude), 0o755)

	ctlHome := filepath.Join(base, "ctl")
	workerHome := filepath.Join(base, "worker")
	for _, d := range []string{ctlHome, workerHome} {
		_ = os.MkdirAll(d, 0o700)
	}
	_ = os.WriteFile(filepath.Join(ctlHome, "config.toml"), []byte("[node]\nname = \"ctl\"\n[network]\nprovider = \"manual\"\n"), 0o600)
	_ = os.WriteFile(filepath.Join(workerHome, "config.toml"), []byte("[node]\nname = \"worker-m6\"\n[network]\nprovider = \"manual\"\nport = 17453\nlisten_addrs = [\"127.0.0.1\"]\n[browser]\nlisten = \"off\"\n"), 0o600)

	runIn := func(home string, args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Env = append(os.Environ(), "TENREIN_HOME="+home, "PATH="+realDir+":"+os.Getenv("PATH"))
		out, err := c.CombinedOutput()
		return string(out), err
	}

	if out, err := runIn(ctlHome, "setup", "--yes", "--controller", "--no-service", "--no-shims", "--no-hooks", "--no-easytier", "--json"); err != nil {
		t.Fatalf("setup: %v\n%s", err, out)
	}
	invOut, err := runIn(ctlHome, "node", "invite", "--name", "worker-m6", "--addr", "127.0.0.1:17453", "--json")
	if err != nil {
		t.Fatalf("invite: %v\n%s", err, invOut)
	}
	var inv struct {
		InviteCode string `json:"invite_code"`
	}
	_ = json.Unmarshal([]byte(invOut), &inv)
	if out, err := runIn(workerHome, "node", "redeem", inv.InviteCode, "--port", "17453", "--no-service", "--no-setup", "--no-easytier", "--json"); err != nil {
		t.Fatalf("redeem: %v\n%s", err, out)
	}

	nodeCmd := exec.Command(bin, "node", "run")
	nodeCmd.Env = append(os.Environ(), "TENREIN_HOME="+workerHome, "PATH="+realDir+":"+os.Getenv("PATH"))
	if err := nodeCmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = nodeCmd.Process.Signal(os.Interrupt)
		_ = nodeCmd.Wait()
	})

	// Wait until worker-m6 is online.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		out, err := runIn(ctlHome, "node", "list", "--json")
		if err == nil && strings.Contains(out, `"ONLINE"`) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}

	// Non-allowlisted arbitrary command must be rejected.
	if out, err := runIn(ctlHome, "launch", "/bin/sh", "--node", "worker-m6", "--dir", projDir, "-y"); err == nil {
		t.Fatalf("expected non-allowlisted command to fail, got:\n%s", out)
	}

	// Remotely launch claude over mTLS!
	launchOut, err := runIn(ctlHome, "launch", "claude", "--node", "worker-m6", "--dir", projDir, "-y", "--json")
	if err != nil {
		t.Fatalf("remote launch claude: %v\n%s", err, launchOut)
	}
	var lres proto.LaunchResult
	if err := json.Unmarshal([]byte(launchOut), &lres); err != nil || !lres.OK || lres.InstanceID == "" {
		t.Fatalf("bad launch result: %v %+v\n%s", err, lres, launchOut)
	}

	// Wait for remotely launched claude to reach WAITING_APPROVAL, then approve & stop cleanly.
	var seen bool
	deadline = time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		out, err := runIn(ctlHome, "ls", "--json")
		if err == nil {
			var list []proto.Instance
			if json.Unmarshal([]byte(out), &list) == nil {
				for _, in := range list {
					if in.ID == lres.InstanceID && in.State.Status == state.WaitingApproval {
						seen = true
						break
					}
				}
			}
		}
		if seen {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !seen {
		out, _ := runIn(ctlHome, "ls")
		t.Fatalf("remotely launched instance %s did not reach WAITING_APPROVAL:\n%s", lres.InstanceID, out)
	}
	if out, err := runIn(ctlHome, "approve", lres.InstanceID); err != nil {
		t.Fatalf("approve launched instance: %v\n%s", err, out)
	}
	_, _ = runIn(ctlHome, "send", lres.InstanceID, "bye")
}
