package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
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
	attempt *pairAttempt // the one pairing run in progress, nil when none
	fails   int          // wrong confirm MACs since open
	outcome *pairOutcome // how pairing ended, until takeOutcome collects it

	now  func() time.Time // time.Now; swapped in tests
	rand io.Reader        // crypto/rand.Reader; swapped in tests
}

// pairAttemptTTL is how long a started pairing run waits for its confirm.
const pairAttemptTTL = 30 * time.Second

// errPairBusy is returned by begin while another phone is mid-pairing.
var errPairBusy = errors.New("another phone is pairing")

// pairAttempt is a pairing run between its first and confirm messages.
type pairAttempt struct {
	id      string
	name    string
	addr    string
	key     []byte // PAKE session key
	expires time.Time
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
	w.code, w.expires, w.attempt = code, now().Add(pairWindowTTL), nil
	w.fails, w.outcome = 0, nil
	return code, w.expires, nil
}

// close discards the code. Closing a closed window is harmless.
func (w *pairWindow) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.discardLocked()
}

// discardLocked forgets the code and any attempt in progress, wiping the
// attempt's PAKE session key. The caller holds w.mu.
func (w *pairWindow) discardLocked() {
	if w.attempt != nil {
		clear(w.attempt.key)
	}
	w.code, w.expires, w.attempt = "", time.Time{}, nil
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
		w.discardLocked()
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

func (w *pairWindow) nowLocked() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

// begin records a new attempt for a phone at addr with PAKE session key key
// and returns its id. It fails with errPairBusy while another attempt is
// still live (an attempt that has outlived pairAttemptTTL no longer counts),
// and with errPairClosed when the window is shut.
func (w *pairWindow) begin(name, addr string, key []byte) (string, error) {
	if !w.isOpen() {
		return "", errPairClosed
	}
	var raw [16]byte
	r := w.rand
	if r == nil {
		r = rand.Reader
	}
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return "", err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.nowLocked()
	if w.code == "" {
		return "", errPairClosed
	}
	if w.attempt != nil && now.Before(w.attempt.expires) {
		return "", errPairBusy
	}
	a := &pairAttempt{id: hex.EncodeToString(raw[:]), name: name, addr: addr, key: key, expires: now.Add(pairAttemptTTL)}
	w.attempt = a
	return a.id, nil
}

var errPairClosed = errors.New("pairing is not open")

// pairing is the live attempt, nil when there is none or it has expired.
func (w *pairWindow) pairing() *pairAttempt {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.attempt == nil || !w.nowLocked().Before(w.attempt.expires) {
		w.attempt = nil
		return nil
	}
	a := *w.attempt
	a.key = append([]byte(nil), a.key...) // a copy: discarding the window wipes the original
	return &a
}

// pairMaxFailures is how many wrong confirm MACs stop pairing.
const pairMaxFailures = 3

// pairOutcome is how a pairing window ended, for the dialog to show.
type pairOutcome struct {
	Paired, Stopped bool
	Name            string
}

// fail records a wrong MAC for the live attempt id: the attempt is discarded
// (a new POST /pair is needed) and at pairMaxFailures the window closes and
// the outcome becomes Stopped. Reports whether the window stopped. It does
// nothing if id isn't the live attempt.
func (w *pairWindow) fail(id string) (stopped bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.liveLocked(id) {
		return false
	}
	w.fails++
	if w.fails < pairMaxFailures {
		clear(w.attempt.key)
		w.attempt = nil
		return false
	}
	w.discardLocked()
	w.outcome = &pairOutcome{Stopped: true}
	return true
}

// succeed is a successful confirm for live attempt id: the attempt and the
// code are discarded (single use) and the outcome becomes Paired. It returns
// false and does nothing if id isn't the live attempt.
func (w *pairWindow) succeed(id string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.liveLocked(id) {
		return false
	}
	w.outcome = &pairOutcome{Paired: true, Name: w.attempt.name}
	w.discardLocked()
	return true
}

func (w *pairWindow) liveLocked(id string) bool {
	return w.attempt != nil && w.attempt.id == id && w.nowLocked().Before(w.attempt.expires)
}

// takeOutcome returns and clears the recorded outcome.
func (w *pairWindow) takeOutcome() (pairOutcome, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.outcome == nil {
		return pairOutcome{}, false
	}
	o := *w.outcome
	w.outcome = nil
	return o, true
}
