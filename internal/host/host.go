// Package host runs a harness inside a managed PTY (PRD §7.3): transparent
// terminal passthrough, a virtual screen for state detection, input
// injection, live attach, and a per-session socket the node talks to.
package host

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/term"

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/ptyx"
	"github.com/twisker/tenrein/internal/rulepack"
	"github.com/twisker/tenrein/internal/shim"
	"github.com/twisker/tenrein/internal/state"
	"github.com/twisker/tenrein/internal/version"
)

// EnvSession is exported to the child so hooks can be correlated with the
// host session that launched the harness.
const EnvSession = "TENREIN_SESSION_ID"

// ErrStart means the child was never started; the caller should fall back
// to running the real program directly (FR-SHIM-05).
var ErrStart = errors.New("host: failed before starting child")

// Options configure a host session.
type Options struct {
	Name       string   // harness command name, e.g. "claude"
	Argv       []string // full argv of the real program
	Real       string   // resolved real executable
	Pack       *rulepack.Pack
	Scrollback int
	// BusyPolicy decides what happens to remote input while the local user
	// is typing: "queue" (default) or "reject".
	BusyPolicy string
	Log        *slog.Logger
}

// Session is a running host.
type Session struct {
	opts  Options
	info  proto.HostInfo
	proc  ptyx.Process
	scr   *Screen
	log   *slog.Logger
	start time.Time

	lastLocal atomic.Int64 // unix nano of last local keystroke
	writeMu   sync.Mutex   // serialises writes into the PTY
	// resetDeb is set after remote input: the node then holds a provisional
	// state, so the next stable screen classification must be re-emitted
	// even if it equals the previous one.
	resetDeb atomic.Bool

	mu       sync.Mutex
	cur      state.Report
	summary  string
	subs     map[chan proto.HostEvent]struct{}
	attaches map[chan []byte]struct{}
	exited   bool
	exitCode int
	done     chan struct{}
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Run executes the harness under a PTY and returns its exit code. If it
// returns ErrStart (wrapped), nothing was started and the caller must run
// the real program itself.
func Run(opts Options) (int, error) {
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if opts.Scrollback <= 0 {
		opts.Scrollback = 5000
	}
	stdinFd := int(os.Stdin.Fd())
	stdoutFd := int(os.Stdout.Fd())
	cols, rows, err := term.GetSize(stdoutFd)
	if err != nil {
		cols, rows = 80, 24
	}

	id := newID()
	cwd, _ := os.Getwd()
	env := os.Environ()
	env = shim.MarkActive(env, opts.Name)
	if opts.Real != "" {
		env = shim.MarkUsed(env, opts.Real)
	}
	env = append(env, EnvSession+"="+id)

	restoreConsole, err := prepareConsole()
	if err != nil {
		return 0, fmt.Errorf("%w: console: %v", ErrStart, err)
	}
	proc, err := ptyx.Start(ptyx.Options{Argv: opts.Argv, Env: env, Dir: cwd, Cols: cols, Rows: rows})
	if err != nil {
		restoreConsole()
		return 0, fmt.Errorf("%w: pty: %v", ErrStart, err)
	}

	s := &Session{
		opts:     opts,
		proc:     proc,
		scr:      NewScreen(cols, rows, opts.Scrollback),
		log:      opts.Log,
		start:    time.Now(),
		cur:      state.Report{Status: state.Running, Source: state.SrcProcess, At: time.Now(), Reason: "session started"},
		subs:     map[chan proto.HostEvent]struct{}{},
		attaches: map[chan []byte]struct{}{},
		done:     make(chan struct{}),
	}
	s.info = proto.HostInfo{
		SessionID: id, Harness: opts.Name, Pack: opts.Pack.ID, Argv: opts.Argv, Real: opts.Real,
		Cwd: cwd, PID: proc.Pid(), HostPID: os.Getpid(), StartedAt: s.start,
		Cols: cols, Rows: rows, Version: version.Version,
	}

	// From here on the child is running: every failure is logged, never fatal.
	var oldState *term.State
	if term.IsTerminal(stdinFd) {
		if st, err := term.MakeRaw(stdinFd); err == nil {
			oldState = st
		} else {
			s.log.Warn("raw mode failed", "err", err)
		}
	}
	restore := func() {
		if oldState != nil {
			_ = term.Restore(stdinFd, oldState)
		}
		restoreConsole()
	}

	ctx, cancel := context.WithCancel(context.Background())
	outputDone := make(chan struct{})
	go s.pumpOutput(outputDone)
	go s.pumpInput()
	go s.watchResize(ctx, stdoutFd)
	go s.forwardSignals(ctx)
	go s.evalLoop(ctx)
	if err := s.serve(ctx); err != nil {
		s.log.Warn("session socket unavailable; running unmanaged", "err", err)
	}

	code, werr := proc.Wait()
	if werr != nil {
		s.log.Warn("wait", "err", werr)
	}
	// Let trailing output flush, then close the PTY to end the pump.
	select {
	case <-outputDone:
	case <-time.After(300 * time.Millisecond):
	}
	_ = proc.Close()

	s.mu.Lock()
	s.exited, s.exitCode = true, code
	s.mu.Unlock()
	reason := fmt.Sprintf("exit code %d", code)
	s.publish(proto.HostEvent{Type: "exit", At: time.Now(), ExitCode: &code,
		State: &state.Report{Status: state.Stopped, Source: state.SrcProcess, At: time.Now(), Reason: reason}})
	close(s.done)
	time.Sleep(150 * time.Millisecond) // give subscribers a moment to read the exit event
	cancel()
	restore()
	_ = os.Remove(paths.HostSocket(id))
	return code, nil
}

// pumpOutput copies child output to the local terminal, the virtual screen
// and every attached client.
func (s *Session) pumpOutput(done chan struct{}) {
	defer close(done)
	buf := make([]byte, 32*1024)
	for {
		n, err := s.proc.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = os.Stdout.Write(chunk)
			_, _ = s.scr.Write(chunk)
			s.broadcast(chunk)
		}
		if err != nil {
			return
		}
	}
}

