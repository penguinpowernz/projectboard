package main

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// A sectionList stacks collapsible sections: the context drawer's (notes,
// tasks, the wiki, the component modules…) and the component page's third
// column. Clicking a section's header opens or closes it. While a section
// is closed its header also shows up and down buttons and a drag handle:
// the buttons move it past the next shown section, and dragging the header
// drops it on another section's place. Open sections can't be moved, so
// their headers can be clicked and their bodies used without moving them
// by accident.
//
// Each list remembers its order and which sections are closed in the app's
// preferences, under its own name ("drawer", "page"), by section id. Saved
// ids no longer made are dropped; new ids go to their default place.
type sectionList struct {
	widget.BaseWidget

	prefs fyne.Preferences // nil: nothing is remembered
	place string           // preferences name
	frame func(s *section) fyne.CanvasObject

	byID     map[string]*section
	defaults []string // ids in the order added
	order    []string // ids in the order shown, hidden ones too

	box     *fyne.Container // the sections' objects, in order
	overlay *fyne.Container
	source  *canvas.Rectangle // dims the section being dragged
	marker  *canvas.Rectangle // outlines where it will land

	dragFrom, dragTo string

	// OnToggled, if set, runs after a section is opened or closed by the
	// user.
	OnToggled func(s *section)
}

// section is one part of a sectionList.
type section struct {
	id    string
	title string
	body  fyne.CanvasObject // hidden while closed
	head  *sectionHeader
	obj   fyne.CanvasObject // what the list stacks: header and body, framed
	open  bool
	shown bool // part of what the list shows now
	list  *sectionList
}

// sectionPref is the preferences key of a list's saved order or closed
// sections.
func sectionPref(place, what string) string { return "sections." + place + "." + what }

// newSectionList makes an empty list; frame puts a section's header and
// body together (nil: one over the other). prefs may be nil.
func newSectionList(prefs fyne.Preferences, place string, frame func(s *section) fyne.CanvasObject) *sectionList {
	if frame == nil {
		frame = func(s *section) fyne.CanvasObject { return container.NewVBox(s.head, s.body) }
	}
	l := &sectionList{prefs: prefs, place: place, frame: frame, byID: map[string]*section{}, box: container.NewVBox()}
	accent := theme.Color(theme.ColorNamePrimary)
	l.source = canvas.NewRectangle(withAlpha(toNRGBA(theme.Color(theme.ColorNameBackground)), 0xaa))
	l.source.CornerRadius = 6
	l.marker = canvas.NewRectangle(color.Transparent)
	l.marker.StrokeColor = accent
	l.marker.StrokeWidth = 2
	l.marker.CornerRadius = 6
	l.overlay = container.NewWithoutLayout(l.source, l.marker)
	l.source.Hide()
	l.marker.Hide()
	l.ExtendBaseWidget(l)
	return l
}

func (l *sectionList) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(l.box, l.overlay))
}

// add appends a section, open and shown; frame overrides the list's own
// (nil keeps it). Call load once all are added.
func (l *sectionList) add(id, title string, body fyne.CanvasObject, frame func(s *section) fyne.CanvasObject) *section {
	s := &section{id: id, title: title, body: body, open: true, shown: true, list: l}
	s.head = newSectionHeader(s)
	if frame == nil {
		frame = l.frame
	}
	s.obj = frame(s)
	l.byID[id] = s
	l.defaults = append(l.defaults, id)
	return s
}

// load applies the saved order and closed sections, and lays them out.
func (l *sectionList) load() {
	var saved, closed []string
	if l.prefs != nil {
		saved = splitIDs(l.prefs.String(sectionPref(l.place, "order")))
		closed = splitIDs(l.prefs.String(sectionPref(l.place, "closed")))
	}
	l.order = mergeOrder(saved, l.defaults)
	for _, id := range closed {
		if s := l.byID[id]; s != nil {
			s.open = false
		}
	}
	l.relayout()
}

// save remembers the order and the closed sections.
func (l *sectionList) save() {
	if l.prefs == nil {
		return
	}
	var closed []string
	for _, id := range l.order {
		if !l.byID[id].open {
			closed = append(closed, id)
		}
	}
	l.prefs.SetString(sectionPref(l.place, "order"), strings.Join(l.order, ","))
	l.prefs.SetString(sectionPref(l.place, "closed"), strings.Join(closed, ","))
}

