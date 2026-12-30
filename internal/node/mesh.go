package node

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/twisker/tenrein/internal/netx"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/proto"
)

// meshState holds the optional mTLS identity and signed roster for multi-machine
// operation (M2). When a node has not joined a mesh yet, mesh is nil and the
// node runs purely on the local socket (M1).
type meshState struct {
	nodePriv    ed25519.PrivateKey
	nodePub     ed25519.PublicKey
	nodeTLSCert tls.Certificate
	rootCert    *x509.Certificate
	rootPub     ed25519.PublicKey
	netProv     netx.Provider

	mu       sync.RWMutex
	bundle   *pki.RosterBundle
	bound    []string // actual bound host:port addresses
	syncCh   chan struct{}
}

func (n *Node) loadMesh() {
	keyPEM, err1 := os.ReadFile(paths.NodeKeyFile())
	certPEM, err2 := os.ReadFile(paths.NodeCertFile())
	rootPEM, err3 := os.ReadFile(paths.RootCertFile())
	if err1 != nil || err2 != nil || err3 != nil {
		return
	}
	priv, err := pki.ParsePrivKeyPEM(keyPEM)
	if err != nil {
		n.log.Warn("load node key", "err", err)
		return
	}
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		n.log.Warn("load node cert", "err", err)
		return
	}
	rootCert, err := pki.ParseCertPEM(rootPEM)
	if err != nil {
		n.log.Warn("load root cert", "err", err)
		return
	}
	rootPub, ok := rootCert.PublicKey.(ed25519.PublicKey)
	if !ok {
		n.log.Warn("root cert is not Ed25519")
		return
	}
	bundle, err := pki.LoadRosterBundle(paths.RosterFile())
	if err != nil {
		bundle = &pki.RosterBundle{AddrClaims: map[string]pki.AddrClaim{}}
	} else if bundle.Roster.Version > 0 {
		if verr := bundle.Roster.Verify(rootPub); verr != nil {
			n.log.Warn("saved roster failed verification", "err", verr)
			bundle = &pki.RosterBundle{AddrClaims: map[string]pki.AddrClaim{}}
		}
	}
	pub := priv.Public().(ed25519.PublicKey)
	n.mesh = &meshState{
		nodePriv:    priv,
		nodePub:     pub,
		nodeTLSCert: tlsCert,
		rootCert:    rootCert,
		rootPub:     rootPub,
		netProv:     netx.ForConfig(n.cfg.Network),
		bundle:      bundle,
		syncCh:      make(chan struct{}, 1),
	}
	// Node ID becomes the cryptographic public-key fingerprint (PRD §10.1).
	n.info.ID = pki.Fingerprint(pub)
}

// MeshEnabled reports whether mTLS networking is active on this node.
func (n *Node) MeshEnabled() bool { return n.mesh != nil }

// BoundAddrs returns the actual TCP addresses the mTLS server is listening on.
func (n *Node) BoundAddrs() []string {
	if n.mesh == nil {
		return nil
	}
	n.mesh.mu.RLock()
	defer n.mesh.mu.RUnlock()
	return append([]string(nil), n.mesh.bound...)
}

// IsRevoked reports whether certID appears in the node's live Roster.
func (n *Node) IsRevoked(certID string) bool {
	if n.mesh == nil {
		return false
	}
	n.mesh.mu.RLock()
	defer n.mesh.mu.RUnlock()
	if n.mesh.bundle == nil {
		return false
	}
	return n.mesh.bundle.Roster.IsRevoked(certID)
}

// RosterBundle returns a copy of the current roster bundle.
func (n *Node) RosterBundle() (*pki.RosterBundle, error) {
	if n.mesh == nil {
		return nil, errors.New("node has not joined a mesh (run `tenrein node join`)")
	}
	n.mesh.mu.RLock()
	defer n.mesh.mu.RUnlock()
	if n.mesh.bundle == nil {
		return &pki.RosterBundle{}, nil
	}
	b, _ := json.Marshal(n.mesh.bundle)
	var cp pki.RosterBundle
	_ = json.Unmarshal(b, &cp)
	return &cp, nil
}

// MergeRoster validates and applies an incoming RosterBundle, rejecting
// rollbacks (PRD §13.1). If anything changed, it persists the bundle and
// schedules a gossip push to peer nodes.
func (n *Node) MergeRoster(incoming pki.RosterBundle) (bool, error) {
	if n.mesh == nil {
		return false, errors.New("node has not joined a mesh")
	}
	n.mesh.mu.Lock()
	changed, err := n.mesh.bundle.Merge(incoming, n.mesh.rootPub)
	if err == nil && changed {
		if serr := pki.SaveRosterBundle(paths.RosterFile(), n.mesh.bundle); serr != nil {
			n.log.Warn("save roster", "err", serr)
		}
	}
	n.mesh.mu.Unlock()
	if err != nil {
		return false, err
	}
	if changed {
		n.log.Info("roster updated", "version", incoming.Roster.Version, "nodes", len(incoming.Roster.Nodes), "revoked", len(incoming.Roster.RevokedCerts))
		select {
		case n.mesh.syncCh <- struct{}{}:
		default:
		}
	}
	return changed, nil
}

// mTLSHandler derives Caller per request from the verified client certificate.
func (n *Node) mTLSHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
			http.Error(w, "client certificate required", http.StatusUnauthorized)
			return
		}
		claims, err := pki.ExtractClaims(r.TLS.PeerCertificates[0])
		if err != nil {
			http.Error(w, "invalid certificate claims", http.StatusUnauthorized)
			return
		}
		if n.IsRevoked(claims.ID) {
			http.Error(w, "certificate revoked", http.StatusUnauthorized)
			return
		}
		var caller Caller
		switch claims.Role {
		case pki.RoleController:
			if !claims.AllowsNode(n.info.ID, n.info.Name) {
				http.Error(w, "certificate not authorized for this node", http.StatusForbidden)
				return
			}
			caller = Caller{CertID: claims.ID, Scopes: claims.Scopes}
		case pki.RoleNode:
			caller = Caller{CertID: "node:" + claims.ID, Scopes: []string{ScopeRoster}}
		default:
			http.Error(w, "unsupported certificate role", http.StatusForbidden)
			return
		}
		n.Handler(caller).ServeHTTP(w, r)
	})
}

