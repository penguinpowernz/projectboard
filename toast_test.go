package main

import (
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// TestFolderCreateToasts checks that creating a component from the folders
// page keeps the folders page up and shows a toast instead.
func TestFolderCreateToasts(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	u := newUI(a, b)
	u.setView(viewFolders)
	dir := t.TempDir()
	for _, act := range u.folderKeyActions(dir) {
		if act.key == 'n' {
			act.run()
		}
	}
	if !u.hasComponentAt(dir) {
		t.Fatal("component not created")
	}
	if u.view != viewFolders {
		t.Errorf("view = %q, want folders", u.view)
	}
	if !u.toast.card.Visible() {
		t.Error("toast not shown")
	}
	if want := "Created component " + filepath.Base(dir); u.toast.msg.Text != want {
		t.Errorf("toast says %q, want %q", u.toast.msg.Text, want)
	}

	// Laid out bottom-centre within the window.
	u.toast.layer.Resize(fyne.NewSize(800, 600))
	pos, size := u.toast.card.Position(), u.toast.card.Size()
	if pos.X <= 0 || pos.X+size.Width >= 800 || pos.Y+size.Height >= 600 || pos.Y < 300 {
		t.Errorf("toast at %v size %v, want bottom-centre", pos, size)
	}

	var nilToast *toaster
	nilToast.show("no panic") // nil-safe
}
