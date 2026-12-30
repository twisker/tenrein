package shim

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// shimFile returns the on-disk shim path for a command name.
func shimFile(dir, name string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, name+".exe")
	}
	return filepath.Join(dir, name)
}

// InstallResult describes what Install changed.
type InstallResult struct {
	Installed []string `json:"installed"`
	PathNotes []string `json:"path_notes"`
	Warnings  []string `json:"warnings,omitempty"`
}

// Install creates shims for names in dir pointing at self (the tenrein
// executable) and makes sure dir is first on PATH (FR-SHIM-01/02/12).
func Install(dir, self string, names []string) (*InstallResult, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	res := &InstallResult{}
	for _, n := range names {
		n = CommandName(n)
		if n == "" || strings.EqualFold(n, "tenrein") || strings.EqualFold(n, "trn") {
			return nil, fmt.Errorf("refusing to shim %q", n)
		}
		if _, err := FindReal(n, dir); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: real executable not found in PATH yet; the shim will fall through once it is installed", n))
		}
		dst := shimFile(dir, n)
		_ = os.Remove(dst)
		if err := linkShim(self, dst); err != nil {
			return nil, fmt.Errorf("install %s: %w", n, err)
		}
		res.Installed = append(res.Installed, n)
	}
	notes, warns, err := ensurePath(dir, names)
	res.PathNotes = append(res.PathNotes, notes...)
	res.Warnings = append(res.Warnings, warns...)
	return res, err
}

// Uninstall removes the named shims (all when names is empty). When no shim
// remains, the PATH changes are reverted too.
func Uninstall(dir string, names []string) ([]string, error) {
	if len(names) == 0 {
		names = List(dir)
	}
	var removed []string
	for _, n := range names {
		p := shimFile(dir, CommandName(n))
		if err := os.Remove(p); err == nil {
			removed = append(removed, n)
		} else if !os.IsNotExist(err) {
			return removed, err
		}
	}
	if len(List(dir)) == 0 {
		if err := removePath(dir); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// List returns installed shim names.
func List(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		out = append(out, CommandName(e.Name()))
	}
	sort.Strings(out)
	return out
}

// Diagnosis is one row of `tenrein shim doctor` (FR-SHIM-13).
type Diagnosis struct {
	Name      string   `json:"name"`
	Resolved  string   `json:"resolved"`             // what the shell will run
	ViaShim   bool     `json:"via_shim"`             // resolved is our shim
	Real      string   `json:"real,omitempty"`       // real program behind the shim
	ShimOK    bool     `json:"shim_ok"`              // shim binary matches self
	PathFirst bool     `json:"path_first"`           // shim dir precedes real dir
	Problems  []string `json:"problems,omitempty"`
}

// Doctor inspects how each name resolves.
func Doctor(dir, self string, names []string) []Diagnosis {
	if len(names) == 0 {
		names = List(dir)
	}
	selfHash := fileHash(self)
	var out []Diagnosis
	for _, n := range names {
		d := Diagnosis{Name: n}
		sf := shimFile(dir, n)
		if _, err := os.Stat(sf); err != nil {
			d.Problems = append(d.Problems, "shim not installed")
		} else {
			d.ShimOK = SameFile(sf, self) || (selfHash != "" && fileHash(sf) == selfHash)
			if !d.ShimOK {
				d.Problems = append(d.Problems, "shim binary differs from the running tenrein (re-run `tenrein shim install`)")
			}
		}
		if p, err := exec.LookPath(n); err == nil {
			d.Resolved, _ = filepath.Abs(p)
			d.ViaShim = sameDir(filepath.Dir(d.Resolved), dir)
		} else {
			d.Problems = append(d.Problems, "command not found in PATH")
		}
		if real, err := FindReal(n, dir); err == nil {
			d.Real = real
			d.PathFirst = pathIndex(dir) >= 0 && pathIndex(dir) < pathIndex(filepath.Dir(real))
		} else {
			d.Problems = append(d.Problems, "real executable not found")
		}
		if !d.ViaShim && d.Resolved != "" {
			d.Problems = append(d.Problems, "PATH resolves to the real program, not the shim (open a new shell, or check PATH order)")
		}
		if d.Real != "" && SameFile(d.Real, self) {
			d.Problems = append(d.Problems, "real program is tenrein itself: would recurse")
		}
		out = append(out, d)
	}
	return out
}

func pathIndex(dir string) int {
	for i, p := range filepath.SplitList(os.Getenv("PATH")) {
		if sameDir(p, dir) {
			return i
		}
	}
	return -1
}

func fileHash(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// copyFile copies src to dst with executable permissions.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
