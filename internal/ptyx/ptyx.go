// Package ptyx starts a child process attached to a pseudo-terminal with a
// single API over Unix PTYs (creack/pty) and Windows ConPTY (go-pty).
package ptyx

import "io"

// Process is a child process attached to a PTY. Reads return the child's
// terminal output; writes are delivered as terminal input.
type Process interface {
	io.ReadWriter
	// Resize changes the PTY window size.
	Resize(cols, rows int) error
	// Pid returns the child's process id.
	Pid() int
	// Wait blocks until the child exits and returns its exit code.
	Wait() (int, error)
	// Kill forcibly terminates the child.
	Kill() error
	// Close releases the PTY.
	Close() error
}

// Options configure Start.
type Options struct {
	Argv []string // Argv[0] must be an absolute path or resolvable name
	Env  []string // nil inherits the current environment
	Dir  string
	Cols int
	Rows int
}

func (o *Options) defaults() {
	if o.Cols <= 0 {
		o.Cols = 80
	}
	if o.Rows <= 0 {
		o.Rows = 24
	}
}

// Start launches the process.
func Start(o Options) (Process, error) {
	o.defaults()
	return start(o)
}
