// Package webui serves TenRein's embedded Wayfind-styled desktop and mobile web
// console, compact traffic-light widget, PWA manifests, iOS Scriptable widget
// generator, and desktop tray hooks (M4/M5).
package webui

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

//go:embed index.html
var indexHTML []byte

//go:embed widget.html
var widgetHTML []byte

const iconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
<defs>
  <radialGradient id="r" cx="35%" cy="30%" r="65%"><stop offset="0%" stop-color="#fca5a5"/><stop offset="48%" stop-color="#ef4444"/><stop offset="100%" stop-color="#991b1b"/></radialGradient>
  <radialGradient id="y" cx="35%" cy="30%" r="65%"><stop offset="0%" stop-color="#fef08a"/><stop offset="48%" stop-color="#eab308"/><stop offset="100%" stop-color="#854d0e"/></radialGradient>
  <radialGradient id="g" cx="35%" cy="30%" r="65%"><stop offset="0%" stop-color="#86efac"/><stop offset="48%" stop-color="#22c55e"/><stop offset="100%" stop-color="#166534"/></radialGradient>
</defs>
<rect width="64" height="64" rx="14" fill="#151822"/>
<rect x="18" y="6" width="28" height="52" rx="14" fill="#232838" stroke="#64748b" stroke-width="2.5"/>
<circle cx="32" cy="18" r="6.8" fill="url(#r)"/>
<circle cx="32" cy="32" r="6.8" fill="url(#y)"/>
<circle cx="32" cy="46" r="6.8" fill="url(#g)"/>
</svg>`

// Options configures optional desktop-tray and lifecycle hooks on the web UI server.
type Options struct {
	DesktopMode bool
	TrayActive  bool
	OnMinimize  func()
	OnOpen      func(instanceID string)
	OnQuit      func()
}

// NodeSummary describes node reachability for the web UI.
type NodeSummary struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Online bool   `json:"online"`
}

// ListPayload is returned by GET /api/instances.
type ListPayload struct {
	Instances []proto.Instance `json:"instances"`
	Nodes     []NodeSummary    `json:"nodes"`
}

// WidgetItem is one ultra-compact traffic-light entry for mobile widgets & desktop trays.
type WidgetItem struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Harness string `json:"harness"`
	Project string `json:"project"`
	Node    string `json:"node"`
	Status  string `json:"status"`
	Light   string `json:"light"` // green | yellow | orange | red | blue | off
	Blink   bool   `json:"blink"`
	URL     string `json:"url"`
}

// WidgetAggregate summarizes fleet traffic-light status.
type WidgetAggregate struct {
	Light   string `json:"light"`
	Blink   bool   `json:"blink"`
	NeedsMe int    `json:"needs_me"`
	Total   int    `json:"total"`
}

// WidgetPayload is returned by GET /api/widget.
type WidgetPayload struct {
	UpdatedAt string          `json:"updated_at"`
	Aggregate WidgetAggregate `json:"aggregate"`
	Items     []WidgetItem    `json:"items"`
}

// Backend abstracts single-node vs. multi-node Pool access.
type Backend interface {
	List(ctx context.Context) (*ListPayload, error)
	Snapshot(ctx context.Context, id string, lines int) (*proto.Snapshot, error)
	Act(ctx context.Context, verb string, p proto.SendParams) (*proto.ActionResult, error)
	Accounts(ctx context.Context, id string) ([]proto.Profile, error)
	SwitchAccount(ctx context.Context, p proto.AccountSwitchParams) (*proto.ActionResult, error)
	Handoff(ctx context.Context, p proto.HandoffExecuteParams) (*proto.HandoffResult, error)
	Launch(ctx context.Context, nodeName string, p proto.LaunchParams) (*proto.LaunchResult, error)
}

// PoolBackend adapts a multi-node *client.Pool to Backend.
type PoolBackend struct {
	Pool *client.Pool
}

func (b *PoolBackend) List(ctx context.Context) (*ListPayload, error) {
	res, err := b.Pool.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	out := &ListPayload{Instances: res.Instances}
	for _, t := range res.Nodes {
		out.Nodes = append(out.Nodes, NodeSummary{ID: t.ID, Name: t.Name, Online: t.Online})
	}
	return out, nil
}

func (b *PoolBackend) Snapshot(ctx context.Context, id string, lines int) (*proto.Snapshot, error) {
	c, in, err := b.Pool.Resolve(ctx, id)
	if err != nil {
		return nil, err
	}
	var snap proto.Snapshot
	if err := c.Call(ctx, "instance.snapshot", proto.SnapshotParams{ID: in.ID, Lines: lines}, &snap); err != nil {
		return nil, err
	}
	return &snap, nil
}

func (b *PoolBackend) Act(ctx context.Context, verb string, p proto.SendParams) (*proto.ActionResult, error) {
	c, in, err := b.Pool.Resolve(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.ID = in.ID
	var res proto.ActionResult
	if err := c.Call(ctx, "action."+verb, p, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (b *PoolBackend) Accounts(ctx context.Context, id string) ([]proto.Profile, error) {
	c, in, err := b.Pool.Resolve(ctx, id)
	if err != nil {
		return nil, err
	}
	var list []proto.Profile
	if err := c.Call(ctx, "account.list", proto.AccountListParams{Harness: in.Adapter}, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (b *PoolBackend) SwitchAccount(ctx context.Context, p proto.AccountSwitchParams) (*proto.ActionResult, error) {
	c, in, err := b.Pool.Resolve(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.ID = in.ID
	var res proto.ActionResult
	if err := c.Call(ctx, "account.switch", p, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (b *PoolBackend) Handoff(ctx context.Context, p proto.HandoffExecuteParams) (*proto.HandoffResult, error) {
	c, in, err := b.Pool.Resolve(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	p.ID = in.ID
	var res proto.HandoffResult
	if err := c.Call(ctx, "handoff.execute", p, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (b *PoolBackend) Launch(ctx context.Context, nodeName string, p proto.LaunchParams) (*proto.LaunchResult, error) {
	c, err := b.Pool.NodeClient(ctx, nodeName)
	if err != nil {
		return nil, err
	}
	var res proto.LaunchResult
	if err := c.Call(ctx, "instance.launch", p, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func tokenMatch(got, want string) bool {
	return len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func statusLight(st state.Status) (light string, blink bool, needs bool, prio int) {
	switch st {
	case state.BlockedQuota:
		return "red", true, true, 5
	case state.Error:
		return "red", false, true, 4
	case state.WaitingApproval, state.WaitingInput:
		return "yellow", false, true, 3
	case state.Stalled:
		return "orange", false, true, 2
	case state.Running:
		return "green", false, false, 1
	case state.IdleDone:
		return "blue", false, false, 0
	default:
		return "off", false, false, -1
	}
}

func buildWidgetPayload(p *ListPayload, origin, token string) WidgetPayload {
	out := WidgetPayload{
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		Aggregate: WidgetAggregate{Light: "off"},
		Items:     []WidgetItem{},
	}
	if p == nil {
		return out
	}
	bestPrio := -2
	for _, in := range p.Instances {
		light, blink, needs, prio := statusLight(in.State.Status)
		if needs {
			out.Aggregate.NeedsMe++
		}
		if prio > bestPrio {
			bestPrio = prio
			out.Aggregate.Light = light
			out.Aggregate.Blink = blink
		}
		label := in.Harness
		if in.Project != "" {
			label = in.Harness + "@" + in.Project
		}
		deepURL := "/ui#inst=" + url.QueryEscape(in.ID)
		if origin != "" {
			if token != "" {
				deepURL = fmt.Sprintf("%s/?token=%s&focus=%s#inst=%s", origin, url.QueryEscape(token), url.QueryEscape(in.ID), url.QueryEscape(in.ID))
			} else {
				deepURL = fmt.Sprintf("%s/ui#inst=%s", origin, url.QueryEscape(in.ID))
			}
		}
		out.Items = append(out.Items, WidgetItem{
			ID:      in.ID,
			Label:   label,
			Harness: in.Harness,
			Project: in.Project,
			Node:    in.NodeName,
			Status:  string(in.State.Status),
			Light:   light,
			Blink:   blink,
			URL:     deepURL,
		})
	}
	out.Aggregate.Total = len(out.Items)
	return out
}

func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if r.Host == "" {
		return ""
	}
	return scheme + "://" + r.Host
}

func renderScriptableJS(origin, token string) string {
	return fmt.Sprintf(`// TenRein (十驾) — iOS Scriptable Lights-Only Home Screen Widget
