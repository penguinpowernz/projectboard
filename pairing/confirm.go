package pairing

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

const tokenInfo = "projectboard-pair-v1 token"

// MAC returns HMAC-SHA256(key, label). Labels used are "phone" and "desktop".
func MAC(key []byte, label string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(label))
	return m.Sum(nil)
}

// CheckMAC reports, in constant time, whether mac is the MAC of label under key.
func CheckMAC(key []byte, label string, mac []byte) bool {
	return hmac.Equal(MAC(key, label), mac)
}

func tokenAEAD(key []byte) (cipher.AEAD, error) {
	k, err := hkdf.Key(sha256.New, key, nil, tokenInfo, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// SealToken encrypts token under a key derived from the PAKE session key.
// The output is nonce||ciphertext.
func SealToken(key, token []byte) ([]byte, error) {
	aead, err := tokenAEAD(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, token, nil), nil
}

// OpenToken is the inverse of SealToken.
func OpenToken(key, sealed []byte) ([]byte, error) {
	aead, err := tokenAEAD(key)
	if err != nil {
		return nil, err
	}
	n := aead.NonceSize()
	if len(sealed) < n+aead.Overhead() {
		return nil, errors.New("pairing: sealed token too short")
	}
	return aead.Open(nil, sealed[:n], sealed[n:], nil)
}
