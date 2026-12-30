package node

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// BrowserTabReport is pushed by the TenRein MV3 browser extension for each open
// web-based AI harness tab (ChatGPT Web, Claude.ai, Gemini Web, DeepSeek Chat).
type BrowserTabReport struct {
	TabID        string   `json:"tab_id"`
	Site         string   `json:"site"` // chatgpt-web | claude-web | gemini-web | deepseek-web
	Title        string   `json:"title"`
	URL          string   `json:"url"`
	Status       string   `json:"status"` // RUNNING | WAITING_APPROVAL | WAITING_INPUT | IDLE_DONE | BLOCKED_QUOTA | ERROR
	Summary      string   `json:"summary,omitempty"`
	Snippet      string   `json:"snippet,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// BrowserCommand is queued on the node and delivered to the browser extension
// on its next heartbeat poll.
type BrowserCommand struct {
	ID    string `json:"id"`
	TabID string `json:"tab_id"`
	Verb  string `json:"verb"` // send | approve | deny | continue | interrupt | focus
	Text  string `json:"text,omitempty"`
}

// EnsureBrowserToken loads or generates the local bearer token used by the
// browser extension bridge (stored 0600 in ~/.tenrein/browser.token).
func EnsureBrowserToken() (string, error) {
	p := paths.BrowserTokenFile()
	if b, err := os.ReadFile(p); err == nil {
		if tok := strings.TrimSpace(string(b)); len(tok) >= 16 {
			return tok, nil
		}
	}
	if err := paths.EnsureDir(paths.Root()); err != nil {
		return "", err
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(raw)
	if err := os.WriteFile(p, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (n *Node) serveBrowserBridge(ctx context.Context) {
	addr := strings.TrimSpace(n.cfg.Browser.Listen)
	if addr == "" || strings.EqualFold(addr, "off") || strings.EqualFold(addr, "none") {
		return
	}
	if !isLoopbackAddr(addr) {
		n.log.Warn("browser bridge must bind loopback only; ignoring non-loopback address", "addr", addr)
		return
	}
	tok, err := EnsureBrowserToken()
	if err != nil {
		n.log.Warn("browser bridge token", "err", err)
		return
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		n.log.Warn("browser bridge listen", "addr", addr, "err", err)
		return
	}
	n.log.Info("browser extension bridge listening", "addr", ln.Addr().String())
	srv := &http.Server{Handler: n.BrowserBridgeHandler(tok), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		n.log.Warn("browser bridge", "err", err)
	}
}

// BrowserBridgeHandler builds the loopback HTTP handler for the browser extension.
func (n *Node) BrowserBridgeHandler(token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/browser/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tabs []BrowserTabReport `json:"tabs"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		cmds := n.IngestBrowserHeartbeat(req.Tabs)
		writeJSON(w, 200, map[string]any{"ok": true, "node": n.info.Name, "commands": cmds})
	})
	mux.HandleFunc("GET /v1/browser/ping", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "node": n.info.Name})
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Allow Chrome/Firefox/Edge extension origins only (never arbitrary web pages!).
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "chrome-extension://") || strings.HasPrefix(origin, "moz-extension://") || strings.HasPrefix(origin, "extension://") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		hdr := r.Header.Get("Authorization")
		got := strings.TrimPrefix(hdr, "Bearer ")
		if !strings.HasPrefix(hdr, "Bearer ") || len(got) != len(token) || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			writeJSON(w, 401, map[string]string{"error": "unauthorized: set TenRein browser.token"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func parseBrowserStatus(s string) state.Status {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "RUNNING":
		return state.Running
	case "WAITING_APPROVAL":
		return state.WaitingApproval
	case "WAITING_INPUT":
		return state.WaitingInput
	case "BLOCKED_QUOTA":
		return state.BlockedQuota
	case "ERROR":
		return state.Error
	case "STALLED":
		return state.Stalled
	default:
		return state.IdleDone
	}
}

// IngestBrowserHeartbeat reconciles live browser tabs into the node's instance
// registry and returns any pending commands queued for the extension.
func (n *Node) IngestBrowserHeartbeat(tabs []BrowserTabReport) []BrowserCommand {
	now := time.Now()
	seen := map[string]bool{}

	for _, tab := range tabs {
		if strings.TrimSpace(tab.TabID) == "" {
			continue
		}
		id := "ext-" + tab.TabID
		seen[id] = true
		site := strings.TrimSpace(tab.Site)
		if site == "" {
			site = "browser-ai"
		}
		proj := strings.TrimSpace(tab.Title)
		if proj == "" {
			proj = site
		}
		if r := []rune(proj); len(r) > 36 {
			proj = string(r[:35]) + "…"
		}
		caps := tab.Capabilities
		if len(caps) == 0 {
			caps = []string{proto.CapRead, proto.CapInput, proto.CapApprove, proto.CapInterrupt}
		}

		n.mu.Lock()
		in, exists := n.insts[id]
		if !exists {
			in = &inst{
				Instance: proto.Instance{
					ID:           id,
					NodeID:       n.info.ID,
					NodeName:     n.info.Name,
					Harness:      site,
					Kind:         proto.KindBrowser,
					Adapter:      site,
					AttachLevel:  proto.AttachBrowser,
					Cwd:          tab.URL,
					Project:      proj,
					StartedAt:    now,
					Capabilities: caps,
					State: proto.StateInfo{
						Status: state.Unknown,
						Source: state.SrcAPI,
						Since:  now,
					},
				},
				fuser:          state.NewFuser(0),
				browserTabID:   tab.TabID,
				browserURL:     tab.URL,
				browserSnippet: tab.Snippet,
				lastEvent:      now,
			}
			n.insts[id] = in
		} else {
			in.Project = proj
			in.Cwd = tab.URL
			in.browserURL = tab.URL
			if tab.Snippet != "" {
				in.browserSnippet = tab.Snippet
			}
			in.lastEvent = now
		}
		n.mu.Unlock()

		n.apply(id, state.Report{
			Status: parseBrowserStatus(tab.Status),
			Source: state.SrcAPI,
			Reason: "browser-ext",
			At:     now,
		}, tab.Summary)
	}

	// Remove browser tabs that disappeared from heartbeat.
	var removed []string
	n.mu.Lock()
	for id, in := range n.insts {
		if in.browserTabID != "" && !seen[id] && now.Sub(in.lastEvent) > 15*time.Second {
			delete(n.insts, id)
			removed = append(removed, id)
		}
	}
	cmds := n.browserCmds
	n.browserCmds = nil
	n.mu.Unlock()

	for _, id := range removed {
		n.publish(proto.InstanceEvent{Type: "remove", ID: id})
	}
	return cmds
}

func (n *Node) enqueueBrowserCommand(tabID, verb, text string) {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	n.mu.Lock()
	n.browserCmds = append(n.browserCmds, BrowserCommand{
		ID:    hex.EncodeToString(b),
		TabID: tabID,
		Verb:  verb,
		Text:  text,
	})
	n.mu.Unlock()
}
