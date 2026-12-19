package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/png" // pdftoppm's pages
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The documents page (d on a component's actions) takes over the whole
// window: on the left, every markdown and PDF file in the component's
// folder, by name with the folder it is in; on the right, the one picked,
// markdown rendered as rich text and PDFs as page images (pdftoppm). A
// draggable divider splits the two, in the middle to start with; either
// side can be dragged down to nothing.
//
// Keys: Up/Down pick the previous/next document; j/k, Page Up/Down, Home
// and End (and the scroll wheel) scroll it; Shift+Up/Down make its text
// (or pages) larger/smaller; f stars or unstars it, starred documents
// floating to the top; o opens it with xdg-open; d shows it in the file
// manager, selected (cosmic-files, through the FileManager1 D-Bus API);
// Esc goes back. Documents changed in the last day carry a "new" badge.

const (
	docsMaxFiles   = 2000    // listed at most, so a huge tree can't stall the page
	docsMaxVisits  = 100000  // directory entries looked at, at most
	docsMaxBytes   = 2 << 20 // of a markdown file read and rendered
	docsPDFMaxPage = 20      // pages of a PDF rendered (each ~5 MB in memory)
	docsPDFSize    = 1100    // pixels a PDF page's longer side is rendered at
	docsPDFTimeout = time.Minute
	docsNewWithin  = 24 * time.Hour

	docsStarsPref = "docStars" // absolute paths of starred documents
	docsZoomPref  = "docZoom"  // the document's text size, relative to the app's
	docsZoomMin   = 0.5
	docsZoomMax   = 3.0
	docsZoomStep  = 0.1
)

// docsSkipDirs are folders not searched for documents: dependencies and
// build output, whose documents are someone else's. Hidden folders (.git…)
// are skipped too.
var docsSkipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, "__pycache__": true,
	"venv": true, "site-packages": true, "bower_components": true,
}

// docFile is one document found in a component's folder.
type docFile struct {
	Path    string // absolute
	Rel     string // relative to the component's folder, slash-separated
	ModTime time.Time
}

func (d docFile) isPDF() bool { return strings.EqualFold(filepath.Ext(d.Path), ".pdf") }

// isNew reports whether d was changed in the day before now.
func (d docFile) isNew(now time.Time) bool {
	return !d.ModTime.After(now) && now.Sub(d.ModTime) < docsNewWithin ||
		d.ModTime.After(now) && d.ModTime.Sub(now) < time.Minute // clock skew
}

// name is d's file name; dir the folder it is in, relative to the
// component's ("./" for its top).
func (d docFile) name() string { return filepath.Base(d.Rel) }

func (d docFile) dir() string {
	dir := filepath.ToSlash(filepath.Dir(d.Rel))
	if dir == "." {
		return "./"
	}
	return dir + "/"
}

// isDocName reports whether a file name is a document's: markdown or PDF.
func isDocName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".pdf":
		return true
	}
	return false
}

// findDocs lists the documents under root, at most docsMaxFiles of them
// (truncated reports a cut). Symlinked folders aren't followed; a
// symlinked file is listed if it names a regular file.
func findDocs(root string) (docs []docFile, truncated bool, err error) {
	root, err = filepath.Abs(root)
	if err != nil {
		return nil, false, err
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, false, err
	}
	if !st.IsDir() {
		return nil, false, fmt.Errorf("%s is not a folder", root)
	}
	// WalkDir doesn't descend into a symlink, so a component whose folder
	// is one is walked where it points; paths still start with root.
	walk, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, false, err
	}
	visits := 0
	stop := errors.New("stop")
	err = filepath.WalkDir(walk, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == walk {
				return err
			}
			return nil // unreadable: skip it
		}
		if visits++; visits > docsMaxVisits {
			truncated = true
			return stop
		}
		name := d.Name()
		if d.IsDir() {
			if p != walk && (strings.HasPrefix(name, ".") || docsSkipDirs[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !isDocName(name) {
			return nil
		}
		info, err := os.Stat(p) // follows a symlink to what it names
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			// o opens it by type: a link named like a document must
			// point at one, not at a script or .desktop file.
			target, err := filepath.EvalSymlinks(p)
			if err != nil || !isDocName(target) {
				return nil
			}
		}
		rel, err := filepath.Rel(walk, p)
		if err != nil {
			return nil
		}
		if len(docs) >= docsMaxFiles {
			truncated = true
			return stop
		}
		docs = append(docs, docFile{Path: filepath.Join(root, rel), Rel: filepath.ToSlash(rel), ModTime: info.ModTime()})
		return nil
	})
	if errors.Is(err, stop) {
		err = nil
	}
	return docs, truncated, err
}

