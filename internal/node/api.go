package node

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/twisker/tenrein/internal/localipc"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/webui"
)

// Handler returns the HTTP API for a given caller identity. The local
// socket uses an owner identity; the remote mTLS listener (M2) derives the
// caller from the client certificate.
//
//	POST /v1/rpc          single JSON-RPC 2.0 request
//	GET  /v1/ws           JSON-RPC over WebSocket, with instance.subscribe pushes
//	GET  /v1/attach?id=   PTY stream proxy (binary frames)
//	POST /v1/hook         hook event ingestion (local only)
//	POST /v1/host/announce  host session announcement (local only)
func (n *Node) Handler(c Caller) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, n.info)
	})
	mux.HandleFunc("POST /v1/rpc", func(w http.ResponseWriter, r *http.Request) {
		var req proto.Request
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
			writeJSON(w, 200, proto.Response{JSONRPC: proto.Version, Error: proto.Errf(proto.CodeParse, "%v", err)})
			return
		}
		writeJSON(w, 200, n.dispatch(r.Context(), c, req))
	})
	mux.HandleFunc("GET /v1/ws", func(w http.ResponseWriter, r *http.Request) { n.serveWS(w, r, c) })
	mux.HandleFunc("GET /v1/attach", func(w http.ResponseWriter, r *http.Request) { n.serveAttach(w, r, c) })
	if n.lights != nil && c.Allows(ScopeRead) {
		lh := n.lights.Handler()
		mux.Handle("GET /v1/lights", lh)
		mux.Handle("GET /v1/lights/ws", lh)
	}
	// Node-served mobile web UI (protected by the same mTLS caller identity, M4).
	webH := webui.Handler(&nodeWebBackend{n: n, c: c}, "")
	mux.Handle("GET /ui", webH)
	mux.Handle("GET /api/", webH)
	mux.Handle("POST /api/", webH)
	if c.CertID == "local" {
		mux.HandleFunc("POST /v1/hook", func(w http.ResponseWriter, r *http.Request) {
			var ev proto.HookEvent
			if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&ev); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			n.IngestHook(ev)
			w.WriteHeader(204)
		})
		mux.HandleFunc("POST /v1/host/announce", func(w http.ResponseWriter, r *http.Request) {
			n.ensureWatch(context.Background(), r.URL.Query().Get("id"))
			w.WriteHeader(204)
		})
	}
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(id json.RawMessage, v any) proto.Response {
	b, err := json.Marshal(v)
	if err != nil {
		return fail(id, proto.Errf(proto.CodeInternal, "%v", err))
	}
	return proto.Response{JSONRPC: proto.Version, ID: id, Result: b}
}

func fail(id json.RawMessage, e *proto.Error) proto.Response {
	return proto.Response{JSONRPC: proto.Version, ID: id, Error: e}
}

func decode[T any](req proto.Request) (T, *proto.Error) {
	var v T
	if len(req.Params) == 0 {
		return v, nil
	}
	if err := json.Unmarshal(req.Params, &v); err != nil {
		return v, proto.Errf(proto.CodeInvalidParams, "%v", err)
	}
	return v, nil
}

