//go:build !windows

package shim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	blockBegin = "# >>> tenrein shim >>>"
	blockEnd   = "# <<< tenrein shim <<<"
)

func linkShim(self, dst string) error {
	return os.Symlink(self, dst)
}

type rcFile struct {
	path  string
	block string
}

func rcFiles(dir string) []rcFile {
	home, _ := os.UserHomeDir()
	posix := fmt.Sprintf("%s\ncase \":$PATH:\" in *\":%s:\"*) ;; *) export PATH=\"%s:$PATH\" ;; esac\n%s\n", blockBegin, dir, dir, blockEnd)
	fish := fmt.Sprintf("%s\nfish_add_path --prepend --move %q\n%s\n", blockBegin, dir, blockEnd)
	return []rcFile{
		{filepath.Join(home, ".zshrc"), posix},
		{filepath.Join(home, ".bashrc"), posix},
		{filepath.Join(home, ".bash_profile"), posix},
		{filepath.Join(home, ".profile"), posix},
		{filepath.Join(home, ".config", "fish", "conf.d", "tenrein.fish"), fish},
	}
}

// ensurePath appends a PATH block to the END of each existing shell rc file
// (so it runs after nvm/volta/etc. have prepended their own dirs). The rc of
// the current $SHELL is created if missing.
func ensurePath(dir string, _ []string) (notes, warns []string, err error) {
	shell := filepath.Base(os.Getenv("SHELL"))
	for _, rc := range rcFiles(dir) {
		_, statErr := os.Stat(rc.path)
		isCurrent := strings.Contains(filepath.Base(rc.path), shell) && shell != ""
		if os.IsNotExist(statErr) && !isCurrent {
			continue
		}
		if err := writeBlock(rc.path, rc.block); err != nil {
			warns = append(warns, fmt.Sprintf("%s: %v", rc.path, err))
			continue
		}
		notes = append(notes, "updated "+rc.path)
	}
	notes = append(notes, "open a new shell (or `source` your rc file) for PATH changes to take effect")
	return notes, warns, nil
}

func removePath(dir string) error {
	for _, rc := range rcFiles(dir) {
		data, err := os.ReadFile(rc.path)
		if err != nil {
			continue
		}
		out, changed := stripBlock(string(data))
		if !changed {
			continue
		}
		if strings.HasSuffix(rc.path, "tenrein.fish") && strings.TrimSpace(out) == "" {
			_ = os.Remove(rc.path)
			continue
		}
		if err := os.WriteFile(rc.path, []byte(out), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func writeBlock(path, block string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content, _ := stripBlock(string(data))
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += "\n" + block
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// stripBlock removes a previously written tenrein block.
func stripBlock(s string) (string, bool) {
	i := strings.Index(s, blockBegin)
	if i < 0 {
		return s, false
	}
	j := strings.Index(s[i:], blockEnd)
	if j < 0 {
		return s, false
	}
	end := i + j + len(blockEnd)
	if end < len(s) && s[end] == '\n' {
		end++
	}
	before := strings.TrimRight(s[:i], "\n")
	if before != "" {
		before += "\n"
	}
	return before + s[end:], true
}
