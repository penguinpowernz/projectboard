// Command phoneapp is the Fyne mobile app that manages a component's agent
// tasks over the board's remote HTTP API. Run on a desktop with
// `go run .` (phone-shaped window) or package for Android with `fyne package`.
package main

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// Preference keys. The device id, token and pinned fingerprint are kept in
// app.Preferences(), which is plain app storage: there is no keystore. That is
// a known limit; if a phone is lost, Revoke it in the desktop's
// Settings › Remote API and its token stops working at once.
const (
	prefServer      = "server"
	prefDeviceName  = "device_name"
	prefDeviceID    = "device_id"
	prefToken       = "token"
	prefFingerprint = "fingerprint"
)

// Messages shown on the Connect screen when a stored pairing stops working.
const (
	msgRemoved = "This phone was removed from the board. Pair it again to reconnect."
)

// API is what the screens need from the board. *Client implements it; tests
// use a fake.
type API interface {
	Ping(ctx context.Context) (remoteapi.Ping, error)
	Board(ctx context.Context) (remoteapi.Board, error)
	Tasks(ctx context.Context, componentID string) ([]remoteapi.Task, error)
	AddTask(ctx context.Context, componentID, text string) (remoteapi.Task, error)
	EditTask(ctx context.Context, componentID, taskID, text string) error
	SetDone(ctx context.Context, componentID, taskID string, done bool) error
	DeleteTask(ctx context.Context, componentID, taskID string) error
	Options(ctx context.Context, componentID string, taskIDs []string) (remoteapi.Options, error)
	Start(ctx context.Context, componentID string, req remoteapi.StartRequest) (remoteapi.StartResult, error)
	Status(ctx context.Context) ([]remoteapi.Terminal, error)
}

// Creds is what pairing hands back and what is stored in preferences.
type Creds struct {
	Base, DeviceID, Token, Fingerprint string
}

// Screen names, reported through App.Screen for tests.
const (
	ScreenConnect    = "connect"
	ScreenComponents = "components"
)

// App is the phone app's state: the stored pairing, the live client and the
// page stack.
type App struct {
	app fyne.App
	win fyne.Window
	nav *container.Navigation

	api API

	// Replaceable for tests.
	newAPI func(Creds) API
	notify func(*fyne.Notification) // fyne.CurrentApp().SendNotification
	pair   func(ctx context.Context, addr, name, code string) (API, Creds, error)

	screen      atomic.Value // string; the root screen showing
	pages       []*page      // page stack, root first; the last one is shown
	fg          atomic.Bool  // app is in the foreground
	tickOn      sync.Once
	bars        []*pollBar
	lastState   map[string]string // terminal session -> state at the last poll; nil before the first
	pollSeq     uint64            // status polls started (UI thread)
	pollApplied uint64            // newest status poll whose answer was used
	tasksScr    *tasksScreen      // the Tasks screen last shown, for the start banner
	connect     *connectForm      // the Connect screen showing, for tests
}

// newApp wires an App to a window and shows Connect or, when a pairing is
// stored, Components.
func newApp(a fyne.App, w fyne.Window) *App {
	u := &App{app: a, win: w}
	u.fg.Store(true)
	a.Lifecycle().SetOnEnteredForeground(func() { u.fg.Store(true); u.pollNow() })
	a.Lifecycle().SetOnExitedForeground(func() { u.fg.Store(false) })
	u.notify = func(n *fyne.Notification) { fyne.CurrentApp().SendNotification(n) }
	u.newAPI = func(c Creds) API { return NewClient(c.Base, c.DeviceID, c.Token, c.Fingerprint) }
	u.pair = func(ctx context.Context, addr, name, code string) (API, Creds, error) {
		c, err := Pair(ctx, addr, name, code)
		if err != nil {
			return nil, Creds{}, err
		}
		return c, Creds{Base: c.Base, DeviceID: c.DeviceID, Token: c.Token, Fingerprint: c.Fingerprint}, nil
	}
	return u
}

// Screen is the name of the root screen showing (ScreenConnect, ...).
func (u *App) Screen() string {
	s, _ := u.screen.Load().(string)
	return s
}

// start skips Connect when a pairing is stored.
func (u *App) start() {
	if c, ok := u.loadCreds(); ok {
		u.api = u.newAPI(c)
		u.showComponents()
		return
	}
	u.showConnect("")
}

func (u *App) loadCreds() (Creds, bool) {
	p := u.app.Preferences()
	c := Creds{
		Base:        p.String(prefServer),
		DeviceID:    p.String(prefDeviceID),
		Token:       p.String(prefToken),
		Fingerprint: p.String(prefFingerprint),
	}
	return c, c.Base != "" && c.DeviceID != "" && c.Token != "" && c.Fingerprint != ""
}

