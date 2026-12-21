package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"filippo.io/cpace"

	"github.com/penguinpowernz/projectboard/pairing"
	"github.com/penguinpowernz/projectboard/remoteapi"
)

type seen struct{ method, uri, auth, body string }

func fpOf(s *httptest.Server) string {
	sum := sha256.Sum256(s.Certificate().Raw)
	return hex.EncodeToString(sum[:])
}

func recorder(t *testing.T, status int, resp string) (*httptest.Server, *seen) {
	s := &seen{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*s = seen{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), strings.TrimSpace(string(b))}
		w.WriteHeader(status)
		io.WriteString(w, resp)
	}))
	t.Cleanup(srv.Close)
	return srv, s
}

func TestClientRoutes(t *testing.T) {
	ctx := context.Background()
	srv, s := recorder(t, 200, `{}`)
	c := NewClient(srv.URL, "dev", "tok", fpOf(srv))
	defer c.Close()
	check := func(name, method, uri, body string) {
		t.Helper()
		if s.method != method || s.uri != uri || s.body != body {
			t.Errorf("%s: got %+v", name, *s)
		}
		if s.auth != "Bearer dev.tok" {
			t.Errorf("%s: auth %q", name, s.auth)
		}
	}
	c.Board(ctx)
	check("board", "GET", "/api/v1/board", "")
	c.Tasks(ctx, "a b")
	check("tasks", "GET", "/api/v1/components/a%20b/tasks", "")
	c.AddTask(ctx, "c1", "hi")
	check("add", "POST", "/api/v1/components/c1/tasks", `{"text":"hi"}`)
	c.EditTask(ctx, "c1", "t1", "new")
	check("edit", "PATCH", "/api/v1/components/c1/tasks/t1", `{"text":"new"}`)
	c.SetDone(ctx, "c1", "t1", true)
	check("done", "PATCH", "/api/v1/components/c1/tasks/t1", `{"done":true}`)
	c.DeleteTask(ctx, "c1", "t1")
	check("delete", "DELETE", "/api/v1/components/c1/tasks/t1", "")
	c.Options(ctx, "c1", []string{"a", "b"})
	check("options", "GET", "/api/v1/agent/options?component=c1&tasks=a%2Cb", "")
	c.Start(ctx, "c1", remoteapi.StartRequest{TaskIDs: []string{"a"}, Model: "m"})
	if s.method != "POST" || s.uri != "/api/v1/components/c1/start" || !strings.Contains(s.body, `"task_ids":["a"]`) || !strings.Contains(s.body, `"model":"m"`) {
		t.Errorf("start: %+v", *s)
	}
	c.Status(ctx)
	check("status", "GET", "/api/v1/status", "")
}

func TestClientPingNoAuth(t *testing.T) {
	srv, s := recorder(t, 200, `{"app":"projectboard","api":1}`)
	c := NewClient(srv.URL, "dev", "tok", "")
	p, err := c.Ping(context.Background())
	if err != nil || p.API != 1 {
		t.Fatal(p, err)
	}
	if s.auth != "" {
		t.Fatalf("auth sent: %q", s.auth)
	}
	srv2, _ := recorder(t, 200, `{"app":"other"}`)
	if _, err := NewClient(srv2.URL, "", "", "").Ping(context.Background()); err == nil {
		t.Fatal("wrong app accepted")
	}
}

func TestClientDecodes(t *testing.T) {
	srv, _ := recorder(t, 201, `{"id":"t9","text":"x","status":"waiting"}`)
	c := NewClient(srv.URL, "d", "t", fpOf(srv))
	tk, err := c.AddTask(context.Background(), "c", "x")
	if err != nil || tk.ID != "t9" {
		t.Fatal(tk, err)
	}
}

