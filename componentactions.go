package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// componentActions offers what can be done with a component, e.g. after
// double-clicking it on the graph page.
//
// Commands go through runCommand, which hands the path to the configured
// command line in $COMP_PATH/$PWD rather than splicing it into the shell
// string, so odd characters in a path can't inject shell code.
func (u *ui) componentActions(c *Component) {
	var d *dialog.CustomDialog
	act := func(f func()) func() {
		return func() {
			d.Hide()
			f()
		}
	}
	cmdButton := func(label string, icon fyne.Resource, cmd string) *widget.Button {
		b := widget.NewButtonWithIcon(label, icon, act(func() { u.run(cmd, c) }))
		if strings.TrimSpace(cmd) == "" {
			b.Disable()
		}
		return b
	}

	edit := widget.NewButtonWithIcon("Edit…", theme.DocumentCreateIcon(), act(func() { u.componentDialog(c) }))
	copyPath := widget.NewButtonWithIcon("Copy path", theme.ContentCopyIcon(), act(func() {
		u.app.Clipboard().SetContent(c.Path)
	}))
	buttons := container.NewVBox(
		cmdButton("Open terminal", theme.ComputerIcon(), u.board.TerminalCmd(c)),
		cmdButton("Open folder", theme.FolderOpenIcon(), u.board.FilesCmd(c)),
		cmdButton(openInLabel(u.board.CustomLabel(c)), theme.MediaPlayIcon(), u.board.CustomCmd(c)),
		widget.NewSeparator(),
		edit,
		copyPath,
	)

	title := c.Name
	if strings.TrimSpace(title) == "" {
		title = "Component"
	}
	d = dialog.NewCustom(title, "Close", container.NewVBox(NewPathLabel(tildePath(c.Path)), buttons), u.win)
	closeOnEscape(u.win, d)
	d.Resize(u.bigDialogSize(fyne.NewSize(520, 0)))
	d.Show()
}

// openInLabel turns a custom command label into a button caption,
// e.g. "Editor" -> "Open in editor", "VS Code" -> "Open in VS Code".
func openInLabel(label string) string {
	l := strings.TrimSpace(label)
	switch {
	case l == "" || strings.EqualFold(l, "editor"):
		return "Open in editor"
	case strings.EqualFold(l, "custom"):
		return "Run custom command"
	}
	return "Open in " + l
}

// closeOnEscape makes Escape hide d while it is showing (as long as no
// widget inside it has keyboard focus: the dialog gets its own focus
// manager, so nothing does until the user tabs to a button), restoring the window's previous
// key handler once it closes. Call before d.Show(); it replaces any
// OnClosed callback.
func closeOnEscape(win fyne.Window, d dialog.Dialog) {
	cv := win.Canvas()
	prev := cv.OnTypedKey()
	cv.SetOnTypedKey(func(k *fyne.KeyEvent) {
		if k.Name == fyne.KeyEscape {
			d.Hide()
			return
		}
		if prev != nil {
			prev(k)
		}
	})
	d.SetOnClosed(func() { cv.SetOnTypedKey(prev) })
}
