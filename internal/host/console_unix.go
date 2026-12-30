//go:build !windows

package host

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

func prepareConsole() (func(), error) { return func() {}, nil }

// watchResize propagates SIGWINCH to the PTY (FR-SHIM-04).
func (s *Session) watchResize(ctx context.Context, fd int) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGWINCH)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
			if cols, rows, err := term.GetSize(fd); err == nil {
				s.resize(cols, rows)
			}
		}
	}
}

// forwardSignals relays termination signals sent to the host to the child.
// Keyboard signals (Ctrl-C, Ctrl-Z) never reach us in raw mode; they travel
// through the PTY as bytes, exactly as without TenRein.
func (s *Session) forwardSignals(ctx context.Context) {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case sig := <-ch:
			if p, err := os.FindProcess(s.proc.Pid()); err == nil {
				_ = p.Signal(sig)
			}
		}
	}
}
