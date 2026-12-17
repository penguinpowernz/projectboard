package main

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestKbButtonEnter(t *testing.T) {
	test.NewApp()
	n := 0
	b := newButton("x", func() { n++ })
	b.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	b.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	b.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	if n != 3 {
		t.Fatalf("taps = %d, want 3", n)
	}
	b.Disable()
	b.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if n != 3 {
		t.Fatalf("disabled button was pressed")
	}
}

func TestFormDialogCallsBackOnce(t *testing.T) {
	test.NewApp()
	w := test.NewWindow(nil)
	defer w.Close()
	var got []bool
	d := newFormDialog("t", "OK", "Cancel",
		[]*widget.FormItem{widget.NewFormItem("a", widget.NewEntry())},
		func(ok bool) { got = append(got, ok) }, w)
	d.Show()
	d.Submit()
	d.Submit() // a second Enter must not submit again
	d.Hide()
	if len(got) != 1 || !got[0] {
		t.Fatalf("callbacks = %v, want [true]", got)
	}

	got = nil
	d = newFormDialog("t", "OK", "Cancel", nil, func(ok bool) { got = append(got, ok) }, w)
	d.Show()
	d.Hide()
	if len(got) != 1 || got[0] {
		t.Fatalf("cancel callbacks = %v, want [false]", got)
	}
}
