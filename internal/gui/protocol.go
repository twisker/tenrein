// Package gui communicates with the platform-native `tenrein-gui-helper`
// over stdio JSON lines (FR-GUI-01..06) and provides an optional, rate-limited
// vision-model fallback classifier (FR-GUI-03).
package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
)

// HelperBinaryName is the expected companion executable name.
func HelperBinaryName() string {
	if runtime.GOOS == "windows" {
		return "tenrein-gui-helper.exe"
	}
	return "tenrein-gui-helper"
}

// FindHelper locates `tenrein-gui-helper`: explicit path > sibling of `tenrein` > PATH.
func FindHelper(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		}
		return "", fmt.Errorf("gui helper not found at %s", explicit)
	}
	name := HelperBinaryName()
	if self, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(self), name)
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	return exec.LookPath(name)
}

// Bounds is a window rectangle in screen points/pixels.
type Bounds struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Window describes one top-level desktop window.
type Window struct {
	WindowID string `json:"window_id"`
	PID      int    `json:"pid"`
	Process  string `json:"process"`
	AppID    string `json:"app_id,omitempty"` // macOS bundle ID / Windows AUMID / Linux desktop ID
	Title    string `json:"title"`
	Bounds   Bounds `json:"bounds,omitempty"`
}

// Permissions reports OS accessibility and screen-capture permissions (FR-GUI-06).
type Permissions struct {
	OS              string   `json:"os"`
	Accessibility   bool     `json:"accessibility"`
	ScreenRecording bool     `json:"screen_recording"`
	Elevated        bool     `json:"elevated,omitempty"` // Windows UIPI note
	Notes           []string `json:"notes,omitempty"`
}

// AXTextResult is the flattened accessibility tree text of one window.
type AXTextResult struct {
	Text     string `json:"text"`
	Elements int    `json:"elements,omitempty"`
}

// ScreenshotResult is a single on-demand window capture (FR-GUI-04).
type ScreenshotResult struct {
	MIME       string `json:"mime"`
	DataBase64 string `json:"data_base64"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
}

type helperReq struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type helperResp struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Client manages a `tenrein-gui-helper` child process speaking JSON lines on stdin/stdout.
type Client struct {
	bin string

	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
	started bool
	seq     atomic.Int64
}

// NewClient prepares a helper client for the given helper binary path.
func NewClient(bin string) *Client {
	return &Client{bin: bin}
}

// Close terminates the helper subprocess if running.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeLocked()
}

func (c *Client) closeLocked() error {
	if !c.started {
		return nil
	}
	c.started = false
	if c.stdin != nil {
		_ = c.stdin.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
		_ = c.cmd.Wait()
	}
	c.cmd, c.stdin, c.stdout = nil, nil, nil
	return nil
}

func (c *Client) ensureLocked() error {
	if c.started {
		return nil
	}
	cmd := exec.Command(c.bin)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	c.cmd = cmd
	c.stdin = stdin
	c.stdout = bufio.NewReaderSize(stdout, 1<<20)
	c.started = true
	return nil
}

// Call executes one RPC against the helper process. Calls are serialized
// because stdio is a single request/response stream.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := c.ensureLocked(); err != nil {
		return err
	}
	id := c.seq.Add(1)
	b, err := json.Marshal(helperReq{ID: id, Method: method, Params: params})
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if _, err := c.stdin.Write(b); err != nil {
		_ = c.closeLocked()
		return err
	}

	type readRes struct {
		line []byte
		err  error
	}
	ch := make(chan readRes, 1)
	go func(r *bufio.Reader) {
		line, err := r.ReadBytes('\n')
		ch <- readRes{line, err}
	}(c.stdout)

	select {
	case <-ctx.Done():
		_ = c.closeLocked()
		return ctx.Err()
	case rr := <-ch:
		if rr.err != nil {
			_ = c.closeLocked()
			return rr.err
		}
		var resp helperResp
		if err := json.Unmarshal(rr.line, &resp); err != nil {
			return fmt.Errorf("gui helper invalid json: %w", err)
		}
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	}
}

func (c *Client) Permissions(ctx context.Context) (*Permissions, error) {
	var p Permissions
	if err := c.Call(ctx, "permissions", nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (c *Client) ListWindows(ctx context.Context) ([]Window, error) {
	var ws []Window
	if err := c.Call(ctx, "list_windows", nil, &ws); err != nil {
		return nil, err
	}
	return ws, nil
}

func (c *Client) AXText(ctx context.Context, w Window) (*AXTextResult, error) {
	var r AXTextResult
	if err := c.Call(ctx, "ax_text", map[string]any{"window_id": w.WindowID, "pid": w.PID}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (c *Client) Screenshot(ctx context.Context, w Window) (*ScreenshotResult, error) {
	var r ScreenshotResult
	if err := c.Call(ctx, "screenshot", map[string]any{"window_id": w.WindowID, "pid": w.PID}, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// ClickResult describes how a GUI click succeeded.
type ClickResult struct {
	OK     bool   `json:"ok"`
	Method string `json:"method"` // "ax" | "uia" | "atspi" | "coord"
	Label  string `json:"label,omitempty"`
}

// ClickButton locates a button by accessible label (falling back to optional
// window-relative coordinates relX/relY in 0..1) and activates it (FR-GUI-05).
func (c *Client) ClickButton(ctx context.Context, w Window, labels []string, rel *[2]float64) (*ClickResult, error) {
	params := map[string]any{"window_id": w.WindowID, "pid": w.PID, "labels": labels}
	if rel != nil {
		params["rel_x"] = rel[0]
		params["rel_y"] = rel[1]
	}
	var r ClickResult
	if err := c.Call(ctx, "click_button", params, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// TypeText focuses an accessible text input (or the window) and enters text,
// optionally pressing Enter to submit (FR-GUI-05).
func (c *Client) TypeText(ctx context.Context, w Window, text string, submit bool, labels []string) error {
	params := map[string]any{
		"window_id": w.WindowID,
		"pid":       w.PID,
		"text":      text,
		"submit":    submit,
		"labels":    labels,
	}
	return c.Call(ctx, "type_text", params, nil)
}

// PressKeys sends symbolic key presses (e.g. "Escape", "Enter") to the window.
func (c *Client) PressKeys(ctx context.Context, w Window, keys []string) error {
	return c.Call(ctx, "press_key", map[string]any{"window_id": w.WindowID, "pid": w.PID, "keys": keys}, nil)
}

// DefaultPermissionNotes returns platform-specific permission setup hints
// when the helper itself isn't installed or permissions are missing (FR-GUI-06).
func DefaultPermissionNotes() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"macOS: grant Accessibility and Screen Recording permissions to tenrein-gui-helper in System Settings -> Privacy & Security.",
		}
	case "windows":
		return []string{
			"Windows: UIPI prevents a non-elevated helper from reading elevated (Administrator) windows.",
		}
	default:
		return []string{
			"Linux: enable AT-SPI accessibility (GTK_MODULES=gail:atk-bridge); Wayland restricts cross-window screenshots outside xdg-desktop-portal.",
		}
	}
}
