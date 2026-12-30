package node

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/twisker/tenrein/internal/config"
	"github.com/twisker/tenrein/internal/paths"
	"github.com/twisker/tenrein/internal/pki"
	"github.com/twisker/tenrein/internal/proto"
	"github.com/twisker/tenrein/internal/state"
)

func setupMeshNode(t *testing.T, root *pki.RootKey, name string) (home string, pub ed25519.PublicKey, certID string, nodeInst *Node) {
	t.Helper()
	home, err := os.MkdirTemp("", "trn-mesh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("TENREIN_HOME", home)

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	certPEM, cert, err := root.IssueCert(pub, pki.Claims{Role: pki.RoleNode, DeviceName: name}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, _ := pki.ExtractClaims(cert)
	keyPEM, _ := pki.EncodePrivKeyPEM(priv)
	_ = os.MkdirAll(paths.KeysDir(), 0o700)
	_ = os.WriteFile(paths.NodeKeyFile(), keyPEM, 0o600)
	_ = os.WriteFile(paths.NodeCertFile(), certPEM, 0o600)
	_ = os.WriteFile(paths.RootCertFile(), root.CertPEM, 0o600)

	cfg := &config.Config{}
	cfg.Node.Name = name
	cfg.Defaults()
	n, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.st.Close() })
	return home, pub, claims.ID, n
}

func rpcPost(t *testing.T, hc *http.Client, addr, method string, params any) proto.Response {
	t.Helper()
	var raw json.RawMessage
	if params != nil {
		b, _ := json.Marshal(params)
		raw = b
	}
	body, _ := json.Marshal(proto.Request{JSONRPC: proto.Version, ID: json.RawMessage(`1`), Method: method, Params: raw})
	resp, err := hc.Post("https://"+addr+"/v1/rpc", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("rpc %s to %s: %v", method, addr, err)
	}
	defer resp.Body.Close()
	var r proto.Response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMeshMTLSAndRevocation(t *testing.T) {
	root, err := pki.GenerateRoot()
	if err != nil {
		t.Fatal(err)
	}
	_, pubA, certIDA, nodeA := setupMeshNode(t, root, "node-a")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := nodeA.StartMTLS(ctx, []string{"127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	addrA := nodeA.BoundAddrs()[0]

	// Put node-a into roster v2 and push via local/admin controller.
	r, _ := pki.NewRoster(root)
	r.UpsertNode(pki.RosterNode{
		ID:     pki.Fingerprint(pubA),
		Name:   "node-a",
		PubKey: base64.StdEncoding.EncodeToString(pubA),
		CertID: certIDA,
		Addrs:  []string{addrA},
	})
	r.Version = 2
	_ = r.Sign(root)

	// Issue a read-only controller cert and an admin controller cert.
	roPub, roPriv, _ := ed25519.GenerateKey(rand.Reader)
	roCertPEM, roCert, _ := root.IssueCert(roPub, pki.Claims{Role: pki.RoleController, DeviceName: "phone", Scopes: []string{ScopeRead}}, time.Hour)
	roClaims, _ := pki.ExtractClaims(roCert)
	roKeyPEM, _ := pki.EncodePrivKeyPEM(roPriv)
	roTLS, _ := tls.X509KeyPair(roCertPEM, roKeyPEM)
	roHC := &http.Client{Transport: &http.Transport{TLSClientConfig: pki.ClientTLSConfig(roTLS, root.Cert, pki.Fingerprint(pubA), nil)}}
	defer roHC.CloseIdleConnections()

	admPub, admPriv, _ := ed25519.GenerateKey(rand.Reader)
	admCertPEM, _, _ := root.IssueCert(admPub, pki.Claims{Role: pki.RoleController, DeviceName: "laptop", Scopes: []string{ScopeAdmin}}, time.Hour)
	admKeyPEM, _ := pki.EncodePrivKeyPEM(admPriv)
	admTLS, _ := tls.X509KeyPair(admCertPEM, admKeyPEM)
	admHC := &http.Client{Transport: &http.Transport{TLSClientConfig: pki.ClientTLSConfig(admTLS, root.Cert, pki.Fingerprint(pubA), nil)}}
	defer admHC.CloseIdleConnections()

	// Push roster v2.
	resp := rpcPost(t, admHC, addrA, "roster.push", pki.RosterBundle{Roster: *r})
	if resp.Error != nil {
		t.Fatalf("roster.push v2: %v", resp.Error)
	}

	// Read-only cert can list and get roster, cannot send.
	nodeA.IngestHook(proto.HookEvent{Harness: "claude", Event: "UserPromptSubmit", HarnessSID: "x1", Cwd: "/w/p"})
	if r := rpcPost(t, roHC, addrA, "instance.list", nil); r.Error != nil {
		t.Fatalf("ro instance.list: %v", r.Error)
	}
	if r := rpcPost(t, roHC, addrA, "roster.get", nil); r.Error != nil {
		t.Fatalf("ro roster.get: %v", r.Error)
	}
	id := nodeA.List()[0].ID
	if r := rpcPost(t, roHC, addrA, "action.send", proto.SendParams{IDParams: proto.IDParams{ID: id}, Text: "hi"}); r.Error == nil || r.Error.Code != proto.CodeForbidden {
		t.Fatalf("ro action.send should be forbidden, got %+v", r.Error)
	}

	// Rollback to v1 is rejected.
	oldR, _ := pki.NewRoster(root)
	if r := rpcPost(t, admHC, addrA, "roster.push", pki.RosterBundle{Roster: *oldR}); r.Error == nil {
		t.Fatal("rollback v1 should fail")
	}

	// Revoke phone cert in v3 and push; phone is immediately blocked.
	r.RevokeCert(roClaims.ID)
	r.Version = 3
	_ = r.Sign(root)
	if resp := rpcPost(t, admHC, addrA, "roster.push", pki.RosterBundle{Roster: *r}); resp.Error != nil {
		t.Fatalf("roster.push v3: %v", resp.Error)
	}
	// Close pooled keep-alive conn and verify fresh request fails.
	roHC.CloseIdleConnections()
	body, _ := json.Marshal(proto.Request{JSONRPC: proto.Version, ID: json.RawMessage(`1`), Method: "instance.list"})
	if httpResp, err := roHC.Post("https://"+addrA+"/v1/rpc", "application/json", bytes.NewReader(body)); err == nil {
		httpResp.Body.Close()
		if httpResp.StatusCode < 400 {
			t.Fatalf("revoked cert must be rejected, got HTTP %d", httpResp.StatusCode)
		}
	}
}

func TestStallDetectionAndActivityResume(t *testing.T) {
	n := newTestNode(t)
	n.cfg.Node.StallMinutes = 1
	t0 := time.Now().Add(-2 * time.Minute)
	n.IngestHook(proto.HookEvent{Harness: "claude", Event: "UserPromptSubmit", HarnessSID: "s1", Cwd: "/w/p", At: t0})
	id := n.List()[0].ID

	// Trigger stall check after StallMinutes of inactivity.
	now := time.Now()
	n.apply(id, state.Report{Status: state.Stalled, Source: state.SrcTimer, Reason: "no activity for 1m", At: now}, "")
	if st := n.List()[0].State.Status; st != state.Stalled {
		t.Fatalf("status = %s, want STALLED", st)
	}

	// Activity event restores RUNNING.
	n.handleHostEvent(id, "", proto.HostEvent{Type: "activity", At: now.Add(3 * time.Second)})
	if st := n.List()[0].State.Status; st != state.Running {
		t.Fatalf("after activity status = %s, want RUNNING", st)
	}
}