// Displays ONLY 3D circular traffic-light lamps (zero text clutter).
// Tap ANY individual lamp to open TenRein directly at that harness!
const BASE = %q;
const TOKEN = %q;

const PALETTE = {
  green:  { outer: "#15803d", mid: "#22c55e", hi: "#bbf7d0" },
  yellow: { outer: "#a16207", mid: "#eab308", hi: "#fef9c3" },
  orange: { outer: "#c2410c", mid: "#f97316", hi: "#ffedd5" },
  red:    { outer: "#991b1b", mid: "#ef4444", hi: "#fecaca" },
  blue:   { outer: "#1d4ed8", mid: "#3b82f6", hi: "#dbeafe" },
  off:    { outer: "#1e2330", mid: "#333b4d", hi: "#64748b" },
};

function drawLamp(light, size) {
  const dc = new DrawContext();
  dc.size = new Size(size, size);
  dc.opaque = false;
  dc.respectScreenScale = true;
  const p = PALETTE[light] || PALETTE.off;

  // Recessed anodized socket ring
  dc.setFillColor(new Color("#10131b"));
  dc.fillEllipse(new Rect(1, 1, size - 2, size - 2));
  dc.setStrokeColor(new Color("#3b4358"));
  dc.setLineWidth(1.5);
  dc.strokeEllipse(new Rect(1.5, 1.5, size - 3, size - 3));

  // Outer rim + lit glass dome + specular highlight
  const pad = size * 0.14;
  dc.setFillColor(new Color(p.outer));
  dc.fillEllipse(new Rect(pad, pad, size - pad * 2, size - pad * 2));
  const m = pad + size * 0.05;
  dc.setFillColor(new Color(p.mid));
  dc.fillEllipse(new Rect(m, m - 0.5, size - m * 2, size - m * 2));
  const hi = size * 0.22;
  dc.setFillColor(new Color(p.hi, 0.85));
  dc.fillEllipse(new Rect(size * 0.28, size * 0.24, hi, hi * 0.72));
  return dc.getImage();
}

