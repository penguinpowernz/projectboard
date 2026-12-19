package main

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Extra instructions the agent start dialog can add to an agent task.
const (
	agentReviewText    = "When the work is done, do a static analysis of your changes for bugs and security issues, and fix any you find."
	agentCommitText    = "When the work is done, commit the changes to the repository with a relevant commit message."
	agentSubagentsText = "Use subagents to do the work: give each one a task, or an independent part of one, and run them in parallel where they don't depend on each other."
)

// agentExtras are the extra instructions chosen in the agent start dialog.
type agentExtras struct {
	subagents, review, commit bool
	context                   string // additional context typed in the dialog
}

// agentPrompt is task with the chosen extra instructions after it: the
// subagents first, then the review before the commit so that its fixes
// are committed too.
func agentPrompt(task string, o agentExtras) string {
	task = strings.TrimSpace(task)
	if c := strings.TrimSpace(o.context); c != "" && task != "" {
		task += "\n\nAdditional context:\n" + c
	}
	var extra []string
	if o.subagents {
		extra = append(extra, agentSubagentsText)
	}
	if o.review {
		extra = append(extra, agentReviewText)
	}
	if o.commit {
		if o.review {
			extra = append(extra, "After that, commit all the changes, fixes included, to the repository with a relevant commit message.")
		} else {
			extra = append(extra, agentCommitText)
		}
	}
	if task == "" || len(extra) == 0 {
		return task
	}
	return task + "\n\n" + strings.Join(extra, "\n")
}

