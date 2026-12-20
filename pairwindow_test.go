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

func TestPairWindowFailAndSucceed(t *testing.T) {
	now := time.Now()
	newW := func() (*pairWindow, string) {
		w := &pairWindow{now: func() time.Time { return now }}
		w.open()
		id, err := w.begin("Pixel", "1.2.3.4", []byte("k"))
		if err != nil {
			t.Fatal(err)
		}
		return w, id
	}
	failN := func(w *pairWindow, n int) (last bool) {
		for i := 0; i < n; i++ {
			id, err := w.begin("Pixel", "1.2.3.4", []byte("k"))
			if err != nil {
				t.Fatal(err)
			}
			last = w.fail(id)
		}
		return last
	}

	t.Run("three fails stop", func(t *testing.T) {
		w, id := newW()
		w.fail(id)
		if !failN(w, pairMaxFailures-1) {
			t.Error("last fail should report stopped")
		}
		if w.isOpen() {
			t.Error("window open after max failures")
		}
		o, ok := w.takeOutcome()
		if !ok || !o.Stopped || o.Paired {
			t.Errorf("outcome %+v %v", o, ok)
		}
		if _, ok := w.takeOutcome(); ok {
			t.Error("outcome not cleared")
		}
	})
	t.Run("two fails stay open", func(t *testing.T) {
		w, id := newW()
		if w.fail(id) || failN(w, 1) {
			t.Error("stopped early")
		}
		if !w.isOpen() {
			t.Error("closed after two fails")
		}
		if _, ok := w.takeOutcome(); ok {
			t.Error("unexpected outcome")
		}
		if w.pairing() != nil {
			t.Error("attempt should be discarded after a fail")
		}
	})
	t.Run("wrong id is a no-op", func(t *testing.T) {
		w, id := newW()
		for i := 0; i < 5; i++ {
			if w.fail("nope") {
				t.Fatal("stopped")
			}
		}
		if w.succeed("nope") {
			t.Error("succeed with wrong id")
		}
		if !w.isOpen() || w.pairing() == nil {
			t.Error("state changed")
		}
		if _, ok := w.takeOutcome(); ok {
			t.Error("unexpected outcome")
		}
		if !w.succeed(id) {
			t.Error("live id should succeed")
		}
	})
	t.Run("succeed closes", func(t *testing.T) {
		w, id := newW()
		if !w.succeed(id) {
			t.Fatal("succeed false")
		}
		if w.isOpen() {
			t.Error("window still open")
		}
		if w.succeed(id) {
			t.Error("second succeed true")
		}
		o, ok := w.takeOutcome()
		if !ok || !o.Paired || o.Name != "Pixel" {
			t.Errorf("outcome %+v %v", o, ok)
		}
		w.close()
	})
	t.Run("close keeps outcome", func(t *testing.T) {
		w, id := newW()
		w.succeed(id)
		w.close()
		if o, ok := w.takeOutcome(); !ok || !o.Paired {
			t.Error("close wiped outcome")
		}
	})
	t.Run("open resets", func(t *testing.T) {
		w, id := newW()
		w.fail(id)
		failN(w, 1)
		w.open()
		if failN(w, pairMaxFailures-1) {
			t.Error("fail count survived open")
		}
		if !w.isOpen() {
			t.Error("closed too early")
		}
		w2, id2 := newW()
		w2.succeed(id2)
		w2.open()
		if _, ok := w2.takeOutcome(); ok {
			t.Error("outcome survived open")
		}
	})
}

func TestPairWindowDiscardWipesKey(t *testing.T) {
	now := time.Now()
	w := &pairWindow{now: func() time.Time { return now }}
	w.open()
	id, _ := w.begin("Pixel", "1.2.3.4", []byte("secret"))
	a := w.pairing()
	if !w.succeed(id) {
		t.Fatal("succeed failed")
	}
	if string(a.key) != "secret" {
		t.Errorf("handler's copy of the key was wiped: %q", a.key)
	}
	if w.code != "" || w.attempt != nil {
		t.Error("code or attempt kept after success")
	}
}
