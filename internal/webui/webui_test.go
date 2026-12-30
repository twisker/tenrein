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
