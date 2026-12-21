package main

import (
	"fmt"
	"image/color"
	"os"
	"sort"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/fyne-io/terminal"
)

// The component terminal page takes over the whole window with embedded
// terminals running tmux in the component's folder, one per tab across the
// top. It is opened with t on a component's actions (graph bar, actions
// modal or component page). Each tab is its own tmux session (tmux.go), so
// it keeps running while you are back on the board and survives the board
// closing: opening the page with no tabs open reattaches every session the
// component has, or starts tab 1.
//
// + (or Ctrl+Shift+T) adds a tab, its x (or Ctrl+Shift+W) closes it, ending
// its tmux session, and Ctrl+Shift+Left/Right, Ctrl+Shift+PageUp/PageDown
// or Ctrl+PageUp/PageDown switch tabs. With the page itself holding the
// keyboard the plain keys work too (termtabkeys.go): PageUp/PageDown and
// Left/Right switch tabs, n adds one and x kills the shown one, once
// confirmed. When tmux exits in a tab (the session ends or is detached) the tab
// is dropped; when the last one goes the board (or the component page the
// terminal was opened from) is shown.
//
// Opening the page hands the shown terminal the keyboard. Inside a
// terminal every key is the program's, except the tab keys, Ctrl+Shift+L
// (running terminals), Ctrl+Shift+P (views) and Ctrl+Shift+B, which gives
// the keyboard to the page itself (task 54): there b goes back to where
// the page was opened from, a opens the agent tasks, and Tab (or a click
// on the terminal) gives the terminal the keyboard again.
type componentPage struct {
	pane   *fyne.Container
	title  *widget.Label
	path   *PathLabel
	hint   *widget.Label
	task   *kbButton       // goes to the shown tab's task, if it was started for one
	kill   *armButton      // kills the shown tab, once confirmed (x)
	focus  *termPageFocus  // holds the keyboard while no terminal has it
	body   *fyne.Container // holds the shown component's tabs
	compID string          // component shown, "" when the page is hidden
	back   string          // component whose info page to go back to, "" for the board

	sets map[string]*termSet // open tabs by component ID
}

// termSet is the tabs open on a component's terminal page.
type termSet struct {
	compID string
	tabs   *container.DocTabs
	list   []*termTab
}

// termTab is one tab of a component's terminal page: an embedded terminal
// attached to its own tmux session.
type termTab struct {
	CompID  string
	N       int    // tab number, from 1, part of the session name
	Session string // tmux session name (tmux.go)
	Title   string
	Task    string // ID of the agent or research task it was started for, "" if none
	Term    *terminal.Terminal

	item    *container.TabItem
	closing bool // closed from the board, so tmux exiting isn't an error
}

func (u *ui) buildComponentPage() *componentPage {
	cp := &componentPage{sets: map[string]*termSet{}}
	back := newIconButton("Board", theme.NavigateBackIcon(), u.hideComponentPage)
	back.Importance = widget.LowImportance
	cp.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	cp.title.Truncation = fyne.TextTruncateEllipsis
	cp.path = NewPathLabel("")
	cp.hint = widget.NewLabel(termPageHint)
	cp.hint.Importance = widget.LowImportance
	cp.hint.Wrapping = fyne.TextWrapWord
	cp.hint.Alignment = fyne.TextAlignTrailing
	// The help text sits at the bottom in a short scrollbox, in case it is
	// too long for the window.
	hintBox := container.NewVScroll(container.NewThemeOverride(cp.hint, &hintTheme{app: u.app}))
	hintBox.SetMinSize(fyne.NewSize(0, 48))
	cp.task = newIconButton("", theme.ListIcon(), u.goToShownTabTask)
	cp.task.Importance = widget.LowImportance
	cp.task.Hide()
	cp.kill = u.newTermKillButton()
	head := container.NewBorder(nil, nil, back, container.NewHBox(cp.task, cp.kill.b),
		container.NewGridWithColumns(2, cp.title, cp.path))
	cp.body = container.NewStack()
	cp.focus = newTermPageFocus(u)
	// The focus widget sits behind everything, as on the component page.
	cp.pane = container.NewStack(cp.focus, container.NewBorder(head, container.NewVBox(widget.NewSeparator(), hintBox), nil, nil, cp.body))
	cp.pane.Hide()
	return cp
}