// relayout puts the sections' objects in order and shows each as it
// should be.
func (l *sectionList) relayout() {
	objs := make([]fyne.CanvasObject, 0, len(l.order))
	for _, id := range l.order {
		s := l.byID[id]
		if s.open {
			s.body.Show()
		} else {
			s.body.Hide()
		}
		if s.shown {
			s.obj.Show()
		} else {
			s.obj.Hide()
		}
		objs = append(objs, s.obj)
	}
	l.box.Objects = objs
	for _, id := range l.order {
		l.byID[id].head.update()
	}
	l.box.Refresh()
	l.Refresh()
}

// get is the section id, nil if there is none.
func (l *sectionList) get(id string) *section { return l.byID[id] }

// shownIDs is the ids of the shown sections, in order.
func (l *sectionList) shownIDs() []string {
	var out []string
	for _, id := range l.order {
		if l.byID[id].shown {
			out = append(out, id)
		}
	}
	return out
}

func (l *sectionList) isShown(id string) bool {
	s := l.byID[id]
	return s != nil && s.shown
}

// setShown shows or hides a section (e.g. a component's modules for a
// project). Hidden sections keep their place.
func (l *sectionList) setShown(id string, on bool) {
	s := l.byID[id]
	if s == nil || s.shown == on {
		return
	}
	s.shown = on
	l.relayout()
}

// setTitle changes a section's header text.
func (l *sectionList) setTitle(id, title string) {
	s := l.byID[id]
	if s == nil || s.title == title {
		return
	}
	s.title = title
	s.head.update()
}

// setOpen opens or closes a section, remembering it.
func (l *sectionList) setOpen(id string, open bool) {
	s := l.byID[id]
	if s == nil || s.open == open {
		return
	}
	s.open = open
	l.relayout()
	l.save()
	if l.OnToggled != nil {
		l.OnToggled(s)
	}
}

// step moves a closed section past the next shown one up (dir < 0) or
// down (dir > 0).
func (l *sectionList) step(id string, dir int) {
	s := l.byID[id]
	if s == nil || s.open {
		return
	}
	order, ok := stepOrder(l.order, l.isShown, id, dir)
	if !ok {
		return
	}
	l.order = order
	l.relayout()
	l.save()
}

// moveTo puts a closed section at another's place.
func (l *sectionList) moveTo(id, to string) {
	s := l.byID[id]
	if s == nil || s.open || id == to {
		return
	}
	l.order = moveOrder(l.order, id, to)
	l.relayout()
	l.save()
}

// canStep reports whether a step in dir would move id.
func (l *sectionList) canStep(id string, dir int) bool {
	_, ok := stepOrder(l.order, l.isShown, id, dir)
	return ok
}

// dragged follows a closed section's header being dragged, outlining the
// section it would land on.
func (l *sectionList) dragged(s *section, ev *fyne.DragEvent) {
	if s.open || !s.shown {
		return
	}
	if l.dragFrom != s.id {
		l.dragFrom = s.id
		l.source.Move(s.obj.Position())
		l.source.Resize(s.obj.Size())
		l.source.Show()
	}
	y := ev.AbsolutePosition.Y - fyne.CurrentApp().Driver().AbsolutePositionForObject(l.box).Y
	ids := l.shownIDs()
	spans := make([][2]float32, len(ids))
	for i, id := range ids {
		o := l.byID[id].obj
		spans[i] = [2]float32{o.Position().Y, o.Position().Y + o.Size().Height}
	}
	l.dragTo = ""
	l.marker.Hide()
	if i := spanAt(spans, y); i >= 0 {
		l.dragTo = ids[i]
		if l.dragTo != s.id {
			t := l.byID[l.dragTo].obj
			l.marker.Move(t.Position())
			l.marker.Resize(t.Size())
			l.marker.Show()
		}
	}
	l.overlay.Refresh()
}

// dragEnd drops the dragged section where the marker is.
func (l *sectionList) dragEnd(s *section) {
	from, to := l.dragFrom, l.dragTo
	l.dragFrom, l.dragTo = "", ""
	l.source.Hide()
	l.marker.Hide()
	l.overlay.Refresh()
	if from == s.id && to != "" && to != from {
		l.moveTo(from, to)
	}
}

// ------------------------------------------------------------ order logic