// dispatch executes one JSON-RPC request (PRD §10.2).
func (n *Node) dispatch(ctx context.Context, c Caller, req proto.Request) proto.Response {
	need := func(scope string) *proto.Error {
		if !c.Allows(scope) {
			return proto.Errf(proto.CodeForbidden, "certificate %s lacks scope %q", c.CertID, scope)
		}
		return nil
	}
	switch req.Method {
	case "node.info":
		return ok(req.ID, n.info)

	case "roster.get":
		if !c.Allows(ScopeRead) && !c.Allows(ScopeRoster) {
			return fail(req.ID, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope read/roster", c.CertID))
		}
		b, err := n.RosterBundle()
		if err != nil {
			return fail(req.ID, proto.Errf(proto.CodeUnavailable, "%v", err))
		}
		return ok(req.ID, b)

	case "roster.push":
		if !c.Allows(ScopeRead) && !c.Allows(ScopeRoster) {
			return fail(req.ID, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope roster", c.CertID))
		}
		p, e := decode[pki.RosterBundle](req)
		if e != nil {
			return fail(req.ID, e)
		}
		changed, err := n.MergeRoster(p)
		if err != nil {
			return fail(req.ID, proto.Errf(proto.CodeInvalidParams, "%v", err))
		}
		return ok(req.ID, map[string]any{"ok": true, "changed": changed})

	case "instance.list":
		if e := need(ScopeRead); e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, n.List())

	case "instance.get":
		if e := need(ScopeRead); e != nil {
			return fail(req.ID, e)
		}
		p, e := decode[proto.IDParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		in, e := n.Resolve(p.ID)
		if e != nil {
			return fail(req.ID, e)
		}
		n.mu.Lock()
		snap := in.Instance
		n.mu.Unlock()
		return ok(req.ID, snap)

	case "instance.snapshot":
		if e := need(ScopeRead); e != nil {
			return fail(req.ID, e)
		}
		p, e := decode[proto.SnapshotParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		in, e := n.Resolve(p.ID)
		if e != nil {
			return fail(req.ID, e)
		}
		snap, e := n.Snapshot(ctx, in, p.Lines, p.Styled)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, snap)

	case "instance.history":
		if e := need(ScopeRead); e != nil {
			return fail(req.ID, e)
		}
		p, e := decode[proto.HistoryParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		in, e := n.Resolve(p.ID)
		if e != nil {
			return fail(req.ID, e)
		}
		h, err := n.st.History(in.ID, p.Limit)
		if err != nil {
			return fail(req.ID, proto.Errf(proto.CodeInternal, "%v", err))
		}
		return ok(req.ID, h)

	case "action.send", "action.approve", "action.deny", "action.continue", "action.interrupt":
		p, e := decode[proto.SendParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		res, e := n.Act(ctx, c, req.Method[len("action."):], p)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, res)

	case "account.list":
		if !c.Allows(ScopeRead) && !c.Allows(ScopeAccount) {
			return fail(req.ID, proto.Errf(proto.CodeForbidden, "certificate %s lacks scope read/account", c.CertID))
		}
		p, e := decode[proto.AccountListParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, n.ListAccounts(p.Harness))

	case "account.switch":
		p, e := decode[proto.AccountSwitchParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		res, e := n.SwitchAccount(ctx, c, p)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, res)

	case "handoff.preview":
		p, e := decode[proto.HandoffPreviewParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		res, e := n.PreviewHandoff(ctx, c, p)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, res)

	case "handoff.execute":
		p, e := decode[proto.HandoffExecuteParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		res, e := n.ExecuteHandoff(ctx, c, p)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, res)

	case "instance.launch":
		p, e := decode[proto.LaunchParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		res, e := n.Launch(ctx, c, p)
		if e != nil {
			return fail(req.ID, e)
		}
		return ok(req.ID, res)

	case "audit.query":
		if e := need(ScopeAdmin); e != nil {
			return fail(req.ID, e)
		}
		p, e := decode[proto.AuditParams](req)
		if e != nil {
			return fail(req.ID, e)
		}
		a, err := n.st.AuditQuery(p.Limit)
		if err != nil {
			return fail(req.ID, proto.Errf(proto.CodeInternal, "%v", err))
		}
		return ok(req.ID, a)

	case "adapter.reload":
		if e := need(ScopeAdmin); e != nil {
			return fail(req.ID, e)
		}
		n.reg.Reload()
		var errs []string
		for _, err := range n.reg.Errors() {
			errs = append(errs, err.Error())
		}
		return ok(req.ID, map[string]any{"packs": len(n.reg.List()), "errors": errs})

	case "notify.test":
		if e := need(ScopeAdmin); e != nil {
			return fail(req.ID, e)
		}
		res := map[string]string{}
		for name, err := range n.ntf.Test(n.info.Name) {
			if err != nil {
				res[name] = err.Error()
			} else {
				res[name] = "ok"
			}
		}
		return ok(req.ID, res)
	}
	return fail(req.ID, proto.Errf(proto.CodeMethodNotFound, "unknown method %q", req.Method))
}

// serveWS runs JSON-RPC over a WebSocket. After instance.subscribe the
// server pushes "instance.event" notifications.
func (n *Node) serveWS(w http.ResponseWriter, r *http.Request, c Caller) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(4 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	out := make(chan any, 256)
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case v := <-out:
				b, _ := json.Marshal(v)
				wctx, wc := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(wctx, websocket.MessageText, b)
				wc()
				if err != nil {
					return
				}
			}
		}
	}()

	subscribed := false
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var req proto.Request
		if err := json.Unmarshal(data, &req); err != nil {
			out <- fail(nil, proto.Errf(proto.CodeParse, "%v", err))
			continue
		}
		if req.Method == "instance.subscribe" {
			if !c.Allows(ScopeRead) {
				out <- fail(req.ID, proto.Errf(proto.CodeForbidden, "missing scope read"))
				continue
			}
			if !subscribed {
				subscribed = true
				ch := n.subscribe()
				go func() {
					defer n.unsubscribe(ch)
					for {
						select {
						case <-ctx.Done():
							return
						case ev := <-ch:
							select {
							case out <- proto.Notification{JSONRPC: proto.Version, Method: "instance.event", Params: ev}:
							case <-ctx.Done():
								return
							}
						}
					}
				}()
			}
			out <- ok(req.ID, n.List())
			continue
		}
		go func(req proto.Request) {
			resp := n.dispatch(ctx, c, req)
			if req.ID != nil {
				select {
				case out <- resp:
				case <-ctx.Done():
				}
			}
		}(req)
	}
}