// agentOptions asks, before an agent task is started in c, which extra
// instructions to give the agent: X expands a box for additional context to append to the prompt (not
// remembered), S ticks "use subagents", B ticks
// "review for bugs and security after the changes", C ticks "commit the changes when done" (also
// clickable), Enter or Start runs start with the task's prompt, and Escape
// or Cancel starts nothing. The choices are remembered in the settings for
// next time.
//
// If the agent has models or effort levels to choose from (agentmodels.go)
// it also picks the model (M for the next, Shift+M the previous) and the
// effort with a slider (←/→ or -/+), starting at preset (a task's last
// choice) or, if nil, at the last choice made for the agent. The chosen
// model and effort go to start, and are remembered as the last choice.
func (u *ui) agentOptions(c *Component, task string, preset *AgentChoice, start func(prompt string, ch AgentChoice)) {
	s := &u.board.Settings
	subagents := widget.NewCheck("Use subagents to do the work  (S)", nil)
	review := widget.NewCheck("Bug and security review after the changes  (B)", nil)
	commit := widget.NewCheck("Commit the changes when the work is done  (C)", nil)
	subagents.Checked, review.Checked, commit.Checked = s.AgentSubagents, s.AgentReview, s.AgentCommit
	// A clicked check takes focus, which would swallow the hotkeys and
	// Enter; give the keys back to the dialog.
	var refresh func()
	unfocus := func(bool) { u.win.Canvas().Unfocus(); refresh() }
	subagents.OnChanged, review.OnChanged, commit.OnChanged = unfocus, unfocus, unfocus

	// Optional extra context for the prompt, collapsed until asked for.
	ctxEntry := newEscEntry()
	ctxEntry.MultiLine = true
	ctxEntry.Wrapping = fyne.TextWrapWord
	ctxEntry.SetPlaceHolder("Anything else the agent should know (optional)")
	ctxEntry.SetMinRowsVisible(4)
	extras := func() agentExtras {
		return agentExtras{subagents: subagents.Checked, review: review.Checked, commit: commit.Checked, context: ctxEntry.Text}
	}

	preview := widget.NewLabel(oneLine(task))
	preview.Wrapping = fyne.TextWrapWord
	preview.Importance = widget.LowImportance
	// The full prompt that will be sent, collapsed until asked for.
	payload := widget.NewLabel("")
	payload.Wrapping = fyne.TextWrapWord
	refresh = func() {
		payload.SetText(agentPrompt(task, extras()))
	}
	refresh()
	ctxEntry.OnChanged = func(string) { refresh() }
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
	payloadAcc := widget.NewAccordion(widget.NewAccordionItem("Payload", payload))
	content := container.NewVBox(preview, payloadAcc, ctxAcc, widget.NewSeparator(), subagents, review, commit)

	provider := u.board.agentProviderKey()
	ms := newAgentModelPicker(u.board.AgentModelConfig(provider), preset, u.board.lastAgentChoice(), func() { u.win.Canvas().Unfocus() })
	keys := "S / B / C toggle · X add context"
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

	d := dialog.NewCustomWithoutButtons("Start "+agentName(u.board)+" – "+componentTitle(c), content, u.win)
	started := false
	run := func() {
		if started {
			return
		}
		started = true
		o := extras()
		ch := ms.choice()
		changed := false
		if s.AgentSubagents != o.subagents || s.AgentReview != o.review || s.AgentCommit != o.commit {
			s.AgentSubagents, s.AgentReview, s.AgentCommit = o.subagents, o.review, o.commit
			changed = true
		}
		if ms.offered() && s.AgentLast[provider] != ch {
			if s.AgentLast == nil {
				s.AgentLast = map[string]AgentChoice{}
			}
			s.AgentLast[provider] = ch
			changed = true
		}
		if changed {
			u.save()
		}
		d.Hide()
		start(agentPrompt(task, o), ch)
	}
	ok := newIconButton("Start", theme.MediaPlayIcon(), run)
	ok.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{newIconButton("Cancel", theme.CancelIcon(), d.Hide), ok})
	d.Resize(u.bigDialogSize(fyne.NewSize(520, 0)))
	modals.showWithKeys(d, func(r rune) bool {
		switch r {
		case 's', 'S':
			subagents.SetChecked(!subagents.Checked)
		case 'b', 'B':
			review.SetChecked(!review.Checked)
		case 'c', 'C':
			commit.SetChecked(!commit.Checked)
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

// agentModelPicker is the agent start dialog's model list and effort
// slider. A list with fewer than two entries shows nothing: its only
// entry (if any) is always chosen.
type agentModelPicker struct {
	cfg       AgentModelConfig
	model     *escSelect
	effort    *escSlider
	effortLbl *widget.Label
	m, e      int // the chosen model's and effort's index
}

// newAgentModelPicker offers cfg's models and efforts, starting at preset
// if not nil, else at last. unfocus is called after a click on the list or
// slider, to give the keys back to the dialog.
func newAgentModelPicker(cfg AgentModelConfig, preset *AgentChoice, last AgentChoice, unfocus func()) *agentModelPicker {
	p := &agentModelPicker{cfg: cfg}
	start := last
	if preset != nil {
		start = *preset
	}
	p.m = modelIndex(cfg.Models, start.Model)
	p.e = effortIndex(cfg.Efforts, start.Effort)
	if len(cfg.Models) > 1 {
		labels := make([]string, len(cfg.Models))
		for i, m := range cfg.Models {
			labels[i] = m.Label
		}
		p.model = newEscSelect(labels)
		p.model.SetSelectedIndex(p.m)
		p.model.OnChanged = func(string) {
			if i := p.model.SelectedIndex(); i >= 0 {
				p.m = i
			}
			unfocus()
		}
	}
	if len(cfg.Efforts) > 1 {
		p.effortLbl = widget.NewLabel(p.effortText())
		p.effort = newEscSlider(0, float64(len(cfg.Efforts)-1))
		p.effort.SetValue(float64(p.e))
		p.effort.OnChanged = func(v float64) {
			p.e = min(max(int(v+0.5), 0), len(cfg.Efforts)-1)
			p.effortLbl.SetText(p.effortText())
		}
		p.effort.OnChangeEnded = func(float64) { unfocus() }
	}
	return p
}

func (p *agentModelPicker) effortText() string {
	return "Effort: " + effortLabel(p.cfg.Efforts[p.e])
}

// offered reports whether there is any model or effort to choose.
func (p *agentModelPicker) offered() bool { return len(p.cfg.Models) > 0 || len(p.cfg.Efforts) > 0 }

// rows are the dialog's rows for the model list and the effort slider.
func (p *agentModelPicker) rows() []fyne.CanvasObject {
	var rows []fyne.CanvasObject
	if p.model != nil {
		rows = append(rows, container.NewBorder(nil, nil, widget.NewLabel("Model  (M)"), nil, p.model))
	}
	if p.effort != nil {
		rows = append(rows, container.NewBorder(nil, nil, p.effortLbl, nil, p.effort))
	}
	return rows
}

// hint lists the picker's keys for the dialog's hint.
func (p *agentModelPicker) hint() string {
	h := ""
	if p.model != nil {
		h += " · M / Shift+M model"
	}
	if p.effort != nil {
		h += " · ←/→ effort"
	}
	return h
}

// choice is the chosen model and effort, empty for the defaults.
func (p *agentModelPicker) choice() AgentChoice {
	var ch AgentChoice
	if p.m < len(p.cfg.Models) {
		ch.Model = p.cfg.Models[p.m].ID
	}
	if p.e < len(p.cfg.Efforts) {
		ch.Effort = p.cfg.Efforts[p.e]
	}
	return ch.normalized()
}

// stepModel picks the next (by > 0) or previous model, wrapping around,
// reporting whether there is a list to pick from.
func (p *agentModelPicker) stepModel(by int) bool {
	if p.model == nil {
		return false
	}
	n := len(p.cfg.Models)
	p.model.SetSelectedIndex(((p.m+by)%n + n) % n)
	return true
}

// stepEffort moves the effort slider up (by > 0) or down a level,
// reporting whether there is a slider.
func (p *agentModelPicker) stepEffort(by int) bool {
	if p.effort == nil {
		return false
	}
	p.effort.SetValue(float64(min(max(p.e+by, 0), len(p.cfg.Efforts)-1)))
	return true
}