// termPageHint is shown in a scrollbox at the bottom of the terminal page.
const termPageHint = "Ctrl+PgUp/PgDn: switch tab · Ctrl+Shift+B: leave terminal · then ←/→ PgUp/PgDn: switch · n: new · x: kill · a: agent tasks · b: back · Tab: terminal"

// terminalUnfocusShortcut (Ctrl+Shift+B), typed in a terminal, gives the
// keyboard back to the terminal page. Like the other Ctrl+Shift keys it
// isn't passed on to the program in the terminal.
var terminalUnfocusShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyB,
	Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift}

// viewSwitcherShortcut (Ctrl+Shift+P) opens the view switcher, from the
// board or from inside a terminal.
var viewSwitcherShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyP,
	Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift}

// terminalShortcuts are the terminal page's tab keys. They are added to
// every terminal, which takes all keys while it has focus, and to the
// canvas for when it doesn't (e.g. after clicking the tab bar).
func (u *ui) terminalShortcuts() []struct {
	s  *desktop.CustomShortcut
	fn func()
} {
	mod := fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift
	next := func() { u.switchTerminalTab(1) }
	prev := func() { u.switchTerminalTab(-1) }
	return []struct {
		s  *desktop.CustomShortcut
		fn func()
	}{
		{&desktop.CustomShortcut{KeyName: fyne.KeyT, Modifier: mod}, u.newTerminalTabHere},
		{&desktop.CustomShortcut{KeyName: fyne.KeyW, Modifier: mod}, u.closeSelectedTerminalTab},
		{&desktop.CustomShortcut{KeyName: fyne.KeyRight, Modifier: mod}, next},
		{&desktop.CustomShortcut{KeyName: fyne.KeyPageDown, Modifier: mod}, next},
		{&desktop.CustomShortcut{KeyName: fyne.KeyLeft, Modifier: mod}, prev},
		{&desktop.CustomShortcut{KeyName: fyne.KeyPageUp, Modifier: mod}, prev},
		{termNextTabShortcut, next},
		{termPrevTabShortcut, prev},
	}
}

// installTerminalShortcuts adds the tab keys to the window's canvas; they
// do nothing unless the terminal page is shown.
func (u *ui) installTerminalShortcuts() {
	for _, sc := range u.terminalShortcuts() {
		fn := sc.fn
		u.win.Canvas().AddShortcut(sc.s, func(fyne.Shortcut) {
			if u.cpage.compID != "" {
				fn()
			}
		})
	}
}

// showComponentPage shows c's terminal tabs full-window, reattaching its
// tmux sessions (or starting tab 1) if none are open.
func (u *ui) showComponentPage(c *Component) {
	set := u.termSet(c)
	if len(set.list) == 0 {
		u.addTerminalTab(c, set, 1, tabSpec{})
		set.tabs.SelectIndex(0)
	}
	u.showTermSet(c, set)
}

// showTermSet puts c's tabs on the page and the page on the window.
func (u *ui) showTermSet(c *Component, set *termSet) {
	cp := u.cpage
	u.setCurrentComp(c.ID)
	u.docs.leave()
	if cp.compID == "" {
		cp.back = ""
		if u.sow != nil {
			cp.back = u.sow.back // the way back from the terminals is the SoW page's
			u.leaveSoWPage()
		}
		if u.info.visible() {
			cp.back = u.info.compID
			u.info.leave()
		}
	}
	cp.compID = c.ID
	cp.title.SetText(c.Name)
	cp.path.SetPath(tildePath(c.Path))
	cp.body.Objects = []fyne.CanvasObject{set.tabs}
	cp.body.Refresh()
	u.updateTabTaskButton()
	u.root.Hide()
	cp.pane.Show()
	u.focusTerminalTab()
}

