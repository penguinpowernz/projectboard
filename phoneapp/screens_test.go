package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// fakeAPI answers every call with err, or an empty board when err is nil.
type fakeAPI struct{ err error }

func (f fakeAPI) Ping(context.Context) (remoteapi.Ping, error) { return remoteapi.Ping{}, f.err }
func (f fakeAPI) Board(context.Context) (remoteapi.Board, error) {
	return remoteapi.Board{Components: []remoteapi.Component{{ID: "c1", Name: "alpha"}}}, f.err
}
func (f fakeAPI) Tasks(context.Context, string) ([]remoteapi.Task, error) { return nil, f.err }
func (f fakeAPI) AddTask(context.Context, string, string) (remoteapi.Task, error) {
	return remoteapi.Task{}, f.err
}
func (f fakeAPI) EditTask(context.Context, string, string, string) error { return f.err }
func (f fakeAPI) SetDone(context.Context, string, string, bool) error    { return f.err }
func (f fakeAPI) DeleteTask(context.Context, string, string) error       { return f.err }
func (f fakeAPI) Options(context.Context, string, []string) (remoteapi.Options, error) {
	return remoteapi.Options{}, f.err
}
func (f fakeAPI) Start(context.Context, string, remoteapi.StartRequest) (remoteapi.StartResult, error) {
	return remoteapi.StartResult{}, f.err
}
func (f fakeAPI) Status(context.Context) ([]remoteapi.Terminal, error) { return nil, f.err }

func newTestApp(t *testing.T, api API) *App {
	t.Helper()
	a := test.NewApp()
	w := test.NewWindow(nil)
	t.Cleanup(w.Close)
	u := newApp(a, w)
	u.newAPI = func(Creds) API { return api }
	return u
}

func storePairing(u *App) {
	p := u.app.Preferences()
	p.SetString(prefServer, "https://10.0.0.2:8765")
	p.SetString(prefDeviceName, "Pixel")
	p.SetString(prefDeviceID, "dev1")
	p.SetString(prefToken, "tok")
	p.SetString(prefFingerprint, "abc")
}

func waitScreen(t *testing.T, u *App, want string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if u.Screen() == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("screen = %q, want %q", u.Screen(), want)
}

func TestFirstLaunchShowsConnect(t *testing.T) {
	u := newTestApp(t, fakeAPI{})
	u.start()
	if u.Screen() != ScreenConnect {
		t.Fatalf("screen = %q", u.Screen())
	}
	if u.connect.notice.Visible() {
		t.Error("no notice expected on first launch")
	}
	if !u.connect.pair.Disabled() {
		t.Error("Pair should be disabled until the form is filled")
	}
}

func TestStoredPairingSkipsConnect(t *testing.T) {
	u := newTestApp(t, fakeAPI{})
	storePairing(u)
	u.start()
	waitScreen(t, u, ScreenComponents)
}

func TestBadPairingGoesBackToConnect(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"changed fingerprint", fmt.Errorf("Get x: %w", ErrCertChanged), PairMessage(ErrCertChanged, "")},
		{"401", fmt.Errorf("Get x: %w", ErrUnauthorized), "This phone was removed from the board. Pair it again to reconnect."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			u := newTestApp(t, fakeAPI{err: tc.err})
			storePairing(u)
			u.start()
			// Components starts first, then the failing call sends us back.
			waitScreen(t, u, ScreenConnect)
			f := u.connect
			if f.notice.Text != tc.want || !f.notice.Visible() {
				t.Errorf("notice = %q (visible %v), want %q", f.notice.Text, f.notice.Visible(), tc.want)
			}
			if f.addr.Text != "10.0.0.2:8765" || f.name.Text != "Pixel" {
				t.Errorf("address/name not kept: %q %q", f.addr.Text, f.name.Text)
			}
			p := u.app.Preferences()
			if p.String(prefToken) != "" || p.String(prefDeviceID) != "" || p.String(prefFingerprint) != "" {
				t.Error("credentials should be forgotten")
			}
			if p.String(prefServer) == "" {
				t.Error("address should be kept")
			}
			if _, ok := u.loadCreds(); ok {
				t.Error("next launch must not skip Connect")
			}
		})
	}
}

func TestOtherErrorDoesNotLeaveComponents(t *testing.T) {
	u := newTestApp(t, fakeAPI{err: errors.New("boom")})
	storePairing(u)
	u.start()
	time.Sleep(100 * time.Millisecond)
	if u.Screen() != ScreenComponents {
		t.Fatalf("screen = %q", u.Screen())
	}
}

func TestPairSuccessSavesAndOpensComponents(t *testing.T) {
	u := newTestApp(t, fakeAPI{})
	u.pair = func(_ context.Context, addr, name, code string) (API, Creds, error) {
		if addr != "10.0.0.2:8765" || name != "Pixel" || code != "482913" {
			return nil, Creds{}, fmt.Errorf("got %q %q %q", addr, name, code)
		}
		return fakeAPI{}, Creds{Base: "https://" + addr, DeviceID: "d", Token: "t", Fingerprint: "f"}, nil
	}
	u.start()
	f := u.connect
	f.addr.SetText("10.0.0.2:8765")
	f.name.SetText("Pixel")
	f.code.SetText("482 913")
	if f.pair.Disabled() {
		t.Fatal("Pair should be enabled")
	}
	test.Tap(f.pair)
	waitScreen(t, u, ScreenComponents)
	c, ok := u.loadCreds()
	if !ok || c.DeviceID != "d" || c.Token != "t" || c.Fingerprint != "f" {
		t.Errorf("creds = %+v", c)
	}
	if got := u.app.Preferences().String(prefDeviceName); got != "Pixel" {
		t.Errorf("name = %q", got)
	}
}

func TestPairFailureStaysOnConnect(t *testing.T) {
	u := newTestApp(t, fakeAPI{})
	u.pair = func(context.Context, string, string, string) (API, Creds, error) {
		return nil, Creds{}, ErrWrongCode
	}
	u.start()
	f := u.connect
	f.addr.SetText("h:1")
	f.name.SetText("P")
	f.code.SetText("123456")
	test.Tap(f.pair)
	time.Sleep(100 * time.Millisecond)
	if u.Screen() != ScreenConnect {
		t.Fatalf("screen = %q", u.Screen())
	}
	if _, ok := u.loadCreds(); ok {
		t.Error("nothing should be stored")
	}
}

func TestValidateCode(t *testing.T) {
	for s, ok := range map[string]bool{"482913": true, "482 913": true, "48291": false, "4829133": false, "48291a": false, "": false} {
		if (validateCode(s) == nil) != ok {
			t.Errorf("validateCode(%q) ok=%v", s, !ok)
		}
	}
}
