package node

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"time"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// IngestHook applies a hook event (FR-STATE-09). Events carrying a TenRein
// session id (set by the host in the harness environment) are attached to
// that host instance. Others create a read-only, hook-only instance
// (attach level C), e.g. for harnesses started without the shim.
func (n *Node) IngestHook(ev proto.HookEvent) {
	if ev.At.IsZero() {
		ev.At = time.Now()
	}
	pack := n.reg.MustGet(ev.Harness)
	st, ignore, mapped := pack.HookState(ev.Event, ev.Subtype)

	id := ""
	n.mu.Lock()
	if ev.SessionID != "" {
		if _, ok := n.insts[ev.SessionID]; ok {
			id = ev.SessionID
		} else if n.watching[ev.SessionID] || fileExists(hostSock(ev.SessionID)) {
			// Host exists but its hello has not been processed yet.
			n.pending[ev.SessionID] = append(n.pending[ev.SessionID], ev)
			n.mu.Unlock()
			return
		}
	}
	if id == "" && ev.HarnessSID != "" {
		for iid, in := range n.insts {
			if in.HarnessSID == ev.HarnessSID {
				id = iid
				break
			}
		}
	}
	n.mu.Unlock()

	if id == "" {
		key := ev.HarnessSID
		if key == "" {
			key = ev.Harness + "|" + ev.Cwd
		}
		sum := sha256.Sum256([]byte(key))
		id = "h" + hex.EncodeToString(sum[:])[:7]
	}

	n.upsert(id, func() *inst {
		return &inst{fuser: state.NewFuser(0), pack: pack, lastEvent: time.Now(), Instance: proto.Instance{
			ID: id, NodeID: n.info.ID, NodeName: n.info.Name, Harness: ev.Harness,
			Kind: proto.KindCLI, Adapter: pack.ID, AttachLevel: proto.AttachHook,
			Cwd: ev.Cwd, Project: filepath.Base(ev.Cwd), GitBranch: gitBranch(ev.Cwd),
			StartedAt: ev.At, Capabilities: []string{proto.CapRead}, PID: ev.PID,
			State: proto.StateInfo{Status: state.Unknown, Since: ev.At},
		}}
	}, func(in *inst) {
		if in.HarnessSID == "" {
			in.HarnessSID = ev.HarnessSID
		}
		if in.Cwd == "" && ev.Cwd != "" {
			in.Cwd, in.Project = ev.Cwd, filepath.Base(ev.Cwd)
		}
	})

	if !mapped || ignore {
		n.mu.Lock()
		if in, ok := n.insts[id]; ok {
			in.lastEvent = time.Now()
		}
		n.mu.Unlock()
		return
	}
	reason := "hook " + ev.Event
	if ev.Subtype != "" {
		reason += ":" + ev.Subtype
	}
	n.apply(id, state.Report{Status: st, Source: state.SrcHook, Reason: reason, At: ev.At}, ev.Message)
}
