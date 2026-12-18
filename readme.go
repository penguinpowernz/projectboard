package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The component page (componentinfo.go) shows the README.md from the
// component's folder, rendered as markdown (task 64).

// readmeNames are the file names tried, in order, in a component's folder.
var readmeNames = []string{"README.md", "readme.md", "Readme.md", "README.markdown", "readme.markdown"}

// readmeMaxBytes caps how much of a README is read and rendered, so a huge
// file can't stall the page.
const readmeMaxBytes = 512 << 10

// readReadme returns the markdown of the README in dir, at most
// readmeMaxBytes of it (truncated reports a cut), or an error if there is
// none. Only regular files are read: a FIFO or device named README.md
// would block or never end.
func readReadme(dir string) (md string, truncated bool, err error) {
	if dir == "" {
		return "", false, os.ErrNotExist
	}
	for _, name := range readmeNames {
		p := filepath.Join(dir, name)
		st, err := os.Stat(p) // follows a symlink to what it names
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			return "", false, err
		}
		b, err := io.ReadAll(io.LimitReader(f, readmeMaxBytes+1))
		f.Close()
		if err != nil {
			return "", false, err
		}
		if len(b) > readmeMaxBytes {
			return string(b[:readmeMaxBytes]), true, nil
		}
		return string(b), false, nil
	}
	return "", false, os.ErrNotExist
}

// readmeSegments renders a README read by readReadme as rich text, or a
// note saying there is none. Images are shown as their alt text rather than loaded:
// a README from someone else's repository could otherwise make the board
// fetch remote URLs (tracking pixels) or read arbitrary local files.
func readmeSegments(md string, truncated bool, err error) []widget.RichTextSegment {
	switch {
	case errors.Is(err, os.ErrNotExist):
		md = "*No README.md in this folder.*"
	case err != nil:
		md = "*Couldn't read the README: " + err.Error() + "*"
	case truncated:
		md += "\n\n*… (README cut short: only the first 512 KiB is shown)*"
	}
	rt := widget.NewRichTextFromMarkdown(md)
	return stripImages(rt.Segments)
}

// stripImages replaces every image segment, however deeply nested, with
// a text segment naming it.
func stripImages(segs []widget.RichTextSegment) []widget.RichTextSegment {
	for i, s := range segs {
		switch t := s.(type) {
		case *widget.ImageSegment:
			label := "[image]"
			if t.Title != "" {
				label = "[image: " + t.Title + "]"
			}
			segs[i] = &widget.TextSegment{Text: label, Style: widget.RichTextStyleEmphasis}
		case *widget.ParagraphSegment:
			t.Texts = stripImages(t.Texts)
		case *widget.ListSegment:
			t.Items = stripImages(t.Items)
		}
	}
	return segs
}

// trailingLayout puts a button (the second object) right after a label
// (the first), rather than at the far edge of the row. The label gets its
// one-line width or, if that doesn't fit, all the width the button leaves
// (a wrapping label then wraps).
type trailingLayout struct{}

func (trailingLayout) natural(o fyne.CanvasObject) float32 {
	if l, ok := o.(*widget.Label); ok {
		pad := theme.InnerPadding()
		return fyne.MeasureText(l.Text, theme.TextSize(), l.TextStyle).Width + 2*pad
	}
	return o.MinSize().Width
}

func (t trailingLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) < 2 {
		return
	}
	bw := objs[1].MinSize().Width
	w := max(0, min(t.natural(objs[0]), size.Width-bw))
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(fyne.NewSize(w, size.Height))
	objs[1].Move(fyne.NewPos(w, 0))
	objs[1].Resize(fyne.NewSize(bw, size.Height))
}

func (trailingLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) < 2 {
		return fyne.NewSize(0, 0)
	}
	a, b := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(a.Width+b.Width, max(a.Height, b.Height))
}

// twoThirdsLayout gives the first object two thirds of the width and the
// second the last third, both the full height.
type twoThirdsLayout struct{}

func (twoThirdsLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) < 2 {
		return
	}
	left := size.Width * 2 / 3
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(fyne.NewSize(left, size.Height))
	objs[1].Move(fyne.NewPos(left, 0))
	objs[1].Resize(fyne.NewSize(size.Width-left, size.Height))
}

func (twoThirdsLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) < 2 {
		return fyne.NewSize(0, 0)
	}
	a, b := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(max(a.Width*3/2, b.Width*3), max(a.Height, b.Height))
}

// readmeMeasure is the line length, in characters, the README modal is
// sized for: a comfortable reading width at the theme's text size.
const readmeMeasure = 80

// readmeModalWidth is the README modal's width: as narrow as it can be
// while still fitting readmeMeasure characters of body text at the
// theme's (zoomed) text size, plus the dialog's and the scroller's
// padding, but never wider than the window.
func (u *ui) readmeModalWidth() float32 {
	text := fyne.MeasureText(strings.Repeat("n", readmeMeasure), theme.TextSize(), fyne.TextStyle{}).Width
	w := text + 6*theme.InnerPadding() + theme.ScrollBarSize()
	if win := u.win.Canvas().Size(); win.Width > 0 {
		w = min(w, win.Width*0.95)
	}
	return w
}

// showReadmeModal shows c's README rendered as markdown in a floating
// modal, sized by readmeModalWidth and most of the window's height. It is
// opened with Shift+P on a component's actions (graph bar or actions
// modal); p (or P again) closes it and opens the component page, and the
// arrow and page keys scroll it.
func (u *ui) showReadmeModal(c *Component) {
	rt := widget.NewRichText()
	rt.Wrapping = fyne.TextWrapWord
	rt.ParseMarkdown("*Loading README…*")
	scroll := container.NewVScroll(rt)

	hint := widget.NewLabel("P opens the component page · Esc to close")
	hint.Importance = widget.LowImportance
	content := container.NewBorder(NewPathLabel(tildePath(c.Path)), hint, nil, nil, scroll)

	title := c.Name
	if strings.TrimSpace(title) == "" {
		title = "README"
	}
	d := newCustomDialog(title, "Close", content, u.win)
	h := float32(0)
	if win := u.win.Canvas().Size(); win.Height > 0 {
		h = win.Height * 0.9
	}
	d.Resize(fyne.NewSize(u.readmeModalWidth(), h))

	open := true
	d.SetOnClosed(func() { open = false })
	go func() {
		md, truncated, err := readReadme(c.Path)
		fyne.Do(func() {
			if !open {
				return
			}
			rt.Segments = readmeSegments(md, truncated, err)
			rt.Refresh()
		})
	}()

	scrollBy := func(dy float32) {
		bottom := max(0, rt.MinSize().Height-scroll.Size().Height)
		y := max(0, min(bottom, scroll.Offset.Y+dy))
		scroll.ScrollToOffset(fyne.NewPos(0, y))
	}
	line := theme.TextSize() * 3
	modals.showWithKeys(d, func(r rune) bool {
		if unicode.ToLower(r) == 'p' {
			d.Hide()
			u.showInfoPage(c)
			return true
		}
		return false
	}, func(k *fyne.KeyEvent) bool {
		page := scroll.Size().Height * 0.9
		switch k.Name {
		case fyne.KeyDown:
			scrollBy(line)
		case fyne.KeyUp:
			scrollBy(-line)
		case fyne.KeyPageDown, fyne.KeySpace:
			scrollBy(page)
		case fyne.KeyPageUp:
			scrollBy(-page)
		case fyne.KeyHome:
			scroll.ScrollToTop()
		case fyne.KeyEnd:
			scroll.ScrollToBottom()
		default:
			return false
		}
		return true
	})
}
