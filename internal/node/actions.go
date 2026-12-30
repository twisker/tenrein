package node

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/state"
)

// Scopes (FR-SEC-06).
const (
	ScopeRead      = "read"
	ScopeInput     = "input"
	ScopeApprove   = "approve"
	ScopeInterrupt = "interrupt"
	ScopeAccount   = "account"
	ScopeHandoff   = "handoff"
	ScopeSpawn     = "spawn"
	ScopeAdmin     = "admin"
	ScopeRoster    = "roster"
)

// Caller identifies who is calling the API. Local socket callers are the
// machine owner; remote callers (M2) carry a device certificate.
type Caller struct {
	CertID string
	Scopes []string
}

// Allows reports whether the caller holds scope (admin implies all).
func (c Caller) Allows(scope string) bool {
	for _, s := range c.Scopes {
		if s == scope || s == ScopeAdmin {
			return true
		}
	}
	return false
}

func (n *Node) hostClient(in *inst) *http.Client {
	return localipc.Client(in.sock, 10*time.Second)
}

// Snapshot fetches the screen of a host-, tmux-, or dsh-attached instance.
func (n *Node) Snapshot(ctx context.Context, in *inst, lines int, styled bool) (*proto.Snapshot, *proto.Error) {
	if in.State.Status == state.Stopped {
		return nil, proto.Errf(proto.CodeUnsupported, "instance %s has stopped", in.ID)
	}
	if in.tmuxTarget != "" {
		l := lines
		if l <= 0 {
			l = 40
		}
		text, err := captureTmuxPane(ctx, in.tmuxTarget, l)
		if err != nil {
			return nil, proto.Errf(proto.CodeUnavailable, "tmux capture failed: %v", err)
		}
		return &proto.Snapshot{Cols: 100, Rows: 40, Screen: text, At: time.Now()}, nil
	}
	if in.dshBaseURL != "" {
		snap, err := dshSnapshot(ctx, in.dshBaseURL, in.dshSessionID)
		if err != nil {
			return nil, proto.Errf(proto.CodeUnavailable, "dsh snapshot failed: %v", err)
		}
		return snap, nil
	}
	if in.guiWin != nil {
		return n.guiSnapshot(ctx, in)
	}
	if in.browserTabID != "" {
		n.mu.Lock()
		txt := in.browserSnippet
		if txt == "" {
			txt = in.browserURL
		}
		n.mu.Unlock()
		return &proto.Snapshot{Cols: 100, Rows: 32, Screen: txt, At: time.Now()}, nil
	}
	if in.sock == "" {
		return nil, proto.Errf(proto.CodeUnsupported, "instance %s has no live screen (attach level %s)", in.ID, in.AttachLevel)
	}
	q := url.Values{}
	q.Set("lines", strconv.Itoa(lines))
	if styled {
		q.Set("styled", "1")
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/snapshot?"+q.Encode(), nil)
	resp, err := n.hostClient(in).Do(req)
	if err != nil {
		return nil, proto.Errf(proto.CodeUnavailable, "host unreachable: %v", err)
	}
	defer resp.Body.Close()
	var snap proto.Snapshot
	if err := json.NewDecoder(resp.Body).Decode(&snap); err != nil {
		return nil, proto.Errf(proto.CodeInternal, "decode snapshot: %v", err)
	}
	return &snap, nil
}

// inject sends input to the host or tmux pane.
func (n *Node) inject(ctx context.Context, in *inst, req proto.InputRequest) (bool, *proto.Error) {
	if !in.Has(proto.CapInput) {
		return false, proto.Errf(proto.CodeUnsupported, "instance %s is read-only (attach level %s)", in.ID, in.AttachLevel)
	}
	if in.State.Status == state.Stopped {
		return false, proto.Errf(proto.CodeUnsupported, "instance %s has stopped", in.ID)
	}
	if in.tmuxTarget != "" {
		if err := sendTmuxInput(ctx, in.tmuxTarget, req); err != nil {
			return false, proto.Errf(proto.CodeUnavailable, "tmux send-keys: %v", err)
		}
		return false, nil
	}
	if in.sock == "" {
		return false, proto.Errf(proto.CodeUnsupported, "instance %s is read-only (attach level %s)", in.ID, in.AttachLevel)
	}
	b, _ := json.Marshal(req)
	hreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/input", bytes.NewReader(b))
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := n.hostClient(in).Do(hreq)
	if err != nil {
		return false, proto.Errf(proto.CodeUnavailable, "host unreachable: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var r struct {
		Queued bool   `json:"queued"`
		Error  string `json:"error"`
	}
	_ = json.Unmarshal(body, &r)
	switch {
	case resp.StatusCode == http.StatusConflict:
		return r.Queued, proto.Errf(proto.CodeBusy, "the local user is typing; try again (or use force)")
	case resp.StatusCode >= 300:
		return false, proto.Errf(proto.CodeInternal, "host: %s", r.Error)
	}
	return r.Queued, nil
}

// Act performs a verb on an instance with authorisation, concurrency
// control and auditing.
func (n *Node) Act(ctx context.Context, c Caller, verb string, p proto.SendParams) (*proto.ActionResult, *proto.Error) {
	in, perr := n.Resolve(p.ID)
	if perr != nil {
		return nil, perr
	}
	res, perr := n.act(ctx, c, in, verb, p)
	entry := auditEntry(c, verb, in.ID, p)
	if perr != nil {
		entry.Result, entry.Error = "error", perr.Message
	} else {
		entry.Result = "ok"
	}
	if err := n.st.Audit(entry); err != nil {
		n.log.Warn("audit", "err", err)
	}
	return res, perr
}

func auditEntry(c Caller, verb, target string, p proto.SendParams) proto.AuditEntry {
	e := proto.AuditEntry{CertID: c.CertID, Verb: verb, Target: target, At: time.Now()}
	if verb == "send" {
		e.Args = fmt.Sprintf("%d chars", len([]rune(p.Text)))
	}
	return e
}

var verbScope = map[string]string{
	"send":      ScopeInput,
	"continue":  ScopeInput,
	"approve":   ScopeApprove,
	"deny":      ScopeApprove,
	"interrupt": ScopeInterrupt,
}

func (n *Node) act(ctx context.Context, c Caller, in *inst, verb string, p proto.SendParams) (*proto.ActionResult, *proto.Error) {
	scope, ok := verbScope[verb]
	if !ok {
		return nil, proto.Errf(proto.CodeMethodNotFound, "unknown action %q", verb)
	}
	if !c.Allows(scope) {
		return nil, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope %q", c.CertID, scope)
	}
	if verb == "interrupt" && !p.Confirm {
		return nil, proto.Errf(proto.CodeConfirm, "interrupt is dangerous: pass confirm=true")
	}

	// One action at a time per instance; the second of two concurrent
	// approvals sees the updated state and gets "already handled".
	in.actMu.Lock()
	defer in.actMu.Unlock()

	n.mu.Lock()
	cur := in.State
	pack := in.pack
	n.mu.Unlock()
	if p.Rev != 0 && p.Rev != cur.Rev {
		return nil, proto.Errf(proto.CodeAlreadyHandled, "state changed (rev %d → %d, now %s); refresh and retry", p.Rev, cur.Rev, cur.Status)
	}
	if (verb == "approve" || verb == "deny") && cur.Status != state.WaitingApproval {
		return nil, proto.Errf(proto.CodeAlreadyHandled, "nothing to %s: instance is %s", verb, cur.Status)
	}

	if in.dshBaseURL != "" {
		if verb == "send" && p.Text == "" {
			return nil, proto.Errf(proto.CodeInvalidParams, "empty text")
		}
		if err := dshAct(ctx, in.dshBaseURL, in.dshSessionID, verb, p.Text); err != nil {
			return nil, proto.Errf(proto.CodeUnavailable, "%v", err)
		}
		switch verb {
		case "approve", "deny", "send", "continue":
			n.apply(in.ID, state.Report{Status: state.Running, Source: state.SrcAPI, Reason: verb + " by " + c.CertID, At: time.Now()}, "")
		}
		return &proto.ActionResult{OK: true, Instance: in.ID, Verb: verb}, nil
	}
	if in.guiWin != nil {
		if perr := n.guiAct(ctx, in, pack, verb, p); perr != nil {
			return nil, perr
		}
		switch verb {
		case "approve", "deny", "send", "continue":
			n.apply(in.ID, state.Report{Status: state.Running, Source: state.SrcAPI, Reason: "gui " + verb + " by " + c.CertID, At: time.Now()}, "")
		}
		return &proto.ActionResult{OK: true, Instance: in.ID, Verb: verb}, nil
	}
	if in.browserTabID != "" {
		if verb == "send" && p.Text == "" {
			return nil, proto.Errf(proto.CodeInvalidParams, "empty text")
		}
		n.enqueueBrowserCommand(in.browserTabID, verb, p.Text)
		switch verb {
		case "approve", "deny", "send", "continue":
			n.apply(in.ID, state.Report{Status: state.Running, Source: state.SrcAPI, Reason: "browser " + verb + " by " + c.CertID, At: time.Now()}, "")
		}
		return &proto.ActionResult{OK: true, Instance: in.ID, Verb: verb, Queued: true}, nil
	}

	var req proto.InputRequest
	switch verb {
	case "send":
		if p.Text == "" {
			return nil, proto.Errf(proto.CodeInvalidParams, "empty text")
		}
		submit := p.Submit == nil || *p.Submit
		req = proto.InputRequest{Text: p.Text, Submit: submit}
	default:
		a, ok := packAction(pack, verb)
		if !ok {
			return nil, proto.Errf(proto.CodeUnsupported, "adapter %s defines no %q action", pack.ID, verb)
		}
		req = proto.InputRequest{Text: a.Text, Keys: a.Keys, Submit: a.Submit}
	}
	req.Force = p.Force
	queued, perr := n.inject(ctx, in, req)
	if perr != nil {
		return nil, perr
	}

	// Reflect the action immediately so concurrent controllers see it; the
	// hold window keeps a stale screen frame from undoing it.
	switch verb {
	case "approve", "deny", "send", "continue":
		n.apply(in.ID, state.Report{Status: state.Running, Source: state.SrcAPI, Reason: verb + " by " + c.CertID, At: time.Now()}, "")
	}
	return &proto.ActionResult{OK: true, Instance: in.ID, Verb: verb, Queued: queued}, nil
}

func packAction(p *rulepack.Pack, verb string) (rulepack.Action, bool) {
	if p == nil {
		return rulepack.Action{}, false
	}
	return p.Action(verb)
}
