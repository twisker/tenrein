package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/hook"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/shim"
)

// nodeInviteCmds returns `tenrein node invite` and `tenrein node redeem`,
// enabling one-line, zero-round-trip remote node onboarding from the main
// controller.
func nodeInviteCmds() []*cobra.Command {
	var invName, invTTL, invPass, invAddr string
	inviteCmd := &cobra.Command{
		Use:   "invite",
		Short: "Generate a one-line invite command on the main controller so a remote machine/harness can join the mesh in one step",
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := unlockRoot(invPass)
			if err != nil {
				return err
			}
			cfg, _ := config.Load()
			if invName == "" {
				b := make([]byte, 2)
				_, _ = rand.Read(b)
				invName = "node-" + hex.EncodeToString(b)
			}
			ttl, err := parseTTL(invTTL)
			if err != nil {
				return err
			}
			if ttl <= 0 {
				ttl = 5 * 365 * 24 * time.Hour
			}

			// Pre-generate leaf keypair + signed node certificate (root key NEVER leaves controller).
			pub, priv, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return err
			}
			nodeID := pki.Fingerprint(pub)
			certPEM, cert, err := root.IssueCert(pub, pki.Claims{
				Role:       pki.RoleNode,
				DeviceName: invName,
			}, ttl)
			if err != nil {
				return err
			}
			claims, _ := pki.ExtractClaims(cert)
			keyPEM, err := pki.EncodePrivKeyPEM(priv)
			if err != nil {
				return err
			}
			_ = pki.SaveIssuedRecord(paths.IssuedCertsDir(), pki.IssuedRecord{
				Claims:    *claims,
				PubKey:    base64.StdEncoding.EncodeToString(pub),
				NotBefore: cert.NotBefore,
				NotAfter:  cert.NotAfter,
				IssuedAt:  time.Now().UTC(),
			})

			bundle, err := loadOrInitRoster(root)
			if err != nil {
				return err
			}
			// Make sure controller's own latest AddrClaim (if any) from the running local node
			// daemon is included so the remote node immediately knows how to reach the controller.
			if lc := client.Local(); lc.Alive() {
				lctx, lcancel := ctxTimeout()
				var live pki.RosterBundle
				if err := lc.Call(lctx, "roster.get", nil, &live); err == nil {
					if bundle.AddrClaims == nil {
						bundle.AddrClaims = map[string]pki.AddrClaim{}
					}
					for id, c := range live.AddrClaims {
						if cur, ok := bundle.AddrClaims[id]; !ok || c.UpdatedAt.After(cur.UpdatedAt) {
							bundle.AddrClaims[id] = c
						}
					}
				}
				lcancel()
			}
			var addrs []string
			if invAddr != "" {
				addrs = []string{invAddr}
			}
			bundle.Roster.UpsertNode(pki.RosterNode{
				ID:     nodeID,
				Name:   invName,
				PubKey: base64.StdEncoding.EncodeToString(pub),
				CertID: claims.ID,
				Addrs:  addrs,
			})
			bundle.Roster.Version++
			if err := bundle.Roster.Sign(root); err != nil {
				return err
			}
			if err := pki.SaveRosterBundle(paths.RosterFile(), bundle); err != nil {
				return err
			}

			// Push updated roster to already-running nodes.
			ctx, cancel := ctxTimeout()
			_ = client.NewPool().PushRoster(ctx, bundle)
			cancel()

			inv := pki.InviteBundle{
				Version:         1,
				NodeName:        invName,
				NodeKeyPEM:      string(keyPEM),
				NodeCertPEM:     string(certPEM),
				RootCertPEM:     string(root.CertPEM),
				Bundle:          *bundle,
				NetworkName:     cfg.Network.NetworkName,
				NetworkSecret:   cfg.Network.NetworkSecret,
				NetworkPeers:    cfg.Network.Peers,
				NetworkProvider: cfg.Network.Provider,
				ControlPort:     cfg.Network.Port,
				CreatedAt:       time.Now().UTC(),
			}
			code, err := inv.Encode()
			if err != nil {
				return err
			}
			shellCmd := fmt.Sprintf("tenrein node redeem %s", code)
			harnessPrompt := fmt.Sprintf("Use the tenrein skill to install TenRein (if not installed) and join this machine to my main controller by running: %s", shellCmd)

			if jsonOut {
				printJSON(map[string]any{
					"node_id":        nodeID,
					"node_name":      invName,
					"cert_id":        claims.ID,
					"roster_version": bundle.Roster.Version,
					"invite_code":    code,
					"command":        shellCmd,
					"harness_prompt": harnessPrompt,
				})
				return nil
			}
			fmt.Printf("✓ Invite created for %q (node id: %s, cert: %s, roster v%d)\n\n", invName, nodeID, claims.ID, bundle.Roster.Version)
			fmt.Println("Paste this single command into the remote machine (or its AI harness):")
			fmt.Printf("\n  %s\n\n", shellCmd)
			fmt.Println("Or paste this prompt directly to a remote AI harness:")
			fmt.Printf("\n  %s\n\n", harnessPrompt)
			fmt.Printf("Security note: treat this line as a private one-time credential. Revoke anytime with: tenrein node remove %s\n", nodeID)
			return nil
		},
	}
	inviteCmd.Flags().StringVar(&invName, "name", "", "display name for the remote node (default: node-<rand>)")
	inviteCmd.Flags().StringVar(&invTTL, "ttl", "5y", "node certificate validity (e.g. 5y, 365d)")
	inviteCmd.Flags().StringVar(&invAddr, "addr", "", "optional known ip:port of the remote node")
	inviteCmd.Flags().StringVar(&invPass, "passphrase", "", "root key passphrase")

	var redeemNoService, redeemNoSetup, redeemNoEasyTier bool
	var redeemName string
	var redeemPort int
	redeemCmd := &cobra.Command{
		Use:   "redeem <TRNINV1-...>",
		Short: "Redeem a one-line invite from the main controller: configures mesh, installs certs/roster, shims/hooks and starts mTLS node",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			inv, err := pki.DecodeInvite(args[0])
			if err != nil {
				return err
			}
			if err := os.MkdirAll(paths.KeysDir(), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(paths.NodeKeyFile(), []byte(inv.NodeKeyPEM), 0o600); err != nil {
				return err
			}
			if err := os.WriteFile(paths.NodeCertFile(), []byte(inv.NodeCertPEM), 0o600); err != nil {
				return err
			}
			if err := os.WriteFile(paths.RootCertFile(), []byte(inv.RootCertPEM), 0o600); err != nil {
				return err
			}
			if err := pki.SaveRosterBundle(paths.RosterFile(), &inv.Bundle); err != nil {
				return err
			}

			cfg, _ := config.Load()
			nodeName := inv.NodeName
			if redeemName != "" {
				nodeName = redeemName
			}
			if nodeName != "" {
				cfg.Node.Name = nodeName
			}
			if inv.NetworkProvider != "" && (!redeemNoEasyTier || inv.NetworkProvider != "easytier") {
				cfg.Network.Provider = inv.NetworkProvider
			}
			if redeemPort > 0 {
				cfg.Network.Port = redeemPort
			} else if inv.ControlPort > 0 && cfg.Network.Port == 7433 {
				cfg.Network.Port = inv.ControlPort
			}

			var warnings []string
			var etSvcMsg string
			// Configure & auto-install EasyTier if invite carries EasyTier credentials.
			if inv.NetworkName != "" && inv.NetworkSecret != "" {
				cfg.Network.NetworkName = inv.NetworkName
				cfg.Network.NetworkSecret = inv.NetworkSecret
				cfg.Network.Peers = inv.NetworkPeers
				tomlStr, _, gerr := netx.GenerateEasyTierTOML(netx.InitParams{
					Hostname:      cfg.Node.Name,
					NetworkName:   inv.NetworkName,
					NetworkSecret: inv.NetworkSecret,
					Peers:         inv.NetworkPeers,
				})
				if gerr == nil {
					_ = os.WriteFile(paths.NetConfigFile(), []byte(tomlStr), 0o600)
				}
				if !redeemNoEasyTier {
					ctx, cancel := signalContext()
					if _, ierr := netx.InstallEasyTier(ctx, "latest"); ierr != nil {
						warnings = append(warnings, "EasyTier auto-install: "+ierr.Error())
					}
					cancel()
					if etBin, err := netx.FindEasyTierBin("easytier-core"); err == nil {
						if msg, err := installEasyTierService(etBin, paths.NetConfigFile()); err == nil {
							etSvcMsg = msg
						}
					}
				}
			}
			if err := config.Save(cfg); err != nil {
				return err
			}

			var shimsDone, hooksDone []string
			var svcMsg string
			if !redeemNoSetup {
				probe := probeEnv()
				if len(probe.CLIHarnesses) > 0 {
					if res, err := shim.Install(paths.ShimDir(), selfPath(), probe.CLIHarnesses); res != nil {
						shimsDone = res.Installed
						if err != nil {
							warnings = append(warnings, err.Error())
						}
					}
				}
				for _, h := range probe.HookHarnesses {
					if in, err := hook.Get(h); err == nil {
						if err := in.Install(selfPath()); err == nil {
							hooksDone = append(hooksDone, h)
						}
					}
				}
				_, _ = installUnifiedSkills("", os.Getenv(paths.EnvHome) != "")
			}
			if !redeemNoService {
				if msg, err := installService(selfPath()); err != nil {
					warnings = append(warnings, "node service: "+err.Error())
				} else {
					svcMsg = msg
				}
			}

			priv, _ := pki.ParsePrivKeyPEM([]byte(inv.NodeKeyPEM))
			nodeID := pki.Fingerprint(priv.Public().(ed25519.PublicKey))
			if jsonOut {
				printJSON(map[string]any{
					"ok":               true,
					"node_id":          nodeID,
					"node_name":        cfg.Node.Name,
					"roster_version":   inv.Bundle.Roster.Version,
					"easytier_network": inv.NetworkName,
					"easytier_service": etSvcMsg,
					"shims":            shimsDone,
					"hooks":            hooksDone,
					"node_service":     svcMsg,
					"warnings":         warnings,
				})
				return nil
			}
			fmt.Printf("✓ Joined TenRein mesh as %q (node id: %s, roster v%d)\n", cfg.Node.Name, nodeID, inv.Bundle.Roster.Version)
			if inv.NetworkName != "" {
				fmt.Printf("  EasyTier network: %s (%s)\n", inv.NetworkName, paths.NetConfigFile())
			}
			if etSvcMsg != "" {
				fmt.Printf("  EasyTier service: %s\n", etSvcMsg)
			}
			if len(shimsDone) > 0 {
				fmt.Printf("  shims installed:  %s\n", strings.Join(shimsDone, ", "))
			}
			if len(hooksDone) > 0 {
				fmt.Printf("  hooks installed:  %s\n", strings.Join(hooksDone, ", "))
			}
			if svcMsg != "" {
				fmt.Printf("  node service:     %s\n", svcMsg)
			}
			for _, w := range warnings {
				fmt.Println("  note: " + w)
			}
			return nil
		},
	}
	redeemCmd.Flags().StringVar(&redeemName, "name", "", "override node display name")
	redeemCmd.Flags().IntVar(&redeemPort, "port", 0, "override node mTLS control port")
	redeemCmd.Flags().BoolVar(&redeemNoService, "no-service", false, "do not install/restart login service")
	redeemCmd.Flags().BoolVar(&redeemNoSetup, "no-setup", false, "do not install shims/hooks")
	redeemCmd.Flags().BoolVar(&redeemNoEasyTier, "no-easytier", false, "skip EasyTier download/service setup")

	return []*cobra.Command{inviteCmd, redeemCmd}
}
