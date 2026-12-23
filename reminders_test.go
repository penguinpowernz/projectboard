package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestParseOffsets(t *testing.T) {
	got, err := parseOffsets("10m, 1d 8h,10m")
	if err != nil || !reflect.DeepEqual(got, []int{1440, 480, 10}) {
		t.Fatalf("got %v %v", got, err)
	}
	if s := formatOffsets(got); s != "1d, 8h, 10m" {
		t.Fatalf("format %q", s)
	}
	if _, err := parseOffsets("soon"); err == nil {
		t.Fatal("want error")
	}
}

func TestCollectDueFiresEachOffsetOnce(t *testing.T) {
	due := time.Date(2030, 1, 2, 12, 0, 0, 0, time.Local)
	it := &ContextItem{ID: "1", Text: "call"}
	it.setReminder(due.Unix(), []int{1440, 480, 10}, []string{chanDesktop, chanSMS})
	b := &Board{Contexts: map[string]*Context{"c:x": {Reminders: []*ContextItem{it}}}}

	if f := collectDue(b, due.Add(-25*time.Hour)); len(f) != 0 {
		t.Fatalf("fired early: %v", f)
	}
	f := collectDue(b, due.Add(-24*time.Hour))
	if len(f) != 1 || f[0].Offset != 1440 {
		t.Fatalf("day: %v", f)
	}
	if f := collectDue(b, due.Add(-23*time.Hour)); len(f) != 0 {
		t.Fatalf("refired: %v", f)
	}
	// A restart (save and reload) must not re-fire.
	data, _ := json.Marshal(b)
	var b2 Board
	if err := json.Unmarshal(data, &b2); err != nil {
		t.Fatal(err)
	}
	if f := collectDue(&b2, due.Add(-23*time.Hour)); len(f) != 0 {
		t.Fatalf("refired after reload: %v", f)
	}
	// Catch-up: 8h and 10m both past fire only the latest.
	f = collectDue(&b2, due.Add(-5*time.Minute))
	if len(f) != 1 || f[0].Offset != 10 {
		t.Fatalf("catch-up: %v", f)
	}
	if f := collectDue(&b2, due.Add(time.Hour)); len(f) != 0 {
		t.Fatalf("after: %v", f)
	}
}

func TestCollectDueIgnoresLegacyAndDone(t *testing.T) {
	old := &ContextItem{ID: "1", Text: "old"}
	done := &ContextItem{ID: "2", Text: "done", Done: true}
	done.setReminder(1, []int{0}, nil)
	b := &Board{Contexts: map[string]*Context{"p:x": {Reminders: []*ContextItem{old, done}}}}
	if f := collectDue(b, time.Now()); len(f) != 0 {
		t.Fatalf("fired: %v", f)
	}
}

func TestDispatchChannels(t *testing.T) {
	it := &ContextItem{Text: "x"}
	var got []string
	mk := func(n string) reminderNotifier {
		return funcNotifier(func(firedReminder, string) error { got = append(got, n); return nil })
	}
	dispatchReminders([]firedReminder{
		{Item: it, Due: time.Now(), Channels: []string{chanPhone, chanSMS}},
		{Item: it, Due: time.Now(), Channels: it.channelsOrDefault()},
	}, time.Now(), map[string]reminderNotifier{chanDesktop: mk("d"), chanPhone: mk("p"), chanSMS: smsNotifier{}})
	if !reflect.DeepEqual(got, []string{"p", "d"}) {
		t.Fatalf("got %v", got)
	}
}

