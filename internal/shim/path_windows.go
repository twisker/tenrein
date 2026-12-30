//go:build windows

package shim

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	psBegin = "# >>> tenrein shim >>>"
	psEnd   = "# <<< tenrein shim <<<"
)

// linkShim hard-links the binary (cheap, same volume) or copies it.
func linkShim(self, dst string) error {
	if err := os.Link(self, dst); err == nil {
		return nil
	}
	return copyFile(self, dst)
}

func readPathValue(root registry.Key, sub string) (string, uint32, error) {
	k, err := registry.OpenKey(root, sub, registry.QUERY_VALUE)
	if err != nil {
		return "", 0, err
	}
	defer k.Close()
	v, typ, err := k.GetStringValue("Path")
	if err == registry.ErrNotExist {
		return "", registry.EXPAND_SZ, nil
	}
	return v, typ, err
}

const (
	userEnvKey = `Environment`
	sysEnvKey  = `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`
)

func splitPath(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ";") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func containsDir(list []string, dir string) bool {
	for _, p := range list {
		if sameDir(os.ExpandEnv(expandWin(p)), dir) {
			return true
		}
	}
	return false
}

func expandWin(p string) string {
	// %VAR% -> ${VAR} so os.ExpandEnv can handle it.
	var b strings.Builder
	for {
		i := strings.IndexByte(p, '%')
		if i < 0 {
			b.WriteString(p)
			break
		}
		j := strings.IndexByte(p[i+1:], '%')
		if j < 0 {
			b.WriteString(p)
			break
		}
		b.WriteString(p[:i])
		b.WriteString("${" + p[i+1:i+1+j] + "}")
		p = p[i+j+2:]
	}
	return b.String()
}

// ensurePath prepends dir to the user PATH (HKCU\Environment). Windows puts
// the system PATH before the user PATH, so when a harness lives in a system
// PATH directory we additionally install PowerShell profile functions and
// warn about CMD (FR-SHIM-12).
func ensurePath(dir string, names []string) (notes, warns []string, err error) {
	cur, typ, err := readPathValue(registry.CURRENT_USER, userEnvKey)
	if err != nil {
		return nil, nil, fmt.Errorf("read user PATH: %w", err)
	}
	list := splitPath(cur)
	var kept []string
	for _, p := range list {
		if !sameDir(os.ExpandEnv(expandWin(p)), dir) {
			kept = append(kept, p)
		}
	}
	newVal := strings.Join(append([]string{dir}, kept...), ";")
	if newVal != cur {
		k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.SET_VALUE)
		if err != nil {
			return nil, nil, err
		}
		if typ == registry.SZ {
			err = k.SetStringValue("Path", newVal)
		} else {
			err = k.SetExpandStringValue("Path", newVal)
		}
		k.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("write user PATH: %w", err)
		}
		broadcastEnvChange()
		notes = append(notes, "prepended "+dir+" to the user PATH")
	}

	sysPath, _, _ := readPathValue(registry.LOCAL_MACHINE, sysEnvKey)
	sysList := splitPath(sysPath)
	var inSystem []string
	for _, n := range names {
		real, err := FindReal(CommandName(n), dir)
		if err != nil {
			continue
		}
		if containsDir(sysList, filepath.Dir(real)) {
			inSystem = append(inSystem, CommandName(n))
		}
	}
	if len(inSystem) > 0 {
		if err := writePSProfiles(dir, inSystem); err != nil {
			warns = append(warns, "PowerShell profile: "+err.Error())
		} else {
			notes = append(notes, "added PowerShell profile functions for: "+strings.Join(inSystem, ", "))
		}
		warns = append(warns, fmt.Sprintf("%s live in a system PATH directory, which Windows searches before the user PATH. "+
			"PowerShell is covered by profile functions; for CMD, run `tenrein shim install` from an elevated shell "+
			"or move %s to the front of the system PATH.", strings.Join(inSystem, ", "), dir))
	}
	notes = append(notes, "open a new terminal window for PATH changes to take effect")
	return notes, warns, nil
}

func removePath(dir string) error {
	cur, typ, err := readPathValue(registry.CURRENT_USER, userEnvKey)
	if err == nil {
		var kept []string
		for _, p := range splitPath(cur) {
			if !sameDir(os.ExpandEnv(expandWin(p)), dir) {
				kept = append(kept, p)
			}
		}
		newVal := strings.Join(kept, ";")
		if newVal != cur {
			if k, err := registry.OpenKey(registry.CURRENT_USER, userEnvKey, registry.SET_VALUE); err == nil {
				if typ == registry.SZ {
					_ = k.SetStringValue("Path", newVal)
				} else {
					_ = k.SetExpandStringValue("Path", newVal)
				}
				k.Close()
				broadcastEnvChange()
			}
		}
	}
	for _, p := range psProfiles() {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if out, ok := stripPSBlock(string(data)); ok {
			_ = os.WriteFile(p, []byte(out), 0o644)
		}
	}
	return nil
}

func psProfiles() []string {
	docs := filepath.Join(os.Getenv("USERPROFILE"), "Documents")
	return []string{
		filepath.Join(docs, "PowerShell", "Microsoft.PowerShell_profile.ps1"),
		filepath.Join(docs, "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1"),
	}
}

func writePSProfiles(dir string, names []string) error {
	var b strings.Builder
	b.WriteString(psBegin + "\r\n")
	for _, n := range names {
		fmt.Fprintf(&b, "function %s { & '%s' @args }\r\n", n, filepath.Join(dir, n+".exe"))
	}
	b.WriteString(psEnd + "\r\n")
	for _, p := range psProfiles() {
		data, _ := os.ReadFile(p)
		content, _ := stripPSBlock(string(data))
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\r\n"
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(content+b.String()), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func stripPSBlock(s string) (string, bool) {
	i := strings.Index(s, psBegin)
	if i < 0 {
		return s, false
	}
	j := strings.Index(s[i:], psEnd)
	if j < 0 {
		return s, false
	}
	end := i + j + len(psEnd)
	for end < len(s) && (s[end] == '\r' || s[end] == '\n') {
		end++
	}
	return s[:i] + s[end:], true
}

// broadcastEnvChange tells Explorer and new consoles to re-read the
// environment (WM_SETTINGCHANGE "Environment").
func broadcastEnvChange() {
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("SendMessageTimeoutW")
	env, _ := syscall.UTF16PtrFromString("Environment")
	const (
		hwndBroadcast   = 0xffff
		wmSettingChange = 0x001A
		smtoAbortIfHung = 0x0002
	)
	var result uintptr
	_, _, _ = proc.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(env)), smtoAbortIfHung, 5000, uintptr(unsafe.Pointer(&result)))
}
