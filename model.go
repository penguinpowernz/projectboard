package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// Project groups components together and gives them a shared colour.
type Project struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"` // #rrggbb

	// ParentID makes this a sub-project of another project. Empty means a
	// top-level project.
	ParentID string `json:"parent_id,omitempty"`
}

// Component is a single path on disk shown as a card on the board.
type Component struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	ProjectID string `json:"project_id,omitempty"`

	// Per-component command overrides. Empty means use the board default.
	FilesCmd    string `json:"files_cmd,omitempty"`
	TerminalCmd string `json:"terminal_cmd,omitempty"`

	CustomLabel string `json:"custom_label,omitempty"`
	CustomCmd   string `json:"custom_cmd,omitempty"`
}

// Settings holds the board-wide default commands.
type Settings struct {
	FilesCmd    string `json:"files_cmd"`
	TerminalCmd string `json:"terminal_cmd"`
	CustomLabel string `json:"custom_label"`
	CustomCmd   string `json:"custom_cmd"`

	// GraphAbsolute turns off the graph's physics: nodes stay exactly where
	// they were put, at the positions kept in Board.GraphPos.
	GraphAbsolute bool `json:"graph_absolute,omitempty"`
}

// GraphPoint is a node's position on the graph, in world units.
type GraphPoint struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// Board is everything that gets persisted.
type Board struct {
	Settings   Settings     `json:"settings"`
	Projects   []*Project   `json:"projects"`
	Components []*Component `json:"components"`

	// GraphPos is where each graph node sits, keyed by node id ("p:<id>"
	// for a project, "c:<id>" for a component). Used in absolute mode.
	GraphPos map[string]GraphPoint `json:"graph_positions,omitempty"`

	path string
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultSettings() Settings {
	s := Settings{
		FilesCmd:    `xdg-open "$COMP_PATH"`,
		TerminalCmd: `cd "$COMP_PATH" && x-terminal-emulator`,
		CustomLabel: "Editor",
		CustomCmd:   `code "$COMP_PATH"`,
	}
	if _, err := exec.LookPath("cosmic-files"); err == nil {
		s.FilesCmd = `cosmic-files "$COMP_PATH"`
	}
	if _, err := exec.LookPath("cosmic-term"); err == nil {
		s.TerminalCmd = `cd "$COMP_PATH" && cosmic-term`
	}
	return s
}

func boardPath() string {
	if p := os.Getenv("PROJECTBOARD_FILE"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "projectboard", "board.json")
}

func loadBoard(path string) (*Board, error) {
	b := &Board{Settings: defaultSettings(), path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, b); err != nil {
		return nil, err
	}
	b.path = path
	b.fixParents()
	return b, nil
}

// fixParents drops parent links that point at missing projects or form a
// cycle, so a hand-edited or damaged board still loads as a proper tree.
func (b *Board) fixParents() {
	for _, p := range b.Projects {
		if p.ParentID == "" {
			continue
		}
		if b.Project(p.ParentID) == nil || b.IsAncestor(p.ID, p.ParentID) {
			p.ParentID = ""
		}
	}
}

func (b *Board) Save() error {
	if err := os.MkdirAll(filepath.Dir(b.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp := b.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, b.path)
}

func (b *Board) Project(id string) *Project {
	if id == "" {
		return nil
	}
	for _, p := range b.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// IsAncestor reports whether project ancestorID is id itself or one of the
// projects above id. Walking stops on a repeat, so a corrupt cycle can't
// loop forever.
func (b *Board) IsAncestor(ancestorID, id string) bool {
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		if id == ancestorID {
			return true
		}
		seen[id] = true
		p := b.Project(id)
		if p == nil {
			return false
		}
		id = p.ParentID
	}
	return false
}

// CanSetParent reports whether project id may be moved under parentID
// without becoming its own ancestor. An empty parentID is always allowed.
func (b *Board) CanSetParent(id, parentID string) bool {
	if parentID == "" {
		return true
	}
	if b.Project(parentID) == nil {
		return false
	}
	return id == "" || !b.IsAncestor(id, parentID)
}

// SubProjects returns the direct sub-projects of id in board order; an
// empty id gives the top-level projects.
func (b *Board) SubProjects(id string) []*Project {
	var out []*Project
	for _, p := range b.Projects {
		if p.ParentID == id {
			out = append(out, p)
		}
	}
	return out
}

// ProjectPath returns the names from the top-level project down to p,
// e.g. ["Work", "Website"].
func (b *Board) ProjectPath(p *Project) []string {
	var names []string
	seen := map[string]bool{}
	for p != nil && !seen[p.ID] {
		seen[p.ID] = true
		names = append([]string{p.Name}, names...)
		p = b.Project(p.ParentID)
	}
	return names
}

// TreeProject is a project with its depth in the project tree.
type TreeProject struct {
	*Project
	Depth int
}

// ProjectTree lists every project depth-first, each parent followed by its
// sub-projects, keeping board order among siblings.
func (b *Board) ProjectTree() []TreeProject {
	out := make([]TreeProject, 0, len(b.Projects))
	seen := map[string]bool{}
	var walk func(parentID string, depth int)
	walk = func(parentID string, depth int) {
		for _, p := range b.Projects {
			if p.ParentID != parentID || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			out = append(out, TreeProject{p, depth})
			walk(p.ID, depth+1)
		}
	}
	walk("", 0)
	// Anything unreachable (a dangling parent link) is shown at the top.
	for _, p := range b.Projects {
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, TreeProject{p, 0})
			walk(p.ID, 1)
		}
	}
	return out
}

