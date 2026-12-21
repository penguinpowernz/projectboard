package main

import (
	"context"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// showComponents shows the Components page as the root. Phase 8 builds the
// full browser; for now it lists names so pairing has somewhere to land and
// a lost pairing is noticed on first use.
func (u *App) showComponents() {
	bar := u.newPollBar()
	var comps []remoteapi.Component
	list := widget.NewList(
		func() int { return len(comps) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) { o.(*widget.Label).SetText(comps[i].Name) },
	)
	u.setRoot(ScreenComponents, "Components", container.NewBorder(bar, nil, nil, nil, list))
	call(u, func(ctx context.Context) (remoteapi.Board, error) {
		return u.api.Board(ctx)
	}, func(b remoteapi.Board, err error) {
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		comps = b.Components
		list.Refresh()
	})
}
