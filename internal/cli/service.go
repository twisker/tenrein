package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/twisker/tenrein/internal/paths"
)

const (
	launchdLabel = "dev.tenrein.node"
	systemdUnit  = "tenrein-node.service"
	winTask      = "TenRein Node"
)

// installService registers the node to start at login (FR-OPS-02):
// launchd (user agent) on macOS, systemd --user on Linux, and a logon
// scheduled task on Windows — not a Windows service, because services run
// in Session 0 and cannot see the user's terminals or GUI.
func installService(self string) (string, error) {
	home, _ := os.UserHomeDir()
	env := ""
	if v := os.Getenv(paths.EnvHome); v != "" {
		env = v
	}
	switch runtime.GOOS {
	case "darwin":
		p := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
		envBlock := ""
		if env != "" {
			envBlock = fmt.Sprintf("  <key>EnvironmentVariables</key>\n  <dict><key>%s</key><string>%s</string></dict>\n", paths.EnvHome, env)
		}
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string><string>node</string><string>run</string></array>
%s  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key><string>%s</string>
  <key>StandardOutPath</key><string>%s</string>
</dict>
</plist>
`, launchdLabel, self, envBlock, filepath.Join(paths.LogDir(), "node.stderr.log"), filepath.Join(paths.LogDir(), "node.stderr.log"))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		if err := paths.EnsureRuntime(); err != nil {
			return "", err
		}
		if err := os.WriteFile(p, []byte(plist), 0o644); err != nil {
			return "", err
		}
		_ = exec.Command("launchctl", "unload", p).Run()
		if out, err := exec.Command("launchctl", "load", "-w", p).CombinedOutput(); err != nil {
			return "", fmt.Errorf("launchctl load: %v: %s", err, out)
		}
		return "installed launchd agent " + p, nil

	case "linux":
		p := filepath.Join(home, ".config", "systemd", "user", systemdUnit)
		envLine := ""
		if env != "" {
			envLine = fmt.Sprintf("Environment=%s=%s\n", paths.EnvHome, env)
		}
		unit := fmt.Sprintf(`[Unit]
Description=TenRein node daemon
After=network-online.target

[Service]
ExecStart=%s node run
%sRestart=always
RestartSec=3

[Install]
WantedBy=default.target
`, self, envLine)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(p, []byte(unit), 0o644); err != nil {
			return "", err
		}
		for _, args := range [][]string{{"--user", "daemon-reload"}, {"--user", "enable", "--now", systemdUnit}} {
			if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
				return "", fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, out)
			}
		}
		return "installed systemd user unit " + p + " (run `loginctl enable-linger` to keep it running after logout)", nil

	case "windows":
		tr := fmt.Sprintf(`"%s" node run`, self)
		out, err := exec.Command("schtasks", "/Create", "/F", "/SC", "ONLOGON", "/RL", "LIMITED", "/TN", winTask, "/TR", tr).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("schtasks: %v: %s", err, out)
		}
		_ = exec.Command("schtasks", "/Run", "/TN", winTask).Run()
		return "installed logon task \"" + winTask + "\"", nil
	}
	return "", fmt.Errorf("unsupported OS %s", runtime.GOOS)
}

func uninstallService() (string, error) {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		p := filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist")
		_ = exec.Command("launchctl", "unload", "-w", p).Run()
		_ = os.Remove(p)
		return "removed " + p, nil
	case "linux":
		_ = exec.Command("systemctl", "--user", "disable", "--now", systemdUnit).Run()
		p := filepath.Join(home, ".config", "systemd", "user", systemdUnit)
		_ = os.Remove(p)
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
		return "removed " + p, nil
	case "windows":
		_ = exec.Command("schtasks", "/End", "/TN", winTask).Run()
		if out, err := exec.Command("schtasks", "/Delete", "/F", "/TN", winTask).CombinedOutput(); err != nil {
			return "", fmt.Errorf("schtasks: %v: %s", err, out)
		}
		return "removed logon task", nil
	}
	return "", fmt.Errorf("unsupported OS %s", runtime.GOOS)
}

const (
	etLaunchdLabel = "dev.tenrein.easytier"
	etSystemdUnit  = "tenrein-easytier.service"
	etWinTask      = "TenRein EasyTier"
)

// installEasyTierService registers easytier-core as a system background service
// using ~/.tenrein/easytier.toml. Because TUN interfaces require elevated
// privileges, when invoked without root on macOS/Linux it writes the unit file
// to ~/.tenrein/run/ and returns the exact one-line sudo command to activate it.
func installEasyTierService(etBin, cfgPath string) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key>
  <array><string>%s</string><string>-c</string><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key><string>%s</string>
  <key>StandardOutPath</key><string>%s</string>
</dict>
</plist>
`, etLaunchdLabel, etBin, cfgPath, filepath.Join(paths.LogDir(), "easytier.log"), filepath.Join(paths.LogDir(), "easytier.log"))
		_ = paths.EnsureRuntime()
		target := "/Library/LaunchDaemons/" + etLaunchdLabel + ".plist"
		if os.Geteuid() == 0 {
			if err := os.WriteFile(target, []byte(plist), 0o644); err != nil {
				return "", err
			}
			_ = exec.Command("launchctl", "unload", target).Run()
			if out, err := exec.Command("launchctl", "load", "-w", target).CombinedOutput(); err != nil {
				return "", fmt.Errorf("launchctl load: %v: %s", err, out)
			}
			return "installed and started macOS LaunchDaemon " + target, nil
		}
		staged := filepath.Join(paths.RunDir(), etLaunchdLabel+".plist")
		if err := os.WriteFile(staged, []byte(plist), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("generated %s; activate with:\n  sudo cp %q %q && sudo launchctl load -w %q", staged, staged, target, target), nil

	case "linux":
		unit := fmt.Sprintf(`[Unit]
Description=TenRein EasyTier virtual mesh
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=%s -c %s
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
`, etBin, cfgPath)
		_ = paths.EnsureRuntime()
		target := "/etc/systemd/system/" + etSystemdUnit
		if os.Geteuid() == 0 {
			if err := os.WriteFile(target, []byte(unit), 0o644); err != nil {
				return "", err
			}
			for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", etSystemdUnit}} {
				if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
					return "", fmt.Errorf("systemctl %s: %v: %s", strings.Join(args, " "), err, out)
				}
			}
			return "installed and started systemd unit " + target, nil
		}
		staged := filepath.Join(paths.RunDir(), etSystemdUnit)
		if err := os.WriteFile(staged, []byte(unit), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("generated %s; activate with:\n  sudo cp %q %q && sudo systemctl daemon-reload && sudo systemctl enable --now %s", staged, staged, target, etSystemdUnit), nil

	case "windows":
		tr := fmt.Sprintf(`"%s" -c "%s"`, etBin, cfgPath)
		out, err := exec.Command("schtasks", "/Create", "/F", "/SC", "ONSTART", "/RL", "HIGHEST", "/TN", etWinTask, "/TR", tr).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("schtasks (run in elevated PowerShell): %v: %s", err, out)
		}
		_ = exec.Command("schtasks", "/Run", "/TN", etWinTask).Run()
		return "installed elevated startup task \"" + etWinTask + "\"", nil
	}
	return "", fmt.Errorf("unsupported OS %s", runtime.GOOS)
}

