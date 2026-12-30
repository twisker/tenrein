//go:build !windows

package node

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/twisker/tenrein/internal/gui"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

const fakeGUIHelper = `#!/bin/sh
while IFS= read -r line; do
  case "$line" in
    *'"list_windows"'*)
      printf '%s\n' '{"id":1,"result":[{"window_id":"9001","pid":4242,"process":"Antigravity","app_id":"com.google.antigravity","title":"Antigravity — proj-z"}]}'
      ;;
    *'"ax_text"'*)
      printf '%s\n' '{"id":2,"result":{"text":"Running tests\nWaiting for your approval\nAllow command"}}'
      ;;
    *'"screenshot"'*)
      printf '%s\n' '{"id":3,"result":{"mime":"image/png","data_base64":"iVBORw0KGgo=","width":800,"height":600}}'
      ;;
    *'"click_button"'*)
      printf '%s\n' '{"id":4,"result":{"ok":true,"method":"ax","label":"Allow"}}'
      ;;
    *'"type_text"'*)
      printf '%s\n' '{"id":5,"result":{"ok":true}}'
      ;;
    *'"press_key"'*)
      printf '%s\n' '{"id":6,"result":{"ok":true}}'
      ;;
    *'"permissions"'*)
      printf '%s\n' '{"id":7,"result":{"os":"darwin","accessibility":true,"screen_recording":true,"notes":[]}}'
      ;;
  esac
done
`

func TestNodeGUIDiscoverySnapshotAndInteractiveS7(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "tenrein-gui-helper")
	if err := os.WriteFile(helper, []byte(fakeGUIHelper), 0o755); err != nil {
		t.Fatal(err)
	}
	hc := gui.NewClient(helper)
	defer hc.Close()

	n := newTestNode(t)
	n.mu.Lock()
	n.guiHelper = hc
	n.mu.Unlock()

	n.pollGUI(context.Background(), hc, nil)
	list := n.List()
	if len(list) != 1 {
		t.Fatalf("gui instances = %d", len(list))
	}
	in := list[0]
	if in.Kind != proto.KindGUI || in.AttachLevel != proto.AttachGUI || in.Adapter != "antigravity-gui" || in.State.Status != state.WaitingApproval {
		t.Fatalf("gui instance = %+v", in)
	}
	if !in.Has(proto.CapApprove) || !in.Has(proto.CapInput) {
		t.Fatalf("v0.4 GUI instance should have interactive caps: %v", in.Capabilities)
	}

	instObj, _ := n.Resolve(in.ID)
	snap, perr := n.Snapshot(context.Background(), instObj, 0, false)
	if perr != nil || snap.ImageMIME != "image/png" || snap.ImageBase64 != "iVBORw0KGgo=" {
		t.Fatalf("gui snapshot = %+v, %v", snap, perr)
	}

	// Scenario S7: remote approve and send message on GUI harness!
	owner := Caller{CertID: "local", Scopes: []string{ScopeAdmin}}
	if _, perr := n.Act(context.Background(), owner, "approve", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}}); perr != nil {
		t.Fatalf("gui approve: %v", perr)
	}
	if st := n.List()[0].State.Status; st != state.Running {
		t.Fatalf("after gui approve status = %s, want RUNNING", st)
	}
	if _, perr := n.Act(context.Background(), owner, "send", proto.SendParams{IDParams: proto.IDParams{ID: in.ID}, Text: "continue with tests"}); perr != nil {
		t.Fatalf("gui send: %v", perr)
	}
}
