package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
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
// its tmux session, and Ctrl+Shift+Left/Right (or PageUp/PageDown) switch
// tabs. When tmux exits in a tab (the session ends or is detached) the tab
// is dropped; when the last one goes the board (or the component page the
// terminal was opened from) is shown.
type componentPage struct {
	pane   *fyne.Container
	title  *widget.Label
	path   *PathLabel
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
	head := container.NewBorder(nil, nil, back, nil, container.NewGridWithColumns(2, cp.title, cp.path))
	cp.body = container.NewStack()
	cp.pane = container.NewBorder(head, nil, nil, nil, cp.body)
	cp.pane.Hide()
	return cp
}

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
		u.addTerminalTab(c, set, 1, "", "", nil)
		set.tabs.SelectIndex(0)
	}
	u.showTermSet(c, set)
}

// showTermSet puts c's tabs on the page and the page on the window.
func (u *ui) showTermSet(c *Component, set *termSet) {
	cp := u.cpage
	if cp.compID == "" {
		cp.back = ""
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
	u.root.Hide()
	cp.pane.Show()
	u.focusTerminalTab()
}

// hideComponentPage goes back to the board, or to the component page it
// was opened from, leaving the terminals running.
func (u *ui) hideComponentPage() {
	cp := u.cpage
	back := cp.back
	cp.compID, cp.back = "", ""
	cp.body.Objects = nil
	cp.body.Refresh()
	cp.pane.Hide()
	u.win.Canvas().Unfocus()
	if back != "" {
		if c := u.componentByID(back); c != nil {
			u.showInfoPage(c)
			return
		}
	}
	u.root.Show()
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
			u.focusTerminalTab()
		}
	}
	cp.sets[id] = set
	for _, n := range componentTabNumbers(id, tmuxSessions()) {
		u.addTerminalTab(c, set, n, "", "", nil)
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
	n := 1
	for _, t := range s.list {
		n = max(n, t.N+1)
	}
	for _, m := range componentTabNumbers(s.compID, sessions) {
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
	return u.openTerminalTabIn(c, "", title, argv...)
}

// openTerminalTabIn is OpenTerminalTab starting in dir rather than c's
// folder; an empty dir, or one that isn't a directory, means c's folder.
func (u *ui) openTerminalTabIn(c *Component, dir, title string, argv ...string) *termTab {
	set := u.termSet(c)
	t := u.addTerminalTab(c, set, set.nextTabNumber(tmuxSessions()), title, dir, argv)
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

// addTerminalTab makes tab n on c's page, a terminal that attaches to (or
// creates) the tab's tmux session in c's folder (or in startDir, if that
// is a directory; it only applies when the session is created). The terminal has to be on
// the canvas before the pty opens; it waits for its first layout before
// starting tmux.
//
// The session lives in the tmux server, not in the board, so closing the
// board or detaching (prefix d) leaves it running and the next open picks up
// where it left off, until the machine reboots.
func (u *ui) addTerminalTab(c *Component, set *termSet, n int, title, startDir string, argv []string) *termTab {
	t := &termTab{CompID: c.ID, N: n, Session: tabSession(c.ID, n), Title: title, Term: terminal.New()}
	label := strconv.Itoa(n)
	if title != "" {
		label += " " + title
	}
	t.item = container.NewTabItemWithIcon(label, theme.ComputerIcon(), t.Term)
	for _, sc := range u.terminalShortcuts() {
		fn := sc.fn
		t.Term.AddShortcut(sc.s, func(fyne.Shortcut) { fn() })
	}
	// The running-terminals list: Ctrl+T itself is left to the program in
	// the terminal (the terminal would get ^T as well as the shortcut).
	t.Term.AddShortcut(terminalListShortcut, func(fyne.Shortcut) { u.terminalList() })

	dir := ""
	for _, d := range []string{startDir, c.Path} {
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
	if len(argv) > 0 {
		// tmux runs a lone shell-command with the default shell, so the
		// words are quoted to reach the program exactly as given.
		args = append(args, shellJoin(argv))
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
		u.focusTerminalTab()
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
	u.focusTerminalTab()
}

// focusTerminalTab gives the shown tab's terminal the keyboard.
func (u *ui) focusTerminalTab() {
	if set := u.cpage.sets[u.cpage.compID]; set != nil {
		if t := set.selected(); t != nil {
			u.win.Canvas().Focus(t.Term)
		}
	}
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
}

// RunningTerminals lists every component terminal running in tmux, by
// component name then tab number, with what each is running and where.
func (u *ui) RunningTerminals() []runningTerminal {
	open := map[string]*termTab{}
	for _, t := range u.TerminalTabs() {
		open[t.Session] = t
	}
	var out []runningTerminal
	for _, p := range tmuxPanes() {
		for _, c := range u.board.Components {
			if n, ok := parseTabSession(c.ID, p.Session); ok {
				out = append(out, runningTerminal{Comp: c, N: n, Session: p.Session, Tab: open[p.Session],
					PWD: p.PWD, Command: p.Command, PID: p.PID})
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
