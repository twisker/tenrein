package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/gui"
	"github.com/twisker/tenrein/internal/hook"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/shim"
	"github.com/twisker/tenrein/internal/version"
)

func adapterCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "adapter", Short: "Inspect and debug rule packs"}
	list := &cobra.Command{
		Use:   "list",
		Short: "List rule packs (user packs in ~/.tenrein/adapters override built-ins)",
		Run: func(cmd *cobra.Command, args []string) {
			reg := rulepack.NewRegistry(paths.Adapters())
			type row struct {
				ID, Name, Kind, Source string
				Rules                  int
				Verified               *bool
			}
			var rows []row
			for _, p := range reg.List() {
				rows = append(rows, row{p.ID, p.Name, p.Kind, p.Source, len(p.ScreenRules), p.Verified})
			}
			if jsonOut {
				printJSON(map[string]any{"packs": rows, "errors": errStrings(reg.Errors())})
				return
			}
			for _, r := range rows {
				v := ""
				if r.Verified != nil && !*r.Verified {
					v = " (unverified)"
				}
				fmt.Printf("%-10s %-16s %-4s %2d rules  %s%s\n", r.ID, r.Name, r.Kind, r.Rules, r.Source, v)
			}
			for _, e := range reg.Errors() {
				fmt.Println("error: " + e.Error())
			}
		},
	}
	test := &cobra.Command{
		Use:   "test <pack> <sample-file|->",
		Short: "Evaluate screen rules against a sample screen (file, or - for stdin)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			reg := rulepack.NewRegistry(paths.Adapters())
			p, ok := reg.Get(args[0])
			if !ok {
				return fmt.Errorf("unknown pack %q", args[0])
			}
			var data []byte
			var err error
			if args[1] == "-" {
				data, err = io.ReadAll(os.Stdin)
			} else {
				data, err = os.ReadFile(args[1])
			}
			if err != nil {
				return err
			}
			m, matched := p.Evaluate(string(data))
			if jsonOut {
				printJSON(map[string]any{"matched": matched, "match": m})
				return nil
			}
			if !matched {
				fmt.Println("no rule matched → UNKNOWN")
				return nil
			}
			fmt.Printf("rule #%d → %s\n", m.Rule, m.State)
			for k, v := range m.Extract {
				fmt.Printf("  %s = %s\n", k, v)
			}
			return nil
		},
	}
	reload := &cobra.Command{
		Use:   "reload",
		Short: "Ask the running node to reload rule packs",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			var res map[string]any
			if err := client.Local().Call(ctx, "adapter.reload", nil, &res); err != nil {
				return err
			}
			printJSON(res)
			return nil
		},
	}
	cmd.AddCommand(list, test, reload)
	return cmd
}

func errStrings(errs []error) []string {
	var out []string
	for _, e := range errs {
		out = append(out, e.Error())
	}
	return out
}

func notifyCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "notify", Short: "Configure push notifications (sent directly by the node)"}
	var c config.Channel
	add := &cobra.Command{
		Use:   "add <type> --name <n> --url <url>",
		Short: "Add a channel: bark | ntfy | feishu | wecom | telegram | webhook",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			c.Type = args[0]
			if c.Name == "" {
				c.Name = c.Type
			}
			var kept []config.Channel
			for _, x := range cfg.Notify.Channels {
				if x.Name != c.Name {
					kept = append(kept, x)
				}
			}
			cfg.Notify.Channels = append(kept, c)
			if err := config.Save(cfg); err != nil {
				return err
			}
			fmt.Printf("channel %q saved to %s; restart the node to apply, then `tenrein notify test`\n", c.Name, paths.Config())
			return nil
		},
	}
	add.Flags().StringVar(&c.Name, "name", "", "channel name")
	add.Flags().StringVar(&c.URL, "url", "", "endpoint (bark: https://api.day.app/<key>, ntfy: https://ntfy.sh/<topic>, feishu/wecom: webhook URL)")
	add.Flags().StringVar(&c.Token, "token", "", "token (ntfy / telegram / webhook)")
	add.Flags().StringVar(&c.Secret, "secret", "", "signing secret (feishu)")
	add.Flags().StringVar(&c.ChatID, "chat-id", "", "chat id (telegram)")

	list := &cobra.Command{
		Use:   "list",
		Short: "List channels",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(cfg.Notify)
				return nil
			}
			for _, ch := range cfg.Notify.Channels {
				fmt.Printf("%-12s %-9s %s\n", ch.Name, ch.Type, redact(ch.URL))
			}
			fmt.Printf("triggers: %s; throttle %dm; quiet hours %q\n", strings.Join(cfg.Notify.On, ","), cfg.Notify.ThrottleMinutes, cfg.Notify.QuietHours)
			return nil
		},
	}
	remove := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a channel",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			var kept []config.Channel
			for _, x := range cfg.Notify.Channels {
				if x.Name != args[0] {
					kept = append(kept, x)
				}
			}
			cfg.Notify.Channels = kept
			return config.Save(cfg)
		},
	}
	test := &cobra.Command{
		Use:   "test",
		Short: "Send a test notification through the running node",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := ctxTimeout()
			defer cancel()
			var res map[string]string
			if err := client.Local().Call(ctx, "notify.test", nil, &res); err != nil {
				return err
			}
			if len(res) == 0 {
				fmt.Println("no channels configured (tenrein notify add ...)")
			}
			for k, v := range res {
				fmt.Printf("%-12s %s\n", k, v)
			}
			return nil
		},
	}
	cmd.AddCommand(add, list, remove, test)
	return cmd
}

func redact(u string) string {
	if len(u) <= 24 {
		return u
	}
	return u[:20] + "…"
}

func doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the local installation (node, shims, hooks, config)",
		RunE: func(cmd *cobra.Command, args []string) error {
			type check struct {
				Name   string `json:"name"`
				OK     bool   `json:"ok"`
				Detail string `json:"detail"`
			}
			var cs []check
			add := func(name string, ok bool, detail string) { cs = append(cs, check{name, ok, detail}) }

			add("version", true, version.String())
			cfg, err := config.Load()
			add("config", err == nil, fmt.Sprintf("%s %v", paths.Config(), errOr(err)))
			c := client.Local()
			if c.Alive() {
				ctx, cancel := ctxTimeout()
				list, err := c.List(ctx)
				cancel()
				add("node", err == nil, fmt.Sprintf("running, %d instances", len(list)))
			} else {
				add("node", false, "not running: start with `tenrein node run` or `tenrein node install-service`")
			}
			// PKI & Roster checks (FR-OPS-03).
			if _, err := os.Stat(paths.RootCertFile()); err == nil {
				detail := paths.RootCertFile()
				if _, err := os.Stat(paths.RootKeyFile()); err == nil {
					detail += " (+ root key)"
				}
				if _, err := os.Stat(paths.NodeCertFile()); err == nil {
					detail += " (+ node cert)"
				}
				if _, err := os.Stat(paths.DeviceCertFile()); err == nil {
					detail += " (+ controller cert)"
				}
				add("pki", true, detail)
			} else {
				add("pki", false, "not initialized (single-machine mode; run `tenrein key init` or `tenrein node join` for multi-machine)")
			}
			if rb, err := pki.LoadRosterBundle(paths.RosterFile()); err == nil && rb.Roster.Version > 0 {
				add("roster", true, fmt.Sprintf("v%d, %d nodes, %d revoked", rb.Roster.Version, len(rb.Roster.Nodes), len(rb.Roster.RevokedCerts)))
			} else {
				add("roster", false, "none")
			}
			// Network layer check.
			{
				ctx, cancel := ctxTimeout()
				st, nerr := netx.ForConfig(cfg.Network).Status(ctx)
				cancel()
				if nerr == nil && st.Online {
					add("network", true, fmt.Sprintf("%s online, ip=%s, %d peers", st.Provider, orDash(st.VirtualIP), len(st.Peers)))
				} else {
					detail := errOr(nerr)
					if st != nil && st.Detail != "" {
						detail = st.Detail
					}
					add("network", false, fmt.Sprintf("%s offline (%s)", cfg.Network.Provider, detail))
				}
			}
			reg := rulepack.NewRegistry(paths.Adapters())
			add("rule packs", len(reg.Errors()) == 0, fmt.Sprintf("%d loaded %v", len(reg.List()), errStrings(reg.Errors())))
			for _, d := range shim.Doctor(paths.ShimDir(), selfPath(), nil) {
				add("shim "+d.Name, len(d.Problems) == 0, strings.Join(append([]string{d.Resolved}, d.Problems...), "; "))
			}
			for _, h := range []string{"claude", "codex", "gemini"} {
				in, _ := hook.Get(h)
				data, err := os.ReadFile(in.Target())
				if err != nil {
					continue
				}
				installed := strings.Contains(string(data), hook.Marker) || strings.Contains(string(data), `"--harness", "codex"`)
				add("hooks "+h, installed, in.Target())
			}
			// GUI helper & OS permissions check (FR-GUI-06).
			if hbin, herr := gui.FindHelper(cfg.GUI.HelperPath); herr == nil {
				hc := gui.NewClient(hbin)
				ctx, cancel := ctxTimeout()
				perms, perr := hc.Permissions(ctx)
				cancel()
				_ = hc.Close()
				if perr == nil && perms != nil {
					ok := perms.Accessibility && perms.ScreenRecording
					detail := fmt.Sprintf("%s (ax=%v, screen=%v)", hbin, perms.Accessibility, perms.ScreenRecording)
					if len(perms.Notes) > 0 {
						detail += "; " + strings.Join(perms.Notes, " ")
					}
					add("gui helper", ok, detail)
				} else {
					add("gui helper", false, fmt.Sprintf("%s: %v", hbin, perr))
				}
			} else {
				add("gui helper", false, "not installed (optional, for GUI harnesses: `make helper`); "+strings.Join(gui.DefaultPermissionNotes(), " "))
			}

			if jsonOut {
				printJSON(cs)
				return nil
			}
			for _, c := range cs {
				mark := "✓"
				if !c.OK {
					mark = "✗"
				}
				fmt.Printf("%s %-14s %s\n", mark, c.Name, c.Detail)
			}
			return nil
		},
	}
}

