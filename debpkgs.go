package main

import (
	"fmt"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The Debian packages page lists every DEBIAN/control file found in the
// folders of all the components on the board: the project and component it
// is in, and the package's name, version, installed size and how many
// packages it depends on. The folders are searched off the UI thread each
// time the page is shown (or Refresh is pressed).

const (
	viewDebPkgs  = "debpkgs"
	viewSettings = "settings"

	debMaxDepth   = 5
	debMaxEntries = 50000
	debMaxTime    = 4 * time.Second
)

// debPkgColumns: project, component, package, version, installed size,
// dependency count.
var debPkgColumns = []float32{0.2, 0.2, 0.2, 0.15, 0.13, 0.12}

// debControl is the fields of a DEBIAN/control file the page shows.
type debControl struct {
	Path    string // absolute path of the control file
	Package string
	Version string
	SizeKB  int64 // Installed-Size, in KiB; -1 if not given
	Deps    int   // distinct entries in Depends and Pre-Depends
}

// parseDebControl reads the fields of a control file's text. Continuation
// lines (starting with a space or tab) belong to the field above them.
func parseDebControl(text string) debControl {
	c := debControl{SizeKB: -1}
	fields := map[string]string{}
	last := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			if len(fields) > 0 {
				break // only the first paragraph
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if line[0] == ' ' || line[0] == '\t' {
			if last != "" {
				fields[last] += " " + strings.TrimSpace(line)
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		last = strings.ToLower(strings.TrimSpace(k))
		fields[last] = strings.TrimSpace(v)
	}
	c.Package = fields["package"]
	c.Version = fields["version"]
	if n, err := strconv.ParseInt(strings.TrimSpace(fields["installed-size"]), 10, 64); err == nil {
		c.SizeKB = n
	}
	c.Deps = countDebDeps(fields["pre-depends"]) + countDebDeps(fields["depends"])
	return c
}

// countDebDeps counts the comma-separated entries of a dependency field;
// alternatives ("a | b") count as one.
func countDebDeps(s string) int {
	n := 0
	for _, d := range strings.Split(s, ",") {
		if strings.TrimSpace(d) != "" {
			n++
		}
	}
	return n
}

// findDebControls lists the DEBIAN/control files under dir, as absolute
// paths in order. Hidden and dependency folders are skipped, symlinks are
// not followed, and the search stops early past its depth, entry or time
// limits.
func findDebControls(dir string) []string {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil
	}
	deadline := time.Now().Add(debMaxTime)
	entries := 0
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && path != root {
				return fs.SkipDir
			}
			return nil
		}
		entries++
		if entries > debMaxEntries || (entries%256 == 0 && time.Now().After(deadline)) {
			return fs.SkipAll
		}
		if d.IsDir() {
			if path == root {
				return nil
			}
			name := d.Name()
			if strings.HasPrefix(name, ".") || docsSkipDirs[name] {
				return fs.SkipDir
			}
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator))+1 > debMaxDepth {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() == "control" && d.Type().IsRegular() && filepath.Base(filepath.Dir(path)) == "DEBIAN" {
			out = append(out, path)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// debPkgRow is one control file and whose it is.
type debPkgRow struct {
	debControl
	proj *Project
	comp *Component
}

// debPkgsPage is the Debian packages page.
type debPkgsPage struct {
	pane    *fyne.Container
	title   *widget.Label
	filter  *widget.Entry
	rows    *fyne.Container
	empty   *widget.Label
	all     []debPkgRow
	loading bool
}

func (u *ui) buildDebPkgsPage() *debPkgsPage {
	p := &debPkgsPage{}
	p.title = widget.NewLabelWithStyle("Debian packages", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.title.SizeName = theme.SizeNameSubHeadingText
	p.filter = widget.NewEntry()
	p.filter.SetPlaceHolder("filter by project, component, package or version…")
	p.filter.OnChanged = func(string) { u.showDebPkgs() }
	refresh := newIconButton("Refresh", theme.ViewRefreshIcon(), func() { u.loadDebPkgs() })
	refresh.Importance = widget.LowImportance
	head := container.NewVBox(container.NewBorder(nil, nil, nil, refresh, p.title), p.filter)
	bold := func(s string) fyne.CanvasObject {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	cols := container.New(&columnsLayout{widths: debPkgColumns}, bold("Project"), bold("Component"),
		bold("Package"), bold("Version"), bold("Installed size"), bold("Dependencies"))
	p.rows = container.NewVBox()
	p.empty = widget.NewLabel("")
	p.empty.Alignment = fyne.TextAlignCenter
	p.empty.Importance = widget.LowImportance
	hint := widget.NewLabel("every DEBIAN/control file in the components' folders · double-click a row to open its component")
	hint.Importance = widget.LowImportance
	p.pane = container.NewBorder(container.NewVBox(container.NewPadded(head), cols, widget.NewSeparator()),
		hint, nil, nil, container.NewVScroll(container.NewVBox(p.rows, p.empty)))
	p.pane.Hide()
	return p
}

// loadDebPkgs searches every component's folder for control files off the
// UI thread, then shows what it found.
func (u *ui) loadDebPkgs() {
	p := u.debPkgs
	if p.loading {
		return
	}
	p.loading = true
	p.empty.SetText("Looking for packages…")
	p.empty.Show()
	type target struct {
		proj *Project
		comp *Component
		path string // copied on the UI thread: the goroutine must not read comp.Path
	}
	var targets []target
	for _, c := range u.board.Components {
		targets = append(targets, target{u.board.Project(c.ProjectID), c, c.Path})
	}
	go func() {
		var rows []debPkgRow
		for _, t := range targets {
			if strings.TrimSpace(t.path) == "" {
				continue
			}
			for _, f := range findDebControls(t.path) {
				b, err := os.ReadFile(f)
				if err != nil {
					continue
				}
				c := parseDebControl(string(b))
				c.Path = f
				rows = append(rows, debPkgRow{debControl: c, proj: t.proj, comp: t.comp})
			}
		}
		fyne.Do(func() {
			p.loading = false
			p.all = rows
			u.showDebPkgs()
		})
	}()
}

// showDebPkgs redraws the rows from the packages found, filtered.
func (u *ui) showDebPkgs() {
	p := u.debPkgs
	words := strings.Fields(strings.ToLower(p.filter.Text))
	p.rows.Objects = p.rows.Objects[:0]
	for _, r := range p.all {
		hay := strings.ToLower(r.Package + " " + r.Version + " " + componentTitle(r.comp))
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
			p.rows.Add(u.debPkgRowView(r))
		}
	}
	p.rows.Refresh()
	p.title.SetText(fmt.Sprintf("Debian packages · %d", len(p.all)))
	switch {
	case p.loading:
		p.empty.SetText("Looking for packages…")
		p.empty.Show()
	case len(p.all) == 0:
		p.empty.SetText("No DEBIAN/control files found in any component's folder.")
		p.empty.Show()
	case len(p.rows.Objects) == 0:
		p.empty.SetText("Nothing matches.")
		p.empty.Show()
	default:
		p.empty.Hide()
	}
}

func (u *ui) debPkgRowView(r debPkgRow) fyne.CanvasObject {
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
	size := "—"
	if r.SizeKB >= 0 {
		size = humanBytes(uint64(r.SizeKB) * 1024)
	}
	name := r.Package
	if name == "" {
		name = "(unnamed)"
	}
	row := container.New(&columnsLayout{widths: debPkgColumns},
		colourChip(projName, col), colourChip(componentTitle(r.comp), col),
		cell(name), cell(r.Version), cell(size), cell(strconv.Itoa(r.Deps)))
	comp := r.comp
	return newDoubleTapCard(row, func() { u.showInfoPage(comp) })
}
