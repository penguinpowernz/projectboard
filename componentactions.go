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
	u.setCurrentComp(c.ID)
	actions := u.componentKeyActions(c)
	title := c.Name
	if strings.TrimSpace(title) == "" {
		title = "Component"
	}
	u.showActionGrid(title, "c:"+c.ID, NewPathLabel(tildePath(c.Path)), actions, nil)
}

// componentKeyActions lists what can be done with c, each with its key. The
// actions modal and the graph's floating action bar both use it, so a key
// does the same thing in each (the component page shows them all but p,
// which shows the README that page already shows, in a modal: readme.go;
// p again there opens the component page). t opens a Terminal sub-menu (sub): t
// again for the embedded terminal page, o for the configured OS terminal.
// a picks one of c's agent tasks to start the agent on (agent.go); it
// takes the place of the context drawer's a hotkey (add an agent task)
// here, since the picker can add tasks too. d opens the documents page
// (docs.go): the component's markdown and PDF files. s opens a SoW sub-menu
// (sowlist.go): n creates a statement of work, l lists them and 1-3 open
// the most recently used. n opens a Notes sub-menu (notesmenu.go): n adds a
// note, l lists them. Remove asks in place
// (confirm) where the bar or grid can, and with a dialog elsewhere (run).
func (u *ui) componentKeyActions(c *Component) []keyAction {
	cmd := func(key rune, label, short string, icon fyne.Resource, cmdline string) keyAction {
		return keyAction{
			key: key, label: label, short: short, icon: icon,
			run:      func() { u.run(cmdline, c) },
			disabled: strings.TrimSpace(cmdline) == "",
		}
	}
	custom := strings.TrimSpace(u.board.CustomLabel(c))
	if custom == "" {
		custom = "Editor"
	}
	acts := []keyAction{
		{key: 'p', label: "Show README", short: "README", icon: theme.FileTextIcon(), run: func() { u.showReadmeModal(c) }},
		{key: 't', label: "Terminal…", short: "Terminal…", icon: theme.ComputerIcon(), sub: []keyAction{
			{key: 't', label: "Open embedded terminal", short: "Embedded", icon: theme.ComputerIcon(), run: func() { u.showComponentPage(c) }},
			{key: 'o', label: "Open OS terminal", short: "OS terminal", icon: theme.ComputerIcon(),
				run:      func() { runCommandArgs(u.board.TerminalCmd(c), c.Path, nil, c.EnvPairs(), u.commandErr) },
				disabled: strings.TrimSpace(u.board.TerminalCmd(c)) == ""},
			{key: 'e', label: "Environment variables…", short: "Env vars", icon: theme.DocumentCreateIcon(), run: func() { u.envDialog(c) }},
		}},
		{key: 'a', label: "Start agent on a task…", short: "Agent", icon: theme.ListIcon(), run: func() { u.agentTaskPicker(c) }},
		{key: 'd', label: "Documents", short: "Docs", icon: theme.DocumentIcon(), run: func() { u.showDocsPage(c) }},
		{key: 's', label: "Statements of work…", short: "SoW…", icon: theme.ContentPasteIcon(), sub: u.sowActions(c)},
		{key: 'n', label: "Notes…", short: "Notes…", icon: theme.DocumentIcon(), sub: u.notesActions(c)},
		{key: 'i', label: "Remedial work…", short: "Remedial", icon: theme.WarningIcon(), run: func() { u.remedialWork(c) }},
		cmd('f', "Open folder", "Folder", theme.FolderOpenIcon(), u.board.FilesCmd(c)),
		cmd('o', openInLabel(u.board.CustomLabel(c)), custom, theme.MediaPlayIcon(), u.board.CustomCmd(c)),
		{key: 'e', label: "Edit…", short: "Edit", icon: theme.DocumentCreateIcon(), run: func() { u.componentDialog(c) }},
		{key: 'c', label: "Copy path", short: "Copy path", icon: theme.ContentCopyIcon(), run: func() { u.app.Clipboard().SetContent(c.Path) }},
		{key: 'r', label: "Remove…", short: "Remove", icon: theme.DeleteIcon(), run: func() { u.deleteComponent(c) },
			confirm: func() { u.removeComponent(c) }},
	}
	// b shows the DEBIAN/control file(s), only for a component that has one
	// (debmodal.go).
	if ctl := quickDebControls(c.Path); len(ctl) > 0 {
		deb := keyAction{key: 'b', label: "Debian package info", short: "Debian", icon: theme.DownloadIcon(), run: func() { u.showDebianModal(c) }}
		acts = append(acts[:3], append([]keyAction{deb}, acts[3:]...)...)
	}
	// m opens a Make sub-menu of the Makefile's targets, only for a component
	// with a Makefile (makemenu.go).
	if sub := u.makeActions(c); len(sub) > 0 {
		mk := keyAction{key: 'm', label: "Make…", short: "Make…", icon: theme.MediaPlayIcon(), sub: sub}
		acts = append(acts[:len(acts)-1], mk, acts[len(acts)-1])
	}
	// g shows the git status, only for a component in a git repository
	// (gitmodal.go).
	if isGitRepoQuick(c.Path) {
		acts = append(acts, keyAction{key: 'g', label: "Git status", short: "Git", icon: theme.StorageIcon(), run: func() { u.showGitModal(c) }})
	}
	return acts
}

// projectKeyActions lists what can be done with project p, each with its
// key, for the graph's floating action bar.
func (u *ui) projectKeyActions(p *Project) []keyAction {
	return []keyAction{
		{key: 's', label: "Show only this project", short: "Show only", icon: theme.VisibilityIcon(), run: func() { u.selectProject(p.ID) }},
		{key: 'p', label: "Open project page", short: "Page", icon: theme.FolderOpenIcon(), run: func() { u.showProjectPage(p) }},
		{key: 'n', label: "New sub-project…", short: "Sub-project", icon: theme.ContentAddIcon(), run: func() { u.projectDialogIn(nil, p.ID) }},
		{key: 'e', label: "Edit…", short: "Edit", icon: theme.DocumentCreateIcon(), run: func() { u.projectDialog(p) }},
		{key: 'd', label: "Delete…", short: "Delete", icon: theme.DeleteIcon(), run: func() { u.deleteProject(p) }},
	}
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
