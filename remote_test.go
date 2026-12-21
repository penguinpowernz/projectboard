package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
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

// The API is TLS-only and presents the self-signed certificate generated
// next to board.json.
func TestRemoteServesTLSWithSelfSignedCert(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := newRemoteServer(&ui{board: b})
	t.Cleanup(r.stop)
	r.apply(RemoteAPISettings{Enabled: true, Addr: "127.0.0.1:0"})
	if err := r.hooks().ListenErr(); err != nil {
		t.Fatal(err)
	}
	u := r.hooks().ListenURL()
	if !strings.HasPrefix(u, "https://") {
		t.Fatalf("url %q is not https", u)
	}
	addr := strings.TrimPrefix(u, "https://")

	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	certs := conn.ConnectionState().PeerCertificates
	conn.Close()
	if len(certs) != 1 || certs[0].Subject.CommonName != "projectboard" {
		t.Fatalf("unexpected certificate chain: %v", certs)
	}

	// A client that trusts only the system roots must refuse it.
	c := &http.Client{Timeout: 2 * time.Second}
	if _, err := c.Get(u + "/nothing"); err == nil {
		t.Fatal("self-signed cert accepted by default verification")
	}

	// Plain HTTP gets no API answer.
	resp, err := c.Get("http://" + addr + "/nothing")
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("plain HTTP answered %d", resp.StatusCode)
		}
	}
}