func uninstallEasyTierService() (string, error) {
	switch runtime.GOOS {
	case "darwin":
		target := "/Library/LaunchDaemons/" + etLaunchdLabel + ".plist"
		if os.Geteuid() != 0 {
			return fmt.Sprintf("run as root: sudo launchctl unload -w %q && sudo rm -f %q", target, target), nil
		}
		_ = exec.Command("launchctl", "unload", "-w", target).Run()
		_ = os.Remove(target)
		return "removed " + target, nil
	case "linux":
		target := "/etc/systemd/system/" + etSystemdUnit
		if os.Geteuid() != 0 {
			return fmt.Sprintf("run as root: sudo systemctl disable --now %s && sudo rm -f %q && sudo systemctl daemon-reload", etSystemdUnit, target), nil
		}
		_ = exec.Command("systemctl", "disable", "--now", etSystemdUnit).Run()
		_ = os.Remove(target)
		_ = exec.Command("systemctl", "daemon-reload").Run()
		return "removed " + target, nil
	case "windows":
		_ = exec.Command("schtasks", "/End", "/TN", etWinTask).Run()
		if out, err := exec.Command("schtasks", "/Delete", "/F", "/TN", etWinTask).CombinedOutput(); err != nil {
			return "", fmt.Errorf("schtasks: %v: %s", err, out)
		}
		return "removed EasyTier startup task", nil
	}
	return "", fmt.Errorf("unsupported OS %s", runtime.GOOS)
}
