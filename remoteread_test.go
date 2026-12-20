package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

func TestRemoteTaskStatus(t *testing.T) {
	for _, c := range []struct {
		name         string
		done, inTerm bool
		hook, want   string
	}{
		{"done, no terminal", true, false, "", remoteapi.StatusDone},
		{"done, hook ignored without terminal", true, false, "attention", remoteapi.StatusDone},
		{"open, no terminal", false, false, "", remoteapi.StatusWaiting},
		{"open, no terminal, stale hook", false, false, "active", remoteapi.StatusWaiting},
		{"terminal, no hook", false, true, "", remoteapi.StatusRunning},
		{"terminal, unknown hook", false, true, "weird", remoteapi.StatusRunning},
		{"terminal, active", false, true, "active", remoteapi.StatusActive},
		{"terminal, done hook is idle", false, true, "done", remoteapi.StatusIdle},
		{"terminal, attention", false, true, "attention", remoteapi.StatusAttention},
		{"done but in terminal", true, true, "active", remoteapi.StatusActive},
	} {
		if got := remoteTaskStatus(c.done, c.inTerm, c.hook); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func rtask(id string, done bool) remoteapi.Task {
	return remoteapi.Task{ID: id, Text: id, Done: done}
}

func TestRemoteBoardFrom(t *testing.T) {
	snap := remoteSnapshot{
		Projects: []remoteapi.Project{{ID: "p2", Name: "Second"}, {ID: "p1", Name: "First", Parent: "p2"}},
		Components: []remoteapi.Component{
			{ID: "att", Name: "Att", Path: "~/att", Open: 4, Running: 99, Worst: "bogus"},
			{ID: "act", Name: "Act", Open: 2},
			{ID: "run", Name: "Run", Open: 1},
			{ID: "idl", Name: "Idl", Open: 2},
			{ID: "wai", Name: "Wai", Open: 1},
			{ID: "non", Name: "Non"},
			{ID: "dne", Name: "Dne"},
			{ID: "oth", Name: "Oth", Open: 1},
		},
		Tasks: map[string][]remoteapi.Task{
			"att": {rtask("a1", false), rtask("a2", false), rtask("a3", false), rtask("a4", false)},
			"act": {rtask("b1", false), rtask("b2", false)},
			"run": {rtask("c1", false)},
			"idl": {rtask("d1", false), rtask("d2", false)},
			"wai": {rtask("e1", false)},
			"dne": {rtask("f1", true), rtask("f2", true)},
			"oth": {rtask("g1", false)},
		},
	}
	panes := []tmuxPane{
		{Session: tabSession("att", 1), Task: "a1", State: "attention"},
		{Session: tabSession("att", 2), Task: "a2", State: "active"},
		{Session: tabSession("att", 3), Task: "a3", State: "done"},
		// a4 stays waiting.
		{Session: tabSession("act", 1), Task: "b1", State: "active"},
		// b2 waiting: active outranks waiting.
		{Session: tabSession("run", 1), Task: "c1"},
		{Session: tabSession("idl", 1), Task: "d1", State: "done"},
		// d2 waiting: idle outranks waiting.
		// e1 waiting only.
		// f1, f2 are done; a pane for a done task must not count.
		{Session: tabSession("dne", 1), Task: "f1", State: "attention"},
		// g1 belongs to "oth" but runs in the terminal of "run".
		{Session: tabSession("run", 2), Task: "g1", State: "attention"},
	}
	got := remoteBoardFrom(snap, panes)

	if !reflect.DeepEqual(got.Projects, snap.Projects) {
		t.Errorf("projects: got %v, want %v", got.Projects, snap.Projects)
	}
	want := map[string]struct {
		open, running int
		worst         string
	}{
		"att": {4, 3, remoteapi.StatusAttention},
		"act": {2, 1, remoteapi.StatusActive},
		"run": {1, 1, remoteapi.StatusRunning},
		"idl": {2, 1, remoteapi.StatusIdle},
		"wai": {1, 0, remoteapi.StatusWaiting},
		"non": {0, 0, ""},
		"dne": {0, 0, ""},
		"oth": {1, 0, remoteapi.StatusWaiting},
	}
	if len(got.Components) != len(snap.Components) {
		t.Fatalf("got %d components, want %d", len(got.Components), len(snap.Components))
	}
	for i, c := range got.Components {
		if c.ID != snap.Components[i].ID {
			t.Errorf("component %d: got %q, want %q (order)", i, c.ID, snap.Components[i].ID)
		}
		w := want[c.ID]
		if c.Open != w.open || c.Running != w.running || c.Worst != w.worst {
			t.Errorf("%s: open/running/worst = %d/%d/%q, want %d/%d/%q", c.ID, c.Open, c.Running, c.Worst, w.open, w.running, w.worst)
		}
	}
	if got.Components[0].Path != "~/att" {
		t.Errorf("path not passed through: %q", got.Components[0].Path)
	}
}

func TestRemoteBoardFromEmpty(t *testing.T) {
	b := remoteBoardFrom(remoteSnapshot{}, nil)
	if b.Projects == nil || b.Components == nil {
		t.Fatalf("want empty non-nil slices, got %#v", b)
	}
}

func TestRemoteBoardEndpoint(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1", TokenHash: remoteTokenHash("secret")}}
	r := newRemoteServer(&ui{board: b})
	r.rboard = &fakeRemoteBoard{snap: remoteSnapshot{
		Projects: []remoteapi.Project{{ID: "p1", Name: "Proj", Colour: "#fff"}},
		Components: []remoteapi.Component{
			{ID: "c1", Name: "Comp", Path: "~/src/comp", ProjectID: "p1", Open: 2},
		},
		Tasks: map[string][]remoteapi.Task{"c1": {rtask("t1", false), rtask("t2", false)}},
	}}
	r.panes = func() []tmuxPane {
		return []tmuxPane{{Session: tabSession("c1", 1), Task: "t1", State: "attention"}}
	}
	h := r.handler()

	do := func(auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/v1/board", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := do(""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	rec := do("Bearer d1.secret")
	if rec.Code != 200 {
		t.Fatalf("valid token: %d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type %q", ct)
	}
	var got remoteapi.Board
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := remoteapi.Board{
		Projects: []remoteapi.Project{{ID: "p1", Name: "Proj", Colour: "#fff"}},
		Components: []remoteapi.Component{
			{ID: "c1", Name: "Comp", Path: "~/src/comp", ProjectID: "p1", Open: 2, Running: 1, Worst: remoteapi.StatusAttention},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestRemoteTasksFrom(t *testing.T) {
	snap := remoteSnapshot{
		Components: []remoteapi.Component{{ID: "c1"}, {ID: "c2"}},
		Tasks: map[string][]remoteapi.Task{
			"c1": {rtask("t1", false), rtask("t2", false), rtask("t3", false), rtask("t4", true), rtask("t5", false)},
			"c2": {rtask("o1", false)},
		},
	}
	panes := []tmuxPane{
		{Session: tabSession("c1", 1), Task: "t1", State: "attention", Activity: 100},
		{Session: tabSession("c1", 2), Task: "t2", Activity: 200},
		{Session: tabSession("c1", 3), Task: "t3", State: "done", Activity: 300},
		// t5 belongs to c1 but runs in c2's terminal: waiting.
		{Session: tabSession("c2", 1), Task: "t5", State: "active", Activity: 400},
	}
	got, ok := remoteTasksFrom(snap, "c1", panes)
	if !ok {
		t.Fatal("c1 not found")
	}
	want := []remoteapi.Task{
		{ID: "t1", Text: "t1", Status: remoteapi.StatusAttention, Session: tabSession("c1", 1), Activity: 100},
		{ID: "t2", Text: "t2", Status: remoteapi.StatusRunning, Session: tabSession("c1", 2), Activity: 200},
		{ID: "t3", Text: "t3", Status: remoteapi.StatusIdle, Session: tabSession("c1", 3), Activity: 300},
		{ID: "t4", Text: "t4", Done: true, Status: remoteapi.StatusDone},
		{ID: "t5", Text: "t5", Status: remoteapi.StatusWaiting},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if _, ok := remoteTasksFrom(snap, "nope", panes); ok {
		t.Error("unknown component found")
	}
	if got, _ := remoteTasksFrom(remoteSnapshot{Components: []remoteapi.Component{{ID: "e"}}}, "e", nil); got == nil || len(got) != 0 {
		t.Errorf("empty component: want empty non-nil, got %#v", got)
	}
}

func TestRemoteTasksEndpoint(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1", TokenHash: remoteTokenHash("secret")}}
	r := newRemoteServer(&ui{board: b})
	r.rboard = &fakeRemoteBoard{snap: remoteSnapshot{
		Components: []remoteapi.Component{{ID: "c1"}},
		Tasks:      map[string][]remoteapi.Task{"c1": {rtask("t1", false), rtask("t2", true)}},
	}}
	r.panes = func() []tmuxPane {
		return []tmuxPane{{Session: tabSession("c1", 1), Task: "t1", State: "active", Activity: 7}}
	}
	h := r.handler()
	do := func(path, auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if rec := do("/api/v1/components/c1/tasks", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	if rec := do("/api/v1/components/nope/tasks", "Bearer d1.secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown component: %d", rec.Code)
	}
	rec := do("/api/v1/components/c1/tasks", "Bearer d1.secret")
	if rec.Code != 200 {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}
	var got []remoteapi.Task
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := []remoteapi.Task{
		{ID: "t1", Text: "t1", Status: remoteapi.StatusActive, Session: tabSession("c1", 1), Activity: 7},
		{ID: "t2", Text: "t2", Done: true, Status: remoteapi.StatusDone},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestRemoteStatusFrom(t *testing.T) {
	snap := remoteSnapshot{Components: []remoteapi.Component{{ID: "c1", Name: "One"}, {ID: "c2", Name: "Two"}}}
	panes := []tmuxPane{
		{Session: tabSession("c2", 1), Title: "other", Task: "x1", State: "active", Activity: 5},
		{Session: tabSession("c1", 2), Task: "t2, t3,t2", State: "done", Activity: 20},
		{Session: "unrelated", Task: "z"},
		{Session: tabSession("c1", 1), Title: "main", Activity: 10},
	}
	got := remoteStatusFrom(snap, panes)
	want := []remoteapi.Terminal{
		{ComponentID: "c1", ComponentName: "One", Session: tabSession("c1", 1), Title: "main", State: remoteapi.StatusRunning, Activity: 10},
		{ComponentID: "c1", ComponentName: "One", Session: tabSession("c1", 2), TaskIDs: []string{"t2", "t3"}, State: remoteapi.StatusIdle, Activity: 20},
		{ComponentID: "c2", ComponentName: "Two", Session: tabSession("c2", 1), Title: "other", TaskIDs: []string{"x1"}, State: remoteapi.StatusActive, Activity: 5},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got := remoteStatusFrom(snap, nil); got == nil || len(got) != 0 {
		t.Errorf("no panes: want empty non-nil, got %#v", got)
	}
}

func TestRemoteStatusEndpoint(t *testing.T) {
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1", TokenHash: remoteTokenHash("secret")}}
	r := newRemoteServer(&ui{board: b})
	r.rboard = &fakeRemoteBoard{snap: remoteSnapshot{Components: []remoteapi.Component{{ID: "c1", Name: "One"}}}}
	r.panes = func() []tmuxPane {
		return []tmuxPane{{Session: tabSession("c1", 1), Task: "t1", State: "attention", Activity: 7}}
	}
	h := r.handler()
	req := httptest.NewRequest("GET", "/api/v1/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", rec.Code)
	}
	req.Header.Set("Authorization", "Bearer d1.secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("valid: %d %s", rec.Code, rec.Body)
	}
	var got []remoteapi.Terminal
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := []remoteapi.Terminal{{ComponentID: "c1", ComponentName: "One", Session: tabSession("c1", 1), TaskIDs: []string{"t1"}, State: remoteapi.StatusAttention, Activity: 7}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// TestRemoteTasksFromStatusTable runs every row of the status table through
// canned tmux panes: waiting, done, running, active, idle and attention.
func TestRemoteTasksFromStatusTable(t *testing.T) {
	snap := remoteSnapshot{
		Components: []remoteapi.Component{{ID: "c1"}},
		Tasks: map[string][]remoteapi.Task{"c1": {
			rtask("waiting", false), rtask("done", true), rtask("running", false),
			rtask("active", false), rtask("idle", false), rtask("attention", false),
		}},
	}
	panes := []tmuxPane{
		{Session: tabSession("c1", 1), Task: "running"},
		{Session: tabSession("c1", 2), Task: "active", State: "active"},
		{Session: tabSession("c1", 3), Task: "idle", State: "done"},
		{Session: tabSession("c1", 4), Task: "attention", State: "attention"},
	}
	want := map[string]string{
		"waiting":   remoteapi.StatusWaiting,
		"done":      remoteapi.StatusDone,
		"running":   remoteapi.StatusRunning,
		"active":    remoteapi.StatusActive,
		"idle":      remoteapi.StatusIdle,
		"attention": remoteapi.StatusAttention,
	}
	got, _ := remoteTasksFrom(snap, "c1", panes)
	if len(got) != len(want) {
		t.Fatalf("got %d tasks", len(got))
	}
	for _, tk := range got {
		if tk.Status != want[tk.ID] {
			t.Errorf("%s: got %q, want %q", tk.ID, tk.Status, want[tk.ID])
		}
	}
}
