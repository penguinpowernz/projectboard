package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// daemonsModule is the Daemons section of a component (componentModule):
// pick one of the component's binaries, give it arguments, and it is added
// to the list and started as a child of the app (daemons.go). Each daemon
// in the list shows its state, listening ports, memory and CPU use, with
// play, stop, log and remove buttons. Both instances (drawer and page)
// show the one shared manager, which tells them of every change.
type daemonsModule struct {
	u         *ui
	comp      *Component
	onChanged func()
	lastTitle string

	obj  *fyne.Container
	list *fyne.Container
	rows map[string]*daemonRow
	ids  string // the spec IDs the list was built for, joined

	binSel    *escSelect
	binByRel  map[string]string // shown relative path → absolute
	binDir    string
	binLoaded time.Time
	binGen    int
	args      *escEntry
	addBtn    *kbButton
}

// daemonBinsReloadEvery is how stale the binary picker may get before a
// redraw lists the folder again.
const daemonBinsReloadEvery = 30 * time.Second

// daemonRow is one daemon in the list; its parts are updated in place as
// stats arrive, so the buttons aren't rebuilt under the pointer.
type daemonRow struct {
	obj   fyne.CanvasObject
	chips *fyne.Container
	note  *widget.Label
	play  *kbButton
	stop  *kbButton
}

func newDaemonsModule(u *ui) componentModule {
	m := &daemonsModule{u: u, rows: map[string]*daemonRow{}}
	m.binSel = newEscSelect(nil)
	m.binSel.PlaceHolder = "Binary…"
	m.args = newEscEntry()
	m.args.SetPlaceHolder("arguments, e.g. --listen :8080")
	m.args.OnSubmitted = func(string) { m.add() }
	m.addBtn = newIconButton("Start", theme.MediaPlayIcon(), m.add)
	m.addBtn.Importance = widget.HighImportance
	hint := widget.NewLabel("Runs unprivileged — ports below 1024 won't bind.")
	hint.Importance = widget.LowImportance
	hint.Wrapping = fyne.TextWrapWord
	m.list = container.NewVBox()
	addRow := container.NewBorder(nil, nil, nil, m.addBtn, m.args)
	m.obj = container.NewVBox(m.binSel, addRow, hint, widget.NewSeparator(), m.list)
	daemons.subscribe(m.update)
	return m
}

func (m *daemonsModule) ID() string                { return "daemons" }
func (m *daemonsModule) Object() fyne.CanvasObject { return m.obj }
func (m *daemonsModule) SetOnChanged(f func())     { m.onChanged = f }

func (m *daemonsModule) Title() string {
	if n := daemons.running(m.specs()); n > 0 {
		return fmt.Sprintf("Daemons · %d running", n)
	}
	return "Daemons"
}

func (m *daemonsModule) Load(c *Component, force bool) {
	m.comp = c
	dir := expandPath(c.Path)
	if force || dir != m.binDir || time.Since(m.binLoaded) > daemonBinsReloadEvery {
		m.loadBinaries(dir)
	}
	m.update()
}

// key is the shown component's context key.
func (m *daemonsModule) key() string { return "c:" + m.comp.ID }

func (m *daemonsModule) dir() string { return expandPath(m.comp.Path) }

// specs are the shown component's daemons.
func (m *daemonsModule) specs() []*DaemonSpec {
	if m.comp == nil {
		return nil
	}
	if ctx := m.u.board.ContextFor(m.key()); ctx != nil {
		return ctx.Daemons
	}
	return nil
}

