package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestMergeOrder(t *testing.T) {
	defs := []string{"git", "notes", "tasks", "wiki"}
	cases := []struct {
		saved, want []string
	}{
		{nil, defs},
		{[]string{"wiki", "tasks", "notes", "git"}, []string{"wiki", "tasks", "notes", "git"}},
		// Unknown and repeated ids are dropped.
		{[]string{"wiki", "gone", "wiki", "git", "notes", "tasks"}, []string{"wiki", "git", "notes", "tasks"}},
		// A new id goes right after the one before it in the defaults.
		{[]string{"wiki", "notes", "git"}, []string{"wiki", "notes", "tasks", "git"}},
		// A new first id goes first.
		{[]string{"wiki", "tasks", "notes"}, []string{"git", "wiki", "tasks", "notes"}},
		// Several new ones keep their default order.
		{[]string{"tasks"}, []string{"git", "notes", "tasks", "wiki"}},
	}
	for _, c := range cases {
		if got := mergeOrder(c.saved, defs); !reflect.DeepEqual(got, c.want) {
			t.Errorf("mergeOrder(%v) = %v, want %v", c.saved, got, c.want)
		}
	}
}

func TestSplitIDs(t *testing.T) {
	if got := splitIDs(" a, ,b,"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("splitIDs = %v", got)
	}
	if got := splitIDs(""); got != nil {
		t.Fatalf("splitIDs(\"\") = %v, want nil", got)
	}
}

func TestStepOrder(t *testing.T) {
	order := []string{"a", "h", "b", "c"}
	shown := func(id string) bool { return id != "h" }
	cases := []struct {
		id   string
		dir  int
		want []string
		ok   bool
	}{
		{"b", -1, []string{"b", "a", "h", "c"}, true}, // past the hidden h to a's place
		{"a", 1, []string{"h", "b", "a", "c"}, true},
		{"c", -1, []string{"a", "h", "c", "b"}, true},
		{"a", -1, order, false},
		{"c", 1, order, false},
		{"x", 1, order, false},
	}
	for _, c := range cases {
		got, ok := stepOrder(order, shown, c.id, c.dir)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("stepOrder(%s, %d) = %v %v, want %v %v", c.id, c.dir, got, ok, c.want, c.ok)
		}
	}
	if !reflect.DeepEqual(order, []string{"a", "h", "b", "c"}) {
		t.Fatalf("stepOrder changed its input: %v", order)
	}
}

func TestMoveOrder(t *testing.T) {
	order := []string{"a", "b", "c", "d"}
	if got := moveOrder(order, "a", "c"); !reflect.DeepEqual(got, []string{"b", "c", "a", "d"}) {
		t.Errorf("down: %v", got)
	}
	if got := moveOrder(order, "d", "b"); !reflect.DeepEqual(got, []string{"a", "d", "b", "c"}) {
		t.Errorf("up: %v", got)
	}
	if got := moveOrder(order, "a", "zz"); !reflect.DeepEqual(got, order) {
		t.Errorf("unknown target: %v", got)
	}
}

func TestSpanAt(t *testing.T) {
	spans := [][2]float32{{0, 10}, {10, 30}, {30, 35}}
	for y, want := range map[float32]int{-5: 0, 0: 0, 9: 0, 10: 1, 29: 1, 31: 2, 100: 2} {
		if got := spanAt(spans, y); got != want {
			t.Errorf("spanAt(%v) = %d, want %d", y, got, want)
		}
	}
	if spanAt(nil, 3) != -1 {
		t.Error("spanAt with no spans should be -1")
	}
}

