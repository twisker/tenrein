//go:build windows

package ptyx

import (
	"errors"

	gopty "github.com/aymanbagabas/go-pty"
)

type winProc struct {
	pty gopty.Pty
	cmd *gopty.Cmd
}

func start(o Options) (Process, error) {
	if len(o.Argv) == 0 {
		return nil, errors.New("ptyx: empty argv")
	}
	p, err := gopty.New()
	if err != nil {
		return nil, err
	}
	if err := p.Resize(o.Cols, o.Rows); err != nil {
		p.Close()
		return nil, err
	}
	cmd := p.Command(o.Argv[0], o.Argv[1:]...)
	cmd.Env = o.Env
	cmd.Dir = o.Dir
	if err := cmd.Start(); err != nil {
		p.Close()
		return nil, err
	}
	return &winProc{pty: p, cmd: cmd}, nil
}

func (p *winProc) Read(b []byte) (int, error)  { return p.pty.Read(b) }
func (p *winProc) Write(b []byte) (int, error) { return p.pty.Write(b) }
func (p *winProc) Resize(cols, rows int) error { return p.pty.Resize(cols, rows) }
func (p *winProc) Pid() int                    { return p.cmd.Process.Pid }
func (p *winProc) Kill() error                 { return p.cmd.Process.Kill() }

func (p *winProc) Wait() (int, error) {
	err := p.cmd.Wait()
	if p.cmd.ProcessState == nil {
		return -1, err
	}
	return p.cmd.ProcessState.ExitCode(), nil
}

// Close closes the pseudo console, which also unblocks pending reads.
func (p *winProc) Close() error { return p.pty.Close() }
