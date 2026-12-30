package pki

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// RosterNode is an approved node in the root-signed Roster.
type RosterNode struct {
	ID       string   `json:"id"` // Ed25519 pubkey fingerprint
	Name     string   `json:"name"`
	PubKey   string   `json:"pubkey"` // base64 raw 32-byte Ed25519 pubkey
	CertID   string   `json:"cert_id"`
	OS       string   `json:"os,omitempty"`
	Arch     string   `json:"arch,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	Addrs    []string `json:"addrs,omitempty"` // initial or known addresses ("ip:port")
}

// Roster is the root-signed membership and revocation list (FR-SEC-04, §10.1).
// Version is strictly monotonically increasing to prevent rollback attacks.
type Roster struct {
	Version      uint64       `json:"version"`
	RootPubKey   string       `json:"root_pubkey"`
	RootCertPEM  string       `json:"root_cert_pem"`
	Nodes        []RosterNode `json:"nodes"`
	RevokedCerts []string     `json:"revoked_certs,omitempty"`
	UpdatedAt    time.Time    `json:"updated_at"`
	Sig          string       `json:"sig"`
}

// AddrClaim is a node-signed announcement of its current reachable addresses
// (FR-NET-05). Nodes sign their own AddrClaim with their node key so dynamic
// EasyTier IP changes propagate across the mesh without needing the root key.
type AddrClaim struct {
	NodeID    string    `json:"node_id"`
	Addrs     []string  `json:"addrs"`
	UpdatedAt time.Time `json:"updated_at"`
	Sig       string    `json:"sig"`
}

// RosterBundle pairs the root-signed Roster with node-signed AddrClaims.
type RosterBundle struct {
	Roster     Roster               `json:"roster"`
	AddrClaims map[string]AddrClaim `json:"addr_claims,omitempty"`
}

// NewRoster initializes a version-1 empty Roster for root.
func NewRoster(root *RootKey) (*Roster, error) {
	r := &Roster{
		Version:     1,
		RootPubKey:  base64.StdEncoding.EncodeToString(root.Pub),
		RootCertPEM: string(root.CertPEM),
		Nodes:       []RosterNode{},
		UpdatedAt:   time.Now().UTC(),
	}
	if err := r.Sign(root); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Roster) canonicalBytes() ([]byte, error) {
	cp := *r
	cp.Sig = ""
	if cp.Nodes == nil {
		cp.Nodes = []RosterNode{}
	}
	return json.Marshal(cp)
}

// Sign computes and sets r.Sig using root.Priv.
func (r *Roster) Sign(root *RootKey) error {
	r.RootPubKey = base64.StdEncoding.EncodeToString(root.Pub)
	r.RootCertPEM = string(root.CertPEM)
	r.UpdatedAt = time.Now().UTC()
	sort.Slice(r.Nodes, func(i, j int) bool { return r.Nodes[i].ID < r.Nodes[j].ID })
	sort.Strings(r.RevokedCerts)
	msg, err := r.canonicalBytes()
	if err != nil {
		return err
	}
	r.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(root.Priv, msg))
	return nil
}

// Verify checks the Roster's signature against expectedRootPub. If
// expectedRootPub is nil, the roster is self-verified against r.RootPubKey
// (useful only when bootstrapping from a trusted root cert).
func (r *Roster) Verify(expectedRootPub ed25519.PublicKey) error {
	if r.Version == 0 {
		return errors.New("roster version must be >= 1")
	}
	rawPub, err := base64.StdEncoding.DecodeString(r.RootPubKey)
	if err != nil || len(rawPub) != ed25519.PublicKeySize {
		return errors.New("invalid roster root_pubkey")
	}
	pub := ed25519.PublicKey(rawPub)
	if expectedRootPub != nil && !pub.Equal(expectedRootPub) {
		return errors.New("roster signed by a different root key")
	}
	sig, err := base64.StdEncoding.DecodeString(r.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid roster signature encoding")
	}
	msg, err := r.canonicalBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return errors.New("roster signature verification failed")
	}
	return nil
}

// IsRevoked reports whether certID is in the revocation list.
func (r *Roster) IsRevoked(certID string) bool {
	for _, id := range r.RevokedCerts {
		if id == certID {
			return true
		}
	}
	return false
}

// FindNode looks up a node by ID or name.
func (r *Roster) FindNode(idOrName string) (*RosterNode, bool) {
	for i := range r.Nodes {
		if r.Nodes[i].ID == idOrName || strings.EqualFold(r.Nodes[i].Name, idOrName) {
			return &r.Nodes[i], true
		}
	}
	return nil, false
}

// UpsertNode adds or replaces a node in the roster (caller must bump Version & Sign).
func (r *Roster) UpsertNode(n RosterNode) {
	for i := range r.Nodes {
		if r.Nodes[i].ID == n.ID {
			r.Nodes[i] = n
			return
		}
	}
	r.Nodes = append(r.Nodes, n)
}

// RemoveNode deletes a node by ID or name and revokes its cert. Returns the removed node.
func (r *Roster) RemoveNode(idOrName string) (*RosterNode, bool) {
	for i := range r.Nodes {
		if r.Nodes[i].ID == idOrName || strings.EqualFold(r.Nodes[i].Name, idOrName) {
			removed := r.Nodes[i]
			r.Nodes = append(r.Nodes[:i], r.Nodes[i+1:]...)
			if removed.CertID != "" {
				r.RevokeCert(removed.CertID)
			}
			return &removed, true
		}
	}
	return nil, false
}

// RevokeCert adds certID to RevokedCerts if not already present.
func (r *Roster) RevokeCert(certID string) bool {
	if certID == "" || r.IsRevoked(certID) {
		return false
	}
	r.RevokedCerts = append(r.RevokedCerts, certID)
	sort.Strings(r.RevokedCerts)
	return true
}

// SignAddrClaim creates a node-signed AddrClaim.
func SignAddrClaim(nodePriv ed25519.PrivateKey, addrs []string) (AddrClaim, error) {
	pub := nodePriv.Public().(ed25519.PublicKey)
	c := AddrClaim{
		NodeID:    Fingerprint(pub),
		Addrs:     addrs,
		UpdatedAt: time.Now().UTC(),
	}
	msg, err := c.canonicalBytes()
	if err != nil {
		return c, err
	}
	c.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(nodePriv, msg))
	return c, nil
}

func (c AddrClaim) canonicalBytes() ([]byte, error) {
	cp := c
	cp.Sig = ""
	return json.Marshal(cp)
}

// VerifyAddrClaim verifies c against the node's public key in the Roster.
func (r *Roster) VerifyAddrClaim(c AddrClaim) error {
	n, ok := r.FindNode(c.NodeID)
	if !ok {
		return fmt.Errorf("unknown node %q", c.NodeID)
	}
	rawPub, err := base64.StdEncoding.DecodeString(n.PubKey)
	if err != nil || len(rawPub) != ed25519.PublicKeySize {
		return errors.New("corrupt node pubkey in roster")
	}
	sig, err := base64.StdEncoding.DecodeString(c.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid addr claim signature")
	}
	msg, err := c.canonicalBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(rawPub), msg, sig) {
		return errors.New("addr claim signature mismatch")
	}
	return nil
}

// EffectiveAddrs returns the freshest addresses for nodeID: preferring a
// verified AddrClaim over the static RosterNode.Addrs.
func (b *RosterBundle) EffectiveAddrs(nodeID string) []string {
	if c, ok := b.AddrClaims[nodeID]; ok && len(c.Addrs) > 0 {
		return c.Addrs
	}
	if n, ok := b.Roster.FindNode(nodeID); ok {
		return n.Addrs
	}
	return nil
}

// Merge validates incoming against rootPub and merges higher-version rosters
// and newer valid AddrClaims into b. Returns true if anything changed.
func (b *RosterBundle) Merge(incoming RosterBundle, rootPub ed25519.PublicKey) (bool, error) {
	if err := incoming.Roster.Verify(rootPub); err != nil {
		return false, err
	}
	changed := false
	if incoming.Roster.Version < b.Roster.Version {
		return false, fmt.Errorf("roster rollback rejected: incoming v%d < local v%d", incoming.Roster.Version, b.Roster.Version)
	}
	if incoming.Roster.Version > b.Roster.Version {
		b.Roster = incoming.Roster
		changed = true
	}
	if b.AddrClaims == nil {
		b.AddrClaims = map[string]AddrClaim{}
	}
	for id, claim := range incoming.AddrClaims {
		if claim.NodeID != id {
			continue
		}
		if err := b.Roster.VerifyAddrClaim(claim); err != nil {
			continue
		}
		if cur, ok := b.AddrClaims[id]; !ok || claim.UpdatedAt.After(cur.UpdatedAt) {
			b.AddrClaims[id] = claim
			changed = true
		}
	}
	// Prune addr claims for nodes no longer in the roster.
	for id := range b.AddrClaims {
		if _, ok := b.Roster.FindNode(id); !ok {
			delete(b.AddrClaims, id)
			changed = true
		}
	}
	return changed, nil
}

// SaveRosterBundle atomically persists b to path.
func SaveRosterBundle(path string, b *RosterBundle) error {
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'), 0o600)
}

// LoadRosterBundle reads a RosterBundle from path.
func LoadRosterBundle(path string) (*RosterBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b RosterBundle
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	if b.AddrClaims == nil {
		b.AddrClaims = map[string]AddrClaim{}
	}
	return &b, nil
}
