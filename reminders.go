package main

import (
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Reminder channels: where a reminder is delivered.
const (
	chanDesktop = "desktop"
	chanPhone   = "phone"
	chanSMS     = "sms"
)

var allChannels = []string{chanDesktop, chanPhone, chanSMS}

var channelLabels = map[string]string{chanDesktop: "Desktop", chanPhone: "Phone app", chanSMS: "SMS"}

// reminderTimeFmt is how a due date is typed and shown.
const reminderTimeFmt = "2006-01-02 15:04"

// The halves of reminderTimeFmt, which the edit dialog picks separately.
const (
	reminderDateFmt  = "2006-01-02"
	reminderClockFmt = "15:04"
)

// reminderDefaultClock is the time given to a date picked without one.
const reminderDefaultClock = "09:00"

// reminderTick is how often the scheduler looks for reminders to fire.
const reminderTick = 20 * time.Second

// Reminder fields live on ContextItem (Due, RemindBefore, Channels, Fired),
// all optional, so reminders saved before due dates existed load unchanged
// and never fire.

// dueTime is the item's due date, and whether it has one.
func (it *ContextItem) dueTime() (time.Time, bool) {
	if it.Due == 0 {
		return time.Time{}, false
	}
	return time.Unix(it.Due, 0), true
}

// channelsOrDefault is the item's channels, desktop if none were chosen.
func (it *ContextItem) channelsOrDefault() []string {
	if len(it.Channels) == 0 {
		return []string{chanDesktop}
	}
	return it.Channels
}

// setReminder replaces the due date, offsets and channels, forgetting what
// was already fired.
func (it *ContextItem) setReminder(due int64, before []int, channels []string) {
	it.Due, it.RemindBefore, it.Channels, it.Fired = due, before, channels, nil
}

func (it *ContextItem) hasFired(mins int) bool {
	for _, f := range it.Fired {
		if f == mins {
			return true
		}
	}
	return false
}

// parseOffsets reads "1d, 8h, 10m" (also "1d 8h", "90" meaning minutes)
// into minutes before the due date, largest first, without repeats.
func parseOffsets(s string) ([]int, error) {
	var out []int
	seen := map[int]bool{}
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		mult := 1
		switch f[len(f)-1] {
		case 'd', 'D':
			mult = 24 * 60
			f = f[:len(f)-1]
		case 'h', 'H':
			mult = 60
			f = f[:len(f)-1]
		case 'm', 'M':
			f = f[:len(f)-1]
		}
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("bad offset %q (use e.g. 1d, 8h, 10m)", f)
		}
		if m := n * mult; !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Sort(sort.Reverse(sort.IntSlice(out)))
	return out, nil
}

// formatOffsets is parseOffsets' inverse: "1d, 8h, 10m".
func formatOffsets(mins []int) string {
	var parts []string
	for _, m := range mins {
		switch {
		case m != 0 && m%(24*60) == 0:
			parts = append(parts, fmt.Sprintf("%dd", m/(24*60)))
		case m != 0 && m%60 == 0:
			parts = append(parts, fmt.Sprintf("%dh", m/60))
		default:
			parts = append(parts, fmt.Sprintf("%dm", m))
		}
	}
	return strings.Join(parts, ", ")
}

// reminderSummary is a short "due ... (1d, 8h before) via ..." for rows.
func reminderSummary(it *ContextItem) string {
	d, ok := it.dueTime()
	if !ok {
		return ""
	}
	s := "due " + d.Format(reminderTimeFmt)
	if len(it.RemindBefore) > 0 {
		s += ", remind " + formatOffsets(it.RemindBefore) + " before"
	}
	return s
}

// firedReminder is one reminder that has come due.
type firedReminder struct {
	Key      string // context key of the owner
	Item     *ContextItem
	Offset   int // minutes before due that fired
	Due      time.Time
	Channels []string
}

// Message is the text delivered.
func (f firedReminder) Message(now time.Time) string {
	left := f.Due.Sub(now).Round(time.Minute)
	when := "due " + f.Due.Format(reminderTimeFmt)
	switch {
	case left > 0:
		when = "due in " + durText(left)
	case left < 0:
		when = "overdue by " + durText(-left)
	default:
		when = "due now"
	}
	return fmt.Sprintf("Reminder: %s (%s)", f.Item.Text, when)
}

func durText(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m >= 24*60 && m%(24*60) == 0:
		return fmt.Sprintf("%dd", m/(24*60))
	case m >= 60:
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	}
	return fmt.Sprintf("%dm", m)
}

