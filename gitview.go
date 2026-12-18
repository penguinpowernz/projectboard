package main

import (
	"fmt"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// gitView is the git section shown for a component, in the context drawer
// and on the component page (each has its own): a branch chip with the
// upstream's ahead/behind counts, the last commit, counts of the changed
// files, the files themselves grouped and coloured by state, and the
// remotes. git is run off the UI thread (git.go); the section reloads when
// the folder changes, when its refresh button is pressed, and at most
// every gitReloadEvery while the board redraws it.
type gitView struct {
	obj *fyne.Container // what is put on the page

	dir    string    // folder last loaded, "" for none
	loaded time.Time // when that load started
	gen    int       // bumped per load, so a stale answer is dropped
	info   *gitInfo  // last answer, nil before the first

	onLoaded func(*gitInfo) // optional: told each answer (nil on an error)
}

// gitReloadEvery is how stale the section may get before a redraw reloads it.
const gitReloadEvery = 5 * time.Second

// gitMaxFiles caps the files listed per group; the rest are counted.
const gitMaxFiles = 8

func newGitView() *gitView {
	g := &gitView{obj: container.NewVBox()}
	g.showNote("Loading…", theme.ColorNamePlaceHolder)
	return g
}

// load reads dir's git state, unless it was read from dir moments ago
// (force reads it anyway).
func (g *gitView) load(dir string, force bool) {
	if !force && dir == g.dir && time.Since(g.loaded) < gitReloadEvery {
		return
	}
	if dir != g.dir {
		g.info = nil
		g.showNote("Loading…", theme.ColorNamePlaceHolder)
	}
	g.dir, g.loaded = dir, time.Now()
	g.gen++
	gen := g.gen
	go func() {
		info, err := readGitInfo(dir)
		fyne.Do(func() {
			if gen != g.gen {
				return
			}
			g.info = info
			g.render(info, err)
			if g.onLoaded != nil {
				g.onLoaded(info)
			}
		})
	}()
}

// reload reads the shown folder again (the refresh button).
func (g *gitView) reload() {
	if g.dir != "" {
		g.load(g.dir, true)
	}
}

// forget makes the next load read afresh, e.g. when a page reopens.
func (g *gitView) forget() { g.loaded = time.Time{} }

func (g *gitView) showNote(text string, col fyne.ThemeColorName) {
	g.obj.Objects = []fyne.CanvasObject{g.note(text, col)}
	g.obj.Refresh()
}

func (g *gitView) note(text string, col fyne.ThemeColorName) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	l.Importance = widget.LowImportance
	if col == theme.ColorNameError {
		l.Importance = widget.DangerImportance
	}
	return l
}

