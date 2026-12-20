package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// remoteHooks is what the settings page asks of the remote API server. The
// server fills them in; any left nil read as "not available yet".
type remoteHooks struct {
	// ListenURL is the URL the API is serving on, or "" while it isn't.
	ListenURL func() string
	// ListenErr is why the API failed to listen, or nil.
	ListenErr func() error
	// Pair starts pairing a phone.
	Pair func()
	// Apply restarts the server to match new settings.
	Apply func(RemoteAPISettings)
}

// apply makes the server match s, live: no restart of the board is needed.
func (h remoteHooks) apply(s RemoteAPISettings) {
	if h.Apply != nil {
		h.Apply(s)
	}
}

// remoteStatusText is the Remote API status line: what the server is doing
// and whether that is an error (shown in red).
func remoteStatusText(enabled bool, url string, listenErr error) (text string, isErr bool) {
	switch {
	case listenErr != nil:
		return listenErr.Error(), true
	case !enabled || url == "":
		return "Off", false
	}
	return "Listening on " + url, false
}

// remoteDeviceInfo describes a paired phone for its row: name, when it was
// paired, and when and from where it was last seen.
func remoteDeviceInfo(d RemoteDevice) string {
	name := d.Name
	if name == "" {
		name = "(unnamed)"
	}
	seen := "never seen"
	if !d.LastSeen.IsZero() {
		seen = "last seen " + d.LastSeen.Local().Format("2006-01-02 15:04")
		if d.LastAddr != "" {
			seen += " from " + d.LastAddr
		}
	}
	return fmt.Sprintf("%s · paired %s · %s", name, d.PairedAt.Local().Format("2006-01-02"), seen)
}

// remoteDevices copies the paired phones, taking the lock the server holds
// when it records a device being seen.
func (b *Board) remoteDevices() []RemoteDevice {
	b.seenMu.Lock()
	defer b.seenMu.Unlock()
	out := make([]RemoteDevice, 0, len(b.Settings.RemoteAPI.Devices))
	for _, d := range b.Settings.RemoteAPI.Devices {
		out = append(out, *d)
	}
	return out
}

// revokeRemoteDevice unpairs the device with id, reporting whether it was
// there. Its token stops working at once.
func (b *Board) revokeRemoteDevice(id string) bool {
	b.seenMu.Lock()
	defer b.seenMu.Unlock()
	ds := b.Settings.RemoteAPI.Devices
	for i, d := range ds {
		if d.ID == id {
			b.Settings.RemoteAPI.Devices = append(ds[:i:i], ds[i+1:]...)
			return true
		}
	}
	return false
}

// remoteSettingsItems builds the settings page's Remote API group: the
// enable check, listen address, pairing button, paired phones and status.
// save stores the edited fields in the settings; revoking a phone applies
// at once, since it is a security action rather than a preference.
func (u *ui) remoteSettingsItems() (items []*widget.FormItem, save func()) {
	ra := &u.board.Settings.RemoteAPI

	enabledC := widget.NewCheck("Serve the phone app API", nil)
	enabledC.SetChecked(ra.Enabled)
	addrE := newEscEntry()
	addrE.SetText(ra.Addr)
	addrE.SetPlaceHolder(defaultRemoteAddr)
	pairB := newButton("Pair a phone…", func() {
		if u.remote.Pair != nil {
			u.remote.Pair()
		}
	})
	setPairEnabled := func(on bool) {
		if on {
			pairB.Enable()
		} else {
			pairB.Disable()
		}
	}
	setPairEnabled(ra.Enabled)
	enabledC.OnChanged = setPairEnabled

	status := canvas.NewText("", theme.Color(theme.ColorNameForeground))
	status.TextSize = theme.TextSize()
	var url string
	var err error
	if u.remote.ListenURL != nil {
		url = u.remote.ListenURL()
	}
	if u.remote.ListenErr != nil {
		err = u.remote.ListenErr()
	}
	text, isErr := remoteStatusText(ra.Enabled, url, err)
	status.Text = text
	if isErr {
		status.Color = theme.Color(theme.ColorNameError)
	}

	phones := container.NewVBox()
	var rebuild func()
	rebuild = func() {
		var rows []fyne.CanvasObject
		for _, d := range u.board.remoteDevices() {
			id := d.ID
			info := widget.NewLabel(remoteDeviceInfo(d))
			info.Wrapping = fyne.TextWrapWord
			var revoke *kbButton
			armed := false
			revoke = newButton("Revoke", func() {
				if !armed {
					armed = true
					revoke.Importance = widget.DangerImportance
					revoke.SetText(armText)
					return
				}
				if u.board.revokeRemoteDevice(id) {
					u.save()
				}
				rebuild()
			})
			rows = append(rows, container.NewBorder(nil, nil, nil, revoke, info))
		}
		if len(rows) == 0 {
			none := widget.NewLabel("No phones paired.")
			none.Importance = widget.LowImportance
			rows = append(rows, none)
		}
		phones.Objects = rows
		phones.Refresh()
	}
	rebuild()

	items = []*widget.FormItem{
		widget.NewFormItem("Remote API", enabledC),
		widget.NewFormItem("Listen address", addrE),
		widget.NewFormItem("", pairB),
		widget.NewFormItem("Paired phones", phones),
		widget.NewFormItem("Status", status),
	}
	save = func() {
		ra.Enabled = enabledC.Checked
		ra.Addr = strings.TrimSpace(addrE.Text)
	}
	return items, save
}
