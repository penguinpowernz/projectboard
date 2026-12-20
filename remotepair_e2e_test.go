package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/cpace"

	"github.com/penguinpowernz/projectboard/pairing"
	"github.com/penguinpowernz/projectboard/remoteapi"
	"github.com/penguinpowernz/projectboard/remoteclient"
)

// e2eRig serves the real pairing handlers over httptest.NewTLSServer, with a
// fake clock on the pairing window.
type e2eRig struct {
	t     *testing.T
	b     *Board
	r     *remoteServer
	srv   *httptest.Server
	fp    string
	clock atomic.Int64 // unix nanoseconds
}

func newE2ERig(t *testing.T) *e2eRig {
	t.Helper()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := &remoteServer{u: &ui{board: b}}
	srv := httptest.NewTLSServer(r.handler())
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(srv.Certificate().Raw)
	g := &e2eRig{t: t, b: b, r: r, srv: srv, fp: hex.EncodeToString(sum[:])}
	g.clock.Store(time.Now().UnixNano())
	r.fingerprint = g.fp
	r.pair.now = func() time.Time { return time.Unix(0, g.clock.Load()) }
	return g
}

func (g *e2eRig) advance(d time.Duration) { g.clock.Add(int64(d)) }

func (g *e2eRig) open() string {
	g.t.Helper()
	code, _, err := g.r.pair.open()
	if err != nil {
		g.t.Fatal(err)
	}
	return code
}

func (g *e2eRig) pairWith(code string) (*remoteclient.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return remoteclient.Pair(ctx, g.srv.URL, "Pixel 8", code)
}

func (g *e2eRig) post(path string, in any, out any) int {
	g.t.Helper()
	body, _ := json.Marshal(in)
	hc := g.srv.Client()
	resp, err := hc.Post(g.srv.URL+path, "application/json", bytes.NewReader(body))
	if err != nil {
		g.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode == 200 {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			g.t.Fatal(err)
		}
	}
	return resp.StatusCode
}

// start runs the first PAKE step by hand, as a phone with code and the cert
// fingerprint fp, and returns the pair id, its key and the status.
func (g *e2eRig) start(code, fp string) (id string, key []byte, status int) {
	g.t.Helper()
	msg, st, err := cpace.Start(code, pairing.Context(pairing.AssociatedData(fp)))
	if err != nil {
		g.t.Fatal(err)
	}
	var pr remoteapi.PairResponse
	status = g.post("/api/v1/pair", remoteapi.PairRequest{Name: "Pixel 8", Msg: msg}, &pr)
	if status != 200 {
		return "", nil, status
	}
	key, err = st.Finish(pr.Msg)
	if err != nil {
		g.t.Fatal(err)
	}
	return pr.PairID, key, status
}

func (g *e2eRig) confirm(id string, key []byte) int {
	g.t.Helper()
	return g.post("/api/v1/pair/"+id+"/confirm", remoteapi.PairConfirmRequest{MAC: pairing.MAC(key, "phone")}, nil)
}

func wantStatus(t *testing.T, err error, code int) {
	t.Helper()
	var se *remoteclient.StatusError
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("want a %d from the desktop, got %v", code, err)
	}
}

func TestPairE2EWindowShutIs403(t *testing.T) {
	g := newE2ERig(t)
	_, err := g.pairWith("123456")
	wantStatus(t, err, http.StatusForbidden)
	if _, _, st := g.start("123456", g.fp); st != 403 {
		t.Fatalf("raw pair: %d", st)
	}
	if got := g.post("/api/v1/pair/x/confirm", remoteapi.PairConfirmRequest{MAC: []byte{1}}, nil); got != 403 {
		t.Fatalf("confirm: %d", got)
	}
}

func TestPairE2ESecondAttemptIs409(t *testing.T) {
	g := newE2ERig(t)
	code := g.open()
	id, key, st := g.start(code, g.fp)
	if st != 200 {
		t.Fatalf("first: %d", st)
	}
	_, err := g.pairWith(code)
	wantStatus(t, err, http.StatusConflict)
	if _, _, st := g.start(code, g.fp); st != 409 {
		t.Fatalf("second raw: %d", st)
	}
	// the first phone is unharmed and can still finish
	if got := g.confirm(id, key); got != 200 {
		t.Fatalf("first phone's confirm: %d", got)
	}
}

