// Package handoff builds cross-harness handoff bundles (task.md, git.txt,
// context.json) so work can move seamlessly from one AI harness to another
// when quota runs out or a different model is preferred (PRD §7.8, S4).
package handoff

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/rulepack"
)

// Build extracts context from the source instance, its terminal snapshot,
// optional transcript files, and the git working tree.
func Build(in proto.Instance, snap *proto.Snapshot, pack *rulepack.Pack, targetHarness string) proto.HandoffBundle {
	now := time.Now().UTC()
	ctxMeta := proto.HandoffContext{
		Cwd:            in.Cwd,
		Project:        in.Project,
		GitBranch:      in.GitBranch,
		SourceNode:     in.NodeName,
		SourceInstance: in.ID,
		SourceHarness:  in.Harness,
		SourceAccount:  in.Account,
		TargetHarness:  targetHarness,
		CreatedAt:      now,
	}
	gitTxt := collectGit(in.Cwd)
	transcriptExcerpts := extractTranscript(pack)
	screenExcerpt := extractScreen(snap)

	var md strings.Builder
	fmt.Fprintf(&md, "# Handoff Task (%s → %s)\n\n", in.Harness, targetHarness)
	fmt.Fprintf(&md, "- **Project**: `%s` (`%s`)\n", in.Project, in.Cwd)
	if in.GitBranch != "" {
		fmt.Fprintf(&md, "- **Git branch**: `%s`\n", in.GitBranch)
	}
	fmt.Fprintf(&md, "- **Previous state**: `%s` (%s)\n", in.State.Status, in.State.Reason)
	if in.State.Summary != "" {
		fmt.Fprintf(&md, "- **Latest summary**: %s\n", in.State.Summary)
	}
	md.WriteString("\n## Goal & Recent Progress\n\n")
	if len(transcriptExcerpts) > 0 {
		for _, line := range transcriptExcerpts {
			md.WriteString(line + "\n")
		}
	} else {
		md.WriteString("_(No transcript log found; see recent terminal output below.)_\n")
	}

	if screenExcerpt != "" {
		md.WriteString("\n## Recent Terminal Output\n\n```text\n")
		md.WriteString(screenExcerpt)
		md.WriteString("\n```\n")
	}

	if gitTxt != "" {
		md.WriteString("\n## Git Working Tree\n\n```text\n")
		md.WriteString(gitTxt)
		md.WriteString("\n```\n")
	}

	md.WriteString("\n## Instructions\n\n")
	md.WriteString("Review the current working directory, git status, and context above, then continue completing the task without redoing already-finished work.\n")

	return proto.HandoffBundle{
		TaskMD:  md.String(),
		GitTxt:  gitTxt,
		Context: ctxMeta,
	}
}

// WriteBundle persists task.md, git.txt, and context.json into dir.
func WriteBundle(dir string, b proto.HandoffBundle) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "task.md"), []byte(b.TaskMD), 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "git.txt"), []byte(b.GitTxt), 0o600); err != nil {
		return err
	}
	ctxJSON, err := json.MarshalIndent(b.Context, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "context.json"), append(ctxJSON, '\n'), 0o600)
}

// InitialPrompt returns the concise first prompt injected into the target
// harness pointing it to the persisted handoff bundle.
func InitialPrompt(bundleDir string, b proto.HandoffBundle) string {
	return fmt.Sprintf("Handoff from %s: please read %s and %s, inspect the current workspace, and continue the task from where it left off.",
		b.Context.SourceHarness, filepath.Join(bundleDir, "task.md"), filepath.Join(bundleDir, "git.txt"))
}

func collectGit(dir string) string {
	if dir == "" {
		return ""
	}
	runGit := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := exec.CommandContext(ctx, "git", args...)
		c.Dir = dir
		out, err := c.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	branch := runGit("rev-parse", "--abbrev-ref", "HEAD")
	if branch == "" {
		return ""
	}
	status := runGit("status", "--short")
	diff := runGit("diff", "--stat")
	var b strings.Builder
	fmt.Fprintf(&b, "branch: %s\n", branch)
	if status != "" {
		fmt.Fprintf(&b, "\nstatus:\n%s\n", status)
	} else {
		b.WriteString("\nstatus: clean\n")
	}
	if diff != "" {
		fmt.Fprintf(&b, "\ndiff --stat:\n%s\n", diff)
	}
	return strings.TrimSpace(b.String())
}