// pumpInput forwards local keystrokes to the child.
func (s *Session) pumpInput() {
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			s.lastLocal.Store(time.Now().UnixNano())
			s.writeMu.Lock()
			_, _ = s.proc.Write(buf[:n])
			s.writeMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	_ = s.proc.Resize(cols, rows)
	s.scr.Resize(cols, rows)
	s.mu.Lock()
	s.info.Cols, s.info.Rows = cols, rows
	s.mu.Unlock()
}

// localBusy reports whether the local user typed within the guard window.
func (s *Session) localBusy() bool {
	last := s.lastLocal.Load()
	return last != 0 && time.Since(time.Unix(0, last)) < 500*time.Millisecond
}

// Inject writes remote input into the PTY (FR-SHIM-09).
func (s *Session) Inject(ctx context.Context, req proto.InputRequest) (queued bool, err error) {
	var data []byte
	data = append(data, req.Raw...)
	a := rulepack.Action{Text: req.Text, Keys: req.Keys, Submit: req.Submit}
	b, err := a.Bytes()
	if err != nil {
		return false, err
	}
	data = append(data, b...)
	if len(data) == 0 {
		return false, nil
	}
	if !req.Force && s.localBusy() {
		if s.opts.BusyPolicy == "reject" {
			return false, errBusy
		}
		queued = true
		deadline := time.Now().Add(5 * time.Second)
		for s.localBusy() {
			if time.Now().After(deadline) {
				return true, errBusy
			}
			select {
			case <-ctx.Done():
				return true, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	defer s.resetDeb.Store(true)
	// Text and the submitting Enter are written separately: many TUIs treat
	// a single burst ending in \r as a paste and keep the newline literal.
	if req.Submit && len(data) > 1 {
		if _, err := s.proc.Write(data[:len(data)-1]); err != nil {
			return queued, err
		}
		time.Sleep(60 * time.Millisecond)
		_, err = s.proc.Write(data[len(data)-1:])
		return queued, err
	}
	_, err = s.proc.Write(data)
	return queued, err
}

var errBusy = errors.New("local user is typing")

// evalLoop runs the screen rules and summariser.
func (s *Session) evalLoop(ctx context.Context) {
	p := s.opts.Pack
	deb := state.NewDebouncer(p.Debounce(), p.MinDuration())
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	var lastSummaryAt time.Time
	var lastActivityAt time.Time
	var lastGen uint64
	lastClass := state.Unknown
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if s.resetDeb.Swap(false) {
				deb = state.NewDebouncer(p.Debounce(), p.MinDuration())
			}
			if gen := s.scr.Generation(); gen != lastGen {
				lastGen = gen
				if now.Sub(lastActivityAt) >= 30*time.Second {
					lastActivityAt = now
					s.publish(proto.HostEvent{Type: "activity", At: now})
				}
			}
			if s.scr.TakeDirty() {
				text := s.scr.Text()
				m, _ := p.Evaluate(text)
				lastClass = m.State
				if now.Sub(lastSummaryAt) > time.Second {
					lastSummaryAt = now
					if sum := Summarize(text, p); sum != "" {
						s.setSummary(sum)
					}
				}
				if m.State != state.Unknown {
					s.observe(deb, m, now)
				}
			} else if lastClass != state.Unknown {
				// No new output: let a pending candidate mature.
				s.observe(deb, rulepack.Match{State: lastClass}, now)
			}
		}
	}
}

func (s *Session) observe(deb *state.Debouncer, m rulepack.Match, now time.Time) {
	st, changed := deb.Observe(m.State, now)
	if !changed {
		return
	}
	r := state.Report{Status: st, Source: state.SrcScreen, At: now, Extract: m.Extract,
		Reason: fmt.Sprintf("screen rule #%d", m.Rule)}
	s.mu.Lock()
	s.cur = r
	s.mu.Unlock()
	s.publish(proto.HostEvent{Type: "state", At: now, State: &r})
}

func (s *Session) setSummary(sum string) {
	s.mu.Lock()
	if sum == s.summary {
		s.mu.Unlock()
		return
	}
	s.summary = sum
	s.mu.Unlock()
	s.publish(proto.HostEvent{Type: "summary", At: time.Now(), Summary: sum})
}

// subscribe registers an event channel and returns the hello event.
func (s *Session) subscribe() (chan proto.HostEvent, proto.HostEvent) {
	ch := make(chan proto.HostEvent, 64)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs[ch] = struct{}{}
	info := s.info
	cur := s.cur
	hello := proto.HostEvent{Type: "hello", At: time.Now(), Info: &info, State: &cur, Summary: s.summary}
	if s.exited {
		code := s.exitCode
		hello.ExitCode = &code
	}
	return ch, hello
}

func (s *Session) unsubscribe(ch chan proto.HostEvent) {
	s.mu.Lock()
	delete(s.subs, ch)
	s.mu.Unlock()
}

func (s *Session) publish(ev proto.HostEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.subs {
		select {
		case ch <- ev:
		default: // slow subscriber: drop rather than block the session
		}
	}
}

func (s *Session) addAttach() chan []byte {
	ch := make(chan []byte, 256)
	s.mu.Lock()
	s.attaches[ch] = struct{}{}
	s.mu.Unlock()
	return ch
}

func (s *Session) removeAttach(ch chan []byte) {
	s.mu.Lock()
	delete(s.attaches, ch)
	s.mu.Unlock()
}

func (s *Session) broadcast(chunk []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.attaches) == 0 {
		return
	}
	cp := append([]byte(nil), chunk...)
	for ch := range s.attaches {
		select {
		case ch <- cp:
		default:
		}
	}
}

