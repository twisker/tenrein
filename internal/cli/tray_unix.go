//go:build !windows

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/twisker/tenrein/internal/paths"
)

// startSystemTray launches the native menu-bar / tray companion showing only
// traffic-light indicators + Harness names. Returns the spawned command (if any).
func startSystemTray(baseURL, token string) (*exec.Cmd, bool) {
	bin := findTrayHelper()
	if bin == "" {
		return nil, false
	}
	cmd := exec.Command(bin, baseURL, token)
	if err := cmd.Start(); err != nil {
		return nil, false
	}
	return cmd, true
}

func findTrayHelper() string {
	name := "tenrein-tray"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	// 1. Sibling of current binary.
	if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		cand := filepath.Join(filepath.Dir(exe), name)
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	// 2. ~/.tenrein/tools/tenrein-tray
	cand := filepath.Join(paths.ToolsDir(), name)
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	// 3. PATH
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}
