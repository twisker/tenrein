package node

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// dshLoop polls a local DeepSeek Harness web server (default 127.0.0.1:3080,
// FR-ADP-04) and mirrors active sessions as attach-level A (local API)
// instances. Completely silent when dsh is not running.
func (n *Node) dshLoop(ctx context.Context) {
	addr := strings.TrimSpace(n.cfg.Node.DSHAddr)
	if addr == "" || strings.EqualFold(addr, "off") || strings.EqualFold(addr, "disabled") {
		return
	}
	if !strings.HasPrefix(addr, "http://") && !strings.HasPrefix(addr, "https://") {
		addr = "http://" + addr
	}
	addr = strings.TrimRight(addr, "/")

	hc := &http.Client{Timeout: 800 * time.Millisecond}
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	n.pollDSH(ctx, hc, addr)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.pollDSH(ctx, hc, addr)
		}
	}
}

type dshSession struct {
	ID      string
	Title   string
	Cwd     string
	Status  string
	Model   string
	Summary string
}

func (n *Node) pollDSH(ctx context.Context, hc *http.Client, baseURL string) {
	sessions, ok := fetchDSHSessions(ctx, hc, baseURL)
	if !ok {
		// Server not running: mark any previously discovered dsh instances stopped.
		n.markGoneDSH(nil)
		return
	}
	pack := n.reg.MustGet("dsh")
	now := time.Now()
	seen := map[string]bool{}
	for _, s := range sessions {
		if s.ID == "" {
			continue
		}
		short := s.ID
		if len(short) > 8 {
			short = short[:8]
		}
		id := "dsh-" + short
		seen[id] = true

		proj := s.Title
		if proj == "" && s.Cwd != "" {
			proj = filepath.Base(s.Cwd)
		}
		if proj == "" {
			proj = short
		}

		n.upsert(id, func() *inst {
			return &inst{
				fuser:        state.NewFuser(0),
				pack:         pack,
				dshBaseURL:   baseURL,
				dshSessionID: s.ID,
				lastEvent:    now,
				Instance: proto.Instance{
					ID:           id,
					NodeID:       n.info.ID,
					NodeName:     n.info.Name,
					Harness:      "dsh",
					Kind:         proto.KindWeb,
					Adapter:      "dsh",
					AttachLevel:  proto.AttachAPI,
					Cwd:          s.Cwd,
					Project:      proj,
					GitBranch:    gitBranch(s.Cwd),
					Model:        s.Model,
					StartedAt:    now,
					Capabilities: []string{proto.CapRead, proto.CapInput, proto.CapApprove, proto.CapInterrupt},
					State:        proto.StateInfo{Status: state.Unknown, Since: now},
				},
			}
		}, func(in *inst) {
			in.dshBaseURL = baseURL
			in.dshSessionID = s.ID
			if s.Model != "" {
				in.Model = s.Model
			}
		})

		st := mapDSHStatus(s.Status)
		n.apply(id, state.Report{
			Status: st,
			Source: state.SrcAPI,
			Reason: "dsh api: " + s.Status,
			At:     now,
		}, s.Summary)
	}
	n.markGoneDSH(seen)
}

func (n *Node) markGoneDSH(seen map[string]bool) {
	var gone []string
	n.mu.Lock()
	for id, in := range n.insts {
		if in.dshBaseURL != "" && !seen[id] && in.State.Status != state.Stopped {
			gone = append(gone, id)
		}
	}
	n.mu.Unlock()
	for _, id := range gone {
		n.apply(id, state.Report{Status: state.Stopped, Source: state.SrcAPI, Reason: "dsh session ended", At: time.Now()}, "")
	}
}

func fetchDSHSessions(ctx context.Context, hc *http.Client, baseURL string) ([]dshSession, bool) {
	endpoints := []string{"/api/sessions", "/sessions", "/api/v1/sessions"}
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+ep, nil)
		if err != nil {
			continue
		}
		resp, err := hc.Do(req)
		if err != nil {
			return nil, false // connection refused -> server not running
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 {
			continue
		}
		if list, ok := decodeDSHSessions(body); ok {
			return list, true
		}
	}
	return nil, false
}

