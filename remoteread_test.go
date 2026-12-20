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
