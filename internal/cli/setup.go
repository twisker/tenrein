package cli

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/gui"
	"github.com/twisker/tenrein/internal/hook"
	"github.com/twisker/tenrein/internal/i18n"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/shim"
)

// EnvProbe holds automatically discovered environment facts used to infer
// sensible zero-input defaults in `tenrein setup`.
type EnvProbe struct {
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	InferredName  string   `json:"inferred_name"`
	InferredLang  string   `json:"inferred_lang"`
	CLIHarnesses  []string `json:"cli_harnesses"`
	HookHarnesses []string `json:"hook_harnesses"`
	GUIApps       []string `json:"gui_apps,omitempty"`
	HasGUIHelper  bool     `json:"has_gui_helper"`
	HasTmux       bool     `json:"has_tmux"`
	HasEasyTier   bool     `json:"has_easytier"`
	NodeRunning   bool     `json:"node_running"`
	HasRootKey    bool     `json:"has_root_key"`
	HasNodeCert   bool     `json:"has_node_cert"`
}

func probeEnv() EnvProbe {
	cfg, _ := config.Load()
	p := EnvProbe{
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		InferredName: cfg.Node.Name,
		InferredLang: string(i18n.Detect(cfg.UI.Lang)),
		NodeRunning:  client.Local().Alive(),
	}
	for _, h := range []string{"claude", "codex", "gemini", "agy"} {
		if _, err := shim.FindReal(h, paths.ShimDir()); err == nil {
			p.CLIHarnesses = append(p.CLIHarnesses, h)
		}
	}
	for _, h := range []string{"claude", "codex", "gemini"} {
		if _, err := shim.FindReal(h, paths.ShimDir()); err == nil {
			p.HookHarnesses = append(p.HookHarnesses, h)
			continue
		}
		if in, err := hook.Get(h); err == nil {
			if _, err := os.Stat(filepath.Dir(in.Target())); err == nil {
				p.HookHarnesses = append(p.HookHarnesses, h)
			}
		}
	}
	if runtime.GOOS == "darwin" {
		for _, app := range []string{"Antigravity", "Claude", "ChatGPT", "Codex"} {
			if _, err := os.Stat(filepath.Join("/Applications", app+".app")); err == nil {
				p.GUIApps = append(p.GUIApps, app)
			}
		}
	}
	_, errHelper := gui.FindHelper(cfg.GUI.HelperPath)
	p.HasGUIHelper = errHelper == nil
	_, errTmux := exec.LookPath("tmux")
	p.HasTmux = errTmux == nil
	_, errETCore := netx.FindEasyTierBin("easytier-core")
	_, errETCLI := netx.FindEasyTierBin("easytier-cli")
	p.HasEasyTier = errETCore == nil && errETCLI == nil
	_, errRK := os.Stat(paths.RootKeyFile())
	p.HasRootKey = errRK == nil
	_, errNC := os.Stat(paths.NodeCertFile())
	p.HasNodeCert = errNC == nil
	return p
}

// SetupReport summarizes every automated action performed by `tenrein setup`.
type SetupReport struct {
	Probe            EnvProbe `json:"probe"`
	ConfigPath       string   `json:"config_path"`
	ShimsInstalled   []string `json:"shims_installed,omitempty"`
	HooksInstalled   []string `json:"hooks_installed,omitempty"`
	ServiceInstalled string   `json:"service_installed,omitempty"`
	EasyTierPath     string   `json:"easytier_config,omitempty"`
	EasyTierNet      string   `json:"easytier_network,omitempty"`
	EasyTierSecret   string   `json:"easytier_secret,omitempty"`
	RootKeyID        string   `json:"root_key_id,omitempty"`
	Warnings         []string `json:"warnings,omitempty"`
}

