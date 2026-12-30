// Package node implements the per-machine daemon (`tenrein node run`): it
// discovers host sessions, ingests hooks, fuses state signals, persists
// history, sends notifications and serves the control API (PRD §6.1).
package node

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twisker/tenrein/internal/account"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/gui"
	"github.com/twisker/tenrein/internal/lights"
	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/notify"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/state"
	"github.com/twisker/tenrein/internal/store"
	"github.com/twisker/tenrein/internal/version"
)

// Retention of finished instances in the live list.
const (
	stoppedRetention  = 30 * time.Minute
	hookOnlyIdleLimit = 12 * time.Hour
)

type inst struct {
	proto.Instance
	fuser          *state.Fuser
	pack           *rulepack.Pack
	sock           string // host socket ("" for hook-only / tmux / dsh)
	tmuxTarget     string // non-empty for tmux-attached panes (FR-ADP-05)
	dshBaseURL     string // non-empty for DeepSeek Harness local API (FR-ADP-04)
	dshSessionID   string
	guiWin         *gui.Window // non-empty for GUI windows (FR-GUI-*)
	guiAXText      string
	browserTabID   string // non-empty for browser-extension tabs (FR-GUI-08)
	browserURL     string
	browserSnippet string
	lastEvent      time.Time
	stoppedAt      time.Time
	actMu          sync.Mutex // serialises actions (FR-ACT-10)
}

// Node is the daemon.
type Node struct {
	cfg    *config.Config
	log    *slog.Logger
	reg    *rulepack.Registry
	st     *store.Store
	accts  *account.Store
	ntf    *notify.Notifier
	lights *lights.Hub
	info   proto.NodeInfo
	mesh   *meshState

	mu          sync.Mutex
	guiHelper   *gui.Client
	insts       map[string]*inst
	watching    map[string]bool
	pending     map[string][]proto.HookEvent // hooks that arrived before the host hello
	subs        map[chan proto.InstanceEvent]struct{}
	browserCmds []BrowserCommand
}

// New creates a node using the default paths.
func New(cfg *config.Config, log *slog.Logger) (*Node, error) {
	if err := paths.EnsureRuntime(); err != nil {
		return nil, err
	}
	st, err := store.Open(paths.StateDB(), paths.AuditLog())
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	accts, err := account.Open(paths.AccountsFile())
	if err != nil {
		log.Warn("open accounts", "err", err)
	}
	n := &Node{
		cfg:      cfg,
		log:      log,
		reg:      rulepack.NewRegistry(paths.Adapters()),
		st:       st,
		accts:    accts,
		ntf:      notify.New(cfg.Notify, log),
		lights:   lights.NewHub(cfg.Node.Name, cfg.Lights, log),
		insts:    map[string]*inst{},
		watching: map[string]bool{},
		pending:  map[string][]proto.HookEvent{},
		subs:     map[chan proto.InstanceEvent]struct{}{},
	}
	for _, e := range n.reg.Errors() {
		log.Warn("rule pack", "err", e)
	}
	n.info = proto.NodeInfo{
		ID: nodeID(), Name: cfg.Node.Name, OS: runtime.GOOS, Arch: runtime.GOARCH,
		Version: version.Version, Protocol: version.ProtocolVersion, StartedAt: time.Now(),
	}
	n.loadMesh()
	return n, nil
}

// nodeID returns a stable random node id. In M2 this becomes the node
// public-key fingerprint.
func nodeID() string {
	p := filepath.Join(paths.Root(), "node.id")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b))
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	_ = os.WriteFile(p, []byte(id+"\n"), 0o600)
	return id
}

// Info returns node info.
func (n *Node) Info() proto.NodeInfo { return n.info }

// Run serves the local API and background loops until ctx is cancelled.
func (n *Node) Run(ctx context.Context) error {
	defer n.st.Close()
	l, err := localipc.Listen(paths.NodeSocket())
	if err != nil {
		return fmt.Errorf("node socket: %w (is another node running?)", err)
	}
	defer os.Remove(paths.NodeSocket())
	n.log.Info("node started", "name", n.info.Name, "id", n.info.ID, "sock", paths.NodeSocket(), "mesh", n.MeshEnabled())

	if n.mesh != nil {
		if err := n.StartMTLS(ctx, nil); err != nil {
			n.log.Warn("mTLS listener unavailable; running local-only", "err", err)
		} else {
			go n.rosterSyncLoop(ctx)
		}
	}

	go n.discoverLoop(ctx)
	go n.tmuxLoop(ctx)
	go n.dshLoop(ctx)
	go n.guiLoop(ctx)
	go n.serveBrowserBridge(ctx)
	go n.sweepLoop(ctx)
	if n.cfg.Lights.Listen != "" {
		go func() {
			if err := n.lights.ServeLAN(ctx); err != nil {
				n.log.Warn("lights listener", "err", err)
			}
		}()
	}
	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-t.C:
				n.tickFusers(now)
			}
		}
	}()
	return localipc.Serve(ctx, l, n.Handler(Caller{CertID: "local", Scopes: []string{ScopeAdmin}}))
}

