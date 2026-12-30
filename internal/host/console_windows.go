//go:build windows

package host

import (
	"context"
	"os"
	"os/signal"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/ptyx"
)

func prepareConsole() (func(), error) {
	out := windows.Handle(os.Stdout.Fd())
	var outMode uint32
	haveOut := windows.GetConsoleMode(out, &outMode) == nil
	if haveOut {
		_ = windows.SetConsoleMode(out, outMode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
	}
	oldCP, _ := windows.GetConsoleCP()
	oldOutCP, _ := windows.GetConsoleOutputCP()
	_ = windows.SetConsoleCP(65001)
	_ = windows.SetConsoleOutputCP(65001)
	return func() {
		if haveOut {
			_ = windows.SetConsoleMode(out, outMode)
		}
		if oldCP != 0 {
			_ = windows.SetConsoleCP(oldCP)
		}
		if oldOutCP != 0 {
			_ = windows.SetConsoleOutputCP(oldOutCP)
		}
	}, nil
}

func (s *Session) watchResize(ctx context.Context, fd int) {
	lastC, lastR, _ := term.GetSize(fd)
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if s.detached.Load() {
				continue
			}
			c, r, err := term.GetSize(fd)
			if err == nil && (c != lastC || r != lastR) {
				lastC, lastR = c, r
				s.resize(c, r)
			}
		}
	}
}

func (s *Session) forwardSignals(ctx context.Context, _ func()) {
	ch := make(chan os.Signal, 4)
	signal.Notify(ch, os.Interrupt)
	defer signal.Stop(ch)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ch:
		}
	}
}

func stopProcess(cur ptyx.Process) {
	_ = cur.Kill()
}