// sortDocs orders docs: starred first, then those nearer the top of the
// folder, then by path.
func sortDocs(docs []docFile, starred func(string) bool) {
	sort.SliceStable(docs, func(i, j int) bool {
		a, b := docs[i], docs[j]
		if sa, sb := starred(a.Path), starred(b.Path); sa != sb {
			return sa
		}
		if da, db := strings.Count(a.Rel, "/"), strings.Count(b.Rel, "/"); da != db {
			return da < db
		}
		if la, lb := strings.ToLower(a.Rel), strings.ToLower(b.Rel); la != lb {
			return la < lb
		}
		return a.Rel < b.Rel
	})
}

// readDoc reads at most docsMaxBytes of the markdown file at p (truncated
// reports a cut). Only a regular file is read: a FIFO would block.
func readDoc(p string) (md string, truncated bool, err error) {
	st, err := os.Stat(p)
	if err != nil {
		return "", false, err
	}
	if !st.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s is not a regular file", filepath.Base(p))
	}
	f, err := os.Open(p)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, docsMaxBytes+1))
	if err != nil {
		return "", false, err
	}
	if len(b) > docsMaxBytes {
		return string(b[:docsMaxBytes]), true, nil
	}
	return string(b), false, nil
}

// docSegments renders markdown read by readDoc, images shown as their alt
// text (stripImages) so a document can't make the board fetch URLs.
func docSegments(md string, truncated bool, err error) []widget.RichTextSegment {
	switch {
	case err != nil:
		md = "*Couldn't read this document: " + err.Error() + "*"
	case strings.TrimSpace(md) == "":
		md = "*This document is empty.*"
	case truncated:
		md += "\n\n*… (cut short: only the first 2 MiB is shown; press o to open it)*"
	}
	return stripLinks(stripImages(widget.NewRichTextFromMarkdown(md).Segments))
}

// stripLinks turns every link that isn't to a web page or an email
// address into plain text: tapping a link hands it to xdg-open, and a
// document's file:, custom-scheme or relative links could open local
// files or start other programs.
func stripLinks(segs []widget.RichTextSegment) []widget.RichTextSegment {
	for i, s := range segs {
		switch t := s.(type) {
		case *widget.HyperlinkSegment:
			if t.URL == nil || !safeLinkScheme(t.URL.Scheme) {
				segs[i] = &widget.TextSegment{Text: t.Text, Style: widget.RichTextStyleInline}
			}
		case *widget.ParagraphSegment:
			t.Texts = stripLinks(t.Texts)
		case *widget.ListSegment:
			t.Items = stripLinks(t.Items)
		}
	}
	return segs
}

func safeLinkScheme(s string) bool {
	switch strings.ToLower(s) {
	case "http", "https", "mailto":
		return true
	}
	return false
}

// renderPDF renders the first docsPDFMaxPage pages of the PDF at p with
// pdftoppm, returning them as images; more reports pages left out.
func renderPDF(ctx context.Context, p string) (pages []image.Image, more bool, err error) {
	if !filepath.IsAbs(p) { // a relative path could start with "-": an option
		return nil, false, fmt.Errorf("not an absolute path: %s", p)
	}
	bin, err := exec.LookPath("pdftoppm")
	if err != nil {
		return nil, false, errors.New("pdftoppm (poppler-utils) is needed to show PDFs")
	}
	st, err := os.Stat(p)
	if err != nil {
		return nil, false, err
	}
	if !st.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%s is not a regular file", filepath.Base(p))
	}
	dir, err := os.MkdirTemp("", "projectboard-pdf-")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithTimeout(ctx, docsPDFTimeout)
	defer cancel()
	// One page past the limit, to know whether there are more.
	cmd := exec.CommandContext(ctx, bin, "-png", "-scale-to", fmt.Sprint(docsPDFSize),
		"-f", "1", "-l", fmt.Sprint(docsPDFMaxPage+1), p, filepath.Join(dir, "page"))
	stderr := &capped{max: 4096}
	cmd.Stderr = stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, false, fmt.Errorf("%w: %s", err, msg)
		}
		return nil, false, err
	}
	names, err := filepath.Glob(filepath.Join(dir, "page*.png"))
	if err != nil {
		return nil, false, err
	}
	sort.Strings(names) // pdftoppm zero-pads page numbers to the same width
	if len(names) > docsPDFMaxPage {
		names, more = names[:docsPDFMaxPage], true
	}
	for _, n := range names {
		f, err := os.Open(n)
		if err != nil {
			return nil, false, err
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			return nil, false, err
		}
		pages = append(pages, img)
	}
	if len(pages) == 0 {
		return nil, false, errors.New("the PDF has no pages")
	}
	return pages, more, nil
}