func setupCmd() *cobra.Command {
	var (
		yes        bool
		detectOnly bool
		noService  bool
		noShims    bool
		noHooks    bool
		withMesh   bool
		asCtrl     bool
		nodeName   string
		netName    string
		netSecret  string
		harnesses  []string
	)

	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Zero-friction auto-setup: detects installed harnesses, configures defaults, shims, hooks, service (and optional EasyTier mesh)",
		RunE: func(cmd *cobra.Command, args []string) error {
			probe := probeEnv()
			if detectOnly {
				if jsonOut {
					printJSON(probe)
					return nil
				}
				fmt.Printf("Detected environment (%s/%s):\n", probe.OS, probe.Arch)
				fmt.Printf("  node name:     %s\n", probe.InferredName)
				fmt.Printf("  language:      %s\n", probe.InferredLang)
				fmt.Printf("  CLI harnesses: %s\n", orNone(probe.CLIHarnesses))
				fmt.Printf("  hook targets:  %s\n", orNone(probe.HookHarnesses))
				fmt.Printf("  GUI apps:      %s (helper installed: %v)\n", orNone(probe.GUIApps), probe.HasGUIHelper)
				fmt.Printf("  tmux:          %v\n", probe.HasTmux)
				fmt.Printf("  EasyTier:      %v\n", probe.HasEasyTier)
				return nil
			}
			_ = yes

			rep := SetupReport{Probe: probe, ConfigPath: paths.Config()}

			// 1. Write config.toml with inferred defaults (preserving any existing values).
			cfg, err := config.Load()
			if err != nil {
				rep.Warnings = append(rep.Warnings, "config load: "+err.Error())
			}
			if nodeName != "" {
				cfg.Node.Name = nodeName
			}
			if err := config.Save(cfg); err != nil {
				return fmt.Errorf("save config: %w", err)
			}

			// 2. Install shims for detected (or requested) CLI harnesses.
			if !noShims {
				targets := harnesses
				if len(targets) == 0 {
					targets = probe.CLIHarnesses
				}
				if len(targets) > 0 {
					res, serr := shim.Install(paths.ShimDir(), selfPath(), targets)
					if res != nil {
						rep.ShimsInstalled = res.Installed
						rep.Warnings = append(rep.Warnings, res.Warnings...)
					}
					if serr != nil {
						rep.Warnings = append(rep.Warnings, "shim install: "+serr.Error())
					}
				}
			}

			// 3. Install hooks automatically for detected hook-capable harnesses.
			if !noHooks {
				for _, h := range probe.HookHarnesses {
					in, herr := hook.Get(h)
					if herr != nil {
						continue
					}
					if err := in.Install(selfPath()); err != nil {
						rep.Warnings = append(rep.Warnings, fmt.Sprintf("hook %s: %v", h, err))
					} else {
						rep.HooksInstalled = append(rep.HooksInstalled, h)
					}
				}
			}

			// 4. Optional multi-machine mesh auto-setup (EasyTier + PKI).
			if withMesh || asCtrl || netName != "" {
				ctx, cancel := signalContext()
				if !probe.HasEasyTier {
					if _, ierr := netx.InstallEasyTier(ctx, "latest"); ierr != nil {
						rep.Warnings = append(rep.Warnings, "EasyTier auto-install failed (you can install manually or run `tenrein net install-easytier`): "+ierr.Error())
					}
				}
				cancel()
				tomlStr, resolved, gerr := netx.GenerateEasyTierTOML(netx.InitParams{
					Hostname:      cfg.Node.Name,
					NetworkName:   netName,
					NetworkSecret: netSecret,
				})
				if gerr == nil {
					if werr := os.WriteFile(paths.NetConfigFile(), []byte(tomlStr), 0o600); werr == nil {
						rep.EasyTierPath = paths.NetConfigFile()
						rep.EasyTierNet = resolved.NetworkName
						rep.EasyTierSecret = resolved.NetworkSecret
						cfg.Network.Provider = "easytier"
						cfg.Network.NetworkName = resolved.NetworkName
						cfg.Network.NetworkSecret = resolved.NetworkSecret
						cfg.Network.Peers = resolved.Peers
						_ = config.Save(cfg)
					}
				}
				if asCtrl && !probe.HasRootKey {
					if root, rerr := pki.GenerateRoot(); rerr == nil {
						if serr := pki.SaveRoot(paths.RootKeyFile(), paths.RootCertFile(), root, ""); serr == nil {
							if r, nerr := pki.NewRoster(root); nerr == nil {
								_ = pki.SaveRosterBundle(paths.RosterFile(), &pki.RosterBundle{Roster: *r, AddrClaims: map[string]pki.AddrClaim{}})
							}
							pub, priv, _ := ed25519.GenerateKey(rand.Reader)
							if certPEM, cert, cerr := root.IssueCert(pub, pki.Claims{Role: pki.RoleController, DeviceName: cfg.Node.Name, Scopes: []string{"admin"}}, 365*24*time.Hour); cerr == nil {
								claims, _ := pki.ExtractClaims(cert)
								keyPEM, _ := pki.EncodePrivKeyPEM(priv)
								_ = os.WriteFile(paths.DeviceKeyFile(), keyPEM, 0o600)
								_ = os.WriteFile(paths.DeviceCertFile(), certPEM, 0o600)
								_ = pki.SaveIssuedRecord(paths.IssuedCertsDir(), pki.IssuedRecord{
									Claims: *claims, PubKey: base64.StdEncoding.EncodeToString(pub),
									NotBefore: cert.NotBefore, NotAfter: cert.NotAfter, IssuedAt: time.Now().UTC(),
								})
							}
							rep.RootKeyID = root.ID()
						}
					}
				}
			}

			// 5. Register login daemon so TenRein starts automatically.
			if !noService {
				if msg, serr := installService(selfPath()); serr != nil {
					rep.Warnings = append(rep.Warnings, "login service: "+serr.Error()+" (you can run `tenrein node run` manually)")
				} else {
					rep.ServiceInstalled = msg
				}
			}

			if jsonOut {
				printJSON(rep)
				return nil
			}
			printSetupSummary(rep, i18n.Detect(cfg.UI.Lang))
			return nil
		},
	}

	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "accept all auto-inferred defaults without prompting")
	cmd.Flags().BoolVar(&detectOnly, "detect", false, "only inspect the environment and print inferred defaults")
	cmd.Flags().BoolVar(&noService, "no-service", false, "do not install/start the login service")
	cmd.Flags().BoolVar(&noShims, "no-shims", false, "skip installing shims")
	cmd.Flags().BoolVar(&noHooks, "no-hooks", false, "skip installing hooks")
	cmd.Flags().BoolVar(&withMesh, "mesh", false, "also install & configure EasyTier virtual mesh")
	cmd.Flags().BoolVar(&asCtrl, "controller", false, "initialize this machine as the multi-machine controller (root key + EasyTier)")
	cmd.Flags().StringVar(&nodeName, "name", "", "override inferred node name")
	cmd.Flags().StringVar(&netName, "net-name", "", "join an existing EasyTier network name")
	cmd.Flags().StringVar(&netSecret, "net-secret", "", "join an existing EasyTier network secret")
	cmd.Flags().StringSliceVar(&harnesses, "harnesses", nil, "override auto-detected CLI harnesses to shim")
	return cmd
}

