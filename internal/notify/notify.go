package notify

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/state"
)

// Notifier applies trigger rules, throttling, muting and quiet hours, then
// fans out to every channel.
type Notifier struct {
	mu       sync.Mutex
	cfg      config.Notify
	senders  []namedSender
	last     map[string]time.Time // instance|status -> last sent
	log      *slog.Logger
	now      func() time.Time
	dispatch func(func()) // runs delivery; async by default
}

type namedSender struct {
	name string
	s    Sender
}

// New creates a notifier from config.
func New(cfg config.Notify, log *slog.Logger) *Notifier {
	n := &Notifier{last: map[string]time.Time{}, log: log, now: time.Now, dispatch: func(f func()) { go f() }}
	n.Configure(cfg)
	return n
}

// Configure replaces the configuration.
func (n *Notifier) Configure(cfg config.Notify) {
	var ss []namedSender
	for _, c := range cfg.Channels {
		s, err := NewSender(c)
		if err != nil {
			n.log.Warn("notify channel", "name", c.Name, "err", err)
			continue
		}
		ss = append(ss, namedSender{c.Name, s})
	}
	n.mu.Lock()
	n.cfg, n.senders = cfg, ss
	n.mu.Unlock()
}

// Event describes a state transition.
type Event struct {
	Node     string
	Instance string // id
	Name     string // display name
	Status   state.Status
	Abnormal bool // for Stopped
	Reason   string
	Summary  string
}

func (n *Notifier) wants(e Event) bool {
	for _, s := range n.cfg.On {
		if st, ok := state.Parse(s); ok && st == e.Status {
			if st == state.Stopped {
				return e.Abnormal
			}
			return true
		}
	}
	return false
}

// InQuietHours reports whether t falls within "HH:MM-HH:MM" (may wrap midnight).
func InQuietHours(spec string, t time.Time) bool {
	parts := strings.Split(strings.TrimSpace(spec), "-")
	if len(parts) != 2 {
		return false
	}
	parse := func(s string) (int, bool) {
		var h, m int
		if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &h, &m); err != nil {
			return 0, false
		}
		return h*60 + m, true
	}
	a, ok1 := parse(parts[0])
	b, ok2 := parse(parts[1])
	if !ok1 || !ok2 || a == b {
		return false
	}
	cur := t.Hour()*60 + t.Minute()
	if a < b {
		return cur >= a && cur < b
	}
	return cur >= a || cur < b
}

// Notify sends e if it passes the filters. It returns whether it was sent.
func (n *Notifier) Notify(e Event) bool {
	n.mu.Lock()
	if len(n.senders) == 0 || !n.wants(e) {
		n.mu.Unlock()
		return false
	}
	for _, m := range n.cfg.Muted {
		if m == e.Instance {
			n.mu.Unlock()
			return false
		}
	}
	now := n.now()
	if InQuietHours(n.cfg.QuietHours, now) {
		n.mu.Unlock()
		return false
	}
	key := e.Instance + "|" + string(e.Status)
	if last, ok := n.last[key]; ok && now.Sub(last) < time.Duration(n.cfg.ThrottleMinutes)*time.Minute {
		n.mu.Unlock()
		return false
	}
	n.last[key] = now
	senders := append([]namedSender(nil), n.senders...)
	include := n.cfg.IncludeSummary
	n.mu.Unlock()

	msg := Message{
		Title:    fmt.Sprintf("%s %s", e.Status.Emoji(), e.Name),
		Body:     string(e.Status),
		Instance: e.Instance,
		Status:   string(e.Status),
		Node:     e.Node,
	}
	if e.Reason != "" && e.Status == state.Stopped {
		msg.Body += " (" + e.Reason + ")"
	}
	if include && e.Summary != "" {
		msg.Body += "\n" + e.Summary
	}
	msg.Body += "\nid: " + e.Instance
	n.dispatch(func() { n.deliver(senders, msg) })
	return true
}

func (n *Notifier) deliver(senders []namedSender, msg Message) {
	for _, s := range senders {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if err := s.s.Send(ctx, msg); err != nil {
			n.log.Warn("notify failed", "channel", s.name, "err", err)
		}
		cancel()
	}
}

// Test sends a test message to every channel synchronously.
func (n *Notifier) Test(node string) map[string]error {
	n.mu.Lock()
	senders := append([]namedSender(nil), n.senders...)
	n.mu.Unlock()
	out := map[string]error{}
	for _, s := range senders {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		out[s.name] = s.s.Send(ctx, Message{Title: "🐴 TenRein", Body: "test notification from " + node, Node: node, Status: "TEST"})
		cancel()
	}
	return out
}
