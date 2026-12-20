package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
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
