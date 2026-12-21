package main

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

type tasksAPI struct {
	fakeAPI
	mu    *sync.Mutex
	tasks *[]remoteapi.Task
	calls *[]string
}

func newTasksAPI(ts ...remoteapi.Task) tasksAPI {
	return tasksAPI{mu: &sync.Mutex{}, tasks: &ts, calls: &[]string{}}
}
func (a tasksAPI) rec(s string) { a.mu.Lock(); *a.calls = append(*a.calls, s); a.mu.Unlock() }
func (a tasksAPI) got() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string{}, *a.calls...)
}
func (a tasksAPI) set(ts ...remoteapi.Task) { a.mu.Lock(); *a.tasks = ts; a.mu.Unlock() }
func (a tasksAPI) Tasks(context.Context, string) ([]remoteapi.Task, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]remoteapi.Task{}, *a.tasks...), nil
}
func (a tasksAPI) AddTask(_ context.Context, _, text string) (remoteapi.Task, error) {
	a.rec("add:" + text)
	return remoteapi.Task{}, nil
}
func (a tasksAPI) EditTask(_ context.Context, _, id, text string) error {
	a.rec("edit:" + id + ":" + text)
	return nil
}
func (a tasksAPI) SetDone(_ context.Context, _, id string, d bool) error {
	a.rec(fmt.Sprintf("done:%s:%v", id, d))
	return nil
}
func (a tasksAPI) DeleteTask(_ context.Context, _, id string) error { a.rec("del:" + id); return nil }

