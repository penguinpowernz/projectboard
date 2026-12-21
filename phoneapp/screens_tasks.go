package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

const prefHookStateSeen = "hook_state_seen"

const hookNote = "No agent state has been reported yet. States like working and needs attention only appear if the Claude Code hooks from the README are set up (projectboard hook <state>)."

// confirmDialog is replaceable for tests.
var confirmDialog = func(title, msg string, cb func(bool), w fyne.Window) {
	dialog.ShowConfirm(title, msg, cb, w)
}

// taskRow is one line of the list: a section header or a task.
type taskRow struct {
	Header string // set for a section header
	Task   remoteapi.Task
	Dim    bool
}

// buildTaskRows puts open tasks first, then a "Done" header and the done ones.
func buildTaskRows(tasks []remoteapi.Task) []taskRow {
	var open, done []taskRow
	for _, t := range tasks {
		if t.Done {
			done = append(done, taskRow{Task: t, Dim: true})
		} else {
			open = append(open, taskRow{Task: t})
		}
	}
	rows := open
	if len(done) > 0 {
		rows = append(rows, taskRow{Header: "Done", Dim: true})
		rows = append(rows, done...)
	}
	return rows
}

// taskIcon maps a task's state to its icon.
func taskIcon(status string, done bool) fyne.Resource {
	if done {
		return theme.ConfirmIcon()
	}
	switch status {
	case remoteapi.StatusWaiting:
		return theme.HistoryIcon()
	case remoteapi.StatusRunning:
		return theme.ComputerIcon()
	case remoteapi.StatusActive:
		return theme.MediaPlayIcon()
	case remoteapi.StatusAttention:
		return theme.WarningIcon()
	case remoteapi.StatusIdle, remoteapi.StatusDone:
		return theme.ConfirmIcon()
	}
	return theme.HistoryIcon()
}

// clipLines cuts text to at most 3 lines of about 40 characters.
func clipLines(text string) string {
	const maxLines, perLine = 3, 40
	var out []string
	cut := false
	for _, ln := range strings.Split(strings.TrimSpace(text), "\n") {
		r := []rune(ln)
		for {
			if len(out) == maxLines {
				cut = true
				break
			}
			if len(r) <= perLine {
				out = append(out, string(r))
				break
			}
			out = append(out, string(r[:perLine]))
			r = r[perLine:]
		}
		if cut {
			break
		}
	}
	s := strings.Join(out, "\n")
	if cut {
		s += "…"
	}
	return s
}

// hookStateSeen records, and reports, that a hook state was ever reported.
func hookStateSeen(u *App, tasks []remoteapi.Task) bool {
	p := u.app.Preferences()
	if p.Bool(prefHookStateSeen) {
		return true
	}
	for _, t := range tasks {
		switch t.Status {
		case remoteapi.StatusActive, remoteapi.StatusIdle, remoteapi.StatusAttention:
			p.SetBool(prefHookStateSeen, true)
			return true
		}
	}
	return false
}

// taskTap is a tappable row.
type taskTap struct {
	widget.BaseWidget
	content fyne.CanvasObject
	onTap   func()
}

func newTaskTap(content fyne.CanvasObject, onTap func()) *taskTap {
	r := &taskTap{content: content, onTap: onTap}
	r.ExtendBaseWidget(r)
	return r
}
func (r *taskTap) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(r.content) }
func (r *taskTap) Tapped(*fyne.PointEvent)             { r.onTap() }

type tasksScreen struct {
	u *App
	c remoteapi.Component

	loaded    bool
	tasks     []remoteapi.Task
	rows      []taskRow
	selecting bool
	sel       map[string]bool

	entry   *widget.Entry
	add     *widget.Button
	list    *fyne.Container
	toolbar *fyne.Container
	note    *widget.Label
	bar     *pollBar
	banner  *widget.Label

	rowObjs   map[string]*taskTap // by task id
	checks    map[string]*widget.Check
	rebuilds  int
	sheet     *widget.PopUp
	sheetBtns []*widget.Button
}

// lastTasksScreen is the screen showTasks built last, for tests.
var lastTasksScreen *tasksScreen

