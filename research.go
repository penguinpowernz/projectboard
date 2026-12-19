package main

import (
	"image/color"
	"strings"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// researchShortcut (Ctrl+R) opens the research task picker for the
// component in hand. It is a canvas shortcut only: a focused terminal takes
// Ctrl+R itself (the shell's history search), as does a focused entry.
var researchShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierShortcutDefault}

// researchKey handles Ctrl+R: it opens the research task picker for the
// component whose actions grid is open, whose terminal or component page
// is shown, or that is selected on the graph. With none of those it says
// so in a toast.
func (u *ui) researchKey() {
	c, ok := u.researchTarget()
	if !ok {
		return // some other dialog is open: leave it be
	}
	if c == nil {
		u.toast.show("Select a component to see its research tasks")
		return
	}
	u.researchTaskPicker(c)
}

// researchTarget finds the component Ctrl+R is for (nil if none). ok is
// false while a dialog other than a component's actions grid is open; a
// component's grid is closed, as pressing one of its actions would.
func (u *ui) researchTarget() (c *Component, ok bool) {
	if top := modals.top(); top != nil {
		id, isComp := strings.CutPrefix(top.ctxKey, "c:")
		if !isComp {
			return nil, false
		}
		modals.closeTop()
		return u.componentByID(id), true
	}
	switch {
	case u.sow != nil:
		return u.componentByID(u.sow.compID), true
	case u.cpage.compID != "":
		return u.componentByID(u.cpage.compID), true
	case u.info.visible():
		return u.componentByID(u.info.compID), true
	case u.docs.visible():
		return u.componentByID(u.docs.compID), true
	case u.view == viewGraph && u.graph.sel != nil && u.graph.sel.comp != nil:
		return u.componentByID(u.graph.sel.comp.ID), true
	}
	return nil, true
}

// researchTaskPicker fuzzy-selects one of c's research tasks (kept by the
// context drawer); Enter asks how the results should be kept
// (researchDialog) and then starts the agent on it, as agentTaskPicker
// does for agent tasks.
func (u *ui) researchTaskPicker(c *Component) {
	var tasks []*ContextItem
	if ctx := u.board.ContextFor("c:" + c.ID); ctx != nil {
		tasks = openFirst(ctx.Research)
	}
	items := make([]switcherItem, len(tasks))
	for i, t := range tasks {
		line := oneLine(t.Text)
		label := line
		if t.Done {
			label = "✓ " + line
		}
		items[i] = switcherItem{label: label, match: line, color: color.Transparent}
	}
	u.showSwitcher(switcher{
		title:       "Research – " + componentTitle(c),
		placeholder: "type to filter research tasks…",
		empty:       "No research tasks for this component yet. Add some in the context drawer (X). Esc to close.",
		hint:        "↑/↓ to select · Enter to choose how to keep the results · Esc to close",
		items:       items,
		choose: func(i int) {
			if u.componentByID(c.ID) != c {
				return // removed meanwhile
			}
			u.researchDialog(c, tasks[i])
		},
	})
}

// researchOutputs are the ways a research task's results can be kept.
type researchOutputs struct {
	markdown bool // a markdown document
	slides   bool // a dark mode PDF slideshow
}

// researchPrompt is what the agent is told for a research task: the
// required sentences, then some context: the component (and its project,
// if project isn't "") and its folder, which the agent works in. With
// neither output the results sentence is left out. It gives "" for a
// blank task.
func researchPrompt(c *Component, project, task string, out researchOutputs) string {
	task = strings.TrimSpace(task)
	if task == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("Do a research task. ")
	b.WriteString(task)
	if r, _ := utf8.DecodeLastRuneInString(task); !strings.ContainsRune(".!?…", r) {
		b.WriteString(".")
	}
	switch {
	case out.markdown && out.slides:
		b.WriteString(" Provide the results in a markdown file and in a dark mode PDF slideshow.")
	case out.markdown:
		b.WriteString(" Provide the results in a markdown file.")
	case out.slides:
		b.WriteString(" Provide the results in a dark mode PDF slideshow.")
	}
	if c != nil {
		b.WriteString("\n\nContext: this task comes from the project board entry for the component ")
		b.WriteString("“" + oneLine(componentTitle(c)) + "”")
		if project = oneLine(project); project != "" {
			b.WriteString(" in the project “" + project + "”")
		}
		b.WriteString(", whose folder (")
		b.WriteString(c.Path)
		b.WriteString(") is your working directory")
		if out.markdown || out.slides {
			b.WriteString("; save the result files there")
		}
		b.WriteString(".")
	}
	return b.String()
}