func orNone(xs []string) string {
	if len(xs) == 0 {
		return "(none)"
	}
	return strings.Join(xs, ", ")
}

func printSetupSummary(rep SetupReport, lang i18n.Lang) {
	if lang == i18n.ZH {
		fmt.Println("✓ TenRein 自动初始化完成（已自动探测环境并采用合理缺省值）：")
		fmt.Printf("  配置文件：   %s（节点名：%s）\n", rep.ConfigPath, rep.Probe.InferredName)
		fmt.Printf("  已装入口替换：%s\n", orNone(rep.ShimsInstalled))
		fmt.Printf("  已装 Hooks： %s\n", orNone(rep.HooksInstalled))
		if rep.ServiceInstalled != "" {
			fmt.Printf("  后台服务：   %s\n", rep.ServiceInstalled)
		}
		if rep.EasyTierPath != "" {
			fmt.Printf("  EasyTier：   %s（网络：%s）\n", rep.EasyTierPath, rep.EasyTierNet)
			fmt.Printf("  其他机器加入：tenrein setup --yes --mesh --net-name %q --net-secret %q\n", rep.EasyTierNet, rep.EasyTierSecret)
		}
		if rep.RootKeyID != "" {
			fmt.Printf("  根密钥：     %s（建议导出备份：tenrein key export -o root-backup.json）\n", rep.RootKeyID)
		}
		for _, w := range rep.Warnings {
			fmt.Println("  提示：" + w)
		}
		fmt.Println("\n随时修改任何缺省配置：tenrein config show | tenrein config set <key> <value>")
		fmt.Println("现在重开一个终端照常启动 claude/codex，然后运行：trn tui  或  trn desktop  或  trn web")
		return
	}
	fmt.Println("✓ TenRein auto-setup complete (sensible defaults inferred from your environment):")
	fmt.Printf("  config:    %s (node name: %s)\n", rep.ConfigPath, rep.Probe.InferredName)
	fmt.Printf("  shims:     %s\n", orNone(rep.ShimsInstalled))
	fmt.Printf("  hooks:     %s\n", orNone(rep.HooksInstalled))
	if rep.ServiceInstalled != "" {
		fmt.Printf("  service:   %s\n", rep.ServiceInstalled)
	}
	if rep.EasyTierPath != "" {
		fmt.Printf("  EasyTier:  %s (network: %s)\n", rep.EasyTierPath, rep.EasyTierNet)
		fmt.Printf("  other nodes: tenrein setup --yes --mesh --net-name %q --net-secret %q\n", rep.EasyTierNet, rep.EasyTierSecret)
	}
	if rep.RootKeyID != "" {
		fmt.Printf("  root key:  %s (back up with `tenrein key export -o root-backup.json`)\n", rep.RootKeyID)
	}
	for _, w := range rep.Warnings {
		fmt.Println("  note: " + w)
	}
	fmt.Println("\nAdjust any default anytime: tenrein config show | tenrein config set <key> <value>")
	fmt.Println("Open a new terminal, launch claude/codex as usual, then run: trn tui | trn desktop | trn web")
}
