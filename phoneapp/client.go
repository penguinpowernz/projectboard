package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/penguinpowernz/projectboard/remoteapi"
	"github.com/penguinpowernz/projectboard/remoteclient"
)

// Sentinel errors the screens switch on.
var (
	ErrCertChanged  = errors.New("the board's certificate changed")
	ErrUnauthorized = errors.New("unauthorized")
	ErrNoAnswer     = errors.New("nothing answered")
	ErrWrongCode    = errors.New("wrong code, or something is intercepting the connection")
)

// StatusError is a non-2xx answer other than 401.
type StatusError struct {
	Code int
	Msg  string
}

func (e *StatusError) Error() string { return fmt.Sprintf("board answered %d: %s", e.Code, e.Msg) }

const maxBody = 4 << 20

// Client talks to one paired board over pinned TLS.
type Client struct {
	Base        string // https://host:port
	DeviceID    string
	Token       string
	Fingerprint string
	hc          *http.Client

	mu    sync.Mutex
	etags map[string]etagEntry // GET path -> last answer
}

// etagEntry is a cached GET answer, replayed when the board says 304.
type etagEntry struct {
	etag string
	body []byte
}

func pinnedHTTP(fp string) *http.Client {
	fp = strings.ToLower(fp)
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// Self-signed certificate; trust is the pin.
			InsecureSkipVerify: true,
			VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
				if fp == "" {
					return nil
				}
				if len(rawCerts) == 0 {
					return fmt.Errorf("%w: no certificate shown", ErrCertChanged)
				}
				sum := sha256.Sum256(rawCerts[0])
				if hex.EncodeToString(sum[:]) != fp {
					return fmt.Errorf("%w: fingerprint mismatch", ErrCertChanged)
				}
				return nil
			},
		},
		TLSHandshakeTimeout: 10 * time.Second,
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// NewClient returns a client pinned to fingerprint (empty accepts any).
func NewClient(base, deviceID, token, fingerprint string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), DeviceID: deviceID, Token: token,
		Fingerprint: fingerprint, hc: pinnedHTTP(fingerprint)}
}

// Close drops idle connections.
func (c *Client) Close() { c.hc.CloseIdleConnections() }