// loadBinaries lists dir's binaries off the UI thread into the picker.
func (m *daemonsModule) loadBinaries(dir string) {
	if dir != m.binDir {
		m.binSel.ClearSelected()
		m.binSel.SetOptions(nil)
		m.binByRel = nil
	}
	m.binDir, m.binLoaded = dir, time.Now()
	m.binGen++
	gen := m.binGen
	m.binSel.PlaceHolder = "Looking for binaries…"
	m.binSel.Refresh()
	go func() {
		bins, err := findBinaries(dir)
		fyne.Do(func() {
			if gen != m.binGen {
				return
			}
			byRel := map[string]string{}
			var opts []string
			for _, b := range bins {
				rel, rerr := filepath.Rel(dir, b)
				if rerr != nil || strings.HasPrefix(rel, "..") {
					continue
				}
				byRel[rel] = b
				opts = append(opts, rel)
			}
			m.binByRel = byRel
			switch {
			case err != nil:
				m.binSel.PlaceHolder = "Couldn't list binaries: " + err.Error()
			case len(opts) == 0:
				m.binSel.PlaceHolder = "No binaries in this folder (build one first)"
			default:
				m.binSel.PlaceHolder = "Binary…"
			}
			sel := m.binSel.Selected
			m.binSel.SetOptions(opts)
			if _, ok := byRel[sel]; ok {
				m.binSel.SetSelected(sel)
			} else if len(opts) == 1 {
				m.binSel.SetSelected(opts[0])
			} else {
				m.binSel.ClearSelected()
			}
			m.binSel.Refresh()
		})
	}()
}

// add sets up the picked binary with the typed arguments and starts it.
func (m *daemonsModule) add() {
	if m.comp == nil {
		return
	}
	bin := m.binByRel[m.binSel.Selected]
	if bin == "" {
		showErr(fmt.Errorf("pick a binary to run"), m.u.win)
		return
	}
	args, err := splitArgs(m.args.Text)
	if err != nil {
		showErr(fmt.Errorf("arguments: %w", err), m.u.win)
		return
	}
	dir := m.dir()
	if _, err := validateDaemonBinary(dir, bin); err != nil {
		showErr(err, m.u.win)
		return
	}
	spec := &DaemonSpec{ID: newID(), Binary: bin, Args: args}
	ctx := m.u.board.EnsureContext(m.key())
	ctx.Daemons = append(ctx.Daemons, spec)
	m.u.save()
	m.args.SetText("")
	if err := daemons.start(m.comp.ID, dir, spec); err != nil {
		showErr(fmt.Errorf("starting %s: %w", filepath.Base(bin), err), m.u.win)
	}
	daemons.notify() // the other instance shows the new spec too
}

// play starts a set-up daemon again.
func (m *daemonsModule) play(spec *DaemonSpec) {
	if m.comp == nil {
		return
	}
	if err := daemons.start(m.comp.ID, m.dir(), spec); err != nil {
		showErr(fmt.Errorf("starting %s: %w", filepath.Base(spec.Binary), err), m.u.win)
	}
}

// remove stops a daemon and takes it off the component.
func (m *daemonsModule) remove(spec *DaemonSpec) {
	if m.comp == nil {
		return
	}
	key := m.key()
	do := func() {
		daemons.forget(spec.ID)
		ctx := m.u.board.ContextFor(key)
		if ctx == nil {
			return
		}
		for i, s := range ctx.Daemons {
			if s.ID == spec.ID {
				ctx.Daemons = append(ctx.Daemons[:i], ctx.Daemons[i+1:]...)
				break
			}
		}
		m.u.board.PruneContexts()
		m.u.save()
		daemons.notify()
	}
	if st, _ := daemons.status(spec.ID); st.Running {
		showConfirm("Remove daemon", "Stop "+filepath.Base(spec.Binary)+" and remove it from the list?", func(ok bool) {
			if ok {
				do()
			}
		}, m.u.win)
		return
	}
	do()
}

// showLog shows the last lines the daemon wrote.
func (m *daemonsModule) showLog(spec *DaemonSpec) {
	text := daemons.logText(spec.ID)
	if text == "" {
		text = "(no output yet)"
	}
	l := widget.NewLabel(text)
	l.TextStyle = fyne.TextStyle{Monospace: true}
	l.Wrapping = fyne.TextWrapBreak
	scroll := container.NewVScroll(l)
	scroll.SetMinSize(fyne.NewSize(720, 420))
	d := newCustomDialog(filepath.Base(spec.Binary)+" · output", "Close", scroll, m.u.win)
	modals.show(d)
	scroll.ScrollToBottom()
}

