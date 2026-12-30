package node

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestDSHLocalAPIAdapter(t *testing.T) {
	var mu sync.Mutex
	curStatus := "waiting_approval"
	var lastMsg string
	approved := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sessions": []map[string]any{
					{"id": "sess-12345678", "title": "api-refactor", "cwd": "/work/api", "status": curStatus, "model": "deepseek-v4", "summary": "edit main.go"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/sessions/sess-12345678/messages":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"role": "assistant", "content": "Ready to apply diff?"},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions/sess-12345678/approve":
			approved = true
			curStatus = "running"
			w.WriteHeader(200)
		case r.Method == http.MethodPost && r.URL.Path == "/api/sessions/sess-12345678/messages":
			var m map[string]string
			_ = json.NewDecoder(r.Body).Decode(&m)
			lastMsg = m["content"]
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	n := newTestNode(t)
	hc := &http.Client{Timeout: time.Second}
	n.pollDSH(context.Background(), hc, srv.URL)

	list := n.List()
	if len(list) != 1 {
		t.Fatalf("instances = %d", len(list))
	}
	in := list[0]
	if in.Harness != "dsh" || in.Kind != proto.KindWeb || in.AttachLevel != proto.AttachAPI || in.State.Status != state.WaitingApproval {
		t.Fatalf("dsh instance = %+v", in)
	}

	// Snapshot reads /messages.
	instObj, _ := n.Resolve(in.ID)
	snap, perr := n.Snapshot(context.Background(), instObj, 20, false)
	if perr != nil || !strings.Contains(snap.Screen, "Ready to apply diff?") {
		t.Fatalf("snap = %+v, %v", snap, perr)
	}

	owner := Caller{CertID: "local", Scopes: []string{ScopeAdmin}}
	if _, perr := n.Act(context.Background(), owner, "approve", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}}); perr != nil {
		t.Fatalf("approve: %v", perr)
	}
	if _, perr := n.Act(context.Background(), owner, "send", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}, Text: "add tests"}); perr != nil {
		t.Fatalf("send: %v", perr)
	}

	mu.Lock()
	if !approved || lastMsg != "add tests" {
		mu.Unlock()
		t.Fatalf("approved=%v lastMsg=%q", approved, lastMsg)
	}
	mu.Unlock()

	// Closing server marks dsh instance STOPPED on next poll.
	srv.Close()
	n.pollDSH(context.Background(), hc, srv.URL)
	if st := n.List()[0].State.Status; st != state.Stopped {
		t.Fatalf("after server close status = %s, want STOPPED", st)
	}
}
