// Package protocol implements structured agent protocol adapters (M6, FR-ADP-08):
// ACP (Agent Client Protocol JSON-RPC 2.0 over stdio), Claude Code stream-json,
// and Codex app-server JSONL — allowing TenRein to host and control AI agents
// via typed events rather than terminal regex scraping.
package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/twisker/tenrein/internal/state"
)

// Mode identifies a structured stdio protocol.
type Mode string

const (
	ModeACP        Mode = "acp"
	ModeClaudeJSON Mode = "claude-json"
	ModeCodexJSON  Mode = "codex-json"
)

// Event is one normalized state/transcript update parsed from a structured line.
type Event struct {
	Status        state.Status
	Summary       string
	Reason        string
	Line          string // human-readable line appended to the transcript buffer
	PendingPermID string // non-empty when the agent requests permission approval
	ClearPerm     bool
}

// Adapter translates between a specific structured protocol and TenRein events.
type Adapter interface {
	Mode() Mode
	ParseLine(line []byte) ([]Event, bool)
	FormatPrompt(text string) ([]byte, error)
	FormatDecision(permID string, approve bool) ([]byte, error)
}

// New returns an Adapter for mode.
func New(mode Mode) (Adapter, error) {
	switch mode {
	case ModeACP:
		return &acpAdapter{}, nil
	case ModeClaudeJSON:
		return &claudeJSONAdapter{}, nil
	case ModeCodexJSON:
		return &codexJSONAdapter{}, nil
	default:
		return nil, fmt.Errorf("unknown structured protocol %q (supported: acp, claude-json, codex-json)", mode)
	}
}

func looksLikeQuota(s string) bool {
	ls := strings.ToLower(s)
	for _, kw := range []string{"rate limit", "usage limit", "quota", "too many requests", "429", "credit balance"} {
		if strings.Contains(ls, kw) {
			return true
		}
	}
	return false
}

// --- 1. ACP (Agent Client Protocol, JSON-RPC 2.0 over stdio) ---

type acpAdapter struct {
	nextID atomic.Int64
}

func (a *acpAdapter) Mode() Mode { return ModeACP }

