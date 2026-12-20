// Package remoteclient is the phone's Go-only client for the board's remote
// API. It has no Fyne imports.
package remoteclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"filippo.io/cpace"

	"github.com/penguinpowernz/projectboard/pairing"
	"github.com/penguinpowernz/projectboard/remoteapi"
)

// Client talks to one paired desktop. Every connection it makes must present
// the pinned certificate.
type Client struct {
	BaseURL     string // https://host:port
	DeviceID    string
	Token       string
	Fingerprint string // lowercase hex SHA-256 of the desktop's leaf certificate
	HTTP        *http.Client
}

// Authorization is the value for the Authorization header.
func (c *Client) Authorization() string { return "Bearer " + c.DeviceID + "." + c.Token }

// NewClient returns a client that only talks to a server whose certificate
// has the given fingerprint.
func NewClient(baseURL, deviceID, token, fingerprint string) *Client {
	return &Client{BaseURL: baseURL, DeviceID: deviceID, Token: token,
		Fingerprint: fingerprint, HTTP: pinnedHTTP(&pin{fp: fingerprint})}
}

// pin records the fingerprint of the first certificate shown (when fp is
// empty) and requires every later connection to show the same one.
type pin struct {
	mu sync.Mutex
	fp string
}

func (p *pin) verify(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("remoteclient: server showed no certificate")
	}
	sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
	got := hex.EncodeToString(sum[:])
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fp == "" {
		p.fp = got
		return nil
	}
	if got != p.fp {
		return errors.New("remoteclient: server certificate does not match the pinned fingerprint")
	}
	return nil
}

func (p *pin) get() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fp
}

func pinnedHTTP(p *pin) *http.Client {
	return &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			// The certificate is self-signed; trust is the pin, checked below.
			InsecureSkipVerify: true,
			VerifyConnection:   p.verify,
		},
		TLSHandshakeTimeout: 10 * time.Second,
	}}
}

func postJSON(ctx context.Context, hc *http.Client, url string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e remoteapi.Error
		json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return &StatusError{Code: resp.StatusCode, Msg: e.Error}
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(out)
}

// StatusError is a non-200 answer from the desktop.
type StatusError struct {
	Code int
	Msg  string
}

func (e *StatusError) Error() string { return fmt.Sprintf("desktop answered %d: %s", e.Code, e.Msg) }

// ErrWrongCode is returned when the desktop's proof doesn't verify, which
// means the code was wrong or a different certificate was in the way.
var ErrWrongCode = errors.New("wrong code, or this isn't the desktop you meant to pair with")

// Pair pairs this phone with the desktop at addr (host:port, or a full
// https:// URL) using the 6-digit code shown there. It records the
// certificate the server presents, runs the PAKE with the code bound to that
// certificate's fingerprint, checks the desktop's MAC, opens the token and
// returns a client pinned to that fingerprint. A man in the middle presents a
// different certificate, so the two ends derive different keys and this fails
// like a wrong code.
func Pair(ctx context.Context, addr, deviceName, code string) (*Client, error) {
	code = strings.Join(strings.Fields(code), "")
	if code == "" {
		return nil, errors.New("remoteclient: no code")
	}
	base := strings.TrimRight(addr, "/")
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	p := &pin{}
	hc := pinnedHTTP(p)
	defer hc.CloseIdleConnections()

	// Record the certificate first so the PAKE can be bound to it.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/ping", nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	resp.Body.Close()
	fp := p.get()
	if fp == "" {
		return nil, errors.New("remoteclient: could not read the server certificate")
	}

	msgA, st, err := cpace.Start(code, pairing.Context(pairing.AssociatedData(fp)))
	if err != nil {
		return nil, err
	}
	var pr remoteapi.PairResponse
	if err := postJSON(ctx, hc, base+"/api/v1/pair", remoteapi.PairRequest{Name: deviceName, Msg: msgA}, &pr); err != nil {
		return nil, err
	}
	key, err := st.Finish(pr.Msg)
	if err != nil {
		return nil, ErrWrongCode
	}
	var cr remoteapi.PairConfirmResponse
	err = postJSON(ctx, hc, base+"/api/v1/pair/"+pr.PairID+"/confirm",
		remoteapi.PairConfirmRequest{MAC: pairing.MAC(key, "phone")}, &cr)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusForbidden && strings.Contains(se.Msg, "wrong code") {
		return nil, ErrWrongCode
	} else if err != nil {
		return nil, err
	}
	if !pairing.CheckMAC(key, "desktop", cr.MAC) {
		return nil, ErrWrongCode
	}
	tok, err := pairing.OpenToken(key, cr.Token)
	if err != nil {
		return nil, ErrWrongCode
	}
	if cr.DeviceID == "" || len(tok) == 0 {
		return nil, errors.New("remoteclient: desktop sent no credentials")
	}
	return &Client{BaseURL: base, DeviceID: cr.DeviceID, Token: string(tok), Fingerprint: fp,
		HTTP: pinnedHTTP(&pin{fp: fp})}, nil
}
