package main

import (
	"bytes"
	"crypto/rand"
	"testing"
	"time"
)

func TestPairCodeIsSixDigitsAndUniform(t *testing.T) {
	counts := map[byte]int{}
	for i := 0; i < 3000; i++ {
		c, err := newPairCode(rand.Reader)
		if err != nil || len(c) != 6 {
			t.Fatalf("code %q err %v", c, err)
		}
		for _, d := range []byte(c) {
			if d < '0' || d > '9' {
				t.Fatalf("non-digit in %q", c)
			}
			counts[d]++
		}
	}
	for d := byte('0'); d <= '9'; d++ {
		if counts[d] < 1500 || counts[d] > 2100 { // 1800 expected
			t.Errorf("digit %c seen %d times", d, counts[d])
		}
	}
}

func TestPairCodeKeepsLeadingZeros(t *testing.T) {
	c, err := newPairCode(bytes.NewReader(make([]byte, 64))) // all-zero entropy
	if err != nil || c != "000000" {
		t.Errorf("got %q, %v", c, err)
	}
}

func TestFormatPairCode(t *testing.T) {
	if got := formatPairCode("482913"); got != "482 913" {
		t.Errorf("got %q", got)
	}
}

func TestPairWindowLifecycle(t *testing.T) {
	now := time.Now()
	w := &pairWindow{now: func() time.Time { return now }}
	if w.isOpen() {
		t.Fatal("open before opening")
	}
	code, _, err := w.open()
	if err != nil || len(code) != 6 {
		t.Fatalf("open: %q %v", code, err)
	}
	if got, ok := w.current(); !ok || got != code {
		t.Fatal("not open after open")
	}
	now = now.Add(pairWindowTTL - time.Second)
	if !w.isOpen() || w.remaining() != time.Second {
		t.Errorf("should have 1s left, has %v", w.remaining())
	}
	now = now.Add(time.Second)
	if w.isOpen() {
		t.Error("open after the countdown ran out")
	}
	if _, ok := w.current(); ok {
		t.Error("code survived the timeout")
	}

	w.open()
	w.close()
	if _, ok := w.current(); ok {
		t.Error("code survived close")
	}
	w.close() // harmless twice
}

func TestPairWindowReopenGivesNewCode(t *testing.T) {
	w := &pairWindow{}
	a, _, _ := w.open()
	w.close()
	b, _, _ := w.open()
	if a == b {
		t.Logf("same code twice (1 in a million): %s", a) // not a failure
	}
	if c, ok := w.current(); !ok || c != b {
		t.Error("reopened window should hold the new code")
	}
}

func TestCountdownText(t *testing.T) {
	for d, want := range map[time.Duration]string{
		2 * time.Minute:     "2:00",
		119*time.Second + 1: "2:00",
		61 * time.Second:    "1:01",
		time.Millisecond:    "0:01",
		0:                   "0:00",
		-5 * time.Second:    "0:00",
	} {
		if got := countdownText(d); got != want {
			t.Errorf("%v: got %q want %q", d, got, want)
		}
	}
}
