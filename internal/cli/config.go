package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/paths"
)

func configCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect and update TenRein configuration defaults (config.toml)",
	}

	show := &cobra.Command{
		Use:   "show",
		Short: "Print the effective configuration and its file path",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(map[string]any{"path": paths.Config(), "config": cfg})
				return nil
			}
			fmt.Printf("# %s\n", paths.Config())
			return toml.NewEncoder(os.Stdout).Encode(cfg)
		},
	}

	set := &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Update a config field (e.g. `tenrein config set node.name office-mac`)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if err := setConfigKey(cfg, args[0], args[1]); err != nil {
				return err
			}
			if err := config.Save(cfg); err != nil {
				return err
			}
			if jsonOut {
				printJSON(map[string]any{"ok": true, "key": args[0], "value": args[1], "path": paths.Config()})
				return nil
			}
			fmt.Printf("✓ %s = %s (saved to %s)\n", args[0], args[1], paths.Config())
			return nil
		},
	}

	edit := &cobra.Command{
		Use:   "edit",
		Short: "Open config.toml in $EDITOR",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(paths.Config()); os.IsNotExist(err) {
				cfg, _ := config.Load()
				_ = config.Save(cfg)
			}
			ed := os.Getenv("VISUAL")
			if ed == "" {
				ed = os.Getenv("EDITOR")
			}
			if ed == "" {
				ed = "vi"
			}
			parts := strings.Fields(ed)
			c := exec.Command(parts[0], append(parts[1:], paths.Config())...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			return c.Run()
		},
	}

	cmd.AddCommand(show, set, edit)
	return cmd
}

func setConfigKey(c *config.Config, key, val string) error {
	bVal := func() (bool, error) { return strconv.ParseBool(val) }
	iVal := func() (int, error) { return strconv.Atoi(val) }
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "node.name":
		c.Node.Name = val
	case "node.stall_minutes":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.Node.StallMinutes = n
	case "node.history_days":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.Node.HistoryDays = n
	case "node.tmux":
		b, err := bVal()
		if err != nil {
			return err
		}
		c.Node.Tmux = &b
	case "node.dsh_addr":
		c.Node.DSHAddr = val
	case "host.scrollback":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.Host.Scrollback = n
	case "host.busy_policy":
		if val != "queue" && val != "reject" {
			return fmt.Errorf("host.busy_policy must be queue or reject")
		}
		c.Host.BusyPolicy = val
	case "host.detach_on_hup":
		b, err := bVal()
		if err != nil {
			return err
		}
		c.Host.DetachOnHUP = b
	case "network.provider":
		c.Network.Provider = val
	case "network.port":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.Network.Port = n
	case "network.subnet":
		c.Network.Subnet = val
	case "network.network_name":
		c.Network.NetworkName = val
	case "network.network_secret":
		c.Network.NetworkSecret = val
	case "gui.enabled":
		b, err := bVal()
		if err != nil {
			return err
		}
		c.GUI.Enabled = &b
	case "gui.interactive":
		b, err := bVal()
		if err != nil {
			return err
		}
		c.GUI.Interactive = &b
	case "gui.helper_path":
		c.GUI.HelperPath = val
	case "gui.poll_seconds":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.GUI.PollSeconds = n
	case "gui.vision_enable":
		b, err := bVal()
		if err != nil {
			return err
		}
		c.GUI.VisionEnable = b
	case "gui.vision_url":
		c.GUI.VisionURL = val
	case "gui.vision_model":
		c.GUI.VisionModel = val
	case "gui.vision_api_key":
		c.GUI.VisionAPIKey = val
	case "gui.vision_min_seconds":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.GUI.VisionMinSec = n
	case "lights.listen":
		c.Lights.Listen = val
	case "lights.mqtt_broker":
		c.Lights.MQTTBroker = val
	case "lights.mqtt_topic":
		c.Lights.MQTTTopic = val
	case "lights.mqtt_user":
		c.Lights.MQTTUser = val
	case "lights.mqtt_pass":
		c.Lights.MQTTPass = val
	case "notify.throttle_minutes":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.Notify.ThrottleMinutes = n
	case "notify.quiet_hours":
		c.Notify.QuietHours = val
	case "notify.include_summary":
		b, err := bVal()
		if err != nil {
			return err
		}
		c.Notify.IncludeSummary = b
	case "web.port":
		n, err := iVal()
		if err != nil {
			return err
		}
		c.Web.Port = n
	case "web.token":
		c.Web.Token = val
	case "ui.lang":
		c.UI.Lang = val
	default:
		return fmt.Errorf("unknown config key %q (run `tenrein config show` to see valid keys)", key)
	}
	return nil
}
