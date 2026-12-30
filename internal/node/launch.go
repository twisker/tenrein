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

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
)

var defaultLaunchAllowlist = map[string]bool{
	"claude": true,
	"codex":  true,
	"gemini": true,
	"agy":    true,
	"dsh":    true,
}

func (n *Node) isLaunchAllowed(harness string) bool {
	h := strings.TrimSpace(harness)
	if h == "" || strings.ContainsAny(h, "/\\;|&$` \t\n\r") {
		return false
	}
	if defaultLaunchAllowlist[h] {
		return true
	}
	if n.cfg != nil {
		for _, a := range n.cfg.Node.LaunchAllowlist {
			if strings.TrimSpace(a) == h {
				return true
			}
		}
	}
	if n.reg != nil {
		for _, pack := range n.reg.List() {
			for _, cmd := range pack.Detect.ShimNames {
				if cmd == h {
					return true
				}
			}
		}
	}
	return false
}

func expandDir(dir string) (string, error) {
	d := strings.TrimSpace(dir)
	if d == "" {
		return os.UserHomeDir()
	}
	if d == "~" || strings.HasPrefix(d, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if d == "~" {
			return home, nil
		}
		return filepath.Join(home, d[2:]), nil
	}
	return filepath.Abs(d)
}

// Launch remotely starts a new hosted harness session on this node (M6, G10).
func (n *Node) Launch(ctx context.Context, c Caller, p proto.LaunchParams) (*proto.LaunchResult, *proto.Error) {
	if !c.Allows(ScopeSpawn) {
		return nil, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope %q for remote launch", c.CertID, ScopeSpawn)
	}
	if !p.Confirm {
		return nil, proto.Errf(proto.CodeConfirm, "remote launch spawns a new process and requires confirmation (confirm=true)")
	}
	harness := strings.TrimSpace(p.Harness)
	if !n.isLaunchAllowed(harness) {
		return nil, proto.Errf(proto.CodeForbidden, "harness %q is not in launch allowlist (configure node.launch_allowlist to allow custom commands)", harness)
	}
	protocolMode := strings.TrimSpace(strings.ToLower(p.Protocol))
	switch protocolMode {
	case "", "pty", "acp", "claude-json", "codex-json":
	default:
		return nil, proto.Errf(proto.CodeInvalidParams, "unsupported protocol %q (use pty, acp, claude-json, or codex-json)", protocolMode)
	}
	cwd, err := expandDir(p.Dir)
	if err != nil {
		return nil, proto.Errf(proto.CodeInvalidParams, "invalid dir: %v", err)
	}
	if st, err := os.Stat(cwd); err != nil {
		if p.CreateDir && os.IsNotExist(err) {
			if mkErr := os.MkdirAll(cwd, 0o755); mkErr != nil {
				return nil, proto.Errf(proto.CodeInternal, "create dir %s: %v", cwd, mkErr)
			}
		} else {
			return nil, proto.Errf(proto.CodeInvalidParams, "working directory does not exist: %s", cwd)
		}
	} else if !st.IsDir() {
		return nil, proto.Errf(proto.CodeInvalidParams, "not a directory: %s", cwd)
	}

	res, perr := n.launchHosted(ctx, harness, cwd, protocolMode, p)
	entry := proto.AuditEntry{
		At:     time.Now(),
		CertID: c.CertID,
		Verb:   "instance.launch",
		Target: harness,
		Args:   "dir=" + cwd,
		Result: "ok",
	}
	if perr != nil {
		entry.Result, entry.Error = "error", perr.Message
	} else if res != nil {
		entry.Target = res.InstanceID
	}
	_ = n.st.Audit(entry)
	return res, perr
}

func (n *Node) launchHosted(ctx context.Context, harness, cwd, protocolMode string, p proto.LaunchParams) (*proto.LaunchResult, *proto.Error) {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	newID := hex.EncodeToString(b)

	self, err := os.Executable()
	if err != nil {
		return nil, proto.Errf(proto.CodeInternal, "resolve tenrein executable: %v", err)
	}
	args := []string{"host", "--headless", "--session-id", newID, "--dir", cwd}
	if protocolMode != "" && protocolMode != "pty" {
		args = append(args, "--protocol", protocolMode)
	}
	env := os.Environ()
	if p.Account != "" && n.accts != nil {
		tPack := n.reg.ForCommand(harness)
		prof, ok := n.accts.Get(tPack.ID, p.Account)
		if !ok {
			return nil, proto.Errf(proto.CodeNotFound, "account profile %s/%s not found", tPack.ID, p.Account)
		}
		args = append(args, "--account", prof.Name)
		for k, v := range prof.Env {
			env = append(env, k+"="+v)
		}
	}
	args = append(args, "--", harness)
	args = append(args, p.Args...)

	cmd := exec.Command(self, args...)
	cmd.Dir = cwd
	cmd.Env = env
	detachChild(cmd)
	if err := cmd.Start(); err != nil {
		return nil, proto.Errf(proto.CodeInternal, "spawn %s: %v", harness, err)
	}
	go func() { _ = cmd.Wait() }()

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
			return nil, proto.Errf(proto.CodeUnavailable, "cancelled waiting for %s", harness)
		case <-time.After(150 * time.Millisecond):
		}
	}
	if !ready {
		return nil, proto.Errf(proto.CodeUnavailable, "launched harness %s did not register in time (is it installed in PATH?)", harness)
	}

	n.ensureWatch(context.Background(), newID)
	if strings.TrimSpace(p.Prompt) != "" {
		go func() {
			time.Sleep(1000 * time.Millisecond)
			reqBody, _ := json.Marshal(proto.InputRequest{Text: p.Prompt, Submit: true, Force: true})
			c := localipc.Client(sock, 5*time.Second)
			resp, err := c.Post("http://unix/input", "application/json", bytes.NewReader(reqBody))
			if err == nil {
				resp.Body.Close()
			}
		}()
	}

	if protocolMode == "" {
		protocolMode = "pty"
	}
	return &proto.LaunchResult{
		OK:         true,
		InstanceID: newID,
		Node:       n.info.Name,
		Harness:    harness,
		Cwd:        cwd,
		Protocol:   protocolMode,
	}, nil
}
