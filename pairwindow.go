package main

import (
	"crypto/rand"
	"fmt"
	"io"
	"math/big"
	"sync"
	"time"
)

// pairWindowTTL is how long the Pair a phone dialog (and its code) lasts.
const pairWindowTTL = 2 * time.Minute

// pairWindow is the open/closed state of phone pairing: while it is open it
// holds the 6-digit code the phone must type. Closing it, or the time running
// out, discards the code, and the pairing routes answer 403 meanwhile.
type pairWindow struct {
	mu      sync.Mutex
	code    string
	expires time.Time

	now  func() time.Time // time.Now; swapped in tests
	rand io.Reader        // crypto/rand.Reader; swapped in tests
}

// newPairCode is 6 uniformly random digits from r.
func newPairCode(r io.Reader) (string, error) {
	n, err := rand.Int(r, big.NewInt(1_000_000)) // rejection sampling: no modulo bias
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// formatPairCode groups a code for reading aloud: "482913" is "482 913".
func formatPairCode(code string) string {
	if len(code) != 6 {
		return code
	}
	return code[:3] + " " + code[3:]
}

// open starts a window with a fresh code, replacing any open one, and
// returns the code and when it runs out.
func (w *pairWindow) open() (code string, expires time.Time, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r, now := w.rand, time.Now
	if r == nil {
		r = rand.Reader
	}
	if w.now != nil {
		now = w.now
	}
	code, err = newPairCode(r)
	if err != nil {
		w.code = ""
		return "", time.Time{}, err
	}
	w.code, w.expires = code, now().Add(pairWindowTTL)
	return code, w.expires, nil
}

// close discards the code. Closing a closed window is harmless.
func (w *pairWindow) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.code, w.expires = "", time.Time{}
}

// current is the code to pair with, and false when the window is shut or has
// run out; an expired window discards its code here too.
func (w *pairWindow) current() (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	if w.code == "" {
		return "", false
	}
	if !now().Before(w.expires) {
		w.code, w.expires = "", time.Time{}
		return "", false
	}
	return w.code, true
}

// isOpen reports whether pairing requests are being accepted.
func (w *pairWindow) isOpen() bool {
	_, ok := w.current()
	return ok
}

// remaining is how long the open window has left, 0 when shut.
func (w *pairWindow) remaining() time.Duration {
	if !w.isOpen() {
		return 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	return max(0, w.expires.Sub(now()))
}

// countdownText is a remaining time as m:ss, rounded up so it reads 2:00
// when the window opens and 0:01 until the last second is gone.
func countdownText(d time.Duration) string {
	s := int((d + time.Second - 1) / time.Second)
	if s < 0 {
		s = 0
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
