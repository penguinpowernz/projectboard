package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/cpace"

	"github.com/penguinpowernz/projectboard/pairing"
	"github.com/penguinpowernz/projectboard/remoteapi"
)

type pairRig struct {
	t    *testing.T
	b    *Board
	r    *remoteServer
	base string
	c    *http.Client
}

func newPairRig(t *testing.T) *pairRig {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := newRemoteServer(&ui{board: b})
	t.Cleanup(r.stop)
	r.apply(RemoteAPISettings{Enabled: true, Addr: "127.0.0.1:0"})
	if err := r.hooks().ListenErr(); err != nil {
		t.Fatal(err)
	}
	return &pairRig{t: t, b: b, r: r, base: r.hooks().ListenURL(),
		c: &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true}}}
}

func (g *pairRig) post(path string, in, out any) int {
	g.t.Helper()
	body, _ := json.Marshal(in)
	resp, err := g.c.Post(g.base+path, "application/json", bytes.NewReader(body))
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

// start runs the first PAKE step as a phone typing code, returning the pair
// id and the phone's session key.
func (g *pairRig) start(code, fp string) (id string, key []byte) {
	g.t.Helper()
	msg, st, err := cpace.Start(code, pairing.Context(pairing.AssociatedData(fp)))
	if err != nil {
		g.t.Fatal(err)
	}
	var pr remoteapi.PairResponse
	if got := g.post("/api/v1/pair", remoteapi.PairRequest{Name: "Pixel 8", Msg: msg}, &pr); got != 200 {
		g.t.Fatalf("pair: %d", got)
	}
	key, err = st.Finish(pr.Msg)
	if err != nil {
		g.t.Fatal(err)
	}
	return pr.PairID, key
}

func TestPairConfirmEndToEnd(t *testing.T) {
	g := newPairRig(t)
	code, _, err := g.r.pair.open()
	if err != nil {
		t.Fatal(err)
	}
	id, key := g.start(code, g.r.fingerprint)
	var cr remoteapi.PairConfirmResponse
	if got := g.post("/api/v1/pair/"+id+"/confirm", remoteapi.PairConfirmRequest{MAC: pairing.MAC(key, "phone")}, &cr); got != 200 {
		t.Fatalf("confirm: %d", got)
	}
	if !pairing.CheckMAC(key, "desktop", cr.MAC) {
		t.Fatal("desktop MAC doesn't verify")
	}
	tok, err := pairing.OpenToken(key, cr.Token)
	if err != nil || len(tok) != 64 { // 32 bytes, hex
		t.Fatalf("token: %q, %v", tok, err)
	}
	devs := g.b.remoteDevices()
	if len(devs) != 1 || devs[0].ID != cr.DeviceID || devs[0].Name != "Pixel 8" || devs[0].TokenHash != remoteTokenHash(string(tok)) {
		t.Fatalf("devices: %+v", devs)
	}
	if devID, ok := g.b.authDevice("Bearer " + cr.DeviceID + "." + string(tok)); !ok || devID != cr.DeviceID {
		t.Fatal("the new token doesn't authenticate")
	}
	if g.r.pair.isOpen() {
		t.Fatal("window still open after pairing")
	}
	if out, ok := g.r.pair.takeOutcome(); !ok || !out.Paired || out.Name != "Pixel 8" {
		t.Fatalf("outcome: %+v %v", out, ok)
	}
	// saved to disk
	b2, err := loadBoard(g.b.path)
	if err != nil || len(b2.Settings.RemoteAPI.Devices) != 1 {
		t.Fatalf("not saved: %v", err)
	}
	// the code is used once
	if got := g.post("/api/v1/pair/"+id+"/confirm", remoteapi.PairConfirmRequest{MAC: pairing.MAC(key, "phone")}, nil); got != 403 {
		t.Fatalf("replay: %d", got)
	}
}

func TestPairConfirmWrongCodeStopsAfterThree(t *testing.T) {
	g := newPairRig(t)
	code, _, _ := g.r.pair.open()
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 1; i <= 3; i++ {
		id, key := g.start(wrong, g.r.fingerprint)
		if got := g.post("/api/v1/pair/"+id+"/confirm", remoteapi.PairConfirmRequest{MAC: pairing.MAC(key, "phone")}, nil); got != 403 {
			t.Fatalf("try %d: %d", i, got)
		}
		if open := g.r.pair.isOpen(); open != (i < 3) {
			t.Fatalf("after %d failures open=%v", i, open)
		}
	}
	if out, ok := g.r.pair.takeOutcome(); !ok || !out.Stopped {
		t.Fatalf("outcome: %+v %v", out, ok)
	}
	if n := len(g.b.remoteDevices()); n != 0 {
		t.Fatalf("%d devices", n)
	}
}

func TestPairConfirmWrongFingerprintFails(t *testing.T) {
	g := newPairRig(t)
	code, _, _ := g.r.pair.open()
	id, key := g.start(code, "deadbeef") // someone in the middle: other cert
	if got := g.post("/api/v1/pair/"+id+"/confirm", remoteapi.PairConfirmRequest{MAC: pairing.MAC(key, "phone")}, nil); got != 403 {
		t.Fatalf("confirm: %d", got)
	}
	if len(g.b.remoteDevices()) != 0 {
		t.Fatal("paired despite fingerprint mismatch")
	}
}

func TestPairConfirmRejects(t *testing.T) {
	g := newPairRig(t)
	if got := g.post("/api/v1/pair/x/confirm", remoteapi.PairConfirmRequest{MAC: []byte{1}}, nil); got != 403 {
		t.Fatalf("closed window: %d", got)
	}
	code, _, _ := g.r.pair.open()
	if got := g.post("/api/v1/pair/nope/confirm", remoteapi.PairConfirmRequest{MAC: []byte{1}}, nil); got != 404 {
		t.Fatalf("unknown id: %d", got)
	}
	id, _ := g.start(code, g.r.fingerprint)
	if got := g.post("/api/v1/pair/"+id+"/confirm", remoteapi.PairConfirmRequest{}, nil); got != 400 {
		t.Fatalf("empty mac: %d", got)
	}
}
