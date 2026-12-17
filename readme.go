package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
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
