// Package proto holds the wire types shared by hosts, nodes and controllers
// (PRD §10). Everything here is JSON-encoded.
package proto

import (
	"encoding/json"
	"time"

	"github.com/twisker/tenrein/internal/state"
)

// Attach levels (PRD Appendix A).
const (
	AttachAPI    = "A" // local structured API (dsh)
	AttachHost   = "B" // managed PTY via shim/host: full control
	AttachHook   = "C" // hooks / logs only: read-only
	AttachGUI    = "D" // GUI accessibility
	KindCLI      = "cli"
	KindWeb      = "web"
	KindGUI      = "gui"
	CapRead      = "read"
	CapInput     = "input"
	CapApprove   = "approve"
	CapInterrupt = "interrupt"
	CapAttach    = "attach"
)

// HostInfo is what a host session reports about itself.
type HostInfo struct {
	SessionID string    `json:"session_id"`
	Harness   string    `json:"harness"`
	Pack      string    `json:"pack"`
	Argv      []string  `json:"argv"`
	Real      string    `json:"real"`
	Cwd       string    `json:"cwd"`
	PID       int       `json:"pid"`     // child pid
	HostPID   int       `json:"host_pid"`
	StartedAt time.Time `json:"started_at"`
	Cols      int       `json:"cols"`
	Rows      int       `json:"rows"`
	Version   string    `json:"version"`
	Account   string    `json:"account,omitempty"`
}

// HostEvent is pushed by a host on its /events stream.
type HostEvent struct {
	Type     string        `json:"type"` // hello | state | summary | exit
	At       time.Time     `json:"at"`
	Info     *HostInfo     `json:"info,omitempty"`
	State    *state.Report `json:"state,omitempty"`
	Summary  string        `json:"summary,omitempty"`
	ExitCode *int          `json:"exit_code,omitempty"`
}

// InputRequest injects input into a host PTY.
type InputRequest struct {
	Text   string   `json:"text,omitempty"`
	Keys   []string `json:"keys,omitempty"`
	Submit bool     `json:"submit,omitempty"`
	Raw    []byte   `json:"raw,omitempty"`
	// Force bypasses the local-typing guard (FR-SHIM-09).
	Force bool `json:"force,omitempty"`
}

// Snapshot is a view of a session's terminal.
type Snapshot struct {
	Cols    int       `json:"cols"`
	Rows    int       `json:"rows"`
	Screen  string    `json:"screen"`            // plain text of the visible screen
	Lines   []string  `json:"lines,omitempty"`   // recent scrollback (plain text)
	Styled  string    `json:"styled,omitempty"`  // ANSI-rendered screen
	CursorX int       `json:"cursor_x"`
	CursorY int       `json:"cursor_y"`
	At      time.Time `json:"at"`
}

// StateInfo is the effective state of an instance.
type StateInfo struct {
	Status  state.Status      `json:"status"`
	Source  state.Source      `json:"source"`
	Reason  string            `json:"reason,omitempty"`
	Since   time.Time         `json:"since"`
	Summary string            `json:"summary,omitempty"`
	Rev     uint64            `json:"rev"`
	Extract map[string]string `json:"extract,omitempty"`
}

// Instance is a running harness as seen by a node.
type Instance struct {
	ID           string    `json:"id"`
	NodeID       string    `json:"node_id"`
	NodeName     string    `json:"node_name"`
	Harness      string    `json:"harness"`
	Kind         string    `json:"kind"`
	Adapter      string    `json:"adapter"`
	AttachLevel  string    `json:"attach_level"`
	PID          int       `json:"pid,omitempty"`
	Cwd          string    `json:"cwd"`
	Project      string    `json:"project"`
	GitBranch    string    `json:"git_branch,omitempty"`
	Account      string    `json:"account,omitempty"`
	Model        string    `json:"model,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	Capabilities []string  `json:"capabilities"`
	ExitCode     *int      `json:"exit_code,omitempty"`
	HarnessSID   string    `json:"harness_session_id,omitempty"`
	State        StateInfo `json:"state"`
}

// Has reports whether the instance supports a capability.
func (i *Instance) Has(cap string) bool {
	for _, c := range i.Capabilities {
		if c == cap {
			return true
		}
	}
	return false
}

// DisplayName renders "node/harness@project".
func (i *Instance) DisplayName() string {
	return i.NodeName + "/" + i.Harness + "@" + i.Project
}

// NodeInfo describes a node.
type NodeInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	OS        string    `json:"os"`
	Arch      string    `json:"arch"`
	Version   string    `json:"version"`
	Protocol  int       `json:"protocol"`
	StartedAt time.Time `json:"started_at"`
}

// HookEvent is what `tenrein hook` delivers to the node.
type HookEvent struct {
	Harness    string          `json:"harness"`
	Event      string          `json:"event"`
	Subtype    string          `json:"subtype,omitempty"`
	SessionID  string          `json:"session_id,omitempty"` // TenRein host session (from env)
	HarnessSID string          `json:"harness_session_id,omitempty"`
	Cwd        string          `json:"cwd,omitempty"`
	PID        int             `json:"pid,omitempty"` // parent (harness) pid
	Message    string          `json:"message,omitempty"`
	Transcript string          `json:"transcript,omitempty"`
	At         time.Time       `json:"at"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}

// HistoryEntry is one state transition.
type HistoryEntry struct {
	InstanceID string       `json:"instance_id"`
	Status     state.Status `json:"status"`
	Source     state.Source `json:"source"`
	Reason     string       `json:"reason,omitempty"`
	At         time.Time    `json:"at"`
}

// AuditEntry is one append-only audit record (FR-SEC-08).
type AuditEntry struct {
	At       time.Time `json:"at"`
	CertID   string    `json:"cert_id"`
	Verb     string    `json:"verb"`
	Target   string    `json:"target"`
	Args     string    `json:"args,omitempty"`
	Result   string    `json:"result"`
	Error    string    `json:"error,omitempty"`
}

// InstanceEvent is pushed to subscribers when an instance changes.
type InstanceEvent struct {
	Type     string    `json:"type"` // upsert | remove
	Instance *Instance `json:"instance,omitempty"`
	ID       string    `json:"id,omitempty"`
}