// Info returns the current host info.
func (s *Session) Info() proto.HostInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.info
}

// Snapshot returns the current screen.
func (s *Session) Snapshot(lines int, styled bool) proto.Snapshot {
	cols, rows := s.scr.Size()
	x, y := s.scr.Cursor()
	snap := proto.Snapshot{Cols: cols, Rows: rows, Screen: s.scr.Text(), CursorX: x, CursorY: y, At: time.Now()}
	if lines > 0 {
		snap.Lines = s.scr.Scrollback(lines)
	}
	if styled {
		snap.Styled = s.scr.Styled()
	}
	return snap
}

// announce tells the node (if running) that a new session exists.
func (s *Session) announce() {
	c := localipc.Client(paths.NodeSocket(), 2*time.Second)
	resp, err := c.Post("http://unix/v1/host/announce?id="+s.info.SessionID, "application/json", nil)
	if err == nil {
		resp.Body.Close()
	}
}

func (s *Session) serve(ctx context.Context) error {
	if err := paths.EnsureRuntime(); err != nil {
		return err
	}
	sock := paths.HostSocket(s.info.SessionID)
	l, err := localipc.Listen(sock)
	if err != nil {
		return err
	}
	go func() {
		if err := localipc.Serve(ctx, l, s.handler()); err != nil {
			s.log.Warn("session server", "err", err)
		}
	}()
	go s.announce()
	s.log.Info("host session", "id", s.info.SessionID, "sock", filepath.Base(sock), "argv", s.opts.Argv)
	return nil
}
