package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnsureRemoteCert(t *testing.T) {
	dir := t.TempDir()
	b := &Board{path: filepath.Join(dir, "board.json")}
	certPath, keyPath, err := b.ensureRemoteCert()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(certPath) != dir || filepath.Base(keyPath) != "remote-key.pem" || filepath.Base(certPath) != "remote-cert.pem" {
		t.Fatalf("unexpected paths %s %s", certPath, keyPath)
	}
	if fi, _ := os.Stat(keyPath); fi.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", fi.Mode().Perm())
	}
	pair, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	if cert.Subject.CommonName != "projectboard" {
		t.Errorf("CN %q", cert.Subject.CommonName)
	}
	if pk, ok := cert.PublicKey.(*ecdsa.PublicKey); !ok || pk.Curve != elliptic.P256() {
		t.Errorf("not P-256 ECDSA")
	}
	if d := cert.NotAfter.Sub(time.Now()); d < 9*365*24*time.Hour {
		t.Errorf("valid for only %v", d)
	}
	if blk, _ := pem.Decode(mustRead(t, keyPath)); blk == nil {
		t.Error("key not PEM")
	}

	// Idempotent: second call leaves the files untouched.
	k1, c1 := mustRead(t, keyPath), mustRead(t, certPath)
	if _, _, err := b.ensureRemoteCert(); err != nil {
		t.Fatal(err)
	}
	if string(k1) != string(mustRead(t, keyPath)) || string(c1) != string(mustRead(t, certPath)) {
		t.Error("files regenerated")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	d, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
