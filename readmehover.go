package main

import (
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// Hovering a component node in the graph pops out its README's title (the
// first heading) and first paragraph beside the node.

// readmeBrief is the title and first paragraph of a README.
type readmeBrief struct {
	title, para string
}

func (b readmeBrief) empty() bool { return b.title == "" && b.para == "" }

// readmeBriefOf extracts the first heading and the first paragraph after it
// (or the first paragraph, if there is no heading) from markdown. Code
// fences, HTML comments, badge/image-only lines, and further headings are
// skipped over or end the paragraph.
func readmeBriefOf(md string) readmeBrief {
	var b readmeBrief
	var para []string
	fence, comment := false, false
	for _, line := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case comment:
			if strings.Contains(t, "-->") {
				comment = false
			}
			continue
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			fence = !fence
			if len(para) > 0 {
				return b.withPara(para)
			}
			continue
		case fence:
			continue
		case strings.HasPrefix(t, "<!--"):
			comment = !strings.Contains(t, "-->")
			continue
		}
		if strings.HasPrefix(t, "#") {
			h := strings.TrimSpace(strings.TrimLeft(t, "#"))
			if len(para) > 0 {
				return b.withPara(para)
			}
			if b.title == "" && h != "" {
				b.title = h
			}
			continue
		}
		if t == "" || strings.HasPrefix(t, "![") || strings.HasPrefix(t, "[![") {
			if len(para) > 0 {
				return b.withPara(para)
			}
			continue
		}
		para = append(para, t)
	}
	return b.withPara(para)
}

func (b readmeBrief) withPara(p []string) readmeBrief {
	b.para = strings.Join(p, " ")
	return b
}

// readmeBriefCache holds parsed briefs by component folder, so hovering
// doesn't reread the disk.
var readmeBriefCache = struct {
	sync.Mutex
	m map[string]briefEntry
}{m: map[string]briefEntry{}}

type briefEntry struct {
	b  readmeBrief
	at time.Time
}

const readmeBriefTTL = time.Minute

// readmeBriefFor returns the cached brief for dir, reading it if missing or
// stale. It blocks on disk: call it off the UI thread.
func readmeBriefFor(dir string) readmeBrief {
	readmeBriefCache.Lock()
	e, ok := readmeBriefCache.m[dir]
	readmeBriefCache.Unlock()
	if ok && time.Since(e.at) < readmeBriefTTL {
		return e.b
	}
	var b readmeBrief
	if md, _, err := readReadme(dir); err == nil {
		b = readmeBriefOf(md)
	}
	readmeBriefCache.Lock()
	readmeBriefCache.m[dir] = briefEntry{b, time.Now()}
	readmeBriefCache.Unlock()
	return b
}

// readmeHover is the one popout shown at a time (UI thread only).
var readmeHover struct {
	pop *widget.PopUp
	w   *nodeWidget // node it is for, or nil
}

// hideReadmeHover removes the popout, and cancels one still loading.
func hideReadmeHover() {
	readmeHover.w = nil
	if readmeHover.pop != nil {
		readmeHover.pop.Hide()
		readmeHover.pop = nil
	}
}

// showReadmeHover pops out w's component's README brief beside the node,
// if it is a component node with a README.
func showReadmeHover(w *nodeWidget) {
	hideReadmeHover()
	c := w.n.comp
	if c == nil || c.Path == "" {
		return
	}
	readmeHover.w = w
	dir := c.Path
	go func() {
		b := readmeBriefFor(dir)
		fyne.Do(func() {
			if readmeHover.w != w || b.empty() {
				return // moved off meanwhile, or nothing to show
			}
			placeReadmeHover(w, b)
		})
	}()
}

func placeReadmeHover(w *nodeWidget, b readmeBrief) {
	cv := w.g.u.win.Canvas()
	para := widget.NewLabel(b.para)
	para.Wrapping = fyne.TextWrapWord
	title := widget.NewLabelWithStyle(b.title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.Wrapping = fyne.TextWrapWord
	box := widget.NewPopUp(fyne.NewContainerWithLayout(fixedWidthVBox{320}, title, para), cv)
	size := box.MinSize()

	d := fyne.CurrentApp().Driver()
	pos := d.AbsolutePositionForObject(w)
	nodeSize := w.Size()
	x := pos.X + nodeSize.Width + 8
	y := pos.Y
	cs := cv.Size()
	if x+size.Width > cs.Width { // no room on the right: put it on the left
		x = pos.X - size.Width - 8
	}
	x = max(0, min(x, cs.Width-size.Width))
	y = max(0, min(y, cs.Height-size.Height))
	box.ShowAtPosition(fyne.NewPos(x, y))
	readmeHover.pop = box
}

// fixedWidthVBox stacks its children vertically at a fixed width.
type fixedWidthVBox struct{ width float32 }

func (l fixedWidthVBox) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var h float32
	for _, o := range objs {
		o.Resize(fyne.NewSize(l.width, o.MinSize().Height))
		h += o.MinSize().Height
	}
	return fyne.NewSize(l.width, h)
}

func (l fixedWidthVBox) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	var y float32
	for _, o := range objs {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h
	}
}
