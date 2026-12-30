package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "s.db"), filepath.Join(dir, "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	now := time.Now()
	s.AddHistory("i1", state.Report{Status: state.Running, Source: state.SrcScreen, At: now})
	s.AddHistory("i1", state.Report{Status: state.WaitingApproval, Source: state.SrcHook, At: now.Add(time.Second)})
	h, err := s.History("i1", 10)
	if err != nil || len(h) != 2 || h[0].Status != state.WaitingApproval {
		t.Fatalf("history = %+v, %v", h, err)
	}

	if err := s.Audit(proto.AuditEntry{CertID: "local", Verb: "approve", Target: "i1", Result: "ok"}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.AuditQuery(10)
	if len(a) != 1 || a[0].Verb != "approve" {
		t.Fatalf("audit = %+v", a)
	}
	if _, err := s.db.Exec(`DELETE FROM audit`); err == nil {
		t.Fatal("audit must be append-only")
	}

	in := &proto.Instance{ID: "i1", Harness: "claude"}
	if err := s.SaveInstance(in); err != nil {
		t.Fatal(err)
	}
	ins, _ := s.LoadInstances(now.Add(-time.Minute))
	if len(ins) != 1 || ins[0].Harness != "claude" {
		t.Fatalf("instances = %+v", ins)
	}
}
