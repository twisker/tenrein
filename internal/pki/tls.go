package pki

import (
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"time"
)

// RevocationChecker reports whether a certificate ID has been revoked.
type RevocationChecker func(certID string) bool

// ServerTLSConfig builds a strict mTLS tls.Config for a node server (FR-SEC-05).
// Every client must present a certificate signed by rootCert that is not
// revoked and (when role=="controller") is permitted to access nodeID/nodeName.
func ServerTLSConfig(nodeCert tls.Certificate, rootCert *x509.Certificate, nodeID, nodeName string, isRevoked RevocationChecker) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{nodeCert},
		ClientAuth:   tls.RequireAnyClientCert,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			_, _, err := verifyLeaf(rawCerts, roots, "", nodeID, nodeName, isRevoked)
			return err
		},
	}
}

// ClientTLSConfig builds an mTLS tls.Config for connecting to a node.
// It verifies the server's certificate against rootCert, requires RoleNode,
// checks revocation, and (when expectedNodeID != "") verifies the node's
// public-key fingerprint (FR-NET-05) without relying on IP/DNS SANs.
func ClientTLSConfig(clientCert tls.Certificate, rootCert *x509.Certificate, expectedNodeID string, isRevoked RevocationChecker) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{clientCert},
		InsecureSkipVerify: true, // verified strictly in VerifyPeerCertificate below
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			cert, claims, err := verifyLeaf(rawCerts, roots, RoleNode, "", "", isRevoked)
			if err != nil {
				return err
			}
			if expectedNodeID != "" {
				pub, ok := cert.PublicKey.(ed25519.PublicKey)
				if !ok || Fingerprint(pub) != expectedNodeID {
					return fmt.Errorf("peer node id mismatch: got %s, want %s", Fingerprint(pub), expectedNodeID)
				}
			}
			_ = claims
			return nil
		},
	}
}

func verifyLeaf(rawCerts [][]byte, roots *x509.CertPool, requireRole, nodeID, nodeName string, isRevoked RevocationChecker) (*x509.Certificate, *Claims, error) {
	if len(rawCerts) == 0 {
		return nil, nil, errors.New("peer presented no certificate")
	}
	leaf, err := x509.ParseCertificate(rawCerts[0])
	if err != nil {
		return nil, nil, fmt.Errorf("parse peer cert: %w", err)
	}
	opts := x509.VerifyOptions{
		Roots:       roots,
		CurrentTime: time.Now(),
		KeyUsages:   []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}
	if _, err := leaf.Verify(opts); err != nil {
		return nil, nil, fmt.Errorf("cert chain verification failed: %w", err)
	}
	claims, err := ExtractClaims(leaf)
	if err != nil {
		return nil, nil, err
	}
	if requireRole != "" && claims.Role != requireRole {
		return nil, nil, fmt.Errorf("unexpected cert role %q (want %q)", claims.Role, requireRole)
	}
	if isRevoked != nil && isRevoked(claims.ID) {
		return nil, nil, fmt.Errorf("certificate %s has been revoked", claims.ID)
	}
	if claims.Role == RoleController && nodeID != "" && !claims.AllowsNode(nodeID, nodeName) {
		return nil, nil, fmt.Errorf("certificate %s is not authorized for node %s (%s)", claims.ID, nodeName, nodeID)
	}
	return leaf, claims, nil
}
