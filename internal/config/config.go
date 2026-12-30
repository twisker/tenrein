// Package config loads ~/.tenrein/config.toml (FR-OPS-07).
package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/twisker/tenrein/internal/paths"
)

// Config is the user configuration. Zero values mean "use the default".
type Config struct {
	Node    Node    `toml:"node"`
	Host    Host    `toml:"host"`
	Network Network `toml:"network"`
	GUI     GUI     `toml:"gui"`
	Browser Browser `toml:"browser"`
	Lights  Lights  `toml:"lights"`
	Web     Web     `toml:"web"`
	Notify  Notify  `toml:"notify"`
	UI      UI      `toml:"ui"`
}

// Browser settings for the browser extension bridge (M6, FR-GUI-08).
type Browser struct {
	Listen string `toml:"listen,omitempty"` // loopback only, default "127.0.0.1:7437" ("off" to disable)
}

// GUI settings (PRD §7.11, FR-GUI-*).
type GUI struct {
	Enabled      *bool  `toml:"enabled,omitempty"`       // auto-detect GUI harnesses via tenrein-gui-helper (default true if helper installed)
	Interactive  *bool  `toml:"interactive,omitempty"`   // allow click/type GUI actions (default true in v0.4, FR-GUI-05)
	HelperPath   string `toml:"helper_path,omitempty"`   // optional explicit path to tenrein-gui-helper
	PollSeconds  int    `toml:"poll_seconds,omitempty"`  // default 5
	VisionEnable bool   `toml:"vision_enable,omitempty"` // optional vision LLM fallback when AX rules return UNKNOWN (default false, FR-GUI-03)
	VisionURL    string `toml:"vision_url,omitempty"`    // OpenAI-compatible chat/completions URL
	VisionModel  string `toml:"vision_model,omitempty"`  // e.g. "gpt-4o-mini"
	VisionAPIKey string `toml:"vision_api_key,omitempty"`
	VisionMinSec int    `toml:"vision_min_seconds,omitempty"` // per-window rate limit (default 60s)
}

// Lights settings for hardware traffic lights (FR-NOTIFY-07, ESP32 / MQTT / WS).
type Lights struct {
	Listen     string `toml:"listen,omitempty"`      // optional local/LAN HTTP+WS listener, e.g. "127.0.0.1:7436"
	MQTTBroker string `toml:"mqtt_broker,omitempty"` // e.g. "192.168.1.5:1883"
	MQTTTopic  string `toml:"mqtt_topic,omitempty"`  // default "tenrein/lights"
	MQTTUser   string `toml:"mqtt_user,omitempty"`
	MQTTPass   string `toml:"mqtt_pass,omitempty"`
}

// Web settings for the mobile web controller (M4, G8).
type Web struct {
	Port  int    `toml:"port,omitempty"`  // default 7435 for `tenrein web`
	Token string `toml:"token,omitempty"` // optional static bearer token for node `/ui`
}

// Network settings (PRD §7.1).
type Network struct {
	Provider      string   `toml:"provider,omitempty"`       // easytier | manual
	Port          int      `toml:"port,omitempty"`           // default 7433
	NetworkName   string   `toml:"network_name,omitempty"`   // EasyTier virtual network name
	NetworkSecret string   `toml:"network_secret,omitempty"` // EasyTier virtual network secret
	Peers         []string `toml:"peers,omitempty"`          // EasyTier bootstrap peer URLs
	Subnet        string   `toml:"subnet,omitempty"`         // e.g. "10.144.144.0/24"
	ListenAddrs   []string `toml:"listen_addrs,omitempty"`   // optional explicit bind IPs (never 0.0.0.0)
	RemoteNodes   []string `toml:"remote_nodes,omitempty"`   // optional extra node addrs for controller discovery
}

// Node settings.
type Node struct {
	Name            string   `toml:"name,omitempty"`
	StallMinutes    int      `toml:"stall_minutes,omitempty"`
	HistoryDays     int      `toml:"history_days,omitempty"`
	Tmux            *bool    `toml:"tmux,omitempty"`             // discover existing tmux panes (default true)
	DSHAddr         string   `toml:"dsh_addr,omitempty"`         // DeepSeek Harness local API (default "127.0.0.1:3080", "off" to disable)
	LaunchAllowlist []string `toml:"launch_allowlist,omitempty"` // extra harness binary names allowed for remote `instance.launch` (G10)
}

