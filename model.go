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
}

// Board is everything that gets persisted.
type Board struct {
	Settings   Settings     `json:"settings"`
	Projects   []*Project   `json:"projects"`
	Components []*Component `json:"components"`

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
	return b, nil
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

func (b *Board) RemoveProject(id string) {
	out := b.Projects[:0]
	for _, p := range b.Projects {
		if p.ID != id {
			out = append(out, p)
		}
	}
	b.Projects = out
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
