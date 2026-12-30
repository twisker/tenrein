package pki

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const invitePrefix = "TRNINV1-"

// InviteBundle is a single-line, self-contained onboarding token generated on
// the main controller (`tenrein node invite`) and redeemed on a remote node
// (`tenrein node redeem TRNINV1-...`). It carries EasyTier mesh credentials
// and a pre-signed leaf node certificate — NEVER the root private key.
type InviteBundle struct {
	Version         int          `json:"v"`
	NodeName        string       `json:"n"`
	NodeKeyPEM      string       `json:"k"`
	NodeCertPEM     string       `json:"c"`
	RootCertPEM     string       `json:"r"`
	Bundle          RosterBundle `json:"b"`
	NetworkName     string       `json:"en,omitempty"`
	NetworkSecret   string       `json:"es,omitempty"`
	NetworkPeers    []string     `json:"ep,omitempty"`
	NetworkProvider string       `json:"pr,omitempty"`
	ControlPort     int          `json:"pt,omitempty"`
	CreatedAt       time.Time    `json:"at"`
}

// Encode compresses and serializes the invite into a compact TRNINV1-... string.
func (inv InviteBundle) Encode() (string, error) {
	if inv.Version == 0 {
		inv.Version = 1
	}
	raw, err := json.Marshal(inv)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := gz.Write(raw); err != nil {
		return "", err
	}
	if err := gz.Close(); err != nil {
		return "", err
	}
	return invitePrefix + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

// DecodeInvite parses and cryptographically validates a TRNINV1-... token.
func DecodeInvite(code string) (*InviteBundle, error) {
	code = strings.TrimSpace(code)
	if !strings.HasPrefix(code, invitePrefix) {
		return nil, errors.New("invalid invite code (expected TRNINV1-...)")
	}
	comp, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, invitePrefix))
	if err != nil {
		return nil, err
	}
	gr, err := gzip.NewReader(bytes.NewReader(comp))
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	raw, err := io.ReadAll(io.LimitReader(gr, 2<<20))
	if err != nil {
		return nil, err
	}
	var inv InviteBundle
	if err := json.Unmarshal(raw, &inv); err != nil {
		return nil, err
	}
	if inv.Version != 1 {
		return nil, errors.New("unsupported invite bundle version")
	}
	// Cryptographically validate key, cert, root CA, and signed roster.
	priv, err := ParsePrivKeyPEM([]byte(inv.NodeKeyPEM))
	if err != nil {
		return nil, errors.New("invite contains invalid node key")
	}
	pub := priv.Public().(ed25519.PublicKey)
	nodeCert, err := ParseCertPEM([]byte(inv.NodeCertPEM))
	if err != nil {
		return nil, errors.New("invite contains invalid node cert")
	}
	certPub, ok := nodeCert.PublicKey.(ed25519.PublicKey)
	if !ok || !pub.Equal(certPub) {
		return nil, errors.New("invite node cert does not match node key")
	}
	rootCert, err := ParseCertPEM([]byte(inv.RootCertPEM))
	if err != nil {
		return nil, errors.New("invite contains invalid root cert")
	}
	rootPub, ok := rootCert.PublicKey.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("invite root cert is not Ed25519")
	}
	if err := inv.Bundle.Roster.Verify(rootPub); err != nil {
		return nil, err
	}
	return &inv, nil
}