func errOr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func logsCmd() *cobra.Command {
	var follow bool
	var which string
	cmd := &cobra.Command{
		Use:   "logs",
		Short: "Show node or host logs",
		RunE: func(cmd *cobra.Command, args []string) error {
			p := filepath.Join(paths.LogDir(), which+".log")
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			if st, err := f.Stat(); err == nil && st.Size() > 64<<10 {
				_, _ = f.Seek(-64<<10, io.SeekEnd)
			}
			if _, err := io.Copy(os.Stdout, f); err != nil {
				return err
			}
			for follow {
				time.Sleep(500 * time.Millisecond)
				if _, err := io.Copy(os.Stdout, f); err != nil {
					return err
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "follow")
	cmd.Flags().StringVar(&which, "which", "node", "node | host")
	return cmd
}

func uninstallCmd() *cobra.Command {
	var purge bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Restore PATH, remove shims, hooks, and login service (keeps data dir unless --purge)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if removed, err := shim.Uninstall(paths.ShimDir(), nil); err != nil {
				fmt.Fprintf(os.Stderr, "shim uninstall: %v\n", err)
			} else if len(removed) > 0 {
				fmt.Printf("removed shims and restored PATH: %s\n", strings.Join(removed, ", "))
			}
			for _, h := range []string{"claude", "codex", "gemini"} {
				if in, err := hook.Get(h); err == nil {
					if err := in.Uninstall(); err == nil {
						fmt.Printf("cleaned hooks for %s (%s)\n", h, in.Target())
					}
				}
			}
			if msg, err := uninstallService(); err == nil {
				fmt.Println(msg)
			}
			if purge {
				if err := os.RemoveAll(paths.Root()); err != nil {
					return err
				}
				fmt.Printf("removed data directory %s\n", paths.Root())
			} else {
				fmt.Printf("data directory kept at %s (pass --purge to delete keys, history, and config)\n", paths.Root())
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&purge, "purge", false, "also delete the TenRein data directory (keys, roster, config, history)")
	return cmd
}
