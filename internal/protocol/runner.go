package protocol

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/twisker/tenrein/internal/host"
	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
	"github.com/twisker/tenrein/internal/version"
)

// RunnerOptions configures a structured-protocol hosted session.
type RunnerOptions struct {
	SessionID string
	Name      string
	Argv      []string
	Real      string
	Cwd       string
	Account   string
	Mode      Mode
	Log       *slog.Logger
}

// RunHosted runs a child command over structured stdio JSON/JSON-RPC and exposes
// the standard TenRein host Unix-socket API so nodes, TUI, Desktop, Web, and
// Tray treat it identically to a PTY host session.
func RunHosted(opts RunnerOptions) (int, error) {
	adapter, err := New(opts.Mode)
	if err != nil {
		return 1, err
	}
	if len(opts.Argv) == 0 {
		return 1, fmt.Errorf("missing command")
	}
	if opts.SessionID == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		opts.SessionID = hex.EncodeToString(b)
	}
	if opts.Cwd == "" {
		opts.Cwd, _ = os.Getwd()
	}
	if opts.Log == nil {
		opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if err := paths.EnsureRuntime(); err != nil {
		return 1, err
	}

	cmd := exec.Command(opts.Argv[0], opts.Argv[1:]...)
	cmd.Dir = opts.Cwd
	cmd.Env = append(os.Environ(), host.EnvSession+"="+opts.SessionID)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 1, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 1, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return 1, err
	}
	if err := cmd.Start(); err != nil {
		return 1, err
	}

	r := &runner{
		opts:      opts,
		adapter:   adapter,
		cmd:       cmd,
		stdin:     stdin,
		startedAt: time.Now(),
		curState:  state.Report{Status: state.Running, Source: state.SrcAPI, Reason: "protocol:" + string(opts.Mode), At: time.Now()},
		subs:      map[chan proto.HostEvent]struct{}{},
	}

	sock := paths.HostSocket(opts.SessionID)
	ln, err := localipc.Listen(sock)
	if err != nil {
		_ = cmd.Process.Kill()
		return 1, fmt.Errorf("listen %s: %w", sock, err)
	}
	defer os.Remove(sock)

	srv := &http.Server{Handler: r.handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}()

	// Announce session to local node daemon.
	go func() {
		c := localipc.Client(paths.NodeSocket(), 2*time.Second)
		resp, err := c.Post("http://unix/v1/host/announce?id="+opts.SessionID, "application/json", nil)
		if err == nil {
			resp.Body.Close()
		}
	}()

	// Trap OS signals to stop child cleanly.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	go func() {
		for range sigCh {
			_ = cmd.Process.Signal(os.Interrupt)
		}
	}()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r.readStream(stdout, false)
	}()
	go func() {
		defer wg.Done()
		r.readStream(stderr, true)
	}()

	waitErr := cmd.Wait()
	wg.Wait()
	code := 0
	if waitErr != nil {
		if ee, ok := waitErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = 1
		}
	}
	r.broadcast(proto.HostEvent{
		Type:     "exit",
		At:       time.Now(),
		ExitCode: &code,
	})
	return code, nil
}

type runner struct {
	opts      RunnerOptions
	adapter   Adapter
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	startedAt time.Time

	mu          sync.Mutex
	lines       []string
	curState    state.Report
	curSummary  string
	pendingPerm string
	subs        map[chan proto.HostEvent]struct{}
}

func (r *runner) info() proto.HostInfo {
	pid := 0
	if r.cmd != nil && r.cmd.Process != nil {
		pid = r.cmd.Process.Pid
	}
	name := r.opts.Name
	if name == "" && len(r.opts.Argv) > 0 {
		name = filepath.Base(r.opts.Argv[0])
	}
	return proto.HostInfo{
		SessionID: r.opts.SessionID,
		Harness:   name,
		Pack:      string(r.opts.Mode),
		Argv:      r.opts.Argv,
		Real:      r.opts.Real,
		Cwd:       r.opts.Cwd,
		PID:       pid,
		HostPID:   os.Getpid(),
		StartedAt: r.startedAt,
		Cols:      100,
		Rows:      32,
		Version:   version.Version,
		Account:   r.opts.Account,
	}
}

func (r *runner) appendLine(line string) {
	if line == "" {
		return
	}
	for _, part := range strings.Split(line, "\n") {
		r.lines = append(r.lines, part)
	}
	if len(r.lines) > 1000 {
		r.lines = r.lines[len(r.lines)-1000:]
	}
}

