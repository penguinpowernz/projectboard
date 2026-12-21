package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// remoteShutdownTimeout is how long a stopping server waits for requests in
// flight before it is cut off.
const remoteShutdownTimeout = 2 * time.Second

// remoteMaxBody caps every request body the API will read.
const remoteMaxBody = 64 << 10

// remoteServer runs the phone app's HTTPS API. It is restarted by apply
// whenever the settings change, so nothing needs a restart of the board.
type remoteServer struct {
	u *ui

	mu     sync.Mutex
	srv    *http.Server
	url    string // what it is listening on, "" while it isn't
	err    error  // why the last start failed
	cfg    RemoteAPISettings
	listen func(addr string) (net.Listener, error) // net.Listen; swapped in tests

	bad  badTokens  // failed-auth counts per remote IP
	pair pairWindow // open while the Pair a phone dialog is

	rboard remoteBoard       // the board the handlers read; nil means the ui's
	panes  func() []tmuxPane // tmuxPanes; swapped in tests

	fingerprint string // lowercase hex SHA-256 of the served leaf certificate
}

func newRemoteServer(u *ui) *remoteServer {
	return &remoteServer{u: u, listen: func(a string) (net.Listener, error) { return net.Listen("tcp", a) }}
}

// hooks wires the settings page to the server.
func (r *remoteServer) hooks() remoteHooks {
	return remoteHooks{
		ListenURL: func() string { r.mu.Lock(); defer r.mu.Unlock(); return r.url },
		ListenErr: func() error { r.mu.Lock(); defer r.mu.Unlock(); return r.err },
		Pair:      r.showPair,
		Apply:     r.apply,
	}
}

// remoteAddr is the address to listen on for the settings.
func remoteAddr(s RemoteAPISettings) string {
	if s.Addr == "" {
		return defaultRemoteAddr
	}
	return s.Addr
}

// apply makes the server match s: it stops the old one (waiting up to 2 s
// for requests in flight) and starts a new one if the API is enabled. A
// failure to start is kept for the settings status line.
func (r *remoteServer) apply(s RemoteAPISettings) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
	r.err = nil
	r.cfg = s
	if !s.Enabled {
		return
	}
	if err := r.startLocked(remoteAddr(s)); err != nil {
		r.err = err
	}
}

// stop shuts the server down, if it is running.
func (r *remoteServer) stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

func (r *remoteServer) stopLocked() {
	srv := r.srv
	r.srv, r.url = nil, ""
	if srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteShutdownTimeout)
	defer cancel()
	if srv.Shutdown(ctx) != nil {
		srv.Close() // requests still running after the timeout
	}
}

func (r *remoteServer) startLocked(addr string) error {
	certPath, keyPath, err := r.u.board.ensureRemoteCert()
	if err != nil {
		return fmt.Errorf("remote API certificate: %w", err)
	}
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return fmt.Errorf("remote API certificate: %w", err)
	}
	if len(cert.Certificate) == 0 {
		return errors.New("remote API certificate: empty chain")
	}
	sum := sha256.Sum256(cert.Certificate[0])
	r.fingerprint = hex.EncodeToString(sum[:])
	ln, err := r.listen(addr)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           r.handler(),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	r.srv, r.url = srv, "https://"+ln.Addr().String()
	go func() {
		if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			r.mu.Lock()
			if r.srv == srv {
				r.err, r.srv, r.url = err, nil, ""
			}
			r.mu.Unlock()
		}
	}()
	return nil
}

// handler is the API's routes, with every request body capped at
// remoteMaxBody.
func (r *remoteServer) handler() http.Handler {
	mux := http.NewServeMux()
	r.routes(mux)
	return limitBody(r.requireAuth(withETag(mux)))
}

// routes registers every endpoint on mux using Go 1.22 method+path patterns,
// e.g. "GET /api/v1/components/{id}/tasks", read in a handler with
// req.PathValue("id"). The mux answers 404 for unknown paths and 405 (with
// an Allow header) for a known path used with the wrong method, so no
// router dependency is needed.
func (r *remoteServer) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ping", r.handlePing)
	mux.HandleFunc("GET /api/v1/board", r.handleBoard)
	mux.HandleFunc("GET /api/v1/components/{id}/tasks", r.handleTasks)
	mux.HandleFunc("POST /api/v1/components/{id}/tasks", r.handleAddTask)
	mux.HandleFunc("PATCH /api/v1/components/{id}/tasks/{tid}", r.handlePatchTask)
	mux.HandleFunc("DELETE /api/v1/components/{id}/tasks/{tid}", r.handleDeleteTask)
	mux.HandleFunc("GET /api/v1/agent/options", r.handleOptions)
	mux.HandleFunc("POST /api/v1/components/{id}/start", r.handleStart)
	mux.HandleFunc("GET /api/v1/status", r.handleStatus)
	mux.HandleFunc("POST /api/v1/pair", r.handlePair)
	mux.HandleFunc("POST /api/v1/pair/{pair_id}/confirm", r.handlePairConfirm)
}