func (u *App) saveCreds(c Creds) {
	p := u.app.Preferences()
	p.SetString(prefServer, c.Base)
	p.SetString(prefDeviceID, c.DeviceID)
	p.SetString(prefToken, c.Token)
	p.SetString(prefFingerprint, c.Fingerprint)
}

// forgetCreds drops the credentials but keeps the address and the phone's
// name, so Pair again has them filled in.
func (u *App) forgetCreds() {
	u.lastState = nil
	p := u.app.Preferences()
	p.SetString(prefDeviceID, "")
	p.SetString(prefToken, "")
	p.SetString(prefFingerprint, "")
}

// setRoot replaces the whole page stack with one root page.
func (u *App) setRoot(name, title string, obj fyne.CanvasObject) {
	u.screen.Store(name)
	u.bars = nil
	u.pages = nil
	u.nav = container.NewNavigationWithTitle(obj, title)
	u.win.SetContent(u.nav)
}

// authFailure maps the errors that mean the stored pairing is no good to the
// message Connect shows.
func authFailure(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrUnauthorized):
		return msgRemoved, true
	case errors.Is(err, ErrCertChanged):
		return PairMessage(err, ""), true
	}
	return "", false
}

// call runs f off the UI thread and hands its result to then through
// fyne.Do. A changed certificate or a 401 never reaches then: the stored
// pairing is dropped and Connect comes back with the reason.
func call[T any](u *App, f func(ctx context.Context) (T, error), then func(T, error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		v, err := f(ctx)
		fyne.Do(func() {
			if msg, bad := authFailure(err); bad {
				u.forgetCreds()
				u.api = nil
				u.showConnect(msg)
				return
			}
			then(v, err)
		})
	}()
}

// pollBar is the strip under the toolbar that says the board can't be
// reached while polling keeps retrying.
type pollBar struct {
	*fyne.Container
	label *widget.Label
}

// newPollBar returns a bar for one page. Pages put it above their content.
func (u *App) newPollBar() *pollBar {
	l := widget.NewLabel("Can't reach the board: retrying…")
	l.Importance = widget.WarningImportance
	l.Alignment = fyne.TextAlignCenter
	b := &pollBar{Container: container.NewStack(l), label: l}
	b.Hide()
	u.bars = append(u.bars, b)
	return b
}

// pollResult shows or clears the bar after a poll. Auth failures are handled
// by call; any other error is a plain "can't reach" retry.
func (u *App) pollResult(err error) {
	for _, b := range u.bars {
		if err != nil {
			b.Show()
		} else {
			b.Hide()
		}
	}
}

// pollEvery is how often the shown page refreshes while the app is in the
// foreground.
const pollEvery = 3 * time.Second

// page is one entry of the page stack. Refresh, when set, re-fetches what
// the page shows; it runs on the UI thread and must not block.
type page struct {
	Refresh    func()
	statusPage bool // Refresh already polls the terminals
}

// setRootPage is setRoot for a root page that polls.
func (u *App) setRootPage(name, title string, obj fyne.CanvasObject, pg *page) {
	u.setRoot(name, title, obj)
	u.pages = []*page{pg}
	u.startTicker()
}

// push shows obj on top of the stack. The page below stops polling until
// back comes to it again.
func (u *App) push(title string, obj fyne.CanvasObject, pg *page) {
	if len(u.pages) == 0 {
		u.pages = []*page{{}}
	}
	u.pages = append(u.pages, pg)
	u.nav.PushWithTitle(obj, title)
}

// pop goes back one page and refreshes the one revealed.
func (u *App) pop() {
	if len(u.pages) <= 1 || u.nav.Back() == nil {
		return
	}
	u.pages = u.pages[:len(u.pages)-1]
	u.pollNow()
}

// pollNow refreshes the shown page once, if the app is in the foreground.
func (u *App) pollNow() {
	if !u.fg.Load() || len(u.pages) == 0 {
		return
	}
	p := u.pages[len(u.pages)-1]
	if p != nil && p.Refresh != nil {
		p.Refresh()
	}
	if p == nil || !p.statusPage {
		u.pollStatus(nil) // keeps notifications flowing from any screen
	}
}

// startTicker starts the one 3 s poll loop. It only refreshes the page on
// top, and nothing while the app is in the background.
func (u *App) startTicker() {
	u.tickOn.Do(func() {
		go func() {
			for range time.Tick(pollEvery) {
				fyne.Do(u.pollNow)
			}
		}()
	})
}

func main() {
	a := app.NewWithID("io.github.penguinpowernz.projectboard.phone")
	w := a.NewWindow("Projectboard")
	if !fyne.CurrentDevice().IsMobile() {
		w.Resize(fyne.NewSize(390, 780)) // phone-shaped window for desktop runs
	}
	newApp(a, w).start()
	w.ShowAndRun()
}