// StartMTLS binds mTLS listeners on addrs (if empty, uses netProv.BindAddrs)
// and serves until ctx is cancelled.
func (n *Node) StartMTLS(ctx context.Context, addrs []string) error {
	if n.mesh == nil {
		return nil
	}
	if len(addrs) == 0 {
		var err error
		addrs, err = n.mesh.netProv.BindAddrs(ctx, n.cfg.Network.Port)
		if err != nil {
			return err
		}
	}
	tlsCfg := pki.ServerTLSConfig(n.mesh.nodeTLSCert, n.mesh.rootCert, n.info.ID, n.info.Name, n.IsRevoked)
	handler := n.mTLSHandler()

	var listeners []net.Listener
	var bound []string
	for _, addr := range addrs {
		host, _, err := net.SplitHostPort(addr)
		if err != nil || !netx.IsSafeBindIP(host) {
			n.log.Warn("refusing unsafe mTLS bind address", "addr", addr)
			continue
		}
		raw, err := net.Listen("tcp", addr)
		if err != nil {
			n.log.Warn("mTLS listen failed", "addr", addr, "err", err)
			continue
		}
		tl := tls.NewListener(raw, tlsCfg)
		listeners = append(listeners, tl)
		bound = append(bound, raw.Addr().String())
		n.log.Info("mTLS listening", "addr", raw.Addr().String())
	}
	if len(listeners) == 0 {
		return fmt.Errorf("could not bind any mTLS address from %v", addrs)
	}
	n.mesh.mu.Lock()
	n.mesh.bound = bound
	n.mesh.mu.Unlock()

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	for _, l := range listeners {
		go func(ln net.Listener) {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				n.log.Warn("mTLS serve", "addr", ln.Addr().String(), "err", err)
			}
		}(l)
	}
	return nil
}

// rosterSyncLoop keeps this node's signed AddrClaim fresh and gossips the
// RosterBundle with peer nodes (FR-SEC-04, FR-NET-05).
func (n *Node) rosterSyncLoop(ctx context.Context) {
	if n.mesh == nil {
		return
	}
	n.refreshSelfAddr(ctx)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.refreshSelfAddr(ctx)
			n.syncWithPeers(ctx)
		case <-n.mesh.syncCh:
			n.syncWithPeers(ctx)
		}
	}
}

func (n *Node) refreshSelfAddr(ctx context.Context) {
	addrs, _ := n.mesh.netProv.AdvertiseAddrs(ctx, n.cfg.Network.Port)
	if len(addrs) == 0 {
		addrs = n.BoundAddrs()
	}
	if len(addrs) == 0 {
		return
	}
	claim, err := pki.SignAddrClaim(n.mesh.nodePriv, addrs)
	if err != nil {
		return
	}
	n.mesh.mu.Lock()
	if n.mesh.bundle.AddrClaims == nil {
		n.mesh.bundle.AddrClaims = map[string]pki.AddrClaim{}
	}
	if _, known := n.mesh.bundle.Roster.FindNode(n.info.ID); known {
		n.mesh.bundle.AddrClaims[n.info.ID] = claim
		_ = pki.SaveRosterBundle(paths.RosterFile(), n.mesh.bundle)
	}
	n.mesh.mu.Unlock()
}

func (n *Node) syncWithPeers(ctx context.Context) {
	bundle, err := n.RosterBundle()
	if err != nil || bundle.Roster.Version == 0 {
		return
	}
	for _, peer := range bundle.Roster.Nodes {
		if peer.ID == n.info.ID {
			continue
		}
		addrs := bundle.EffectiveAddrs(peer.ID)
		for _, addr := range addrs {
			if n.syncOnePeer(ctx, peer.ID, addr, bundle) {
				break
			}
		}
	}
}

func (n *Node) syncOnePeer(ctx context.Context, peerID, addr string, local *pki.RosterBundle) bool {
	tlsCfg := pki.ClientTLSConfig(n.mesh.nodeTLSCert, n.mesh.rootCert, peerID, n.IsRevoked)
	hc := &http.Client{
		Timeout: 4 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
		},
	}
	defer hc.CloseIdleConnections()

	// 1. Push our bundle (peer ignores if older).
	params, _ := json.Marshal(local)
	pushReq, _ := json.Marshal(proto.Request{JSONRPC: proto.Version, ID: json.RawMessage(`1`), Method: "roster.push", Params: params})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/rpc", bytes.NewReader(pushReq))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()

	// 2. Pull peer's bundle in case it has a newer roster or newer addr claims.
	getReq, _ := json.Marshal(proto.Request{JSONRPC: proto.Version, ID: json.RawMessage(`2`), Method: "roster.get"})
	req2, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/rpc", bytes.NewReader(getReq))
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := hc.Do(req2)
	if err != nil {
		return true
	}
	defer resp2.Body.Close()
	var rpcResp proto.Response
	if json.NewDecoder(resp2.Body).Decode(&rpcResp) == nil && rpcResp.Error == nil && len(rpcResp.Result) > 0 {
		var remote pki.RosterBundle
		if json.Unmarshal(rpcResp.Result, &remote) == nil && remote.Roster.Version > 0 {
			_, _ = n.MergeRoster(remote)
		}
	}
	return true
}
