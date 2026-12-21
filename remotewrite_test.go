package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// writeFixture is a server over a fake board with component c1 holding an
// open task t1 and a done task t2.
func writeFixture(t *testing.T) (http.Handler, *fakeRemoteBoard) {
	t.Helper()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	b.Settings.RemoteAPI.Devices = []*RemoteDevice{{ID: "d1", TokenHash: remoteTokenHash("secret")}}
	r := newRemoteServer(&ui{board: b})
	f := &fakeRemoteBoard{snap: remoteSnapshot{
		Components: []remoteapi.Component{{ID: "c1", Name: "one"}},
		Tasks: map[string][]remoteapi.Task{"c1": {
			{ID: "t1", Text: "first"},
			{ID: "t2", Text: "second", Done: true, ClosedAt: 5},
		}},
	}}
	r.rboard = f
	return r.handler(), f
}

func doWrite(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer d1.secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeTask(t *testing.T, rec *httptest.ResponseRecorder) remoteapi.Task {
	t.Helper()
	var task remoteapi.Task
	if err := json.NewDecoder(rec.Body).Decode(&task); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return task
}

func TestRemoteAddTaskHandler(t *testing.T) {
	h, f := writeFixture(t)
	rec := doWrite(h, "POST", "/api/v1/components/c1/tasks", `{"text":"  brand new  "}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("code %d %s", rec.Code, rec.Body)
	}
	got := decodeTask(t, rec)
	if got.ID == "" || got.Text != "brand new" || got.Done || got.Status != remoteapi.StatusWaiting {
		t.Fatalf("got %+v", got)
	}
	if n := len(f.snap.Tasks["c1"]); n != 3 {
		t.Fatalf("%d tasks", n)
	}
}

func TestRemoteAddTaskErrors(t *testing.T) {
	h, _ := writeFixture(t)
	for _, c := range []struct {
		name, path, body string
		want             int
	}{
		{"unknown component", "/api/v1/components/zz/tasks", `{"text":"x"}`, 404},
		{"blank", "/api/v1/components/c1/tasks", `{"text":"   "}`, 400},
		{"missing text", "/api/v1/components/c1/tasks", `{}`, 400},
		{"duplicate", "/api/v1/components/c1/tasks", `{"text":" first "}`, 409},
		{"bad json", "/api/v1/components/c1/tasks", `{"text":`, 400},
		{"not json", "/api/v1/components/c1/tasks", `hello`, 400},
	} {
		if rec := doWrite(h, "POST", c.path, c.body); rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
}

func TestRemoteWriteBodyTooLarge(t *testing.T) {
	h, f := writeFixture(t)
	big := `{"text":"` + strings.Repeat("x", remoteMaxBody) + `"}`
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/components/c1/tasks"},
		{"PATCH", "/api/v1/components/c1/tasks/t1"},
	} {
		if rec := doWrite(h, c.method, c.path, big); rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: got %d, want 413", c.method, rec.Code)
		}
	}
	if len(f.snap.Tasks["c1"]) != 2 || f.snap.Tasks["c1"][0].Text != "first" {
		t.Fatalf("board changed: %+v", f.snap.Tasks["c1"])
	}
}

func TestRemoteWriteRequiresAuth(t *testing.T) {
	h, _ := writeFixture(t)
	req := httptest.NewRequest("POST", "/api/v1/components/c1/tasks", strings.NewReader(`{"text":"x"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestRemotePatchTaskHandler(t *testing.T) {
	h, f := writeFixture(t)
	const p = "/api/v1/components/c1/tasks/"

	rec := doWrite(h, "PATCH", p+"t1", `{"text":" renamed "}`)
	if rec.Code != 200 {
		t.Fatalf("code %d %s", rec.Code, rec.Body)
	}
	if got := decodeTask(t, rec); got.Text != "renamed" || got.Done || got.Status != remoteapi.StatusWaiting {
		t.Fatalf("got %+v", got)
	}

	rec = doWrite(h, "PATCH", p+"t1", `{"done":true}`)
	got := decodeTask(t, rec)
	if rec.Code != 200 || !got.Done || got.ClosedAt == 0 || got.Status != remoteapi.StatusDone || got.Text != "renamed" {
		t.Fatalf("done: %d %+v", rec.Code, got)
	}
	if f.snap.Tasks["c1"][0].ClosedAt == 0 {
		t.Fatal("ClosedAt not stored")
	}

	rec = doWrite(h, "PATCH", p+"t2", `{"done":false}`)
	got = decodeTask(t, rec)
	if rec.Code != 200 || got.Done || got.ClosedAt != 0 || got.Status != remoteapi.StatusWaiting {
		t.Fatalf("reopen: %d %+v", rec.Code, got)
	}

	// An empty patch changes nothing.
	rec = doWrite(h, "PATCH", p+"t2", `{}`)
	if got := decodeTask(t, rec); rec.Code != 200 || got.Text != "second" || got.Done {
		t.Fatalf("empty: %d %+v", rec.Code, got)
	}
}

func TestRemotePatchTaskErrors(t *testing.T) {
	h, f := writeFixture(t)
	for _, c := range []struct {
		name, path, body string
		want             int
	}{
		{"unknown component", "/api/v1/components/zz/tasks/t1", `{"done":true}`, 404},
		{"unknown task", "/api/v1/components/c1/tasks/zz", `{"done":true}`, 404},
		{"blank", "/api/v1/components/c1/tasks/t1", `{"text":" "}`, 400},
		{"duplicate", "/api/v1/components/c1/tasks/t1", `{"text":"second"}`, 409},
		{"bad json", "/api/v1/components/c1/tasks/t1", `{`, 400},
		{"wrong type", "/api/v1/components/c1/tasks/t1", `{"done":"yes"}`, 400},
	} {
		if rec := doWrite(h, "PATCH", c.path, c.body); rec.Code != c.want {
			t.Errorf("%s: got %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
	// Re-saving a task's own text is not a duplicate.
	if rec := doWrite(h, "PATCH", "/api/v1/components/c1/tasks/t1", `{"text":"first"}`); rec.Code != 200 {
		t.Errorf("same text: %d", rec.Code)
	}
	if f.snap.Tasks["c1"][0].Text != "first" || f.snap.Tasks["c1"][0].Done {
		t.Fatalf("failed patches changed the board: %+v", f.snap.Tasks["c1"][0])
	}
}

func TestRemoteDeleteTaskHandler(t *testing.T) {
	h, f := writeFixture(t)
	rec := doWrite(h, "DELETE", "/api/v1/components/c1/tasks/t1", "")
	if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Fatalf("code %d %q", rec.Code, rec.Body)
	}
	if got := f.snap.Tasks["c1"]; len(got) != 1 || got[0].ID != "t2" {
		t.Fatalf("tasks %+v", got)
	}
	if rec := doWrite(h, "DELETE", "/api/v1/components/c1/tasks/t1", ""); rec.Code != 404 {
		t.Errorf("again: %d", rec.Code)
	}
	if rec := doWrite(h, "DELETE", "/api/v1/components/zz/tasks/t2", ""); rec.Code != 404 {
		t.Errorf("unknown component: %d", rec.Code)
	}
}

// The real uiRemoteBoard against a real board.

func remoteAgentTasks(u *ui, comp string) []*ContextItem {
	var out []*ContextItem
	fyne.DoAndWait(func() { out = append(out, u.board.ContextFor("c:"+comp).AgentTasks...) })
	return out
}

func remoteFindTask(u *ui, comp, id string) *ContextItem {
	for _, it := range remoteAgentTasks(u, comp) {
		if it.ID == id {
			return it
		}
	}
	return nil
}

func TestRemoteUIAddTask(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	rb := u.remoteBoard()

	got, err := rb.AddTask("c1", "  from the phone ")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID == "" || got.Text != "from the phone" || got.Done || got.ClosedAt != 0 {
		t.Fatalf("got %+v", got)
	}
	it := remoteFindTask(u, "c1", got.ID)
	if it == nil || it.Text != "from the phone" {
		t.Fatalf("board task %+v", it)
	}
	if n := len(remoteAgentTasks(u, "c1")); n != 6 {
		t.Fatalf("%d tasks", n)
	}

	// c2 has no context yet; one is created.
	if _, err := rb.AddTask("c2", "first"); err != nil {
		t.Fatal(err)
	}
	if n := len(remoteAgentTasks(u, "c2")); n != 1 {
		t.Fatalf("c2 has %d tasks", n)
	}

	for _, c := range []struct {
		comp, text string
		want       error
	}{
		{"zz", "x", errNoComponent},
		{"c1", "   ", errBlankText},
		{"c1", " open one ", errDuplicate},
		{"c1", "old done", errDuplicate},
	} {
		if _, err := rb.AddTask(c.comp, c.text); err != c.want {
			t.Errorf("AddTask(%q, %q): %v, want %v", c.comp, c.text, err, c.want)
		}
	}
	if n := len(remoteAgentTasks(u, "c1")); n != 6 {
		t.Fatalf("failed adds changed the board: %d tasks", n)
	}
}

func TestRemoteUIEditTask(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	rb := u.remoteBoard()
	str := func(s string) *string { return &s }
	yes, no := true, false

	got, err := rb.EditTask("c1", "t2", str(" renamed "), nil)
	if err != nil || got.Text != "renamed" || got.Done {
		t.Fatalf("rename: %+v %v", got, err)
	}
	if it := remoteFindTask(u, "c1", "t2"); it.Text != "renamed" {
		t.Fatalf("board %+v", it)
	}

	got, err = rb.EditTask("c1", "t2", nil, &yes)
	if err != nil || !got.Done || got.ClosedAt == 0 {
		t.Fatalf("done: %+v %v", got, err)
	}
	if it := remoteFindTask(u, "c1", "t2"); !it.Done || it.ClosedAt == 0 || it.Text != "renamed" {
		t.Fatalf("board %+v", it)
	}
	closed := got.ClosedAt

	// Done again keeps the original close time.
	if got, _ = rb.EditTask("c1", "t2", nil, &yes); got.ClosedAt != closed {
		t.Fatalf("ClosedAt moved: %d -> %d", closed, got.ClosedAt)
	}

	got, err = rb.EditTask("c1", "t2", nil, &no)
	if err != nil || got.Done || got.ClosedAt != 0 {
		t.Fatalf("reopen: %+v %v", got, err)
	}
	if it := remoteFindTask(u, "c1", "t2"); it.Done || it.ClosedAt != 0 {
		t.Fatalf("board %+v", it)
	}

	// Reopening a task that was done in the fixture clears its ClosedAt.
	if got, _ = rb.EditTask("c1", "t1", nil, &no); got.Done || got.ClosedAt != 0 {
		t.Fatalf("t1: %+v", got)
	}

	// Own text is no duplicate.
	if _, err := rb.EditTask("c1", "t5", str("open two"), nil); err != nil {
		t.Fatalf("own text: %v", err)
	}
	for _, c := range []struct {
		comp, id string
		text     *string
		want     error
	}{
		{"zz", "t2", nil, errNoComponent},
		{"c1", "zz", nil, errNoTask},
		{"c1", "t2", str(" "), errBlankText},
		{"c1", "t2", str("open two"), errDuplicate},
	} {
		if _, err := rb.EditTask(c.comp, c.id, c.text, &yes); err != c.want {
			t.Errorf("EditTask(%q,%q): %v, want %v", c.comp, c.id, err, c.want)
		}
	}
	// Errors must not apply the done flag either.
	if it := remoteFindTask(u, "c1", "t2"); it.Done {
		t.Fatalf("failed edit applied done: %+v", it)
	}
}

func TestRemoteUIDeleteTask(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	rb := u.remoteBoard()

	if err := rb.DeleteTask("c1", "t2"); err != nil {
		t.Fatal(err)
	}
	if remoteFindTask(u, "c1", "t2") != nil {
		t.Fatal("task still on the board")
	}
	var ids []string
	for _, it := range remoteAgentTasks(u, "c1") {
		ids = append(ids, it.ID)
	}
	if strings.Join(ids, ",") != "t1,t3,t4,t5" {
		t.Fatalf("remaining %v", ids)
	}
	if err := rb.DeleteTask("c1", "t2"); err != errNoTask {
		t.Errorf("again: %v", err)
	}
	if err := rb.DeleteTask("zz", "t1"); err != errNoComponent {
		t.Errorf("unknown component: %v", err)
	}
	// c2 exists but has no context.
	if err := rb.DeleteTask("c2", "t1"); err != errNoTask {
		t.Errorf("empty component: %v", err)
	}
}

func TestRemoteUIWritesToast(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	rb := u.remoteBoard()
	// With no toaster, and with one.
	u.toast = nil
	if _, err := rb.AddTask("c1", "no toaster"); err != nil {
		t.Fatal(err)
	}
	fyne.DoAndWait(func() { u.toast = newToaster() })
	got, err := rb.AddTask("c1", "with toaster")
	if err != nil {
		t.Fatal(err)
	}
	if err := rb.DeleteTask("c1", got.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteUIWriteFromOtherGoroutine(t *testing.T) {
	u, _, _ := remoteTestUI(t)
	rb := u.remoteBoard()
	done := make(chan error)
	go func() {
		got, err := rb.AddTask("c1", "bg")
		if err == nil {
			_, err = rb.EditTask("c1", got.ID, nil, new(bool))
		}
		if err == nil {
			err = rb.DeleteTask("c1", got.ID)
		}
		done <- err
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// fakeTmux swaps runTmux and listTmuxSessions for recorders.
func fakeTmux(t *testing.T, sessions ...string) *[][]string {
	t.Helper()
	var calls [][]string
	oldRun, oldList := runTmux, listTmuxSessions
	runTmux = func(args ...string) error { calls = append(calls, args); return nil }
	listTmuxSessions = func() []string { return sessions }
	t.Cleanup(func() { runTmux, listTmuxSessions = oldRun, oldList })
	return &calls
}

func TestRemoteStartHandlers(t *testing.T) {
	h, f := writeFixture(t)
	rec := doWrite(h, "GET", "/api/v1/agent/options?component=c1&tasks=t1,t2", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"task_text":"t1+t2"`) {
		t.Fatalf("options %d %s", rec.Code, rec.Body)
	}
	if rec := doWrite(h, "GET", "/api/v1/agent/options?component=zz", ""); rec.Code != 404 {
		t.Errorf("unknown component: %d", rec.Code)
	}
	rec = doWrite(h, "POST", "/api/v1/components/c1/start", `{"task_ids":["t1"],"extras":{"review":true},"model":"opus"}`)
	if rec.Code != 200 || len(f.started) != 1 || !f.started[0].Extras.Review || f.started[0].Model != "opus" {
		t.Fatalf("start %d %s %+v", rec.Code, rec.Body, f.started)
	}
	if rec := doWrite(h, "POST", "/api/v1/components/c1/start", `{"task_ids":[]}`); rec.Code != 400 {
		t.Errorf("no tasks: %d", rec.Code)
	}
}

func TestRemoteUIStart(t *testing.T) {
	u, b, _ := remoteTestUI(t)
	dir := t.TempDir()
	b.Components[0].Path = dir
	b.Settings.AgentInOSTerminal = true // remote starts ignore it
	b.Settings.ExtraContext = "never touch prod"
	calls := fakeTmux(t, "pb-c1", "pb-c1_2")
	fyne.DoAndWait(func() { u.toast = newToaster() })
	rb := u.remoteBoard()

	// A model or effort the board doesn't offer is refused, nothing runs.
	for _, bad := range []remoteapi.StartRequest{
		{TaskIDs: []string{"t2"}, Model: "--dangerously-skip-permissions"},
		{TaskIDs: []string{"t2"}, Effort: "--x"},
	} {
		if _, err := rb.Start("c1", bad); !errors.Is(err, errBadChoice) {
			t.Errorf("Start(%+v) = %v, want errBadChoice", bad, err)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("tmux ran for a bad choice: %v", *calls)
	}

	// A task starting with "-" goes after "--"; extras and choice are kept.
	b.ContextFor("c:c1").AgentTasks[1].Text = "-fix the bug"
	res, err := rb.Start("c1", remoteapi.StartRequest{
		TaskIDs: []string{"t2"},
		Extras:  remoteapi.Extras{Review: true, Commit: true, Context: "see x"},
		Effort:  "high",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Session != "pb-c1_3" {
		t.Errorf("session %q", res.Session)
	}
	if !strings.Contains(res.Prompt, "-fix the bug") || !strings.Contains(res.Prompt, "see x") || !strings.Contains(res.Prompt, "never touch prod") {
		t.Errorf("prompt %q", res.Prompt)
	}
	if len(*calls) != 1 {
		t.Fatalf("tmux calls %v", *calls)
	}
	args := (*calls)[0]
	if got := strings.Join(args[:6], " "); got != "new-session -d -s pb-c1_3 -c "+dir {
		t.Errorf("args %q", args)
	}
	joined := strings.Join(args, "\x00")
	if !strings.Contains(joined, "\x00--\x00") {
		t.Errorf("no -- before the command: %q", args)
	}
	var shell string
	for i, a := range args {
		if a == "--" {
			shell = args[i+1]
		}
	}
	if !strings.HasPrefix(shell, "'claude' ") || !strings.Contains(shell, " '--' '-fix the bug") {
		t.Errorf("shell %q", shell)
	}
	if !strings.HasSuffix(shell, shellJoin([]string{res.Prompt})) {
		t.Errorf("prompt not one quoted word: %q", shell)
	}
	if !strings.Contains(joined, "@pb_task\x00t2") || !strings.Contains(joined, "@pb_title\x00claude") {
		t.Errorf("tags: %q", args)
	}
	fyne.DoAndWait(func() {
		s := b.Settings
		if s.AgentSubagents || !s.AgentReview || !s.AgentCommit {
			t.Errorf("last choices %v %v %v", s.AgentSubagents, s.AgentReview, s.AgentCommit)
		}
		if l := u.taskTerms["t2"]; l.session != "pb-c1_3" || l.compID != "c1" {
			t.Errorf("link %+v", l)
		}
	})

	// Several tasks: one prompt, the session tagged with every ID.
	res, err = rb.Start("c1", remoteapi.StartRequest{TaskIDs: []string{"t2", "t5"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Prompt, "Do each of the following 2 tasks.") {
		t.Errorf("prompt %q", res.Prompt)
	}
	args = (*calls)[1]
	if !strings.Contains(strings.Join(args, "\x00"), "@pb_task\x00t2,t5") {
		t.Errorf("tags: %q", args)
	}
	fyne.DoAndWait(func() {
		for _, id := range []string{"t2", "t5"} {
			if u.taskTerms[id].session != res.Session {
				t.Errorf("task %s not linked: %+v", id, u.taskTerms[id])
			}
		}
	})

	// Errors start nothing.
	n := len(*calls)
	if _, err := rb.Start("zz", remoteapi.StartRequest{TaskIDs: []string{"t2"}}); err != errNoComponent {
		t.Errorf("component: %v", err)
	}
	if _, err := rb.Start("c1", remoteapi.StartRequest{TaskIDs: []string{"nope"}}); err != errNoTask {
		t.Errorf("task: %v", err)
	}
	if _, err := rb.Start("c1", remoteapi.StartRequest{TaskIDs: []string{"t4"}}); err != errEmptyTask {
		t.Errorf("blank: %v", err)
	}
	if len(*calls) != n {
		t.Errorf("tmux ran on error: %v", (*calls)[n:])
	}
}

func TestRemoteUIOptions(t *testing.T) {
	u, b, _ := remoteTestUI(t)
	b.Settings.AgentSubagents = true
	b.Settings.ExtraContext = "ctx"
	b.Settings.AgentLast = map[string]AgentChoice{"claude": {Effort: "low"}}
	b.ContextFor("c:c1").AgentTasks[1].Agent = &AgentChoice{Model: "opus", Effort: "max"}
	rb := u.remoteBoard()
	o, err := rb.Options("c1", []string{"t2", "t5"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Agent != "claude" || !o.Subagents || o.ExtraContext != "ctx" || !strings.HasPrefix(o.TaskText, "Do each") ||
		o.Choice != (remoteapi.Choice{Model: "opus", Effort: "max"}) || len(o.Efforts) == 0 {
		t.Errorf("%+v", o)
	}
	o, _ = rb.Options("c1", []string{"t5"})
	if o.TaskText != "open two" || o.Choice.Effort != "low" {
		t.Errorf("%+v", o)
	}
	if _, err := rb.Options("zz", nil); err != errNoComponent {
		t.Errorf("%v", err)
	}
}

func TestNextTabNumberWithoutSet(t *testing.T) {
	if n := nextTabNumber("ab", nil, nil); n != 1 {
		t.Errorf("got %d", n)
	}
	if n := nextTabNumber("ab", []int{1, 2}, []string{"pb-ab_5"}); n != 6 {
		t.Errorf("got %d", n)
	}
}
