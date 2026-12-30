//go:build !windows

package ptyx

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

type unixProc struct {
	cmd    *exec.Cmd
	master *os.File
}

func start(o Options) (Process, error) {
	if len(o.Argv) == 0 {
		return nil, errors.New("ptyx: empty argv")
	}
	cmd := exec.Command(o.Argv[0], o.Argv[1:]...)
	cmd.Env = o.Env
	cmd.Dir = o.Dir
	master, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(o.Cols), Rows: uint16(o.Rows)})
	if err != nil {
		return nil, err
	}
	return &unixProc{cmd: cmd, master: master}, nil
}

func (p *unixProc) Read(b []byte) (int, error) {
	n, err := p.master.Read(b)
	// Linux returns EIO once every slave fd is closed; treat as EOF.
	if err != nil && errors.Is(err, syscall.EIO) {
		return n, errEOF
	}
	return n, err
}

func (p *unixProc) Write(b []byte) (int, error) { return p.master.Write(b) }

func (p *unixProc) Resize(cols, rows int) error {
	return pty.Setsize(p.master, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

func (p *unixProc) Pid() int { return p.cmd.Process.Pid }

func (p *unixProc) Wait() (int, error) {
	err := p.cmd.Wait()
	if p.cmd.ProcessState == nil {
		return -1, err
	}
	if ws, ok := p.cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()), nil
	}
	return p.cmd.ProcessState.ExitCode(), nil
}

func (p *unixProc) Kill() error { return p.cmd.Process.Kill() }

func (p *unixProc) Close() error { return p.master.Close() }
