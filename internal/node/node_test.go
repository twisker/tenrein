package node

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func newTestNode(t *testing.T) *Node {
	t.Helper()
	dir, err := os.MkdirTemp("", "trn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("TENREIN_HOME", dir)
	cfg := &config.Config{}
	cfg.Node.Name = "mac"
	cfg.Defaults()
	n, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.st.Close() })
	return n
}

func TestHookOnlyInstance(t *testing.T) {
	n := newTestNode(t)
	sub := n.subscribe()
	defer n.unsubscribe(sub)

	n.IngestHook(proto.HookEvent{Harness: "claude", Event: "UserPromptSubmit", HarnessSID: "abc", Cwd: "/work/proj-x"})
	n.IngestHook(proto.HookEvent{Harness: "claude", Event: "Notification", Subtype: "permission_prompt", HarnessSID: "abc", Cwd: "/work/proj-x", Message: "Claude needs your permission to use Bash"})

	list := n.List()
	if len(list) != 1 {
		t.Fatalf("instances = %d", len(list))
	}
	in := list[0]
	if in.State.Status != state.WaitingApproval || in.AttachLevel != proto.AttachHook || in.Project != "proj-x" {
		t.Fatalf("instance = %+v", in)
	}
	if in.State.Summary != "Claude needs your permission to use Bash" {
		t.Fatalf("summary = %q", in.State.Summary)
	}
	if in.Has(proto.CapInput) {
		t.Fatal("hook-only instance must be read-only")
	}
	// Ignored events don't change state.
	n.IngestHook(proto.HookEvent{Harness: "claude", Event: "SubagentStop", HarnessSID: "abc"})
	if n.List()[0].State.Status != state.WaitingApproval {
		t.Fatal("ignored event changed state")
	}

	h, _ := n.st.History(in.ID, 10)
	if len(h) != 2 {
		t.Fatalf("history = %d entries", len(h))
	}
	select {
	case ev := <-sub:
		if ev.Type != "upsert" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no event published")
	}

	// Actions on read-only instances are rejected and audited.
	_, perr := n.Act(context.Background(), Caller{CertID: "local", Scopes: []string{ScopeAdmin}}, "approve", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}})
	if perr == nil || perr.Code != proto.CodeUnsupported {
		t.Fatalf("approve on read-only: %v", perr)
	}
	a, _ := n.st.AuditQuery(10)
	if len(a) != 1 || a[0].Result != "error" {
		t.Fatalf("audit = %+v", a)
	}
}

func TestActGuards(t *testing.T) {
	n := newTestNode(t)
	n.IngestHook(proto.HookEvent{Harness: "codex", Event: "agent-turn-complete", HarnessSID: "t1", Cwd: "/w/api"})
	id := n.List()[0].ID
	owner := Caller{CertID: "local", Scopes: []string{ScopeAdmin}}
	reader := Caller{CertID: "phone", Scopes: []string{ScopeRead}}

	if _, e := n.Act(context.Background(), reader, "send", proto.SendParams{IDParams: proto.IDParams{ID: id}, Text: "hi"}); e == nil || e.Code != proto.CodeForbidden {
		t.Fatalf("scope check: %v", e)
	}
	if _, e := n.Act(context.Background(), owner, "interrupt", proto.SendParams{IDParams: proto.IDParams{ID: id}}); e == nil || e.Code != proto.CodeConfirm {
		t.Fatalf("interrupt without confirm: %v", e)
	}
	if _, e := n.Act(context.Background(), owner, "approve", proto.SendParams{IDParams: proto.IDParams{ID: id}}); e == nil || e.Code != proto.CodeAlreadyHandled {
		t.Fatalf("approve when idle: %v", e)
	}
	if _, e := n.Act(context.Background(), owner, "approve", proto.SendParams{IDParams: proto.IDParams{ID: id, Rev: 99}}); e == nil || e.Code != proto.CodeAlreadyHandled {
		t.Fatalf("stale rev: %v", e)
	}
}

func TestResolve(t *testing.T) {
	mk := func(id, harness, project string, st state.Status) *inst {
		return &inst{Instance: proto.Instance{ID: id, NodeName: "B", Harness: harness, Project: project, State: proto.StateInfo{Status: st}}}
	}
	m := map[string]*inst{
		"a1b2c3d4": mk("a1b2c3d4", "codex", "proj-x", state.Running),
		"a1ff0000": mk("a1ff0000", "claude", "proj-x", state.Running),
		"99999999": mk("99999999", "claude", "web", state.Stopped),
		"88888888": mk("88888888", "claude", "web", state.IdleDone),
	}
	cases := map[string]string{
		"B/codex@proj-x": "a1b2c3d4",
		"codex@proj-x":   "a1b2c3d4",
		"a1b2":           "a1b2c3d4",
		"claude@web":     "88888888", // single live candidate wins
	}
	for q, want := range cases {
		in, e := resolveIn(m, q)
		if e != nil || in.ID != want {
			t.Errorf("resolve %q = %v, %v; want %s", q, in, e, want)
		}
	}
	if _, e := resolveIn(m, "a1"); e == nil || e.Code != proto.CodeAmbiguous {
		t.Errorf("a1 should be ambiguous: %v", e)
	}
	if _, e := resolveIn(m, "nope"); e == nil || e.Code != proto.CodeNotFound {
		t.Errorf("nope: %v", e)
	}
}

func TestPendingHookBeforeHello(t *testing.T) {
	n := newTestNode(t)
	// Simulate a host whose socket exists but whose hello is not processed.
	n.mu.Lock()
	n.watching["s1"] = true
	n.mu.Unlock()
	n.IngestHook(proto.HookEvent{Harness: "claude", Event: "Notification", Subtype: "permission_prompt", SessionID: "s1"})
	if len(n.List()) != 0 {
		t.Fatal("hook should be buffered until hello")
	}
	info := proto.HostInfo{SessionID: "s1", Harness: "claude", Pack: "claude", Cwd: "/w/x", PID: 42, StartedAt: time.Now()}
	n.handleHostEvent("s1", "/nonexistent.sock", proto.HostEvent{Type: "hello", Info: &info,
		State: &state.Report{Status: state.Running, Source: state.SrcProcess, At: time.Now()}})
	list := n.List()
	if len(list) != 1 || list[0].State.Status != state.WaitingApproval || list[0].AttachLevel != proto.AttachHost {
		t.Fatalf("after hello: %+v", list)
	}
	code := 1
	n.handleHostEvent("s1", "", proto.HostEvent{Type: "exit", ExitCode: &code, At: time.Now()})
	if st := n.List()[0].State.Status; st != state.Stopped {
		t.Fatalf("after exit: %s", st)
	}
}