// hideComponentPage (b, or the Board button) goes back to the board, or
// to the component page it was opened from, leaving the terminals running.
func (u *ui) hideComponentPage() {
	back := u.cpage.back
	u.leaveComponentPage()
	if back != "" {
		if c := u.componentByID(back); c != nil {
			u.showInfoPage(c)
			return
		}
	}
	u.root.Show()
}

// leaveComponentPage takes the terminal page off the window (the caller
// shows what replaces it), leaving the terminals running.
func (u *ui) leaveComponentPage() {
	cp := u.cpage
	cp.compID, cp.back = "", ""
	cp.disarmTermKill()
	cp.body.Objects = nil
	cp.body.Refresh()
	cp.pane.Hide()
	u.win.Canvas().Unfocus()
}

func (u *ui) componentByID(id string) *Component {
	for _, c := range u.board.Components {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// termSet returns c's open tabs, making the set (with a tab for each of
// c's tmux sessions still running) if there isn't one.
func (u *ui) termSet(c *Component) *termSet {
	cp := u.cpage
	if set := cp.sets[c.ID]; set != nil {
		return set
	}
	id := c.ID
	set := &termSet{compID: id}
	set.tabs = container.NewDocTabs()
	set.tabs.CreateTab = func() *container.TabItem {
		if c := u.componentByID(id); c != nil {
			u.OpenTerminalTab(c, "")
		}
		return nil // OpenTerminalTab added and selected it
	}
	set.tabs.CloseIntercept = func(item *container.TabItem) {
		if t := set.tabFor(item); t != nil {
			u.closeTerminalTab(t)
		}
	}
	set.tabs.OnSelected = func(*container.TabItem) {
		if u.cpage.compID == id {
			u.updateTabTaskButton()
			u.refocusTerminalPage()
		}
	}
	cp.sets[id] = set
	panes := tmuxPanes()
	u.setTaskTerms(panes)
	meta := map[string]tmuxPane{}
	for _, p := range panes {
		meta[p.Session] = p
	}
	for _, n := range componentTabNumbers(id, tmuxSessions()) {
		p := meta[tabSession(id, n)]
		u.addTerminalTab(c, set, n, tabSpec{title: p.Title, task: p.Task})
	}
	if len(set.list) > 0 {
		set.tabs.SelectIndex(0)
	}
	return set
}

func (s *termSet) tabFor(item *container.TabItem) *termTab {
	for _, t := range s.list {
		if t.item == item {
			return t
		}
	}
	return nil
}

func (s *termSet) selected() *termTab { return s.tabFor(s.tabs.Selected()) }

// nextTabNumber picks a tab number that is neither open nor the name of a
// running tmux session (one detached from, or started by another board).
func (s *termSet) nextTabNumber(sessions []string) int {
	open := make([]int, len(s.list))
	for i, t := range s.list {
		open[i] = t.N
	}
	return nextTabNumber(s.compID, open, sessions)
}

// nextTabNumber picks a tab number for the component with ID compID that is
// neither among the open tabs' numbers nor the name of a session in
// sessions. It needs no termSet, as the component's page may never have
// been opened.
func nextTabNumber(compID string, open []int, sessions []string) int {
	n := 1
	for _, o := range open {
		n = max(n, o+1)
	}
	for _, m := range componentTabNumbers(compID, sessions) {
		n = max(n, m+1)
	}
	return n
}

// OpenTerminalTab opens a new tab on c's terminal page, in a new tmux
// session in c's folder, and shows the page on it. With no argv the tab
// runs the default shell; otherwise it runs argv (quoted, so no word of it
// is interpreted by a shell) and the tab closes when the program exits.
// The title, if given, labels the tab.
func (u *ui) OpenTerminalTab(c *Component, title string, argv ...string) *termTab {
	return u.openTab(c, tabSpec{title: title, argv: argv})
}

// openTerminalTabIn is OpenTerminalTab starting in dir rather than c's
// folder; an empty dir, or one that isn't a directory, means c's folder.
func (u *ui) openTerminalTabIn(c *Component, dir, title string, argv ...string) *termTab {
	return u.openTab(c, tabSpec{title: title, startDir: dir, argv: argv})
}

// openTab opens a new tab on c's terminal page as spec says and shows the
// page on it.
func (u *ui) openTab(c *Component, spec tabSpec) *termTab {
	set := u.termSet(c)
	t := u.addTerminalTab(c, set, set.nextTabNumber(tmuxSessions()), spec)
	set.tabs.Select(t.item)
	u.showTermSet(c, set)
	return t
}

// newTerminalTabHere (Ctrl+Shift+T) adds a shell tab to the shown page.
func (u *ui) newTerminalTabHere() {
	if c := u.componentByID(u.cpage.compID); c != nil {
		u.OpenTerminalTab(c, "")
	}
}

// tabSpec is how a terminal tab starts. Only title and task matter when
// it attaches to a running session.
type tabSpec struct {
	title    string   // labels the tab
	startDir string   // where the session starts, if a directory; else the component's folder
	argv     []string // what runs in it; the default shell if empty
	task     string   // ID of the agent or research task it runs, if any
}

// addTerminalTab makes tab n on c's page, a terminal that attaches to (or
// creates) the tab's tmux session in c's folder (or in spec.startDir, if
// that is a directory; it only applies when the session is created). A
// new session is tagged with the spec's title and task (tmuxTagArgs), and
// the task is linked to the tab (taskterm.go). The terminal has to be on
// the canvas before the pty opens; it waits for its first layout before
// starting tmux.
//
// The session lives in the tmux server, not in the board, so closing the
// board or detaching (prefix d) leaves it running and the next open picks up
// where it left off, until the machine reboots.
func (u *ui) addTerminalTab(c *Component, set *termSet, n int, spec tabSpec) *termTab {
	title, argv := spec.title, spec.argv
	t := &termTab{CompID: c.ID, N: n, Session: tabSession(c.ID, n), Title: title, Task: spec.task, Term: terminal.New()}
	label := strconv.Itoa(n)
	if title != "" {
		label += " " + title
	}
	t.item = container.NewTabItemWithIcon(label, theme.ComputerIcon(), t.Term)
	u.addTerminalShortcuts(t.Term)

	dir := ""
	for _, d := range []string{spec.startDir, c.Path} {
		if st, err := os.Stat(d); d != "" && err == nil && st.IsDir() {
			dir = d
			t.Term.SetStartDir(dir)
			break
		}
	}
	// Every value is its own argv entry (no shell between us and tmux).
	args := []string{"new-session", "-A", "-s", t.Session}
	if dir != "" {
		args = append(args, "-c", dir) // only applies when the session is created
	}
	args = append(args, tmuxEnvArgs(c.EnvPairs())...) // likewise
	if len(argv) > 0 {
		// tmux runs a lone shell-command with the default shell, so the
		// words are quoted to reach the program exactly as given.
		args = append(args, shellJoin(argv))
	}
	args = append(args, tmuxTagArgs(t.Session, title, spec.task)...)
	if spec.task != "" {
		u.linkTaskTerm(spec.task, c.ID, t.Session)
	}
	set.list = append(set.list, t)
	set.tabs.Append(t.item)

	go func() {
		err := t.Term.RunLocalCommand("tmux", args...)
		fyne.Do(func() {
			closing := t.closing
			if closing {
				// Closed while tmux was starting: it may have made the
				// session after closeTerminalTab killed it.
				_ = tmuxKill(t.Session)
			}
			u.dropTerminalTab(t)
			if err != nil && !closing {
				showErr(fmt.Errorf("starting tmux: %w", err), u.win)
			}
		})
	}()
	return t
}

// addTerminalShortcuts gives a terminal the page's keys, which it takes
// rather than passing them to its program.
func (u *ui) addTerminalShortcuts(term *terminal.Terminal) {
	for _, sc := range u.terminalShortcuts() {
		fn := sc.fn
		term.AddShortcut(sc.s, func(s fyne.Shortcut) {
			swallowTerminalCtrlKey(s) // Ctrl+PageUp mustn't send ^P too
			fn()
		})
	}
	// The running-terminals list: Ctrl+T itself is left to the program in
	// the terminal (the terminal would get ^T as well as the shortcut).
	term.AddShortcut(terminalListShortcut, func(fyne.Shortcut) { u.terminalList() })
	term.AddShortcut(viewSwitcherShortcut, func(fyne.Shortcut) { u.viewSwitcher() })
	term.AddShortcut(graphShortcut, func(s fyne.Shortcut) {
		swallowTerminalCtrlKey(s) // ^G mustn't reach the program too
		u.setView(viewGraph)
	})
	term.AddShortcut(terminalUnfocusShortcut, func(fyne.Shortcut) { u.focusTerminalPage() })
	term.AddShortcut(currentComponentShortcut, func(s fyne.Shortcut) {
		swallowTerminalCtrlKey(s) // ^G mustn't reach the program too
		u.currentComponentActions()
	})
}

// closeTerminalTab ends a tab's tmux session, and so whatever runs in it,
// and drops the tab.
func (u *ui) closeTerminalTab(t *termTab) {
	t.closing = true
	if err := tmuxKill(t.Session); err != nil {
		fyne.LogError("killing tmux session "+t.Session, err)
	}
	t.Term.Close()
	u.dropTerminalTab(t)
}

// closeSelectedTerminalTab (Ctrl+Shift+W) closes the shown tab.
func (u *ui) closeSelectedTerminalTab() {
	if set := u.cpage.sets[u.cpage.compID]; set != nil {
		if t := set.selected(); t != nil {
			u.closeTerminalTab(t)
		}
	}
}

// dropTerminalTab takes a tab whose terminal has ended off its page,
// leaving the page when it was the last.
func (u *ui) dropTerminalTab(t *termTab) {
	cp := u.cpage
	set := cp.sets[t.CompID]
	if set == nil {
		return
	}
	i := -1
	for j, o := range set.list {
		if o == t {
			i = j
		}
	}
	if i < 0 {
		return // already dropped
	}
	set.list = append(set.list[:i], set.list[i+1:]...)
	set.tabs.Remove(t.item)
	u.sowTerminalEnded(t.Session)
	// Detaching (prefix d) also ends the terminal but leaves the session
	// running, so ask tmux which task links are left.
	u.refreshTaskTerms()
	if len(set.list) == 0 {
		delete(cp.sets, t.CompID)
		if cp.compID == t.CompID {
			u.hideComponentPage()
		}
		return
	}
	if set.tabs.SelectedIndex() >= len(set.list) {
		set.tabs.SelectIndex(len(set.list) - 1)
	}
	if cp.compID == t.CompID {
		u.updateTabTaskButton()
		u.refocusTerminalPage()
	}
}

// switchTerminalTab selects the tab delta places along, wrapping around.
func (u *ui) switchTerminalTab(delta int) {
	set := u.cpage.sets[u.cpage.compID]
	if set == nil || len(set.list) == 0 {
		return
	}
	n := len(set.list)
	set.tabs.SelectIndex(((set.tabs.SelectedIndex()+delta)%n + n) % n)
	u.updateTabTaskButton()
	u.refocusTerminalPage()
}

// focusTerminalTab (Tab on the terminal page) gives the shown tab's
// terminal the keyboard.
func (u *ui) focusTerminalTab() {
	u.cpage.disarmTermKill()
	if set := u.cpage.sets[u.cpage.compID]; set != nil {
		if t := set.selected(); t != nil {
			u.win.Canvas().Focus(t.Term)
		}
	}
}

// focusTerminalPage gives the terminal page itself the keyboard, so no
// terminal has it.
func (u *ui) focusTerminalPage() {
	u.cpage.disarmTermKill()
	if u.cpage.compID != "" {
		u.win.Canvas().Focus(u.cpage.focus)
	}
}

// terminalFocused reports whether a terminal (any tab's) has the keyboard.
func (u *ui) terminalFocused() bool {
	_, ok := u.win.Canvas().Focused().(*terminal.Terminal)
	return ok
}

// refocusTerminalPage, after the shown tab changes, gives the keyboard to
// its terminal if a terminal had it, otherwise to the page: switching
// tabs keeps whether you are typing into the terminal or not.
func (u *ui) refocusTerminalPage() {
	if u.terminalFocused() {
		u.focusTerminalTab()
		return
	}
	u.focusTerminalPage()
}

// typedRune handles a rune typed on the terminal page while no terminal
// has the keyboard: b goes back, a opens the component's agent task picker,
// and the tab keys n and x (termTabRune) add and kill tabs.
func (cp *componentPage) typedRune(u *ui, r rune) {
	if cp.compID == "" || modals.top() != nil {
		return
	}
	if u.termTabRune(r) {
		return
	}
	switch r {
	case 'b':
		u.hideComponentPage()
	case 'a':
		if c := u.componentByID(cp.compID); c != nil {
			u.agentTaskPicker(c)
		}
	}
}

// typedKey handles a key typed on the terminal page while no terminal has
// the keyboard: Tab focuses the shown terminal, and the tab keys
// (termTabKey) switch tabs and confirm or cancel a kill.
func (cp *componentPage) typedKey(u *ui, k *fyne.KeyEvent) {
	if cp.compID == "" || modals.top() != nil {
		return
	}
	if u.termTabKey(k.Name) {
		return
	}
	if k.Name == fyne.KeyTab {
		u.focusTerminalTab()
	}
}

// termPageFocus fills the terminal page behind its contents and holds the
// keyboard while no terminal has it. It takes Tab rather than letting it
// move the focus, so Tab can focus the terminal.
type termPageFocus struct {
	widget.BaseWidget
	u *ui
}

var (
	_ fyne.Focusable = (*termPageFocus)(nil)
	_ fyne.Tabbable  = (*termPageFocus)(nil)
	_ fyne.Tappable  = (*termPageFocus)(nil)
)

func newTermPageFocus(u *ui) *termPageFocus {
	f := &termPageFocus{u: u}
	f.ExtendBaseWidget(f)
	return f
}

func (f *termPageFocus) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(layout.NewSpacer())
}

func (f *termPageFocus) MinSize() fyne.Size      { return fyne.NewSize(0, 0) }
func (f *termPageFocus) AcceptsTab() bool        { return true }
func (f *termPageFocus) Tapped(*fyne.PointEvent) { f.u.focusTerminalPage() }
func (f *termPageFocus) FocusGained()            {}
func (f *termPageFocus) FocusLost()              {}

// TypedKey: with a dialog open while the page has the keyboard, the
// dialog gets the keys and Escape closes it (as the canvas would).
func (f *termPageFocus) TypedKey(k *fyne.KeyEvent) {
	if top := modals.top(); top != nil {
		if top.onKey != nil && top.onKey(k) {
			return
		}
		if k.Name == fyne.KeyEscape {
			modals.closeTop()
		}
		return
	}
	f.u.cpage.typedKey(f.u, k)
}

// TypedRune: with a dialog open the page may keep the keyboard, so the
// dialog's own keys are passed on to it.
func (f *termPageFocus) TypedRune(r rune) {
	if top := modals.top(); top != nil {
		if top.onRune != nil {
			top.onRune(r)
		}
		return
	}
	f.u.cpage.typedRune(f.u, r)
}

// TerminalTabs lists the tabs open on every component's terminal page.
func (u *ui) TerminalTabs() []*termTab {
	var all []*termTab
	for _, set := range u.cpage.sets {
		all = append(all, set.list...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].CompID != all[j].CompID {
			return all[i].CompID < all[j].CompID
		}
		return all[i].N < all[j].N
	})
	return all
}

