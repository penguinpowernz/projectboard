package main

import (
	"image/color"
	"strings"
)

// graphNodeSwitcher (Ctrl+Space on the graph view) fuzzy-selects one of the
// nodes currently drawn on the graph, project or component, then selects
// it and centres the view on it (GraphView.FocusNode, as Ctrl+P does for
// components). Project rows show their parent path; component rows show
// their project's path, which the filter also matches.
func (u *ui) graphNodeSwitcher() {
	if u.view != viewGraph || u.graph == nil || u.info.visible() || u.docs.visible() || u.cpage.compID != "" {
		return
	}
	type target struct {
		id   string
		proj *Project
		comp *Component
	}
	var (
		targets []target
		items   []switcherItem
	)
	for _, n := range u.graph.nodes {
		switch {
		case n.proj != nil:
			path := strings.Join(u.board.ProjectPath(n.proj), " › ")
			targets = append(targets, target{id: n.id, proj: n.proj})
			items = append(items, switcherItem{
				label: "▣ " + path,
				match: path,
				color: parseHex(n.proj.Color),
			})
		case n.comp != nil:
			c := n.comp
			name := c.Name
			if strings.TrimSpace(name) == "" {
				name = tildePath(c.Path)
			}
			it := switcherItem{label: name, match: name, color: color.Transparent}
			if p := u.board.Project(c.ProjectID); p != nil {
				path := strings.Join(u.board.ProjectPath(p), " › ")
				it.label = name + "  —  " + path
				it.match = name + " " + path
				it.color = parseHex(p.Color)
			}
			targets = append(targets, target{id: n.id, comp: c})
			items = append(items, it)
		}
	}
	u.showSwitcher(switcher{
		title:       "Find node",
		placeholder: "type to filter graph nodes…",
		empty:       "No nodes on the graph.",
		hint:        "↑/↓ to select · Enter to select and centre it · Esc to close",
		items:       items,
		choose: func(i int) {
			if u.view != viewGraph {
				return
			}
			t := targets[i]
			u.graph.SetHints(false)
			switch {
			case t.comp != nil:
				for _, cur := range u.board.Components {
					if cur == t.comp { // not deleted meanwhile
						u.showInGraph(cur)
						return
					}
				}
			case t.proj != nil:
				if u.board.Project(t.proj.ID) == nil { // deleted meanwhile
					return
				}
				if !u.graph.FocusNode(t.id) {
					// The graph was rebuilt with a narrower filter.
					u.showAllProjects()
					u.refreshGrid()
					u.graph.FocusNode(t.id)
				}
			}
		},
	})
}