func TestReminderEditDueFields(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	due := time.Date(2030, 1, 2, 14, 7, 0, 0, time.Local)
	it := &ContextItem{ID: "1", Text: "call", Due: due.Unix()}
	b := &Board{
		path:     filepath.Join(t.TempDir(), "board.json"),
		Contexts: map[string]*Context{"p:p1": {Reminders: []*ContextItem{it}}},
		Projects: []*Project{{ID: "p1", Name: "Alpha"}},
	}
	u := newUI(a, b)
	var sec *ctxSection
	for _, s := range ctxSections() {
		if s.id == "reminders" {
			sec = s
		}
	}

	var date *escEntry
	var clock *clockEntry
	var save, pick *kbButton
	open := func() {
		u.editCtxItem("p:p1", sec, it, func() {})
		walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
			switch v := o.(type) {
			case *escEntry:
				if v.ActionItem != nil {
					date, pick = v, v.ActionItem.(*kbButton)
				}
			case *clockEntry:
				clock = v
			case *kbButton:
				if v.Text == "Save" {
					save = v
				}
			}
		})
	}

	// Prefilled in local time, and saved unchanged (minutes off the
	// half-hour steps included).
	open()
	if date.Text != "2030-01-02" || clock.Text != "14:07" {
		t.Fatalf("prefill %q %q", date.Text, clock.Text)
	}
	save.Tapped(nil)
	if it.Due != due.Unix() {
		t.Fatalf("due %d, want %d", it.Due, due.Unix())
	}

	// Picking a day from the calendar keeps the time.
	open()
	pick.Tapped(nil)
	var day *widget.Button
	walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
		if v, ok := o.(*widget.Button); ok && v.Text == "15" {
			day = v
		}
	})
	day.Tapped(nil)
	if date.Text != "2030-01-15" || clock.Text != "14:07" {
		t.Fatalf("picked %q %q", date.Text, clock.Text)
	}

	// Bad or missing input blocks saving.
	for _, c := range [][2]string{{"2030-13-01", "10:00"}, {"2030-01-02", "25:00"}, {"2030-01-02", ""}} {
		date.SetText(c[0])
		clock.SetText(c[1])
		if !save.Disabled() {
			t.Fatalf("save enabled for %q %q", c[0], c[1])
		}
	}

	// Clearing the date clears the due date, whatever the time says.
	date.SetText("")
	clock.SetText("")
	date.SetText("2030-01-02")
	clock.SetText("10:00")
	date.SetText("")
	if save.Disabled() {
		t.Fatal("save disabled with date cleared")
	}
	save.Tapped(nil)
	if it.Due != 0 {
		t.Fatalf("due %d, want cleared", it.Due)
	}

	// With no due date: blank fields; a time alone means today, and a
	// picked day alone gets the default time.
	open()
	if date.Text != "" || clock.Text != "" || save.Disabled() {
		t.Fatalf("blank prefill %q %q", date.Text, clock.Text)
	}
	clock.SetText("08:30")
	if today := time.Now().Format(reminderDateFmt); date.Text != today {
		t.Fatalf("date %q, want %q", date.Text, today)
	}
	date.SetText("")
	clock.SetText("")
	pick.Tapped(nil)
	day = nil
	walkObjects(t, u.win.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
		if v, ok := o.(*widget.Button); ok && v.Text == "15" {
			day = v
		}
	})
	day.Tapped(nil)
	save.Tapped(nil)
	now := time.Now()
	if want := time.Date(now.Year(), now.Month(), 15, 9, 0, 0, 0, time.Local); it.Due != want.Unix() {
		t.Fatalf("due %v, want %v", time.Unix(it.Due, 0), want)
	}
}

// Picking across a daylight saving change gives the day picked.
func TestPickDateAcrossDST(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	w := a.NewWindow("x")
	w.Resize(fyne.NewSize(600, 500))
	old := time.Local
	defer func() { time.Local = old }()
	for _, zone := range []string{"Pacific/Auckland", "Europe/London", "America/New_York", "UTC"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip(err)
		}
		time.Local = loc
		for m := time.January; m <= time.December; m++ {
			for _, d := range []string{"1", "28"} {
				var got string
				pickDate(time.Date(2030, m, 10, 0, 0, 0, 0, loc).Format(reminderDateFmt), w, func(s string) { got = s })
				var day *widget.Button
				walkObjects(t, w.Canvas().Overlays().Top(), func(o fyne.CanvasObject) {
					if v, ok := o.(*widget.Button); ok && v.Text == d {
						day = v
					}
				})
				day.Tapped(nil)
				n := 1
				if d == "28" {
					n = 28
				}
				if want := time.Date(2030, m, n, 0, 0, 0, 0, loc).Format(reminderDateFmt); got != want {
					t.Fatalf("%s: got %s, want %s", zone, got, want)
				}
			}
		}
	}
}
