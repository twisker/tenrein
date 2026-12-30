package cli

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/hook"
	"github.com/twisker/tenrein/internal/host"
	"github.com/twisker/tenrein/internal/launcher"
	"github.com/twisker/tenrein/internal/node"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/protocol"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/shim"
)

func nodeCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "node", Short: "Run and manage the node daemon"}
	var verbose bool
	run := &cobra.Command{
		Use:   "run",
		Short: "Run the node daemon in the foreground",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return fmt.Errorf("config: %w", err)
			}
			if err := paths.EnsureRuntime(); err != nil {
				return err
			}
			level := slog.LevelInfo
			if verbose {
				level = slog.LevelDebug
			}
			lf, err := os.OpenFile(filepath.Join(paths.LogDir(), "node.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				return err
			}
			defer lf.Close()
			log := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stderr, lf), &slog.HandlerOptions{Level: level}))
			n, err := node.New(cfg, log)
			if err != nil {
				return err
			}
			ctx, cancel := signalContext()
			defer cancel()
			return n.Run(ctx)
		},
	}
	run.Flags().BoolVarP(&verbose, "verbose", "v", false, "debug logging")

	svc := &cobra.Command{
		Use:   "install-service",
		Short: "Run the node at login (launchd / systemd --user / Task Scheduler)",
		RunE: func(cmd *cobra.Command, args []string) error {
			msg, err := installService(selfPath())
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		},
	}
	unsvc := &cobra.Command{
		Use:   "uninstall-service",
		Short: "Remove the login service",
		RunE: func(cmd *cobra.Command, args []string) error {
			msg, err := uninstallService()
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		},
	}
	cmd.AddCommand(run, svc, unsvc)
	cmd.AddCommand(nodeMeshCmds()...)
	cmd.AddCommand(nodeInviteCmds()...)
	return cmd
}

func shimCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "shim", Short: "Manage entry-point shims (transparent harness hosting)"}
	install := &cobra.Command{
		Use:   "install <harness...>",
		Short: "Install shims, e.g. `tenrein shim install claude codex`",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := shim.Install(paths.ShimDir(), selfPath(), args)
			if res != nil {
				if jsonOut {
					printJSON(res)
				} else {
					fmt.Printf("installed shims in %s: %s\n", paths.ShimDir(), strings.Join(res.Installed, ", "))
					for _, n := range res.PathNotes {
						fmt.Println("  " + n)
					}
					for _, w := range res.Warnings {
						fmt.Println("  warning: " + w)
					}
				}
			}
			return err
		},
	}
	uninstall := &cobra.Command{
		Use:   "uninstall [harness...]",
		Short: "Remove shims (all when none given); PATH is restored when no shim is left",
		RunE: func(cmd *cobra.Command, args []string) error {
			removed, err := shim.Uninstall(paths.ShimDir(), args)
			if jsonOut {
				printJSON(map[string]any{"removed": removed})
			} else {
				fmt.Printf("removed: %s\n", strings.Join(removed, ", "))
			}
			return err
		},
	}
	list := &cobra.Command{
		Use:   "list",
		Short: "List installed shims",
		Run: func(cmd *cobra.Command, args []string) {
			names := shim.List(paths.ShimDir())
			if jsonOut {
				printJSON(names)
				return
			}
			for _, n := range names {
				fmt.Println(n)
			}
		},
	}
	doctor := &cobra.Command{
		Use:   "doctor [harness...]",
		Short: "Check what each command resolves to and whether the shim is effective",
		Run: func(cmd *cobra.Command, args []string) {
			ds := shim.Doctor(paths.ShimDir(), selfPath(), args)
			if jsonOut {
				printJSON(ds)
				return
			}
			if len(ds) == 0 {
				fmt.Println("no shims installed")
			}
			for _, d := range ds {
				mark := "✓"
				if len(d.Problems) > 0 {
					mark = "✗"
				}
				fmt.Printf("%s %s\n    resolves to: %s\n    real:        %s\n", mark, d.Name, orDash(d.Resolved), orDash(d.Real))
				for _, p := range d.Problems {
					fmt.Println("    problem: " + p)
				}
			}
		},
	}
	cmd.AddCommand(install, uninstall, list, doctor)
	return cmd
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func hookCmd() *cobra.Command {
	var harness string
	cmd := &cobra.Command{
		Use:   "hook --harness <h> [payload]",
		Short: "Hook receiver (called by harness hooks) and hook installers",
		Args:  cobra.ArbitraryArgs,
		// Never fail: a hook error must not disturb the harness.
		Run: func(cmd *cobra.Command, args []string) {
			if harness == "" {
				_ = cmd.Help()
				return
			}
			hook.Receive(harness, args)
		},
	}
	cmd.Flags().StringVar(&harness, "harness", "", "harness id (claude, codex, gemini...)")
	install := &cobra.Command{
		Use:   "install <harness>",
		Short: "Register TenRein hooks in the harness configuration (backed up first)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in, err := hook.Get(args[0])
			if err != nil {
				return err
			}
			if err := in.Install(selfPath()); err != nil {
				return err
			}
			fmt.Printf("hooks installed in %s (backup in %s)\n", in.Target(), paths.Backups())
			return nil
		},
	}
	uninstall := &cobra.Command{
		Use:   "uninstall <harness>",
		Short: "Remove TenRein hooks from the harness configuration",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			in, err := hook.Get(args[0])
			if err != nil {
				return err
			}
			if err := in.Uninstall(); err != nil {
				return err
			}
			fmt.Printf("hooks removed from %s\n", in.Target())
			return nil
		},
	}
	cmd.AddCommand(install, uninstall)
	return cmd
}

