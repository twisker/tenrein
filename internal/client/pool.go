package client

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

// NodeTarget describes a known node (local or remote) managed by a Pool.
type NodeTarget struct {
	ID       string
	Name     string
	IsLocal  bool
	Addrs    []string // candidate host:port addresses for remote nodes
	Client   *Client
	Online   bool
	LastSeen time.Time
	Err      error
}

// Pool aggregates the local node and all remote nodes in the signed Roster
// (plus EasyTier peer discovery when an IP changes, FR-NET-05).
type Pool struct {
	cfg     *config.Config
	hasCert bool
	tlsCert tls.Certificate
	root    *x509.Certificate
	rootPub ed25519.PublicKey
	bundle  *pki.RosterBundle
	netProv netx.Provider

	mu      sync.Mutex
	targets []*NodeTarget
}

// NewPool loads local credentials and the saved Roster (if any) and builds
// the list of node targets. It never fails if no mesh is configured — it
// gracefully falls back to local-only mode.
func NewPool() *Pool {
	cfg, _ := config.Load()
	p := &Pool{
		cfg:     cfg,
		netProv: netx.ForConfig(cfg.Network),
	}
	p.loadCreds()
	p.rebuildTargets()
	return p
}

func (p *Pool) loadCreds() {
	rootPEM, err := os.ReadFile(paths.RootCertFile())
	if err != nil {
		return
	}
	rootCert, err := pki.ParseCertPEM(rootPEM)
	if err != nil {
		return
	}
	rootPub, ok := rootCert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return
	}
	// Prefer dedicated controller device cert; fall back to node cert when
	// running CLI commands on a joined node.
	certPairs := [][2]string{
		{paths.DeviceCertFile(), paths.DeviceKeyFile()},
		{paths.NodeCertFile(), paths.NodeKeyFile()},
	}
	for _, pair := range certPairs {
		cPEM, e1 := os.ReadFile(pair[0])
		kPEM, e2 := os.ReadFile(pair[1])
		if e1 != nil || e2 != nil {
			continue
		}
		tc, err := tls.X509KeyPair(cPEM, kPEM)
		if err != nil {
			continue
		}
		p.tlsCert = tc
		p.root = rootCert
		p.rootPub = rootPub
		p.hasCert = true
		break
	}
	if b, err := pki.LoadRosterBundle(paths.RosterFile()); err == nil {
		if b.Roster.Version == 0 || b.Roster.Verify(rootPub) == nil {
			p.bundle = b
		}
	}
}

// HasMesh reports whether mTLS credentials are configured on this controller.
func (p *Pool) HasMesh() bool { return p.hasCert }

// Roster returns the currently loaded RosterBundle, or nil.
func (p *Pool) Roster() *pki.RosterBundle {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bundle
}

func (p *Pool) rebuildTargets() {
	var targets []*NodeTarget
	localID := ""
	local := Local()
	if local.Alive() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		info, err := local.Info(ctx)
		cancel()
		if err == nil {
			localID = info.ID
			local.NodeID = info.ID
			local.NodeName = info.Name
			targets = append(targets, &NodeTarget{
				ID:       info.ID,
				Name:     info.Name,
				IsLocal:  true,
				Client:   local,
				Online:   true,
				LastSeen: time.Now(),
			})
		}
	}
	if p.hasCert && p.bundle != nil {
		for _, rn := range p.bundle.Roster.Nodes {
			if rn.ID == localID {
				continue // already reached via faster local Unix socket
			}
			addrs := p.bundle.EffectiveAddrs(rn.ID)
			var c *Client
			if len(addrs) > 0 {
				c = p.remoteClient(rn.ID, rn.Name, addrs[0])
			}
			targets = append(targets, &NodeTarget{
				ID:     rn.ID,
				Name:   rn.Name,
				Addrs:  addrs,
				Client: c,
			})
		}
	}
	if len(targets) == 0 {
		// Keep local target as placeholder so callers get ErrNodeDown.
		targets = append(targets, &NodeTarget{ID: "local", Name: "local", IsLocal: true, Client: local})
	}
	p.mu.Lock()
	p.targets = targets
	p.mu.Unlock()
}

func (p *Pool) remoteClient(nodeID, nodeName, addr string) *Client {
	tlsCfg := pki.ClientTLSConfig(p.tlsCert, p.root, nodeID, nil)
	return Remote(nodeID, nodeName, addr, tlsCfg)
}

// Targets returns the current list of node targets.
func (p *Pool) Targets() []*NodeTarget {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*NodeTarget(nil), p.targets...)
}

