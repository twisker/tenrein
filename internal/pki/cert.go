package pki

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Roles embedded in TenRein certificates.
const (
	RoleNode       = "node"
	RoleController = "controller"
)

// oidClaims is the custom X.509 extension OID carrying JSON-encoded Claims.
var oidClaims = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 61313, 1, 1}

// Claims are the TenRein-specific authorization fields signed into every
// leaf X.509 certificate (FR-SEC-02).
type Claims struct {
	ID         string   `json:"id"`
	Role       string   `json:"role"` // "node" | "controller"
	DeviceName string   `json:"device_name"`
	Scopes     []string `json:"scopes,omitempty"`
	NodeFilter []string `json:"node_filter,omitempty"`
}

// IssuedRecord is saved on the issuing machine (without any private key)
// so `tenrein cert list` can show previously issued certificates.
type IssuedRecord struct {
	Claims
	PubKey    string    `json:"pubkey"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	IssuedAt  time.Time `json:"issued_at"`
}

// AllScopes lists the valid permission scopes (FR-SEC-06).
var AllScopes = []string{"read", "input", "approve", "interrupt", "account", "handoff", "spawn", "admin"}

// ValidateScopes checks that every scope name is recognized.
func ValidateScopes(scopes []string) error {
	if len(scopes) == 0 {
		return errors.New("at least one scope is required")
	}
	valid := map[string]bool{}
	for _, s := range AllScopes {
		valid[s] = true
	}
	for _, s := range scopes {
		if !valid[s] {
			return fmt.Errorf("unknown scope %q (valid: %s)", s, strings.Join(AllScopes, ", "))
		}
	}
	return nil
}

// IssueCert signs a leaf X.509 certificate for pub using the RootKey.
func (r *RootKey) IssueCert(pub ed25519.PublicKey, claims Claims, ttl time.Duration) (certPEM []byte, cert *x509.Certificate, err error) {
	if claims.Role != RoleNode && claims.Role != RoleController {
		return nil, nil, fmt.Errorf("invalid cert role %q", claims.Role)
	}
	if claims.DeviceName == "" {
		return nil, nil, errors.New("device/node name is required")
	}
	if claims.Role == RoleController {
		if err := ValidateScopes(claims.Scopes); err != nil {
			return nil, nil, err
		}
	}
	if claims.ID == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		claims.ID = hex.EncodeToString(b)
	}
	if ttl <= 0 {
		if claims.Role == RoleNode {
			ttl = 5 * 365 * 24 * time.Hour
		} else {
			ttl = 90 * 24 * time.Hour
		}
	}
	extBytes, err := json.Marshal(claims)
	if err != nil {
		return nil, nil, err
	}
	serial, err := randSerial()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now().UTC().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   claims.DeviceName,
			Organization: []string{"TenRein"},
			SerialNumber: claims.ID,
		},
		NotBefore: now,
		NotAfter:  now.Add(ttl),
		KeyUsage:  x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageClientAuth,
			x509.ExtKeyUsageServerAuth,
		},
		BasicConstraintsValid: true,
		ExtraExtensions: []pkix.Extension{
			{Id: oidClaims, Critical: false, Value: extBytes},
		},
	}
	if claims.Role == RoleNode {
		tmpl.DNSNames = []string{Fingerprint(pub), claims.DeviceName, "localhost"}
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, r.Cert, pub, r.Priv)
	if err != nil {
		return nil, nil, err
	}
	cert, err = x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return certPEM, cert, nil
}

// ExtractClaims reads the TenRein Claims extension from a certificate.
func ExtractClaims(cert *x509.Certificate) (*Claims, error) {
	if cert == nil {
		return nil, errors.New("nil certificate")
	}
	for _, ext := range cert.Extensions {
		if ext.Id.Equal(oidClaims) {
			var c Claims
			if err := json.Unmarshal(ext.Value, &c); err != nil {
				return nil, fmt.Errorf("decode cert claims: %w", err)
			}
			return &c, nil
		}
	}
	return nil, errors.New("certificate missing TenRein claims extension")
}

// AllowsNode reports whether a controller certificate is allowed to talk to
// the node with the given id or name. An empty NodeFilter allows all nodes.
func (c *Claims) AllowsNode(nodeID, nodeName string) bool {
	if len(c.NodeFilter) == 0 {
		return true
	}
	for _, f := range c.NodeFilter {
		if strings.EqualFold(f, nodeID) || strings.EqualFold(f, nodeName) {
			return true
		}
	}
	return false
}

// SaveIssuedRecord stores metadata for an issued certificate in dir.
func SaveIssuedRecord(dir string, rec IssuedRecord) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, rec.ID+".json"), append(data, '\n'), 0o600)
}

// ListIssuedRecords reads all issued certificate records from dir, newest first.
func ListIssuedRecords(dir string) ([]IssuedRecord, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []IssuedRecord
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var rec IssuedRecord
		if json.Unmarshal(b, &rec) == nil {
			out = append(out, rec)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].IssuedAt.After(out[j].IssuedAt) })
	return out, nil
}
