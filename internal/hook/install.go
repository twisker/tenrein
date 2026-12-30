package hook

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/paths"
)

// Marker identifies hook entries written by TenRein.
const Marker = "tenrein hook"

// Installer registers / unregisters the hook receiver for one harness.
type Installer interface {
	// Target returns the configuration file that will be modified.
	Target() string
	Install(self string) error
	Uninstall() error
}

// Get returns the installer for a harness id.
func Get(harness string) (Installer, error) {
	switch harness {
	case "claude":
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = filepath.Join(home(), ".claude")
		}
		return &jsonHooks{harness: "claude", path: filepath.Join(dir, "settings.json"), events: claudeEvents}, nil
	case "gemini":
		return &jsonHooks{harness: "gemini", path: filepath.Join(home(), ".gemini", "settings.json"), events: geminiEvents}, nil
	case "codex":
		dir := os.Getenv("CODEX_HOME")
		if dir == "" {
			dir = filepath.Join(home(), ".codex")
		}
		return &codexNotify{path: filepath.Join(dir, "config.toml")}, nil
	}
	return nil, fmt.Errorf("no hook installer for %q (supported: claude, codex, gemini)", harness)
}

func home() string { h, _ := os.UserHomeDir(); return h }

// Events registered for each harness. Tool events are limited to keep
// per-tool-call overhead low.
var (
	claudeEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "Notification", "Stop", "SessionEnd"}
	geminiEvents = []string{"SessionStart", "BeforeAgent", "AfterAgent", "Notification", "SessionEnd"}
)

// command renders the hook command line.
func command(self, harness string) string {
	q := self
	if strings.ContainsAny(self, " \t") {
		q = `"` + self + `"`
	}
	return q + " hook --harness " + harness
}

// backup copies path into the backups dir before modification (rollback).
func backup(path string) (string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if err := paths.EnsureDir(paths.Backups()); err != nil {
		return "", err
	}
	dst := filepath.Join(paths.Backups(), fmt.Sprintf("%s.%s", strings.ReplaceAll(strings.TrimPrefix(path, home()), string(filepath.Separator), "_"), time.Now().Format("20060102-150405")))
	return dst, os.WriteFile(dst, data, 0o600)
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tenrein.tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---- Claude Code / Gemini CLI: settings.json "hooks" ----

type jsonHooks struct {
	harness string
	path    string
	events  []string
}

func (j *jsonHooks) Target() string { return j.path }

func (j *jsonHooks) load() (map[string]any, error) {
	data, err := os.ReadFile(j.path)
	if os.IsNotExist(err) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]any{}, nil
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", j.path, err)
	}
	return m, nil
}

func (j *jsonHooks) save(m map[string]any) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(j.path, append(b, '\n'))
}

// strip removes TenRein entries from a hooks map; returns true if changed.
func stripTenrein(hooks map[string]any) bool {
	changed := false
	for ev, v := range hooks {
		groups, ok := v.([]any)
		if !ok {
			continue
		}
		var keptGroups []any
		for _, g := range groups {
			gm, ok := g.(map[string]any)
			if !ok {
				keptGroups = append(keptGroups, g)
				continue
			}
			inner, _ := gm["hooks"].([]any)
			var kept []any
			for _, h := range inner {
				hm, _ := h.(map[string]any)
				if cmd, _ := hm["command"].(string); strings.Contains(cmd, Marker) {
					changed = true
					continue
				}
				kept = append(kept, h)
			}
			if len(kept) == 0 && len(inner) > 0 {
				continue
			}
			gm["hooks"] = kept
			keptGroups = append(keptGroups, gm)
		}
		if len(keptGroups) == 0 {
			delete(hooks, ev)
		} else {
			hooks[ev] = keptGroups
		}
	}
	return changed
}

func (j *jsonHooks) Install(self string) error {
	m, err := j.load()
	if err != nil {
		return err
	}
	if _, err := backup(j.path); err != nil {
		return err
	}
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	stripTenrein(hooks)
	cmd := command(self, j.harness)
	for _, ev := range j.events {
		entry := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd, "timeout": 5}}}
		groups, _ := hooks[ev].([]any)
		hooks[ev] = append(groups, entry)
	}
	m["hooks"] = hooks
	return j.save(m)
}

func (j *jsonHooks) Uninstall() error {
	m, err := j.load()
	if err != nil {
		return err
	}
	hooks, _ := m["hooks"].(map[string]any)
	if hooks == nil || !stripTenrein(hooks) {
		return nil
	}
	if _, err := backup(j.path); err != nil {
		return err
	}
	if len(hooks) == 0 {
		delete(m, "hooks")
	}
	return j.save(m)
}

// ---- Codex: top-level `notify = [...]` in config.toml ----

type codexNotify struct{ path string }

func (c *codexNotify) Target() string { return c.path }

var notifyLine = regexp.MustCompile(`(?m)^\s*notify\s*=.*$`)

// topLevel returns the part of the TOML document before the first table.
func topLevelEnd(s string) int {
	re := regexp.MustCompile(`(?m)^\s*\[`)
	if loc := re.FindStringIndex(s); loc != nil {
		return loc[0]
	}
	return len(s)
}

func tomlString(s string) string {
	if runtime.GOOS == "windows" {
		return "'" + s + "'" // literal string: no backslash escaping
	}
	b, _ := json.Marshal(s)
	return string(b)
}

func (c *codexNotify) Install(self string) error {
	data, err := os.ReadFile(c.path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	s := string(data)
	line := fmt.Sprintf("notify = [%s, \"hook\", \"--harness\", \"codex\"]", tomlString(self))
	top := s[:topLevelEnd(s)]
	if loc := notifyLine.FindStringIndex(top); loc != nil {
		existing := top[loc[0]:loc[1]]
		if !strings.Contains(existing, "hook") || !strings.Contains(existing, "codex") {
			return fmt.Errorf("%s already sets notify (%s); remove it or chain it manually", c.path, strings.TrimSpace(existing))
		}
		s = s[:loc[0]] + line + s[loc[1]:]
	} else {
		s = "# added by tenrein (tenrein hook uninstall codex to remove)\n" + line + "\n" + s
	}
	if _, err := backup(c.path); err != nil {
		return err
	}
	return writeAtomic(c.path, []byte(s))
}

func (c *codexNotify) Uninstall() error {
	data, err := os.ReadFile(c.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	s := string(data)
	top := s[:topLevelEnd(s)]
	loc := notifyLine.FindStringIndex(top)
	if loc == nil || !strings.Contains(top[loc[0]:loc[1]], "--harness") {
		return nil
	}
	if _, err := backup(c.path); err != nil {
		return err
	}
	end := loc[1]
	if end < len(s) && s[end] == '\n' {
		end++
	}
	s = s[:loc[0]] + s[end:]
	s = strings.Replace(s, "# added by tenrein (tenrein hook uninstall codex to remove)\n", "", 1)
	return writeAtomic(c.path, []byte(s))
}