// researchDialog asks how a research task's results should be kept, a
// markdown document and/or a dark mode PDF slideshow (both ticked at
// first), then starts the agent on the task in a new terminal tab (or an
// OS terminal, as for agent tasks). Enter runs it, Escape cancels; Run is
// disabled while neither box is ticked.
func (u *ui) researchDialog(c *Component, it *ContextItem) {
	task := it.Text
	out := researchOutputs{markdown: true, slides: true}
	var (
		d    *dialog.CustomDialog
		run  *kbButton
		done bool
	)
	start := func() {
		if done || (!out.markdown && !out.slides) {
			return
		}
		done = true
		d.Hide()
		if u.componentByID(c.ID) != c {
			return // removed meanwhile
		}
		project := ""
		if p := u.board.Project(c.ProjectID); p != nil {
			project = p.Name
		}
		var ch AgentChoice // the task's last model and effort, if any
		if it.Agent != nil {
			ch = *it.Agent
		}
		u.startAgentTitled(c, "research", researchPrompt(c, project, task, out), it.ID, ch)
	}
	update := func() {
		if out.markdown || out.slides {
			run.Enable()
		} else {
			run.Disable()
		}
	}
	md := newKbCheck("Markdown document", out.markdown, func(on bool) { out.markdown = on; update() }, start)
	pdf := newKbCheck("Dark mode PDF slideshow", out.slides, func(on bool) { out.slides = on; update() }, start)

	text := widget.NewLabel(oneLine(task))
	text.Wrapping = fyne.TextWrapWord
	where := "a new terminal tab"
	if u.board.Settings.AgentInOSTerminal {
		where = "an OS terminal"
	}
	hint := widget.NewLabel("Save the results as… · Enter runs " + agentName(u.board) + " in " + where + " · Esc cancels")
	hint.Importance = widget.LowImportance
	hint.Wrapping = fyne.TextWrapWord
	content := container.NewVBox(text, widget.NewSeparator(), md, pdf, hint)

	d = dialog.NewCustomWithoutButtons("Research – "+componentTitle(c), content, u.win)
	cancel := newIconButton("Cancel", theme.CancelIcon(), func() { d.Hide() })
	run = newIconButton("Run", theme.MediaPlayIcon(), start)
	run.Importance = widget.HighImportance
	d.SetButtons([]fyne.CanvasObject{cancel, run})
	d.Resize(u.bigDialogSize(fyne.NewSize(520, 0)))
	modals.showWithKeys(d, nil, func(k *fyne.KeyEvent) bool {
		if k.Name == fyne.KeyReturn || k.Name == fyne.KeyEnter {
			start()
			return true
		}
		return false
	})
	// Run holds the keyboard, so Enter runs and Escape cancels even if a
	// page behind the dialog would otherwise keep it.
	u.win.Canvas().Focus(run)
}

// kbCheck is a widget.Check on which Enter calls onEnter (e.g. confirms
// the dialog it is in) and Escape closes the topmost dialog. A check takes
// focus when clicked, so without this those keys would stop working.
type kbCheck struct {
	widget.Check
	onEnter func()
}

func newKbCheck(label string, checked bool, changed func(bool), onEnter func()) *kbCheck {
	c := &kbCheck{onEnter: onEnter}
	c.Text, c.Checked, c.OnChanged = label, checked, changed
	c.ExtendBaseWidget(c)
	return c
}

func (c *kbCheck) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyReturn, fyne.KeyEnter:
		if c.onEnter != nil {
			c.onEnter()
		}
	case fyne.KeyEscape:
		modals.closeTop()
	default:
		c.Check.TypedKey(k)
	}
}
