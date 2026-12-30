package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/state"
)

// VisionClassifier calls a user-provided OpenAI-compatible vision endpoint to
// classify a GUI window screenshot when AX rules cannot determine state
// (FR-GUI-03). Disabled by default and strictly rate-limited per window.
type VisionClassifier struct {
	enabled  bool
	url      string
	model    string
	apiKey   string
	minEvery time.Duration
	hc       *http.Client

	mu   sync.Mutex
	last map[string]time.Time
}

// NewVisionClassifier builds a classifier from [gui] config.
func NewVisionClassifier(cfg config.GUI) *VisionClassifier {
	minEvery := time.Duration(cfg.VisionMinSec) * time.Second
	if minEvery <= 0 {
		minEvery = 60 * time.Second
	}
	return &VisionClassifier{
		enabled:  cfg.VisionEnable && cfg.VisionURL != "" && cfg.VisionModel != "",
		url:      cfg.VisionURL,
		model:    cfg.VisionModel,
		apiKey:   cfg.VisionAPIKey,
		minEvery: minEvery,
		hc:       &http.Client{Timeout: 15 * time.Second},
		last:     map[string]time.Time{},
	}
}

// Enabled reports whether vision classification is configured and enabled.
func (v *VisionClassifier) Enabled() bool { return v != nil && v.enabled }

// Classify inspects a base64 PNG screenshot for windowID if allowed by the
// per-window rate limit. Returns (status, summary, called, err).
func (v *VisionClassifier) Classify(ctx context.Context, windowID, mime, imgBase64 string) (state.Status, string, bool, error) {
	if !v.Enabled() || imgBase64 == "" {
		return state.Unknown, "", false, nil
	}
	if mime == "" {
		mime = "image/png"
	}
	v.mu.Lock()
	if prev, ok := v.last[windowID]; ok && time.Since(prev) < v.minEvery {
		v.mu.Unlock()
		return state.Unknown, "", false, nil
	}
	v.last[windowID] = time.Now()
	v.mu.Unlock()

	prompt := `Classify this AI coding assistant desktop window into ONE state from: RUNNING, WAITING_APPROVAL, WAITING_INPUT, IDLE_DONE, BLOCKED_QUOTA, ERROR, UNKNOWN. Reply strictly as JSON: {"state":"...","summary":"one short sentence"}`
	reqBody := map[string]any{
		"model": v.model,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": prompt},
					{"type": "image_url", "image_url": map[string]string{"url": "data:" + mime + ";base64," + imgBase64}},
				},
			},
		},
		"max_tokens": 120,
	}
	b, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.url, bytes.NewReader(b))
	if err != nil {
		return state.Unknown, "", true, err
	}
	req.Header.Set("Content-Type", "application/json")
	if v.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+v.apiKey)
	}
	resp, err := v.hc.Do(req)
	if err != nil {
		return state.Unknown, "", true, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return state.Unknown, "", true, fmt.Errorf("vision API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return state.Unknown, "", true, fmt.Errorf("unexpected vision response")
	}
	text := strings.TrimSpace(parsed.Choices[0].Message.Content)
	// Strip optional markdown code fences.
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)

	var out struct {
		State   string `json:"state"`
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		// Fall back to token search.
		for _, st := range state.All {
			if strings.Contains(strings.ToUpper(text), string(st)) {
				return st, "", true, nil
			}
		}
		return state.Unknown, "", true, nil
	}
	st, ok := state.Parse(out.State)
	if !ok {
		return state.Unknown, out.Summary, true, nil
	}
	return st, out.Summary, true, nil
}
