package main

import (
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The projects page lists every project as a coloured card; tapping one opens
// its project page, which shows that project's components as cards.
const (
	viewProjects = "projects"
	viewProject  = "project"

	// projectColourPref says how much of the project page takes the
	// project's colour: projectColourHeader or projectColourPage.
	projectColourPref   = "projectPageColour"
	projectColourHeader = "header"
	projectColourPage   = "page"
)

var projectColourOptions = []string{"Header only", "Whole page"}

func projectColourMode(a fyne.App) string {
	if a.Preferences().String(projectColourPref) == projectColourPage {
		return projectColourPage
	}
	return projectColourHeader
}

// projectPages holds the panes of the projects page and the project page.
type projectPages struct {
	projectID string // project shown on the project page

	listPane *fyne.Container // projects page
	listGrid *fyne.Container
	listHint *fyne.Container

	pagePane  *fyne.Container // project page
	pageBg    *canvas.Rectangle
	headBg    *canvas.Rectangle
	headTitle *widget.Label
	back      *widget.Button
	subHead   *widget.Label // "Sub-projects", shown when there are any
	subGrid   *fyne.Container
	compHead  *widget.Label // "Components", shown with sub-projects
	pageGrid  *fyne.Container
	pageHint  *fyne.Container
}

func (u *ui) buildProjectPages() *projectPages {
	pp := &projectPages{}

	// Projects page.
	pp.listGrid = container.NewGridWrap(cardSize())
	listHint := widget.NewLabel("No projects yet.\nPress Ctrl+N to create one.")
	listHint.Alignment = fyne.TextAlignCenter
	pp.listHint = container.NewCenter(listHint)
	title := widget.NewLabelWithStyle("Projects", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	newProj := widget.NewButtonWithIcon("New project", theme.ContentAddIcon(), func() { u.projectDialog(nil) })
	newProj.Importance = widget.LowImportance
	listHead := container.NewBorder(nil, nil, nil, newProj, title)
	pp.listPane = container.NewBorder(container.NewPadded(listHead), nil, nil, nil,
		container.NewStack(container.NewVScroll(container.NewPadded(pp.listGrid)), pp.listHint))

	// Project page.
	pp.pageBg = canvas.NewRectangle(color.Transparent)
	pp.headBg = canvas.NewRectangle(color.Transparent)
	pp.headBg.CornerRadius = 8
	pp.headTitle = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	pp.headTitle.Truncation = fyne.TextTruncateEllipsis
	// Back goes up to the parent project, or to the projects page.
	back := widget.NewButtonWithIcon("Projects", theme.NavigateBackIcon(), func() {
		if p := u.board.Project(pp.projectID); p != nil {
			if parent := u.board.Project(p.ParentID); parent != nil {
				u.showProjectPage(parent)
				return
			}
		}
		u.setView(viewProjects)
	})
	back.Importance = widget.LowImportance
	pp.back = back
	edit := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), func() {
		if p := u.board.Project(pp.projectID); p != nil {
			u.projectDialog(p)
		}
	})
	edit.Importance = widget.LowImportance
	addSub := widget.NewButtonWithIcon("Sub-project", theme.ContentAddIcon(), func() {
		if u.board.Project(pp.projectID) != nil {
			u.projectDialogIn(nil, pp.projectID)
		}
	})
	addSub.Importance = widget.LowImportance
	head := container.NewStack(pp.headBg, container.NewPadded(
		container.NewBorder(nil, nil, back, container.NewHBox(addSub, edit), pp.headTitle)))
	pp.subHead = widget.NewLabelWithStyle("Sub-projects", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	pp.subGrid = container.NewGridWrap(cardSize())
	pp.compHead = widget.NewLabelWithStyle("Components", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	pp.pageGrid = container.NewGridWrap(cardSize())
	pageHint := widget.NewLabel("This project has no components yet.\nPress Ctrl+N to add one.")
	pageHint.Alignment = fyne.TextAlignCenter
	pp.pageHint = container.NewCenter(pageHint)
	body := container.NewVBox(pp.subHead, pp.subGrid, pp.compHead, pp.pageGrid)
	pp.pagePane = container.NewStack(pp.pageBg, container.NewBorder(container.NewPadded(head), nil, nil, nil,
		container.NewStack(container.NewVScroll(container.NewPadded(body)), pp.pageHint)))

	pp.listPane.Hide()
	pp.pagePane.Hide()
	return pp
}

// showProjectPage opens the project page for p, showing its components.
func (u *ui) showProjectPage(p *Project) {
	if p == nil {
		u.setView(viewProjects)
		return
	}
	u.pages.projectID = p.ID
	u.setView(viewProject)
	u.selectProject(p.ID) // new components default to this project
}

// refreshProjectPages rebuilds whichever of the two pages is showing.
func (u *ui) refreshProjectPages() {
	pp := u.pages
	switch u.view {
	case viewProjects:
		// Only top-level projects; sub-projects are on their parent's page.
		roots := u.board.SubProjects("")
		objs := make([]fyne.CanvasObject, 0, len(roots))
		for _, p := range roots {
			objs = append(objs, u.projectCard(p))
		}
		setGridCards(pp.listGrid, objs)
		showIf(pp.listHint, len(objs) == 0)

	case viewProject:
		if u.board.Project(u.filter) != nil {
			pp.projectID = u.filter // follow project picks in the sidebar
		}
		p := u.board.Project(pp.projectID)
		if p == nil { // deleted while shown
			u.setView(viewProjects)
			return
		}
		pp.headTitle.SetText(strings.Join(u.board.ProjectPath(p), " › "))
		if parent := u.board.Project(p.ParentID); parent != nil {
			pp.back.SetText(parent.Name)
		} else {
			pp.back.SetText("Projects")
		}
		col := parseHex(p.Color)
		pp.headBg.FillColor = withAlpha(col, 0xaa)
		pp.pageBg.FillColor = color.Transparent
		if projectColourMode(u.app) == projectColourPage {
			pp.pageBg.FillColor = withAlpha(col, 0x40)
		}
		pp.headBg.Refresh()
		pp.pageBg.Refresh()

		var subs []fyne.CanvasObject
		for _, sp := range u.board.SubProjects(p.ID) {
			subs = append(subs, u.projectCard(sp))
		}
		setGridCards(pp.subGrid, subs)
		hasSubs := len(subs) > 0
		showIf(pp.subHead, hasSubs)
		showIf(pp.subGrid, hasSubs)
		showIf(pp.compHead, hasSubs)

		var objs []fyne.CanvasObject
		for _, c := range u.board.Components {
			if c.ProjectID == p.ID {
				objs = append(objs, u.card(c))
			}
		}
		setGridCards(pp.pageGrid, objs)
		showIf(pp.pageHint, len(objs) == 0 && !hasSubs)
	}
}

// setGridCards fills a card grid, sizing cells for the current zoom and
// never smaller than a card needs.
func setGridCards(grid *fyne.Container, objs []fyne.CanvasObject) {
	cell := cardSize()
	for _, o := range objs {
		cell = cell.Max(o.MinSize())
	}
	grid.Layout = layout.NewGridWrapLayout(cell)
	grid.Objects = objs
	grid.Refresh()
}

func showIf(o fyne.CanvasObject, show bool) {
	if show {
		o.Show()
	} else {
		o.Hide()
	}
}

// projectCard is a project's card on the projects page.
func (u *ui) projectCard(p *Project) fyne.CanvasObject {
	col := parseHex(p.Color)
	bg := canvas.NewRectangle(withAlpha(col, 0x55))
	bg.CornerRadius = 10
	bg.StrokeColor = col
	bg.StrokeWidth = 2
	bar := canvas.NewRectangle(col)
	bar.CornerRadius = 4
	bar.SetMinSize(fyne.NewSize(0, 10))

	name := widget.NewLabelWithStyle(p.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.Truncation = fyne.TextTruncateEllipsis
	n := u.countIn(p.ID)
	summary := fmt.Sprintf("%d component%s", n, plural(n))
	if k := len(u.board.SubProjects(p.ID)); k > 0 {
		summary += fmt.Sprintf(", %d sub-project%s", k, plural(k))
	}
	count := widget.NewLabel(summary)
	count.Importance = widget.LowImportance

	content := container.NewVBox(bar, name, count)
	return newTapCard(container.NewStack(bg, container.NewPadded(content)),
		func() { u.showProjectPage(p) },
		func(pos fyne.Position) {
			menu := fyne.NewMenu("",
				fyne.NewMenuItem("Open", func() { u.showProjectPage(p) }),
				fyne.NewMenuItem("Edit…", func() { u.projectDialog(p) }),
				fyne.NewMenuItem("New sub-project…", func() { u.projectDialogIn(nil, p.ID) }),
				fyne.NewMenuItemSeparator(),
				fyne.NewMenuItem("Delete", func() { u.deleteProject(p) }),
			)
			widget.ShowPopUpMenuAtPosition(menu, u.win.Canvas(), pos)
		})
}

// tapCard makes any content clickable, with an optional right-click action.
type tapCard struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	onTap    func()
	onMenuAt func(fyne.Position)
}

var (
	_ fyne.Tappable          = (*tapCard)(nil)
	_ fyne.SecondaryTappable = (*tapCard)(nil)
	_ desktop.Cursorable     = (*tapCard)(nil)
)

func newTapCard(content fyne.CanvasObject, onTap func(), onMenuAt func(fyne.Position)) *tapCard {
	t := &tapCard{content: content, onTap: onTap, onMenuAt: onMenuAt}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tapCard) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.content)
}

func (t *tapCard) Tapped(*fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap()
	}
}

func (t *tapCard) TappedSecondary(ev *fyne.PointEvent) {
	if t.onMenuAt != nil {
		t.onMenuAt(ev.AbsolutePosition)
	}
}

func (t *tapCard) Cursor() desktop.Cursor { return desktop.PointerCursor }
