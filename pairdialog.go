package main

import (
	"errors"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// showPair opens the Pair a phone… dialog: it makes a fresh code, opens the
// pairing window and counts down. The window stays open exactly as long as
// the dialog does; closing it by any route (Cancel, Esc, the countdown
// running out) discards the code.
func (r *remoteServer) showPair() {
	u := r.u
	r.mu.Lock()
	running := r.url != ""
	r.mu.Unlock()
	if !running {
		newErrorDialog(errors.New("the remote API isn't running; turn it on and save the settings first"), u.win).Show()
		return
	}
	code, _, err := r.pair.open()
	if err != nil {
		newErrorDialog(err, u.win).Show()
		return
	}

	msg := widget.NewLabel("Enter this code on the phone:")
	msg.Alignment = fyne.TextAlignCenter
	big := widget.NewLabelWithStyle(formatPairCode(code), fyne.TextAlignCenter, fyne.TextStyle{Bold: true, Monospace: true})
	big.SizeName = theme.SizeNameHeadingText
	count := widget.NewLabel("")
	count.Alignment = fyne.TextAlignCenter
	count.Importance = widget.LowImportance
	who := widget.NewLabel("")
	who.Alignment = fyne.TextAlignCenter
	content := container.NewVBox(msg, big, who, count)

	d := dialog.NewCustomWithoutButtons("Pair a phone", content, u.win)
	cancel := newIconButton("Cancel", theme.CancelIcon(), d.Hide)
	d.SetButtons([]fyne.CanvasObject{cancel})
	done := make(chan struct{})
	d.SetOnClosed(func() {
		r.pair.close()
		big.SetText("") // the code doesn't linger in the widget
		close(done)
	})

	count.SetText("Expires in " + countdownText(r.pair.remaining()))
	d.Resize(u.bigDialogSize(fyne.NewSize(420, 0)))
	modals.showWithKeys(d, nil, nil)

	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if o, ok := r.pair.takeOutcome(); ok {
					switch {
					case o.Paired:
						fyne.Do(func() {
							msg.SetText("Paired " + o.Name)
							big.Hide()
							who.SetText("")
							count.SetText("")
							u.toast.show("Paired " + o.Name)
						})
						select {
						case <-done:
						case <-time.After(time.Second):
							fyne.Do(d.Hide)
						}
					case o.Stopped:
						fyne.Do(func() {
							msg.SetText("Too many wrong codes. Pairing stopped.")
							big.Hide()
							who.SetText("")
							count.SetText("")
							cancel.SetText("Close")
							cancel.Refresh()
						})
					}
					return
				}
				left := r.pair.remaining()
				pairing := ""
				if a := r.pair.pairing(); a != nil {
					pairing = a.name + " (" + a.addr + ") is pairing…"
				}
				fyne.Do(func() {
					who.SetText(pairing)
					if left <= 0 {
						d.Hide()
						return
					}
					count.SetText("Expires in " + countdownText(left))
				})
				if left <= 0 {
					return
				}
			}
		}
	}()
}