async function fetchLights() {
  const req = new Request(BASE + "/api/widget");
  if (TOKEN) req.headers = { Authorization: "Bearer " + TOKEN };
  req.timeoutInterval = 8;
  return await req.loadJSON();
}

async function createWidget() {
  const w = new ListWidget();
  w.backgroundColor = new Color("#171b26");
  w.setPadding(12, 12, 12, 12);
  w.url = TOKEN ? (BASE + "/?token=" + encodeURIComponent(TOKEN)) : (BASE + "/ui");

  let items = [];
  try {
    const data = await fetchLights();
    items = data.items || [];
  } catch (_) {}

  if (!items.length) {
    const row = w.addStack();
    row.layoutHorizontally();
    row.addSpacer();
    const img = row.addImage(drawLamp("off", 46));
    img.imageSize = new Size(46, 46);
    row.addSpacer();
    return w;
  }

  const isSmall = config.widgetFamily === "small";
  const cols = isSmall ? 2 : 5;
  const lampSize = isSmall ? 50 : 44;
  const shown = items.slice(0, isSmall ? 4 : 10);

  w.addSpacer();
  for (let i = 0; i < shown.length; i += cols) {
    const row = w.addStack();
    row.layoutHorizontally();
    row.centerAlignContent();
    row.spacing = isSmall ? 14 : 12;
    row.addSpacer();
    for (const it of shown.slice(i, i + cols)) {
      const cell = row.addStack();
      cell.url = it.url; // Tap this lamp -> jump directly to this harness!
      const img = cell.addImage(drawLamp(it.light, lampSize));
      img.imageSize = new Size(lampSize, lampSize);
    }
    row.addSpacer();
    if (i + cols < shown.length) w.addSpacer(10);
  }
  w.addSpacer();
  return w;
}

