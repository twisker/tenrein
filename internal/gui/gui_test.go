package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/state"
)

func TestGUIRulePacksMatchAndEval(t *testing.T) {
	reg := rulepack.NewRegistry("")
	if errs := reg.Errors(); len(errs) > 0 {
		t.Fatalf("rulepack errors: %v", errs)
	}
	p := reg.ForWindow("Antigravity", "com.google.antigravity", "Antigravity — tenrein")
	if p == nil || p.ID != "antigravity-gui" {
		t.Fatalf("ForWindow antigravity = %v", p)
	}
	if m, ok := p.Evaluate("Command ready\nAllow command?\nAccept"); !ok || m.State != state.WaitingApproval {
		t.Fatalf("eval = %+v, %v", m, ok)
	}
	p2 := reg.ForWindow("Claude", "com.anthropic.claudefordesktop", "Claude")
	if p2 == nil || p2.ID != "claude-desktop" {
		t.Fatalf("ForWindow claude = %v", p2)
	}
	if m, ok := p2.Evaluate("Claude wants to use tool bash. Allow once"); !ok || m.State != state.WaitingApproval {
		t.Fatalf("claude desktop eval = %+v, %v", m, ok)
	}
	if reg.ForWindow("Safari", "com.apple.Safari", "Google") != nil {
		t.Fatal("unrelated window must not match")
	}
}

func TestVisionClassifierAndRateLimit(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": `{"state":"WAITING_APPROVAL","summary":"Dialog asks to run npm test"}`}},
			},
		})
	}))
	defer srv.Close()

	// Disabled by default.
	off := NewVisionClassifier(config.GUI{VisionURL: srv.URL, VisionModel: "gpt-4o-mini"})
	if off.Enabled() {
		t.Fatal("vision must be off by default")
	}

	vc := NewVisionClassifier(config.GUI{
		VisionEnable: true,
		VisionURL:    srv.URL,
		VisionModel:  "gpt-4o-mini",
		VisionMinSec: 60,
	})
	st, sum, called, err := vc.Classify(context.Background(), "w1", "image/png", "iVBORw0KGgo=")
	if err != nil || !called || st != state.WaitingApproval || sum != "Dialog asks to run npm test" {
		t.Fatalf("first classify = %v %q %v %v", st, sum, called, err)
	}
	// Second call inside rate-limit window is skipped without calling HTTP.
	_, _, called2, err := vc.Classify(context.Background(), "w1", "image/png", "iVBORw0KGgo=")
	if err != nil || called2 || calls != 1 {
		t.Fatalf("rate limit failed: called2=%v calls=%d err=%v", called2, calls, err)
	}
}
