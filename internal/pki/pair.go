package pki

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

const (
	pairPrefix    = "TRN1-"
	pairAckPrefix = "TRNACK1-"
)

// PairRequest is encoded into the one-time pairing code shown by
// `tenrein node join` (FR-SEC-03).
type PairRequest struct {
	Name   string   `json:"n"`
	PubKey string   `json:"k"` // base64 Ed25519 pubkey
	OS     string   `json:"o,omitempty"`
	Arch   string   `json:"a,omitempty"`
	Addrs  []string `json:"r,omitempty"` // pairing HTTP endpoints (e.g. "10.144.144.2:7434")
	Token  string   `json:"t,omitempty"` // one-time secret for online completion
}

// PairResponse is sent back by `tenrein node approve` (either online over
// the pairing endpoint or offline via TRNACK1-...).
type PairResponse struct {
	Token       string       `json:"t,omitempty"`
	NodeCertPEM string       `json:"c"`
	RootCertPEM string       `json:"r"`
	Bundle      RosterBundle `json:"b"`
}

// Encode serializes a PairRequest into a compact pasteable/QR-friendly string.
func (p PairRequest) Encode() (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return pairPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodePairRequest parses a TRN1-... pairing code.
func DecodePairRequest(code string) (*PairRequest, error) {
	code = strings.TrimSpace(code)
	if !strings.HasPrefix(code, pairPrefix) {
		return nil, errors.New("invalid pairing code (expected TRN1-...)")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, pairPrefix))
	if err != nil {
		return nil, err
	}
	var p PairRequest
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	pub, err := base64.StdEncoding.DecodeString(p.PubKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("pairing code contains invalid public key")
	}
	return &p, nil
}

// NodeID returns the node fingerprint from the pairing request.
func (p PairRequest) NodeID() string {
	id, _ := FingerprintFromBase64(p.PubKey)
	return id
}

// Encode serializes a PairResponse for offline completion.
func (p PairResponse) Encode() (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return pairAckPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// DecodePairResponse parses a TRNACK1-... offline completion bundle.
func DecodePairResponse(code string) (*PairResponse, error) {
	code = strings.TrimSpace(code)
	if !strings.HasPrefix(code, pairAckPrefix) {
		return nil, errors.New("invalid pairing response (expected TRNACK1-...)")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(code, pairAckPrefix))
	if err != nil {
		return nil, err
	}
	var p PairResponse
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}