func hostCmd() *cobra.Command {
	return &cobra.Command{
		Use:                "host [--headless] [--protocol pty|acp|claude-json|codex-json] [--session-id <id>] [--account <name>] [--dir <dir>] -- <command> [args...]",
		Short:              "Run a command inside a managed PTY or structured protocol adapter",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var headless bool
			var sessionID, account, dir, protoMode string
			for len(args) > 0 {
				switch args[0] {
				case "--":
					args = args[1:]
					goto run
				case "--headless":
					headless = true
					args = args[1:]
				case "--protocol":
					if len(args) < 2 {
						return fmt.Errorf("--protocol requires a value")
					}
					protoMode = args[1]
					args = args[2:]
				case "--session-id":
					if len(args) < 2 {
						return fmt.Errorf("--session-id requires a value")
					}
					sessionID = args[1]
					args = args[2:]
				case "--account":
					if len(args) < 2 {
						return fmt.Errorf("--account requires a value")
					}
					account = args[1]
					args = args[2:]
				case "--dir":
					if len(args) < 2 {
						return fmt.Errorf("--dir requires a value")
					}
					dir = args[1]
					args = args[2:]
				default:
					goto run
				}
			}
		run:
			if len(args) == 0 {
				return fmt.Errorf("usage: tenrein host [--headless] -- <command> [args...]")
			}
			name := shim.CommandName(args[0])
			real := args[0]
			if !strings.ContainsAny(real, `/\`) {
				r, err := shim.FindReal(real, paths.ShimDir())
				if err != nil {
					return fmt.Errorf("%s: %w", real, err)
				}
				real = r
			}
			if protoMode != "" && protoMode != "pty" {
				code, err := protocol.RunHosted(protocol.RunnerOptions{
					SessionID: sessionID,
					Name:      name,
					Argv:      shim.Command(real, args[1:]),
					Real:      real,
					Cwd:       dir,
					Account:   account,
					Mode:      protocol.Mode(protoMode),
				})
				if err != nil {
					return err
				}
				os.Exit(code)
			}
			if headless {
				cfg, _ := config.Load()
				reg := rulepack.NewRegistry(paths.Adapters())
				code, err := host.Run(host.Options{
					SessionID:  sessionID,
					Name:       name,
					Argv:       shim.Command(real, args[1:]),
					Real:       real,
					Dir:        dir,
					Pack:       reg.ForCommand(name),
					Scrollback: cfg.Host.Scrollback,
					BusyPolicy: cfg.Host.BusyPolicy,
					Headless:   true,
					Account:    account,
				})
				if err != nil {
					return err
				}
				os.Exit(code)
			}
			os.Exit(launcher.Launch(name, real, shim.Command(real, args[1:])))
			return nil
		},
	}
}