// update brings the list and title up to date (UI thread).
func (m *daemonsModule) update() {
	specs := m.specs()
	ids := make([]string, len(specs))
	for i, s := range specs {
		ids[i] = s.ID
	}
	if joined := strings.Join(ids, ","); joined != m.ids || len(m.list.Objects) == 0 {
		m.ids = joined
		m.rows = map[string]*daemonRow{}
		var objs []fyne.CanvasObject
		if len(specs) == 0 {
			objs = append(objs, gitMeta("No daemons yet"))
		}
		for _, s := range specs {
			r := m.newRow(s)
			m.rows[s.ID] = r
			objs = append(objs, r.obj)
		}
		m.list.Objects = objs
		m.list.Refresh()
	}
	for _, s := range specs {
		m.rows[s.ID].set(s)
	}
	if t := m.Title(); t != m.lastTitle {
		m.lastTitle = t
		if m.onChanged != nil {
			m.onChanged()
		}
	}
}

func (m *daemonsModule) newRow(spec *DaemonSpec) *daemonRow {
	r := &daemonRow{chips: container.NewHBox(), note: widget.NewLabel("")}
	r.note.Importance = widget.LowImportance
	r.note.Truncation = fyne.TextTruncateEllipsis
	r.play = newIconButton("", theme.MediaPlayIcon(), func() { m.play(spec) })
	r.stop = newIconButton("", theme.MediaStopIcon(), func() { daemons.stop(spec.ID) })
	logBtn := newIconButton("", theme.DocumentIcon(), func() { m.showLog(spec) })
	rm := newIconButton("", theme.DeleteIcon(), func() { m.remove(spec) })
	for _, b := range []*kbButton{r.play, r.stop, logBtn, rm} {
		b.Importance = widget.LowImportance
	}

	rel := spec.Binary
	if m.comp != nil {
		if x, err := filepath.Rel(m.dir(), spec.Binary); err == nil && !strings.HasPrefix(x, "..") {
			rel = x
		}
	}
	name := widget.NewLabel(rel)
	name.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
	name.Truncation = fyne.TextTruncateEllipsis
	head := container.NewBorder(nil, nil, nil, container.NewHBox(r.play, r.stop, logBtn, rm), name)
	parts := []fyne.CanvasObject{head}
	if len(spec.Args) > 0 {
		parts = append(parts, gitMono(joinArgs(spec.Args), theme.ColorNamePlaceHolder))
	}
	parts = append(parts, r.chips, r.note, widget.NewSeparator())
	r.obj = container.NewVBox(parts...)
	return r
}

// set shows the daemon's current state.
func (r *daemonRow) set(spec *DaemonSpec) {
	st, ok := daemons.status(spec.ID)
	var chips []fyne.CanvasObject
	note := ""
	switch {
	case st.Running:
		chips = append(chips, gitChip("● running", theme.ColorNameSuccess))
		for _, p := range st.Ports {
			chips = append(chips, gitChip(p, theme.ColorNamePrimary))
		}
		note = fmt.Sprintf("pid %d · %s · %.1f%% CPU", st.PID, humanBytes(st.RSS), st.CPU)
		if len(st.Ports) == 0 {
			note += " · no listening ports"
		}
	case !ok:
		chips = append(chips, gitChip("stopped", theme.ColorNamePlaceHolder))
	case st.Err != "":
		chips = append(chips, gitChip("failed", theme.ColorNameError))
		note = st.Err
	case st.Stopped:
		chips = append(chips, gitChip("stopped", theme.ColorNamePlaceHolder))
		note = st.Exit
	case st.Exit == "exit 0":
		chips = append(chips, gitChip("exited", theme.ColorNamePlaceHolder))
	default:
		chips = append(chips, gitChip("exited · "+st.Exit, theme.ColorNameError))
	}
	r.chips.Objects = chips
	r.chips.Refresh()
	r.note.SetText(note)
	if note == "" {
		r.note.Hide()
	} else {
		r.note.Show()
	}
	if st.Running {
		r.play.Disable()
		r.stop.Enable()
	} else {
		r.play.Enable()
		r.stop.Disable()
	}
}
