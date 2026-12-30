// Package webui serves TenRein's embedded mobile-friendly web console (M4, G8).
// It runs either directly on a node (behind mTLS or a bearer token) or as a
// multi-node aggregator via `tenrein web`.
package webui

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/twisker/tenrein/internal/client"
	"github.com/twisker/tenrein/internal/proto"
)

//go:embed index.html
var indexHTML []byte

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

// Backend abstracts single-node vs. multi-node Pool access.
type Backend interface {
	List(ctx context.Context) (*ListPayload, error)
	Snapshot(ctx context.Context, id string, lines int) (*proto.Snapshot, error)
	Act(ctx context.Context, verb string, p proto.SendParams) (*proto.ActionResult, error)
	Accounts(ctx context.Context, id string) ([]proto.Profile, error)
	SwitchAccount(ctx context.Context, p proto.AccountSwitchParams) (*proto.ActionResult, error)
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

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func tokenMatch(got, want string) bool {
	return len(got) == len(want) && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// Handler builds the HTTP handler for the mobile web controller. When token is
// non-empty, every request must carry a matching cookie, Bearer header, or
// `?token=` query parameter (which sets an HttpOnly cookie and redirects).
func Handler(b Backend, token string) http.Handler {
	mux := http.NewServeMux()
	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	}
	mux.HandleFunc("GET /", serveIndex)
	mux.HandleFunc("GET /ui", serveIndex)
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

	if token == "" {
		return mux
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("token"); q != "" && tokenMatch(q, token) {
			http.SetCookie(w, &http.Cookie{
				Name:     "tenrein_token",
				Value:    token,
				Path:     "/",
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
			http.Redirect(w, r, "/ui", http.StatusFound)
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