// runningTerminal is a component terminal's tmux session, open in a tab
// or not.
type runningTerminal struct {
	Comp    *Component
	N       int      // tab number
	Session string   // tmux session name
	Tab     *termTab // nil when not open on the terminal page
	PWD     string   // working directory of the session's active pane
	Command string   // what runs in that pane, e.g. "bash" or "claude"
	PID     int
	State   string    // what a Claude Code hook last reported (hook.go), "" if none
	Active  time.Time // last activity in the session, zero if unknown
}

// RunningTerminals lists every component terminal running in tmux, by
// component name then tab number, with what each is running and where.
func (u *ui) RunningTerminals() []runningTerminal {
	return u.runningTerminalsFrom(tmuxPanes())
}

// runningTerminalsFrom is RunningTerminals from panes already listed (the
// terminals page lists them off the UI thread).
func (u *ui) runningTerminalsFrom(panes []tmuxPane) []runningTerminal {
	open := map[string]*termTab{}
	for _, t := range u.TerminalTabs() {
		open[t.Session] = t
	}
	var out []runningTerminal
	for _, p := range panes {
		for _, c := range u.board.Components {
			if n, ok := parseTabSession(c.ID, p.Session); ok {
				r := runningTerminal{Comp: c, N: n, Session: p.Session, Tab: open[p.Session],
					PWD: p.PWD, Command: p.Command, PID: p.PID, State: p.State}
				if p.Activity > 0 {
					r.Active = time.Unix(p.Activity, 0)
				}
				out = append(out, r)
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Comp.Name != out[j].Comp.Name {
			return out[i].Comp.Name < out[j].Comp.Name
		}
		if out[i].Comp.ID != out[j].Comp.ID {
			return out[i].Comp.ID < out[j].Comp.ID
		}
		return out[i].N < out[j].N
	})
	return out
}

// doubleTapCard wraps a card so double-clicking it (anywhere but on its
// buttons) runs onDouble.
type doubleTapCard struct {
	widget.BaseWidget
	content  fyne.CanvasObject
	onDouble func()
	onPress  func() // optional: a single click, run on release (contextdrawer.go)
}

func newDoubleTapCard(content fyne.CanvasObject, onDouble func()) *doubleTapCard {
	d := &doubleTapCard{content: content, onDouble: onDouble}
	d.ExtendBaseWidget(d)
	return d
}

func (d *doubleTapCard) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(d.content)
}

func (d *doubleTapCard) DoubleTapped(*fyne.PointEvent) { d.onDouble() }

// hintTheme shrinks the text of the terminal page's help text slightly.
type hintTheme struct{ app fyne.App }

func (t *hintTheme) inner() fyne.Theme {
	if t.app != nil {
		if th := t.app.Settings().Theme(); th != nil {
			return th
		}
	}
	return theme.DefaultTheme()
}

func (t *hintTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	return t.inner().Color(n, v)
}
func (t *hintTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return t.inner().Icon(n) }
func (t *hintTheme) Font(s fyne.TextStyle) fyne.Resource     { return t.inner().Font(s) }
func (t *hintTheme) Size(n fyne.ThemeSizeName) float32 {
	if n == theme.SizeNameText {
		return t.inner().Size(n) * 0.85
	}
	return t.inner().Size(n)
}