// ---- instance registry ----

func (n *Node) get(id string) *inst {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.insts[id]
}

// List returns all instances sorted "needs me" first (FR-TUI-02).
func (n *Node) List() []proto.Instance {
	n.mu.Lock()
	out := make([]proto.Instance, 0, len(n.insts))
	for _, in := range n.insts {
		out = append(out, in.Instance)
	}
	n.mu.Unlock()
	SortInstances(out)
	return out
}

// SortInstances orders by urgency, then most recent state change.
func SortInstances(xs []proto.Instance) {
	sort.SliceStable(xs, func(i, j int) bool {
		ui, uj := xs[i].State.Status.Urgency(), xs[j].State.Status.Urgency()
		if ui != uj {
			return ui < uj
		}
		if !xs[i].State.Since.Equal(xs[j].State.Since) {
			return xs[i].State.Since.After(xs[j].State.Since)
		}
		return xs[i].ID < xs[j].ID
	})
}

var errNotFound = errors.New("not found")

// Resolve finds an instance by id, id prefix, or fuzzy display name such as
// "node/codex@proj", "codex@proj" or "proj" (FR-CLI-02).
func (n *Node) Resolve(q string) (*inst, *proto.Error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return resolveIn(n.insts, q)
}

func resolveIn(m map[string]*inst, q string) (*inst, *proto.Error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, proto.Errf(proto.CodeInvalidParams, "missing instance id")
	}
	if in, ok := m[q]; ok {
		return in, nil
	}
	lq := strings.ToLower(q)
	var exact, prefix, fuzzy []*inst
	for _, in := range m {
		name := strings.ToLower(in.DisplayName())
		short := strings.ToLower(in.Harness + "@" + in.Project)
		switch {
		case name == lq || short == lq:
			exact = append(exact, in)
		case strings.HasPrefix(strings.ToLower(in.ID), lq):
			prefix = append(prefix, in)
		case strings.Contains(name, lq):
			fuzzy = append(fuzzy, in)
		}
	}
	for _, set := range [][]*inst{exact, prefix, fuzzy} {
		if len(set) == 0 {
			continue
		}
		if len(set) == 1 {
			return set[0], nil
		}
		// Prefer the single live candidate when the rest are stopped.
		var live []*inst
		for _, in := range set {
			if in.State.Status != state.Stopped {
				live = append(live, in)
			}
		}
		if len(live) == 1 {
			return live[0], nil
		}
		var names []string
		for _, in := range set {
			names = append(names, in.ID+" ("+in.DisplayName()+")")
		}
		sort.Strings(names)
		e := proto.Errf(proto.CodeAmbiguous, "%q matches %d instances", q, len(set))
		e.Data = names
		return nil, e
	}
	return nil, proto.Errf(proto.CodeNotFound, "no instance matches %q", q)
}

// upsert inserts or updates an instance under lock via fn and publishes it.
func (n *Node) upsert(id string, create func() *inst, fn func(*inst)) *inst {
	n.mu.Lock()
	in, ok := n.insts[id]
	if !ok {
		if create == nil {
			n.mu.Unlock()
			return nil
		}
		in = create()
		n.insts[id] = in
	}
	if fn != nil {
		fn(in)
	}
	snap := in.Instance
	n.mu.Unlock()
	n.publish(proto.InstanceEvent{Type: "upsert", Instance: &snap})
	return in
}

// apply feeds a state report into an instance's fuser and handles the
// consequences of a change: history, notification, subscribers.
func (n *Node) apply(id string, r state.Report, summary string) {
	n.observe(id, summary, func(f *state.Fuser) (state.Report, bool) {
		if r.Status == state.Unknown {
			return state.Report{}, false
		}
		return f.Observe(r)
	})
}

// tickFusers applies reports deferred by the fusion hold window.
func (n *Node) tickFusers(now time.Time) {
	n.mu.Lock()
	ids := make([]string, 0, len(n.insts))
	for id := range n.insts {
		ids = append(ids, id)
	}
	n.mu.Unlock()
	for _, id := range ids {
		n.observe(id, "", func(f *state.Fuser) (state.Report, bool) { return f.Tick(now) })
	}
}

