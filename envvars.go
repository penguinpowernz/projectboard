package main

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// Per-component environment variables (Component.Env): KEY=VALUE per line,
// given to every terminal started under the component. They reach tmux as
// "-e KEY=VALUE" arguments and OS terminals through the process environment,
// each one its own argv/env entry, so a value is never parsed as shell code.

// validEnvKey reports whether k is a plain environment variable name.
func validEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// parseEnv reads KEY=VALUE lines. Blank lines and lines starting with # are
// skipped. The value is everything after the first "=", used as is.
func parseEnv(text string) ([]string, error) {
	var out []string
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		switch {
		case !ok:
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", i+1)
		case !validEnvKey(k):
			return nil, fmt.Errorf("line %d: invalid name %q (letters, digits and _, not starting with a digit)", i+1, k)
		case strings.ContainsRune(v, 0):
			return nil, fmt.Errorf("line %d: value contains a NUL byte", i+1)
		}
		out = append(out, k+"="+v)
	}
	return out, nil
}

// EnvPairs is c's valid KEY=VALUE entries; bad lines (hand-edited board
// file) are skipped rather than passed on.
func (c *Component) EnvPairs() []string {
	var out []string
	for _, line := range strings.Split(c.Env, "\n") {
		if p, err := parseEnv(line); err == nil {
			out = append(out, p...)
		}
	}
	return out
}

// tmuxEnvArgs turns env entries into "-e KEY=VALUE" arguments for tmux new-session.
func tmuxEnvArgs(env []string) []string {
	var args []string
	for _, e := range env {
		args = append(args, "-e", e)
	}
	return args
}

// envDialog edits c's environment variables in a text area.
func (u *ui) envDialog(c *Component) {
	e := widget.NewMultiLineEntry()
	e.SetText(c.Env)
	e.SetPlaceHolder("KEY=VALUE, one per line")
	e.SetMinRowsVisible(8)
	e.Validator = func(t string) error { _, err := parseEnv(t); return err }
	dlg := newFormDialog("Environment – "+componentTitle(c), "Save", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Variables", e),
	}, func(ok bool) {
		if !ok {
			return
		}
		c.Env = strings.TrimSpace(e.Text)
		if err := u.board.Save(); err != nil {
			showErr(err, u.win)
		}
	}, u.win)
	dlg.Resize(u.bigDialogSize(fyne.NewSize(560, 0)))
	modals.show(dlg)
	u.win.Canvas().Focus(e)
}
