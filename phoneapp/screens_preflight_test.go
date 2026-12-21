package main

import (
	"context"
	"strings"
	"sync"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

type startAPI struct {
	tasksAPI
	opts    remoteapi.Options
	release chan struct{}
	mu2     *sync.Mutex
	reqs    *[]remoteapi.StartRequest
}

func (a startAPI) Options(context.Context, string, []string) (remoteapi.Options, error) {
	return a.opts, nil
}
func (a startAPI) Start(_ context.Context, _ string, r remoteapi.StartRequest) (remoteapi.StartResult, error) {
	a.mu2.Lock()
	*a.reqs = append(*a.reqs, r)
	a.mu2.Unlock()
	<-a.release
	return remoteapi.StartResult{Session: "pb-c1-3"}, nil
}

func newPreflight(t *testing.T, o remoteapi.Options) (*App, *preflightScreen, startAPI) {
	t.Helper()
	api := startAPI{tasksAPI: newTasksAPI(tk("t1", "fix it", remoteapi.StatusWaiting, false)),
		opts: o, release: make(chan struct{}), mu2: &sync.Mutex{}, reqs: &[]remoteapi.StartRequest{}}
	u := newTestApp(t, api)
	u.api = api
	u.setRoot(ScreenComponents, "Components", widget.NewLabel("x"))
	u.showTasks(remoteapi.Component{ID: "c1", Name: "api"})
	u.showPreflight(remoteapi.Component{ID: "c1", Name: "api"}, []string{"t1"})
	s := lastPreflight
	eventually(t, "options", func() bool { return s.opts.TaskText != "" })
	return u, s, api
}

func TestPreflightPayloadFollowsBoxes(t *testing.T) {
	_, s, _ := newPreflight(t, remoteapi.Options{TaskText: "fix it", ExtraContext: "be kind"})
	if got, want := s.payload.Text, remoteapi.WithExtraContext(remoteapi.Prompt("fix it", remoteapi.Extras{}), "be kind"); got != want {
		t.Fatalf("payload = %q, want %q", got, want)
	}
	if strings.Contains(s.payload.Text, remoteapi.SubagentsText) {
		t.Fatal("subagents text present before ticking")
	}
	test.Tap(s.subagents)
	if !strings.Contains(s.payload.Text, remoteapi.SubagentsText) {
		t.Error("subagents text missing after tick")
	}
	test.Tap(s.review)
	if !strings.Contains(s.payload.Text, remoteapi.ReviewText) {
		t.Error("review text missing after tick")
	}
	test.Tap(s.commit)
	if !strings.Contains(s.payload.Text, "After that, commit all the changes") {
		t.Error("commit text missing after tick")
	}
	test.Tap(s.subagents)
	if strings.Contains(s.payload.Text, remoteapi.SubagentsText) {
		t.Error("subagents text still present after untick")
	}
	test.Type(s.ctx, "use go 1.22")
	if !strings.Contains(s.payload.Text, "use go 1.22") {
		t.Error("typed context missing from payload")
	}
	if s.payload.Text != s.Prompt() {
		t.Error("payload differs from Prompt()")
	}
}

func TestPreflightPresetsAndPickers(t *testing.T) {
	_, s, _ := newPreflight(t, remoteapi.Options{TaskText: "x", Subagents: true, Commit: true})
	if !s.subagents.Checked || s.review.Checked || !s.commit.Checked {
		t.Error("presets not applied")
	}
	if s.model != nil || s.effort != nil {
		t.Error("pickers shown with nothing to choose")
	}
	_, s, _ = newPreflight(t, remoteapi.Options{TaskText: "x",
		Models: []remoteapi.Model{{Label: "Default"}, {Label: "Opus", ID: "opus"}}})
	if s.model == nil || s.effort != nil {
		t.Error("want model select only")
	}
	_, s, _ = newPreflight(t, remoteapi.Options{TaskText: "x",
		Models:  []remoteapi.Model{{Label: "Opus", ID: "opus"}},
		Efforts: []string{"low", "high"}, Choice: remoteapi.Choice{Effort: "high"}})
	if s.model != nil || s.effort == nil || s.effortLbl.Text != "Effort: high" {
		t.Errorf("want effort slider only at high: %v", s.effortLbl)
	}
}

func TestPreflightStartDisabledWhileRunning(t *testing.T) {
	u, s, api := newPreflight(t, remoteapi.Options{TaskText: "fix it",
		Models:  []remoteapi.Model{{Label: "Default"}, {Label: "Opus", ID: "opus"}},
		Efforts: []string{"low", "high"}})
	if s.start.Disabled() {
		t.Fatal("Start should be enabled once loaded")
	}
	s.model.SetSelectedIndex(1)
	s.effort.SetValue(1)
	test.Tap(s.start)
	if !s.start.Disabled() {
		t.Error("Start should be disabled while the request runs")
	}
	test.Tap(s.start) // a second tap must not send again
	close(api.release)
	eventually(t, "request done", func() bool { return !s.running })
	api.mu2.Lock()
	defer api.mu2.Unlock()
	if len(*api.reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(*api.reqs))
	}
	r := (*api.reqs)[0]
	if r.Model != "opus" || r.Effort != "high" || len(r.TaskIDs) != 1 || r.TaskIDs[0] != "t1" {
		t.Errorf("request = %+v", r)
	}
	if len(u.pages) != 2 {
		t.Errorf("pages = %d, want back on Tasks (2)", len(u.pages))
	}
	if b := u.tasksScr.banner; !b.Visible() || b.Text != "Started in pb-c1-3" {
		t.Errorf("banner = %q visible %v", b.Text, b.Visible())
	}
}
