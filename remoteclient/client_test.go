package remoteclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"filippo.io/cpace"

	"github.com/penguinpowernz/projectboard/pairing"
	"github.com/penguinpowernz/projectboard/remoteapi"
)

// fakeDesktop implements the two pairing routes the way the board does.
// desktopFP is the fingerprint it believes it has.
func fakeDesktop(t *testing.T, code string, fpOverride string) *httptest.Server {
	var key []byte
	mux := http.NewServeMux()
	var srv *httptest.Server
	fp := func() string {
		if fpOverride != "" {
			return fpOverride
		}
		sum := sha256.Sum256(srv.Certificate().Raw)
		return hex.EncodeToString(sum[:])
	}
	mux.HandleFunc("GET /api/v1/ping", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(remoteapi.Ping{App: "projectboard", API: 1})
	})
	mux.HandleFunc("POST /api/v1/pair", func(w http.ResponseWriter, r *http.Request) {
		var req remoteapi.PairRequest
		json.NewDecoder(r.Body).Decode(&req)
		msg, k, err := cpace.Exchange(code, pairing.Context(pairing.AssociatedData(fp())), req.Msg)
		if err != nil {
			http.Error(w, `{"error":"bad"}`, 400)
			return
		}
		key = k
		json.NewEncoder(w).Encode(remoteapi.PairResponse{PairID: "p1", Msg: msg})
	})
	mux.HandleFunc("POST /api/v1/pair/{id}/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req remoteapi.PairConfirmRequest
		json.NewDecoder(r.Body).Decode(&req)
		if !pairing.CheckMAC(key, "phone", req.MAC) {
			w.WriteHeader(403)
			json.NewEncoder(w).Encode(remoteapi.Error{Error: "wrong code"})
			return
		}
		sealed, _ := pairing.SealToken(key, []byte("tok123"))
		json.NewEncoder(w).Encode(remoteapi.PairConfirmResponse{DeviceID: "dev1", Token: sealed, MAC: pairing.MAC(key, "desktop")})
	})
	srv = httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestPair(t *testing.T) {
	srv := fakeDesktop(t, "482913", "")
	c, err := Pair(context.Background(), srv.URL, "Pixel", "482 913")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(srv.Certificate().Raw)
	if c.DeviceID != "dev1" || c.Token != "tok123" || c.Fingerprint != hex.EncodeToString(sum[:]) {
		t.Fatalf("client: %+v", c)
	}
	if c.Authorization() != "Bearer dev1.tok123" {
		t.Fatal(c.Authorization())
	}
	// the returned client works against the pinned cert, and refuses another
	resp, err := c.HTTP.Get(c.BaseURL + "/api/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	bad := NewClient(c.BaseURL, c.DeviceID, c.Token, "00ff")
	if _, err := bad.HTTP.Get(bad.BaseURL + "/api/v1/ping"); err == nil {
		t.Fatal("pinned client talked to a different certificate")
	}
}

func TestPairWrongCode(t *testing.T) {
	srv := fakeDesktop(t, "482913", "")
	if _, err := Pair(context.Background(), srv.URL, "Pixel", "111111"); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("got %v", err)
	}
}

func TestPairFingerprintMismatch(t *testing.T) {
	// the desktop binds a different fingerprint than the one the phone saw
	srv := fakeDesktop(t, "482913", "deadbeef")
	if _, err := Pair(context.Background(), srv.URL, "Pixel", "482913"); !errors.Is(err, ErrWrongCode) {
		t.Fatalf("got %v", err)
	}
}

func TestPairNoCode(t *testing.T) {
	if _, err := Pair(context.Background(), "127.0.0.1:1", "Pixel", " "); err == nil {
		t.Fatal("empty code accepted")
	}
}