// serveAttach proxies a client WebSocket to the host's attach stream.
func (n *Node) serveAttach(w http.ResponseWriter, r *http.Request, c Caller) {
	mode := r.URL.Query().Get("mode")
	if mode != "ro" {
		mode = "rw"
	}
	scope := ScopeInput
	if mode == "ro" {
		scope = ScopeRead
	}
	if !c.Allows(scope) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	in, perr := n.Resolve(r.URL.Query().Get("id"))
	if perr != nil {
		http.Error(w, perr.Message, http.StatusNotFound)
		return
	}
	if in.sock == "" || !in.Has(proto.CapAttach) {
		http.Error(w, "instance does not support attach", http.StatusConflict)
		return
	}
	hctx, hcancel := context.WithTimeout(r.Context(), 3*time.Second)
	hc, err := localipc.DialWS(hctx, in.sock, "/attach?mode="+mode)
	hcancel()
	if err != nil {
		http.Error(w, "host unreachable: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer hc.CloseNow()
	cc, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer cc.CloseNow()
	cc.SetReadLimit(1 << 20)
	_ = n.st.Audit(proto.AuditEntry{CertID: c.CertID, Verb: "attach", Target: in.ID, Args: mode, Result: "ok", At: time.Now()})

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	pipe := func(dst, src *websocket.Conn) {
		defer cancel()
		for {
			typ, data, err := src.Read(ctx)
			if err != nil {
				return
			}
			if err := dst.Write(ctx, typ, data); err != nil {
				return
			}
		}
	}
	go pipe(hc, cc)
	pipe(cc, hc)
	cc.Close(websocket.StatusNormalClosure, "")
}

type nodeWebBackend struct {
	n *Node
	c Caller
}

func (b *nodeWebBackend) List(_ context.Context) (*webui.ListPayload, error) {
	if !b.c.Allows(ScopeRead) {
		return nil, proto.Errf(proto.CodeForbidden, "missing scope read")
	}
	return &webui.ListPayload{
		Instances: b.n.List(),
		Nodes:     []webui.NodeSummary{{ID: b.n.info.ID, Name: b.n.info.Name, Online: true}},
	}, nil
}

func (b *nodeWebBackend) Snapshot(ctx context.Context, id string, lines int) (*proto.Snapshot, error) {
	if !b.c.Allows(ScopeRead) {
		return nil, proto.Errf(proto.CodeForbidden, "missing scope read")
	}
	in, perr := b.n.Resolve(id)
	if perr != nil {
		return nil, perr
	}
	snap, perr := b.n.Snapshot(ctx, in, lines, false)
	if perr != nil {
		return nil, perr
	}
	return snap, nil
}

func (b *nodeWebBackend) Act(ctx context.Context, verb string, p proto.SendParams) (*proto.ActionResult, error) {
	res, perr := b.n.Act(ctx, b.c, verb, p)
	if perr != nil {
		return nil, perr
	}
	return res, nil
}

func (b *nodeWebBackend) Accounts(_ context.Context, id string) ([]proto.Profile, error) {
	if !b.c.Allows(ScopeRead) && !b.c.Allows(ScopeAccount) {
		return nil, proto.Errf(proto.CodeForbidden, "missing scope read/account")
	}
	in, perr := b.n.Resolve(id)
	if perr != nil {
		return nil, perr
	}
	return b.n.ListAccounts(in.Adapter), nil
}

func (b *nodeWebBackend) SwitchAccount(ctx context.Context, p proto.AccountSwitchParams) (*proto.ActionResult, error) {
	res, perr := b.n.SwitchAccount(ctx, b.c, p)
	if perr != nil {
		return nil, perr
	}
	return res, nil
}

func (b *nodeWebBackend) Handoff(ctx context.Context, p proto.HandoffExecuteParams) (*proto.HandoffResult, error) {
	res, perr := b.n.ExecuteHandoff(ctx, b.c, p)
	if perr != nil {
		return nil, perr
	}
	return res, nil
}

func (b *nodeWebBackend) Launch(ctx context.Context, _ string, p proto.LaunchParams) (*proto.LaunchResult, error) {
	res, perr := b.n.Launch(ctx, b.c, p)
	if perr != nil {
		return nil, perr
	}
	return res, nil
}