func (g *gitView) render(info *gitInfo, err error) {
	refresh := newIconButton("", theme.ViewRefreshIcon(), g.reload)
	refresh.Importance = widget.LowImportance
	switch {
	case err != nil:
		g.obj.Objects = []fyne.CanvasObject{container.NewBorder(nil, nil, nil, refresh,
			g.note("Couldn't read git: "+err.Error(), theme.ColorNameError))}
		g.obj.Refresh()
		return
	case info == nil || !info.Repo:
		g.obj.Objects = []fyne.CanvasObject{container.NewBorder(nil, nil, nil, refresh,
			g.note("Not a git repository", theme.ColorNamePlaceHolder))}
		g.obj.Refresh()
		return
	}

	var rows []fyne.CanvasObject

	// Branch chip, with the refresh button at the far end.
	branch, branchCol := info.Branch, theme.ColorNamePrimary
	if branch == "" {
		branch, branchCol = "detached @ "+shortOID(info.OID), theme.ColorNameWarning
	}
	rows = append(rows, container.NewBorder(nil, nil, container.NewHBox(gitChip(clip(branch, 36), branchCol)), refresh))

	// Upstream and how far apart the branch and it are.
	if info.Upstream == "" {
		if info.Branch != "" {
			rows = append(rows, gitMeta("no upstream branch"))
		}
	} else {
		var chips []fyne.CanvasObject
		if info.Ahead > 0 {
			chips = append(chips, gitChip(fmt.Sprintf("↑ %d ahead", info.Ahead), theme.ColorNameSuccess))
		}
		if info.Behind > 0 {
			chips = append(chips, gitChip(fmt.Sprintf("↓ %d behind", info.Behind), theme.ColorNameWarning))
		}
		if info.Ahead == 0 && info.Behind == 0 {
			chips = append(chips, gitChip("✓ up to date", theme.ColorNameSuccess))
		}
		up := gitMono("tracking "+info.Upstream, theme.ColorNamePlaceHolder)
		rows = append(rows, container.NewVBox(up, container.NewHBox(chips...)))
	}

	// The repository's top, when the component is a folder inside it.
	if info.Root != "" && filepath.Clean(g.dir) != info.Root {
		rows = append(rows, gitMeta("repo root  "+tildePath(info.Root)))
	}

	// The last commit.
	if info.Hash != "" {
		hash := canvas.NewText(info.Hash, theme.Color(theme.ColorNameHyperlink))
		hash.TextStyle = fyne.TextStyle{Monospace: true}
		subj := widget.NewLabel(info.Subject)
		subj.Truncation = fyne.TextTruncateEllipsis
		rows = append(rows, gitHeading("LAST COMMIT", theme.ColorNamePlaceHolder),
			container.NewBorder(nil, nil, container.NewCenter(hash), nil, subj),
			gitMeta(info.When+" · "+info.Author))
	} else {
		rows = append(rows, gitMeta("no commits yet"))
	}

	// Working tree summary.
	rows = append(rows, widget.NewSeparator())
	if info.Clean() {
		rows = append(rows, container.NewHBox(gitChip("✓ working tree clean", theme.ColorNameSuccess)))
	} else {
		var chips []fyne.CanvasObject
		add := func(n int, what string, col fyne.ThemeColorName) {
			if n > 0 {
				chips = append(chips, gitChip(fmt.Sprintf("%d %s", n, what), col))
			}
		}
		add(len(info.Conflicted), "conflicted", theme.ColorNameError)
		add(len(info.Staged), "staged", theme.ColorNameSuccess)
		add(len(info.Unstaged), "unstaged", theme.ColorNameWarning)
		add(len(info.Untracked), "new", theme.ColorNamePrimary)
		rows = append(rows, container.NewGridWithColumns(2, chips...))

		rows = append(rows, gitFiles("CONFLICTS", info.Conflicted, theme.ColorNameError, 0)...)
		rows = append(rows, gitFiles("STAGED", info.Staged, theme.ColorNameSuccess, 0)...)
		rows = append(rows, gitFiles("UNSTAGED", info.Unstaged, theme.ColorNameWarning, 1)...)
		rows = append(rows, gitFiles("NEW FILES", info.Untracked, theme.ColorNamePrimary, -1)...)
	}
	if info.Stashes > 0 {
		rows = append(rows, gitMeta(fmt.Sprintf("%d stash entr%s", info.Stashes, map[bool]string{true: "y", false: "ies"}[info.Stashes == 1])))
	}

	// Remotes.
	if len(info.Remotes) > 0 {
		rows = append(rows, widget.NewSeparator(), gitHeading("REMOTES", theme.ColorNamePlaceHolder))
		for _, r := range info.Remotes {
			name := canvas.NewText(r.Name, theme.Color(theme.ColorNameHyperlink))
			name.TextStyle = fyne.TextStyle{Bold: true}
			url := widget.NewLabel(r.URL)
			url.TextStyle = fyne.TextStyle{Monospace: true}
			url.Truncation = fyne.TextTruncateEllipsis
			rows = append(rows, container.NewBorder(nil, nil, container.NewCenter(name), nil, url))
		}
	} else {
		rows = append(rows, widget.NewSeparator(), gitMeta("no remotes"))
	}

	g.obj.Objects = rows
	g.obj.Refresh()
}

