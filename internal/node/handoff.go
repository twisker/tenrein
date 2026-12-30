package node

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/handoff"
	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
)

// PreviewHandoff builds a preview handoff bundle for an instance (FR-HANDOFF-01/03).
func (n *Node) PreviewHandoff(ctx context.Context, c Caller, p proto.HandoffPreviewParams) (*proto.HandoffBundle, *proto.Error) {
	if !c.Allows(ScopeRead) && !c.Allows(ScopeHandoff) {
		return nil, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope read/handoff", c.CertID)
	}
	if strings.TrimSpace(p.TargetHarness) == "" {
		return nil, proto.Errf(proto.CodeInvalidParams, "target_harness is required")
	}
	in, perr := n.Resolve(p.ID)
	if perr != nil {
		return nil, perr
	}
	var snap *proto.Snapshot
	if in.sock != "" {
		snap, _ = n.Snapshot(ctx, in, 80, false)
	}
	n.mu.Lock()
	inCopy := in.Instance
	pack := in.pack
	n.mu.Unlock()

	b := handoff.Build(inCopy, snap, pack, p.TargetHarness)
	return &b, nil
}

// ExecuteHandoff writes the handoff bundle and spawns the target harness in
// the same cwd inside a new headless host session, then injects the initial
// handoff prompt (FR-HANDOFF-02/04, FR-ACT-09).
func (n *Node) ExecuteHandoff(ctx context.Context, c Caller, p proto.HandoffExecuteParams) (*proto.HandoffResult, *proto.Error) {
	if !c.Allows(ScopeHandoff) || !c.Allows(ScopeSpawn) {
		return nil, proto.Errf(proto.CodeForbidden, "certificate %s requires both %q and %q scopes for handoff", c.CertID, ScopeHandoff, ScopeSpawn)
	}
	if !p.Confirm {
		return nil, proto.Errf(proto.CodeConfirm, "handoff spawns a new process and requires confirmation (confirm=true)")
	}
	target := strings.TrimSpace(p.TargetHarness)
	if target == "" {
		return nil, proto.Errf(proto.CodeInvalidParams, "target_harness is required")
	}
	in, perr := n.Resolve(p.ID)
	if perr != nil {
		return nil, perr
	}
	res, perr := n.executeHandoff(ctx, in, target, p)
	entry := proto.AuditEntry{
		At:     time.Now(),
		CertID: c.CertID,
		Verb:   "handoff.execute",
		Target: in.ID,
		Args:   "to=" + target,
		Result: "ok",
	}
	if perr != nil {
		entry.Result, entry.Error = "error", perr.Message
	}
	_ = n.st.Audit(entry)
	return res, perr
}

func (n *Node) executeHandoff(ctx context.Context, in *inst, target string, p proto.HandoffExecuteParams) (*proto.HandoffResult, *proto.Error) {
	var snap *proto.Snapshot
	if in.sock != "" {
		snap, _ = n.Snapshot(ctx, in, 80, false)
	}
	n.mu.Lock()
	inCopy := in.Instance
	pack := in.pack
	n.mu.Unlock()

	bundle := handoff.Build(inCopy, snap, pack, target)
	if strings.TrimSpace(p.TaskMD) != "" {
		bundle.TaskMD = p.TaskMD
	}

	b := make([]byte, 4)
	_, _ = rand.Read(b)
	newID := hex.EncodeToString(b)
	bundleDir := filepath.Join(paths.HandoffsDir(), newID)
	if err := handoff.WriteBundle(bundleDir, bundle); err != nil {
		return nil, proto.Errf(proto.CodeInternal, "write handoff bundle: %v", err)
	}

	self, err := os.Executable()
	if err != nil {
		return nil, proto.Errf(proto.CodeInternal, "resolve tenrein executable: %v", err)
	}
	args := []string{"host", "--headless", "--session-id", newID}
	if inCopy.Cwd != "" {
		args = append(args, "--dir", inCopy.Cwd)
	}
	env := os.Environ()
	if p.Account != "" && n.accts != nil {
		tPack := n.reg.ForCommand(target)
		prof, ok := n.accts.Get(tPack.ID, p.Account)
		if !ok {
			return nil, proto.Errf(proto.CodeNotFound, "account profile %s/%s not found", tPack.ID, p.Account)
		}
		args = append(args, "--account", prof.Name)
		for k, v := range prof.Env {
			env = append(env, k+"="+v)
		}
	}
	args = append(args, "--", target)

	cmd := exec.Command(self, args...)
	cmd.Dir = inCopy.Cwd
	cmd.Env = env
	detachChild(cmd)
	if err := cmd.Start(); err != nil {
		return nil, proto.Errf(proto.CodeInternal, "spawn target harness %s: %v", target, err)
	}
	go func() { _ = cmd.Wait() }()

	// Wait for the new host session socket to come up, then inject the initial prompt.
	sock := paths.HostSocket(newID)
	deadline := time.Now().Add(8 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		if localipc.Alive(sock) {
			ready = true
			break
		}
		select {
		case <-ctx.Done():
			return nil, proto.Errf(proto.CodeUnavailable, "cancelled waiting for %s", target)
		case <-time.After(150 * time.Millisecond):
		}
	}
	if !ready {
		return nil, proto.Errf(proto.CodeUnavailable, "target harness %s did not start in time", target)
	}

	n.ensureWatch(context.Background(), newID)
	prompt := handoff.InitialPrompt(bundleDir, bundle)
	go func() {
		time.Sleep(1200 * time.Millisecond)
		reqBody, _ := json.Marshal(proto.InputRequest{Text: prompt, Submit: true, Force: true})
		c := localipc.Client(sock, 5*time.Second)
		resp, err := c.Post("http://unix/input", "application/json", bytes.NewReader(reqBody))
		if err == nil {
			resp.Body.Close()
		}
	}()

	return &proto.HandoffResult{
		OK:            true,
		NewInstanceID: newID,
		BundleDir:     bundleDir,
		TargetHarness: target,
	}, nil
}