func (r *runner) readStream(rd io.Reader, isStderr bool) {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		raw := sc.Bytes()
		if isStderr {
			txt := strings.TrimSpace(string(raw))
			if txt == "" {
				continue
			}
			r.mu.Lock()
			r.appendLine("[stderr] " + txt)
			r.mu.Unlock()
			continue
		}
		events, parsed := r.adapter.ParseLine(raw)
		if !parsed {
			txt := strings.TrimSpace(string(raw))
			if txt != "" {
				r.mu.Lock()
				r.appendLine(txt)
				r.mu.Unlock()
			}
			continue
		}
		for _, ev := range events {
			now := time.Now()
			r.mu.Lock()
			if ev.Line != "" {
				r.appendLine(ev.Line)
			}
			if ev.PendingPermID != "" {
				r.pendingPerm = ev.PendingPermID
			} else if ev.ClearPerm {
				r.pendingPerm = ""
			}
			if ev.Summary != "" {
				r.curSummary = ev.Summary
			}
			var report *state.Report
			if ev.Status != "" {
				rep := state.Report{
					Status: ev.Status,
					Source: state.SrcAPI,
					Reason: ev.Reason,
					At:     now,
				}
				r.curState = rep
				report = &rep
			}
			sum := r.curSummary
			r.mu.Unlock()

			if report != nil {
				r.broadcast(proto.HostEvent{
					Type:    "state",
					At:      now,
					State:   report,
					Summary: sum,
				})
			}
		}
	}
}

func (r *runner) broadcast(ev proto.HostEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for ch := range r.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (r *runner) writeProtocolLine(payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, err := r.stdin.Write(append(payload, '\n'))
	return err
}

func (r *runner) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(r.info())
	})
	mux.HandleFunc("GET /snapshot", func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		lines := append([]string(nil), r.lines...)
		r.mu.Unlock()
		if len(lines) > 80 {
			lines = lines[len(lines)-80:]
		}
		snap := proto.Snapshot{
			Cols:   100,
			Rows:   32,
			Lines:  lines,
			Screen: strings.Join(lines, "\n"),
			At:     time.Now(),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(snap)
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, req *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", 500)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		ch := make(chan proto.HostEvent, 32)
		r.mu.Lock()
		r.subs[ch] = struct{}{}
		cur := r.curState
		sum := r.curSummary
		r.mu.Unlock()
		defer func() {
			r.mu.Lock()
			delete(r.subs, ch)
			r.mu.Unlock()
		}()
		info := r.info()
		enc := json.NewEncoder(w)
		_ = enc.Encode(proto.HostEvent{Type: "hello", At: time.Now(), Info: &info, State: &cur, Summary: sum})
		fl.Flush()
		for {
			select {
			case <-req.Context().Done():
				return
			case ev := <-ch:
				if err := enc.Encode(ev); err != nil {
					return
				}
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("POST /input", func(w http.ResponseWriter, req *http.Request) {
		var in proto.InputRequest
		if err := json.NewDecoder(req.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		// Map Ctrl-C / interrupt keys to SIGINT on child.
		for _, k := range in.Keys {
			if strings.EqualFold(k, "ctrl-c") || strings.EqualFold(k, "c-c") {
				_ = r.cmd.Process.Signal(os.Interrupt)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
				return
			}
		}

		r.mu.Lock()
		permID := r.pendingPerm
		r.mu.Unlock()

		var payload []byte
		var err error
		if permID != "" {
			// Interpret approval/denial when a structured permission request is pending.
			approve := true
			txt := strings.ToLower(strings.TrimSpace(in.Text))
			for _, k := range in.Keys {
				if strings.EqualFold(k, "esc") || strings.EqualFold(k, "escape") {
					approve = false
				}
			}
			if txt == "n" || txt == "no" || txt == "deny" || txt == "2" || txt == "3" {
				approve = false
			}
			payload, err = r.adapter.FormatDecision(permID, approve)
			if err == nil {
				r.mu.Lock()
				r.pendingPerm = ""
				r.appendLine(fmt.Sprintf("[decision] approve=%v (id=%s)", approve, permID))
				r.mu.Unlock()
			}
		} else {
			text := in.Text
			if text == "" {
				text = "continue"
			}
			payload, err = r.adapter.FormatPrompt(text)
			if err == nil {
				r.mu.Lock()
				r.appendLine("> " + text)
				r.mu.Unlock()
			}
		}
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if err := r.writeProtocolLine(payload); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})
	return mux
}
