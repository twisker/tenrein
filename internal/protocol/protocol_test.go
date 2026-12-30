package protocol

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestACPAdapterEventsAndDecisions(t *testing.T) {
	a, err := New(ModeACP)
	if err != nil {
		t.Fatal(err)
	}

	evs, ok := a.ParseLine([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"tool_call","title":"Run go test","status":"in_progress"}}}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.Running || !strings.Contains(evs[0].Summary, "Run go test") {
		t.Fatalf("unexpected tool_call events: %+v", evs)
	}

	evs, ok = a.ParseLine([]byte(`{"jsonrpc":"2.0","id":42,"method":"session/request_permission","params":{"toolCall":{"title":"Bash: rm -rf tmp/"}}}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.WaitingApproval || evs[0].PendingPermID != "42" {
		t.Fatalf("unexpected permission events: %+v", evs)
	}

	dec, err := a.FormatDecision("42", true)
	if err != nil || !strings.Contains(string(dec), `"id":42`) || !strings.Contains(string(dec), `"allow_once"`) {
		t.Fatalf("bad ACP decision: %v %s", err, dec)
	}

	evs, ok = a.ParseLine([]byte(`{"jsonrpc":"2.0","id":1,"result":{"stopReason":"end_turn"}}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.IdleDone {
		t.Fatalf("unexpected end_turn: %+v", evs)
	}

	prompt, err := a.FormatPrompt("fix lint")
	if err != nil || !strings.Contains(string(prompt), `"session/prompt"`) || !strings.Contains(string(prompt), `"fix lint"`) {
		t.Fatalf("bad ACP prompt: %v %s", err, prompt)
	}
}

func TestClaudeAndCodexJSONAdapters(t *testing.T) {
	ca, _ := New(ModeClaudeJSON)
	evs, ok := ca.ParseLine([]byte(`{"type":"control_request","request_id":"req-9","request":{"subtype":"can_use_tool","tool_name":"Bash"}}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.WaitingApproval || evs[0].PendingPermID != "req-9" {
		t.Fatalf("claude control_request: %+v", evs)
	}
	dec, err := ca.FormatDecision("req-9", false)
	if err != nil || !strings.Contains(string(dec), `"behavior":"deny"`) {
		t.Fatalf("claude deny: %v %s", err, dec)
	}
	evs, ok = ca.ParseLine([]byte(`{"type":"result","subtype":"error","is_error":true,"result":"API rate limit exceeded (429)"}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.BlockedQuota {
		t.Fatalf("claude quota: %+v", evs)
	}

	xa, _ := New(ModeCodexJSON)
	evs, ok = xa.ParseLine([]byte(`{"type":"item.approval_required","id":"ap-3","command":"git push"}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.WaitingApproval || evs[0].PendingPermID != "ap-3" {
		t.Fatalf("codex approval: %+v", evs)
	}
	evs, ok = xa.ParseLine([]byte(`{"type":"turn.completed"}`))
	if !ok || len(evs) != 1 || evs[0].Status != state.IdleDone {
		t.Fatalf("codex done: %+v", evs)
	}
}

func TestRunHostedACPSubprocess(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh script test")
	}
	home, err := os.MkdirTemp("/tmp", "trn-acp-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	t.Setenv(paths.EnvHome, home)

	// Fake ACP agent: emits permission request, reads decision line, emits done, exits.
	script := filepath.Join(home, "fake-acp.sh")
	src := `#!/bin/sh
printf '%s\n' '{"jsonrpc":"2.0","id":7,"method":"session/request_permission","params":{"toolCall":{"title":"Deploy staging"}}}'
IFS= read -r line
printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"stopReason":"end_turn"}}'
sleep 0.2
`
	if err := os.WriteFile(script, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}

	done := make(chan int, 1)
	go func() {
		code, err := RunHosted(RunnerOptions{
			SessionID: "acp01",
			Name:      "fake-acp",
			Argv:      []string{script},
			Cwd:       home,
			Mode:      ModeACP,
		})
		if err != nil {
			t.Errorf("RunHosted: %v", err)
		}
		done <- code
	}()

	sock := paths.HostSocket("acp01")
	deadline := time.Now().Add(5 * time.Second)
	for !localipc.Alive(sock) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !localipc.Alive(sock) {
		t.Fatal("host socket did not come up")
	}

	c := localipc.Client(sock, 3*time.Second)
	// Wait briefly for permission request line to be read into snapshot.
	time.Sleep(150 * time.Millisecond)
	resp, err := c.Get("http://unix/snapshot")
	if err != nil {
		t.Fatal(err)
	}
	var snap proto.Snapshot
	_ = json.NewDecoder(resp.Body).Decode(&snap)
	resp.Body.Close()
	if !strings.Contains(snap.Screen, "Deploy staging") {
		t.Fatalf("expected permission prompt in snapshot, got: %q", snap.Screen)
	}

	// Send approval decision via /input -> fake-acp finishes cleanly.
	body, _ := json.Marshal(proto.InputRequest{Text: "y", Submit: true})
	resp, err = c.Post("http://unix/input", "application/json", bytes.NewReader(body))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("POST /input: err=%v resp=%v", err, resp)
	}
	resp.Body.Close()

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ACP subprocess did not exit after approval")
	}
}
