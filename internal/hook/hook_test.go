package hook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseClaude(t *testing.T) {
	ev := Parse("claude", []byte(`{"session_id":"s1","cwd":"/p","hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`))
	if ev.Event != "Notification" || ev.Subtype != "permission_prompt" || ev.HarnessSID != "s1" || ev.Cwd != "/p" {
		t.Fatalf("%+v", ev)
	}
}

func TestParseCodex(t *testing.T) {
	ev := Parse("codex", []byte(`{"type":"agent-turn-complete","thread-id":"t1","last-assistant-message":"done"}`))
	if ev.Event != "agent-turn-complete" || ev.HarnessSID != "t1" || ev.Message != "done" {
		t.Fatalf("%+v", ev)
	}
}

func TestClaudeInstallRoundTrip(t *testing.T) {
	t.Setenv("TENREIN_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	orig := `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"say done"}]}]}}`
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(orig), 0o600)

	inst, _ := Get("claude")
	if err := inst.Install("/usr/local/bin/tenrein"); err != nil {
		t.Fatal(err)
	}
	if err := inst.Install("/usr/local/bin/tenrein"); err != nil { // idempotent
		t.Fatal(err)
	}
	var m map[string]any
	data, _ := os.ReadFile(filepath.Join(dir, "settings.json"))
	json.Unmarshal(data, &m)
	stop := m["hooks"].(map[string]any)["Stop"].([]any)
	if len(stop) != 2 {
		t.Fatalf("Stop groups = %d, want 2 (user + tenrein): %s", len(stop), data)
	}
	if m["model"] != "opus" {
		t.Fatal("unrelated settings must be kept")
	}
	if err := inst.Uninstall(); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "settings.json"))
	if strings.Contains(string(data), Marker) || !strings.Contains(string(data), "say done") {
		t.Fatalf("after uninstall: %s", data)
	}
}

func TestCodexInstall(t *testing.T) {
	t.Setenv("TENREIN_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", dir)
	p := filepath.Join(dir, "config.toml")
	os.WriteFile(p, []byte("model = \"gpt-5\"\n\n[tui]\nnotify = true\n"), 0o600)
	inst, _ := Get("codex")
	if err := inst.Install("/bin/tenrein"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(p)
	if !strings.Contains(string(data), `notify = ["/bin/tenrein", "hook", "--harness", "codex"]`) || !strings.Contains(string(data), "[tui]\nnotify = true") {
		t.Fatalf("codex config: %s", data)
	}
	if err := inst.Uninstall(); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(p)
	if string(data) != "model = \"gpt-5\"\n\n[tui]\nnotify = true\n" {
		t.Fatalf("after uninstall: %q", data)
	}

	os.WriteFile(p, []byte("notify = [\"other\"]\n"), 0o600)
	if err := inst.Install("/bin/tenrein"); err == nil {
		t.Fatal("must refuse to overwrite a foreign notify")
	}
}