func (n *Node) observe(id, summary string, step func(*state.Fuser) (state.Report, bool)) {
	var (
		changed bool
		ev      notify.Event
		snap    proto.Instance
		eff     state.Report
	)
	n.mu.Lock()
	in, ok := n.insts[id]
	if !ok {
		n.mu.Unlock()
		return
	}
	if summary != "" {
		in.State.Summary = summary
		in.lastEvent = time.Now()
	}
	eff, changed = step(in.fuser)
	_, rev := in.fuser.Current()
	if changed {
		in.lastEvent = time.Now()
		in.State.Status = eff.Status
		in.State.Source = eff.Source
		in.State.Reason = eff.Reason
		in.State.Since = eff.At
		in.State.Extract = eff.Extract
		in.State.Rev = rev
		if eff.Status == state.Stopped {
			in.stoppedAt = time.Now()
		}
		abnormal := eff.Status == state.Stopped && (in.ExitCode == nil || *in.ExitCode != 0)
		ev = notify.Event{Node: n.info.Name, Instance: in.ID, Name: in.DisplayName(), Status: eff.Status,
			Abnormal: abnormal, Reason: eff.Reason, Summary: in.State.Summary}
	}
	snap = in.Instance
	n.mu.Unlock()

	if changed {
		if n.lights != nil {
			n.lights.Update(n.info.Name, n.List())
		}
		if eff.Status == state.BlockedQuota && n.accts != nil && snap.Account != "" {
			n.accts.RecordQuotaBlock(snap.Adapter, snap.Account, eff.Extract["reset_at"])
		}
		if err := n.st.AddHistory(id, eff); err != nil {
			n.log.Warn("history", "err", err)
		}
		_ = n.st.SaveInstance(&snap)
		n.ntf.Notify(ev)
		n.log.Info("state", "id", id, "name", snap.DisplayName(), "status", snap.State.Status, "source", snap.State.Source, "reason", snap.State.Reason)
	}
	if changed || summary != "" {
		n.publish(proto.InstanceEvent{Type: "upsert", Instance: &snap})
	}
}

func (n *Node) remove(id string) {
	n.mu.Lock()
	delete(n.insts, id)
	n.mu.Unlock()
	n.publish(proto.InstanceEvent{Type: "remove", ID: id})
}

// ---- subscriptions ----

func (n *Node) subscribe() chan proto.InstanceEvent {
	ch := make(chan proto.InstanceEvent, 256)
	n.mu.Lock()
	n.subs[ch] = struct{}{}
	n.mu.Unlock()
	return ch
}

func (n *Node) unsubscribe(ch chan proto.InstanceEvent) {
	n.mu.Lock()
	delete(n.subs, ch)
	n.mu.Unlock()
}

func (n *Node) publish(ev proto.InstanceEvent) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for ch := range n.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// sweepLoop drops finished instances and prunes history.
func (n *Node) sweepLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	keep := time.Duration(n.cfg.Node.HistoryDays) * 24 * time.Hour
	_ = n.st.Prune(keep)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		var drop []string
		var stale []string
		var stalled []string
		stallDur := time.Duration(n.cfg.Node.StallMinutes) * time.Minute
		n.mu.Lock()
		for id, in := range n.insts {
			switch {
			case in.State.Status == state.Stopped && now.Sub(in.stoppedAt) > stoppedRetention:
				drop = append(drop, id)
			case in.sock == "" && in.tmuxTarget == "" && in.dshBaseURL == "" && in.guiWin == nil && now.Sub(in.lastEvent) > hookOnlyIdleLimit:
				drop = append(drop, id)
			case in.sock == "" && in.tmuxTarget == "" && in.dshBaseURL == "" && in.guiWin == nil && in.PID > 1 && !processAlive(in.PID) && in.State.Status != state.Stopped:
				stale = append(stale, id)
			case stallDur > 0 && in.State.Status == state.Running && !in.lastEvent.IsZero() && now.Sub(in.lastEvent) >= stallDur:
				stalled = append(stalled, id)
			}
		}
		n.mu.Unlock()
		for _, id := range stale {
			n.apply(id, state.Report{Status: state.Stopped, Source: state.SrcProcess, Reason: "process gone", At: now}, "")
		}
		for _, id := range stalled {
			n.apply(id, state.Report{Status: state.Stalled, Source: state.SrcTimer, Reason: fmt.Sprintf("no activity for %dm", n.cfg.Node.StallMinutes), At: now}, "")
		}
		for _, id := range drop {
			n.remove(id)
		}
		if now.Minute() == 0 {
			_ = n.st.Prune(keep)
		}
	}
}