// collectDue finds the reminders whose time has come and marks them fired
// (so the caller must save the board). Each offset fires once. When several
// offsets are past at once (the app was closed, or a due date was set close
// to now) only the latest fires, and the earlier ones are marked fired
// without a message. Done items never fire.
func collectDue(b *Board, now time.Time) []firedReminder {
	var out []firedReminder
	keys := make([]string, 0, len(b.Contexts))
	for k := range b.Contexts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		ctx := b.Contexts[k]
		for _, it := range ctx.Reminders {
			due, ok := it.dueTime()
			if !ok || it.Done {
				continue
			}
			var passed []int // offsets that are past, largest (earliest) first
			for _, m := range it.RemindBefore {
				if !it.hasFired(m) && !now.Before(due.Add(-time.Duration(m)*time.Minute)) {
					passed = append(passed, m)
				}
			}
			if len(passed) == 0 {
				continue
			}
			sort.Sort(sort.Reverse(sort.IntSlice(passed)))
			it.Fired = append(it.Fired, passed...)
			out = append(out, firedReminder{Key: k, Item: it, Offset: passed[len(passed)-1], Due: due, Channels: it.channelsOrDefault()})
		}
	}
	return out
}

// reminderNotifier delivers a reminder message over one channel.
type reminderNotifier interface {
	Notify(r firedReminder, msg string) error
}

// funcNotifier adapts a function to reminderNotifier.
type funcNotifier func(r firedReminder, msg string) error

func (f funcNotifier) Notify(r firedReminder, msg string) error { return f(r, msg) }

// smsNotifier is a stub: it only logs what it would have texted.
type smsNotifier struct{}

func (smsNotifier) Notify(r firedReminder, msg string) error {
	log.Printf("reminder: [sms stub] would send %q", msg)
	return nil
}

// phoneNotifier is a stub. PHONEAPP.md has the phone app pulling state by
// polling the desktop (no push service yet), so there is nothing to send to
// until the phone API grows a reminders endpoint; for now it logs. Replace
// it by registering a real reminderNotifier under chanPhone.
type phoneNotifier struct{}

func (phoneNotifier) Notify(r firedReminder, msg string) error {
	log.Printf("reminder: [phone stub] would push %q", msg)
	return nil
}

// dispatchReminders sends each fired reminder to its channels, logging
// failures (one channel failing doesn't stop the others).
func dispatchReminders(fired []firedReminder, now time.Time, notifiers map[string]reminderNotifier) {
	for _, f := range fired {
		msg := f.Message(now)
		for _, ch := range f.Channels {
			n := notifiers[ch]
			if n == nil {
				continue
			}
			if err := n.Notify(f, msg); err != nil {
				log.Printf("reminder: %s: %v", ch, err)
			}
		}
	}
}

// reminderNotifiers is the channel set the UI delivers through.
func (u *ui) reminderNotifiers() map[string]reminderNotifier {
	return map[string]reminderNotifier{
		chanDesktop: funcNotifier(func(r firedReminder, msg string) error {
			u.toast.show(msg)
			u.app.SendNotification(fyne.NewNotification("Project Board", msg))
			return nil
		}),
		chanPhone: phoneNotifier{},
		chanSMS:   smsNotifier{},
	}
}

// checkReminders fires what is due now. Fyne goroutine only.
func (u *ui) checkReminders(now time.Time) {
	fired := collectDue(u.board, now)
	if len(fired) == 0 {
		return
	}
	u.save() // persist fired state before delivering, so a crash can't re-fire
	dispatchReminders(fired, now, u.reminderNotifiers())
	u.refreshItemsPage()
	u.info.refresh()
}

// startReminders runs the scheduler for the life of the app.
func (u *ui) startReminders() {
	go func() {
		fyne.Do(func() { u.checkReminders(time.Now()) })
		for range time.Tick(reminderTick) {
			fyne.Do(func() { u.checkReminders(time.Now()) })
		}
	}()
}

// clockEntry is the due time field: typed, or picked from half-hour steps.
// Escape closes the topmost dialog, as in escEntry.
type clockEntry struct {
	widget.SelectEntry
}

func newClockEntry() *clockEntry {
	var opts []string
	for m := 0; m < 24*60; m += 30 {
		opts = append(opts, fmt.Sprintf("%02d:%02d", m/60, m%60))
	}
	e := &clockEntry{}
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewSelectEntry
	e.ExtendBaseWidget(e)
	e.SetOptions(opts)
	return e
}

func (e *clockEntry) TypedKey(k *fyne.KeyEvent) {
	if k.Name == fyne.KeyEscape && modals.closeTop() {
		return
	}
	e.SelectEntry.TypedKey(k)
}

