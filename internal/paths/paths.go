// Package paths resolves every on-disk location used by TenRein.
//
// Layout (Unix, default root ~/.tenrein; Windows root %APPDATA%\tenrein):
//
//	config.toml     user configuration
//	adapters/       user rule packs (override built-ins)
//	bin/            shim directory, prepended to PATH
//	run/node.sock   node daemon local API
//	run/h/*.sock    one socket per host session
//	state.db        node SQLite store
//	audit.jsonl     append-only audit log
//	logs/           rolling logs
//
// TENREIN_HOME overrides the root on every platform (used by tests and
// `make run-node`).
package paths

import (
	"os"
	"path/filepath"
	"runtime"
)

// EnvHome overrides the TenRein root directory.
const EnvHome = "TENREIN_HOME"

// Root returns the TenRein root directory.
func Root() string {
	if v := os.Getenv(EnvHome); v != "" {
		return v
	}
	if runtime.GOOS == "windows" {
		if v := os.Getenv("APPDATA"); v != "" {
			return filepath.Join(v, "tenrein")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = os.TempDir()
	}
	return filepath.Join(home, ".tenrein")
}

func Config() string      { return filepath.Join(Root(), "config.toml") }
func Adapters() string    { return filepath.Join(Root(), "adapters") }
func ShimDir() string     { return filepath.Join(Root(), "bin") }
func RunDir() string      { return filepath.Join(Root(), "run") }
func NodeSocket() string  { return filepath.Join(RunDir(), "node.sock") }
func HostSockDir() string { return filepath.Join(RunDir(), "h") }
func StateDB() string     { return filepath.Join(Root(), "state.db") }
func AuditLog() string    { return filepath.Join(Root(), "audit.jsonl") }
func LogDir() string      { return filepath.Join(Root(), "logs") }
func Backups() string     { return filepath.Join(Root(), "backups") }
func KeysDir() string     { return filepath.Join(Root(), "keys") }
func RootKeyFile() string { return filepath.Join(KeysDir(), "root.key.json") }
func RootCertFile() string {
	return filepath.Join(KeysDir(), "root.crt")
}
func NodeKeyFile() string      { return filepath.Join(KeysDir(), "node.key") }
func NodeCertFile() string     { return filepath.Join(KeysDir(), "node.crt") }
func DeviceKeyFile() string    { return filepath.Join(KeysDir(), "device.key") }
func DeviceCertFile() string   { return filepath.Join(KeysDir(), "device.crt") }
func IssuedCertsDir() string   { return filepath.Join(KeysDir(), "issued") }
func RosterFile() string       { return filepath.Join(Root(), "roster.json") }
func NetConfigFile() string    { return filepath.Join(Root(), "easytier.toml") }
func AccountsFile() string     { return filepath.Join(Root(), "accounts.json") }
func ProfilesDir() string      { return filepath.Join(Root(), "profiles") }
func HandoffsDir() string      { return filepath.Join(Root(), "handoffs") }
func ToolsDir() string         { return filepath.Join(Root(), "tools") }
func BrowserTokenFile() string { return filepath.Join(Root(), "browser.token") }

// ProfileDir returns the isolated config directory for one harness profile.
func ProfileDir(harness, name string) string {
	return filepath.Join(ProfilesDir(), harness, name)
}

// HostSocket returns the socket path for a host session id.
func HostSocket(id string) string { return filepath.Join(HostSockDir(), id+".sock") }

// EnsureDir creates dir (and parents) readable only by the current user.
func EnsureDir(dir string) error { return os.MkdirAll(dir, 0o700) }

// EnsureRuntime creates the directories needed by node and host.
func EnsureRuntime() error {
	for _, d := range []string{Root(), RunDir(), HostSockDir(), LogDir()} {
		if err := EnsureDir(d); err != nil {
			return err
		}
	}
	return nil
}