// showInFileManager opens the file manager on p's folder with p selected,
// through the FileManager1 D-Bus API (which cosmic-files provides); if
// that fails it opens cosmic-files (or xdg-open) on the folder.
func showInFileManager(p string, onErr func(error)) {
	if !filepath.IsAbs(p) {
		onErr(fmt.Errorf("not an absolute path: %s", p))
		return
	}
	go func() {
		uri := (&url.URL{Scheme: "file", Path: p}).String()
		if conn, err := dbus.SessionBus(); err == nil { // shared: not closed
			obj := conn.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			call := obj.CallWithContext(ctx, "org.freedesktop.FileManager1.ShowItems", 0, []string{uri}, "")
			cancel()
			if call.Err == nil {
				return
			}
		}
		bin := "cosmic-files"
		if _, err := exec.LookPath(bin); err != nil {
			bin = "xdg-open"
		}
		startDetached(exec.Command(bin, filepath.Dir(p)), onErr)
	}()
}

// openWithDefault opens p in the desktop's default application for it.
func openWithDefault(p string, onErr func(error)) {
	if !filepath.IsAbs(p) { // a relative path could start with "-": an option
		onErr(fmt.Errorf("not an absolute path: %s", p))
		return
	}
	startDetached(exec.Command("xdg-open", p), onErr)
}

// startDetached starts cmd in its own process group, reaps it when it
// ends and reports a failure (with what it said on stderr) to onErr.
func startDetached(cmd *exec.Cmd, onErr func(error)) {
	stderr := &capped{max: 4096}
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		onErr(err)
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			if msg := strings.TrimSpace(stderr.String()); msg != "" {
				err = fmt.Errorf("%w\n\n%s", err, msg)
			}
			onErr(err)
		}
	}()
}

// ------------------------------------------------------------------ page

type docsPage struct {
	u      *ui
	compID string // component shown, "" when the page is hidden
	root   string // its folder
	back   string // component page to go back to, "" for the board

	pane  fyne.CanvasObject
	focus *docsFocus
	title *widget.Label
	path  *PathLabel
	count *widget.Label
	split *container.Split
	list  *docsList

	docs  []docFile
	cur   int // index into docs of the one shown, -1 for none
	stars map[string]bool
	zoom  float64

	docHead  *widget.Label
	docTime  *widget.Label
	rt       *widget.RichText
	override *container.ThemeOverride
	mdScroll *container.Scroll
	pdfBox   *fyne.Container
	pdfLay   *pdfLayout
	pdfNote  *widget.Label
	pdfScrl  *container.Scroll

	gen    int                // bumped per load, to drop stale results
	cancel context.CancelFunc // stops the PDF being rendered, if any
}