// handlePing answers GET /api/v1/ping with no authentication, so the phone
// can check it has reached a projectboard and which API version it speaks.
func (r *remoteServer) handlePing(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(remoteapi.Ping{App: remoteapi.AppName, API: remoteapi.APIVersion})
}

// limitBody wraps each request body in http.MaxBytesReader so a handler
// reading past remoteMaxBody gets an error instead of unbounded data.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.Body = http.MaxBytesReader(w, req.Body, remoteMaxBody)
		next.ServeHTTP(w, req)
	})
}

// remoteOpen reports whether path is reachable without a device token: ping
// and the two pairing routes. It looks at the path only, so a wrong method
// still gets the mux's 405 rather than a 401.
func remoteOpen(path string) bool {
	switch path {
	case "/api/v1/ping", "/api/v1/pair":
		return true
	}
	if id, ok := strings.CutPrefix(path, "/api/v1/pair/"); ok {
		id, ok = strings.CutSuffix(id, "/confirm")
		return ok && id != "" && id != "." && id != ".." && !strings.Contains(id, "/")
	}
	return false
}

// remoteTokenHash is the hex SHA-256 of a device token, as stored in
// RemoteDevice.TokenHash.
func remoteTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// remoteDeviceHash is the stored token hash of the paired device id.
func (b *Board) remoteDeviceHash(id string) (hash string, ok bool) {
	b.seenMu.Lock()
	defer b.seenMu.Unlock()
	for _, d := range b.Settings.RemoteAPI.Devices {
		if d.ID == id {
			return d.TokenHash, true
		}
	}
	return "", false
}

// authDevice checks an "Authorization: Bearer <device id>.<token>" header
// against the paired devices, returning the device id when it is valid. The
// device is looked up afresh on every request, so revoking it takes effect
// at once. The hashes are compared in constant time, and an unknown device
// is compared against a dummy hash so it costs the same as a wrong token.
func (b *Board) authDevice(header string) (string, bool) {
	cred, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return "", false
	}
	id, token, ok := strings.Cut(cred, ".")
	if !ok || id == "" || token == "" {
		return "", false
	}
	stored, found := b.remoteDeviceHash(id)
	if !found {
		stored = strings.Repeat("0", sha256.Size*2)
	}
	match := subtle.ConstantTimeCompare([]byte(remoteTokenHash(token)), []byte(stored)) == 1
	return id, found && match
}

// requireAuth answers 401 to every request that doesn't carry a valid device
// token, except the routes remoteOpen allows. A good request has its device
// recorded as just seen.
func (r *remoteServer) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if remoteOpen(req.URL.Path) {
			next.ServeHTTP(w, req)
			return
		}
		ip := remoteIP(req.RemoteAddr)
		now := time.Now()
		if wait := r.bad.blocked(ip, now); wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(remoteapi.Error{Error: "too many failed attempts"})
			return
		}
		id, ok := r.u.board.authDevice(req.Header.Get("Authorization"))
		if !ok {
			r.bad.fail(ip, now)
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(remoteapi.Error{Error: "unauthorized"})
			return
		}
		r.u.board.TouchRemoteDevice(id, req.RemoteAddr, time.Now())
		next.ServeHTTP(w, req)
	})
}

const (
	badTokenLimit  = 10              // failures allowed per window
	badTokenWindow = time.Minute     // the window failures are counted in
	badTokenBlock  = 5 * time.Minute // how long an IP is answered 429 once over the limit
)

// badTokens counts failed authentications per remote IP. An IP with
// badTokenLimit failures inside badTokenWindow is blocked for badTokenBlock.
// The zero value is ready to use; entries are dropped once their window or
// block has passed, so the map stays small.
type badTokens struct {
	mu        sync.Mutex
	ips       map[string]*badToken
	nextSweep time.Time
}

type badToken struct {
	start   time.Time // when the current window began
	count   int       // failures in it
	blocked time.Time // answer 429 until this time
}

// remoteIP is the host part of a request's RemoteAddr.
func remoteIP(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// blocked returns how long ip must still wait, or 0 if it may proceed.
func (b *badTokens) blocked(ip string, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sweepLocked(now)
	if e := b.ips[ip]; e != nil && now.Before(e.blocked) {
		return e.blocked.Sub(now)
	}
	return 0
}

// fail records a failed authentication from ip, blocking it on the limit.
func (b *badTokens) fail(ip string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sweepLocked(now)
	if b.ips == nil {
		b.ips = map[string]*badToken{}
	}
	e := b.ips[ip]
	if e == nil {
		e = &badToken{}
		b.ips[ip] = e
	}
	if now.Sub(e.start) >= badTokenWindow {
		e.start, e.count = now, 0
	}
	e.count++
	if e.count >= badTokenLimit {
		e.blocked = now.Add(badTokenBlock)
		e.count = 0
	}
}

// sweepLocked drops the entries that are neither blocked nor inside their
// window. It runs at most once a minute.
func (b *badTokens) sweepLocked(now time.Time) {
	if now.Before(b.nextSweep) {
		return
	}
	b.nextSweep = now.Add(badTokenWindow)
	for ip, e := range b.ips {
		if now.Sub(e.start) >= badTokenWindow && !now.Before(e.blocked) {
			delete(b.ips, ip)
		}
	}
}
