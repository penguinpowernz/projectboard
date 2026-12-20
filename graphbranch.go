package main

import (
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
)

// Ctrl+B on the graph toggles showing each git component's current branch
// beside its node, in bold green. Components whose folder isn't in a git
// repository show nothing. The branches are read off the UI thread when
// the toggle goes on and whenever the graph is rebuilt while it is on.

var graphBranchShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyB, Modifier: fyne.KeyModifierShortcutDefault}

var branchGreen = color.NRGBA{0x2e, 0xcc, 0x40, 0xff}

// currentBranch is the branch checked out in dir: "" when dir isn't in a
// git repository, "(detached)" when HEAD is on no branch.
func currentBranch(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := runGit(dir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		// A repository with no commits yet has no HEAD to resolve.
		out, err = runGit(dir, "symbolic-ref", "--short", "-q", "HEAD")
		if err != nil {
			return ""
		}
	}
	b := strings.TrimSpace(string(out))
	if b == "HEAD" {
		return "(detached)"
	}
	return b
}

// branchLabel is the branch checked out in dir, with a trailing asterisk
// when the working tree has uncommitted changes. "" when dir isn't in a
// git repository.
func branchLabel(dir string) string {
	b := currentBranch(dir)
	if b == "" {
		return ""
	}
	if out, err := runGit(dir, "status", "--porcelain"); err == nil && len(strings.TrimSpace(string(out))) > 0 {
		b += "*"
	}
	return b
}

// toggleBranches shows or hides the branch labels.
func (g *GraphView) toggleBranches() {
	g.showBranches = !g.showBranches
	g.applyBranches()
	if g.showBranches {
		g.pollBranches()
	}
}

// pollBranches reads each component's branch off the UI thread and shows
// them, if the labels are still wanted.
func (g *GraphView) pollBranches() {
	paths := map[string]string{}
	for _, n := range g.nodes {
		if n.comp != nil {
			paths[n.comp.ID] = n.comp.Path
		}
	}
	go func() {
		found := map[string]string{}
		for id, p := range paths {
			if b := branchLabel(p); b != "" {
				found[id] = b
			}
		}
		fyne.Do(func() {
			if !g.showBranches {
				return
			}
			g.branches = found
			g.applyBranches()
		})
	}()
}

// applyBranches makes the nodes' branch labels match the toggle and the
// branches last read.
func (g *GraphView) applyBranches() {
	for _, n := range g.nodes {
		b := ""
		if g.showBranches && n.comp != nil {
			b = g.branches[n.comp.ID]
		}
		switch {
		case b == "":
			n.branch = nil
		case n.branch == nil:
			n.branch = canvas.NewText(b, branchGreen)
			n.branch.TextStyle = fyne.TextStyle{Bold: true}
		default:
			n.branch.Text = b
		}
	}
	g.rebuildObjs()
	g.Refresh()
}

// layoutBranches puts each branch label to the right of its node.
func (g *GraphView) layoutBranches() {
	textSize := theme.CaptionTextSize() * clamp(g.scale, 0.75, 1.3)
	for _, n := range g.nodes {
		if n.branch == nil {
			continue
		}
		p := g.toScreen(n.x, n.y)
		r := n.r * g.scale
		n.branch.Color = branchGreen
		n.branch.TextSize = textSize
		ts := fyne.MeasureText(n.branch.Text, textSize, n.branch.TextStyle)
		n.branch.Resize(ts)
		n.branch.Move(fyne.NewPos(p.X+r+4, p.Y-ts.Height/2))
		if g.scale < 0.35 {
			n.branch.Hide()
		} else {
			n.branch.Show()
		}
		n.branch.Refresh()
	}
}
