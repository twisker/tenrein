// Package launcher is the entry point used when the tenrein binary is
// invoked under a harness name (claude, codex, ...). It decides between
// managed hosting and plain passthrough, and never lets a TenRein failure
// get in the way of running the real program (PRD principle 4).
package launcher

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/host"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/shim"
)

// Main runs the shim for argv0 with args and returns the exit code.
func Main(argv0 string, args []string) int {
	name := shim.CommandName(argv0)
	real, err := shim.FindReal(name, paths.ShimDir())
	if err != nil {
		fmt.Fprintf(os.Stderr, "tenrein: %s: %v\n", name, err)
		return 127
	}
	argv := shim.Command(real, args)
	return Launch(name, real, argv)
}

// Launch runs argv for harness name, hosted when possible.
func Launch(name, real string, argv []string) int {
	log := openLog()
	interactive := term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
	switch {
	case os.Getenv(shim.EnvDisable) != "":
		return Direct(name, real, argv)
	case shim.IsActive(name):
		// The real program (or a wrapper) re-invoked its own name.
		return Direct(name, real, argv)
	case !interactive:
		// Pipes and scripts keep exact stdio semantics (FR-SHIM-06).
		return Direct(name, real, argv)
	}

	cfg, _ := config.Load()
	reg := rulepack.NewRegistry(paths.Adapters())
	pack := reg.ForCommand(name)
	code, err := host.Run(host.Options{
		Name:        name,
		Argv:        argv,
		Real:        real,
		Pack:        pack,
		Scrollback:  cfg.Host.Scrollback,
		BusyPolicy:  cfg.Host.BusyPolicy,
		DetachOnHUP: cfg.Host.DetachOnHUP,
		Log:         log,
	})
	if err != nil {
		if errors.Is(err, host.ErrStart) {
			log.Warn("host start failed; falling back to direct exec", "name", name, "err", err)
			return Direct(name, real, argv)
		}
		log.Warn("host", "name", name, "err", err)
	}
	return code
}

func openLog() *slog.Logger {
	if err := paths.EnsureDir(paths.LogDir()); err != nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	f, err := os.OpenFile(filepath.Join(paths.LogDir(), "host.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: slog.LevelInfo})).With("pid", os.Getpid())
}

// directEnv marks the environment so nested invocations skip the shim.
func directEnv(name, real string) []string {
	env := shim.MarkActive(os.Environ(), name)
	return shim.MarkUsed(env, real)
}