func TestClientPin(t *testing.T) {
	srv, _ := recorder(t, 200, `{"app":"projectboard","api":1}`)
	if _, err := NewClient(srv.URL, "d", "t", strings.ToUpper(fpOf(srv))).Ping(context.Background()); err != nil {
		t.Fatal("match:", err)
	}
	_, err := NewClient(srv.URL, "d", "t", "00ff").Ping(context.Background())
	if !errors.Is(err, ErrCertChanged) {
		t.Fatalf("mismatch: %v", err)
	}
}

func TestClientErrors(t *testing.T) {
	srv, _ := recorder(t, 401, `{"error":"no"}`)
	if _, err := NewClient(srv.URL, "d", "t", fpOf(srv)).Board(context.Background()); !errors.Is(err, ErrUnauthorized) {
		t.Fatal(err)
	}
	srv, _ = recorder(t, 404, `{"error":"no such component"}`)
	_, err := NewClient(srv.URL, "d", "t", fpOf(srv)).Tasks(context.Background(), "x")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 404 || se.Msg != "no such component" {
		t.Fatal(err)
	}
	srv, _ = recorder(t, 500, ``)
	_, err = NewClient(srv.URL, "d", "t", fpOf(srv)).Status(context.Background())
	if !errors.As(err, &se) || se.Code != 500 || se.Msg != "Internal Server Error" {
		t.Fatal(err)
	}
}

func fakeDesktop(t *testing.T, code string) *httptest.Server {
	var key []byte
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("GET /api/v1/ping", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(remoteapi.Ping{App: "projectboard", API: 1})
	})
	mux.HandleFunc("POST /api/v1/pair", func(w http.ResponseWriter, r *http.Request) {
		var req remoteapi.PairRequest
		json.NewDecoder(r.Body).Decode(&req)
		msg, k, err := cpace.Exchange(code, pairing.Context(pairing.AssociatedData(fpOf(srv))), req.Msg)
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

func TestPairOK(t *testing.T) {
	srv := fakeDesktop(t, "482913")
	c, err := Pair(context.Background(), srv.URL, "Pixel", "482 913")
	if err != nil {
		t.Fatal(err)
	}
	if c.DeviceID != "dev1" || c.Token != "tok123" || c.Fingerprint != fpOf(srv) || c.Base != srv.URL {
		t.Fatalf("%+v", c)
	}
	if _, err := c.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPairWrongCode(t *testing.T) {
	srv := fakeDesktop(t, "482913")
	_, err := Pair(context.Background(), srv.URL, "Pixel", "111111")
	if !errors.Is(err, ErrWrongCode) {
		t.Fatal(err)
	}
}

func TestPairNoAnswer(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	_, err := Pair(context.Background(), addr, "Pixel", "123456")
	if !errors.Is(err, ErrNoAnswer) {
		t.Fatal(err)
	}
	if !strings.Contains(err.Error(), addr) {
		t.Fatal(err)
	}
}

func TestPairMessage(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{ErrNoAnswer, "Nothing answered at h:1"},
		{&StatusError{409, "busy"}, "Another phone is pairing right now"},
		{&StatusError{403, "too many wrong codes"}, "Pairing was stopped on the desktop; start again there"},
		{&StatusError{403, "pairing is not open"}, "Pairing isn't open on the desktop"},
		{ErrWrongCode, "Wrong code, or something is intercepting the connection"},
		{ErrCertChanged, "The board's certificate changed. If you didn't expect that, don't trust this network. Pair again to trust the new one."},
		{errors.New("boom"), "boom"},
	} {
		if got := PairMessage(c.err, "h:1"); got != c.want {
			t.Errorf("%v: got %q", c.err, got)
		}
	}
}

func TestClientRefusesUnpinnedAuth(t *testing.T) {
	srv, rec := recorder(t, 200, `{}`)
	_ = rec
	_, err := NewClient(srv.URL, "d", "t", "").Board(context.Background())
	if !errors.Is(err, ErrCertChanged) {
		t.Fatalf("want refusal, got %v", err)
	}
}
