package main

import (
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
)

// sowNames lists the names of c's statements of work in the order stored.
func sowNames(b *Board, key string) []string {
	var out []string
	for _, s := range b.ContextFor(key).sowsOrNil() {
		out = append(out, s.Name)
	}
	return out
}

// sowsOrNil is c's statements of work, for tests, safe on nil.
func (c *Context) sowsOrNil() []*SoW {
	if c == nil {
		return nil
	}
	return c.SoWs
}

// addTestSoWs adds statements of work with the given names to c1's context,
// each used a second after the one before.
func addTestSoWs(t *testing.T, b *Board, names ...string) {
	t.Helper()
	for i, n := range names {
		s, err := b.EnsureContext("c:c1").AddSoW(n)
		if err != nil {
			t.Fatal(err)
		}
		s.Used = int64(1000 + i)
	}
}

// subActions is the s sub-menu of c's actions.
func subActions(t *testing.T, u *ui, c *Component) []keyAction {
	t.Helper()
	for _, a := range u.componentKeyActions(c) {
		if a.key == 's' {
			return a.sub
		}
	}
	t.Fatal("no s action")
	return nil
}

// TestSoWMenuLists checks the sub-menu has Create (n), List (l), Import from
// file (o), Import (i), AI prompt (p) and the
// three most recently used statements of work on 1, 2 and 3, named.
func TestSoWMenuLists(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	addTestSoWs(t, u.board, "old", "mid", "new", "newer", "newest")
	var got []string
	for _, a := range subActions(t, u, c) {
		got = append(got, string(a.key)+":"+a.label)
	}
	want := []string{"n:Create statement of work…", "l:List statements of work", "o:Import from file…", "i:Import…", "p:AI prompt example…", "1:newest", "2:newer", "3:new"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sub-menu %q, want %q", got, want)
	}

	// Fewer than three: only those.
	u.board.ContextFor("c:c1").SoWs = u.board.ContextFor("c:c1").SoWs[:1]
	if n := len(subActions(t, u, c)); n != 6 {
		t.Fatalf("%d actions with one statement of work, want 6", n)
	}

	// A long name is shortened on its button but stays whole.
	long := strings.Repeat("long ", 30)
	u.board.ContextFor("c:c1").SoWs[0].Name = long
	if a := subActions(t, u, c)[5]; len([]rune(a.label)) > 40 {
		t.Fatalf("label of %d runes", len([]rune(a.label)))
	}
}

// TestSoWGridKeys checks the actions grid: s opens the sub-menu, and its
// keys 1-3 open the statement of work named on them.
func TestSoWGridKeys(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	addTestSoWs(t, u.board, "alpha", "beta", "gamma")
	u.showActionGrid("one", "c:c1", NewPathLabel("/tmp"), u.componentKeyActions(c), nil)
	if !modals.top().onRune('s') {
		t.Fatal("s not taken")
	}
	sub := modals.top()
	if sub.onRune('f') {
		t.Error("sub-menu took f, a top-level action")
	}
	if !sub.onRune('2') {
		t.Fatal("2 not taken in the sub-menu")
	}
	if u.sow == nil || u.sow.sow().Name != "beta" {
		t.Fatalf("2 opened %v, want beta", u.sow)
	}
	for modals.closeTop() {
	}

	// Opening one makes it the most recently used.
	if got := u.board.ContextFor("c:c1").RecentSoWs(1)[0].Name; got != "beta" {
		t.Fatalf("most recent is %q after opening beta", got)
	}
}

// TestSoWCreate checks n asks for a name, which is required, and makes and
// opens an empty statement of work with it.
func TestSoWCreate(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	name, dlg := u.sowCreateDialog(c)
	if dlg.confirm.Disabled() == false {
		t.Fatal("Create enabled with no name")
	}
	name.SetText("   ")
	dlg.Submit()
	if len(sowNames(u.board, "c:c1")) != 0 {
		t.Fatal("made one with a blank name")
	}
	name.SetText("  Phase  one ")
	if dlg.confirm.Disabled() {
		t.Fatal("Create disabled with a name")
	}
	name.OnSubmitted(name.Text) // Enter
	if got := sowNames(u.board, "c:c1"); !reflect.DeepEqual(got, []string{"Phase one"}) {
		t.Fatalf("made %q", got)
	}
	if u.sow == nil || u.sow.sow().Name != "Phase one" || u.sow.name.Text != "Phase one" {
		t.Fatal("new statement of work not opened")
	}
	back, err := loadBoard(u.board.path)
	if err != nil || len(back.ContextFor("c:c1").SoWs) != 1 {
		t.Fatalf("not saved: %v", err)
	}

	// Cancelling makes nothing.
	for modals.closeTop() {
	}
	u.hideSoWPage()
	_, dlg = u.sowCreateDialog(c)
	dlg.Hide()
	if len(sowNames(u.board, "c:c1")) != 1 || u.sow != nil {
		t.Fatal("cancelled create made or opened one")
	}
}

