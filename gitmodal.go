package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// gitSummary is what the Git modal shows: the branch, the latest tag and
// the changed files sorted into deleted, created and changed.
type gitSummary struct {
	Branch  string
	Tag     string // "" when the repo has no tags
	Deleted []string
	Created []string
	Changed []string
}

// summarizeGit sorts info's files by what happened to them. A file deleted
// in the index or work tree is deleted; an untracked or newly added one is
// created; anything else (modified, renamed, conflicted...) is changed. Each
// path appears once, in the first category that claims it.
func summarizeGit(info *gitInfo) gitSummary {
	s := gitSummary{Branch: info.Branch}
	if s.Branch == "" {
		s.Branch = "(detached)"
		if info.OID != "" {
			s.Branch = "(detached at " + shortOID(info.OID) + ")"
		}
	}
	seen := map[string]bool{}
	add := func(dst *[]string, path string) {
		if !seen[path] {
			seen[path] = true
			*dst = append(*dst, path)
		}
	}
	all := append(append(append([]gitFile{}, info.Staged...), info.Unstaged...), info.Conflicted...)
	for _, f := range all {
		if strings.Contains(f.Code, "D") {
			add(&s.Deleted, f.Path)
		}
	}
	for _, f := range info.Untracked {
		add(&s.Created, f.Path)
	}
	for _, f := range all {
		if f.Code != "" && f.Code[0] == 'A' {
			add(&s.Created, f.Path)
		}
	}
	for _, f := range all {
		add(&s.Changed, f.Path)
	}
	return s
}

// isGitRepoQuick reports whether dir or a parent has a .git entry, without
// running git (cheap enough for building an action list).
func isGitRepoQuick(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	dir = filepath.Clean(dir)
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// latestGitTag returns the most recent tag reachable from HEAD, or "".
func latestGitTag(dir string) string {
	out, err := runGit(dir, "describe", "--tags", "--abbrev=0")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// gitSummaryText renders the counts block of the modal.
func gitSummaryText(s gitSummary) string {
	tag := s.Tag
	if tag == "" {
		tag = "none"
	}
	return fmt.Sprintf("Branch:  %s\nTag:     %s\nChanged: %d\nNew:     %d\nDeleted: %d",
		s.Branch, tag, len(s.Changed), len(s.Created), len(s.Deleted))
}

func gitFileList(heading string, files []string) string {
	if len(files) == 0 {
		return ""
	}
	return fmt.Sprintf("%s (%d)\n  %s\n\n", heading, len(files), strings.Join(files, "\n  "))
}

// showGitModal shows c's git status in a modal, read in the background.
func (u *ui) showGitModal(c *Component) {
	txt := widget.NewLabel("Reading git status…")
	txt.TextStyle = fyne.TextStyle{Monospace: true}
	txt.Wrapping = fyne.TextWrapWord
	title := strings.TrimSpace(c.Name)
	if title == "" {
		title = "Git"
	} else {
		title += " · Git"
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

	path := c.Path
	go func() {
		var text string
		info, err := readGitInfo(path)
		switch {
		case err != nil:
			text = "Couldn't read git status: " + err.Error()
		case !info.Repo:
			text = "Not a git repository."
		default:
			s := summarizeGit(info)
			s.Tag = latestGitTag(path)
			text = gitSummaryText(s) + "\n\n" +
				gitFileList("Deleted", s.Deleted) + gitFileList("New", s.Created) + gitFileList("Changed", s.Changed)
			text = strings.TrimRight(text, "\n")
		}
		fyne.Do(func() { txt.SetText(text) })
	}()
}
