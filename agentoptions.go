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
}

// agentPrompt is task with the chosen extra instructions after it: the
// subagents first, then the review before the commit so that its fixes
// are committed too.
func agentPrompt(task string, o agentExtras) string {
	task = strings.TrimSpace(task)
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
// instructions to give the agent: S ticks "use subagents", B ticks
// "review for bugs and security after the changes", C ticks "commit the changes when done" (also
// clickable), Enter or Start runs start with the task's prompt, and Escape
// or Cancel starts nothing. The choices are remembered in the settings for
// next time.
func (u *ui) agentOptions(c *Component, task string, start func(prompt string)) {
	s := &u.board.Settings
	subagents := widget.NewCheck("Use subagents to do the work  (S)", nil)
	review := widget.NewCheck("Bug and security review after the changes  (B)", nil)
	commit := widget.NewCheck("Commit the changes when the work is done  (C)", nil)
	subagents.Checked, review.Checked, commit.Checked = s.AgentSubagents, s.AgentReview, s.AgentCommit
	// A clicked check takes focus, which would swallow the hotkeys and
	// Enter; give the keys back to the dialog.
	unfocus := func(bool) { u.win.Canvas().Unfocus() }
	subagents.OnChanged, review.OnChanged, commit.OnChanged = unfocus, unfocus, unfocus

	preview := widget.NewLabel(oneLine(task))
	preview.Wrapping = fyne.TextWrapWord
	preview.Importance = widget.LowImportance
	hint := widget.NewLabel("S / B / C toggle · Enter start · Esc cancel")
	hint.Importance = widget.LowImportance
	content := container.NewVBox(preview, widget.NewSeparator(), subagents, review, commit, hint)

	d := dialog.NewCustomWithoutButtons("Start "+agentName(u.board)+" – "+componentTitle(c), content, u.win)
	started := false
	run := func() {
		if started {
			return
		}
		started = true
		o := agentExtras{subagents: subagents.Checked, review: review.Checked, commit: commit.Checked}
		if s.AgentSubagents != o.subagents || s.AgentReview != o.review || s.AgentCommit != o.commit {
			s.AgentSubagents, s.AgentReview, s.AgentCommit = o.subagents, o.review, o.commit
			u.save()
		}
		d.Hide()
		start(agentPrompt(task, o))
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
		default:
			return false
		}
		return true
	}, func(k *fyne.KeyEvent) bool {
		if k.Name == fyne.KeyReturn || k.Name == fyne.KeyEnter {
			run()
			return true
		}
		return false
	})
}