// TestSoWCreateKeys checks n in the sub-menu opens the name dialog.
func TestSoWCreateKeys(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	u.showActionGrid("one", "c:c1", NewPathLabel("/tmp"), u.componentKeyActions(c), nil)
	modals.top().onRune('s')
	before := len(modals.open)
	if !modals.top().onRune('n') || len(modals.open) != before {
		t.Fatalf("n: %d dialogs before, %d after", before, len(modals.open))
	}
	if _, ok := modals.top().d.(*formDialog); !ok {
		t.Fatal("n did not open the name dialog")
	}
}

// TestSoWList checks the list shows every statement of work, most recent
// first, opens one on its number, and deletes one once confirmed.
func TestSoWList(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	l := u.showSoWList(c)
	if len(l.ids) != 0 {
		t.Fatal("rows for no statements of work")
	}
	l.dlg.Hide()

	addTestSoWs(t, u.board, "a", "b", "c", "d", "e")
	l = u.showSoWList(c)
	var order []string
	for _, id := range l.ids {
		order = append(order, u.board.ContextFor("c:c1").FindSoW(id).Name)
	}
	if !reflect.DeepEqual(order, []string{"e", "d", "c", "b", "a"}) {
		t.Fatalf("order %v", order)
	}

	// Delete the second (d): asks first.
	l.deleteAt(1)
	pressOverlayButton(t, u, "No")
	if len(sowNames(u.board, "c:c1")) != 5 {
		t.Fatal("deleted after No")
	}
	l.deleteAt(1)
	pressOverlayButton(t, u, "Yes")
	if got := sowNames(u.board, "c:c1"); !reflect.DeepEqual(got, []string{"a", "b", "c", "e"}) || len(l.ids) != 4 {
		t.Fatalf("after delete: %v, %d rows", got, len(l.ids))
	}
	back, _ := loadBoard(u.board.path)
	if len(back.ContextFor("c:c1").SoWs) != 4 {
		t.Fatal("delete not saved")
	}

	// 3 opens the third most recent: e, c, b -> b.
	if !modals.top().onRune('3') {
		t.Fatal("3 not taken in the list")
	}
	if u.sow == nil || u.sow.sow().Name != "b" {
		t.Fatalf("3 opened %v, want b", u.sow)
	}
	for _, d := range modals.open {
		if d.d == l.dlg {
			t.Fatal("list still open behind the statement of work")
		}
	}
	for modals.closeTop() {
	}

	// Out of range does nothing.
	u.hideSoWPage()
	l = u.showSoWList(c)
	l.openAt(9)
	l.openAt(-1)
	l.deleteAt(9)
	if u.sow != nil || len(l.ids) != 4 {
		t.Fatal("an out of range row did something")
	}
}

// TestSoWListCreate checks n in the list goes to the name dialog.
func TestSoWListCreate(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	l := u.showSoWList(c)
	modals.top().onRune('n')
	for _, m := range modals.open {
		if m.d == l.dlg {
			t.Fatal("list still open after n")
		}
	}
	if len(modals.open) != 1 {
		t.Fatalf("%d dialogs, want just the name dialog", len(modals.open))
	}
}

// TestSoWOpenGone checks a recent statement of work that has been deleted
// since the menu was made opens the list instead of failing.
func TestSoWOpenGone(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	addTestSoWs(t, u.board, "x")
	acts := subActions(t, u, c)
	u.board.ContextFor("c:c1").SoWs = nil
	acts[5].run()
	if u.sow != nil || modals.top() == nil {
		t.Fatal("a deleted statement of work opened, or nothing opened")
	}
}

// TestSoWRenameAndDelete checks the name can be changed in the modal (a
// blank one isn't taken) and Delete removes the statement of work.
func TestSoWRenameAndDelete(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	addTestSoWs(t, u.board, "other")
	v := openTestSoW(t, u, c)
	v.name.SetText("Renamed")
	if v.sow().Name != "Renamed" || !v.dirty {
		t.Fatal("rename not kept")
	}
	v.name.SetText("  ")
	if v.sow().Name != "Renamed" {
		t.Fatal("blank name taken")
	}
	v.name.FocusLost() // blank box is put back
	if v.name.Text != "Renamed" {
		t.Fatalf("box shows %q after losing focus", v.name.Text)
	}
	if back, _ := loadBoard(u.board.path); sowNamesOf(back)[1] != "Renamed" {
		t.Fatalf("rename not saved: %v", sowNamesOf(back))
	}

	v.deleteSoW()
	pressOverlayButton(t, u, "No")
	if v.sow() == nil {
		t.Fatal("deleted after No")
	}
	v.deleteSoW()
	pressOverlayButton(t, u, "Yes")
	if v.sow() != nil || u.sow != nil {
		t.Fatal("not deleted, or modal still open")
	}
	if back, _ := loadBoard(u.board.path); !reflect.DeepEqual(sowNamesOf(back), []string{"other"}) {
		t.Fatalf("after delete: %v", sowNamesOf(back))
	}
}

