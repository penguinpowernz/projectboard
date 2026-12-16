package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// componentActions offers what can be done with a component, e.g. after
// double-clicking it on the graph page or picking it with Ctrl+P, as a grid
// of large buttons that can also be pressed by typing their letters.
//
// Commands go through runCommand, which hands the path to the configured
// command line in $COMP_PATH/$PWD rather than splicing it into the shell
// string, so odd characters in a path can't inject shell code.
func (u *ui) componentActions(c *Component) {
	cmd := func(key rune, label string, icon fyne.Resource, cmdline string) keyAction {
		return keyAction{
			key: key, label: label, icon: icon,
			run:      func() { u.run(cmdline, c) },
			disabled: strings.TrimSpace(cmdline) == "",
		}
	}
	actions := []keyAction{
		cmd('t', "Open terminal", theme.ComputerIcon(), u.board.TerminalCmd(c)),
		cmd('f', "Open folder", theme.FolderOpenIcon(), u.board.FilesCmd(c)),
		cmd('o', openInLabel(u.board.CustomLabel(c)), theme.MediaPlayIcon(), u.board.CustomCmd(c)),
		{key: 'e', label: "Edit…", icon: theme.DocumentCreateIcon(), run: func() { u.componentDialog(c) }},
		{key: 'c', label: "Copy path", icon: theme.ContentCopyIcon(), run: func() { u.app.Clipboard().SetContent(c.Path) }},
		{key: 'r', label: "Remove…", icon: theme.DeleteIcon(), run: func() { u.deleteComponent(c) }},
	}

	title := c.Name
	if strings.TrimSpace(title) == "" {
		title = "Component"
	}
	u.showActionGrid(title, NewPathLabel(tildePath(c.Path)), actions, nil)
}

// openInLabel turns a custom command label into a button caption,
// e.g. "Editor" -> "Open in editor", "VS Code" -> "Open in VS Code".
func openInLabel(label string) string {
	l := strings.TrimSpace(label)
	switch {
	case l == "" || strings.EqualFold(l, "editor"):
		return "Open in editor"
	case strings.EqualFold(l, "custom"):
		return "Run custom command"
	}
	return "Open in " + l
}
