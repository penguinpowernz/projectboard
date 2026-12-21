package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/mobile"
	"fyne.io/fyne/v2/widget"
)

// codeEntry is an entry that asks the phone for the number keyboard.
type codeEntry struct{ widget.Entry }

func newCodeEntry() *codeEntry {
	e := &codeEntry{}
	e.ExtendBaseWidget(e)
	e.SetPlaceHolder("6-digit code")
	e.Validator = validateCode
	return e
}

// Keyboard implements mobile.Keyboardable.
func (e *codeEntry) Keyboard() mobile.KeyboardType { return mobile.NumberKeyboard }

var codeRE = regexp.MustCompile(`^\d{6}$`)

// validateCode accepts six digits; spaces are ignored so "482 913" works.
func validateCode(s string) error {
	if !codeRE.MatchString(strings.Join(strings.Fields(s), "")) {
		return fmt.Errorf("the code is 6 digits")
	}
	return nil
}

const connectHint = "On the desktop, open Settings › Remote API › Pair a phone…"

// connectForm is the Connect screen's widgets, kept together for tests.
type connectForm struct {
	addr, name *widget.Entry
	code       *codeEntry
	pair       *widget.Button
	notice     *widget.Label
	busy       *widget.ProgressBarInfinite
}

// showConnect shows the Connect screen as the only page. notice says why the
// user is back here (a removed phone, a changed certificate) and is empty on
// a first run. The address and the phone's name stay filled in from the last
// time.
func (u *App) showConnect(notice string) {
	f := u.newConnectForm(notice)
	u.connect = f
	u.setRoot(ScreenConnect, "Connect", container.NewVScroll(container.NewPadded(container.NewVBox(
		f.notice,
		widget.NewLabel(connectHint),
		widget.NewForm(
			widget.NewFormItem("Address", f.addr),
			widget.NewFormItem("Phone name", f.name),
			widget.NewFormItem("Code", f.code),
		),
		f.pair,
		f.busy,
	))))
}

func (u *App) newConnectForm(notice string) *connectForm {
	p := u.app.Preferences()
	f := &connectForm{
		addr:   widget.NewEntry(),
		name:   widget.NewEntry(),
		code:   newCodeEntry(),
		notice: widget.NewLabel(notice),
		busy:   widget.NewProgressBarInfinite(),
	}
	f.addr.SetPlaceHolder("host:port, e.g. 100.64.0.5:8765")
	f.addr.SetText(strings.TrimPrefix(p.String(prefServer), "https://"))
	f.name.SetPlaceHolder("What the desktop should call this phone")
	f.name.SetText(p.String(prefDeviceName))
	f.notice.Wrapping = fyne.TextWrapWord
	f.notice.Importance = widget.WarningImportance
	if notice == "" {
		f.notice.Hide()
	}
	f.busy.Hide()
	f.pair = widget.NewButton("Pair", func() { u.doPair(f) })
	f.pair.Importance = widget.HighImportance
	update := func(string) { f.refresh() }
	f.addr.OnChanged, f.name.OnChanged, f.code.OnChanged = update, update, update
	f.refresh()
	return f
}

// refresh enables Pair only when all three entries are usable.
func (f *connectForm) refresh() {
	ok := strings.TrimSpace(f.addr.Text) != "" && strings.TrimSpace(f.name.Text) != "" &&
		validateCode(f.code.Text) == nil
	if ok {
		f.pair.Enable()
	} else {
		f.pair.Disable()
	}
}

func (f *connectForm) setBusy(b bool) {
	if b {
		f.pair.Disable()
		f.busy.Show()
		f.busy.Start()
	} else {
		f.busy.Stop()
		f.busy.Hide()
		f.refresh()
	}
}

// doPair pairs off the UI thread. Failures become a dialog with a plain
// message; success saves the pairing and opens Components.
func (u *App) doPair(f *connectForm) {
	addr := strings.TrimSpace(f.addr.Text)
	name := strings.TrimSpace(f.name.Text)
	code := strings.Join(strings.Fields(f.code.Text), "")
	u.app.Preferences().SetString(prefDeviceName, name)
	f.setBusy(true)
	call(u, func(ctx context.Context) (pairResult, error) {
		ctx, cancel := context.WithTimeout(ctx, 20e9)
		defer cancel()
		api, creds, err := u.pair(ctx, addr, name, code)
		return pairResult{api, creds}, err
	}, func(r pairResult, err error) {
		f.setBusy(false)
		if err != nil {
			f.code.SetText("")
			dialog.ShowInformation("Couldn't pair", PairMessage(err, addr), u.win)
			return
		}
		u.saveCreds(r.creds)
		u.api = r.api
		u.showComponents()
	})
}

type pairResult struct {
	api   API
	creds Creds
}