// RemoveProject deletes a project. Its components become unassigned and its
// sub-projects move up to the deleted project's parent.
func (b *Board) RemoveProject(id string) {
	parentID := ""
	if p := b.Project(id); p != nil {
		parentID = p.ParentID
	}
	for _, p := range b.Projects {
		if p.ParentID == id {
			p.ParentID = parentID
		}
	}
	out := b.Projects[:0]
	for _, p := range b.Projects {
		if p.ID != id {
			out = append(out, p)
		}
	}
	b.Projects = out
	delete(b.GraphPos, "p:"+id)
	for _, c := range b.Components {
		if c.ProjectID == id {
			c.ProjectID = ""
		}
	}
}

func (b *Board) RemoveComponent(id string) {
	out := b.Components[:0]
	for _, c := range b.Components {
		if c.ID != id {
			out = append(out, c)
		}
	}
	b.Components = out
	delete(b.GraphPos, "c:"+id)
}

// SetGraphPos records where graph node id sits.
func (b *Board) SetGraphPos(id string, x, y float32) {
	if b.GraphPos == nil {
		b.GraphPos = map[string]GraphPoint{}
	}
	b.GraphPos[id] = GraphPoint{x, y}
}

// The order of Components and Projects in the saved board is their display
// order; these move one item to where another is, keeping the rest in order.

// MoveComponent moves component id to the position of component targetID.
func (b *Board) MoveComponent(id, targetID string) {
	from, to := -1, -1
	for i, c := range b.Components {
		switch c.ID {
		case id:
			from = i
		case targetID:
			to = i
		}
	}
	moveIndex(b.Components, from, to)
}

// MoveProject moves project id to the position of project targetID.
func (b *Board) MoveProject(id, targetID string) {
	from, to := -1, -1
	for i, p := range b.Projects {
		switch p.ID {
		case id:
			from = i
		case targetID:
			to = i
		}
	}
	moveIndex(b.Projects, from, to)
}

// Effective commands, falling back to board defaults.
func (b *Board) FilesCmd(c *Component) string {
	if c.FilesCmd != "" {
		return c.FilesCmd
	}
	return b.Settings.FilesCmd
}

func (b *Board) TerminalCmd(c *Component) string {
	if c.TerminalCmd != "" {
		return c.TerminalCmd
	}
	return b.Settings.TerminalCmd
}

func (b *Board) CustomCmd(c *Component) string {
	if c.CustomCmd != "" {
		return c.CustomCmd
	}
	return b.Settings.CustomCmd
}

func (b *Board) CustomLabel(c *Component) string {
	if c.CustomCmd != "" && c.CustomLabel != "" {
		return c.CustomLabel
	}
	if c.CustomCmd != "" {
		return "Custom"
	}
	if b.Settings.CustomLabel != "" {
		return b.Settings.CustomLabel
	}
	return "Custom"
}