// splitIDs splits a saved comma-separated list of ids.
func splitIDs(s string) []string {
	var out []string
	for _, id := range strings.Split(s, ",") {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// mergeOrder is the saved order of the ids in defaults: saved ids not in
// defaults (or repeated) are dropped, and ids missing from saved go right
// after the id before them in defaults (first if they come first).
func mergeOrder(saved, defaults []string) []string {
	known := map[string]bool{}
	for _, id := range defaults {
		known[id] = true
	}
	var out []string
	seen := map[string]bool{}
	for _, id := range saved {
		if known[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for i, id := range defaults {
		if seen[id] {
			continue
		}
		seen[id] = true
		at := 0
		if i > 0 {
			at = indexOf(out, defaults[i-1]) + 1
		}
		out = append(out, "")
		copy(out[at+1:], out[at:])
		out[at] = id
	}
	return out
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

// stepOrder moves id past the next shown id in dir (-1 up, +1 down),
// reporting whether there was one. order isn't changed.
func stepOrder(order []string, shown func(string) bool, id string, dir int) ([]string, bool) {
	from := indexOf(order, id)
	if from < 0 || dir == 0 {
		return order, false
	}
	if dir > 0 {
		dir = 1
	} else {
		dir = -1
	}
	for to := from + dir; to >= 0 && to < len(order); to += dir {
		if shown(order[to]) {
			out := append([]string(nil), order...)
			moveIndex(out, from, to)
			return out, true
		}
	}
	return order, false
}

// moveOrder puts id at to's place, as dragging it onto to does; order isn't
// changed.
func moveOrder(order []string, id, to string) []string {
	out := append([]string(nil), order...)
	moveIndex(out, indexOf(out, id), indexOf(out, to))
	return out
}

// spanAt is the span (top, bottom) y falls in, the nearest one if y is
// above or below them all, or -1 if there are none.
func spanAt(spans [][2]float32, y float32) int {
	if len(spans) == 0 {
		return -1
	}
	for i, s := range spans {
		if y < s[1] {
			return i
		}
	}
	return len(spans) - 1
}

// ---------------------------------------------------------------- header

// sectionHeader is a section's heading: a chevron and the title, which a
// click opens or closes, and while closed up and down buttons and a drag
// handle for moving it.
type sectionHeader struct {
	widget.BaseWidget
	s        *section
	chevron  *widget.Icon
	label    *widget.Label
	up, down *kbButton
	handle   *widget.Icon
	controls *fyne.Container
}

var (
	_ fyne.Tappable      = (*sectionHeader)(nil)
	_ fyne.Draggable     = (*sectionHeader)(nil)
	_ desktop.Cursorable = (*sectionHeader)(nil)
)

func newSectionHeader(s *section) *sectionHeader {
	h := &sectionHeader{s: s}
	h.chevron = widget.NewIcon(theme.MenuDropDownIcon())
	h.label = widget.NewLabelWithStyle(s.title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	h.label.Truncation = fyne.TextTruncateEllipsis
	h.up = newIconButton("", theme.MoveUpIcon(), func() { s.list.step(s.id, -1) })
	h.up.Importance = widget.LowImportance
	h.down = newIconButton("", theme.MoveDownIcon(), func() { s.list.step(s.id, 1) })
	h.down.Importance = widget.LowImportance
	h.handle = widget.NewIcon(theme.MenuIcon())
	h.controls = container.NewHBox(h.up, h.down, h.handle)
	h.ExtendBaseWidget(h)
	return h
}

func (h *sectionHeader) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewBorder(nil, nil, h.chevron, h.controls, h.label))
}

// update shows the section's title and state.
func (h *sectionHeader) update() {
	s := h.s
	h.label.SetText(s.title)
	if s.open {
		h.chevron.SetResource(theme.MenuDropDownIcon())
		h.controls.Hide()
	} else {
		h.chevron.SetResource(theme.MenuExpandIcon())
		h.controls.Show()
		setEnabled(h.up, s.list.canStep(s.id, -1))
		setEnabled(h.down, s.list.canStep(s.id, 1))
	}
	h.controls.Refresh()
}

func (h *sectionHeader) Tapped(*fyne.PointEvent) { h.s.list.setOpen(h.s.id, !h.s.open) }

func (h *sectionHeader) Dragged(ev *fyne.DragEvent) { h.s.list.dragged(h.s, ev) }
func (h *sectionHeader) DragEnd()                   { h.s.list.dragEnd(h.s) }

func (h *sectionHeader) Cursor() desktop.Cursor { return desktop.PointerCursor }