// GET /api/v1/ping needs no auth and names the app and API version.
func TestRemotePing(t *testing.T) {
	r := newRemoteServer(&ui{board: &Board{}})
	rec := httptest.NewRecorder()
	r.handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/ping", nil))
	if rec.Code != 200 {
		t.Fatalf("got %d", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"app":"projectboard","api":1}` {
		t.Fatalf("body %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("content type %q", ct)
	}
	rec = httptest.NewRecorder()
	r.handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/ping", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST got %d", rec.Code)
	}
}

// Every route but ping and the pairing routes needs a valid device token,
// checked afresh each request so Revoke bites at once.
func TestRemoteRequiresDeviceToken(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1", TokenHash: remoteTokenHash("secret")}}
	r := newRemoteServer(&ui{board: b})
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") }
	mux.HandleFunc("GET /api/v1/ping", ok)
	mux.HandleFunc("POST /api/v1/pair", ok)
	mux.HandleFunc("POST /api/v1/pair/{pair_id}/confirm", ok)
	mux.HandleFunc("GET /api/v1/board", ok)
	h := limitBody(r.requireAuth(mux))
	do := func(method, path, auth string) int {
		req := httptest.NewRequest(method, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/ping"}, {"POST", "/api/v1/pair"}, {"POST", "/api/v1/pair/x/confirm"},
	} {
		if got := do(c.method, c.path, ""); got != 200 {
			t.Errorf("%s %s without auth: %d", c.method, c.path, got)
		}
	}
	for name, auth := range map[string]string{
		"none": "", "wrong token": "Bearer d1.nope", "unknown device": "Bearer d2.secret",
		"no dot": "Bearer d1secret", "empty token": "Bearer d1.", "basic": "Basic d1.secret",
	} {
		if got := do("GET", "/api/v1/board", auth); got != 401 {
			t.Errorf("%s: got %d, want 401", name, got)
		}
	}
	if got := do("GET", "/api/v1/unknown", ""); got != 401 {
		t.Errorf("unknown path without auth: %d", got)
	}
	if got := do("GET", "/api/v1/board", "Bearer d1.secret"); got != 200 {
		t.Fatalf("valid token: %d", got)
	}
	if b.Settings.RemoteAPI.Devices[0].LastSeen.IsZero() {
		t.Error("device not marked seen")
	}
	if !b.revokeRemoteDevice("d1") {
		t.Fatal("revoke failed")
	}
	if got := do("GET", "/api/v1/board", "Bearer d1.secret"); got != 401 {
		t.Fatalf("revoked token: %d", got)
	}
}

func TestBadTokensBlockAfterTenFailures(t *testing.T) {
	var b badTokens
	t0 := time.Now()
	for i := 0; i < badTokenLimit-1; i++ {
		b.fail("1.2.3.4", t0.Add(time.Duration(i)*time.Second))
	}
	if b.blocked("1.2.3.4", t0.Add(10*time.Second)) != 0 {
		t.Fatal("blocked before the limit")
	}
	b.fail("1.2.3.4", t0.Add(10*time.Second))
	if b.blocked("1.2.3.4", t0.Add(11*time.Second)) == 0 {
		t.Fatal("not blocked at the limit")
	}
	if b.blocked("5.6.7.8", t0.Add(11*time.Second)) != 0 {
		t.Fatal("other IP blocked")
	}
	if b.blocked("1.2.3.4", t0.Add(10*time.Second+badTokenBlock)) != 0 {
		t.Fatal("still blocked after 5 minutes")
	}
}

func TestBadTokensWindowExpiresAndTrims(t *testing.T) {
	var b badTokens
	t0 := time.Now()
	for i := 0; i < badTokenLimit-1; i++ {
		b.fail("1.2.3.4", t0)
	}
	b.fail("1.2.3.4", t0.Add(badTokenWindow+time.Second)) // new window: count restarts
	if b.blocked("1.2.3.4", t0.Add(badTokenWindow+2*time.Second)) != 0 {
		t.Fatal("failures spread over two windows blocked")
	}
	b.blocked("9.9.9.9", t0.Add(3*badTokenWindow))
	if len(b.ips) != 0 {
		t.Fatalf("stale entries not trimmed: %d", len(b.ips))
	}
}

func TestRemoteAnswers429AfterBadTokens(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := newRemoteServer(&ui{board: b})
	h := r.handler()
	do := func(addr string) int {
		req := httptest.NewRequest("GET", "/api/v1/components", nil)
		req.RemoteAddr = addr
		req.Header.Set("Authorization", "Bearer nope.nope")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < badTokenLimit; i++ {
		if c := do("10.0.0.1:1000"); c != 401 {
			t.Fatalf("attempt %d: got %d, want 401", i, c)
		}
	}
	if c := do("10.0.0.1:2000"); c != 429 {
		t.Fatalf("got %d, want 429", c)
	}
	if c := do("10.0.0.2:1000"); c != 401 {
		t.Fatalf("other IP got %d, want 401", c)
	}
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

// The whole stack over the real TLS listener: 401 for a missing, wrong or
// revoked token, ping open, then 429 once an IP has failed ten times.
func TestRemoteServerAuthEndToEnd(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1", TokenHash: remoteTokenHash("secret")}}
	r := newRemoteServer(&ui{board: b})
	t.Cleanup(r.stop)
	r.apply(RemoteAPISettings{Enabled: true, Addr: "127.0.0.1:0"})
	if err := r.hooks().ListenErr(); err != nil {
		t.Fatal(err)
	}
	base := r.hooks().ListenURL()
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true}}
	get := func(path, auth string) *http.Response {
		req, _ := http.NewRequest("GET", base+path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	if got := get("/api/v1/ping", "").StatusCode; got != 200 {
		t.Fatalf("ping: %d", got)
	}
	if got := get("/api/v1/components", "").StatusCode; got != 401 {
		t.Fatalf("missing token: %d", got)
	}
	if got := get("/api/v1/components", "Bearer d1.wrong").StatusCode; got != 401 {
		t.Fatalf("wrong token: %d", got)
	}
	if got := get("/api/v1/components", "Bearer d1.secret").StatusCode; got == 401 || got == 429 {
		t.Fatalf("valid token refused: %d", got)
	}
	b.revokeRemoteDevice("d1")
	if got := get("/api/v1/components", "Bearer d1.secret").StatusCode; got != 401 {
		t.Fatalf("revoked token: %d", got)
	}
	for i := 0; i < badTokenLimit; i++ { // 3 failures already counted above
		get("/api/v1/components", "Bearer d1.wrong")
	}
	resp := get("/api/v1/components", "Bearer d1.wrong")
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("got %d, Retry-After %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	if got := get("/api/v1/ping", "").StatusCode; got != 200 {
		t.Fatalf("ping while blocked: %d", got)
	}
}

// Enable, change the address, disable and re-enable on loopback ports.
func TestRemoteLifecycleChangeAddr(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	r := newRemoteServer(&ui{board: b})
	t.Cleanup(r.stop)
	c := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DisableKeepAlives: true}}
	ping := func(url string) bool {
		resp, err := c.Get(url + "/api/v1/ping")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	}

	a1, a2 := freeLoopbackAddr(t), freeLoopbackAddr(t)
	r.apply(RemoteAPISettings{Enabled: true, Addr: a1})
	if r.hooks().ListenErr() != nil || r.hooks().ListenURL() != "https://"+a1 || !ping("https://"+a1) {
		t.Fatalf("not serving on %s: %v", a1, r.hooks().ListenErr())
	}
	r.apply(RemoteAPISettings{Enabled: true, Addr: a2})
	if r.hooks().ListenURL() != "https://"+a2 || !ping("https://"+a2) {
		t.Fatalf("not serving on %s", a2)
	}
	if ping("https://" + a1) {
		t.Fatal("old address still answering")
	}
	r.apply(RemoteAPISettings{Enabled: false, Addr: a2})
	if r.hooks().ListenURL() != "" || ping("https://"+a2) {
		t.Fatal("still serving after disable")
	}
	r.apply(RemoteAPISettings{Enabled: true, Addr: a2}) // the port is free again
	if r.hooks().ListenErr() != nil || !ping("https://"+a2) {
		t.Fatalf("re-enable failed: %v", r.hooks().ListenErr())
	}
}

func TestRemoteOpenRejectsDotSegments(t *testing.T) {
	for _, p := range []string{"/api/v1/pair/../confirm", "/api/v1/pair/./confirm", "/api/v1/pair//confirm", "/api/v1/board"} {
		if remoteOpen(p) {
			t.Errorf("remoteOpen(%q) = true, want false", p)
		}
	}
	if !remoteOpen("/api/v1/pair/abc/confirm") {
		t.Error("pair confirm should be open")
	}
}
