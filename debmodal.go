package main

import (
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// debControlMaxBytes caps how much of a control file is shown.
const debControlMaxBytes = 256 << 10

// quickDebControls looks for DEBIAN/control files in dir and its folders up
// to two levels down (cheap enough to call when building an action list; the
// Debian packages page does the deep search). Paths are returned in order.
func quickDebControls(dir string) []string {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	var out []string
	for _, pat := range []string{"DEBIAN/control", "*/DEBIAN/control", "*/*/DEBIAN/control"} {
		m, _ := filepath.Glob(filepath.Join(dir, pat))
		for _, f := range m {
			rel, _ := filepath.Rel(dir, f)
			skip := false
			for _, part := range strings.Split(rel, string(filepath.Separator)) {
				if strings.HasPrefix(part, ".") || docsSkipDirs[part] {
					skip = true
				}
			}
			if st, err := os.Stat(f); !skip && err == nil && st.Mode().IsRegular() {
				out = append(out, f)
			}
		}
	}
	return out
}

// debField is one field of a Debian control file.
type debField struct {
	Name  string
	Value string
}

// debListFields hold comma separated package lists, shown one per line.
var debListFields = map[string]bool{
	"depends": true, "pre-depends": true, "recommends": true, "suggests": true,
	"conflicts": true, "breaks": true, "replaces": true, "provides": true,
	"enhances": true, "build-depends": true,
}

// parseDebFields parses control file text into its fields, in order.
// Continuation lines (starting with a space or tab) are appended to the
// previous field on new lines, a lone "." meaning an empty line. Comment
// lines are skipped, and blank lines (stanza breaks) are ignored. List
// fields (Depends etc.) have their comma separated entries put on separate
// lines.
func parseDebFields(text string) []debField {
	var out []debField
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "#"):
		case strings.TrimSpace(line) == "":
		case line[0] == ' ' || line[0] == '\t':
			if len(out) == 0 {
				continue
			}
			l := strings.TrimSpace(line)
			if l == "." {
				l = ""
			}
			f := &out[len(out)-1]
			f.Value += "\n" + l
		default:
			name, val, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			out = append(out, debField{Name: strings.TrimSpace(name), Value: strings.TrimSpace(val)})
		}
	}
	for i := range out {
		f := &out[i]
		f.Value = strings.TrimSpace(f.Value)
		if debListFields[strings.ToLower(f.Name)] {
			var parts []string
			for _, p := range strings.Split(strings.ReplaceAll(f.Value, "\n", " "), ",") {
				if p = strings.TrimSpace(p); p != "" {
					parts = append(parts, p)
				}
			}
			f.Value = strings.Join(parts, "\n")
		}
	}
	return out
}

// debControlView renders the control files as field | value tables, each
// headed by its path when there are several, or a note when there are none.
func debControlView(files []string) fyne.CanvasObject {
	if len(files) == 0 {
		return widget.NewLabel("No DEBIAN/control file found.")
	}
	var rows []fyne.CanvasObject
	for _, f := range files {
		if len(files) > 1 {
			h := widget.NewLabelWithStyle(tildePath(f), fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
			rows = append(rows, h)
		}
		data, err := os.ReadFile(f)
		if err != nil {
			rows = append(rows, widget.NewLabel("(couldn't read: "+err.Error()+")"))
			continue
		}
		if len(data) > debControlMaxBytes {
			data = data[:debControlMaxBytes]
		}
		var cells []fyne.CanvasObject
		for _, fl := range parseDebFields(string(data)) {
			name := widget.NewLabelWithStyle(fl.Name, fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})
			val := widget.NewLabel(fl.Value)
			val.Wrapping = fyne.TextWrapWord
			cells = append(cells, name, val)
		}
		if len(cells) == 0 {
			rows = append(rows, widget.NewLabel("(empty control file)"))
			continue
		}
		rows = append(rows, container.New(layout.NewFormLayout(), cells...))
		if len(files) > 1 {
			rows = append(rows, widget.NewSeparator())
		}
	}
	return container.NewVBox(rows...)
}

// showDebianModal prints c's DEBIAN/control file(s) in a modal.
func (u *ui) showDebianModal(c *Component) {
	view := debControlView(quickDebControls(c.Path))
	title := strings.TrimSpace(c.Name)
	if title == "" {
		title = "Debian package"
	} else {
		title += " · Debian package"
	}
	hint := widget.NewLabel("Esc to close")
	hint.Importance = widget.LowImportance
	content := container.NewBorder(NewPathLabel(tildePath(c.Path)), hint, nil, nil, container.NewVScroll(view))
	d := newCustomDialog(title, "Close", content, u.win)
	h := float32(0)
	if win := u.win.Canvas().Size(); win.Height > 0 {
		h = win.Height * 0.9
	}
	d.Resize(fyne.NewSize(u.readmeModalWidth(), h))
	modals.showWithKeys(d, nil, nil)
}
