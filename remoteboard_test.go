package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// fakeRemoteBoard is an in-memory remoteBoard.
type fakeRemoteBoard struct {
	snap    remoteSnapshot
	nextID  int
	started []remoteapi.StartRequest
}

func (f *fakeRemoteBoard) Snapshot() remoteSnapshot { return f.snap }

// AddTask mirrors uiRemoteBoard.AddTask on the in-memory snapshot.
func (f *fakeRemoteBoard) AddTask(compID, text string) (remoteapi.Task, error) {
	if _, ok := f.snap.Component(compID); !ok {
		return remoteapi.Task{}, errNoComponent
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return remoteapi.Task{}, errBlankText
	}
	if f.textTaken(compID, text, "") {
		return remoteapi.Task{}, errDuplicate
	}
	if f.snap.Tasks == nil {
		f.snap.Tasks = map[string][]remoteapi.Task{}
	}
	f.nextID++
	t := remoteapi.Task{ID: fmt.Sprintf("n%d", f.nextID), Text: text}
	f.snap.Tasks[compID] = append(f.snap.Tasks[compID], t)
	return t, nil
}

// EditTask mirrors uiRemoteBoard.EditTask, including setDone's ClosedAt rules.
func (f *fakeRemoteBoard) EditTask(compID, taskID string, text *string, done *bool) (remoteapi.Task, error) {
	if _, ok := f.snap.Component(compID); !ok {
		return remoteapi.Task{}, errNoComponent
	}
	tasks := f.snap.Tasks[compID]
	for i := range tasks {
		if tasks[i].ID != taskID {
			continue
		}
		var nt string
		if text != nil {
			nt = strings.TrimSpace(*text)
			if nt == "" {
				return remoteapi.Task{}, errBlankText
			}
			if f.textTaken(compID, nt, taskID) {
				return remoteapi.Task{}, errDuplicate
			}
			tasks[i].Text = nt
		}
		if done != nil {
			if *done && !tasks[i].Done {
				tasks[i].ClosedAt = time.Now().Unix()
			}
			if !*done {
				tasks[i].ClosedAt = 0
			}
			tasks[i].Done = *done
		}
		return tasks[i], nil
	}
	return remoteapi.Task{}, errNoTask
}

// DeleteTask mirrors uiRemoteBoard.DeleteTask.
func (f *fakeRemoteBoard) DeleteTask(compID, taskID string) error {
	if _, ok := f.snap.Component(compID); !ok {
		return errNoComponent
	}
	tasks := f.snap.Tasks[compID]
	for i := range tasks {
		if tasks[i].ID == taskID {
			f.snap.Tasks[compID] = append(tasks[:i:i], tasks[i+1:]...)
			return nil
		}
	}
	return errNoTask
}

// Options and Start record what they were asked and answer with canned values.
func (f *fakeRemoteBoard) Options(compID string, taskIDs []string) (remoteapi.Options, error) {
	if _, ok := f.snap.Component(compID); !ok {
		return remoteapi.Options{}, errNoComponent
	}
	return remoteapi.Options{Agent: "claude", TaskText: strings.Join(taskIDs, "+")}, nil
}

func (f *fakeRemoteBoard) Start(compID string, req remoteapi.StartRequest) (remoteapi.StartResult, error) {
	if _, ok := f.snap.Component(compID); !ok {
		return remoteapi.StartResult{}, errNoComponent
	}
	if len(req.TaskIDs) == 0 {
		return remoteapi.StartResult{}, errNoTasks
	}
	f.started = append(f.started, req)
	return remoteapi.StartResult{Session: "pb-" + compID, Prompt: "p"}, nil
}

func (f *fakeRemoteBoard) textTaken(compID, text, skipID string) bool {
	for _, t := range f.snap.Tasks[compID] {
		if t.ID != skipID && strings.TrimSpace(t.Text) == text {
			return true
		}
	}
	return false
}

var _ remoteBoard = (*fakeRemoteBoard)(nil)

func TestRemoteFakeBoardOverHTTP(t *testing.T) {
	fake := &fakeRemoteBoard{snap: remoteSnapshot{
		Projects:   []remoteapi.Project{{ID: "p1", Name: "P", Colour: "#fff"}},
		Components: []remoteapi.Component{{ID: "c1", Name: "one", Open: 2}},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := fake.Snapshot()
		json.NewEncoder(w).Encode(remoteapi.Board{Projects: s.Projects, Components: s.Components})
	}))
	defer srv.Close()

	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got remoteapi.Board
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Projects, fake.snap.Projects) || !reflect.DeepEqual(got.Components, fake.snap.Components) {
		t.Fatalf("got %+v", got)
	}
}

