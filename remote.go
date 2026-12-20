package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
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
}

func newRemoteServer(u *ui) *remoteServer {
	return &remoteServer{u: u, listen: func(a string) (net.Listener, error) { return net.Listen("tcp", a) }}
}

// hooks wires the settings page to the server.
func (r *remoteServer) hooks() remoteHooks {
	return remoteHooks{
		ListenURL: func() string { r.mu.Lock(); defer r.mu.Unlock(); return r.url },
		ListenErr: func() error { r.mu.Lock(); defer r.mu.Unlock(); return r.err },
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
	return limitBody(mux)
}

// routes registers every endpoint on mux using Go 1.22 method+path patterns,
// e.g. "GET /api/v1/components/{id}/tasks", read in a handler with
// req.PathValue("id"). The mux answers 404 for unknown paths and 405 (with
// an Allow header) for a known path used with the wrong method, so no
// router dependency is needed.
func (r *remoteServer) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/ping", r.handlePing)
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
