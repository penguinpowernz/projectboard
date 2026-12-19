package main

import (
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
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

// debControlText is the content of the control files, headed by their paths
// when there are several, or a note when there are none.
func debControlText(files []string) string {
	var b strings.Builder
	for _, f := range files {
		if len(files) > 1 {
			b.WriteString("# " + tildePath(f) + "\n")
		}
		data, err := os.ReadFile(f)
		if err != nil {
			b.WriteString("(couldn't read: " + err.Error() + ")\n")
			continue
		}
		if len(data) > debControlMaxBytes {
			data = data[:debControlMaxBytes]
		}
		b.WriteString(strings.TrimRight(string(data), "\n") + "\n\n")
	}
	if len(files) == 0 {
		b.WriteString("No DEBIAN/control file found.")
	}
	return strings.TrimRight(b.String(), "\n")
}

// showDebianModal prints c's DEBIAN/control file(s) in a modal.
func (u *ui) showDebianModal(c *Component) {
	text := debControlText(quickDebControls(c.Path))
	txt := widget.NewLabel(text)
	txt.TextStyle = fyne.TextStyle{Monospace: true}
	txt.Wrapping = fyne.TextWrapWord
	title := strings.TrimSpace(c.Name)
	if title == "" {
		title = "Debian package"
	} else {
		title += " · Debian package"
	}
	hint := widget.NewLabel("Esc to close")
	hint.Importance = widget.LowImportance
	content := container.NewBorder(NewPathLabel(tildePath(c.Path)), hint, nil, nil, container.NewVScroll(txt))
	d := newCustomDialog(title, "Close", content, u.win)
	h := float32(0)
	if win := u.win.Canvas().Size(); win.Height > 0 {
		h = win.Height * 0.9
	}
	d.Resize(fyne.NewSize(u.readmeModalWidth(), h))
	modals.showWithKeys(d, nil, nil)
}
