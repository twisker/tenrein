package handoff

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func TestBuildAndWriteBundle(t *testing.T) {
	in := proto.Instance{
		ID: "a1b2", NodeName: "mac", Harness: "claude", Project: "demo",
		Cwd: t.TempDir(), GitBranch: "main",
		State: proto.StateInfo{Status: state.BlockedQuota, Reason: "quota limit", Summary: "working on auth"},
	}
	snap := &proto.Snapshot{
		Lines:  []string{"step 1 done", "step 2 in progress"},
		Screen: "5-hour limit reached",
	}
	b := Build(in, snap, nil, "codex")
	if !strings.Contains(b.TaskMD, "claude → codex") || !strings.Contains(b.TaskMD, "step 2 in progress") {
		t.Fatalf("task.md:\n%s", b.TaskMD)
	}
	dir := filepath.Join(t.TempDir(), "bundle")
	if err := WriteBundle(dir, b); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"task.md", "git.txt", "context.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("missing %s: %v", f, err)
		}
	}
	prompt := InitialPrompt(dir, b)
	if !strings.Contains(prompt, "task.md") {
		t.Fatalf("prompt = %q", prompt)
	}
}