// ConnectTarget dials a target, trying its known addrs and falling back to
// scanning EasyTier peers (verified by node pubkey, FR-NET-05).
func (p *Pool) ConnectTarget(ctx context.Context, t *NodeTarget) (*Client, error) {
	if t.IsLocal {
		if t.Client.Alive() {
			t.Online = true
			t.LastSeen = time.Now()
			t.Err = nil
			return t.Client, nil
		}
		t.Online = false
		t.Err = ErrNodeDown
		return nil, ErrNodeDown
	}
	if !p.hasCert {
		return nil, fmt.Errorf("missing controller mTLS certificate")
	}
	// Candidate addresses: known roster/claim addrs first, then EasyTier peer IPs.
	cands := append([]string(nil), t.Addrs...)
	if p.netProv != nil {
		if ips, err := p.netProv.PeerIPs(ctx); err == nil {
			port := p.cfg.Network.Port
			if port <= 0 {
				port = netx.DefaultPort
			}
			for _, ip := range ips {
				cands = append(cands, net.JoinHostPort(ip, fmt.Sprintf("%d", port)))
			}
		}
	}
	seen := map[string]bool{}
	var lastErr error
	for _, addr := range cands {
		if addr == "" || seen[addr] {
			continue
		}
		seen[addr] = true
		c := p.remoteClient(t.ID, t.Name, addr)
		dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, err := c.Info(dctx)
		cancel()
		if err == nil {
			t.Client = c
			t.Online = true
			t.LastSeen = time.Now()
			t.Err = nil
			return c, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no known address for node %s", t.Name)
	}
	t.Online = false
	t.Err = lastErr
	return nil, lastErr
}

// SyncRoster pulls the latest RosterBundle from any reachable node (or
// EasyTier peer when bootstrapping a brand-new controller, FR-SEC-04).
func (p *Pool) SyncRoster(ctx context.Context) (*pki.RosterBundle, error) {
	if !p.hasCert {
		return p.bundle, nil
	}
	var cands []*Client
	for _, t := range p.Targets() {
		if t.IsLocal && t.Client.Alive() {
			cands = append(cands, t.Client)
		} else if len(t.Addrs) > 0 {
			for _, a := range t.Addrs {
				cands = append(cands, p.remoteClient(t.ID, t.Name, a))
			}
		}
	}
	// If no roster yet (new laptop, S6), probe EasyTier peers / configured remote_nodes.
	if p.bundle == nil || len(p.bundle.Roster.Nodes) == 0 {
		if ips, err := p.netProv.PeerIPs(ctx); err == nil {
			port := p.cfg.Network.Port
			if port <= 0 {
				port = netx.DefaultPort
			}
			for _, ip := range ips {
				// Empty expectedNodeID accepts any node signed by our Root CA.
				cands = append(cands, p.remoteClient("", ip, net.JoinHostPort(ip, fmt.Sprintf("%d", port))))
			}
		}
	}
	for _, c := range cands {
		dctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		var b pki.RosterBundle
		err := c.Call(dctx, "roster.get", nil, &b)
		cancel()
		if err != nil || b.Roster.Version == 0 {
			continue
		}
		if err := b.Roster.Verify(p.rootPub); err != nil {
			continue
		}
		p.mu.Lock()
		if p.bundle == nil || b.Roster.Version > p.bundle.Roster.Version {
			p.bundle = &b
			_ = pki.SaveRosterBundle(paths.RosterFile(), p.bundle)
		} else {
			changed, merr := p.bundle.Merge(b, p.rootPub)
			if merr == nil && changed {
				_ = pki.SaveRosterBundle(paths.RosterFile(), p.bundle)
			}
		}
		p.mu.Unlock()
		p.rebuildTargets()
		return p.bundle, nil
	}
	return p.bundle, nil
}

// PushRoster pushes bundle to every reachable node in parallel and returns a
// map of node name -> error (nil on success).
func (p *Pool) PushRoster(ctx context.Context, bundle *pki.RosterBundle) map[string]error {
	p.mu.Lock()
	p.bundle = bundle
	p.mu.Unlock()
	p.rebuildTargets()

	targets := p.Targets()
	res := map[string]error{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(t *NodeTarget) {
			defer wg.Done()
			c, err := p.ConnectTarget(ctx, t)
			if err != nil {
				mu.Lock()
				res[t.Name] = err
				mu.Unlock()
				return
			}
			err = c.Call(ctx, "roster.push", bundle, nil)
			mu.Lock()
			res[t.Name] = err
			mu.Unlock()
		}(t)
	}
	wg.Wait()
	return res
}

// ListResult combines live instances and per-node reachability.
type ListResult struct {
	Instances []proto.Instance
	Nodes     []*NodeTarget
}

// ListAll queries every node in parallel (FR-TUI-05).
func (p *Pool) ListAll(ctx context.Context) (*ListResult, error) {
	targets := p.Targets()
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		all   []proto.Instance
		anyOK bool
	)
	for _, t := range targets {
		wg.Add(1)
		go func(t *NodeTarget) {
			defer wg.Done()
			c, err := p.ConnectTarget(ctx, t)
			if err != nil {
				return
			}
			lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			list, err := c.List(lctx)
			cancel()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Online = false
				t.Err = err
				return
			}
			anyOK = true
			all = append(all, list...)
		}(t)
	}
	wg.Wait()
	if !anyOK && len(targets) == 1 && targets[0].IsLocal {
		return nil, ErrNodeDown
	}
	sortInstances(all)
	return &ListResult{Instances: all, Nodes: targets}, nil
}