func sowNamesOf(b *Board) []string { return sowNames(b, "c:c1") }

// TestSoWDeleteLast checks deleting the only statement of work leaves no
// empty context behind.
func TestSoWDeleteLast(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	v := openTestSoW(t, u, c)
	v.deleteSoW()
	pressOverlayButton(t, u, "Yes")
	if u.board.ContextFor("c:c1") != nil {
		t.Fatal("empty context kept")
	}
}

// TestSoWGraphBarKeys checks the graph's action bar: s shows the sub-menu,
// 1 opens the most recent statement of work.
func TestSoWGraphBarKeys(t *testing.T) {
	u, b := armTestUI(t)
	closeAllModals(t)
	addTestSoWs(t, b, "first", "second")
	g := u.graph
	g.Select(graphNode(t, g, "c:c1"))
	g.TypedRune('s')
	if !g.barSub {
		t.Fatal("s did not show the sub-menu")
	}
	for _, k := range []rune{'n', 'l', '1', '2'} {
		if _, ok := g.barKeys[k]; !ok {
			t.Errorf("sub-menu has no %q", k)
		}
	}
	if _, ok := g.barKeys['3']; ok {
		t.Error("sub-menu has a 3 with two statements of work")
	}
	g.TypedRune('1')
	if u.sow == nil || u.sow.sow().Name != "second" {
		t.Fatalf("1 opened %v, want second", u.sow)
	}
	g.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
}

// TestSoWGlassMenuDigits checks that in Ctrl+G's menu the digits go to the
// SoW sub-menu, not to the running terminals the menu lists.
func TestSoWGlassMenuDigits(t *testing.T) {
	u, b := armTestUI(t)
	closeAllModals(t)
	addTestSoWs(t, b, "first", "second")
	u.showContext("c:c1", false)
	u.currentComponentActions()
	top := modals.top()
	if top == nil || !top.onRune('s') {
		t.Fatal("s not taken by the glass menu")
	}
	if glassTop() == nil {
		t.Fatal("the sub-menu is not in the glass menu")
	}
	if !top.onRune('2') {
		t.Fatal("2 not taken in the sub-menu")
	}
	if u.sow == nil || u.sow.sow().Name != "first" {
		t.Fatalf("2 opened %v, want first", u.sow)
	}
}

// TestSoWListBounded checks a board with more statements of work than can
// be made still lists (a bounded number of) them, with a note on the rest.
func TestSoWListBounded(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	ctx := u.board.EnsureContext("c:c1")
	for i := 0; i < sowMaxPerComp+5; i++ {
		ctx.SoWs = append(ctx.SoWs, &SoW{ID: newID(), Name: "n", Used: int64(i)})
	}
	l := u.showSoWList(c)
	if len(l.ids) != sowMaxPerComp || len(l.body.Objects) != sowMaxPerComp+1 {
		t.Fatalf("%d ids, %d rows", len(l.ids), len(l.body.Objects))
	}
	if first := ctx.FindSoW(l.ids[0]); first.Used != int64(sowMaxPerComp+4) {
		t.Fatalf("first listed was used at %d, want the most recent", first.Used)
	}
}

// TestSoWSubmenuImport checks the sub-menu's Import modal makes a new
// statement of work from pasted JSON, and shows a problem without closing.
func TestSoWSubmenuImport(t *testing.T) {
	u, c, done := sowTestUI(t)
	defer done()
	imp := u.sowImportDialog(c)
	imp.do() // no name
	if imp.problem.Text == "" {
		t.Fatal("no problem shown for a missing name")
	}
	n := len(modals.open)
	if _, err := u.importSoW(c, "Bad", []byte("{")); err == nil {
		t.Fatal("bad JSON imported")
	}
	if len(modals.open) != n {
		t.Fatal("dialog closed on a problem")
	}
	v, err := u.importSoW(c, "From paste", []byte(`{"phases":[{"name":"One","tasks":[{"text":"a"}]}]}`))
	if err != nil || v == nil || v.sow().Name != "From paste" || len(v.sow().Phases) != 1 {
		t.Fatalf("import gave %v, %v", v, err)
	}
	for modals.closeTop() {
	}
}
