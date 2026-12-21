package main

import (
	"fmt"

	"fyne.io/fyne/v2/dialog"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// showPreflight is a stub; the start screen replaces this file.
func (u *App) showPreflight(c remoteapi.Component, taskIDs []string) {
	dialog.ShowInformation("Send to Claude", fmt.Sprintf("%d task(s) — the start screen comes in the next phase", len(taskIDs)), u.win)
}
