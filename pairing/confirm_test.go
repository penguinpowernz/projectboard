package pairing

import (
	"bytes"
	"testing"
)

func TestMAC(t *testing.T) {
	k1, k2 := []byte("key-one"), []byte("key-two")
	if bytes.Equal(MAC(k1, "phone"), MAC(k1, "desktop")) {
		t.Fatal("labels should differ")
	}
	if bytes.Equal(MAC(k1, "phone"), MAC(k2, "phone")) {
		t.Fatal("keys should differ")
	}
	m := MAC(k1, "phone")
	if !CheckMAC(k1, "phone", m) {
		t.Fatal("valid mac rejected")
	}
	if CheckMAC(k1, "desktop", m) || CheckMAC(k2, "phone", m) || CheckMAC(k1, "phone", m[:10]) || CheckMAC(k1, "phone", nil) {
		t.Fatal("invalid mac accepted")
	}
}

func TestSealOpen(t *testing.T) {
	key, tok := []byte("session-key"), []byte("device-token")
	s, err := SealToken(key, tok)
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenToken(key, s)
	if err != nil || !bytes.Equal(got, tok) {
		t.Fatalf("round trip: %q %v", got, err)
	}
	if _, err := OpenToken([]byte("other"), s); err == nil {
		t.Fatal("wrong key opened")
	}
	bad := append([]byte(nil), s...)
	bad[len(bad)-1] ^= 1
	if _, err := OpenToken(key, bad); err == nil {
		t.Fatal("tampered ciphertext opened")
	}
	if _, err := OpenToken(key, s[:5]); err == nil {
		t.Fatal("short input opened")
	}
	if _, err := OpenToken(key, nil); err == nil {
		t.Fatal("nil input opened")
	}
	s2, _ := SealToken(key, tok)
	if bytes.Equal(s, s2) {
		t.Fatal("seals should differ")
	}
}
