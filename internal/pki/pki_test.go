package pki

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestRootKeySealAndOpen(t *testing.T) {
	root, err := GenerateRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "root.key.json")
	certPath := filepath.Join(dir, "root.crt")

	if err := SaveRoot(keyPath, certPath, root, "s3cret"); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRoot(keyPath, ""); err == nil {
		t.Fatal("expected error without passphrase")
	}
	if _, err := LoadRoot(keyPath, "wrong"); err == nil {
		t.Fatal("expected error with wrong passphrase")
	}
	loaded, err := LoadRoot(keyPath, "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Pub.Equal(root.Pub) || loaded.ID() != root.ID() {
		t.Fatal("loaded root key mismatch")
	}

	// Unencrypted mode.
	plainPath := filepath.Join(dir, "plain.json")
	if err := SaveRoot(plainPath, "", root, ""); err != nil {
		t.Fatal(err)
	}
	loaded2, err := LoadRoot(plainPath, "")
	if err != nil || !loaded2.Pub.Equal(root.Pub) {
		t.Fatalf("plain load: %v", err)
	}
}

func TestCertIssueAndRosterSync(t *testing.T) {
	root, err := GenerateRoot()
	if err != nil {
		t.Fatal(err)
	}
	nodePub, nodePriv, _ := ed25519.GenerateKey(rand.Reader)
	nodePEM, nodeCert, err := root.IssueCert(nodePub, Claims{
		Role:       RoleNode,
		DeviceName: "mac-a",
	}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	_ = nodePEM
	claims, err := ExtractClaims(nodeCert)
	if err != nil || claims.Role != RoleNode || claims.DeviceName != "mac-a" {
		t.Fatalf("claims = %+v, %v", claims, err)
	}

	r, err := NewRoster(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Verify(root.Pub); err != nil {
		t.Fatal(err)
	}
	r.UpsertNode(RosterNode{
		ID:     Fingerprint(nodePub),
		Name:   "mac-a",
		PubKey: base64.StdEncoding.EncodeToString(nodePub),
		CertID: claims.ID,
		Addrs:  []string{"10.144.144.2:7433"},
	})
	r.Version++
	if err := r.Sign(root); err != nil {
		t.Fatal(err)
	}

	// Tampering must break verification.
	bad := *r
	bad.Version = 99
	if err := bad.Verify(root.Pub); err == nil {
		t.Fatal("tampered roster should fail verification")
	}

	// AddrClaim signed by node.
	claim, err := SignAddrClaim(nodePriv, []string{"10.144.144.9:7433"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.VerifyAddrClaim(claim); err != nil {
		t.Fatal(err)
	}

	// Merge and rollback rejection.
	local := RosterBundle{Roster: *r}
	incoming := RosterBundle{
		Roster:     *r,
		AddrClaims: map[string]AddrClaim{Fingerprint(nodePub): claim},
	}
	changed, err := local.Merge(incoming, root.Pub)
	if err != nil || !changed {
		t.Fatalf("merge addr claim: changed=%v err=%v", changed, err)
	}
	if addrs := local.EffectiveAddrs(Fingerprint(nodePub)); len(addrs) != 1 || addrs[0] != "10.144.144.9:7433" {
		t.Fatalf("effective addrs = %v", addrs)
	}

	// Older version rejected.
	oldR, _ := NewRoster(root)
	if _, err := local.Merge(RosterBundle{Roster: *oldR}, root.Pub); err == nil {
		t.Fatal("rollback should be rejected")
	}
}

func TestMTLSHandshakeAndRevocation(t *testing.T) {
	root, _ := GenerateRoot()
	nodePub, nodePriv, _ := ed25519.GenerateKey(rand.Reader)
	nodeCertPEM, _, err := root.IssueCert(nodePub, Claims{Role: RoleNode, DeviceName: "node-1"}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	nodeKeyPEM, _ := EncodePrivKeyPEM(nodePriv)
	nodeTLSCert, err := tls.X509KeyPair(nodeCertPEM, nodeKeyPEM)
	if err != nil {
		t.Fatal(err)
	}

	ctlPub, ctlPriv, _ := ed25519.GenerateKey(rand.Reader)
	ctlCertPEM, ctlCert, err := root.IssueCert(ctlPub, Claims{
		Role:       RoleController,
		DeviceName: "laptop",
		Scopes:     []string{"read", "approve"},
		NodeFilter: []string{"node-1"},
	}, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ctlClaims, _ := ExtractClaims(ctlCert)
	ctlKeyPEM, _ := EncodePrivKeyPEM(ctlPriv)
	ctlTLSCert, _ := tls.X509KeyPair(ctlCertPEM, ctlKeyPEM)

	revoked := map[string]bool{}
	srvCfg := ServerTLSConfig(nodeTLSCert, root.Cert, Fingerprint(nodePub), "node-1", func(id string) bool { return revoked[id] })
	cliCfg := ClientTLSConfig(ctlTLSCert, root.Cert, Fingerprint(nodePub), nil)

	handshake := func(sc, cc *tls.Config) error {
		c1, c2 := net.Pipe()
		defer c1.Close()
		defer c2.Close()
		_ = c1.SetDeadline(time.Now().Add(2 * time.Second))
		_ = c2.SetDeadline(time.Now().Add(2 * time.Second))
		errCh := make(chan error, 1)
		go func() {
			s := tls.Server(c1, sc)
			err := s.Handshake()
			if err == nil {
				_, _ = s.Write([]byte("ok"))
			}
			_ = c1.Close()
			errCh <- err
		}()
		c := tls.Client(c2, cc)
		cerr := c.Handshake()
		if cerr == nil {
			buf := make([]byte, 2)
			_, cerr = c.Read(buf)
		}
		_ = c2.Close()
		serr := <-errCh
		if cerr != nil {
			return cerr
		}
		return serr
	}

	if err := handshake(srvCfg, cliCfg); err != nil {
		t.Fatalf("valid mTLS handshake failed: %v", err)
	}

	// Wrong expected node ID fails on client side.
	wrongIDCfg := ClientTLSConfig(ctlTLSCert, root.Cert, "deadbeef00000000", nil)
	if err := handshake(srvCfg, wrongIDCfg); err == nil {
		t.Fatal("mismatched node ID should fail handshake")
	}

	// NodeFilter mismatch fails on server side.
	otherSrv := ServerTLSConfig(nodeTLSCert, root.Cert, Fingerprint(nodePub), "node-2", nil)
	if err := handshake(otherSrv, cliCfg); err == nil {
		t.Fatal("node filter mismatch should fail handshake")
	}

	// Revoked cert fails immediately.
	revoked[ctlClaims.ID] = true
	if err := handshake(srvCfg, cliCfg); err == nil {
		t.Fatal("revoked controller cert should fail handshake")
	}
}

func TestPairEncodeDecode(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	req := PairRequest{
		Name:   "win-box",
		PubKey: base64.StdEncoding.EncodeToString(pub),
		OS:     "windows",
		Arch:   "amd64",
		Addrs:  []string{"10.144.144.5:7434"},
		Token:  "tok123",
	}
	code, err := req.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodePairRequest(code)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "win-box" || got.NodeID() != Fingerprint(pub) || got.Token != "tok123" {
		t.Fatalf("decoded = %+v", got)
	}
}

func TestInviteEncodeDecode(t *testing.T) {
	root, _ := GenerateRoot()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	certPEM, cert, err := root.IssueCert(pub, Claims{Role: RoleNode, DeviceName: "gpu-1"}, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, _ := ExtractClaims(cert)
	keyPEM, _ := EncodePrivKeyPEM(priv)
	r, _ := NewRoster(root)
	r.UpsertNode(RosterNode{ID: Fingerprint(pub), Name: "gpu-1", PubKey: base64.StdEncoding.EncodeToString(pub), CertID: claims.ID})
	r.Version++
	_ = r.Sign(root)

	inv := InviteBundle{
		NodeName:      "gpu-1",
		NodeKeyPEM:    string(keyPEM),
		NodeCertPEM:   string(certPEM),
		RootCertPEM:   string(root.CertPEM),
		Bundle:        RosterBundle{Roster: *r},
		NetworkName:   "tenrein-net1",
		NetworkSecret: "sec123",
		CreatedAt:     time.Now().UTC(),
	}
	code, err := inv.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeInvite(code)
	if err != nil {
		t.Fatal(err)
	}
	if got.NodeName != "gpu-1" || got.NetworkName != "tenrein-net1" || got.Bundle.Roster.Version != 2 {
		t.Fatalf("decoded invite = %+v", got)
	}
}
