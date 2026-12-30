package host

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/twisker/tenrein/internal/proto"
)

// The session socket is only reachable by the current user (0600 socket in a
// 0700 directory), so these endpoints need no further authentication; the
// node enforces scopes for remote callers before forwarding.

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Session) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.Info())
	})
	mux.HandleFunc("GET /snapshot", func(w http.ResponseWriter, r *http.Request) {
		lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		writeJSON(w, 200, s.Snapshot(lines, r.URL.Query().Get("styled") == "1"))
	})
	mux.HandleFunc("POST /input", func(w http.ResponseWriter, r *http.Request) {
		var req proto.InputRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		queued, err := s.Inject(r.Context(), req)
		switch {
		case errors.Is(err, errBusy):
			writeJSON(w, 409, map[string]any{"error": err.Error(), "queued": queued})
		case err != nil:
			writeJSON(w, 500, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, 200, map[string]any{"ok": true, "queued": queued})
		}
	})
	mux.HandleFunc("POST /restart", func(w http.ResponseWriter, r *http.Request) {
		var req proto.RestartRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if err := s.Restart(r.Context(), req); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "info": s.Info()})
	})
	mux.HandleFunc("GET /events", s.handleEvents)
	mux.HandleFunc("GET /attach", s.handleAttach)
	return mux
}

func (s *Session) handleEvents(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := c.CloseRead(r.Context())
	ch, hello := s.subscribe()
	defer s.unsubscribe(ch)
	if err := writeWS(ctx, c, hello); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-ch:
			if err := writeWS(ctx, c, ev); err != nil {
				return
			}
			if ev.Type == "exit" {
				c.Close(websocket.StatusNormalClosure, "exited")
				return
			}
		case <-s.done:
			// Drain anything left, then close.
			for {
				select {
				case ev := <-ch:
					_ = writeWS(ctx, c, ev)
				default:
					c.Close(websocket.StatusNormalClosure, "exited")
					return
				}
			}
		}
	}
}

func writeWS(ctx context.Context, c *websocket.Conn, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.Write(wctx, websocket.MessageText, b)
}

// AttachHello is the first (text) message on an attach stream.
type AttachHello struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
	ReadOnly  bool   `json:"read_only"`
}

// handleAttach streams the PTY to a remote client (FR-SHIM-10). Binary
// messages carry terminal bytes in both directions.
func (s *Session) handleAttach(w http.ResponseWriter, r *http.Request) {
	ro := r.URL.Query().Get("mode") == "ro"
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	out := s.addAttach()
	defer s.removeAttach(out)

	cols, rows := s.scr.Size()
	if err := writeWS(ctx, c, AttachHello{Type: "hello", SessionID: s.info.SessionID, Cols: cols, Rows: rows, ReadOnly: ro}); err != nil {
		return
	}
	if err := c.Write(ctx, websocket.MessageBinary, s.scr.Repaint()); err != nil {
		return
	}

	go func() {
		defer cancel()
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			if typ != websocket.MessageBinary || ro {
				continue
			}
			s.writeMu.Lock()
			if p := s.currentProc(); p != nil {
				_, _ = p.Write(data)
			}
			s.writeMu.Unlock()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.done:
			c.Close(websocket.StatusNormalClosure, "exited")
			return
		case chunk := <-out:
			if err := c.Write(ctx, websocket.MessageBinary, chunk); err != nil {
				return
			}
		}
	}
}
