package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const pickerResults = 100

// PathPicker is a text box with a live fuzzy finder over the directories in
// $HOME underneath it. The best match is selected as you type; Up/Down move
// the selection and Enter submits it. A literal path (/… or ~/…) is completed
// from the filesystem directly.
type PathPicker struct {
	widget.BaseWidget

	OnSubmit func(path string) // Enter pressed with a valid selection
	OnTab    func()            // optional; Tab in the text box calls it

	win     fyne.Window
	entry   *pickerEntry
	list    *widget.List
	status  *widget.Label
	content fyne.CanvasObject

	mu      sync.Mutex
	results []match
	sel     int
	gen     int

	onValid  func(error)
	lastErr  error
	unsub    func()
	debounce *time.Timer
}

var _ fyne.Validatable = (*PathPicker)(nil)

func NewPathPicker(win fyne.Window) *PathPicker {
	p := &PathPicker{win: win, sel: -1}
	p.ExtendBaseWidget(p)

	p.entry = newPickerEntry(p)
	p.entry.SetPlaceHolder("type to search your home folder, or a path like ~/src/…")
	p.entry.OnChanged = func(string) { p.search() }

	p.list = widget.NewList(
		func() int {
			p.mu.Lock()
			defer p.mu.Unlock()
			return len(p.results)
		},
		func() fyne.CanvasObject {
			name := widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			return container.NewBorder(nil, nil, name, nil, NewPathLabel(""))
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			p.mu.Lock()
			if id >= len(p.results) {
				p.mu.Unlock()
				return
			}
			path := p.results[id].path
			p.mu.Unlock()
			row := o.(*fyne.Container)
			row.Objects[1].(*widget.Label).SetText(filepath.Base(path))
			row.Objects[0].(*PathLabel).SetPath(tildePath(filepath.Dir(path)))
		},
	)
	p.list.OnSelected = func(id widget.ListItemID) {
		p.mu.Lock()
		p.sel = id
		p.mu.Unlock()
		p.validate()
		p.win.Canvas().Focus(p.entry)
	}

	p.status = widget.NewLabel("")
	p.status.Importance = widget.LowImportance
	p.status.Truncation = fyne.TextTruncateEllipsis

	browse := widget.NewButtonWithIcon("", theme.FolderOpenIcon(), p.browse)
	browse.Importance = widget.LowImportance

	sizer := canvas.NewRectangle(nil)
	sizer.SetMinSize(fyne.NewSize(560, 300))
	p.content = container.NewBorder(
		container.NewBorder(nil, nil, nil, browse, p.entry),
		p.status, nil, nil,
		container.NewStack(sizer, p.list),
	)

	homeIndex.Refresh()
	p.unsub = homeIndex.Subscribe(func() { fyne.Do(p.search) })
	p.search()
	return p
}

func (p *PathPicker) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(p.content)
}

// Entry returns the text box, e.g. to focus it.
func (p *PathPicker) Entry() fyne.Focusable { return p.entry }

// Close stops listening for index updates; call when the dialog closes.
func (p *PathPicker) Close() {
	if p.unsub != nil {
		p.unsub()
		p.unsub = nil
	}
}

// Path returns the selected directory, or "" if there is none.
func (p *PathPicker) Path() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sel >= 0 && p.sel < len(p.results) {
		return p.results[p.sel].path
	}
	return ""
}

func (p *PathPicker) Validate() error {
	path := p.Path()
	if path == "" {
		if p.entry.Text == "" {
			return errors.New("choose a folder")
		}
		return errors.New("no matching folder")
	}
	if _, err := os.Stat(path); err != nil {
		return errors.New("path does not exist")
	}
	return nil
}

func (p *PathPicker) SetOnValidationChanged(f func(error)) { p.onValid = f }

func (p *PathPicker) validate() {
	err := p.Validate()
	if (err == nil) != (p.lastErr == nil) && p.onValid != nil {
		p.onValid(err)
	}
	p.lastErr = err
	p.updateStatus()
}

func (p *PathPicker) updateStatus() {
	dirs, scanning := homeIndex.Snapshot()
	path := p.Path()
	msg := "↑↓ choose · Enter to confirm"
	if path != "" {
		msg = tildePath(path) + "  ·  " + msg
	} else if p.entry.Text != "" {
		msg = "No matching folders"
	}
	if scanning {
		msg += fmt.Sprintf("  ·  indexing… %d folders", len(dirs))
	}
	p.status.SetText(msg)
}

// search reruns the query in the background; only the newest result is shown.
func (p *PathPicker) search() {
	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.mu.Unlock()
	q := p.entry.Text

	if p.debounce != nil {
		p.debounce.Stop()
	}
	p.debounce = time.AfterFunc(30*time.Millisecond, func() {
		res := searchPaths(q, pickerResults)
		fyne.Do(func() {
			p.mu.Lock()
			if gen != p.gen {
				p.mu.Unlock()
				return
			}
			// Keep the selected path selected if it's still there (e.g. when
			// the index grows), otherwise select the best match.
			prev := ""
			if p.sel >= 0 && p.sel < len(p.results) {
				prev = p.results[p.sel].path
			}
			p.results = res
			p.sel = -1
			if len(res) > 0 {
				p.sel = 0
				for i, m := range res {
					if m.path == prev {
						p.sel = i
						break
					}
				}
			}
			sel := p.sel
			p.mu.Unlock()

			p.list.UnselectAll()
			p.list.Refresh()
			if sel >= 0 {
				p.list.Select(sel)
				p.list.ScrollTo(sel)
			} else {
				p.list.ScrollToTop()
			}
			p.validate()
		})
	})
}

func (p *PathPicker) move(delta int) {
	p.mu.Lock()
	n, sel := len(p.results), p.sel
	p.mu.Unlock()
	if n == 0 {
		return
	}
	sel = max(0, min(n-1, sel+delta))
	p.list.Select(sel)
	p.list.ScrollTo(sel)
}

func (p *PathPicker) submit() {
	if p.Validate() == nil && p.OnSubmit != nil {
		p.OnSubmit(p.Path())
	}
}

func (p *PathPicker) browse() {
	d := dialog.NewFolderOpen(func(lu fyne.ListableURI, err error) {
		if err != nil || lu == nil {
			return
		}
		p.entry.SetText(tildePath(lu.Path()))
		p.win.Canvas().Focus(p.entry)
	}, p.win)
	d.Resize(fyne.NewSize(800, 560))
	modals.show(d)
}

// pickerEntry forwards navigation keys to the picker.
type pickerEntry struct {
	widget.Entry
	p *PathPicker
}

func newPickerEntry(p *PathPicker) *pickerEntry {
	e := &pickerEntry{p: p}
	e.ExtendBaseWidget(e)
	return e
}

// AcceptsTab makes Tab reach TypedKey rather than moving focus, when the
// picker has a use for it.
func (e *pickerEntry) AcceptsTab() bool { return e.p.OnTab != nil }

func (e *pickerEntry) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyTab:
		if e.p.OnTab != nil {
			e.p.OnTab()
			return
		}
		e.Entry.TypedKey(k)
	case fyne.KeyEscape:
		if !modals.closeTop() {
			e.Entry.TypedKey(k)
		}
	case fyne.KeyDown:
		e.p.move(1)
	case fyne.KeyUp:
		e.p.move(-1)
	case fyne.KeyPageDown:
		e.p.move(8)
	case fyne.KeyPageUp:
		e.p.move(-8)
	case fyne.KeyReturn, fyne.KeyEnter:
		e.p.submit()
	default:
		e.Entry.TypedKey(k)
	}
}