func (u *ui) buildDocsPage() *docsPage {
	p := &docsPage{u: u, cur: -1, stars: map[string]bool{}}
	for _, s := range u.app.Preferences().StringList(docsStarsPref) {
		p.stars[s] = true
	}
	p.zoom = clampDocZoom(u.app.Preferences().FloatWithFallback(docsZoomPref, 1))

	back := newIconButton("Back", theme.NavigateBackIcon(), u.hideDocsPage)
	back.Importance = widget.LowImportance
	p.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.title.Truncation = fyne.TextTruncateEllipsis
	p.path = NewPathLabel("")
	hint := widget.NewLabel("↑/↓ document · j/k, PgUp/PgDn scroll · ⇧↑/⇧↓ text size · f star · o open · d show in folder · Esc back")
	hint.Importance = widget.LowImportance
	hint.Truncation = fyne.TextTruncateEllipsis
	head := container.NewVBox(
		container.NewBorder(nil, nil, back, nil, p.title),
		p.path, hint, widget.NewSeparator())

	// Left: the documents.
	p.list = newDocsList(p)
	p.count = widget.NewLabel("")
	p.count.Importance = widget.LowImportance
	left := container.NewBorder(p.count, nil, nil, nil, p.list)

	// Right: the document, markdown or PDF.
	p.docHead = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true, Monospace: true})
	p.docHead.Truncation = fyne.TextTruncateEllipsis
	p.docTime = widget.NewLabel("")
	p.docTime.Importance = widget.LowImportance
	p.rt = widget.NewRichText()
	p.rt.Wrapping = fyne.TextWrapWord
	p.override = container.NewThemeOverride(container.NewPadded(p.rt), p.docTheme())
	p.mdScroll = container.NewVScroll(p.override)
	p.pdfLay = &pdfLayout{scale: 1}
	p.pdfBox = container.New(p.pdfLay)
	p.pdfNote = widget.NewLabel("")
	p.pdfNote.Importance = widget.LowImportance
	p.pdfNote.Wrapping = fyne.TextWrapWord
	p.pdfScrl = container.NewScroll(container.NewVBox(p.pdfNote, container.NewCenter(p.pdfBox)))
	p.pdfScrl.Hide()
	right := container.NewBorder(container.NewBorder(nil, nil, nil, p.docTime, p.docHead), nil, nil, nil,
		container.NewStack(p.mdScroll, newWheelForward(p.activeScroll), p.pdfScrl))

	// Neither side has a minimum width, so the divider can be dragged all
	// the way across either way.
	p.split = container.NewHSplit(container.New(zeroMinLayout{}, left), container.New(zeroMinLayout{}, right))
	p.split.Offset = 0.5

	// The focus widget sits behind everything: clicking an empty part of
	// the page gives it the keyboard.
	p.focus = newDocsFocus(p)
	p.pane = container.NewStack(p.focus, container.NewPadded(container.NewBorder(head, nil, nil, nil, p.split)))
	p.pane.Hide()
	return p
}

// visible reports whether the page is showing.
func (p *docsPage) visible() bool { return p != nil && p.compID != "" }

// showDocsPage shows c's documents full-window, the divider in the middle.
func (u *ui) showDocsPage(c *Component) {
	p := u.docs
	u.curComp = c.ID // the current component (currentcomp.go)
	if !p.visible() {
		p.back = ""
		if u.info.visible() {
			p.back = u.info.compID
			u.info.leave()
		}
		if u.cpage.compID != "" {
			u.leaveComponentPage()
		}
	}
	u.graph.Deselect()
	u.graph.SetHints(false)
	p.compID, p.root = c.ID, c.Path
	title := componentTitle(c)
	p.title.SetText("Documents · " + title)
	p.path.SetPath(tildePath(c.Path))
	p.split.Offset = 0.5
	p.split.Refresh()
	p.override.Theme = p.docTheme() // the app's theme may have changed
	u.root.Hide()
	p.pane.Show()
	p.takeKeyboard()
	p.scan()
}

// hideDocsPage goes back to where the page was opened from.
func (u *ui) hideDocsPage() {
	p := u.docs
	if !p.visible() {
		return
	}
	back := p.back
	p.leave()
	if back != "" {
		if c := u.componentByID(back); c != nil {
			u.showInfoPage(c)
			return
		}
	}
	u.root.Show()
	u.win.Canvas().Unfocus()
}

// leave hides the page without showing anything in its place, dropping
// what it shows (PDF pages can be large).
func (p *docsPage) leave() {
	if !p.visible() {
		return
	}
	p.stopLoading()
	p.gen++
	p.compID, p.root, p.back = "", "", ""
	p.docs, p.cur = nil, -1
	p.list.Refresh()
	p.clearDoc()
	p.pane.Hide()
	p.u.win.Canvas().Unfocus()
}

func (p *docsPage) stopLoading() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}

