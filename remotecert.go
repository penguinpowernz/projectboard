package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

const (
	remoteKeyFile  = "remote-key.pem"
	remoteCertFile = "remote-cert.pem"
)

// remoteCertPaths returns where the remote API's key and certificate live:
// next to board.json, never inside it.
func (b *Board) remoteCertPaths() (certPath, keyPath string) {
	dir := filepath.Dir(b.path)
	return filepath.Join(dir, remoteCertFile), filepath.Join(dir, remoteKeyFile)
}

// ensureRemoteCert generates the self-signed ECDSA P-256 key (0600) and
// certificate (10 years, CN projectboard) for the remote API if they are not
// both already present. It is idempotent: existing files are left alone.
func (b *Board) ensureRemoteCert() (certPath, keyPath string, err error) {
	certPath, keyPath = b.remoteCertPaths()
	_, kerr := os.Stat(keyPath)
	_, cerr := os.Stat(certPath)
	if kerr == nil && cerr == nil {
		return certPath, keyPath, nil
	}
	for _, e := range []error{kerr, cerr} {
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return "", "", e
		}
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return "", "", err
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "projectboard"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}

	// Remove any stray half of a previous pair so the two always match.
	os.Remove(keyPath)
	os.Remove(certPath)
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return "", "", fmt.Errorf("write %s: %w", keyPath, err)
	}
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		os.Remove(keyPath)
		return "", "", fmt.Errorf("write %s: %w", certPath, err)
	}
	return certPath, keyPath, nil
}
