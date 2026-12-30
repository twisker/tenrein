// Package host runs a harness inside a managed PTY (PRD §7.3): transparent
// terminal passthrough, a virtual screen for state detection, input
// injection, live attach, in-place restart (FR-ACCT-03), headless / detach
// mode (FR-SHIM-14), and a per-session socket the node talks to.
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
	"strings"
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
	SessionID   string // optional predetermined session id
	Name        string // harness command name, e.g. "claude"
	Argv        []string
	Real        string // resolved real executable
	Dir         string // working directory (default: os.Getwd())
	Pack        *rulepack.Pack
	Scrollback  int
	BusyPolicy  string // "queue" (default) | "reject"
	Headless    bool   // run detached without a local TTY (FR-HANDOFF-04)
	DetachOnHUP bool   // keep running in background if local terminal closes (FR-SHIM-14)
	Account     string
	ExtraEnv    map[string]string
	Log         *slog.Logger
}

type restartOrder struct {
	req  proto.RestartRequest
	done chan error
}

// Session is a running host.
type Session struct {
	opts    Options
	baseEnv []string
	cwd     string
	info    proto.HostInfo
	scr     *Screen
	log     *slog.Logger
	start   time.Time

	procMu    sync.RWMutex
	proc      ptyx.Process
	detached  atomic.Bool
	lastLocal atomic.Int64 // unix nano of last local keystroke
	writeMu   sync.Mutex   // serialises writes into the PTY
	resetDeb  atomic.Bool

	mu       sync.Mutex
	cur      state.Report
	summary  string
	subs     map[chan proto.HostEvent]struct{}
	attaches map[chan []byte]struct{}
	pendingR *restartOrder
	exited   bool
	exitCode int
	done     chan struct{}
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func mergeEnv(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return append([]string(nil), base...)
	}
	out := make([]string, 0, len(base)+len(overrides))
	seen := map[string]bool{}
	for _, kv := range base {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		if v, exists := overrides[k]; exists {
			seen[k] = true
			if v != "" {
				out = append(out, k+"="+v)
			}
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		if !seen[k] && v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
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
	cols, rows := 120, 36
	if !opts.Headless {
		if c, r, err := term.GetSize(stdoutFd); err == nil {
			cols, rows = c, r
		} else {
			cols, rows = 80, 24
		}
	}

	id := opts.SessionID
	if id == "" {
		id = newID()
	}
	cwd := opts.Dir
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	baseEnv := os.Environ()
	baseEnv = shim.MarkActive(baseEnv, opts.Name)
	if opts.Real != "" {
		baseEnv = shim.MarkUsed(baseEnv, opts.Real)
	}
	baseEnv = append(baseEnv, EnvSession+"="+id)
	env := mergeEnv(baseEnv, opts.ExtraEnv)

	restoreConsole := func() {}
	if !opts.Headless {
		var err error
		restoreConsole, err = prepareConsole()
		if err != nil {
			return 0, fmt.Errorf("%w: console: %v", ErrStart, err)
		}
	}
	proc, err := ptyx.Start(ptyx.Options{Argv: opts.Argv, Env: env, Dir: cwd, Cols: cols, Rows: rows})
	if err != nil {
		restoreConsole()
		return 0, fmt.Errorf("%w: pty: %v", ErrStart, err)
	}

	s := &Session{
		opts:     opts,
		baseEnv:  baseEnv,
		cwd:      cwd,
		proc:     proc,
		scr:      NewScreen(cols, rows, opts.Scrollback),
		log:      opts.Log,
		start:    time.Now(),
		cur:      state.Report{Status: state.Running, Source: state.SrcProcess, At: time.Now(), Reason: "session started"},
		subs:     map[chan proto.HostEvent]struct{}{},
		attaches: map[chan []byte]struct{}{},
		done:     make(chan struct{}),
	}
	s.detached.Store(opts.Headless)
	s.info = proto.HostInfo{
		SessionID: id, Harness: opts.Name, Pack: opts.Pack.ID, Argv: opts.Argv, Real: opts.Real,
		Cwd: cwd, PID: proc.Pid(), HostPID: os.Getpid(), StartedAt: s.start,
		Cols: cols, Rows: rows, Version: version.Version, Account: opts.Account,
	}

	// From here on the child is running: every failure is logged, never fatal.
	var oldState *term.State
	if !opts.Headless && term.IsTerminal(stdinFd) {
		if st, err := term.MakeRaw(stdinFd); err == nil {
			oldState = st
		} else {
			s.log.Warn("raw mode failed", "err", err)
		}
	}
	var restoreOnce sync.Once
	restore := func() {
		restoreOnce.Do(func() {
			if oldState != nil {
				_ = term.Restore(stdinFd, oldState)
			}
			restoreConsole()
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	if !opts.Headless {
		go s.pumpInput()
		go s.watchResize(ctx, stdoutFd)
	}
	go s.forwardSignals(ctx, restore)
	go s.evalLoop(ctx)
	if err := s.serve(ctx); err != nil {
		s.log.Warn("session socket unavailable; running unmanaged", "err", err)
	}

	var code int
	for {
		cur := s.currentProc()
		outputDone := make(chan struct{})
		go s.pumpOutput(cur, outputDone)

		c, werr := cur.Wait()
		if werr != nil {
			s.log.Warn("wait", "err", werr)
		}
		select {
		case <-outputDone:
		case <-time.After(300 * time.Millisecond):
		}
		_ = cur.Close()
		code = c

		order := s.takeRestart()
		if order == nil {
			break
		}
		nextProc, rerr := s.spawnReplacement(order.req)
		if rerr != nil {
			s.log.Warn("in-place restart failed", "err", rerr)
			order.done <- rerr
			break
		}
		s.setProc(nextProc)
		order.done <- nil
		if order.req.ContinueText != "" || len(order.req.ContinueKeys) > 0 {
			delay := order.req.ContinueDelayMS
			if delay <= 0 {
				delay = 1500
			}
			go func(r proto.RestartRequest, d time.Duration) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(d):
				}
				_, _ = s.Inject(ctx, proto.InputRequest{
					Text: r.ContinueText, Keys: r.ContinueKeys, Submit: r.ContinueSubmit, Force: true,
				})
			}(order.req, time.Duration(delay)*time.Millisecond)
		}
	}

	s.mu.Lock()
	s.exited, s.exitCode = true, code
	s.mu.Unlock()
	reason := fmt.Sprintf("exit code %d", code)
	s.publish(proto.HostEvent{Type: "exit", At: time.Now(), ExitCode: &code,
		State: &state.Report{Status: state.Stopped, Source: state.SrcProcess, At: time.Now(), Reason: reason}})
	close(s.done)
	time.Sleep(150 * time.Millisecond)
	cancel()
	restore()
	_ = os.Remove(paths.HostSocket(id))
	return code, nil
}

func (s *Session) currentProc() ptyx.Process {
	s.procMu.RLock()
	defer s.procMu.RUnlock()
	return s.proc
}

func (s *Session) setProc(p ptyx.Process) {
	s.procMu.Lock()
	s.proc = p
	s.procMu.Unlock()
}

func (s *Session) takeRestart() *restartOrder {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.pendingR
	s.pendingR = nil
	return o
}

// Restart stops the current child and starts a replacement inside the exact
// same host session & terminal window (FR-ACCT-03).
func (s *Session) Restart(ctx context.Context, req proto.RestartRequest) error {
	order := &restartOrder{req: req, done: make(chan error, 1)}
	s.mu.Lock()
	if s.exited {
		s.mu.Unlock()
		return errors.New("session already exited")
	}
	if s.pendingR != nil {
		s.mu.Unlock()
		return errors.New("restart already in progress")
	}
	s.pendingR = order
	s.mu.Unlock()

	cur := s.currentProc()
	if cur != nil {
		stopProcess(cur)
	}
	select {
	case err := <-order.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(15 * time.Second):
		return errors.New("timed out waiting for child restart")
	}
}

func (s *Session) spawnReplacement(req proto.RestartRequest) (ptyx.Process, error) {
	cols, rows := s.scr.Size()
	real := s.opts.Real
	if real == "" && len(s.opts.Argv) > 0 {
		real = s.opts.Argv[0]
	}
	argv := s.opts.Argv
	if len(req.Args) > 0 {
		argv = shim.Command(real, req.Args)
	}
	env := mergeEnv(s.baseEnv, req.Env)
	banner := fmt.Sprintf("\r\n[tenrein] restarting %s (account: %s)...\r\n", s.opts.Name, req.Account)
	if !s.detached.Load() {
		_, _ = os.Stdout.WriteString(banner)
	}
	_, _ = s.scr.Write([]byte(banner))
	s.broadcast([]byte(banner))

	next, err := ptyx.Start(ptyx.Options{Argv: argv, Env: env, Dir: s.cwd, Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	s.resetDeb.Store(true)
	s.mu.Lock()
	s.info.PID = next.Pid()
	s.info.Argv = argv
	if req.Account != "" {
		s.info.Account = req.Account
	}
	s.cur = state.Report{Status: state.Running, Source: state.SrcProcess, At: now, Reason: "restarted with account " + req.Account}
	infoCopy := s.info
	curCopy := s.cur
	s.mu.Unlock()

	s.publish(proto.HostEvent{Type: "hello", At: now, Info: &infoCopy, State: &curCopy})
	return next, nil
}

// pumpOutput copies child output to the local terminal (unless detached),
// the virtual screen and every attached client.
func (s *Session) pumpOutput(p ptyx.Process, done chan struct{}) {
	defer close(done)
	buf := make([]byte, 32*1024)
	for {
		n, err := p.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if !s.detached.Load() {
				if _, werr := os.Stdout.Write(chunk); werr != nil && s.opts.DetachOnHUP {
					s.detached.Store(true)
				}
			}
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
		if n > 0 && !s.detached.Load() {
			s.lastLocal.Store(time.Now().UnixNano())
			s.writeMu.Lock()
			if p := s.currentProc(); p != nil {
				_, _ = p.Write(buf[:n])
			}
			s.writeMu.Unlock()
		}
		if err != nil {
			if s.opts.DetachOnHUP {
				s.detached.Store(true)
			}
			return
		}
	}
}

func (s *Session) resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	if p := s.currentProc(); p != nil {
		_ = p.Resize(cols, rows)
	}
	s.scr.Resize(cols, rows)
	s.mu.Lock()
	s.info.Cols, s.info.Rows = cols, rows
	s.mu.Unlock()
}

// localBusy reports whether the local user typed within the guard window.
func (s *Session) localBusy() bool {
	if s.detached.Load() {
		return false
	}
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
	p := s.currentProc()
	if p == nil {
		return queued, errors.New("no active child process")
	}
	if req.Submit && len(data) > 1 {
		if _, err := p.Write(data[:len(data)-1]); err != nil {
			return queued, err
		}
		time.Sleep(60 * time.Millisecond)
		_, err = p.Write(data[len(data)-1:])
		return queued, err
	}
	_, err = p.Write(data)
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
		default:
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
	s.log.Info("host session", "id", s.info.SessionID, "sock", filepath.Base(sock), "argv", s.opts.Argv, "headless", s.opts.Headless)
	return nil
}
