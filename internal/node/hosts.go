package node

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// discoverLoop finds host sessions by scanning the socket directory. Hosts
// also announce themselves, which triggers an immediate scan. Because
// discovery is directory-based, hosts started while the node was down are
// picked up when it comes back (FR-SHIM-07).
func (n *Node) discoverLoop(ctx context.Context) {
	n.scanHosts(ctx)
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.scanHosts(ctx)
		}
	}
}

func (n *Node) scanHosts(ctx context.Context) {
	entries, err := os.ReadDir(paths.HostSockDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sock") {
			continue
		}
		n.ensureWatch(ctx, strings.TrimSuffix(name, ".sock"))
	}
}

func (n *Node) ensureWatch(ctx context.Context, id string) {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return
	}
	n.mu.Lock()
	if n.watching[id] {
		n.mu.Unlock()
		return
	}
	if in, ok := n.insts[id]; ok && in.State.Status == state.Stopped {
		n.mu.Unlock()
		return
	}
	n.watching[id] = true
	n.mu.Unlock()
	go n.watchHost(ctx, id)
}

func (n *Node) watchHost(ctx context.Context, id string) {
	defer func() {
		n.mu.Lock()
		delete(n.watching, id)
		n.mu.Unlock()
	}()
	sock := paths.HostSocket(id)
	failures := 0
	for ctx.Err() == nil {
		exited, err := n.followHost(ctx, id, sock)
		if exited {
			return
		}
		if err != nil {
			n.log.Debug("host stream", "id", id, "err", err)
		}
		if !localipc.Alive(sock) {
			failures++
			if failures >= 3 {
				// Host died without reporting an exit (crash, kill -9).
				if n.get(id) != nil {
					n.apply(id, state.Report{Status: state.Stopped, Source: state.SrcProcess, Reason: "host lost", At: time.Now()}, "")
				}
				_ = os.Remove(sock)
				return
			}
		} else {
			failures = 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// followHost streams events from one host until the stream ends. It
// returns exited=true once the host reported the child's exit.
func (n *Node) followHost(ctx context.Context, id, sock string) (exited bool, err error) {
	dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	c, err := localipc.DialWS(dctx, sock, "/events")
	cancel()
	if err != nil {
		return false, err
	}
	defer c.CloseNow()
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			return false, err
		}
		var ev proto.HostEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			continue
		}
		if n.handleHostEvent(id, sock, ev) {
			return true, nil
		}
	}
}

func hostCaps() []string {
	return []string{proto.CapRead, proto.CapInput, proto.CapApprove, proto.CapInterrupt, proto.CapAttach}
}

// handleHostEvent applies one host event; returns true on exit.
func (n *Node) handleHostEvent(id, sock string, ev proto.HostEvent) bool {
	switch ev.Type {
	case "hello":
		if ev.Info == nil {
			return false
		}
		info := *ev.Info
		pack := n.reg.MustGet(info.Pack)
		n.upsert(id, func() *inst {
			return &inst{fuser: state.NewFuser(0), pack: pack, sock: sock, lastEvent: time.Now()}
		}, func(in *inst) {
			in.ID = id
			in.NodeID, in.NodeName = n.info.ID, n.info.Name
			in.Harness = info.Harness
			in.Kind = proto.KindCLI
			in.Adapter = pack.ID
			in.AttachLevel = proto.AttachHost
			in.PID = info.PID
			in.Cwd = info.Cwd
			in.Project = filepath.Base(info.Cwd)
			in.GitBranch = gitBranch(info.Cwd)
			in.Account = info.Account
			in.StartedAt = info.StartedAt
			in.Capabilities = hostCaps()
			in.pack, in.sock = pack, sock
		})
		if ev.State != nil {
			n.apply(id, *ev.State, ev.Summary)
		}
		// Hooks that raced ahead of the hello.
		n.mu.Lock()
		pend := n.pending[id]
		delete(n.pending, id)
		n.mu.Unlock()
		for _, h := range pend {
			n.IngestHook(h)
		}
		if ev.ExitCode != nil {
			code := *ev.ExitCode
			n.upsert(id, nil, func(in *inst) { in.ExitCode = &code })
			n.apply(id, state.Report{Status: state.Stopped, Source: state.SrcProcess, Reason: "exited", At: time.Now()}, "")
			return true
		}
	case "state":
		if ev.State != nil {
			n.apply(id, *ev.State, "")
		}
	case "summary":
		n.apply(id, state.Report{Status: state.Unknown, Source: state.SrcScreen, At: ev.At}, ev.Summary)
	case "activity":
		n.mu.Lock()
		in, ok := n.insts[id]
		wasStalled := false
		if ok {
			in.lastEvent = time.Now()
			wasStalled = in.State.Status == state.Stalled
		}
		n.mu.Unlock()
		if wasStalled {
			n.apply(id, state.Report{Status: state.Running, Source: state.SrcScreen, Reason: "output resumed", At: ev.At}, "")
		}
	case "exit":
		if ev.ExitCode != nil {
			code := *ev.ExitCode
			n.upsert(id, nil, func(in *inst) { in.ExitCode = &code })
		}
		r := state.Report{Status: state.Stopped, Source: state.SrcProcess, At: ev.At, Reason: "exited"}
		if ev.State != nil {
			r = *ev.State
		}
		n.apply(id, r, "")
		return true
	}
	return false
}

// gitBranch reads .git/HEAD walking up from dir, without running git.
func gitBranch(dir string) string {
	for d := dir; d != "" && d != filepath.Dir(d); d = filepath.Dir(d) {
		gp := filepath.Join(d, ".git")
		fi, err := os.Stat(gp)
		if err != nil {
			continue
		}
		if !fi.IsDir() {
			// Worktree / submodule: "gitdir: <path>"
			b, err := os.ReadFile(gp)
			if err != nil {
				return ""
			}
			s := strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
			if !filepath.IsAbs(s) {
				s = filepath.Join(d, s)
			}
			gp = s
		}
		head, err := os.ReadFile(filepath.Join(gp, "HEAD"))
		if err != nil {
			return ""
		}
		h := strings.TrimSpace(string(head))
		if strings.HasPrefix(h, "ref: refs/heads/") {
			return strings.TrimPrefix(h, "ref: refs/heads/")
		}
		if len(h) >= 7 {
			return h[:7]
		}
		return h
	}
	return ""
}
