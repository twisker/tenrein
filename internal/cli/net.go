package cli

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
)

func netCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "net", Short: "Configure and inspect the EasyTier virtual mesh network"}

	var netName, netSecret, ipv4, hostname string
	var peers []string
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Generate or import EasyTier network credentials and write easytier.toml",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if hostname == "" {
				hostname = cfg.Node.Name
			}
			tomlStr, resolved, err := netx.GenerateEasyTierTOML(netx.InitParams{
				Hostname:      hostname,
				NetworkName:   netName,
				NetworkSecret: netSecret,
				Peers:         peers,
				IPv4:          ipv4,
			})
			if err != nil {
				return err
			}
			if err := paths.EnsureDir(paths.Root()); err != nil {
				return err
			}
			if err := os.WriteFile(paths.NetConfigFile(), []byte(tomlStr), 0o600); err != nil {
				return err
			}
			cfg.Network.Provider = "easytier"
			cfg.Network.NetworkName = resolved.NetworkName
			cfg.Network.NetworkSecret = resolved.NetworkSecret
			cfg.Network.Peers = resolved.Peers
			if err := config.Save(cfg); err != nil {
				return err
			}
			if jsonOut {
				printJSON(map[string]any{
					"config_path":    paths.NetConfigFile(),
					"network_name":   resolved.NetworkName,
					"network_secret": resolved.NetworkSecret,
					"peers":          resolved.Peers,
				})
				return nil
			}
			fmt.Print(netx.EasyTierGuide(paths.NetConfigFile()))
			fmt.Printf("  tenrein net init --name %q --secret %q\n", resolved.NetworkName, resolved.NetworkSecret)
			return nil
		},
	}
	initCmd.Flags().StringVar(&netName, "name", "", "EasyTier network name (random if omitted)")
	initCmd.Flags().StringVar(&netSecret, "secret", "", "EasyTier network secret (random if omitted)")
	initCmd.Flags().StringSliceVar(&peers, "peer", nil, "bootstrap peer URI(s) (default: tcp://public.easytier.cn:11010)")
	initCmd.Flags().StringVar(&ipv4, "ipv4", "", "optional static virtual IP (default: DHCP)")
	initCmd.Flags().StringVar(&hostname, "hostname", "", "hostname on the EasyTier network")

	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Check EasyTier online status, virtual IP, peer P2P/relay mode, and latency",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, _ := config.Load()
			prov := netx.ForConfig(cfg.Network)
			ctx, cancel := ctxTimeout()
			defer cancel()
			st, err := prov.Status(ctx)
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(st)
				return nil
			}
			stateStr := "OFFLINE"
			if st.Online {
				stateStr = "ONLINE"
			}
			fmt.Printf("provider: %s  status: %s", st.Provider, stateStr)
			if st.VirtualIP != "" {
				fmt.Printf("  virtual IP: %s", st.VirtualIP)
			}
			if st.Hostname != "" {
				fmt.Printf("  hostname: %s", st.Hostname)
			}
			fmt.Println()
			if st.Detail != "" {
				fmt.Println("  " + st.Detail)
			}
			if len(st.Peers) > 0 {
				fmt.Println()
				tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
				fmt.Fprintln(tw, "HOSTNAME\tIP\tROUTE\tLATENCY\tTUNNEL")
				for _, p := range st.Peers {
					lat := "-"
					if p.LatencyMS > 0 {
						lat = fmt.Sprintf("%.1fms", p.LatencyMS)
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", orDash(p.Hostname), orDash(p.IP), orDash(p.Cost), lat, orDash(p.Tunnel))
				}
				_ = tw.Flush()
			}
			return nil
		},
	}

	var etVer string
	installET := &cobra.Command{
		Use:   "install-easytier",
		Short: "One-click download and install EasyTier (easytier-core & easytier-cli) into ~/.tenrein/tools",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := signalContext()
			defer cancel()
			res, err := netx.InstallEasyTier(ctx, etVer)
			if err != nil {
				return err
			}
			if jsonOut {
				printJSON(res)
				return nil
			}
			if res.AlreadyOK {
				fmt.Printf("EasyTier already installed in %s\n", res.Dir)
				return nil
			}
			fmt.Printf("✓ Installed EasyTier %s into %s\n", res.Version, res.Dir)
			for _, b := range res.Binaries {
				fmt.Println("  " + b)
			}
			return nil
		},
	}
	installET.Flags().StringVar(&etVer, "version", "latest", "EasyTier release tag (default: latest)")

	installSvc := &cobra.Command{
		Use:   "install-service",
		Short: "Register EasyTier as a background system service (using ~/.tenrein/easytier.toml)",
		RunE: func(cmd *cobra.Command, args []string) error {
			etBin, err := netx.FindEasyTierBin("easytier-core")
			if err != nil {
				return fmt.Errorf("easytier-core not found (run `tenrein net install-easytier` first)")
			}
			if _, err := os.Stat(paths.NetConfigFile()); err != nil {
				return fmt.Errorf("%s not found (run `tenrein net init` first)", paths.NetConfigFile())
			}
			msg, err := installEasyTierService(etBin, paths.NetConfigFile())
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		},
	}

	uninstallSvc := &cobra.Command{
		Use:   "uninstall-service",
		Short: "Remove the EasyTier system service",
		RunE: func(cmd *cobra.Command, args []string) error {
			msg, err := uninstallEasyTierService()
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		},
	}

	joinCmd := &cobra.Command{
		Use:   "join-cmd",
		Short: "Print the one-line command for another machine to join this EasyTier mesh",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			if cfg.Network.NetworkName == "" || cfg.Network.NetworkSecret == "" {
				return fmt.Errorf("no EasyTier network configured yet (run `tenrein net init` or `tenrein setup --controller`)")
			}
			oneLiner := fmt.Sprintf("tenrein setup --yes --mesh --net-name %q --net-secret %q", cfg.Network.NetworkName, cfg.Network.NetworkSecret)
			if jsonOut {
				printJSON(map[string]any{
					"network_name":   cfg.Network.NetworkName,
					"network_secret": cfg.Network.NetworkSecret,
					"peers":          cfg.Network.Peers,
					"command":        oneLiner,
				})
				return nil
			}
			fmt.Println(oneLiner)
			return nil
		},
	}

	cmd.AddCommand(initCmd, statusCmd, installET, installSvc, uninstallSvc, joinCmd)
	return cmd
}
