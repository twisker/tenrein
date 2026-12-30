// Package cli wires every `tenrein` subcommand (PRD §11).
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/version"
)

var jsonOut bool

// Execute runs the CLI and returns the process exit code.
func Execute() int {
	root := &cobra.Command{
		Use:           "tenrein",
		Short:         "TenRein (十驾) — one console for every AI harness on every machine",
		Long:          "TenRein (十驾): 驽马十驾，功在不舍。\nMy horses may be slow, but I hold ten reins — success lies in perseverance.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.String(),
	}
	root.SetVersionTemplate("{{.Version}}\n")
	root.PersistentFlags().BoolVar(&jsonOut, "json", false, "machine-readable JSON output")
	root.AddCommand(
		versionCmd(),
		whoamiCmd(),
		setupCmd(),
		skillCmd(),
		configCmd(),
		keyCmd(),
		certCmd(),
		netCmd(),
		nodeCmd(),
		shimCmd(),
		hookCmd(),
		hostCmd(),
		adapterCmd(),
		accountCmd(),
		switchCmd(),
		handoffCmd(),
		launchCmd(),
		browserCmd(),
		batchCmd(),
		notifyCmd(),
		tuiCmd(),
		webCmd(),
		desktopCmd(),
		doctorCmd(),
		logsCmd(),
		auditCmd(),
		uninstallCmd(),
	)
	root.AddCommand(instanceCmds()...)

	if err := root.Execute(); err != nil {
		var pe *proto.Error
		switch {
		case errors.As(err, &pe):
			fmt.Fprintf(os.Stderr, "tenrein: %s\n", pe.Message)
			if names, ok := pe.Data.([]any); ok {
				for _, n := range names {
					fmt.Fprintf(os.Stderr, "  %v\n", n)
				}
			}
			if pe.Code == proto.CodeAlreadyHandled {
				return 3
			}
		case errors.Is(err, client.ErrNodeDown):
			fmt.Fprintf(os.Stderr, "tenrein: %v\n", err)
			return 2
		default:
			fmt.Fprintf(os.Stderr, "tenrein: %v\n", err)
		}
		return 1
	}
	return 0
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		Run: func(cmd *cobra.Command, args []string) {
			if jsonOut {
				printJSON(map[string]any{"version": version.Version, "commit": version.Commit, "protocol": version.ProtocolVersion})
				return
			}
			fmt.Println(version.String())
		},
	}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// signalContext is cancelled on Ctrl-C / SIGTERM.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// selfPath returns the absolute, symlink-resolved path of this binary.
func selfPath() string {
	p, err := os.Executable()
	if err != nil {
		return "tenrein"
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}