func extractScreen(snap *proto.Snapshot) string {
	if snap == nil {
		return ""
	}
	var lines []string
	for _, l := range snap.Lines {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	for _, l := range strings.Split(snap.Screen, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return strings.Join(lines, "\n")
}

// extractTranscript best-effort reads the newest matching JSONL transcript
// file declared by pack.Handoff.TranscriptGlob and returns up to 8 recent
// user/assistant excerpts.
func extractTranscript(pack *rulepack.Pack) []string {
	if pack == nil || pack.Handoff.TranscriptGlob == "" {
		return nil
	}
	pat := expandGlobPattern(pack.Handoff.TranscriptGlob)
	matches := globRecursive(pat)
	if len(matches) == 0 {
		return nil
	}
	sort.Slice(matches, func(i, j int) bool {
		si, _ := os.Stat(matches[i])
		sj, _ := os.Stat(matches[j])
		if si == nil || sj == nil {
			return false
		}
		return si.ModTime().After(sj.ModTime())
	})
	return tailJSONLMessages(matches[0], 8)
}

func expandGlobPattern(pat string) string {
	home, _ := os.UserHomeDir()
	// Expand ${VAR:-default} and ${VAR}.
	for {
		i := strings.Index(pat, "${")
		if i < 0 {
			break
		}
		j := strings.IndexByte(pat[i:], '}')
		if j < 0 {
			break
		}
		expr := pat[i+2 : i+j]
		var val string
		if k, def, ok := strings.Cut(expr, ":-"); ok {
			val = os.Getenv(k)
			if val == "" {
				val = def
			}
		} else {
			val = os.Getenv(expr)
		}
		pat = pat[:i] + val + pat[i+j+1:]
	}
	if strings.HasPrefix(pat, "~/") {
		pat = filepath.Join(home, pat[2:])
	}
	return pat
}

func globRecursive(pat string) []string {
	idx := strings.Index(pat, "**")
	if idx < 0 {
		m, _ := filepath.Glob(pat)
		return m
	}
	root := filepath.Clean(pat[:idx])
	suffix := strings.TrimPrefix(pat[idx+2:], string(filepath.Separator))
	suffix = strings.TrimPrefix(suffix, "/")
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if ok, _ := filepath.Match(suffix, filepath.Base(p)); ok {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func tailJSONLMessages(path string, maxMsgs int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// Only scan the last 256 KB so huge transcripts stay fast.
	if st, err := f.Stat(); err == nil && st.Size() > 256<<10 {
		_, _ = f.Seek(-256<<10, 2)
	}
	var msgs []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var m map[string]any
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		role, text := extractJSONLTurn(m)
		if text == "" {
			continue
		}
		if r := []rune(text); len(r) > 220 {
			text = string(r[:217]) + "..."
		}
		text = strings.ReplaceAll(text, "\n", " ")
		msgs = append(msgs, fmt.Sprintf("- **%s**: %s", role, text))
	}
	if len(msgs) > maxMsgs {
		msgs = msgs[len(msgs)-maxMsgs:]
	}
	return msgs
}

func extractJSONLTurn(m map[string]any) (role, text string) {
	// Common shapes: {"type":"user","message":{"role":"user","content":"..."}}
	// or {"role":"assistant","content":"..."}.
	if msg, ok := m["message"].(map[string]any); ok {
		m = msg
	}
	if r, ok := m["role"].(string); ok {
		role = r
	} else if t, ok := m["type"].(string); ok && (t == "user" || t == "assistant") {
		role = t
	}
	if role != "user" && role != "assistant" {
		return "", ""
	}
	switch c := m["content"].(type) {
	case string:
		text = strings.TrimSpace(c)
	case []any:
		var parts []string
		for _, item := range c {
			if im, ok := item.(map[string]any); ok {
				if t, ok := im["text"].(string); ok && strings.TrimSpace(t) != "" {
					parts = append(parts, strings.TrimSpace(t))
				}
			}
		}
		text = strings.Join(parts, " ")
	}
	return role, text
}