// TestSectionList checks opening and closing, that only closed sections
// move, and that the order and closed sections are remembered.
func TestSectionList(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	prefs := a.Preferences()
	build := func() *sectionList {
		l := newSectionList(prefs, "t", nil)
		for _, id := range []string{"a", "b", "c"} {
			l.add(id, id, widget.NewLabel(id+" body"), nil)
		}
		l.load()
		return l
	}
	l := build()
	b := l.get("b")
	if !b.open || !b.body.Visible() || b.head.controls.Visible() {
		t.Fatal("sections should start open without move controls")
	}

	l.step("b", -1) // open: doesn't move
	if !reflect.DeepEqual(l.order, []string{"a", "b", "c"}) {
		t.Fatalf("open section moved: %v", l.order)
	}

	test.Tap(b.head)
	if b.open || b.body.Visible() || !b.head.controls.Visible() {
		t.Fatal("tapping the header should close the section and show its move controls")
	}
	test.Tap(b.head.up)
	if !reflect.DeepEqual(l.order, []string{"b", "a", "c"}) {
		t.Fatalf("after up: %v", l.order)
	}
	if !b.head.up.Disabled() || b.head.down.Disabled() {
		t.Fatal("up should be disabled at the top, down enabled")
	}
	if l.box.Objects[0] != b.obj {
		t.Fatal("box not in the new order")
	}

	// A hidden section is skipped.
	l.setShown("a", false)
	l.step("b", 1)
	if !reflect.DeepEqual(l.order, []string{"a", "c", "b"}) {
		t.Fatalf("after down past hidden a: %v", l.order)
	}
	l.moveTo("b", "a")
	if !reflect.DeepEqual(l.order, []string{"b", "a", "c"}) {
		t.Fatalf("after moveTo: %v", l.order)
	}

	// Rebuilt from the same preferences: same order, b still closed.
	l2 := build()
	if !reflect.DeepEqual(l2.order, []string{"b", "a", "c"}) || l2.get("b").open || !l2.get("a").open {
		t.Fatalf("not remembered: order %v, b open %v", l2.order, l2.get("b").open)
	}
}

// TestSectionDrag checks dragging a closed section's header onto another
// section moves it, and that an open one can't be dragged.
func TestSectionDrag(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	l := newSectionList(nil, "t", nil)
	for _, id := range []string{"a", "b", "c"} {
		l.add(id, id, widget.NewLabel(id+" body"), nil)
	}
	l.load()
	w := test.NewWindow(l)
	defer w.Close()
	w.Resize(fyne.NewSize(300, 600))

	c := l.get("c")
	l.setOpen("c", false)
	at := func(id string) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(l.get(id).obj).AddXY(5, 5)
	}
	drag := func(s *section, to fyne.Position) {
		s.head.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{AbsolutePosition: to}, Dragged: fyne.NewDelta(0, -1)})
		s.head.DragEnd()
	}
	drag(c, at("a"))
	if !reflect.DeepEqual(l.order, []string{"c", "a", "b"}) {
		t.Fatalf("after dragging c onto a: %v", l.order)
	}
	drag(l.get("a"), at("b")) // a is open
	if !reflect.DeepEqual(l.order, []string{"c", "a", "b"}) {
		t.Fatalf("open section moved by a drag: %v", l.order)
	}
}

// TestDrawerSectionsCollapse checks that a context hotkey opens its closed
// section in the drawer, and that the component page's cards collapse and
// move while collapsed, remembered across a rebuilt page.
func TestDrawerSectionsCollapse(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: t.TempDir()}},
	}
	u := newUI(a, b)
	u.showContext("c:c1", true)
	d := u.ctx
	d.list.setOpen("tasks", false)
	if a.Preferences().String(sectionPref("drawer", "closed")) != "tasks" {
		t.Fatalf("closed sections saved as %q", a.Preferences().String(sectionPref("drawer", "closed")))
	}
	d.hotkey('k')
	if !d.list.get("tasks").open {
		t.Fatal("task hotkey didn't open the tasks section")
	}

	u.showInfoPage(b.Components[0])
	p := u.info
	p.list.setOpen("notes", false)
	p.list.step("notes", -1) // past reminders
	ids := p.list.shownIDs()
	if indexOf(ids, "notes") > indexOf(ids, "reminders") {
		t.Fatalf("notes didn't move above reminders: %v", ids)
	}
	if n := p.list.get("notes"); n.body.Visible() {
		t.Fatal("collapsed card still shows its list")
	}
	p.hotkey('w')
	if !p.list.get("notes").open {
		t.Fatal("note hotkey didn't open the notes card")
	}
	u.hideInfoPage()

	// The page's order is its own, and remembered.
	if got := u.buildInfoPage().list.order; indexOf(got, "notes") > indexOf(got, "reminders") {
		t.Fatalf("rebuilt page order %v", got)
	}
	if got := d.list.order; indexOf(got, "notes") > indexOf(got, "tasks") {
		t.Fatalf("drawer order changed by the page: %v", got)
	}
}
