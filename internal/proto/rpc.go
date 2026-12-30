package proto

import (
	"encoding/json"
	"fmt"
)

// JSON-RPC 2.0 envelope (PRD §10.2).

const Version = "2.0"

// Request is a JSON-RPC request or notification (ID omitted).
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC response.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Notification is a server-push message (no id).
type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// Error is a JSON-RPC error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message) }

// Standard and TenRein-specific error codes.
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternal       = -32603

	CodeNotFound       = 1001 // instance or node not found
	CodeAmbiguous      = 1002 // instance id matches several
	CodeForbidden      = 1003 // missing scope
	CodeUnsupported    = 1004 // instance lacks capability
	CodeAlreadyHandled = 1005 // FR-ACT-10: someone else acted first
	CodeBusy           = 1006 // local user is typing
	CodeUnavailable    = 1007 // host unreachable
	CodeConfirm        = 1008 // dangerous op needs confirm=true
)

// Errf builds an *Error.
func Errf(code int, format string, a ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// Method params.

// IDParams addresses one instance. Rev, when non-zero, must equal the
// current state revision (optimistic concurrency, FR-ACT-10).
type IDParams struct {
	ID      string `json:"id"`
	Rev     uint64 `json:"rev,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
	Force   bool   `json:"force,omitempty"`
}

// SendParams sends text to an instance.
type SendParams struct {
	IDParams
	Text   string `json:"text"`
	Submit *bool  `json:"submit,omitempty"` // default true
}

// SnapshotParams requests a snapshot.
type SnapshotParams struct {
	ID     string `json:"id"`
	Lines  int    `json:"lines,omitempty"`
	Styled bool   `json:"styled,omitempty"`
}

// HistoryParams queries state history.
type HistoryParams struct {
	ID    string `json:"id"`
	Limit int    `json:"limit,omitempty"`
}

// AuditParams queries the audit log.
type AuditParams struct {
	Limit int `json:"limit,omitempty"`
}

// ActionResult is returned by action.* methods.
type ActionResult struct {
	OK       bool   `json:"ok"`
	Instance string `json:"instance"`
	Verb     string `json:"verb"`
	Queued   bool   `json:"queued,omitempty"`
}

// AccountListParams queries profiles on a node.
type AccountListParams struct {
	Harness string `json:"harness,omitempty"`
}

// AccountSwitchParams switches an instance's account profile in place (FR-ACCT-03).
type AccountSwitchParams struct {
	ID      string `json:"id"`
	Profile string `json:"profile"`
	Confirm bool   `json:"confirm"`
}

// HandoffPreviewParams generates a preview handoff bundle (FR-HANDOFF-01).
type HandoffPreviewParams struct {
	ID            string `json:"id"`
	TargetHarness string `json:"target_harness"`
}

// HandoffExecuteParams launches the target harness with the handoff bundle (FR-HANDOFF-02).
type HandoffExecuteParams struct {
	ID            string `json:"id"`
	TargetHarness string `json:"target_harness"`
	Account       string `json:"account,omitempty"`
	TaskMD        string `json:"task_md,omitempty"` // optional user-edited task.md (FR-HANDOFF-03)
	Confirm       bool   `json:"confirm"`
}

// HandoffResult is returned by handoff.execute.
type HandoffResult struct {
	OK            bool   `json:"ok"`
	NewInstanceID string `json:"new_instance_id"`
	BundleDir     string `json:"bundle_dir"`
	TargetHarness string `json:"target_harness"`
}

// LaunchParams remotely spawns a new hosted harness on a node (M6, G10).
type LaunchParams struct {
	Harness   string   `json:"harness"`
	Dir       string   `json:"dir,omitempty"`
	Account   string   `json:"account,omitempty"`
	Protocol  string   `json:"protocol,omitempty"` // "" / "pty" | "acp" | "claude-json" | "codex-json"
	Prompt    string   `json:"prompt,omitempty"`
	Args      []string `json:"args,omitempty"`
	CreateDir bool     `json:"create_dir,omitempty"`
	Confirm   bool     `json:"confirm"`
}

// LaunchResult is returned by instance.launch.
type LaunchResult struct {
	OK         bool   `json:"ok"`
	InstanceID string `json:"instance_id"`
	Node       string `json:"node"`
	Harness    string `json:"harness"`
	Cwd        string `json:"cwd"`
	Protocol   string `json:"protocol"`
}
