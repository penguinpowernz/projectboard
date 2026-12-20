package main

import (
	"crypto/tls"
	"net/http"
	"path/filepath"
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