// Resolve locates a single instance across all online nodes by ID, prefix,
// or fuzzy display name ("node/harness@proj", "harness@proj", "proj").
func (p *Pool) Resolve(ctx context.Context, query string) (*Client, proto.Instance, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, proto.Instance{}, proto.Errf(proto.CodeInvalidParams, "missing instance id")
	}
	targets := p.Targets()
	type hit struct {
		c  *Client
		in proto.Instance
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		hits  []hit
		anyOK bool
	)
	for _, t := range targets {
		wg.Add(1)
		go func(t *NodeTarget) {
			defer wg.Done()
			c, err := p.ConnectTarget(ctx, t)
			if err != nil {
				return
			}
			lctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			list, err := c.List(lctx)
			cancel()
			if err != nil {
				return
			}
			mu.Lock()
			anyOK = true
			for _, in := range list {
				hits = append(hits, hit{c: c, in: in})
			}
			mu.Unlock()
		}(t)
	}
	wg.Wait()
	if !anyOK && len(targets) == 1 && targets[0].IsLocal {
		return nil, proto.Instance{}, ErrNodeDown
	}

	lq := strings.ToLower(q)
	var idExact, nameExact, prefix, fuzzy []hit
	for _, h := range hits {
		in := h.in
		name := strings.ToLower(in.DisplayName())
		short := strings.ToLower(in.Harness + "@" + in.Project)
		switch {
		case in.ID == q:
			idExact = append(idExact, h)
		case name == lq || short == lq:
			nameExact = append(nameExact, h)
		case strings.HasPrefix(strings.ToLower(in.ID), lq):
			prefix = append(prefix, h)
		case strings.Contains(name, lq):
			fuzzy = append(fuzzy, h)
		}
	}
	for _, set := range [][]hit{idExact, nameExact, prefix, fuzzy} {
		if len(set) == 0 {
			continue
		}
		if len(set) == 1 {
			return set[0].c, set[0].in, nil
		}
		var live []hit
		for _, h := range set {
			if h.in.State.Status != state.Stopped {
				live = append(live, h)
			}
		}
		if len(live) == 1 {
			return live[0].c, live[0].in, nil
		}
		var names []string
		for _, h := range set {
			names = append(names, h.in.ID+" ("+h.in.DisplayName()+")")
		}
		sort.Strings(names)
		e := proto.Errf(proto.CodeAmbiguous, "%q matches %d instances", q, len(set))
		e.Data = names
		return nil, proto.Instance{}, e
	}
	return nil, proto.Instance{}, proto.Errf(proto.CodeNotFound, "no instance matches %q", q)
}

// NodeClient returns a connected Client for a specific node name or ID.
// When nodeName is empty, prefers the local node.
func (p *Pool) NodeClient(ctx context.Context, nodeName string) (*Client, error) {
	if nodeName == "" {
		return Local(), nil
	}
	for _, t := range p.Targets() {
		if strings.EqualFold(t.Name, nodeName) || t.ID == nodeName {
			return p.ConnectTarget(ctx, t)
		}
	}
	return nil, fmt.Errorf("unknown node %q", nodeName)
}

func sortInstances(xs []proto.Instance) {
	sort.SliceStable(xs, func(i, j int) bool {
		ui, uj := xs[i].State.Status.Urgency(), xs[j].State.Status.Urgency()
		if ui != uj {
			return ui < uj
		}
		if !xs[i].State.Since.Equal(xs[j].State.Since) {
			return xs[i].State.Since.After(xs[j].State.Since)
		}
		return xs[i].ID < xs[j].ID
	})
}
