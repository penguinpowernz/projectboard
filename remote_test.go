package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemoteApplyLive(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := newRemoteServer(&ui{board: b})
	t.Cleanup(r.stop)
	h := r.hooks()

	if h.ListenURL() != "" {
		t.Fatal("listening before enabled")
	}
	h.apply(RemoteAPISettings{Enabled: true, Addr: "127.0.0.1:0"})
	if err := h.ListenErr(); err != nil {
		t.Fatal(err)
	}
	first := h.ListenURL()
	if first == "" {
		t.Fatal("not listening after enable")
	}
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := c.Get(first + "/nothing")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	h.apply(RemoteAPISettings{Enabled: true, Addr: "127.0.0.1:0"}) // restart on a new port
	second := h.ListenURL()
	if second == "" || second == first {
		t.Fatalf("expected a new listener, got %q after %q", second, first)
	}
	if _, err := c.Get(first + "/nothing"); err == nil {
		t.Fatal("old server still answering")
	}

	h.apply(RemoteAPISettings{})
	if h.ListenURL() != "" {
		t.Fatal("still listening after disable")
	}
	if _, err := c.Get(second + "/nothing"); err == nil {
		t.Fatal("disabled server still answering")
	}
}

func TestRemoteApplyListenError(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := newRemoteServer(&ui{board: b})
	t.Cleanup(r.stop)
	r.apply(RemoteAPISettings{Enabled: true, Addr: "256.0.0.1:1"})
	if r.hooks().ListenErr() == nil || r.hooks().ListenURL() != "" {
		t.Fatal("expected a listen error")
	}
	r.apply(RemoteAPISettings{})
	if r.hooks().ListenErr() != nil {
		t.Fatal("error not cleared by disabling")
	}
}

func TestLimitBodyCapsRequestBody(t *testing.T) {
	var got error
	h := limitBody(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, got = io.ReadAll(r.Body)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("x", remoteMaxBody+1))))
	if got == nil {
		t.Fatal("expected error reading body over the limit")
	}
	got = nil
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("x", remoteMaxBody))))
	if got != nil {
		t.Fatalf("body at the limit should read fine: %v", got)
	}
}

func TestRemoteMuxPatterns(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/components/{id}/tasks", func(w http.ResponseWriter, req *http.Request) {
		fmt.Fprint(w, req.PathValue("id"))
	})
	h := limitBody(mux)
	do := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec
	}
	if rec := do("GET", "/api/v1/components/abc/tasks"); rec.Code != 200 || rec.Body.String() != "abc" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if rec := do("POST", "/api/v1/components/abc/tasks"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method: got %d", rec.Code)
	}
	if rec := do("GET", "/api/v1/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path: got %d", rec.Code)
	}
}