// remoteTestUI builds a ui over a board with a project and two components.
func remoteTestUI(t *testing.T) (*ui, *Board, string) {
	t.Helper()
	test.NewTempApp(t)
	old := homeIndex.home
	homeIndex.home = "/home/tester"
	t.Cleanup(func() { homeIndex.home = old })

	b := &Board{
		path: filepath.Join(t.TempDir(), "board.json"),
		Projects: []*Project{
			{ID: "p1", Name: "Top", Color: "#112233"},
			{ID: "p2", Name: "Sub", Color: "#445566", ParentID: "p1"},
		},
		Components: []*Component{
			{ID: "c1", Name: "one", Path: "/home/tester/src/one", ProjectID: "p2"},
			{ID: "c2", Name: "two", Path: "/srv/two"},
		},
	}
	ctx := b.EnsureContext("c:c1")
	ctx.AgentTasks = []*ContextItem{
		{ID: "t1", Text: "old done", Done: true, ClosedAt: 10},
		{ID: "t2", Text: "open one"},
		{ID: "t3", Text: "new done", Done: true, ClosedAt: 20},
		{ID: "t4", Text: "   "},
		{ID: "t5", Text: "open two"},
	}
	var u *ui
	fyne.DoAndWait(func() { u = newUI(fyne.CurrentApp(), b) })
	return u, b, "/home/tester"
}

func remoteSnap(u *ui) remoteSnapshot {
	var s remoteSnapshot
	fyne.DoAndWait(func() { s = u.remoteSnapshot() })
	return s
}

func TestRemoteSnapshotProjects(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	got := remoteSnap(u).Projects
	want := []remoteapi.Project{
		{ID: "p1", Name: "Top", Colour: "#112233"},
		{ID: "p2", Name: "Sub", Colour: "#445566", Parent: "p1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestRemoteSnapshotComponents(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	s := remoteSnap(u)
	c1, ok := s.Component("c1")
	if !ok || c1.Path != "~/src/one" || c1.ProjectID != "p2" || c1.Name != "one" {
		t.Fatalf("c1 %+v %v", c1, ok)
	}
	if c1.Open != 2 {
		t.Fatalf("open %d, want 2 (done and blank excluded)", c1.Open)
	}
	c2, _ := s.Component("c2")
	if c2.Path != "/srv/two" || c2.Open != 0 {
		t.Fatalf("c2 %+v", c2)
	}
	if _, ok := s.Component("nope"); ok {
		t.Fatal("found a missing component")
	}
}

func TestRemoteSnapshotTasks(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	s := remoteSnap(u)
	want := []remoteapi.Task{
		{ID: "t2", Text: "open one"},
		{ID: "t5", Text: "open two"},
		{ID: "t3", Text: "new done", Done: true, ClosedAt: 20},
		{ID: "t1", Text: "old done", Done: true, ClosedAt: 10},
	}
	if got := s.Tasks["c1"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	for _, task := range s.Tasks["c1"] {
		if task.Status != "" {
			t.Fatalf("status %q, want empty", task.Status)
		}
	}
	got, present := s.Tasks["c2"]
	if !present || got == nil || len(got) != 0 {
		t.Fatalf("c2 tasks %#v, want empty non-nil", got)
	}
}

func TestRemoteSnapshotIsACopy(t *testing.T) {
	u, b, _ := remoteTestUI(t)
	s := remoteSnap(u)
	fyne.DoAndWait(func() {
		b.Projects[0].Name = "changed"
		b.Components[0].Name = "changed"
		b.Components[0].Path = "/elsewhere"
		b.ContextFor("c:c1").AgentTasks[1].Text = "changed"
		b.ContextFor("c:c1").AgentTasks[1].Done = true
	})
	if s.Projects[0].Name != "Top" {
		t.Fatalf("project %q", s.Projects[0].Name)
	}
	c1, _ := s.Component("c1")
	if c1.Name != "one" || c1.Path != "~/src/one" || c1.Open != 2 {
		t.Fatalf("component %+v", c1)
	}
	if s.Tasks["c1"][0].Text != "open one" || s.Tasks["c1"][0].Done {
		t.Fatalf("task %+v", s.Tasks["c1"][0])
	}
}

func TestRemoteSnapshotFromOtherGoroutine(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	rb := u.remoteBoard()
	done := make(chan remoteSnapshot)
	go func() { done <- rb.Snapshot() }()
	s := <-done
	if len(s.Projects) != 2 || len(s.Components) != 2 || len(s.Tasks["c1"]) != 4 {
		t.Fatalf("snapshot %+v", s)
	}
}

func TestRemoteSnapshotTaskTerms(t *testing.T) {
	s := remoteSnapshot{
		Components: []remoteapi.Component{{ID: "c1", Name: "one"}, {ID: "c2", Name: "two"}},
		Tabs:       []remoteTab{{CompID: "c2", Session: tmuxPrefix("c2"), Task: "t9"}},
	}
	panes := []tmuxPane{
		{Session: tmuxPrefix("c1") + "_2", Task: "t1,t2", Activity: 5},
		{Session: "unrelated", Task: "t3"},
	}
	links := taskTermsFrom(panes, s.componentsForTerms(), s.termTabs())
	want := map[string]taskTerm{
		"t1": {compID: "c1", session: tmuxPrefix("c1") + "_2"},
		"t2": {compID: "c1", session: tmuxPrefix("c1") + "_2"},
		"t9": {compID: "c2", session: tmuxPrefix("c2")},
	}
	if !reflect.DeepEqual(links, want) {
		t.Fatalf("links %+v", links)
	}
}