// scan lists the component's documents off the UI thread.
func (p *docsPage) scan() {
	p.stopLoading()
	p.gen++
	gen, root := p.gen, p.root
	p.docs, p.cur = nil, -1
	p.list.UnselectAll()
	p.list.Refresh()
	p.count.SetText("Looking for documents…")
	p.clearDoc()
	go func() {
		docs, truncated, err := findDocs(root)
		fyne.Do(func() {
			if p.gen != gen {
				return
			}
			sortDocs(docs, p.starred)
			p.docs = docs
			p.list.Refresh()
			switch {
			case err != nil:
				p.count.SetText("Couldn't list documents: " + err.Error())
			case len(docs) == 0:
				p.count.SetText("No markdown or PDF files here")
			case truncated:
				p.count.SetText(fmt.Sprintf("%d documents (stopped looking: too many files)", len(docs)))
			case len(docs) == 1:
				p.count.SetText("1 document")
			default:
				p.count.SetText(fmt.Sprintf("%d documents", len(docs)))
			}
			if len(docs) > 0 {
				p.selectDoc(0)
			} else {
				p.docHead.SetText("")
				p.rt.ParseMarkdown("*No markdown or PDF files in this folder.*")
			}
		})
	}()
}

func (p *docsPage) starred(path string) bool { return p.stars[path] }

// selectDoc shows docs[i] (and highlights it in the list).
func (p *docsPage) selectDoc(i int) {
	if i < 0 || i >= len(p.docs) {
		return
	}
	p.list.Select(i) // shows it, through OnSelected, unless already shown
	p.list.ScrollTo(i)
}

// show loads and shows docs[i].
func (p *docsPage) show(i int) {
	if i < 0 || i >= len(p.docs) {
		return
	}
	p.cur = i
	d := p.docs[i]
	p.stopLoading()
	p.gen++
	gen := p.gen
	p.docHead.SetText(d.Rel)
	p.docTime.SetText("changed " + d.ModTime.Format("2 Jan 2006 15:04"))
	p.clearDoc()
	if d.isPDF() {
		p.mdScroll.Hide()
		p.pdfScrl.Show()
		p.pdfNote.SetText("Rendering PDF…")
		ctx, cancel := context.WithCancel(context.Background())
		p.cancel = cancel
		go func() {
			pages, more, err := renderPDF(ctx, d.Path)
			fyne.Do(func() {
				if p.gen != gen {
					return
				}
				p.cancel = nil
				cancel()
				p.showPDF(pages, more, err)
			})
		}()
		return
	}
	p.pdfScrl.Hide()
	p.mdScroll.Show()
	p.rt.ParseMarkdown("*Loading…*")
	go func() {
		md, truncated, err := readDoc(d.Path)
		segs := docSegments(md, truncated, err)
		fyne.Do(func() {
			if p.gen != gen {
				return
			}
			p.rt.Segments = segs
			p.override.Refresh()
			p.mdScroll.ScrollToTop()
		})
	}()
}

// clearDoc drops what the right side shows.
func (p *docsPage) clearDoc() {
	p.rt.Segments = nil
	p.rt.Refresh()
	p.pdfBox.Objects = nil
	p.pdfBox.Refresh()
	p.pdfNote.SetText("")
	p.pdfNote.Show() // showPDF hides it when it has nothing to say
	p.mdScroll.ScrollToTop()
	p.pdfScrl.ScrollToTop()
}

func (p *docsPage) showPDF(pages []image.Image, more bool, err error) {
	if err != nil {
		p.pdfNote.SetText("Couldn't show this PDF: " + err.Error() + "\nPress o to open it instead.")
		return
	}
	objs := make([]fyne.CanvasObject, len(pages))
	for i, img := range pages {
		ci := canvas.NewImageFromImage(img)
		ci.FillMode = canvas.ImageFillContain
		ci.ScaleMode = canvas.ImageScaleSmooth
		objs[i] = ci
	}
	p.pdfLay.scale = float32(p.zoom)
	p.pdfBox.Objects = objs
	p.pdfBox.Refresh()
	note := ""
	if more {
		note = fmt.Sprintf("Only the first %d pages are shown; press o to open the whole PDF.", docsPDFMaxPage)
	}
	p.pdfNote.SetText(note)
	if note == "" {
		p.pdfNote.Hide()
	} else {
		p.pdfNote.Show()
	}
	p.pdfScrl.ScrollToTop()
}

// move picks the document delta places down the list.
func (p *docsPage) move(delta int) {
	if len(p.docs) == 0 {
		return
	}
	i := p.cur + delta
	if p.cur < 0 {
		i = 0
	}
	p.selectDoc(max(0, min(len(p.docs)-1, i)))
}

