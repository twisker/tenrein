// Package pki implements TenRein's decentralized trust model (PRD §7.2, §13):
// an Ed25519 root key (Root CA), X.509 device/node certificates carrying
// TenRein scopes and node filters, signed rosters with monotonic version
// numbers and certificate revocation, and mTLS configuration.
package pki

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/scrypt"
)

// ErrPassphraseRequired is returned when a root key is encrypted and no
// passphrase (or the wrong passphrase) was provided.
var ErrPassphraseRequired = errors.New("passphrase required or incorrect")

// RootKey holds the unlocked Ed25519 root private key and its self-signed
// Root CA certificate.
type RootKey struct {
	Priv    ed25519.PrivateKey
	Pub     ed25519.PublicKey
	Cert    *x509.Certificate
	CertPEM []byte
}

// RootBundle is the on-disk / exportable representation of a RootKey.
type RootBundle struct {
	Version    int       `json:"version"`
	PubKey     string    `json:"pubkey"` // base64 raw 32-byte Ed25519 pubkey
	CertPEM    string    `json:"cert_pem"`
	Enc        string    `json:"enc"` // "scrypt-aes256gcm" | "none"
	Salt       string    `json:"salt,omitempty"`
	Nonce      string    `json:"nonce,omitempty"`
	Ciphertext string    `json:"ciphertext"` // base64 encrypted (or raw when enc=none) 64-byte Ed25519 seed/priv
	CreatedAt  time.Time `json:"created_at"`
}

// Fingerprint returns the canonical 16-hex-character identifier of an Ed25519
// public key.
func Fingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// FingerprintFromBase64 computes the fingerprint of a base64-encoded pubkey.
func FingerprintFromBase64(b64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return "", errors.New("invalid ed25519 public key")
	}
	return Fingerprint(ed25519.PublicKey(raw)), nil
}

// ID returns the root public-key fingerprint.
func (r *RootKey) ID() string { return Fingerprint(r.Pub) }

// GenerateRoot creates a new Ed25519 root key and a 20-year self-signed CA
// certificate.
func GenerateRoot() (*RootKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := randSerial()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "tenrein-root-" + Fingerprint(pub),
			Organization: []string{"TenRein"},
		},
		NotBefore:             now,
		NotAfter:              now.AddDate(20, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		return nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return &RootKey{Priv: priv, Pub: pub, Cert: cert, CertPEM: certPEM}, nil
}

func randSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func deriveKey(pass string, salt []byte) ([]byte, error) {
	return scrypt.Key([]byte(pass), salt, 32768, 8, 1, 32)
}

// Seal encrypts the root key into a portable RootBundle. When passphrase is
// empty, the key is stored unencrypted (enc="none").
func (r *RootKey) Seal(passphrase string) (*RootBundle, error) {
	seed := r.Priv.Seed()
	b := &RootBundle{
		Version:   1,
		PubKey:    base64.StdEncoding.EncodeToString(r.Pub),
		CertPEM:   string(r.CertPEM),
		CreatedAt: time.Now().UTC(),
	}
	if passphrase == "" {
		b.Enc = "none"
		b.Ciphertext = base64.StdEncoding.EncodeToString(seed)
		return b, nil
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, nonce, seed, []byte(b.PubKey))
	b.Enc = "scrypt-aes256gcm"
	b.Salt = base64.StdEncoding.EncodeToString(salt)
	b.Nonce = base64.StdEncoding.EncodeToString(nonce)
	b.Ciphertext = base64.StdEncoding.EncodeToString(ct)
	return b, nil
}

// Open decrypts a RootBundle using passphrase.
func OpenRootBundle(b *RootBundle, passphrase string) (*RootKey, error) {
	if b == nil || b.Version != 1 {
		return nil, errors.New("unsupported root key bundle")
	}
	var seed []byte
	switch b.Enc {
	case "none":
		var err error
		seed, err = base64.StdEncoding.DecodeString(b.Ciphertext)
		if err != nil {
			return nil, err
		}
	case "scrypt-aes256gcm":
		if passphrase == "" {
			return nil, ErrPassphraseRequired
		}
		salt, err := base64.StdEncoding.DecodeString(b.Salt)
		if err != nil {
			return nil, err
		}
		nonce, err := base64.StdEncoding.DecodeString(b.Nonce)
		if err != nil {
			return nil, err
		}
		ct, err := base64.StdEncoding.DecodeString(b.Ciphertext)
		if err != nil {
			return nil, err
		}
		key, err := deriveKey(passphrase, salt)
		if err != nil {
			return nil, err
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		seed, err = gcm.Open(nil, nonce, ct, []byte(b.PubKey))
		if err != nil {
			return nil, ErrPassphraseRequired
		}
	default:
		return nil, fmt.Errorf("unknown root key encryption %q", b.Enc)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("corrupt root key seed")
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	cert, err := ParseCertPEM([]byte(b.CertPEM))
	if err != nil {
		return nil, fmt.Errorf("root cert: %w", err)
	}
	certPub, ok := cert.PublicKey.(ed25519.PublicKey)
	if !ok || !pub.Equal(certPub) {
		return nil, errors.New("root cert does not match root key")
	}
	return &RootKey{Priv: priv, Pub: pub, Cert: cert, CertPEM: []byte(b.CertPEM)}, nil
}

// SaveRoot writes the sealed RootBundle (0600) and public Root CA cert (0644).
func SaveRoot(keyPath, certPath string, r *RootKey, passphrase string) error {
	b, err := r.Seal(passphrase)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(keyPath, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if certPath != "" {
		return writeFileAtomic(certPath, r.CertPEM, 0o600)
	}
	return nil
}

// ReadRootBundle reads a RootBundle without decrypting it.
func ReadRootBundle(path string) (*RootBundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var b RootBundle
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// LoadRoot reads and unlocks the root key file.
func LoadRoot(path, passphrase string) (*RootKey, error) {
	b, err := ReadRootBundle(path)
	if err != nil {
		return nil, err
	}
	return OpenRootBundle(b, passphrase)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ParseCertPEM parses a single X.509 certificate from PEM bytes.
func ParseCertPEM(data []byte) (*x509.Certificate, error) {
	blk, _ := pem.Decode(data)
	if blk == nil {
		return nil, errors.New("invalid PEM certificate")
	}
	return x509.ParseCertificate(blk.Bytes)
}

// EncodePrivKeyPEM encodes an Ed25519 private key as PKCS#8 PEM.
func EncodePrivKeyPEM(priv ed25519.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

// ParsePrivKeyPEM decodes a PKCS#8 PEM Ed25519 private key.
func ParsePrivKeyPEM(data []byte) (ed25519.PrivateKey, error) {
	blk, _ := pem.Decode(data)
	if blk == nil {
		return nil, errors.New("invalid PEM private key")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	priv, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not Ed25519")
	}
	return priv, nil
}
