package node

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestBrowserBridgeHeartbeatSnapshotAndSend(t *testing.T) {
	t.Setenv(paths.EnvHome, t.TempDir())
	cfg := &config.Config{}
	cfg.Defaults()
	cfg.Browser.Listen = "off"
	n, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer n.st.Close()

	h := n.BrowserBridgeHandler("browser-secret-token-1234")

	// Unauthorized request rejected.
	req := httptest.NewRequest(http.MethodPost, "/v1/browser/heartbeat", strings.NewReader(`{"tabs":[]}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("unauth heartbeat = %d, want 401", rec.Code)
	}

	// Authorized heartbeat registers ChatGPT Web tab.
	hb := map[string]any{
		"tabs": []BrowserTabReport{{
			TabID:   "tab-99",
			Site:    "chatgpt-web",
			Title:   "Refactor auth flow",
			URL:     "https://chatgpt.com/c/abc",
			Status:  "WAITING_INPUT",
			Summary: "Ready for follow-up prompt",
			Snippet: "Assistant: Here is the refactored middleware...",
		}},
	}
	raw, _ := json.Marshal(hb)
	req = httptest.NewRequest(http.MethodPost, "/v1/browser/heartbeat", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer browser-secret-token-1234")
	req.Header.Set("Origin", "chrome-extension://abcdefghijklmnop")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("heartbeat = %d: %s", rec.Code, rec.Body.String())
	}

	// Instance appears in node list with AttachBrowser ("E") and snapshot returns snippet.
	list := n.List()
	if len(list) != 1 || list[0].ID != "ext-tab-99" || list[0].AttachLevel != proto.AttachBrowser || list[0].State.Status != state.WaitingInput {
		t.Fatalf("unexpected list: %+v", list)
	}
	in, perr := n.Resolve("ext-tab-99")
	if perr != nil {
		t.Fatal(perr)
	}
	snap, perr := n.Snapshot(context.Background(), in, 20, false)
	if perr != nil || !strings.Contains(snap.Screen, "refactored middleware") {
		t.Fatalf("unexpected browser snapshot: %v %+v", perr, snap)
	}

	// Remote send queues a browser command delivered on the next heartbeat.
	res, perr := n.Act(context.Background(), Caller{CertID: "admin", Scopes: []string{ScopeAdmin}}, "send", proto.SendParams{
		IDParams: proto.IDParams{ID: "ext-tab-99"},
		Text:     "Add unit tests too",
	})
	if perr != nil || !res.OK {
		t.Fatalf("browser send failed: %v %+v", perr, res)
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/browser/heartbeat", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer browser-secret-token-1234")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var hbResp struct {
		OK       bool             `json:"ok"`
		Commands []BrowserCommand `json:"commands"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &hbResp)
	if len(hbResp.Commands) != 1 || hbResp.Commands[0].TabID != "tab-99" || hbResp.Commands[0].Verb != "send" || hbResp.Commands[0].Text != "Add unit tests too" {
		t.Fatalf("unexpected browser commands: %+v", hbResp)
	}
}
