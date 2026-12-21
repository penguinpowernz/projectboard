package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

func term(sess, state string, act int64) remoteapi.Terminal {
	return remoteapi.Terminal{ComponentID: "c1", ComponentName: "alpha", Session: sess, State: state, Activity: act, TaskIDs: []string{"t1"}}
}

func TestBuildStatusRows(t *testing.T) {
	now := time.Unix(10000, 0)
	a := term("a", remoteapi.StatusActive, 9000)
	b := term("b", remoteapi.StatusIdle, 9880)
	b.TaskIDs, b.Title = nil, "tab b"
	c := remoteapi.Terminal{ComponentID: "c2", Session: "c", State: ""}
	rows := buildStatusRows([]remoteapi.Terminal{a, c, b}, map[string]map[string]string{"c1": {"t1": "fix it"}}, now)
	if len(rows) != 3 || rows[0].Term.Session != "b" || rows[1].Term.Session != "a" || rows[2].Term.Session != "c" {
		t.Fatalf("order: %+v", rows)
	}
	if rows[0].Text != "tab b" || rows[0].Ago != "active 2 min ago" {
		t.Errorf("row b = %+v", rows[0])
	}
	if rows[1].Text != "fix it" || rows[1].Ago != "active 16 min ago" {
		t.Errorf("row a = %+v", rows[1])
	}
	if rows[2].Name != "c2" || rows[2].Text != "c" || rows[2].State != remoteapi.StatusRunning || rows[2].Ago != "no activity yet" {
		t.Errorf("row c = %+v", rows[2])
	}
}

func TestTransitions(t *testing.T) {
	cur := []remoteapi.Terminal{
		term("a", remoteapi.StatusAttention, 1),
		term("b", remoteapi.StatusIdle, 1),
		term("c", remoteapi.StatusActive, 1),
		term("d", remoteapi.StatusIdle, 1),
		term("e", remoteapi.StatusIdle, 1), // new and already idle
	}
	if got := transitions(nil, cur); got != nil {
		t.Errorf("first poll notified: %v", got)
	}
	prev := map[string]string{"a": "active", "b": "active", "c": "active", "d": "idle"}
	got := transitions(prev, cur)
	if len(got) != 2 || got[0].Session != "a" || got[1].Session != "b" {
		t.Errorf("got %+v", got)
	}
	if got := transitions(stateMap(cur), cur); len(got) != 0 {
		t.Errorf("no change notified: %v", got)
	}
}

// statusAPI serves a changing list of terminals.
type statusAPI struct {
	fakeAPI
	ts *[]remoteapi.Terminal
}

func (s statusAPI) Status(context.Context) ([]remoteapi.Terminal, error) { return *s.ts, nil }
func (s statusAPI) Tasks(context.Context, string) ([]remoteapi.Task, error) {
	return []remoteapi.Task{{ID: "t1", Text: "fix it"}}, nil
}

func TestStatusScreenAndNotifications(t *testing.T) {
	ts := []remoteapi.Terminal{term("a", remoteapi.StatusActive, time.Now().Unix())}
	u := newTestApp(t, statusAPI{ts: &ts})
	var got []*fyne.Notification
	var mu sync.Mutex
	u.notify = func(n *fyne.Notification) { mu.Lock(); got = append(got, n); mu.Unlock() }
	storePairing(u)
	u.start()
	waitScreen(t, u, ScreenComponents)

	u.showStatus()
	waitFor(t, func() bool { return len(lastStatus.rows) == 1 })
	if lastStatus.rows[0].Text != "fix it" {
		t.Fatalf("rows = %+v", lastStatus.rows)
	}
	mu.Lock()
	if len(got) != 0 {
		t.Fatalf("baseline poll notified: %v", got)
	}
	mu.Unlock()

	ts[0].State = remoteapi.StatusAttention
	u.pollNow()
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 })
	if got[0].Title != "alpha needs attention" || got[0].Content != "fix it" {
		t.Errorf("notification = %+v", got[0])
	}
	// Same state again: no repeat.
	u.pollNow()
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Errorf("repeat notification: %d", len(got))
	}
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

// gatedStatus answers Status calls in the order tests release them, so a test
// can make an older poll finish after a newer one.
type gatedStatus struct {
	fakeAPI
	calls chan chan []remoteapi.Terminal
}

func (g gatedStatus) Status(ctx context.Context) ([]remoteapi.Terminal, error) {
	c := make(chan []remoteapi.Terminal, 1)
	g.calls <- c
	return <-c, nil
}

func TestStalePollDoesNotRollBackBaseline(t *testing.T) {
	g := gatedStatus{calls: make(chan chan []remoteapi.Terminal, 2)}
	u := newTestApp(t, g)
	u.api = g
	var mu sync.Mutex
	var got []*fyne.Notification
	u.notify = func(n *fyne.Notification) { mu.Lock(); got = append(got, n); mu.Unlock() }
	u.lastState = map[string]string{}

	u.pollStatus(nil) // older poll
	older := <-g.calls
	u.pollStatus(nil) // newer poll
	newer := <-g.calls
	term := func(state string) []remoteapi.Terminal {
		return []remoteapi.Terminal{{ComponentID: "c1", Session: "s1", State: state}}
	}
	newer <- term(remoteapi.StatusAttention)
	time.Sleep(100 * time.Millisecond)
	older <- term(remoteapi.StatusRunning) // stale answer arrives last
	time.Sleep(100 * time.Millisecond)
	u.pollStatus(nil)
	third := <-g.calls
	third <- term(remoteapi.StatusAttention)
	time.Sleep(100 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 {
		t.Errorf("notifications = %d, want 1 (a stale poll must not reset the baseline)", len(got))
	}
}
