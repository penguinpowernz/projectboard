package main

import (
	"encoding/json"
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