// current is the document shown, ok false if none.
func (p *docsPage) current() (docFile, bool) {
	if p.cur < 0 || p.cur >= len(p.docs) {
		return docFile{}, false
	}
	return p.docs[p.cur], true
}

// toggleStar stars or unstars the document shown, re-sorting the list
// with it still selected.
func (p *docsPage) toggleStar() {
	d, ok := p.current()
	if !ok {
		return
	}
	if p.stars[d.Path] {
		delete(p.stars, d.Path)
	} else {
		p.stars[d.Path] = true
	}
	list := make([]string, 0, len(p.stars))
	for s := range p.stars {
		list = append(list, s)
	}
	sort.Strings(list)
	p.u.app.Preferences().SetStringList(docsStarsPref, list)

	sortDocs(p.docs, p.starred)
	for i, o := range p.docs {
		if o.Path == d.Path {
			p.cur = i
			p.list.Select(i) // already shown: OnSelected leaves it be
			p.list.ScrollTo(i)
			break
		}
	}
	p.list.Refresh()
}

// scrollBy scrolls the document shown by dy (negative: up).
func (p *docsPage) scrollBy(dy float32) {
	s := p.activeScroll()
	bottom := max(0, s.Content.MinSize().Height-s.Size().Height)
	y := max(0, min(bottom, s.Offset.Y+dy))
	s.ScrollToOffset(fyne.NewPos(s.Offset.X, y))
}

func (p *docsPage) activeScroll() *container.Scroll {
	if p.pdfScrl.Visible() {
		return p.pdfScrl
	}
	return p.mdScroll
}

// setZoom sets the document's text (and PDF page) size, relative to the
// app's text, and remembers it.
func (p *docsPage) setZoom(z float64) {
	z = clampDocZoom(z)
	if z == p.zoom {
		return
	}
	p.zoom = z
	p.u.app.Preferences().SetFloat(docsZoomPref, z)
	p.override.Theme = p.docTheme()
	p.override.Refresh()
	p.pdfLay.scale = float32(z)
	p.pdfBox.Refresh()
	p.u.toast.show(fmt.Sprintf("Text size %d%%", int(z*100+0.5)))
}

func clampDocZoom(z float64) float64 {
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return 1
	}
	return math.Max(docsZoomMin, math.Min(docsZoomMax, z))
}

// docTheme is the app's theme with its text scaled by the page's zoom,
// as the prose theme (prose.go).
func (p *docsPage) docTheme() fyne.Theme {
	if t, ok := p.u.app.Settings().Theme().(*zoomTheme); ok {
		return &proseTheme{base: &zoomTheme{base: t.base, scale: t.scale * float32(p.zoom), palette: t.palette}}
	}
	return &proseTheme{base: newZoomTheme(textZoom(p.u.app)*p.zoom, themeName(p.u.app))}
}

func (p *docsPage) errFn() func(error) {
	return func(err error) { fyne.Do(func() { showErr(err, p.u.win) }) }
}

// typedRune handles the page's letter keys.
func (p *docsPage) typedRune(r rune) {
	if !p.visible() || modals.top() != nil {
		return
	}
	switch r {
	case 'j':
		p.scrollBy(theme.TextSize() * 3)
	case 'k':
		p.scrollBy(-theme.TextSize() * 3)
	case 'f', 'F':
		p.toggleStar()
	case 'o', 'O':
		if d, ok := p.current(); ok {
			openWithDefault(d.Path, p.errFn())
		}
	case 'd', 'D':
		if d, ok := p.current(); ok {
			showInFileManager(d.Path, p.errFn())
		}
	}
}

// typedKey handles the page's other keys: Escape closes a dialog if one is
// open, else goes back.
func (p *docsPage) typedKey(k *fyne.KeyEvent) {
	if !p.visible() {
		return
	}
	if k.Name == fyne.KeyEscape {
		if !modals.closeTop() {
			p.u.hideDocsPage()
		}
		return
	}
	if modals.top() != nil {
		return
	}
	page := p.activeScroll().Size().Height * 0.9
	switch k.Name {
	case fyne.KeyUp:
		if shiftHeld() {
			p.setZoom(p.zoom + docsZoomStep)
		} else {
			p.move(-1)
		}
	case fyne.KeyDown:
		if shiftHeld() {
			p.setZoom(p.zoom - docsZoomStep)
		} else {
			p.move(1)
		}
	case fyne.KeyPageDown, fyne.KeySpace:
		p.scrollBy(page)
	case fyne.KeyPageUp:
		p.scrollBy(-page)
	case fyne.KeyHome:
		p.activeScroll().ScrollToTop()
	case fyne.KeyEnd:
		p.activeScroll().ScrollToBottom()
	}
}