func (u *App) showTasks(c remoteapi.Component) {
	s := &tasksScreen{u: u, c: c, sel: map[string]bool{}}
	lastTasksScreen = s
	u.tasksScr = s
	s.banner = widget.NewLabel("")
	s.banner.Importance = widget.SuccessImportance
	s.banner.Wrapping = fyne.TextWrapWord
	s.banner.Hide()
	s.entry = widget.NewEntry()
	s.entry.SetPlaceHolder("Add agent task…")
	s.entry.OnSubmitted = func(string) { s.addTask() }
	s.add = widget.NewButtonWithIcon("", theme.ContentAddIcon(), s.addTask)
	s.list = container.NewVBox()
	s.toolbar = container.NewHBox()
	s.note = widget.NewLabel(hookNote)
	s.note.Wrapping = fyne.TextWrapWord
	s.note.Importance = widget.LowImportance
	s.note.Hide()
	s.bar = u.newPollBar()
	s.buildToolbar()

	top := container.NewVBox(s.toolbar, s.banner, s.bar, container.NewBorder(nil, nil, nil, s.add, s.entry))
	body := container.NewBorder(top, nil, nil, nil, container.NewVScroll(container.NewVBox(s.list, s.note)))
	u.push(c.Name, body, &page{Refresh: s.refresh})
	s.refresh()
}

func (s *tasksScreen) buildToolbar() {
	u := s.u
	back := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), u.pop)
	refresh := widget.NewButtonWithIcon("", theme.ViewRefreshIcon(), s.refresh)
	label := "Select"
	if s.selecting {
		label = "Cancel select"
	}
	sel := widget.NewButton(label, func() {
		s.selecting = !s.selecting
		s.sel = map[string]bool{}
		s.buildToolbar()
		s.rebuild()
	})
	objs := []fyne.CanvasObject{back, refresh, sel}
	if n := len(s.selectedIDs()); s.selecting && n > 0 {
		objs = append(objs,
			widget.NewButton(fmt.Sprintf("Send %d to Claude", n), func() { u.showPreflight(s.c, s.selectedIDs()) }),
			widget.NewButton("Mark done", s.markSelectedDone))
	}
	s.toolbar.Objects = objs
	s.toolbar.Refresh()
}

// selectedIDs are the ticked tasks in list order.
func (s *tasksScreen) selectedIDs() []string {
	var ids []string
	for _, r := range s.rows {
		if r.Header == "" && s.sel[r.Task.ID] {
			ids = append(ids, r.Task.ID)
		}
	}
	return ids
}

func (s *tasksScreen) refresh() {
	u := s.u
	call(u, func(ctx context.Context) ([]remoteapi.Task, error) { return u.api.Tasks(ctx, s.c.ID) },
		func(tasks []remoteapi.Task, err error) {
			u.pollResult(err)
			if err != nil {
				return
			}
			s.note.Hidden = hookStateSeen(u, tasks)
			s.note.Refresh()
			if s.loaded && reflect.DeepEqual(tasks, s.tasks) {
				return
			}
			s.loaded = true
			s.tasks = tasks
			s.rows = buildTaskRows(tasks)
			exist := map[string]bool{}
			for _, t := range tasks {
				exist[t.ID] = true
			}
			for id := range s.sel {
				if !exist[id] {
					delete(s.sel, id)
				}
			}
			s.buildToolbar()
			s.rebuild()
		})
}

func (s *tasksScreen) rebuild() {
	s.rebuilds++
	s.rowObjs = map[string]*taskTap{}
	s.checks = map[string]*widget.Check{}
	var objs []fyne.CanvasObject
	for _, r := range s.rows {
		if r.Header != "" {
			l := widget.NewLabel(r.Header)
			l.Importance = widget.LowImportance
			l.TextStyle = fyne.TextStyle{Bold: true}
			objs = append(objs, l)
			continue
		}
		t := r.Task
		txt := widget.NewLabel(clipLines(t.Text))
		txt.Wrapping = fyne.TextWrapWord
		if r.Dim {
			txt.Importance = widget.LowImportance
		}
		var lead fyne.CanvasObject
		if s.selecting {
			ck := widget.NewCheck("", func(on bool) {
				if on {
					s.sel[t.ID] = true
				} else {
					delete(s.sel, t.ID)
				}
				s.buildToolbar()
			})
			ck.Checked = s.sel[t.ID]
			s.checks[t.ID] = ck
			lead = ck
		} else {
			lead = widget.NewIcon(taskIcon(t.Status, t.Done))
		}
		row := newTaskTap(container.NewBorder(nil, nil, lead, nil, txt), func() {
			if s.selecting {
				if ck := s.checks[t.ID]; ck != nil {
					ck.SetChecked(!ck.Checked)
				}
				return
			}
			s.showSheet(t)
		})
		s.rowObjs[t.ID] = row
		objs = append(objs, row)
	}
	s.list.Objects = objs
	s.list.Refresh()
}