func decodeDSHSessions(body []byte) ([]dshSession, bool) {
	var rawList []map[string]any
	if json.Unmarshal(body, &rawList) != nil {
		var wrap struct {
			Sessions []map[string]any `json:"sessions"`
			Data     []map[string]any `json:"data"`
		}
		if json.Unmarshal(body, &wrap) != nil {
			return nil, false
		}
		rawList = wrap.Sessions
		if len(rawList) == 0 {
			rawList = wrap.Data
		}
	}
	getStr := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				if s, ok := v.(string); ok && s != "" {
					return s
				}
			}
		}
		return ""
	}
	out := make([]dshSession, 0, len(rawList))
	for _, m := range rawList {
		out = append(out, dshSession{
			ID:      getStr(m, "id", "session_id", "sessionId"),
			Title:   getStr(m, "title", "name", "project"),
			Cwd:     getStr(m, "cwd", "workdir", "working_dir", "path"),
			Status:  getStr(m, "status", "state"),
			Model:   getStr(m, "model"),
			Summary: getStr(m, "summary", "last_message", "lastMessage"),
		})
	}
	return out, true
}

func mapDSHStatus(s string) state.Status {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "running", "thinking", "streaming", "busy", "active":
		return state.Running
	case "waiting_approval", "approval", "permission", "pending_approval":
		return state.WaitingApproval
	case "waiting_input", "waiting", "input", "question":
		return state.WaitingInput
	case "idle", "done", "completed", "ready":
		return state.IdleDone
	case "quota", "rate_limit", "rate_limited", "blocked_quota":
		return state.BlockedQuota
	case "error", "failed":
		return state.Error
	case "stopped", "closed", "exited":
		return state.Stopped
	}
	return state.Unknown
}

func dshSnapshot(ctx context.Context, baseURL, sessionID string) (*proto.Snapshot, error) {
	hc := &http.Client{Timeout: 3 * time.Second}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/sessions/%s/messages", baseURL, sessionID), nil)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("dsh HTTP %d", resp.StatusCode)
	}
	var msgs []map[string]any
	if json.Unmarshal(body, &msgs) != nil {
		var wrap struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.Unmarshal(body, &wrap)
		msgs = wrap.Messages
	}
	var lines []string
	for _, m := range msgs {
		role, _ := m["role"].(string)
		content, _ := m["content"].(string)
		if content == "" {
			content, _ = m["text"].(string)
		}
		if content != "" {
			lines = append(lines, fmt.Sprintf("[%s] %s", role, content))
		}
	}
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return &proto.Snapshot{Cols: 100, Rows: len(lines), Screen: strings.Join(lines, "\n"), At: time.Now()}, nil
}

func dshAct(ctx context.Context, baseURL, sessionID, verb, text string) error {
	hc := &http.Client{Timeout: 5 * time.Second}
	var urlPath string
	var payload any
	switch verb {
	case "send", "continue":
		if verb == "continue" && text == "" {
			text = "continue"
		}
		urlPath = fmt.Sprintf("/api/sessions/%s/messages", sessionID)
		payload = map[string]string{"content": text, "message": text}
	case "approve":
		urlPath = fmt.Sprintf("/api/sessions/%s/approve", sessionID)
		payload = map[string]bool{"approved": true}
	case "deny":
		urlPath = fmt.Sprintf("/api/sessions/%s/deny", sessionID)
		payload = map[string]bool{"approved": false}
	case "interrupt":
		urlPath = fmt.Sprintf("/api/sessions/%s/abort", sessionID)
		payload = map[string]bool{"abort": true}
	default:
		return fmt.Errorf("unsupported dsh verb %q", verb)
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+urlPath, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("dsh HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