// takeKeyboard focuses the page itself, so its keys work.
func (p *docsPage) takeKeyboard() {
	if p.visible() && modals.top() == nil {
		p.u.win.Canvas().Focus(p.focus)
	}
}

// ------------------------------------------------------------- widgets

// docsList is the list of documents. It passes keys to the page, so they
// work the same once a click has focused the list.
type docsList struct {
	widget.List
	p *docsPage
}

func newDocsList(p *docsPage) *docsList {
	l := &docsList{p: p}
	l.Length = func() int { return len(p.docs) }
	l.CreateItem = func() fyne.CanvasObject { return newDocRow() }
	l.UpdateItem = func(id widget.ListItemID, o fyne.CanvasObject) {
		if id < len(p.docs) {
			d := p.docs[id]
			o.(*docRow).set(d, p.starred(d.Path), d.isNew(time.Now()))
		}
	}
	l.OnSelected = func(id widget.ListItemID) {
		if id != p.cur {
			p.show(id)
		}
	}
	l.ExtendBaseWidget(l)
	return l
}

func (l *docsList) TypedRune(r rune) { l.p.typedRune(r) }

func (l *docsList) TypedKey(k *fyne.KeyEvent) { l.p.typedKey(k) }

// docRow is one document in the list: a star if starred, its type, its
// name with the folder it is in below, and a "new" badge if it changed in
// the last day.
type docRow struct {
	widget.BaseWidget
	star  *widget.Icon
	kind  *widget.Icon
	name  *widget.Label
	dir   *widget.Label
	badge fyne.CanvasObject
}

func newDocRow() *docRow {
	r := &docRow{
		star: widget.NewIcon(nil),
		kind: widget.NewIcon(theme.FileTextIcon()),
		name: widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		dir:  widget.NewLabel(""),
	}
	r.name.Truncation = fyne.TextTruncateEllipsis
	r.dir.Truncation = fyne.TextTruncateEllipsis
	r.dir.Importance = widget.LowImportance
	r.dir.TextStyle = fyne.TextStyle{Monospace: true}
	r.badge = newNewBadge()
	r.ExtendBaseWidget(r)
	return r
}

func (r *docRow) set(d docFile, starred, isNew bool) {
	if starred {
		r.star.SetResource(starredIcon)
	} else {
		r.star.SetResource(nil)
	}
	if d.isPDF() {
		r.kind.SetResource(theme.DocumentIcon())
	} else {
		r.kind.SetResource(theme.FileTextIcon())
	}
	r.name.SetText(d.name())
	r.dir.SetText(d.dir())
	if isNew {
		r.badge.Show()
	} else {
		r.badge.Hide()
	}
}

func (r *docRow) CreateRenderer() fyne.WidgetRenderer {
	text := container.New(&tightVBox{}, r.name, r.dir)
	left := container.NewHBox(r.star, r.kind)
	return widget.NewSimpleRenderer(container.NewBorder(nil, nil, left, container.NewCenter(r.badge), text))
}

// tightVBox stacks its objects with no gap, each its minimum height.
type tightVBox struct{}

func (tightVBox) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	for _, o := range objs {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h - theme.InnerPadding()/2
	}
}

func (tightVBox) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for i, o := range objs {
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
		if i > 0 {
			s.Height -= theme.InnerPadding() / 2
		}
	}
	return s
}

// newNewBadge is the "new" badge: white text on blue, the blue fading
// from the left.
func newNewBadge() fyne.CanvasObject {
	bg := canvas.NewHorizontalGradient(color.NRGBA{0x1a, 0x5f, 0xff, 0xff}, color.NRGBA{0x4a, 0xb0, 0xff, 0x40})
	txt := canvas.NewText("new", color.White)
	txt.TextStyle = fyne.TextStyle{Bold: true}
	txt.TextSize = theme.CaptionTextSize()
	pad := theme.InnerPadding() / 2
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(pad/2, pad/2, pad*2, pad*2), txt))
}

