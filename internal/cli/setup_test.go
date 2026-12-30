package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/twisker/tenrein/internal/config"
)

func TestConfigSetAndReload(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TENREIN_HOME", home)

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"node.name":          "office-mac",
		"node.stall_minutes": "15",
		"host.detach_on_hup": "true",
		"gui.interactive":    "false",
		"lights.listen":      "127.0.0.1:7436",
		"lights.mqtt_broker": "192.168.1.5:1883",
		"notify.quiet_hours": "23:00-07:30",
		"web.port":           "8435",
		"ui.lang":            "zh",
	}
	for k, v := range checks {
		if err := setConfigKey(cfg, k, v); err != nil {
			t.Fatalf("setConfigKey(%s=%s): %v", k, v, err)
		}
	}
	if err := config.Save(cfg); err != nil {
		t.Fatal(err)
	}

	reloaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Node.Name != "office-mac" || reloaded.Node.StallMinutes != 15 || !reloaded.Host.DetachOnHUP ||
		*reloaded.GUI.Interactive || reloaded.Lights.MQTTBroker != "192.168.1.5:1883" || reloaded.Web.Port != 8435 {
		t.Fatalf("reloaded config mismatch: %+v", reloaded)
	}
	if _, err := os.Stat(filepath.Join(home, "config.toml")); err != nil {
		t.Fatal("config.toml not saved")
	}
}
