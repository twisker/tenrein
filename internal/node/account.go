package node

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// ListAccounts returns profiles configured on this node (without transmitting
// any secret token — only profile names, local env dir paths, and quota status).
func (n *Node) ListAccounts(harness string) []proto.Profile {
	if n.accts == nil {
		return nil
	}
	list := n.accts.List(harness)
	for i := range list {
		list[i].NodeID = n.info.ID
		list[i].NodeName = n.info.Name
	}
	return list
}

// SwitchAccount performs an in-place account switch & session resume inside
// the existing host PTY (FR-ACCT-03, FR-ACT-08). Requires scope `account` and
// explicit confirmation (FR-SEC-07, FR-ACCT-05).
func (n *Node) SwitchAccount(ctx context.Context, c Caller, p proto.AccountSwitchParams) (*proto.ActionResult, *proto.Error) {
	if !c.Allows(ScopeAccount) {
		return nil, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope %q", c.CertID, ScopeAccount)
	}
	if !p.Confirm {
		return nil, proto.Errf(proto.CodeConfirm, "account switch requires explicit confirmation (confirm=true)")
	}
	in, perr := n.Resolve(p.ID)
	if perr != nil {
		return nil, perr
	}
	res, perr := n.switchAccount(ctx, c, in, p)
	entry := proto.AuditEntry{
		At:     time.Now(),
		CertID: c.CertID,
		Verb:   "account.switch",
		Target: in.ID,
		Args:   p.Profile,
		Result: "ok",
	}
	if perr != nil {
		entry.Result, entry.Error = "error", perr.Message
	}
	_ = n.st.Audit(entry)
	return res, perr
}

func (n *Node) switchAccount(ctx context.Context, c Caller, in *inst, p proto.AccountSwitchParams) (*proto.ActionResult, *proto.Error) {
	if in.sock == "" || !in.Has(proto.CapInput) {
		return nil, proto.Errf(proto.CodeUnsupported, "instance %s does not support in-place restart (attach level %s)", in.ID, in.AttachLevel)
	}
	if in.State.Status == state.Stopped {
		return nil, proto.Errf(proto.CodeUnsupported, "instance %s has stopped", in.ID)
	}
	if n.accts == nil {
		return nil, proto.Errf(proto.CodeInternal, "account store unavailable")
	}

	in.actMu.Lock()
	defer in.actMu.Unlock()

	n.mu.Lock()
	pack := in.pack
	curAcct := in.Account
	n.mu.Unlock()

	profName := p.Profile
	var prof proto.Profile
	var ok bool
	if profName == "" {
		prof, ok = n.accts.Recommend(pack.ID, curAcct)
		if !ok {
			return nil, proto.Errf(proto.CodeNotFound, "no alternative account profile for %s on node %s (add one with `tenrein account add %s --name <n>`)", pack.ID, n.info.Name, pack.ID)
		}
	} else {
		prof, ok = n.accts.Get(pack.ID, profName)
		if !ok {
			return nil, proto.Errf(proto.CodeNotFound, "account profile %s/%s not found on node %s", pack.ID, profName, n.info.Name)
		}
	}

	req := proto.RestartRequest{
		Env:     prof.Env,
		Args:    pack.Resume.Args,
		Account: prof.Name,
	}
	if cont, hasCont := packAction(pack, "continue"); hasCont {
		req.ContinueText = cont.Text
		req.ContinueKeys = cont.Keys
		req.ContinueSubmit = cont.Submit
		req.ContinueDelayMS = 1500
	}

	b, _ := json.Marshal(req)
	hreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix/restart", bytes.NewReader(b))
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := n.hostClient(in).Do(hreq)
	if err != nil {
		return nil, proto.Errf(proto.CodeUnavailable, "host unreachable: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var r struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &r)
		if r.Error == "" {
			r.Error = string(body)
		}
		return nil, proto.Errf(proto.CodeInternal, "restart failed: %s", r.Error)
	}

	n.upsert(in.ID, nil, func(x *inst) { x.Account = prof.Name })
	n.apply(in.ID, state.Report{
		Status: state.Running,
		Source: state.SrcAPI,
		Reason: "switched account to " + prof.Name + " by " + c.CertID,
		At:     time.Now(),
	}, "")
	return &proto.ActionResult{OK: true, Instance: in.ID, Verb: "account.switch"}, nil
}