func (s *tasksScreen) addTask() {
	text := strings.TrimSpace(s.entry.Text)
	if text == "" {
		return
	}
	u := s.u
	call(u, func(ctx context.Context) (remoteapi.Task, error) { return u.api.AddTask(ctx, s.c.ID, text) },
		func(_ remoteapi.Task, err error) {
			if err != nil {
				dialog.ShowError(err, u.win)
				return
			}
			s.entry.SetText("")
			s.refresh()
		})
}

// act runs an API call, then refreshes; errors go to a dialog.
func (s *tasksScreen) act(f func(ctx context.Context) error) {
	u := s.u
	call(u, func(ctx context.Context) (struct{}, error) { return struct{}{}, f(ctx) },
		func(_ struct{}, err error) {
			if err != nil {
				dialog.ShowError(err, u.win)
			}
			s.refresh()
		})
}

func (s *tasksScreen) markSelectedDone() {
	var ids []string
	for _, t := range s.tasks {
		if s.sel[t.ID] && !t.Done {
			ids = append(ids, t.ID)
		}
	}
	s.selecting = false
	s.sel = map[string]bool{}
	s.buildToolbar()
	s.rebuild()
	if len(ids) == 0 {
		return
	}
	u := s.u
	s.act(func(ctx context.Context) error {
		for _, id := range ids {
			if err := u.api.SetDone(ctx, s.c.ID, id, true); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *tasksScreen) showSheet(t remoteapi.Task) {
	u := s.u
	var pop *widget.PopUp
	btn := func(label string, f func()) *widget.Button {
		b := widget.NewButton(label, func() { pop.Hide(); f() })
		s.sheetBtns = append(s.sheetBtns, b)
		return b
	}
	s.sheetBtns = nil
	toggle := "Mark done"
	if t.Done {
		toggle = "Mark open"
	}
	box := container.NewVBox(
		btn("Send to Claude", func() { u.showPreflight(s.c, []string{t.ID}) }),
		btn("Edit", func() { s.edit(t) }),
		btn(toggle, func() {
			s.act(func(ctx context.Context) error { return u.api.SetDone(ctx, s.c.ID, t.ID, !t.Done) })
		}),
		btn("Delete", func() {
			confirmDialog("Delete task", "Really?", func(ok bool) {
				if ok {
					s.act(func(ctx context.Context) error { return u.api.DeleteTask(ctx, s.c.ID, t.ID) })
				}
			}, u.win)
		}),
		btn("Cancel", func() {}),
	)
	pop = widget.NewModalPopUp(box, u.win.Canvas())
	s.sheet = pop
	pop.Show()
}

func (s *tasksScreen) edit(t remoteapi.Task) {
	u := s.u
	e := widget.NewMultiLineEntry()
	e.SetText(t.Text)
	e.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm("Edit task", "Save", "Cancel", e, func(ok bool) {
		text := strings.TrimSpace(e.Text)
		if !ok || text == "" {
			return
		}
		s.act(func(ctx context.Context) error { return u.api.EditTask(ctx, s.c.ID, t.ID, text) })
	}, u.win)
	d.Resize(fyne.NewSize(300, 250))
	d.Show()
}

// showBanner shows a one-line notice under the toolbar, such as
// "Started in pb-1".
func (s *tasksScreen) showBanner(msg string) {
	s.banner.SetText(msg)
	s.banner.Show()
}