func (a *acpAdapter) ParseLine(line []byte) ([]Event, bool) {
	var msg struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &msg); err != nil {
		return nil, false
	}
	if msg.Method == "" && len(msg.Result) == 0 && msg.Error == nil {
		return nil, false
	}

	// Incoming JSON-RPC error response.
	if msg.Error != nil {
		st := state.Error
		if looksLikeQuota(msg.Error.Message) {
			st = state.BlockedQuota
		}
		return []Event{{
			Status:    st,
			Summary:   msg.Error.Message,
			Reason:    fmt.Sprintf("acp error %d", msg.Error.Code),
			Line:      "[error] " + msg.Error.Message,
			ClearPerm: true,
		}}, true
	}

	// Incoming JSON-RPC result response (e.g. end of session/prompt).
	if msg.Method == "" && len(msg.Result) > 0 {
		var res struct {
			StopReason string `json:"stopReason"`
			SessionID  string `json:"sessionId"`
		}
		_ = json.Unmarshal(msg.Result, &res)
		if res.StopReason != "" {
			st := state.IdleDone
			if res.StopReason == "refusal" || res.StopReason == "cancelled" {
				st = state.IdleDone
			}
			return []Event{{
				Status:    st,
				Summary:   "Turn completed (" + res.StopReason + ")",
				Reason:    "acp stopReason=" + res.StopReason,
				Line:      "[done] stopReason=" + res.StopReason,
				ClearPerm: true,
			}}, true
		}
		if res.SessionID != "" {
			return []Event{{
				Status:  state.IdleDone,
				Summary: "ACP session ready (" + res.SessionID + ")",
				Reason:  "acp session/new",
				Line:    "[acp] session " + res.SessionID,
			}}, true
		}
		return nil, true
	}

	switch msg.Method {
	case "session/request_permission":
		var p struct {
			ToolCall struct {
				Title string `json:"title"`
				Kind  string `json:"kind"`
			} `json:"toolCall"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		title := p.ToolCall.Title
		if title == "" {
			title = "tool execution"
		}
		permID := strings.TrimSpace(string(msg.ID))
		return []Event{{
			Status:        state.WaitingApproval,
			Summary:       "Permission requested: " + title,
			Reason:        "acp session/request_permission",
			Line:          "[approval?] " + title,
			PendingPermID: permID,
		}}, true

	case "session/update":
		var p struct {
			Update struct {
				SessionUpdate string `json:"sessionUpdate"`
				Title         string `json:"title"`
				Status        string `json:"status"`
				Content       struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"update"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		u := p.Update
		switch u.SessionUpdate {
		case "agent_message_chunk":
			txt := strings.TrimSpace(u.Content.Text)
			return []Event{{
				Status:  state.Running,
				Summary: truncateLine(txt, 140),
				Reason:  "acp agent_message_chunk",
				Line:    txt,
			}}, true
		case "tool_call", "tool_call_update":
			sum := strings.TrimSpace(u.Title)
			if u.Status != "" {
				sum = sum + " (" + u.Status + ")"
			}
			return []Event{{
				Status:  state.Running,
				Summary: sum,
				Reason:  "acp " + u.SessionUpdate,
				Line:    "[tool] " + sum,
			}}, true
		default:
			return []Event{{
				Status: state.Running,
				Reason: "acp session/update",
				Line:   "[acp] " + u.SessionUpdate,
			}}, true
		}
	}
	return nil, true
}

func (a *acpAdapter) FormatPrompt(text string) ([]byte, error) {
	id := a.nextID.Add(1)
	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "session/prompt",
		"params": map[string]any{
			"prompt": []map[string]any{{"type": "text", "text": text}},
		},
	}
	return json.Marshal(req)
}

func (a *acpAdapter) FormatDecision(permID string, approve bool) ([]byte, error) {
	opt := "reject_once"
	if approve {
		opt = "allow_once"
	}
	idVal := json.RawMessage(permID)
	if len(idVal) == 0 {
		idVal = json.RawMessage("1")
	}
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      idVal,
		"result": map[string]any{
			"outcome": map[string]any{
				"outcome":  "selected",
				"optionId": opt,
			},
		},
	}
	return json.Marshal(resp)
}

// --- 2. Claude Code stream-json Adapter ---

type claudeJSONAdapter struct{}

func (c *claudeJSONAdapter) Mode() Mode { return ModeClaudeJSON }

func (c *claudeJSONAdapter) ParseLine(line []byte) ([]Event, bool) {
	var env struct {
		Type      string `json:"type"`
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
		IsError   bool   `json:"is_error"`
		Result    string `json:"result"`
		Request   struct {
			Subtype  string          `json:"subtype"`
			ToolName string          `json:"tool_name"`
			Input    json.RawMessage `json:"input"`
		} `json:"request"`
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
				Name string `json:"name"`
			} `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(line, &env); err != nil || env.Type == "" {
		return nil, false
	}

	switch env.Type {
	case "system":
		return []Event{{
			Status:  state.Running,
			Summary: "Claude stream-json session initialized",
			Reason:  "claude system:" + env.Subtype,
			Line:    "[system] " + env.Subtype,
		}}, true

	case "control_request":
		if env.Request.Subtype == "can_use_tool" || env.Request.ToolName != "" {
			tool := env.Request.ToolName
			if tool == "" {
				tool = env.Request.Subtype
			}
			return []Event{{
				Status:        state.WaitingApproval,
				Summary:       "Allow tool: " + tool,
				Reason:        "claude control_request",
				Line:          "[approval?] " + tool,
				PendingPermID: env.RequestID,
			}}, true
		}

	case "assistant":
		var parts []string
		for _, blk := range env.Message.Content {
			switch blk.Type {
			case "text":
				if t := strings.TrimSpace(blk.Text); t != "" {
					parts = append(parts, t)
				}
			case "tool_use":
				parts = append(parts, "[tool_use] "+blk.Name)
			}
		}
		joined := strings.Join(parts, "\n")
		return []Event{{
			Status:  state.Running,
			Summary: truncateLine(joined, 140),
			Reason:  "claude assistant",
			Line:    joined,
		}}, true

	case "result":
		st := state.IdleDone
		if env.IsError {
			if looksLikeQuota(env.Result) {
				st = state.BlockedQuota
			} else {
				st = state.Error
			}
		}
		sum := truncateLine(env.Result, 140)
		if sum == "" {
			sum = "Claude turn " + env.Subtype
		}
		return []Event{{
			Status:    st,
			Summary:   sum,
			Reason:    "claude result:" + env.Subtype,
			Line:      "[result] " + sum,
			ClearPerm: true,
		}}, true
	}
	return nil, true
}

func (c *claudeJSONAdapter) FormatPrompt(text string) ([]byte, error) {
	msg := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": text,
		},
	}
	return json.Marshal(msg)
}