func (c *Client) do(ctx context.Context, method, path string, auth bool, in, out any) error {
	if auth && (c.Fingerprint == "" || !strings.HasPrefix(c.Base, "https://")) {
		// Never send the token over an unpinned or plaintext connection.
		return fmt.Errorf("%w: no pinned https connection", ErrCertChanged)
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+c.DeviceID+"."+c.Token)
	}
	var cached etagEntry
	if method == http.MethodGet && auth {
		c.mu.Lock()
		cached = c.etags[path]
		c.mu.Unlock()
		if cached.etag != "" {
			req.Header.Set("If-None-Match", cached.etag)
		}
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode == http.StatusNotModified && cached.etag != "" {
		data = cached.body
	} else if resp.StatusCode == http.StatusOK && method == http.MethodGet && auth {
		if et := resp.Header.Get("ETag"); et != "" {
			c.mu.Lock()
			if c.etags == nil {
				c.etags = map[string]etagEntry{}
			}
			c.etags[path] = etagEntry{etag: et, body: data}
			c.mu.Unlock()
		}
	}
	if resp.StatusCode == http.StatusNotModified && cached.etag != "" {
		resp.StatusCode = http.StatusOK
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e remoteapi.Error
		json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = http.StatusText(resp.StatusCode)
		}
		return &StatusError{Code: resp.StatusCode, Msg: e.Error}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

func compPath(id string) string { return "/api/v1/components/" + url.PathEscape(id) }

// Ping asks the board who it is; it needs no auth.
func (c *Client) Ping(ctx context.Context) (remoteapi.Ping, error) {
	var p remoteapi.Ping
	if err := c.do(ctx, http.MethodGet, "/api/v1/ping", false, nil, &p); err != nil {
		return p, err
	}
	if p.App != remoteapi.AppName {
		return p, fmt.Errorf("not a projectboard (app %q)", p.App)
	}
	return p, nil
}

func (c *Client) Board(ctx context.Context) (remoteapi.Board, error) {
	var b remoteapi.Board
	err := c.do(ctx, http.MethodGet, "/api/v1/board", true, nil, &b)
	return b, err
}

func (c *Client) Tasks(ctx context.Context, componentID string) ([]remoteapi.Task, error) {
	var t []remoteapi.Task
	err := c.do(ctx, http.MethodGet, compPath(componentID)+"/tasks", true, nil, &t)
	return t, err
}

func (c *Client) AddTask(ctx context.Context, componentID, text string) (remoteapi.Task, error) {
	var t remoteapi.Task
	err := c.do(ctx, http.MethodPost, compPath(componentID)+"/tasks", true, remoteapi.AddTaskRequest{Text: text}, &t)
	return t, err
}

func (c *Client) patch(ctx context.Context, componentID, taskID string, p remoteapi.PatchTaskRequest) error {
	return c.do(ctx, http.MethodPatch, compPath(componentID)+"/tasks/"+url.PathEscape(taskID), true, p, nil)
}

func (c *Client) EditTask(ctx context.Context, componentID, taskID, text string) error {
	return c.patch(ctx, componentID, taskID, remoteapi.PatchTaskRequest{Text: &text})
}

func (c *Client) SetDone(ctx context.Context, componentID, taskID string, done bool) error {
	return c.patch(ctx, componentID, taskID, remoteapi.PatchTaskRequest{Done: &done})
}

func (c *Client) DeleteTask(ctx context.Context, componentID, taskID string) error {
	return c.do(ctx, http.MethodDelete, compPath(componentID)+"/tasks/"+url.PathEscape(taskID), true, nil, nil)
}

func (c *Client) Options(ctx context.Context, componentID string, taskIDs []string) (remoteapi.Options, error) {
	q := url.Values{"component": {componentID}, "tasks": {strings.Join(taskIDs, ",")}}
	var o remoteapi.Options
	err := c.do(ctx, http.MethodGet, "/api/v1/agent/options?"+q.Encode(), true, nil, &o)
	return o, err
}

func (c *Client) Start(ctx context.Context, componentID string, req remoteapi.StartRequest) (remoteapi.StartResult, error) {
	var r remoteapi.StartResult
	err := c.do(ctx, http.MethodPost, compPath(componentID)+"/start", true, req, &r)
	return r, err
}

func (c *Client) Status(ctx context.Context) ([]remoteapi.Terminal, error) {
	var t []remoteapi.Terminal
	err := c.do(ctx, http.MethodGet, "/api/v1/status", true, nil, &t)
	return t, err
}

// Pair pairs with the board at addr (host:port or https:// URL).
func Pair(ctx context.Context, addr, deviceName, code string) (*Client, error) {
	base := strings.TrimRight(addr, "/")
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	probe := NewClient(base, "", "", "")
	_, err := probe.Ping(ctx)
	probe.Close()
	if err != nil {
		return nil, fmt.Errorf("%w at %s: %v", ErrNoAnswer, addr, err)
	}
	rc, err := remoteclient.Pair(ctx, base, deviceName, code)
	if err != nil {
		if errors.Is(err, remoteclient.ErrWrongCode) {
			return nil, ErrWrongCode
		}
		var se *remoteclient.StatusError
		if errors.As(err, &se) {
			return nil, &StatusError{Code: se.Code, Msg: se.Msg}
		}
		return nil, err
	}
	return NewClient(rc.BaseURL, rc.DeviceID, rc.Token, rc.Fingerprint), nil
}

// PairMessage turns a pairing or connection error into a plain message.
func PairMessage(err error, addr string) string {
	var se *StatusError
	switch {
	case errors.Is(err, ErrNoAnswer):
		return "Nothing answered at " + addr
	case errors.As(err, &se) && se.Code == http.StatusConflict:
		return "Another phone is pairing right now"
	case errors.As(err, &se) && se.Code == http.StatusForbidden:
		if strings.Contains(strings.ToLower(se.Msg), "too many") {
			return "Pairing was stopped on the desktop; start again there"
		}
		return "Pairing isn't open on the desktop"
	case errors.Is(err, ErrWrongCode):
		return "Wrong code, or something is intercepting the connection"
	case errors.Is(err, ErrCertChanged):
		return "The board's certificate changed. If you didn't expect that, don't trust this network. Pair again to trust the new one."
	}
	return err.Error()
}
