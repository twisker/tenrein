//go:build !windows

package host

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/ptyx"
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
			if s.detached.Load() {
				continue
			}
			if cols, rows, err := term.GetSize(fd); err == nil {
				s.resize(cols, rows)
			}
		}
	}
}

// forwardSignals relays termination signals to the child. When DetachOnHUP
// is enabled (FR-SHIM-14), SIGHUP detaches from the local terminal so the
// harness keeps running in the background and can be re-attached later.
func (s *Session) forwardSignals(ctx context.Context, restore func()) {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case sig := <-ch:
			if sig == syscall.SIGHUP && (s.opts.DetachOnHUP || s.opts.Headless) {
				s.detached.Store(true)
				restore()
				s.log.Info("detached from terminal on SIGHUP; session continues in background")
				continue
			}
			if cur := s.currentProc(); cur != nil {
				if p, err := os.FindProcess(cur.Pid()); err == nil {
					_ = p.Signal(sig)
				}
			}
		}
	}
}

// stopProcess gracefully asks the child to exit before falling back to Kill.
func stopProcess(cur ptyx.Process) {
	pid := cur.Pid()
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Signal(syscall.SIGTERM)
	}
	go func() {
		time.Sleep(2 * time.Second)
		_ = cur.Kill()
	}()
}