// starIcon is a five-pointed star, for starred documents.
var starIcon = fyne.NewStaticResource("star.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`+
	`<path fill="#000" d="M12 2.5l2.9 6.1 6.6.8-4.9 4.6 1.3 6.6L12 17.3 6.1 20.6l1.3-6.6-4.9-4.6 6.6-.8z"/></svg>`))

// starredIcon is starIcon in the theme's warning (amber) colour.
var starredIcon = theme.NewColoredResource(starIcon, theme.ColorNameWarning)

// pdfLayout stacks PDF page images, 850 units across times the page's
// zoom, keeping their shape.
type pdfLayout struct {
	scale float32
}

func (l *pdfLayout) width() float32 { return 850 * l.scale }

func (l *pdfLayout) heightOf(o fyne.CanvasObject, w float32) float32 {
	if ci, ok := o.(*canvas.Image); ok && ci.Image != nil {
		b := ci.Image.Bounds()
		if b.Dx() > 0 {
			return w * float32(b.Dy()) / float32(b.Dx())
		}
	}
	return w
}

func (l *pdfLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	w := l.width()
	y := float32(0)
	for _, o := range objs {
		h := l.heightOf(o, w)
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(w, h))
		y += h + theme.Padding()*2
	}
}

func (l *pdfLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) == 0 {
		return fyne.NewSize(0, 0)
	}
	w := l.width()
	h := float32(0)
	for _, o := range objs {
		h += l.heightOf(o, w) + theme.Padding()*2
	}
	return fyne.NewSize(w, h)
}

// zeroMinLayout stacks its objects at full size but asks for no space, so
// a split can shrink it to nothing.
type zeroMinLayout struct{}

func (zeroMinLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (zeroMinLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, 0) }

// docsFocus fills the page behind its contents; clicking an empty part of
// the page focuses it, and while focused the page's keys work.
type docsFocus struct {
	widget.BaseWidget
	p *docsPage
}

var (
	_ fyne.Focusable = (*docsFocus)(nil)
	_ fyne.Tappable  = (*docsFocus)(nil)
)

func newDocsFocus(p *docsPage) *docsFocus {
	f := &docsFocus{p: p}
	f.ExtendBaseWidget(f)
	return f
}

func (f *docsFocus) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(layout.NewSpacer())
}

func (f *docsFocus) MinSize() fyne.Size      { return fyne.NewSize(0, 0) }
func (f *docsFocus) Tapped(*fyne.PointEvent) { f.p.takeKeyboard() }
func (f *docsFocus) FocusGained()            {}
func (f *docsFocus) FocusLost()              {}

// TypedRune: with a dialog open the page keeps the keyboard, so the
// dialog's own keys are passed on to it.
func (f *docsFocus) TypedRune(r rune) {
	if top := modals.top(); top != nil {
		if top.onRune != nil {
			top.onRune(r)
		}
		return
	}
	f.p.typedRune(r)
}

func (f *docsFocus) TypedKey(k *fyne.KeyEvent) {
	if top := modals.top(); top != nil && top.onKey != nil && top.onKey(k) {
		return
	}
	f.p.typedKey(k)
}

// wheelForward is a transparent widget stacked over the markdown scroller
// that passes vertical wheel events to it. Fyne delivers a wheel event only
// to the innermost scroller under the pointer, and a rendered code block is
// a horizontal-only scroller, so over one the wheel was swallowed and the
// document stopped scrolling. It forwards to whichever of the markdown and
// PDF scrollers is showing. It implements only Scrollable, so clicks and
// hovers still reach the text and links underneath.
type wheelForward struct {
	widget.BaseWidget
	to func() *container.Scroll
}

func newWheelForward(to func() *container.Scroll) *wheelForward {
	w := &wheelForward{to: to}
	w.ExtendBaseWidget(w)
	return w
}

func (w *wheelForward) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (w *wheelForward) Scrolled(ev *fyne.ScrollEvent) {
	w.to().Scrolled(&fyne.ScrollEvent{
		PointEvent: ev.PointEvent,
		Scrolled:   fyne.NewDelta(0, ev.Scrolled.DY),
	})
}