func tk(id, text, status string, done bool) remoteapi.Task {
	return remoteapi.Task{ID: id, Text: text, Status: status, Done: done}
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

// screen returns the tasksScreen by capturing it through a page refresh hook.
func newScreen(t *testing.T, api tasksAPI) (*App, *tasksScreen) {
	t.Helper()
	u := newTestApp(t, api)
	u.api = api
	u.setRoot(ScreenComponents, "Components", widget.NewLabel("x"))
	u.showTasks(remoteapi.Component{ID: "c1", Name: "api"})
	return u, lastTasksScreen
}

func btnByText(objs []fyne.CanvasObject, text string) *widget.Button {
	for _, o := range objs {
		if b, ok := o.(*widget.Button); ok && b.Text == text {
			return b
		}
	}
	return nil
}

func TestBuildTaskRows(t *testing.T) {
	rows := buildTaskRows([]remoteapi.Task{tk("1", "a", "done", true), tk("2", "b", "waiting", false), tk("3", "c", "running", false)})
	var got []string
	for _, r := range rows {
		if r.Header != "" {
			got = append(got, "#"+r.Header)
		} else {
			got = append(got, r.Task.ID)
		}
	}
	if want := []string{"2", "3", "#Done", "1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if !rows[3].Dim || rows[0].Dim {
		t.Error("dimming wrong")
	}
	if len(buildTaskRows([]remoteapi.Task{tk("1", "a", "waiting", false)})) != 1 {
		t.Error("no Done header without done tasks")
	}
}

func TestTaskIcon(t *testing.T) {
	if taskIcon("waiting", false) == taskIcon("attention", false) {
		t.Error("icons should differ")
	}
	if taskIcon("waiting", true) != taskIcon("idle", false) {
		t.Error("done and idle share the tick")
	}
}

func TestClipLines(t *testing.T) {
	if got := clipLines("short"); got != "short" {
		t.Error(got)
	}
	if got := clipLines("a\nb\nc\nd"); got != "a\nb\nc…" {
		t.Errorf("%q", got)
	}
	long := ""
	for i := 0; i < 200; i++ {
		long += "x"
	}
	if got := clipLines(long); len([]rune(got)) != 123 {
		t.Errorf("len %d", len([]rune(got)))
	}
}

func TestAddViaButtonAndEnter(t *testing.T) {
	api := newTasksAPI()
	_, s := newScreen(t, api)
	s.entry.SetText("  ")
	test.Tap(s.add)
	s.entry.SetText("one")
	test.Tap(s.add)
	eventually(t, "add", func() bool { return len(api.got()) == 1 })
	eventually(t, "cleared", func() bool { return s.entry.Text == "" })
	s.entry.SetText("two")
	s.entry.OnSubmitted(s.entry.Text)
	eventually(t, "enter", func() bool { return len(api.got()) == 2 })
	if g := api.got(); g[0] != "add:one" || g[1] != "add:two" {
		t.Errorf("calls %v", g)
	}
}

func TestOrderAndSheetButtons(t *testing.T) {
	api := newTasksAPI(tk("d", "done one", "done", true), tk("o", "open one", "waiting", false))
	_, s := newScreen(t, api)
	eventually(t, "rows", func() bool { return len(s.rows) == 3 })
	if s.rows[0].Task.ID != "o" || s.rows[1].Header != "Done" {
		t.Fatalf("rows %+v", s.rows)
	}
	sheetTexts := func(id string) []string {
		test.Tap(s.rowObjs[id])
		var out []string
		for _, b := range s.sheetBtns {
			out = append(out, b.Text)
		}
		return out
	}
	if got, want := sheetTexts("o"), []string{"Send to Claude", "Edit", "Mark done", "Delete", "Cancel"}; !reflect.DeepEqual(got, want) {
		t.Errorf("open sheet %v", got)
	}
	test.Tap(s.sheetBtns[2])
	eventually(t, "done call", func() bool { return len(api.got()) == 1 })
	if api.got()[0] != "done:o:true" {
		t.Errorf("%v", api.got())
	}
	if got := sheetTexts("d"); got[2] != "Mark open" {
		t.Errorf("done sheet %v", got)
	}
	test.Tap(s.sheetBtns[4])
}

func TestDeleteNeedsConfirm(t *testing.T) {
	api := newTasksAPI(tk("o", "x", "waiting", false))
	var confirm func(bool)
	old := confirmDialog
	confirmDialog = func(_, _ string, cb func(bool), _ fyne.Window) { confirm = cb }
	defer func() { confirmDialog = old }()
	_, s := newScreen(t, api)
	eventually(t, "rows", func() bool { return len(s.rows) == 1 })
	test.Tap(s.rowObjs["o"])
	test.Tap(s.sheetBtns[3])
	time.Sleep(50 * time.Millisecond)
	if len(api.got()) != 0 || confirm == nil {
		t.Fatal("deleted before confirm")
	}
	confirm(false)
	time.Sleep(50 * time.Millisecond)
	if len(api.got()) != 0 {
		t.Fatal("deleted after no")
	}
	confirm(true)
	eventually(t, "delete", func() bool { return len(api.got()) == 1 })
}

func TestMultiSelect(t *testing.T) {
	api := newTasksAPI(tk("a", "A", "waiting", false), tk("b", "B", "waiting", false), tk("c", "C", "done", true))
	u, s := newScreen(t, api)
	eventually(t, "rows", func() bool { return len(s.rows) == 4 })
	test.Tap(btnByText(s.toolbar.Objects, "Select"))
	if btnByText(s.toolbar.Objects, "Cancel select") == nil {
		t.Fatal("label should change")
	}
	test.Tap(s.rowObjs["c"])
	test.Tap(s.rowObjs["a"])
	if len(api.got()) != 0 || s.sheet != nil && len(s.sheetBtns) > 0 {
		t.Fatal("tap in select mode must not open sheet")
	}
	if btnByText(s.toolbar.Objects, "Send 2 to Claude") == nil {
		t.Fatal("no Send 2")
	}
	// Selection survives a refresh with changed data.
	api.set(tk("a", "A!", "waiting", false), tk("b", "B", "waiting", false), tk("c", "C", "done", true))
	s.refresh()
	eventually(t, "rebuilt", func() bool { return s.tasks[0].Text == "A!" })
	if !s.checks["a"].Checked || !s.checks["c"].Checked || s.checks["b"].Checked {
		t.Fatal("selection lost")
	}
	_ = u
	test.Tap(btnByText(s.toolbar.Objects, "Mark done"))
	eventually(t, "done", func() bool { return len(api.got()) == 1 })
	time.Sleep(50 * time.Millisecond)
	if g := api.got(); len(g) != 1 || g[0] != "done:a:true" {
		t.Errorf("calls %v", g)
	}
	if s.selecting {
		t.Error("should leave select mode")
	}
}

func TestSelectionDropsVanished(t *testing.T) {
	api := newTasksAPI(tk("a", "A", "waiting", false), tk("b", "B", "waiting", false))
	_, s := newScreen(t, api)
	eventually(t, "rows", func() bool { return len(s.rows) == 2 })
	test.Tap(btnByText(s.toolbar.Objects, "Select"))
	test.Tap(s.rowObjs["a"])
	api.set(tk("b", "B", "waiting", false))
	s.refresh()
	eventually(t, "gone", func() bool { return len(s.rows) == 1 })
	if len(s.sel) != 0 || btnByText(s.toolbar.Objects, "Mark done") != nil {
		t.Error("vanished id still selected")
	}
}

func TestUnchangedPollDoesNotRebuild(t *testing.T) {
	api := newTasksAPI(tk("a", "A", "waiting", false))
	_, s := newScreen(t, api)
	eventually(t, "rows", func() bool { return s.rebuilds == 1 })
	s.refresh()
	s.refresh()
	time.Sleep(100 * time.Millisecond)
	if s.rebuilds != 1 {
		t.Errorf("rebuilds = %d", s.rebuilds)
	}
	api.set(tk("a", "A2", "waiting", false))
	s.refresh()
	eventually(t, "rebuild", func() bool { return s.rebuilds == 2 })
}

func TestHookNote(t *testing.T) {
	api := newTasksAPI(tk("a", "A", "waiting", false))
	u, s := newScreen(t, api)
	eventually(t, "rows", func() bool { return s.rebuilds == 1 })
	if s.note.Hidden {
		t.Fatal("note should show")
	}
	api.set(tk("a", "A", "active", false))
	s.refresh()
	eventually(t, "hidden", func() bool { return s.note.Hidden })
	if !u.app.Preferences().Bool(prefHookStateSeen) {
		t.Error("pref not set")
	}
}

func TestHookNoteHiddenByPref(t *testing.T) {
	api := newTasksAPI(tk("a", "A", "waiting", false))
	u := newTestApp(t, api)
	u.api = api
	u.app.Preferences().SetBool(prefHookStateSeen, true)
	u.setRoot(ScreenComponents, "Components", widget.NewLabel("x"))
	u.showTasks(remoteapi.Component{ID: "c1", Name: "api"})
	s := lastTasksScreen
	eventually(t, "rows", func() bool { return s.rebuilds == 1 })
	if !s.note.Hidden {
		t.Error("pref should keep the note hidden")
	}
}
