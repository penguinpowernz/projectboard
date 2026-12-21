package main

import (
	"context"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// preflightScreen is the phone's copy of the desktop agent start dialog.
type preflightScreen struct {
	u       *App
	c       remoteapi.Component
	taskIDs []string
	opts    remoteapi.Options

	preview *widget.Label
	payload *widget.Label
	ctx     *widget.Entry

	subagents, review, commit *widget.Check

	models    []remoteapi.Model
	model     *widget.Select
	efforts   []string
	effort    *widget.Slider
	effortLbl *widget.Label

	cancel, start *widget.Button
	body          *fyne.Container
	running       bool
}

// lastPreflight is the screen showPreflight built last, for tests.
var lastPreflight *preflightScreen

// showPreflight pushes the start screen for taskIDs of c. The options (task
// text, remembered choices, models) come from the board.
func (u *App) showPreflight(c remoteapi.Component, taskIDs []string) {
	s := &preflightScreen{u: u, c: c, taskIDs: taskIDs}
	lastPreflight = s

	s.preview = widget.NewLabel("")
	s.preview.Wrapping = fyne.TextWrapWord
	s.preview.Importance = widget.LowImportance
	s.payload = widget.NewLabel("")
	s.payload.Wrapping = fyne.TextWrapWord

	// Extra context is typed fresh each time; it is never remembered.
	s.ctx = widget.NewMultiLineEntry()
	s.ctx.Wrapping = fyne.TextWrapWord
	s.ctx.SetPlaceHolder("Anything else the agent should know (optional)")
	s.ctx.SetMinRowsVisible(4)
	s.ctx.OnChanged = func(string) { s.refreshPayload() }

	s.subagents = widget.NewCheck("Use subagents to do the work", func(bool) { s.refreshPayload() })
	s.review = widget.NewCheck("Bug and security review after the changes", func(bool) { s.refreshPayload() })
	s.commit = widget.NewCheck("Commit the changes when the work is done", func(bool) { s.refreshPayload() })

	s.cancel = widget.NewButton("Cancel", u.pop)
	s.start = widget.NewButton("Start", s.doStart)
	s.start.Importance = widget.HighImportance
	s.start.Disable() // until the options arrive

	s.body = container.NewVBox(
		s.preview,
		widget.NewAccordion(widget.NewAccordionItem("Payload", s.payload)),
		widget.NewAccordion(widget.NewAccordionItem("Additional context", s.ctx)),
		widget.NewSeparator(),
		s.subagents, s.review, s.commit,
	)
	body := container.NewBorder(nil,
		container.NewGridWithColumns(2, s.cancel, s.start), nil, nil,
		container.NewVScroll(s.body))
	u.push("Start claude – "+c.Name, body, &page{})
	s.load()
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func (s *preflightScreen) load() {
	u := s.u
	call(u, func(ctx context.Context) (remoteapi.Options, error) {
		return u.api.Options(ctx, s.c.ID, s.taskIDs)
	}, func(o remoteapi.Options, err error) {
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		s.apply(o)
	})
}

// apply fills the screen from the board's options.
func (s *preflightScreen) apply(o remoteapi.Options) {
	s.opts = o
	s.preview.SetText(oneLine(o.TaskText))
	s.subagents.SetChecked(o.Subagents)
	s.review.SetChecked(o.Review)
	s.commit.SetChecked(o.Commit)

	// A list with fewer than two entries shows nothing: as in the desktop
	// agentModelPicker, its only entry is simply used.
	s.models, s.efforts = o.Models, o.Efforts
	if len(o.Models) > 1 {
		labels := make([]string, len(o.Models))
		for i, m := range o.Models {
			labels[i] = m.Label
		}
		s.model = widget.NewSelect(labels, nil)
		s.model.SetSelectedIndex(modelIndex(o.Models, o.Choice.Model))
		s.body.Add(container.NewBorder(nil, nil, widget.NewLabel("Model"), nil, s.model))
	}
	if len(o.Efforts) > 1 {
		i := effortIndex(o.Efforts, o.Choice.Effort)
		s.effortLbl = widget.NewLabel(s.effortText(i))
		s.effort = widget.NewSlider(0, float64(len(o.Efforts)-1))
		s.effort.Step = 1
		s.effort.SetValue(float64(i))
		s.effort.OnChanged = func(float64) { s.effortLbl.SetText(s.effortText(s.effortIndex())) }
		s.body.Add(container.NewBorder(nil, nil, s.effortLbl, nil, s.effort))
	}
	s.body.Refresh()
	s.refreshPayload()
	s.setRunning(false)
}

func (s *preflightScreen) effortText(i int) string {
	return "Effort: " + effortName(s.efforts[i])
}

func effortName(e string) string {
	if e == "" || strings.EqualFold(e, "default") {
		return "default"
	}
	return e
}

func (s *preflightScreen) effortIndex() int {
	if s.effort == nil {
		return 0
	}
	return min(max(int(s.effort.Value+0.5), 0), len(s.efforts)-1)
}

func modelIndex(models []remoteapi.Model, id string) int {
	def := -1
	for i, m := range models {
		if m.ID == id {
			return i
		}
		if def < 0 && m.ID == "" {
			def = i
		}
	}
	return max(def, 0)
}

func effortIndex(efforts []string, level string) int {
	def := -1
	for i, e := range efforts {
		if strings.EqualFold(e, level) && level != "" {
			return i
		}
		if def < 0 && (e == "" || strings.EqualFold(e, "default")) {
			def = i
		}
	}
	return max(def, 0)
}

// choice is the chosen model and effort; empty for the defaults.
func (s *preflightScreen) choice() (model, effort string) {
	switch {
	case s.model != nil:
		if i := s.model.SelectedIndex(); i >= 0 {
			model = s.models[i].ID
		}
	case len(s.models) == 1:
		model = s.models[0].ID
	}
	switch {
	case s.effort != nil:
		effort = s.efforts[s.effortIndex()]
	case len(s.efforts) == 1:
		effort = s.efforts[0]
	}
	if strings.EqualFold(effort, "default") {
		effort = ""
	}
	return model, effort
}

func (s *preflightScreen) extras() remoteapi.Extras {
	return remoteapi.Extras{
		Subagents: s.subagents.Checked,
		Review:    s.review.Checked,
		Commit:    s.commit.Checked,
		Context:   s.ctx.Text,
	}
}

// Prompt is the full prompt that will be sent, as the board builds it.
func (s *preflightScreen) Prompt() string {
	return remoteapi.WithExtraContext(remoteapi.Prompt(s.opts.TaskText, s.extras()), s.opts.ExtraContext)
}

func (s *preflightScreen) refreshPayload() {
	if s.payload != nil {
		s.payload.SetText(s.Prompt())
	}
}

// setRunning enables or disables Start while a request is in flight.
func (s *preflightScreen) setRunning(r bool) {
	s.running = r
	if r {
		s.start.Disable()
	} else {
		s.start.Enable()
	}
}

func (s *preflightScreen) doStart() {
	if s.running {
		return
	}
	s.setRunning(true)
	u := s.u
	model, effort := s.choice()
	req := remoteapi.StartRequest{TaskIDs: s.taskIDs, Extras: s.extras(), Model: model, Effort: effort}
	call(u, func(ctx context.Context) (remoteapi.StartResult, error) {
		return u.api.Start(ctx, s.c.ID, req)
	}, func(r remoteapi.StartResult, err error) {
		s.setRunning(false)
		if err != nil {
			dialog.ShowError(err, u.win)
			return
		}
		u.pop()
		if t := u.tasksScr; t != nil {
			t.showBanner("Started in " + r.Session)
		}
	})
}
