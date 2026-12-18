package main

import (
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The git status module lists the files that differ from HEAD in a
// component's folder, grouped and coloured by state: conflicted, staged,
// renamed, modified, deleted and new. The git section (gitview.go) only
// counts them. Clicking a file copies its full path.

// gitGroup is one group of changed files in the git status module.
type gitGroup struct {
	Title string // heading, e.g. "STAGED"
	Label string // for the summary chip, e.g. "staged"
	Files []gitFile
	Col   fyne.ThemeColorName
	Which int // status letter shown: 0 the index's, 1 the work tree's, -1 the whole code
}

// gitStatusGroups sorts info's changes into the groups the module shows,
// leaving out empty ones. Staged renames and copies get their own group;
// work tree deletions are split from the other unstaged changes.
func gitStatusGroups(info *gitInfo) []gitGroup {
	if info == nil {
		return nil
	}
	var staged, renamed, modified, deleted []gitFile
	for _, f := range info.Staged {
		if f.Code[0] == 'R' || f.Code[0] == 'C' {
			renamed = append(renamed, f)
		} else {
			staged = append(staged, f)
		}
	}
	for _, f := range info.Unstaged {
		if f.Code[1] == 'D' {
			deleted = append(deleted, f)
		} else {
			modified = append(modified, f)
		}
	}
	all := []gitGroup{
		{"CONFLICTS", "conflicted", info.Conflicted, theme.ColorNameError, -1},
		{"STAGED", "staged", staged, theme.ColorNameSuccess, 0},
		{"RENAMED", "renamed", renamed, theme.ColorNameHyperlink, 0},
		{"MODIFIED", "modified", modified, theme.ColorNameWarning, 1},
		{"DELETED", "deleted", deleted, theme.ColorNameError, 1},
		{"NEW FILES", "new", info.Untracked, theme.ColorNamePrimary, -1},
	}
	var out []gitGroup
	for _, g := range all {
		if len(g.Files) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// gitChangedCount is how many files differ from HEAD, counting a file that
// is both staged and changed again in the work tree once.
func gitChangedCount(info *gitInfo) int {
	if info == nil {
		return 0
	}
	seen := map[string]bool{}
	for _, f := range info.Staged {
		seen[f.Path] = true
	}
	for _, f := range info.Unstaged {
		seen[f.Path] = true
	}
	return len(seen) + len(info.Conflicted) + len(info.Untracked)
}

// gitStatusTitle is the module's heading, e.g. "Git status · 5 changed".
func gitStatusTitle(info *gitInfo, err error) string {
	switch {
	case err != nil || info == nil:
		return "Git status"
	case !info.Repo:
		return "Git status · not a repo"
	case info.Clean():
		return "Git status · clean"
	}
	return fmt.Sprintf("Git status · %d changed", gitChangedCount(info))
}

// gitStatusModule is the "Git status" section for a component. Like
// gitView it reads git off the UI thread, reloading when the folder
// changes, when its refresh button is pressed, and at most every
// gitReloadEvery while the board redraws it.
type gitStatusModule struct {
	u   *ui
	obj *fyne.Container

	dir    string    // folder last loaded, "" for none
	loaded time.Time // when that load started
	gen    int       // bumped per load, so a stale answer is dropped
	info   *gitInfo  // last answer, nil before the first or on an error
	err    error     // last error

	onChanged func()
}

func newGitStatusModule(u *ui) componentModule {
	m := &gitStatusModule{u: u, obj: container.NewVBox()}
	m.obj.Objects = []fyne.CanvasObject{gitStatusNote("Loading…", false)}
	return m
}

func (m *gitStatusModule) ID() string                { return "git-status" }
func (m *gitStatusModule) Title() string             { return gitStatusTitle(m.info, m.err) }
func (m *gitStatusModule) Object() fyne.CanvasObject { return m.obj }
func (m *gitStatusModule) SetOnChanged(f func())     { m.onChanged = f }

// Load reads c's folder, unless it was read moments ago.
func (m *gitStatusModule) Load(c *Component, force bool) {
	dir := c.Path
	if !force && dir == m.dir && time.Since(m.loaded) < gitReloadEvery {
		return
	}
	if dir != m.dir {
		m.info, m.err = nil, nil
		m.obj.Objects = []fyne.CanvasObject{gitStatusNote("Loading…", false)}
		m.obj.Refresh()
	}
	m.dir, m.loaded = dir, time.Now()
	m.gen++
	gen := m.gen
	go func() {
		info, err := readGitInfo(dir)
		fyne.Do(func() {
			if gen != m.gen {
				return
			}
			m.info, m.err = info, err
			m.render()
			if m.onChanged != nil {
				m.onChanged()
			}
		})
	}()
}

// reload reads the shown folder again (the refresh button).
func (m *gitStatusModule) reload() {
	if m.dir != "" {
		m.Load(&Component{Path: m.dir}, true)
	}
}

func (m *gitStatusModule) render() {
	refresh := newIconButton("", theme.ViewRefreshIcon(), m.reload)
	refresh.Importance = widget.LowImportance
	top := func(o fyne.CanvasObject) fyne.CanvasObject {
		return container.NewBorder(nil, nil, nil, refresh, o)
	}
	info := m.info
	switch {
	case m.err != nil:
		m.obj.Objects = []fyne.CanvasObject{top(gitStatusNote("Couldn't read git: "+m.err.Error(), true))}
	case info == nil || !info.Repo:
		m.obj.Objects = []fyne.CanvasObject{top(gitStatusNote("Not a git repository", false))}
	case info.Clean():
		m.obj.Objects = []fyne.CanvasObject{top(container.NewHBox(gitChip("✓ working tree clean", theme.ColorNameSuccess)))}
	default:
		groups := gitStatusGroups(info)
		var chips []fyne.CanvasObject
		for _, g := range groups {
			chips = append(chips, gitChip(fmt.Sprintf("%d %s", len(g.Files), g.Label), g.Col))
		}
		rows := []fyne.CanvasObject{top(container.NewGridWithColumns(2, chips...))}
		for _, g := range groups {
			rows = append(rows, gitFiles(g.Title, g.Files, g.Col, g.Which, m.copyPath)...)
		}
		m.obj.Objects = rows
	}
	m.obj.Refresh()
}

// copyPath puts a changed file's full path on the clipboard.
func (m *gitStatusModule) copyPath(f gitFile) {
	if m.u == nil || m.info == nil {
		return
	}
	p := filepath.Join(m.info.Root, filepath.FromSlash(f.Path))
	m.u.app.Clipboard().SetContent(p)
	if m.u.toast != nil {
		m.u.toast.show("Copied " + tildePath(p))
	}
}

// gitStatusNote is a wrapped dim (or, for an error, red) line of text.
func gitStatusNote(text string, isErr bool) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	l.Importance = widget.LowImportance
	if isErr {
		l.Importance = widget.DangerImportance
	}
	return l
}