func (c *claudeJSONAdapter) FormatDecision(permID string, approve bool) ([]byte, error) {
	behavior := "deny"
	if approve {
		behavior = "allow"
	}
	msg := map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": permID,
			"response":   map[string]any{"behavior": behavior},
		},
	}
	return json.Marshal(msg)
}

// --- 3. Codex app-server / JSONL Adapter ---

type codexJSONAdapter struct {
	nextID atomic.Int64
}

func (c *codexJSONAdapter) Mode() Mode { return ModeCodexJSON }

func (c *codexJSONAdapter) ParseLine(line []byte) ([]Event, bool) {
	var ev struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Message string `json:"message"`
		Command string `json:"command"`
		Item    struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Text    string `json:"text"`
			Command string `json:"command"`
		} `json:"item"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &ev); err != nil || ev.Type == "" {
		return nil, false
	}

	switch ev.Type {
	case "turn.started", "thread.started":
		return []Event{{
			Status:  state.Running,
			Summary: "Codex turn started",
			Reason:  "codex " + ev.Type,
			Line:    "[codex] " + ev.Type,
		}}, true
	case "item.started", "item.completed", "item.updated":
		txt := strings.TrimSpace(ev.Item.Text)
		if txt == "" {
			txt = strings.TrimSpace(ev.Item.Command)
		}
		if txt == "" {
			txt = ev.Item.Type
		}
		return []Event{{
			Status:  state.Running,
			Summary: truncateLine(txt, 140),
			Reason:  "codex " + ev.Type,
			Line:    txt,
		}}, true
	case "item.approval_required", "exec.approval_required":
		cmd := ev.Command
		if cmd == "" {
			cmd = ev.Item.Command
		}
		if cmd == "" {
			cmd = "command execution"
		}
		pid := ev.ID
		if pid == "" {
			pid = ev.Item.ID
		}
		return []Event{{
			Status:        state.WaitingApproval,
			Summary:       "Approval required: " + cmd,
			Reason:        "codex " + ev.Type,
			Line:          "[approval?] " + cmd,
			PendingPermID: pid,
		}}, true
	case "turn.completed":
		return []Event{{
			Status:    state.IdleDone,
			Summary:   "Codex turn completed",
			Reason:    "codex turn.completed",
			Line:      "[done] turn.completed",
			ClearPerm: true,
		}}, true
	case "turn.failed", "error":
		msg := ev.Error.Message
		if msg == "" {
			msg = ev.Message
		}
		st := state.Error
		if looksLikeQuota(msg) {
			st = state.BlockedQuota
		}
		return []Event{{
			Status:    st,
			Summary:   truncateLine(msg, 140),
			Reason:    "codex " + ev.Type,
			Line:      "[error] " + msg,
			ClearPerm: true,
		}}, true
	}
	return nil, true
}

func (c *codexJSONAdapter) FormatPrompt(text string) ([]byte, error) {
	id := c.nextID.Add(1)
	msg := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "turn/start",
		"params":  map[string]any{"input": text},
	}
	return json.Marshal(msg)
}

func (c *codexJSONAdapter) FormatDecision(permID string, approve bool) ([]byte, error) {
	dec := "denied"
	if approve {
		dec = "approved"
	}
	msg := map[string]any{
		"type":     "approval.response",
		"id":       permID,
		"decision": dec,
	}
	return json.Marshal(msg)
}

func truncateLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		s = s[:idx]
	}
	r := []rune(s)
	if len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}
