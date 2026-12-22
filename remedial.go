package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// remedialOpts are the choices on the remedial work popup.
type remedialOpts struct {
	Bugs     bool   // look for bugs
	Security bool   // look for security issues
	DeadCode bool   // look for dead code
	Fix      bool   // fix what is found, rather than only report it
	Commit   bool   // commit the changes (only meaningful with Fix)
	Context  string // additional context, appended as given
}

// remedialPrompt builds the boilerplate prompt for the remedial work agent:
// a review for whichever of bugs, security issues and dead code are ticked,
// then either a report only (Fix unticked) or fixes, which are committed if
// Commit is ticked. With no review ticked there is nothing to ask, so it
// returns "".
func remedialPrompt(o remedialOpts) string {
	var what []string
	if o.Bugs {
		what = append(what, "bugs")
	}
	if o.Security {
		what = append(what, "security issues")
	}
	if o.DeadCode {
		what = append(what, "dead code")
	}
	if len(what) == 0 {
		return ""
	}
	list := what[0]
	switch n := len(what); {
	case n == 2:
		list = what[0] + " and " + what[1]
	case n > 2:
		list = strings.Join(what[:n-1], ", ") + " and " + what[n-1]
	}
	var b strings.Builder
	b.WriteString("Review this project for " + list + ".")
	if o.Fix {
		b.WriteString(" Fix each problem you find, keeping the changes minimal and the existing tests passing, then summarise what you changed.")
		if o.Commit {
			b.WriteString(" Commit the changes when you are done.")
		}
	} else {
		b.WriteString(" Do not change any files: only report what you find, with the file and line of each problem and a suggested fix.")
	}
	if ctx := strings.TrimSpace(o.Context); ctx != "" {
		b.WriteString("\n\nAdditional context:\n" + ctx)
	}
	return b.String()
}

// remedialWork opens the remedial work popup for c: B, S and D tick what to
// look for (bugs, security issues, dead code), F ticks "just fix it" (else
// the agent only reports), C ticks "commit the changes", X adds context, and
// Enter or Start sends remedialPrompt to the agent with the chosen model and
// effort (the picker the agent start dialog uses). Escape or Cancel sends
// nothing.
func (u *ui) remedialWork(c *Component) {
	bugs := widget.NewCheck("Bugs  (B)", nil)
	sec := widget.NewCheck("Security issues  (S)", nil)
	dead := widget.NewCheck("Dead code  (D)", nil)
	fix := widget.NewCheck("Just fix it  (F)", nil)
	commit := widget.NewCheck("Commit changes  (C)", nil)
	bugs.Checked, sec.Checked = true, true
	// A clicked check takes focus, which would swallow the hotkeys.
	unfocus := func(bool) { u.win.Canvas().Unfocus() }
	for _, ck := range []*widget.Check{bugs, sec, dead, fix, commit} {
		ck.OnChanged = unfocus
	}

	ctxEntry := newEscEntry()
	ctxEntry.MultiLine = true
	ctxEntry.Wrapping = fyne.TextWrapWord
	ctxEntry.SetPlaceHolder("Anything else the agent should know (optional)")
	ctxEntry.SetMinRowsVisible(4)
	ctxAcc := widget.NewAccordion(widget.NewAccordionItem("Additional context", ctxEntry))
	toggleCtx := func() {
		if ctxAcc.Items[0].Open {
			ctxAcc.Close(0)
			u.win.Canvas().Unfocus()
		} else {
			ctxAcc.Open(0)
			u.win.Canvas().Focus(ctxEntry)
		}
	}
	opts := func() remedialOpts {
		return remedialOpts{Bugs: bugs.Checked, Security: sec.Checked, DeadCode: dead.Checked,
			Fix: fix.Checked, Commit: commit.Checked, Context: ctxEntry.Text}
	}

	content := container.NewVBox(bugs, sec, dead, widget.NewSeparator(), fix, commit, widget.NewSeparator(), ctxAcc)
	provider := u.board.agentProviderKey()
	ms := newAgentModelPicker(u.board.AgentModelConfig(provider), nil, u.board.lastAgentChoice(), func() { u.win.Canvas().Unfocus() })
	keys := "B / S / D / F / C toggle · X add context"
	if rows := ms.rows(); len(rows) > 0 {
		content.Add(widget.NewSeparator())
		for _, r := range rows {
			content.Add(r)
		}
		keys += ms.hint()
	}
	hint := widget.NewLabel(keys + " · Enter start · Esc cancel")
	hint.Importance = widget.LowImportance
	content.Add(hint)

	d := dialog.NewCustomWithoutButtons("Remedial work – "+componentTitle(c), content, u.win)
	started := false
	run := func() {
		prompt := remedialPrompt(opts())
		if started || prompt == "" {
			return
		}
		started = true
		ch := ms.choice()
		s := &u.board.Settings
		if ms.offered() && s.AgentLast[provider] != ch {
			if s.AgentLast == nil {
				s.AgentLast = map[string]AgentChoice{}
			}
			s.AgentLast[provider] = ch
			u.save()
		}
		d.Hide()
		if u.componentByID(c.ID) != c {
			return
		}
		u.startAgentTitled(c, "remedial", prompt, "", ch)
	}
	ok := newIconButton("Start", theme.MediaPlayIcon(), run)
	ok.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{newIconButton("Cancel", theme.CancelIcon(), d.Hide), ok})
	d.Resize(u.bigDialogSize(fyne.NewSize(520, 0)))
	toggle := func(ck *widget.Check) { ck.SetChecked(!ck.Checked) }
	modals.showWithKeys(d, func(r rune) bool {
		switch r {
		case 'b', 'B':
			toggle(bugs)
		case 's', 'S':
			toggle(sec)
		case 'd', 'D':
			toggle(dead)
		case 'f', 'F':
			toggle(fix)
		case 'c', 'C':
			toggle(commit)
		case 'x', 'X':
			toggleCtx()
		case 'm':
			return ms.stepModel(1)
		case 'M':
			return ms.stepModel(-1)
		case '+', '=':
			return ms.stepEffort(1)
		case '-', '_':
			return ms.stepEffort(-1)
		default:
			return false
		}
		return true
	}, func(k *fyne.KeyEvent) bool {
		switch k.Name {
		case fyne.KeyReturn, fyne.KeyEnter:
			run()
			return true
		case fyne.KeyRight:
			return ms.stepEffort(1)
		case fyne.KeyLeft:
			return ms.stepEffort(-1)
		}
		return false
	})
}
