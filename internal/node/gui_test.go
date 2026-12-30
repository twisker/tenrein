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
    *'"permissions"'*)
      printf '%s\n' '{"id":4,"result":{"os":"darwin","accessibility":true,"screen_recording":true,"notes":[]}}'
      ;;
  esac
done
`

func TestNodeGUIDiscoveryAndSnapshot(t *testing.T) {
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
	if in.Has(proto.CapInput) {
		t.Fatal("v0.3 GUI instance must be read-only")
	}

	instObj, _ := n.Resolve(in.ID)
	snap, perr := n.Snapshot(context.Background(), instObj, 0, false)
	if perr != nil || snap.ImageMIME != "image/png" || snap.ImageBase64 != "iVBORw0KGgo=" {
		t.Fatalf("gui snapshot = %+v, %v", snap, perr)
	}
}
