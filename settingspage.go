package main

import (
	"math"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// settingsPage is the Settings view: the board-wide defaults, text size and
// colour theme as a page of its own. Theme and text size are previewed live
// while editing, saved on Save, and undone on Cancel or on leaving the page.
type settingsPage struct {
	u      *ui
	pane   *fyne.Container
	body   *fyne.Container // the form, rebuilt each time the page opens
	prev   string          // the view to go back to
	revert func()          // undoes the live previews; nil when there are none
	save   func()
	loaded bool
}

func (u *ui) buildSettingsPage() *settingsPage {
	p := &settingsPage{u: u}
	title := widget.NewLabelWithStyle("Settings", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	title.SizeName = theme.SizeNameSubHeadingText
	cancel := newIconButton("Cancel", theme.CancelIcon(), p.cancel)
	saveBtn := newIconButton("Save", theme.ConfirmIcon(), func() {
		if p.save != nil {
			p.save()
		}
	})
	saveBtn.Importance = widget.HighImportance
	p.body = container.NewVBox()
	bar := container.NewBorder(nil, nil, nil, container.NewHBox(cancel, saveBtn), title)
	p.pane = container.NewBorder(container.NewVBox(container.NewPadded(bar), widget.NewSeparator()), nil, nil, nil,
		container.NewVScroll(container.NewPadded(p.body)))
	p.pane.Hide()
	return p
}

// discard undoes the page's unsaved live previews.
func (p *settingsPage) discard() {
	if p.revert != nil {
		r := p.revert
		p.revert = nil
		r()
	}
}

// leave goes back to the view the page was opened from.
func (p *settingsPage) leave() {
	v := p.prev
	if v == "" || v == viewSettings {
		v = viewCards
	}
	p.u.setView(v)
}

func (p *settingsPage) cancel() {
	p.discard()
	p.leave()
}

// load builds the form afresh from the current settings.
func (p *settingsPage) load() {
	u := p.u
	s := &u.board.Settings
	filesE := newEscEntry()
	filesE.SetText(s.FilesCmd)
	termE := newEscEntry()
	termE.SetText(s.TerminalCmd)
	labelE := newEscEntry()
	labelE.SetText(s.CustomLabel)
	customE := newEscEntry()
	customE.SetText(s.CustomCmd)
	agentE := newEscEntry()
	agentE.SetText(s.AgentCmd)
	agentE.SetPlaceHolder(defaultAgentCmd)
	extraE := widget.NewMultiLineEntry()
	extraE.SetText(s.ExtraContext)
	extraE.SetPlaceHolder("e.g. never install an npm package")
	extraE.SetMinRowsVisible(4)
	extraE.Wrapping = fyne.TextWrapWord
	agentTermE := newEscEntry()
	agentTermE.SetText(s.AgentTerminalCmd)
	agentTermE.SetPlaceHolder(defaultAgentTerminalCmd)
	agentWhere := newEscSelect(agentWhereOptions)
	agentWhere.SetSelectedIndex(0)
	if s.AgentInOSTerminal {
		agentWhere.SetSelectedIndex(1)
	}
	guardC := widget.NewCheck("Ask before every prompt is sent to an agent", nil)
	guardC.SetChecked(s.PromptGuard)
	agentModels := u.agentModelSettings()

	origZoom := textZoom(u.app)
	zoom := origZoom
	origTheme := themeName(u.app)
	themeSel := newEscSelect(themeLabels)
	themeSel.SetSelectedIndex(themeIndex(origTheme))
	chosenTheme := func() string { return themeNames[max(0, themeSel.SelectedIndex())] }
	zoomLbl := widget.NewLabel(zoomText(zoom))
	setZoom := func(z float64) {
		z = clampZoom(z)
		if math.Abs(z-zoom) < 1e-9 {
			return
		}
		zoom = z
		zoomLbl.SetText(zoomText(z))
		applyTheme(u.app, z, chosenTheme())
		u.refreshGrid()
	}
	slider := newEscSlider(textZoomMin, textZoomMax)
	slider.Step = textZoomStep
	slider.SetValue(zoom)
	slider.OnChanged = setZoom
	reset := newButton("Reset", func() { slider.SetValue(textZoomDefault) })
	reset.Importance = widget.LowImportance
	zoomRow := container.NewBorder(nil, nil, nil, container.NewHBox(zoomLbl, reset), slider)
	themeSel.OnChanged = func(string) {
		applyTheme(u.app, zoom, chosenTheme())
		u.refresh()
	}

	graphSel := newEscSelect(graphLayoutOptions)
	graphSel.SetSelectedIndex(0)
	if s.GraphAbsolute {
		graphSel.SetSelectedIndex(1)
	}
	colourSel := newEscSelect(projectColourOptions)
	colourSel.SetSelectedIndex(0)
	if projectColourMode(u.app) == projectColourPage {
		colourSel.SetSelectedIndex(1)
	}

	remoteItems, remoteSave := u.remoteSettingsItems()

	help := widget.NewLabel("Defaults used by every component that doesn't override them.\nRun with sh -c in the component directory; $COMP_PATH and $PWD are set to its path.\nAgents (A in a component's actions) run the agent command with the agent task's text as its last argument; the agent terminal command gets that command line as \"$@\" (and the text as $AGENT_TASK).\nAgent models are offered when an agent starts, one per line as \"Label = id\"; efforts are lowest first, comma separated; \"default\" passes no flag, and blank means the built-in lists.\nThe Remote API serves the phone app; it is off by default, and anyone who can reach its address and has a paired device token can manage your tasks and run agents, so only expose it on a network you trust. Agents the phone starts always run in a detached tmux session (a tab on the component's terminal page), even if agents otherwise start in an OS terminal, and never switch this window.\nFile: " + u.board.path)
	help.Importance = widget.LowImportance
	help.Wrapping = fyne.TextWrapWord

	form := widget.NewForm(append(append([]*widget.FormItem{
		widget.NewFormItem("Theme", themeSel),
		widget.NewFormItem("Text size", zoomRow),
		widget.NewFormItem("Project colour on", colourSel),
		widget.NewFormItem("Graph layout", graphSel),
		widget.NewFormItem("Files command", filesE),
		widget.NewFormItem("Terminal command", termE),
		widget.NewFormItem("Custom label", labelE),
		widget.NewFormItem("Custom command", customE),
		widget.NewFormItem("Agent command", agentE),
		widget.NewFormItem("Start agents in", agentWhere),
		widget.NewFormItem("Agent terminal command", agentTermE),
		widget.NewFormItem("Extra context", extraE),
		widget.NewFormItem("Prompt guard", guardC),
	}, agentModels.items...), append(remoteItems, widget.NewFormItem("", help))...)...)
	verL := widget.NewLabel("projectboard " + buildCommit)
	verL.Importance = widget.LowImportance
	p.body.Objects = []fyne.CanvasObject{form, widget.NewSeparator(), verL}
	p.body.Refresh()

	p.revert = func() {
		if zoom != origZoom || chosenTheme() != origTheme {
			applyTheme(u.app, origZoom, origTheme)
			u.refresh()
		}
	}
	p.save = func() {
		p.revert = nil // the previews are now the saved values
		u.app.Preferences().SetFloat(textZoomPref, zoom)
		u.app.Preferences().SetString(themePref, chosenTheme())
		mode := projectColourHeader
		if colourSel.SelectedIndex() == 1 {
			mode = projectColourPage
		}
		u.app.Preferences().SetString(projectColourPref, mode)
		s.FilesCmd = strings.TrimSpace(filesE.Text)
		s.TerminalCmd = strings.TrimSpace(termE.Text)
		s.CustomLabel = strings.TrimSpace(labelE.Text)
		s.CustomCmd = strings.TrimSpace(customE.Text)
		s.AgentCmd = strings.TrimSpace(agentE.Text)
		s.AgentTerminalCmd = strings.TrimSpace(agentTermE.Text)
		s.ExtraContext = strings.TrimSpace(extraE.Text)
		s.PromptGuard = guardC.Checked
		s.AgentInOSTerminal = agentWhere.SelectedIndex() == 1
		agentModels.save()
		remoteSave()
		if abs := graphSel.SelectedIndex() == 1; abs != s.GraphAbsolute {
			s.GraphAbsolute = abs
			u.graph.SetAbsolute(abs)
		}
		u.save()
		u.remote.apply(s.RemoteAPI) // live: no restart needed
		p.leave()
		u.refresh()
	}
	p.loaded = true
}
