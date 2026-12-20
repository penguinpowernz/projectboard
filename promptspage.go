package main

import (
	"os"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The prompts page shows prompts.log (promptlog.go) read-only, the newest
// prompt first. It is read again each time the page is shown or Refresh is
// pressed.

const viewPrompts = "prompts"

// promptEntry is one prompt in the log: its header line and its text.
type promptEntry struct {
	Header string // e.g. "2026-01-02T15:04:05Z | component: x | agent: y"
	Body   string
}

// parsePromptLog splits the text of prompts.log into entries, in file order.
func parsePromptLog(text string) []promptEntry {
	var out []promptEntry
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "=== ") && strings.HasSuffix(line, " ===") {
			out = append(out, promptEntry{Header: strings.TrimSuffix(strings.TrimPrefix(line, "=== "), " ===")})
			continue
		}
		if len(out) > 0 {
			out[len(out)-1].Body += line + "\n"
		}
	}
	for i := range out {
		out[i].Body = strings.TrimRight(out[i].Body, "\n")
	}
	return out
}

// promptsPage is the prompts log page.
type promptsPage struct {
	pane  *fyne.Container
	rows  *fyne.Container
	empty *widget.Label
	path  string // the log to show; "" means promptLogPath()
}

func (u *ui) buildPromptsPage() *promptsPage {
	p := &promptsPage{}
	title := widget.NewLabelWithStyle("Prompts log", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameSubHeadingText
	refresh := newIconButton("Refresh", theme.ViewRefreshIcon(), u.refreshPromptsPage)
	head := container.NewBorder(nil, nil, title, refresh)
	p.rows = container.NewVBox()
	p.empty = widget.NewLabel("")
	p.empty.Alignment = fyne.TextAlignCenter
	p.empty.Importance = widget.LowImportance
	p.pane = container.NewBorder(container.NewVBox(container.NewPadded(head), widget.NewSeparator()),
		nil, nil, nil, container.NewVScroll(container.NewVBox(p.rows, p.empty)))
	p.pane.Hide()
	return p
}

func (u *ui) refreshPromptsPage() {
	p := u.promptsPage
	path := p.path
	if path == "" {
		path = promptLogPath()
	}
	b, err := os.ReadFile(path)
	entries := parsePromptLog(string(b))
	p.rows.Objects = nil
	for i := len(entries) - 1; i >= 0; i-- { // newest first
		e := entries[i]
		head := widget.NewLabelWithStyle(e.Header, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		body := widget.NewLabel(e.Body)
		body.Wrapping = fyne.TextWrapWord
		p.rows.Add(container.NewVBox(head, body, widget.NewSeparator()))
	}
	switch {
	case len(entries) > 0:
		p.empty.SetText("")
	case err != nil && !os.IsNotExist(err):
		p.empty.SetText("could not read " + promptLogName + ": " + err.Error())
	default:
		p.empty.SetText("no prompts have been sent to an agent yet")
	}
	p.rows.Refresh()
}
