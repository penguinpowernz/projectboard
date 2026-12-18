package main

import (
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// TestAgentPickerSelectedTaskWraps checks that the agent task picker shows
// the selected task's whole text, word-wrapped onto as many lines as it
// needs, while the other rows stay one truncated line.
func TestAgentPickerSelectedTaskWraps(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	long := strings.Repeat("a long agent task that goes on and on ", 8) + "\nwith a second line"
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "one", Path: t.TempDir()}},
	}
	b.EnsureContext("c:c1").AgentTasks = []*ContextItem{
		{ID: "t1", Text: long},
		{ID: "t2", Text: "short"},
	}
	u := newUI(a, b)
	u.win.Resize(fyne.NewSize(1000, 800))
	u.agentTaskPicker(b.Components[0])
	defer func() {
		for modals.closeTop() {
		}
	}()
	e, ok := u.win.Canvas().Focused().(*switcherEntry)
	if !ok {
		t.Fatalf("focus on %T, want the picker's filter", u.win.Canvas().Focused())
	}

	// label finds the row label showing text starting with prefix.
	label := func(prefix string) *widget.Label {
		var found *widget.Label
		for _, o := range u.win.Canvas().Overlays().List() {
			walkObjects(t, o, func(o fyne.CanvasObject) {
				if l, ok := o.(*widget.Label); ok && o.Visible() && strings.HasPrefix(l.Text, prefix) {
					found = l
				}
			})
		}
		if found == nil {
			t.Fatalf("no row label starting %q", prefix)
		}
		return found
	}
	oneH := label("short").Size().Height

	l := label("a long")
	if l.Text != strings.TrimSpace(long) || l.Wrapping != fyne.TextWrapWord || l.Truncation != fyne.TextTruncateOff {
		t.Fatalf("selected row: text %q, wrapping %v, truncation %v", l.Text, l.Wrapping, l.Truncation)
	}
	if h := l.Size().Height; h < 3*oneH {
		t.Fatalf("selected row %v high, want several lines (one is %v)", h, oneH)
	}

	// Selecting the other row folds the long one back to one line.
	e.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	l = label("a long")
	if l.Text != oneLine(long) || l.Wrapping != fyne.TextWrapOff || l.Truncation != fyne.TextTruncateEllipsis {
		t.Fatalf("unselected row: text %q, wrapping %v, truncation %v", l.Text, l.Wrapping, l.Truncation)
	}
	if h := l.Size().Height; h > oneH {
		t.Fatalf("unselected row %v high, want one line (%v)", h, oneH)
	}
}
