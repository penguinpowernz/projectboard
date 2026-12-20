package main

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The statements of work page lists every statement of work of every
// component on the board with its current status and progress, the most
// recently used first. Clicking a row opens the statement of work.

const viewSoWs = "sows"

// sowsColumns: statement of work, status, progress, project, component.
var sowsColumns = []float32{0.28, 0.14, 0.18, 0.2, 0.2}

// Statuses of a statement of work.
const (
	sowStatusEmpty      = "Empty"
	sowStatusNotStarted = "Not started"
	sowStatusInProgress = "In progress"
	sowStatusDone       = "Done"
	sowStatusPlaying    = "Playing"
)

// status is where s stands: Empty with no tasks (ignored ones don't
// count), Not started with none done or in progress, Done with all done,
// else In progress.
func (s *SoW) status() string {
	total, ignored, _ := s.taskCounts()
	done, started := 0, false
	if s != nil {
		for _, p := range s.Phases {
			for _, t := range p.Tasks {
				if t.Done && !t.Ignored {
					done++
				}
				if t.inProgress() && !t.Ignored {
					started = true
				}
			}
		}
	}
	switch active := total - ignored; {
	case active <= 0:
		return sowStatusEmpty
	case done == 0 && !started:
		return sowStatusNotStarted
	case done >= active:
		return sowStatusDone
	}
	return sowStatusInProgress
}

// progress is how many of s's tasks that count are done, e.g. "3 / 5".
func (s *SoW) progress() string {
	total, ignored, _ := s.taskCounts()
	done := 0
	if s != nil {
		for _, p := range s.Phases {
			for _, t := range p.Tasks {
				if t.Done && !t.Ignored {
					done++
				}
			}
		}
	}
	return fmt.Sprintf("%d / %d tasks", done, total-ignored)
}

// sowsPage is the statements of work page.
type sowsPage struct {
	pane   *fyne.Container
	title  *widget.Label
	filter *widget.Entry
	rows   *fyne.Container
	empty  *widget.Label
}

// sowsRow is one statement of work and whose it is.
type sowsRow struct {
	sow  *SoW
	proj *Project // nil if none
	comp *Component
}

func (u *ui) buildSoWsPage() *sowsPage {
	p := &sowsPage{}
	p.title = widget.NewLabelWithStyle("Statements of work", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.title.SizeName = theme.SizeNameSubHeadingText
	p.filter = widget.NewEntry()
	p.filter.SetPlaceHolder("filter by name, status, project or component…")
	p.filter.OnChanged = func(string) { u.refreshSoWsPage() }
	head := container.NewVBox(p.title, p.filter)
	bold := func(s string) fyne.CanvasObject {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	cols := container.New(&columnsLayout{widths: sowsColumns}, bold("Statement of work"), bold("Status"),
		bold("Progress"), bold("Project"), bold("Component"))
	p.rows = container.NewVBox()
	p.empty = widget.NewLabel("")
	p.empty.Alignment = fyne.TextAlignCenter
	p.empty.Importance = widget.LowImportance
	hint := widget.NewLabel("click a row to open the statement of work")
	hint.Importance = widget.LowImportance
	p.pane = container.NewBorder(container.NewVBox(container.NewPadded(head), cols, widget.NewSeparator()),
		hint, nil, nil, container.NewVScroll(container.NewVBox(p.rows, p.empty)))
	p.pane.Hide()
	return p
}

// sowsRows lists every statement of work on the board, the most recently
// used first.
func (u *ui) sowsRows() []sowsRow {
	var rows []sowsRow
	for _, c := range u.board.Components {
		ctx := u.board.ContextFor("c:" + c.ID)
		if ctx == nil {
			continue
		}
		for i, s := range ctx.SoWs {
			if i >= sowMaxPerComp {
				break
			}
			rows = append(rows, sowsRow{sow: s, proj: u.board.Project(c.ProjectID), comp: c})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].sow.Used > rows[j].sow.Used })
	return rows
}

// sowStatusOf is the status of s now, including that it is being played.
func (u *ui) sowStatusOf(s *SoW) string {
	if u.sowPlaying(s.ID) {
		return sowStatusPlaying
	}
	return s.status()
}

// refreshSoWsPage redraws the page from the board.
func (u *ui) refreshSoWsPage() {
	p := u.sowsPage
	if p == nil {
		return
	}
	all := u.sowsRows()
	words := strings.Fields(strings.ToLower(p.filter.Text))
	p.rows.Objects = p.rows.Objects[:0]
	for _, r := range all {
		status := u.sowStatusOf(r.sow)
		hay := strings.ToLower(r.sow.Name + " " + status + " " + componentTitle(r.comp))
		if r.proj != nil {
			hay += " " + strings.ToLower(strings.Join(u.board.ProjectPath(r.proj), " "))
		}
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			p.rows.Add(u.sowRowView(r, status))
		}
	}
	p.rows.Refresh()
	p.title.SetText(fmt.Sprintf("Statements of work · %d", len(all)))
	switch {
	case len(all) == 0:
		p.empty.SetText("No statements of work yet. Create one from a component's actions (s).")
		p.empty.Show()
	case len(p.rows.Objects) == 0:
		p.empty.SetText("Nothing matches.")
		p.empty.Show()
	default:
		p.empty.Hide()
	}
}

func (u *ui) sowRowView(r sowsRow, status string) fyne.CanvasObject {
	var col color.Color
	projName := "—"
	if r.proj != nil {
		col = parseHex(r.proj.Color)
		projName = strings.Join(u.board.ProjectPath(r.proj), " › ")
	}
	cell := func(s string) fyne.CanvasObject {
		l := widget.NewLabel(s)
		l.Truncation = fyne.TextTruncateEllipsis
		return l
	}
	name := r.sow.Name
	if strings.TrimSpace(name) == "" {
		name = sowDefaultName
	}
	row := container.New(&columnsLayout{widths: sowsColumns}, cell(name), cell(status), cell(r.sow.progress()),
		colourChip(projName, col), colourChip(componentTitle(r.comp), col))
	comp, id := r.comp, r.sow.ID
	card := newDoubleTapCard(row, func() { u.openSoW(comp, id) })
	card.onPress = func() { u.openSoW(comp, id) }
	return card
}
