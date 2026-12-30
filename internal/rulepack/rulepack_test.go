package rulepack

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/twisker/tenrein/internal/state"
)

func TestBuiltinsLoad(t *testing.T) {
	r := NewRegistry("")
	if errs := r.Errors(); len(errs) > 0 {
		t.Fatalf("builtin errors: %v", errs)
	}
	for _, id := range []string{"claude", "codex", "gemini", "agy", "generic"} {
		if _, ok := r.Get(id); !ok {
			t.Errorf("missing builtin %s", id)
		}
	}
	if p := r.ForCommand("/usr/local/bin/Claude.EXE"); p.ID != "claude" {
		t.Errorf("ForCommand claude -> %s", p.ID)
	}
	if p := r.ForCommand("aider"); p.ID != GenericID {
		t.Errorf("ForCommand aider -> %s", p.ID)
	}
}

func TestClaudeScreenRules(t *testing.T) {
	p := NewRegistry("").MustGet("claude")
	cases := []struct {
		screen string
		want   state.Status
	}{
		{"╭───╮\n│ Bash(rm -rf build/)\n│ Do you want to proceed?\n│ ❯ 1. Yes\n│   2. No", state.WaitingApproval},
		{"✻ Thinking… (12s · esc to interrupt)\n╭──╮\n│ > \n╰──╯", state.Running},
		{"Claude usage limit reached. Your limit resets 3pm (Asia/Shanghai).", state.BlockedQuota},
		{"╭──╮\n│ > \n╰──╯\n  ? for shortcuts", state.IdleDone},
		{"hello world", state.Unknown},
	}
	for _, c := range cases {
		m, _ := p.Evaluate(c.screen)
		if m.State != c.want {
			t.Errorf("screen %q: got %s want %s", c.screen, m.State, c.want)
		}
	}
	m, _ := p.Evaluate("5-hour limit reached ∙ resets 3pm")
	if m.Extract["reset_at"] != "3pm" {
		t.Errorf("reset_at = %q", m.Extract["reset_at"])
	}
}

func TestHookState(t *testing.T) {
	p := NewRegistry("").MustGet("claude")
	if s, _, ok := p.HookState("Notification", "permission_prompt"); !ok || s != state.WaitingApproval {
		t.Errorf("Notification:permission_prompt -> %v %v", s, ok)
	}
	if s, _, ok := p.HookState("Notification", "something_new"); !ok || s != state.WaitingInput {
		t.Errorf("Notification fallback -> %v %v", s, ok)
	}
	if _, ign, ok := p.HookState("SubagentStop", ""); !ok || !ign {
		t.Errorf("SubagentStop should be ignored")
	}
	if _, _, ok := p.HookState("Nope", ""); ok {
		t.Errorf("unknown event should not map")
	}
}

func TestKeyBytes(t *testing.T) {
	cases := map[string]string{"Enter": "\r", "Ctrl-C": "\x03", "esc": "\x1b", "y": "y", "Shift-Tab": "\x1b[Z"}
	for in, want := range cases {
		got, err := KeyBytes(in)
		if err != nil || string(got) != want {
			t.Errorf("KeyBytes(%q) = %q, %v", in, got, err)
		}
	}
	b, _ := Action{Text: "continue", Submit: true}.Bytes()
	if string(b) != "continue\r" {
		t.Errorf("action bytes = %q", b)
	}
}

func TestUserOverride(t *testing.T) {
	dir := t.TempDir()
	yaml := "id: claude\nkind: cli\nscreen_rules:\n  - state: ERROR\n    any: ['boom']\n"
	if err := os.WriteFile(filepath.Join(dir, "claude.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "bad.yaml"), []byte("id: bad\nscreen_rules:\n  - state: NOPE\n    any: [x]\n"), 0o600)
	r := NewRegistry(dir)
	if m, _ := r.MustGet("claude").Evaluate("boom"); m.State != state.Error {
		t.Errorf("user override not applied: %v", m.State)
	}
	if len(r.Errors()) != 1 {
		t.Errorf("expected 1 error for bad pack, got %v", r.Errors())
	}
}