// gitFiles lists a group of changed files under a coloured heading, each
// with its status letter. which picks the letter shown from the two-letter
// code: 0 the index's, 1 the work tree's, -1 the whole code.
func gitFiles(title string, files []gitFile, col fyne.ThemeColorName, which int) []fyne.CanvasObject {
	if len(files) == 0 {
		return nil
	}
	out := []fyne.CanvasObject{gitHeading(fmt.Sprintf("%s · %d", title, len(files)), col)}
	for i, f := range files {
		if i == gitMaxFiles {
			out = append(out, gitMeta(fmt.Sprintf("… and %d more", len(files)-gitMaxFiles)))
			break
		}
		code := f.Code
		if which >= 0 && len(code) == 2 {
			code = string(code[which])
		}
		if code == "??" {
			code = "+"
		}
		letter := canvas.NewText(fmt.Sprintf("%-2s", code), theme.Color(col))
		letter.TextStyle = fyne.TextStyle{Monospace: true}
		path := f.Path
		if f.From != "" {
			path = f.From + " → " + f.Path
		}
		l := widget.NewLabel(path)
		l.TextStyle = fyne.TextStyle{Monospace: true}
		l.Truncation = fyne.TextTruncateEllipsis
		row := container.NewBorder(nil, nil, container.NewCenter(letter), nil, l)
		out = append(out, container.New(layout.NewCustomPaddedLayout(-6, -6, 0, 0), row))
	}
	return out
}

// gitChip is a rounded, tinted badge of coloured text.
func gitChip(text string, col fyne.ThemeColorName) fyne.CanvasObject {
	c := toNRGBA(theme.Color(col))
	bg := canvas.NewRectangle(withAlpha(c, 0x30))
	bg.StrokeColor = withAlpha(c, 0x90)
	bg.StrokeWidth = 1
	bg.CornerRadius = 9
	t := canvas.NewText(text, c)
	t.TextStyle = fyne.TextStyle{Bold: true}
	t.TextSize = theme.TextSize() * 0.92
	pad := theme.Padding()
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(pad/2, pad/2, pad*2, pad*2), container.NewCenter(t)))
}

// gitHeading is a small coloured heading over a group of rows.
func gitHeading(text string, col fyne.ThemeColorName) fyne.CanvasObject {
	t := canvas.NewText(text, theme.Color(col))
	t.TextStyle = fyne.TextStyle{Bold: true}
	t.TextSize = theme.TextSize() * 0.8
	return container.New(layout.NewCustomPaddedLayout(theme.Padding(), 0, theme.InnerPadding(), 0), t)
}

// gitMeta is a dim one-line label, cut short if too long.
func gitMeta(text string) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.Importance = widget.LowImportance
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}

// gitMono is a monospace one-line label in col, cut short if too long.
func gitMono(text string, col fyne.ThemeColorName) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.TextStyle = fyne.TextStyle{Monospace: true}
	l.Truncation = fyne.TextTruncateEllipsis
	if col == theme.ColorNamePlaceHolder {
		l.Importance = widget.LowImportance
	}
	return l
}

// gitTitle is a short title for the section, e.g. "Git · main · 3 changed".
func gitTitle(info *gitInfo) string {
	switch {
	case info == nil:
		return "Git"
	case !info.Repo:
		return "Git · not a repo"
	}
	b := info.Branch
	if b == "" {
		b = "detached"
	}
	n := len(info.Staged) + len(info.Unstaged) + len(info.Untracked) + len(info.Conflicted)
	if n == 0 {
		return "Git · " + clip(b, 24) + " · clean"
	}
	return fmt.Sprintf("Git · %s · %d changed", clip(b, 24), n)
}
