package state

import "time"

// Source identifies where a state signal came from.
type Source string

const (
	SrcHook    Source = "hook"
	SrcAPI     Source = "api"
	SrcLog     Source = "log"
	SrcScreen  Source = "screen"
	SrcProcess Source = "process"
	SrcGUI     Source = "gui"
	SrcTimer   Source = "timer"
)

// Priority implements FR-STATE-04: hooks > api > log > screen > gui > process.
func (s Source) Priority() int {
	switch s {
	case SrcHook:
		return 50
	case SrcAPI:
		return 40
	case SrcLog:
		return 30
	case SrcScreen:
		return 20
	case SrcGUI:
		return 15
	case SrcTimer:
		return 12
	case SrcProcess:
		return 10
	}
	return 0
}

// Report is one observation from a source.
type Report struct {
	Status  Status            `json:"status"`
	Source  Source            `json:"source"`
	Reason  string            `json:"reason,omitempty"`
	At      time.Time         `json:"at"`
	Extract map[string]string `json:"extract,omitempty"`
}

// Fuser merges reports from several sources into one effective state.
//
// Hooks and APIs are edge-triggered (one event per change), while screen
// rules are level-based and may lag. The policy is:
//
//   - a report from a source of equal or higher priority than the current
//     state's source always wins;
//   - a lower-priority report wins only if the current state is older than
//     the hold window. That lets the screen notice a prompt answered
//     locally after a hook said WAITING_APPROVAL, without letting a stale
//     screen frame flap the state right after a hook event;
//   - process exit (Stopped) always wins and is terminal;
//   - Unknown reports never replace a known state.
type Fuser struct {
	Hold    time.Duration
	cur     Report
	rev     uint64
	pending *Report // lower-priority report deferred by the hold window
}

// NewFuser returns a fuser with the given hold window (default 2s).
func NewFuser(hold time.Duration) *Fuser {
	if hold <= 0 {
		hold = 2 * time.Second
	}
	return &Fuser{Hold: hold, cur: Report{Status: Unknown}}
}

// Current returns the effective state and its revision. The revision is
// bumped on every accepted change and is used for optimistic concurrency of
// approvals (FR-ACT-10).
func (f *Fuser) Current() (Report, uint64) { return f.cur, f.rev }

// Observe feeds a report and reports whether the effective state changed.
func (f *Fuser) Observe(r Report) (Report, bool) {
	if r.At.IsZero() {
		r.At = time.Now()
	}
	if f.cur.Status.Terminal() {
		return f.cur, false
	}
	accept := false
	switch {
	case r.Status == Stopped:
		accept = true
	case r.Status == Unknown && f.cur.Status != Unknown:
		accept = false
	case f.cur.Status == Unknown:
		accept = true
	case r.Source.Priority() >= f.cur.Source.Priority():
		accept = true
	case r.At.Sub(f.cur.At) >= f.Hold:
		accept = true
	}
	if !accept {
		// Edge-triggered sources report a change only once; remember the
		// latest deferred report so Tick can apply it after the hold.
		if r.Status != Unknown && r.Status != f.cur.Status {
			cp := r
			f.pending = &cp
		} else if r.Status == f.cur.Status {
			f.pending = nil
		}
		return f.cur, false
	}
	f.pending = nil
	changed := r.Status != f.cur.Status
	if changed {
		f.rev++
		f.cur = r
		return f.cur, true
	}
	// Same status: refresh provenance only when the new source is stronger,
	// so a weaker source cannot shorten a stronger one's hold.
	if r.Source.Priority() >= f.cur.Source.Priority() {
		prev := f.cur
		f.cur = r
		f.cur.At = prev.At
		if r.Reason == "" {
			f.cur.Reason = prev.Reason
		}
	}
	return f.cur, false
}

// Tick applies a deferred report once the hold window has passed. The node
// calls it periodically.
func (f *Fuser) Tick(now time.Time) (Report, bool) {
	if f.pending == nil || f.cur.Status.Terminal() || now.Sub(f.cur.At) < f.Hold {
		return f.cur, false
	}
	p := *f.pending
	f.pending = nil
	p.At = now
	return f.Observe(p)
}

// Debouncer turns a noisy per-frame classification into a stable state
// (FR-STATE-05). A candidate must persist for Window before it is accepted,
// and an accepted state is held for at least MinHold.
type Debouncer struct {
	Window  time.Duration
	MinHold time.Duration

	stable   Status
	stableAt time.Time
	cand     Status
	candAt   time.Time
}

// NewDebouncer creates a debouncer starting in Unknown.
func NewDebouncer(window, minHold time.Duration) *Debouncer {
	return &Debouncer{Window: window, MinHold: minHold, stable: Unknown, cand: Unknown}
}

// Stable returns the current debounced state.
func (d *Debouncer) Stable() Status { return d.stable }

// Observe feeds the classification of the current frame. It must be called
// periodically (even without screen changes) so candidates can mature.
func (d *Debouncer) Observe(s Status, now time.Time) (Status, bool) {
	if s == d.stable {
		d.cand, d.candAt = s, now
		return d.stable, false
	}
	if s != d.cand {
		d.cand, d.candAt = s, now
		return d.stable, false
	}
	if now.Sub(d.candAt) < d.Window {
		return d.stable, false
	}
	if !d.stableAt.IsZero() && now.Sub(d.stableAt) < d.MinHold {
		return d.stable, false
	}
	d.stable, d.stableAt = s, now
	return d.stable, true
}