// pickDate shows a calendar, opened on current's month if it is a date (else
// this month), and calls picked with the day chosen.
func pickDate(current string, win fyne.Window, picked func(string)) {
	at, err := time.ParseInLocation(reminderDateFmt, strings.TrimSpace(current), time.Local)
	if err != nil {
		at = time.Now()
	}
	// Noon, because Calendar applies this time's zone offset to the day
	// picked: from midnight a daylight saving change could give the day before.
	at = time.Date(at.Year(), at.Month(), at.Day(), 12, 0, 0, 0, time.Local)
	var d *dialog.CustomDialog
	cal := widget.NewCalendar(at, func(day time.Time) {
		d.Hide()
		picked(day.Format(reminderDateFmt))
	})
	d = newCustomDialog("Due date", "Cancel", cal, win)
	d.Resize(fyne.NewSize(360, 0)) // room for the weekday names
	modals.show(d)
}

// reminderFields are the extra dialog fields for editing a reminder, and a
// function that validates and applies them to it.
func reminderFields(it *ContextItem, win fyne.Window) ([]*widget.FormItem, func() bool) {
	date := newEscEntry()
	clock := newClockEntry()
	// Set before any text: once the entry is rendered it ignores a new one.
	date.ActionItem = newIconButton("", theme.CalendarIcon(), func() {
		pickDate(date.Text, win, func(day string) {
			date.SetText(day)
			if strings.TrimSpace(clock.Text) == "" {
				clock.SetText(reminderDefaultClock)
			}
		})
	})
	date.ActionItem.(*kbButton).Importance = widget.LowImportance
	date.SetPlaceHolder("YYYY-MM-DD (blank for none)")
	clock.SetPlaceHolder("HH:MM")
	if d, ok := it.dueTime(); ok {
		date.SetText(d.Format(reminderDateFmt))
		clock.SetText(d.Format(reminderClockFmt))
	}
	offs := widget.NewEntry()
	offs.SetPlaceHolder("1d, 8h, 10m")
	offs.SetText(formatOffsets(it.RemindBefore))
	checks := map[string]*widget.Check{}
	var boxes []fyne.CanvasObject
	chosen := map[string]bool{}
	for _, c := range it.channelsOrDefault() {
		chosen[c] = true
	}
	for _, c := range allChannels {
		ck := widget.NewCheck(channelLabels[c], nil)
		ck.SetChecked(chosen[c])
		checks[c] = ck
		boxes = append(boxes, ck)
	}
	items := []*widget.FormItem{
		widget.NewFormItem("Due date", date),
		widget.NewFormItem("Due time", clock),
		widget.NewFormItem("Remind before", offs),
		widget.NewFormItem("Channels", container.NewHBox(boxes...)),
	}
	date.Validator = func(t string) error {
		if strings.TrimSpace(t) == "" {
			return nil
		}
		if _, err := time.Parse(reminderDateFmt, strings.TrimSpace(t)); err != nil {
			return fmt.Errorf("use YYYY-MM-DD")
		}
		return nil
	}
	clock.Validator = func(t string) error {
		if strings.TrimSpace(t) == "" {
			if strings.TrimSpace(date.Text) == "" {
				return nil
			}
			return fmt.Errorf("time required")
		}
		if _, err := time.Parse(reminderClockFmt, strings.TrimSpace(t)); err != nil {
			return fmt.Errorf("use HH:MM (24 hour)")
		}
		return nil
	}
	// Whether a time is needed depends on the date. A time chosen with no
	// date means today, rather than being dropped on save.
	date.OnChanged = func(string) { _ = clock.Validate() }
	clock.OnChanged = func(t string) {
		if strings.TrimSpace(t) != "" && strings.TrimSpace(date.Text) == "" {
			date.SetText(time.Now().Format(reminderDateFmt))
		}
	}
	offs.Validator = func(t string) error { _, err := parseOffsets(t); return err }
	apply := func() bool {
		var dueUnix int64
		if day := strings.TrimSpace(date.Text); day != "" { // no date: no due
			d, err := time.ParseInLocation(reminderTimeFmt, day+" "+strings.TrimSpace(clock.Text), time.Local)
			if err != nil {
				return false
			}
			dueUnix = d.Unix()
		}
		before, err := parseOffsets(offs.Text)
		if err != nil {
			return false
		}
		var chans []string
		for _, c := range allChannels {
			if checks[c].Checked {
				chans = append(chans, c)
			}
		}
		it.setReminder(dueUnix, before, chans)
		return true
	}
	return items, apply
}
