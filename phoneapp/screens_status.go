package main

import (
	"context"
	"fmt"
	"image/color"
	"reflect"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// ScreenStatus is reported by App.Screen-style checks for the pushed page.
const ScreenStatus = "status"

// statusRow is one running terminal as the Status screen shows it.
type statusRow struct {
	Term  remoteapi.Terminal
	Name  string // component name
	Text  string // task text, or the tab title
	State string
	Ago   string
}

// sortTerminals orders terminals newest activity first. The sort is stable so
// terminals with no activity keep the board's order.
func sortTerminals(ts []remoteapi.Terminal) []remoteapi.Terminal {
	out := append([]remoteapi.Terminal(nil), ts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Activity > out[j].Activity })
	return out
}

// agoText says how long before now the unix-seconds activity was. Zero is
// "no activity yet".
func agoText(now time.Time, activity int64) string {
	if activity <= 0 {
		return "no activity yet"
	}
	d := now.Sub(time.Unix(activity, 0))
	switch {
	case d < 10*time.Second:
		return "active just now"
	case d < time.Minute:
		return fmt.Sprintf("active %d s ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("active %d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("active %d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("active %d d ago", int(d.Hours()/24))
}

// buildStatusRows turns terminals into rows. texts maps component id then
// task id to the task text; a terminal with no known task text shows its tab
// title, then its session name.
func buildStatusRows(ts []remoteapi.Terminal, texts map[string]map[string]string, now time.Time) []statusRow {
	var rows []statusRow
	for _, t := range sortTerminals(ts) {
		name := t.ComponentName
		if name == "" {
			name = t.ComponentID
		}
		var texty []string
		for _, id := range t.TaskIDs {
			if x := texts[t.ComponentID][id]; x != "" {
				texty = append(texty, clipLines(x))
			}
		}
		text := strings.Join(texty, "\n")
		if text == "" {
			text = t.Title
		}
		if text == "" {
			text = t.Session
		}
		state := t.State
		if state == "" {
			state = remoteapi.StatusRunning
		}
		rows = append(rows, statusRow{Term: t, Name: name, Text: text, State: state, Ago: agoText(now, t.Activity)})
	}
	return rows
}

// notifyWorthy is the set of states that produce a notification.
func notifyWorthy(state string) bool {
	return state == remoteapi.StatusAttention || state == remoteapi.StatusIdle
}

// transitions returns the terminals that went to attention or done (idle:
// the agent finished its turn) since prev, a map of session to last state.
// The first poll has no prev (nil) and never notifies. A terminal that is new
// since prev counts as having been running, so one that appears already
// waiting for attention is reported.
func transitions(prev map[string]string, now []remoteapi.Terminal) []remoteapi.Terminal {
	if prev == nil {
		return nil
	}
	var out []remoteapi.Terminal
	for _, t := range now {
		if !notifyWorthy(t.State) {
			continue
		}
		old, seen := prev[t.Session]
		if seen && old == t.State {
			continue
		}
		if !seen && t.State == remoteapi.StatusIdle {
			continue // a finished terminal that was merely not listed before
		}
		out = append(out, t)
	}
	return out
}

func stateMap(ts []remoteapi.Terminal) map[string]string {
	m := make(map[string]string, len(ts))
	for _, t := range ts {
		m[t.Session] = t.State
	}
	return m
}

// notification is the title and body for a terminal that changed state.
func notification(t remoteapi.Terminal, text string) (title, body string) {
	name := t.ComponentName
	if name == "" {
		name = t.ComponentID
	}
	if t.State == remoteapi.StatusAttention {
		title = name + " needs attention"
	} else {
		title = name + " is done"
	}
	return title, text
}

// notifyTransitions sends a notification for each terminal that went to
// attention or done since the last poll, then records ts as the new
// baseline. It only works while the app is running. Runs on the UI thread.
func (u *App) notifyTransitions(ts []remoteapi.Terminal, texts map[string]map[string]string) {
	rows := buildStatusRows(transitions(u.lastState, ts), texts, time.Now())
	for _, r := range rows {
		title, body := notification(r.Term, r.Text)
		u.notify(fyne.NewNotification(title, body))
	}
	u.lastState = stateMap(ts)
}

// fetchStatus reads the terminals and the text of the tasks they hold. A
// failure to read tasks only costs the text; the terminals still show.
func (u *App) fetchStatus(ctx context.Context) ([]remoteapi.Terminal, map[string]map[string]string, error) {
	ts, err := u.api.Status(ctx)
	if err != nil {
		return nil, nil, err
	}
	texts := map[string]map[string]string{}
	for _, t := range ts {
		if len(t.TaskIDs) == 0 {
			continue
		}
		if _, done := texts[t.ComponentID]; done {
			continue
		}
		m := map[string]string{}
		texts[t.ComponentID] = m
		if tasks, err := u.api.Tasks(ctx, t.ComponentID); err == nil {
			for _, tk := range tasks {
				m[tk.ID] = tk.Text
			}
		}
	}
	return ts, texts, nil
}

type statusResult struct {
	ts    []remoteapi.Terminal
	texts map[string]map[string]string
}

// pollStatus fetches the terminals, sends notifications for any that
// changed, and hands the result to then (may be nil). Runs every tick, so
// notifications arrive whichever screen is showing.
func (u *App) pollStatus(then func(statusResult)) {
	if u.api == nil {
		return
	}
	u.pollSeq++
	seq := u.pollSeq
	call(u, func(ctx context.Context) (statusResult, error) {
		ts, texts, err := u.fetchStatus(ctx)
		return statusResult{ts, texts}, err
	}, func(r statusResult, err error) {
		// Polls can overlap when the board is slow; an answer older than
		// one already applied would roll the baseline back and notify twice.
		if seq < u.pollApplied {
			return
		}
		u.pollApplied = seq
		u.pollResult(err)
		if err != nil {
			return
		}
		u.notifyTransitions(r.ts, r.texts)
		if then != nil {
			then(r)
		}
	})
}

// stateChip is a coloured rounded label for a terminal state.
func stateChip(state string) fyne.CanvasObject {
	bg, ok := statusDot(state)
	if !ok {
		bg = color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xff}
	}
	r := canvas.NewRectangle(bg)
	r.CornerRadius = 10
	t := canvas.NewText(state, color.White)
	t.TextSize = 12
	t.TextStyle = fyne.TextStyle{Bold: true}
	return container.NewCenter(container.NewStack(r, container.NewPadded(container.NewCenter(t))))
}

func newStatusRow(r statusRow, onTap func()) *compTap {
	name := widget.NewLabel(r.Name)
	name.TextStyle = fyne.TextStyle{Bold: true}
	name.Truncation = fyne.TextTruncateEllipsis
	text := widget.NewLabel(r.Text)
	text.Wrapping = fyne.TextWrapWord
	ago := widget.NewLabel(r.Ago)
	ago.SizeName = theme.SizeNameCaptionText
	body := container.NewBorder(nil, nil, nil, stateChip(r.State), name)
	return newCompTap(container.NewVBox(body, text, ago, widget.NewSeparator()), onTap)
}

// statusView is the Status screen's state.
type statusView struct {
	u      *App
	res    statusResult
	loaded bool
	rows   []statusRow
	list   *fyne.Container
	empty  *widget.Label
}

// lastStatus is the Status screen shown last, for tests.
var lastStatus *statusView

func (v *statusView) rebuild() {
	v.rows = buildStatusRows(v.res.ts, v.res.texts, time.Now())
	objs := make([]fyne.CanvasObject, len(v.rows))
	for i, r := range v.rows {
		r := r
		objs[i] = newStatusRow(r, func() {
			v.u.showTasks(remoteapi.Component{ID: r.Term.ComponentID, Name: r.Name})
		})
	}
	v.list.Objects = objs
	v.list.Refresh()
	v.empty.Hidden = len(v.rows) > 0 || !v.loaded
	v.empty.Refresh()
}

// showStatus pushes the Status screen: every running terminal, newest
// activity first. It polls with the rest of the app.
func (u *App) showStatus() {
	v := &statusView{u: u, list: container.NewVBox(), empty: widget.NewLabel("No agents are running.")}
	v.empty.Hide()
	lastStatus = v
	bar := u.newPollBar()
	back := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), u.pop)
	top := container.NewVBox(container.NewHBox(back), bar)
	body := container.NewBorder(top, nil, nil, nil, container.NewVScroll(container.NewVBox(v.list, v.empty)))
	refresh := func() {
		u.pollStatus(func(r statusResult) {
			// The ago text moves with the clock, so redraw when it
			// would read differently as well as when data changed.
			old := v.rows
			if v.loaded && reflect.DeepEqual(r, v.res) {
				if reflect.DeepEqual(buildStatusRows(v.res.ts, v.res.texts, time.Now()), old) {
					return
				}
			}
			v.res, v.loaded = r, true
			v.rebuild()
		})
	}
	u.push("Status", body, &page{Refresh: refresh, statusPage: true})
	refresh()
}
