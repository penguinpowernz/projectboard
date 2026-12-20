package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
)

// Folders dragged in from a file manager (cosmic-files, Nautilus, …) become
// components. On the graph view where they land matters: dropped on (or in
// the halo of) a project node they join that project, on empty space they
// have no project, and either way the new node appears where it was dropped.
// On any other view they join the project being viewed, like Ctrl+N.

// dropped handles items dropped on the window at pos (canvas coordinates).
func (u *ui) dropped(pos fyne.Position, items []fyne.URI) {
	if modals.top() != nil {
		return // a dialog is up: don't change the board behind it
	}
	var dirs []string
	skipped := 0
	for _, it := range items {
		if it == nil || it.Scheme() != "file" {
			skipped++
			continue
		}
		p := filepath.Clean(it.Path())
		fi, err := os.Stat(p)
		if err != nil || !fi.IsDir() || u.hasComponentAt(p) {
			skipped++
			continue
		}
		dirs = append(dirs, p)
	}
	if len(dirs) == 0 {
		u.dropStatus("Nothing added: drop folders that are not on the board yet")
		return
	}

	if u.view != viewGraph {
		u.addComponents(dirs...)
		u.dropStatus(dropMsg(len(dirs), skipped))
		return
	}

	g := u.graph
	wx, wy, ok := g.worldAt(pos)
	projID := ""
	if ok {
		if t := g.projectAt(wx, wy); t != nil && u.board.Project(t.proj.ID) != nil {
			projID = t.proj.ID
		}
	}
	for i, p := range dirs {
		c := &Component{ID: newID(), Name: filepath.Base(p), Path: p, ProjectID: projID}
		u.board.Components = append(u.board.Components, c)
		if !ok {
			continue // outside the graph: let Rebuild place it
		}
		// Fan several folders out a little so they don't stack up.
		x, y := wx, wy
		if i > 0 {
			a := float64(i) * 2 * math.Pi / float64(len(dirs))
			x += float32(math.Cos(a)) * componentRadius * 3
			y += float32(math.Sin(a)) * componentRadius * 3
		}
		if vis, ok := g.visibleWorld(componentRadius + 24); ok {
			x, y = clampToRect(vis, x, y)
		}
		if g.absolute() {
			u.board.SetGraphPos("c:"+c.ID, x, y)
		} else {
			g.saved["c:"+c.ID] = [2]float32{x, y}
		}
	}
	u.save()
	u.refresh()
	g.Wake()
	u.dropStatus(dropMsg(len(dirs), skipped))
}

func dropMsg(added, skipped int) string {
	s := fmt.Sprintf("Added %d component(s)", added)
	if skipped > 0 {
		s += fmt.Sprintf(", skipped %d (not a folder or already on the board)", skipped)
	}
	return s
}

func (u *ui) dropStatus(s string) {
	if u.graph != nil && u.graph.OnHover != nil {
		u.graph.OnHover(s)
	}
}

// worldAt converts a window canvas position to graph world units, and
// reports whether it lies inside the graph view.
func (g *GraphView) worldAt(pos fyne.Position) (float32, float32, bool) {
	if g.scale == 0 || !g.Visible() {
		return 0, 0, false
	}
	d := fyne.CurrentApp().Driver()
	origin := d.AbsolutePositionForObject(g)
	lx, ly := pos.X-origin.X, pos.Y-origin.Y
	if lx < 0 || ly < 0 || lx > g.size.Width || ly > g.size.Height {
		return 0, 0, false
	}
	c := g.center()
	return (lx - c.X) / g.scale, (ly - c.Y) / g.scale, true
}

// projectAt is the project node whose drop halo covers world point (x, y),
// the nearest if several do; nil if none.
func (g *GraphView) projectAt(x, y float32) *gnode {
	var best *gnode
	bestD := float32(math.MaxFloat32)
	for _, n := range g.nodes {
		if n.proj == nil {
			continue
		}
		dx, dy := n.x-x, n.y-y
		d2 := dx*dx + dy*dy
		hr := n.r + haloPad
		if d2 <= hr*hr && d2 < bestD {
			best, bestD = n, d2
		}
	}
	return best
}