const widget = await createWidget();
if (config.runsInWidget) Script.setWidget(widget);
else await widget.presentMedium();
Script.complete();
`, origin, token)
}

// Handler builds the HTTP handler for the mobile/desktop web controller.
func Handler(b Backend, token string) http.Handler {
	return HandlerWithOptions(b, token, Options{})
}

// HandlerWithOptions builds the HTTP handler with optional desktop-tray hooks.
func HandlerWithOptions(b Backend, token string, opts Options) http.Handler {
	mux := http.NewServeMux()
	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	}
	serveWidget := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(widgetHTML)
	}
	mux.HandleFunc("GET /", serveIndex)
	mux.HandleFunc("GET /ui", serveIndex)
	mux.HandleFunc("GET /widget", serveWidget)
	mux.HandleFunc("GET /icon.svg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write([]byte(iconSVG))
	})
	mux.HandleFunc("GET /manifest.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"name":             "TenRein 十驾",
			"short_name":       "TenRein",
			"start_url":        "/ui",
			"display":          "standalone",
			"background_color": "#191d28",
			"theme_color":      "#191d28",
			"icons":            []map[string]any{{"src": "/icon.svg", "sizes": "any", "type": "image/svg+xml"}},
		})
	})
	mux.HandleFunc("GET /widget/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"name":             "TenRein Lights",
			"short_name":       "TenRein",
			"start_url":        "/widget",
			"display":          "standalone",
			"background_color": "#191d28",
			"theme_color":      "#191d28",
			"icons":            []map[string]any{{"src": "/icon.svg", "sizes": "any", "type": "image/svg+xml"}},
		})
	})
	mux.HandleFunc("GET /widget/scriptable.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(renderScriptableJS(requestOrigin(r), token)))
	})
	mux.HandleFunc("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"desktop_mode": opts.DesktopMode,
			"tray_active":  opts.TrayActive,
		})
	})
	mux.HandleFunc("GET /api/widget", func(w http.ResponseWriter, r *http.Request) {
		p, err := b.List(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, buildWidgetPayload(p, requestOrigin(r), token))
	})
	mux.HandleFunc("GET /api/instances", func(w http.ResponseWriter, r *http.Request) {
		p, err := b.List(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, p)
	})
	mux.HandleFunc("GET /api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		snap, err := b.Snapshot(r.Context(), id, lines)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, snap)
	})
	mux.HandleFunc("POST /api/action", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID      string `json:"id"`
			Verb    string `json:"verb"`
			Text    string `json:"text"`
			Rev     uint64 `json:"rev"`
			Confirm bool   `json:"confirm"`
			Force   bool   `json:"force"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		res, err := b.Act(r.Context(), req.Verb, proto.SendParams{
			IDParams: proto.IDParams{ID: req.ID, Rev: req.Rev, Confirm: req.Confirm, Force: req.Force},
			Text:     req.Text,
		})
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, res)
	})
	mux.HandleFunc("GET /api/accounts", func(w http.ResponseWriter, r *http.Request) {
		list, err := b.Accounts(r.Context(), r.URL.Query().Get("id"))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, list)
	})
	mux.HandleFunc("POST /api/switch", func(w http.ResponseWriter, r *http.Request) {
		var req proto.AccountSwitchParams
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		res, err := b.SwitchAccount(r.Context(), req)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, res)
	})
	mux.HandleFunc("POST /api/handoff", func(w http.ResponseWriter, r *http.Request) {
		var req proto.HandoffExecuteParams
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		res, err := b.Handoff(r.Context(), req)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, res)
	})
	mux.HandleFunc("POST /api/launch", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Node string `json:"node"`
			proto.LaunchParams
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		res, err := b.Launch(r.Context(), req.Node, req.LaunchParams)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, res)
	})
	mux.HandleFunc("POST /api/batch-approve", func(w http.ResponseWriter, r *http.Request) {
		p, err := b.List(r.Context())
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		approved := 0
		var errs []string
		for _, in := range p.Instances {
			if in.State.Status == state.WaitingApproval && in.Has(proto.CapApprove) {
				if _, aerr := b.Act(r.Context(), "approve", proto.SendParams{IDParams: proto.IDParams{ID: in.ID, Rev: in.State.Rev}}); aerr != nil {
					errs = append(errs, in.ID+": "+aerr.Error())
				} else {
					approved++
				}
			}
		}
		writeJSON(w, 200, map[string]any{"ok": len(errs) == 0, "approved": approved, "errors": errs})
	})
	mux.HandleFunc("POST /api/window/minimize", func(w http.ResponseWriter, r *http.Request) {
		if opts.OnMinimize != nil {
			opts.OnMinimize()
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/window/open", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if opts.OnOpen != nil {
			opts.OnOpen(req.ID)
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
		if opts.OnQuit != nil {
			go opts.OnQuit()
		}
	})

	if token == "" {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// PWA icon & manifests do not leak any fleet data and must load before cookie auth in some browsers.
		if r.URL.Path == "/icon.svg" || r.URL.Path == "/manifest.json" || r.URL.Path == "/widget/manifest.json" {
			mux.ServeHTTP(w, r)
			return
		}
		if q := r.URL.Query().Get("token"); q != "" && tokenMatch(q, token) {
			http.SetCookie(w, &http.Cookie{
				Name:     "tenrein_token",
				Value:    token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			target := "/ui"
			if r.URL.Path == "/widget" {
				target = "/widget"
			} else if focus := r.URL.Query().Get("focus"); focus != "" {
				target = "/ui#inst=" + url.QueryEscape(focus)
			}
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") && tokenMatch(strings.TrimPrefix(hdr, "Bearer "), token) {
			mux.ServeHTTP(w, r)
			return
		}
		if ck, err := r.Cookie("tenrein_token"); err == nil && tokenMatch(ck.Value, token) {
			mux.ServeHTTP(w, r)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized: open the pairing URL or pass Bearer token"})
	})
}