// Host settings.
type Host struct {
	Scrollback  int    `toml:"scrollback,omitempty"`
	BusyPolicy  string `toml:"busy_policy,omitempty"` // queue | reject
	DetachOnHUP bool   `toml:"detach_on_hup,omitempty"`
}

// Notify settings (FR-NOTIFY-*).
type Notify struct {
	On              []string  `toml:"on,omitempty"`
	ThrottleMinutes int       `toml:"throttle_minutes,omitempty"`
	QuietHours      string    `toml:"quiet_hours,omitempty"` // "23:00-08:00"
	IncludeSummary  bool      `toml:"include_summary,omitempty"`
	Muted           []string  `toml:"muted,omitempty"` // instance ids
	Channels        []Channel `toml:"channels,omitempty"`
}

// Channel is one push destination.
type Channel struct {
	Name   string `toml:"name"`
	Type   string `toml:"type"` // bark | ntfy | feishu | wecom | telegram | webhook
	URL    string `toml:"url,omitempty"`
	Token  string `toml:"token,omitempty"`
	Secret string `toml:"secret,omitempty"`
	ChatID string `toml:"chat_id,omitempty"`
}

// UI settings.
type UI struct {
	Lang string `toml:"lang,omitempty"` // auto | en | zh
}

// Defaults fills unset fields.
func (c *Config) Defaults() {
	if c.Node.Name == "" {
		h, _ := os.Hostname()
		h = strings.TrimSuffix(h, ".local")
		if i := strings.IndexByte(h, '.'); i > 0 {
			h = h[:i]
		}
		if h == "" {
			h = "node"
		}
		c.Node.Name = h
	}
	if c.Node.StallMinutes == 0 {
		c.Node.StallMinutes = 10
	}
	if c.Node.HistoryDays == 0 {
		c.Node.HistoryDays = 7
	}
	if c.Node.Tmux == nil {
		t := true
		c.Node.Tmux = &t
	}
	if c.Node.DSHAddr == "" {
		c.Node.DSHAddr = "127.0.0.1:3080"
	}
	if c.Browser.Listen == "" {
		c.Browser.Listen = "127.0.0.1:7437"
	}
	if c.Host.Scrollback == 0 {
		c.Host.Scrollback = 5000
	}
	if c.Host.BusyPolicy == "" {
		c.Host.BusyPolicy = "queue"
	}
	if c.Network.Provider == "" {
		c.Network.Provider = "easytier"
	}
	if c.Network.Port == 0 {
		c.Network.Port = 7433
	}
	if c.Network.Subnet == "" {
		c.Network.Subnet = "10.144.144.0/24"
	}
	if c.GUI.Enabled == nil {
		t := true
		c.GUI.Enabled = &t
	}
	if c.GUI.Interactive == nil {
		t := true
		c.GUI.Interactive = &t
	}
	if c.Lights.MQTTTopic == "" {
		c.Lights.MQTTTopic = "tenrein/lights"
	}
	if c.GUI.PollSeconds <= 0 {
		c.GUI.PollSeconds = 5
	}
	if c.GUI.VisionMinSec <= 0 {
		c.GUI.VisionMinSec = 60
	}
	if c.Web.Port <= 0 {
		c.Web.Port = 7435
	}
	if len(c.Notify.On) == 0 {
		c.Notify.On = []string{"WAITING_APPROVAL", "WAITING_INPUT", "BLOCKED_QUOTA", "ERROR", "STOPPED"}
	}
	if c.Notify.ThrottleMinutes == 0 {
		c.Notify.ThrottleMinutes = 5
	}
	if c.UI.Lang == "" {
		c.UI.Lang = "auto"
	}
}

// Load reads the config file; a missing file yields defaults.
func Load() (*Config, error) {
	return LoadFile(paths.Config())
}

// LoadFile reads a specific config file.
func LoadFile(path string) (*Config, error) {
	c := &Config{}
	if _, err := toml.DecodeFile(path, c); err != nil && !errors.Is(err, os.ErrNotExist) {
		c.Defaults()
		return c, err
	}
	c.Defaults()
	return c, nil
}

// Save writes the config atomically with user-only permissions.
func Save(c *Config) error {
	return SaveFile(paths.Config(), c)
}

// SaveFile writes c to path.
func SaveFile(path string, c *Config) error {
	var buf bytes.Buffer
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
