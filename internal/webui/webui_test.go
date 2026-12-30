package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

type fakeBackend struct {
	approvedID string
}

func (f *fakeBackend) List(_ context.Context) (*ListPayload, error) {
	return &ListPayload{
		Nodes: []NodeSummary{{ID: "n1", Name: "mac", Online: true}},
		Instances: []proto.Instance{
			{ID: "i1", NodeName: "mac", Harness: "codex", Project: "proj-x", AttachLevel: "B",
				Capabilities: []string{"read", "input", "approve"},
				State:        proto.StateInfo{Status: state.WaitingApproval, Rev: 2}},
		},
	}, nil
}

func (f *fakeBackend) Snapshot(_ context.Context, _ string, _ int) (*proto.Snapshot, error) {
	return &proto.Snapshot{Screen: "Allow command rm -rf build/?", ImageMIME: "image/png", ImageBase64: "iVBORw0KGgo="}, nil
}

func (f *fakeBackend) Act(_ context.Context, verb string, p proto.SendParams) (*proto.ActionResult, error) {
	if verb == "approve" {
		f.approvedID = p.ID
	}
	return &proto.ActionResult{OK: true, Instance: p.ID, Verb: verb}, nil
}

func (f *fakeBackend) Accounts(_ context.Context, _ string) ([]proto.Profile, error) { return nil, nil }
func (f *fakeBackend) SwitchAccount(_ context.Context, p proto.AccountSwitchParams) (*proto.ActionResult, error) {
	return &proto.ActionResult{OK: true, Instance: p.ID, Verb: "account.switch"}, nil
}
func (f *fakeBackend) Handoff(_ context.Context, p proto.HandoffExecuteParams) (*proto.HandoffResult, error) {
	return &proto.HandoffResult{OK: true, NewInstanceID: "new1", TargetHarness: p.TargetHarness}, nil
}
func (f *fakeBackend) Launch(_ context.Context, nodeName string, p proto.LaunchParams) (*proto.LaunchResult, error) {
	return &proto.LaunchResult{OK: true, InstanceID: "lch1", Node: nodeName, Harness: p.Harness, Cwd: p.Dir}, nil
}

func TestMobileWebAuthAndApproveS2(t *testing.T) {
	fb := &fakeBackend{}
	h := Handler(fb, "secret-token-123")

	// Unauthenticated request rejected.
	req := httptest.NewRequest(http.MethodGet, "/api/instances", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("without token = %d, want 401", rec.Code)
	}

	// Pairing URL sets HttpOnly cookie and redirects to /ui.
	req = httptest.NewRequest(http.MethodGet, "/?token=secret-token-123", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("token redirect = %d cookies=%v", rec.Code, rec.Result().Cookies())
	}
	cookie := rec.Result().Cookies()[0]

	// HTML page renders.
	req = httptest.NewRequest(http.MethodGet, "/ui", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "TenRein") {
		t.Fatalf("/ui = %d", rec.Code)
	}

	// Snapshot includes GUI screenshot & screen text.
	req = httptest.NewRequest(http.MethodGet, "/api/snapshot?id=i1", nil)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "iVBORw0KGgo=") {
		t.Fatalf("snapshot = %d %s", rec.Code, rec.Body.String())
	}

	// Approve action (S2 on mobile!).
	body, _ := json.Marshal(map[string]any{"id": "i1", "verb": "approve", "rev": 2})
	req = httptest.NewRequest(http.MethodPost, "/api/action", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret-token-123")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || fb.approvedID != "i1" {
		t.Fatalf("approve = %d approvedID=%q", rec.Code, fb.approvedID)
	}
}

func TestWidgetDeepLinkAndTrayHooks(t *testing.T) {
	fb := &fakeBackend{}
	var minimized bool
	var openedID string
	h := HandlerWithOptions(fb, "tok-xyz", Options{
		DesktopMode: true,
		TrayActive:  true,
		OnMinimize:  func() { minimized = true },
		OnOpen:      func(id string) { openedID = id },
	})

	// Token + focus query redirects directly to /ui#inst=<id>.
	req := httptest.NewRequest(http.MethodGet, "http://10.144.144.2:7435/?token=tok-xyz&focus=i1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/ui#inst=i1" {
		t.Fatalf("focus redirect = %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// Compact /api/widget returns traffic lights + deep-link URLs.
	req = httptest.NewRequest(http.MethodGet, "http://10.144.144.2:7435/api/widget", nil)
	req.Header.Set("Authorization", "Bearer tok-xyz")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("/api/widget = %d", rec.Code)
	}
	var wp WidgetPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &wp); err != nil {
		t.Fatalf("parse widget json: %v", err)
	}
	if wp.Aggregate.Light != "yellow" || wp.Aggregate.NeedsMe != 1 || len(wp.Items) != 1 || !strings.Contains(wp.Items[0].URL, "#inst=i1") {
		t.Fatalf("unexpected widget payload: %+v", wp)
	}

	// iOS Scriptable script embeds origin + token.
	req = httptest.NewRequest(http.MethodGet, "http://10.144.144.2:7435/widget/scriptable.js", nil)
	req.Header.Set("Authorization", "Bearer tok-xyz")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "http://10.144.144.2:7435") || !strings.Contains(rec.Body.String(), "tok-xyz") {
		t.Fatalf("scriptable.js = %d", rec.Code)
	}

	// Compact /widget HTML page renders.
	req = httptest.NewRequest(http.MethodGet, "/widget", nil)
	req.Header.Set("Authorization", "Bearer tok-xyz")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "TenRein Lights") {
		t.Fatalf("/widget = %d", rec.Code)
	}

	// Desktop tray minimize & open hooks work.
	req = httptest.NewRequest(http.MethodPost, "/api/window/minimize", nil)
	req.Header.Set("Authorization", "Bearer tok-xyz")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !minimized {
		t.Fatalf("minimize = %d minimized=%v", rec.Code, minimized)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/window/open", strings.NewReader(`{"id":"i1"}`))
	req.Header.Set("Authorization", "Bearer tok-xyz")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || openedID != "i1" {
		t.Fatalf("open = %d openedID=%q", rec.Code, openedID)
	}
}