func TestPairE2ERightCodePairsAndStoresOnlyHash(t *testing.T) {
	g := newE2ERig(t)
	code := g.open()
	c, err := g.pairWith(code)
	if err != nil {
		t.Fatal(err)
	}
	if c.Fingerprint != g.fp {
		t.Fatalf("client pinned %q, want %q", c.Fingerprint, g.fp)
	}
	devs := g.b.remoteDevices()
	if len(devs) != 1 || devs[0].ID != c.DeviceID || devs[0].Name != "Pixel 8" {
		t.Fatalf("devices: %+v", devs)
	}
	if devs[0].TokenHash != remoteTokenHash(c.Token) || devs[0].TokenHash == c.Token {
		t.Fatalf("stored %q for token %q", devs[0].TokenHash, c.Token)
	}
	if id, ok := g.b.authDevice(c.Authorization()); !ok || id != c.DeviceID {
		t.Fatal("the token doesn't authenticate")
	}
	raw, err := os.ReadFile(g.b.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), c.Token) {
		t.Fatal("the plain token is in the board file")
	}
	if !strings.Contains(string(raw), devs[0].TokenHash) {
		t.Fatal("the token hash isn't in the board file")
	}
	if out, ok := g.r.pair.takeOutcome(); !ok || !out.Paired {
		t.Fatalf("outcome: %+v %v", out, ok)
	}
}

func TestPairE2EWrongCodeFailsThirdClosesWindow(t *testing.T) {
	g := newE2ERig(t)
	code := g.open()
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 1; i <= 3; i++ {
		_, err := g.pairWith(wrong)
		if !errors.Is(err, remoteclient.ErrWrongCode) {
			t.Fatalf("try %d: %v", i, err)
		}
		if open := g.r.pair.isOpen(); open != (i < 3) {
			t.Fatalf("after %d failures open=%v", i, open)
		}
	}
	if out, ok := g.r.pair.takeOutcome(); !ok || !out.Stopped {
		t.Fatalf("outcome: %+v %v", out, ok)
	}
	// even the right code is refused now
	_, err := g.pairWith(code)
	wantStatus(t, err, http.StatusForbidden)
	if n := len(g.b.remoteDevices()); n != 0 {
		t.Fatalf("%d devices", n)
	}
}

func TestPairE2EDifferentFingerprintFailsLikeWrongCode(t *testing.T) {
	g := newE2ERig(t)
	code := g.open()
	// The desktop binds the PAKE to a certificate other than the one the
	// phone saw, as it would behind a man in the middle.
	g.r.fingerprint = strings.Repeat("ab", 32)
	_, err := g.pairWith(code)
	if !errors.Is(err, remoteclient.ErrWrongCode) {
		t.Fatalf("got %v, want ErrWrongCode", err)
	}
	if n := len(g.b.remoteDevices()); n != 0 {
		t.Fatalf("%d devices", n)
	}
	// and it counted as a failure
	g.r.pair.mu.Lock()
	fails := g.r.pair.fails
	g.r.pair.mu.Unlock()
	if fails != 1 {
		t.Fatalf("fails = %d", fails)
	}
}

func TestPairE2EUnconfirmedAttemptExpiresAfter30s(t *testing.T) {
	g := newE2ERig(t)
	code := g.open()
	id, key, st := g.start(code, g.fp)
	if st != 200 {
		t.Fatalf("start: %d", st)
	}
	g.advance(29 * time.Second)
	if g.r.pair.pairing() == nil {
		t.Fatal("attempt expired early")
	}
	g.advance(2 * time.Second)
	if got := g.confirm(id, key); got != 404 {
		t.Fatalf("late confirm: %d", got)
	}
	if n := len(g.b.remoteDevices()); n != 0 {
		t.Fatalf("%d devices", n)
	}
	// the window is still open and the slot is free again
	c, err := g.pairWith(code)
	if err != nil {
		t.Fatalf("retry after expiry: %v", err)
	}
	if c.DeviceID == "" {
		t.Fatal("no device")
	}
}

func TestPairE2ECodeUnusableAfterSuccessCancelOrTimeout(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		g := newE2ERig(t)
		code := g.open()
		if _, err := g.pairWith(code); err != nil {
			t.Fatal(err)
		}
		_, err := g.pairWith(code)
		wantStatus(t, err, http.StatusForbidden)
		if n := len(g.b.remoteDevices()); n != 1 {
			t.Fatalf("%d devices", n)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		g := newE2ERig(t)
		code := g.open()
		id, key, _ := g.start(code, g.fp)
		g.r.pair.close()
		if got := g.confirm(id, key); got != 403 {
			t.Fatalf("confirm after cancel: %d", got)
		}
		_, err := g.pairWith(code)
		wantStatus(t, err, http.StatusForbidden)
		if n := len(g.b.remoteDevices()); n != 0 {
			t.Fatalf("%d devices", n)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		g := newE2ERig(t)
		code := g.open()
		id, key, _ := g.start(code, g.fp)
		g.advance(pairWindowTTL + time.Second)
		if got := g.confirm(id, key); got != 403 {
			t.Fatalf("confirm after timeout: %d", got)
		}
		_, err := g.pairWith(code)
		wantStatus(t, err, http.StatusForbidden)
		if n := len(g.b.remoteDevices()); n != 0 {
			t.Fatalf("%d devices", n)
		}
	})
}
