package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func taskTexts(p *SoWPhase) []string {
	var out []string
	for _, t := range p.Tasks {
		out = append(out, t.Text)
	}
	return out
}

func TestParseSoW(t *testing.T) {
	s, err := parseSoW([]byte(`{
		"description": "  Build it  ",
		"phases": [
			{"name": "One", "description": "first", "tasks": ["a", {"text": "b", "ignored": true}, "  ", {"title": "c", "description": "why"}, {"name": "d"}, {}]},
			{"title": "Two", "tasks": []},
			{"tasks": ["e"]}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Description != "Build it" || len(s.Phases) != 3 {
		t.Fatalf("got %+v", s)
	}
	if got := taskTexts(s.Phases[0]); !reflect.DeepEqual(got, []string{"a", "b", "c", "d"}) {
		t.Fatalf("tasks %v", got)
	}
	if !s.Phases[0].Tasks[1].Ignored || s.Phases[0].Tasks[0].Ignored {
		t.Fatal("ignored flag not read")
	}
	if s.Phases[0].Tasks[2].Description != "why" || s.Phases[0].Description != "first" {
		t.Fatal("descriptions not read")
	}
	if s.Phases[1].Name != "Two" || s.Phases[2].Name != "Phase 3" {
		t.Fatalf("names %q %q", s.Phases[1].Name, s.Phases[2].Name)
	}
	total, ignored := s.taskCount()
	if total != 5 || ignored != 1 {
		t.Fatalf("counts %d %d", total, ignored)
	}
	ids := map[string]bool{}
	for _, p := range s.Phases {
		ids[p.ID] = true
		for _, tk := range p.Tasks {
			ids[tk.ID] = true
		}
	}
	if len(ids) != 3+5 || ids[""] {
		t.Fatalf("ids not unique and set: %v", ids)
	}
}

func TestParseSoWIgnoresPastedIDs(t *testing.T) {
	s, err := parseSoW([]byte(`{"phases":[{"id":"x","name":"n","tasks":[{"id":"x","text":"t"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Phases[0].ID == "x" || s.Phases[0].Tasks[0].ID == "x" {
		t.Fatal("pasted id kept")
	}
}

func TestParseSoWErrors(t *testing.T) {
	big := `{"description":"` + strings.Repeat("x", sowMaxJSONBytes) + `"}`
	manyPhases := `{"phases":[` + strings.Repeat(`{"name":"p"},`, sowMaxPhases) + `{"name":"p"}]}`
	manyTasks := `{"phases":[{"tasks":[` + strings.Repeat(`"t",`, sowMaxTasks) + `"t"]}]}`
	for name, in := range map[string]string{
		"empty":       "  ",
		"not json":    "phases: 1",
		"array":       `[1,2]`,
		"trailing":    `{"description":"a"} {"description":"b"}`,
		"junk after":  `{"description":"a"} x`,
		"nothing":     `{}`,
		"blank":       `{"description":"  ","phases":[]}`,
		"bad phases":  `{"phases":"one"}`,
		"bad task":    `{"phases":[{"tasks":[5]}]}`,
		"bad ignored": `{"phases":[{"tasks":[{"text":"a","ignored":"yes"}]}]}`,
		"too big":     big,
		"phases":      manyPhases,
		"tasks":       manyTasks,
	} {
		if s, err := parseSoW([]byte(in)); err == nil {
			t.Errorf("%s: no error, got %+v", name, s)
		}
	}
	// A description alone is a statement of work.
	if _, err := parseSoW([]byte(`{"description":"just words"}`)); err != nil {
		t.Errorf("description only: %v", err)
	}
}

func TestParseSoWClipsText(t *testing.T) {
	s, err := parseSoW([]byte(`{"description":"` + strings.Repeat("é", sowMaxText+50) + `"}`))
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(s.Description)); n != sowMaxText {
		t.Fatalf("description is %d runes", n)
	}
}

func TestSoWJSONRoundTrip(t *testing.T) {
	s := &SoW{Description: "d"}
	p := s.AddPhase("One")
	p.Description = "pd"
	p.AddTask("a").Ignored = true
	p.AddTask("b").Description = "bd"
	s.AddPhase("Empty")
	back, err := parseSoW([]byte(s.JSON()))
	if err != nil {
		t.Fatal(err)
	}
	if back.Description != "d" || len(back.Phases) != 2 || back.Phases[0].Description != "pd" {
		t.Fatalf("round trip: %s", s.JSON())
	}
	if got := back.Phases[0].Tasks; len(got) != 2 || !got[0].Ignored || got[1].Description != "bd" {
		t.Fatalf("tasks lost: %+v", got)
	}
	if !json.Valid([]byte((&SoW{}).JSON())) {
		t.Fatal("empty SoW's JSON isn't valid")
	}
}

func TestSoWMoveTask(t *testing.T) {
	build := func() (*SoW, *SoWPhase, *SoWPhase) {
		s := &SoW{}
		a, b := s.AddPhase("A"), s.AddPhase("B")
		for _, x := range []string{"a1", "a2", "a3"} {
			a.AddTask(x)
		}
		b.AddTask("b1")
		return s, a, b
	}
	id := func(p *SoWPhase, i int) string { return p.Tasks[i].ID }

	// To another phase, at the start, middle and end.
	for at, want := range map[int][]string{0: {"a2", "b1"}, 1: {"b1", "a2"}, 2: {"b1", "a2"}, 9: {"b1", "a2"}, -3: {"a2", "b1"}} {
		s, a, b := build()
		if !s.MoveTask(id(a, 1), b.ID, at) {
			t.Fatalf("at %d: not moved", at)
		}
		if got := taskTexts(b); !reflect.DeepEqual(got, want) {
			t.Errorf("at %d: B has %v, want %v", at, got, want)
		}
		if got := taskTexts(a); !reflect.DeepEqual(got, []string{"a1", "a3"}) {
			t.Errorf("at %d: A has %v", at, got)
		}
	}

	// Into an empty phase.
	s, a, _ := build()
	c := s.AddPhase("C")
	s.MoveTask(id(a, 0), c.ID, 0)
	if got := taskTexts(c); !reflect.DeepEqual(got, []string{"a1"}) {
		t.Errorf("C has %v", got)
	}

	// Within a phase the index is among the others.
	for at, want := range map[int][]string{0: {"a1", "a2", "a3"}, 1: {"a2", "a1", "a3"}, 2: {"a2", "a3", "a1"}, 9: {"a2", "a3", "a1"}} {
		s, a, _ := build()
		first := id(a, 0)
		moved := s.MoveTask(first, a.ID, at)
		if moved != (at != 0) {
			t.Errorf("within, at %d: moved = %v", at, moved)
		}
		if got := taskTexts(a); !reflect.DeepEqual(got, want) {
			t.Errorf("within, at %d: %v, want %v", at, got, want)
		}
	}

	// Nothing to move.
	s, a, b := build()
	if s.MoveTask("nope", b.ID, 0) || s.MoveTask(id(a, 0), "nope", 0) {
		t.Error("moved a missing task or to a missing phase")
	}
	if len(a.Tasks) != 3 || len(b.Tasks) != 1 {
		t.Error("a failed move changed the phases")
	}
	// Ignoring is kept by a move.
	a.Tasks[0].Ignored = true
	s.MoveTask(id(a, 0), b.ID, 0)
	if !b.Tasks[0].Ignored {
		t.Error("move lost the ignored flag")
	}
}

func TestSoWPhaseEdits(t *testing.T) {
	s := &SoW{}
	a, b, c := s.AddPhase("A"), s.AddPhase(" "), s.AddPhase("C")
	if b.Name != "Phase 2" {
		t.Fatalf("blank name became %q", b.Name)
	}
	if s.MovePhase(a.ID, -1) || s.MovePhase(c.ID, 1) || s.MovePhase("x", 1) {
		t.Fatal("moved past the ends")
	}
	if !s.MovePhase(a.ID, 1) || s.Phases[0] != b || s.Phases[1] != a {
		t.Fatal("A not moved down")
	}
	if a.AddTask("  ") != nil || len(a.Tasks) != 0 {
		t.Fatal("blank task added")
	}
	tk := a.AddTask("x")
	s.RemoveTask("nope")
	s.RemoveTask(tk.ID)
	if len(a.Tasks) != 0 {
		t.Fatal("task not removed")
	}
	s.RemovePhase(b.ID)
	if len(s.Phases) != 2 || s.Phase(b.ID) != nil || s.Phase(a.ID) != a {
		t.Fatal("phase not removed")
	}
	var nilSoW *SoW
	if !nilSoW.empty() || nilSoW.Phase("x") != nil {
		t.Fatal("nil SoW misbehaves")
	}
	if total, _ := nilSoW.taskCount(); total != 0 {
		t.Fatal("nil SoW has tasks")
	}
}

// TestSoWNormalize checks that a hand-edited board with missing or repeated
// ids and null entries loads as a usable statement of work.
func TestSoWNormalize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	b := &Board{path: path, Components: []*Component{{ID: "c1", Path: "/tmp"}}}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	raw := `{"components":[{"id":"c1","path":"/tmp"}],"contexts":{"c:c1":{"sow":{"phases":[
		null,
		{"id":"p","name":"A","tasks":[{"id":"t","text":"1"},null,{"id":"t","text":"2"},{"text":"3"}]},
		{"id":"p","name":"B"}]}},
		"c:gone":{"sow":{"description":"orphan"}}}}`
	writeFile(t, path, []byte(raw), 0o600)
	b, err := loadBoard(path)
	if err != nil {
		t.Fatal(err)
	}
	s := b.ContextFor("c:c1").SoWs[0]
	if len(s.Phases) != 2 || len(s.Phases[0].Tasks) != 3 {
		t.Fatalf("not cleaned: %s", s.JSON())
	}
	seen := map[string]bool{}
	for _, p := range s.Phases {
		for _, id := range append([]string{p.ID}, func() (ids []string) {
			for _, tk := range p.Tasks {
				ids = append(ids, tk.ID)
			}
			return
		}()...) {
			if id == "" || seen[id] {
				t.Fatalf("id %q empty or repeated", id)
			}
			seen[id] = true
		}
	}
	if b.ContextFor("c:gone") != nil {
		t.Fatal("orphan context kept")
	}
}

// TestSoWPersists checks the statements of work are saved with the board,
// and that a context holding nothing else but none is pruned.
func TestSoWPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	b := &Board{path: path, Components: []*Component{{ID: "c1", Path: "/tmp"}}}
	ctx := b.EnsureContext("c:c1")
	s, err := ctx.AddSoW("First")
	if err != nil {
		t.Fatal(err)
	}
	s.Description = "d"
	s.AddPhase("P").AddTask("t").Ignored = true
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	back, err := loadBoard(path)
	if err != nil {
		t.Fatal(err)
	}
	got := back.ContextFor("c:c1")
	if got == nil || len(got.SoWs) != 1 || !reflect.DeepEqual(got.SoWs[0], s) || got.SoW != nil {
		t.Fatalf("not saved: %+v", got)
	}
	// Named but empty is still worth keeping.
	if _, err := got.AddSoW("Second"); err != nil {
		t.Fatal(err)
	}
	back.PruneContexts()
	if back.ContextFor("c:c1") == nil {
		t.Fatal("context with statements of work pruned")
	}
	got.RemoveSoW(got.SoWs[0].ID)
	got.RemoveSoW(got.SoWs[0].ID)
	back.PruneContexts()
	if back.ContextFor("c:c1") != nil {
		t.Fatal("context with no statements of work kept")
	}
}

// TestSoWsMigrate checks the single statement of work an older board has
// becomes the first of several, named, and is not saved in the old place.
func TestSoWsMigrate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	raw := `{"components":[{"id":"c1","path":"/tmp"}],"contexts":{
		"c:c1":{"sow":{"description":"old","phases":[{"id":"p","name":"One"}]}}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := loadBoard(path)
	if err != nil {
		t.Fatal(err)
	}
	c := b.ContextFor("c:c1")
	if c == nil || c.SoW != nil || len(c.SoWs) != 1 {
		t.Fatalf("not migrated: %+v", c)
	}
	if s := c.SoWs[0]; s.Name != sowDefaultName || s.ID == "" || s.Description != "old" || len(s.Phases) != 1 {
		t.Fatalf("migrated SoW: %+v", s)
	}
	if err := b.Save(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), `"sow":`) || !strings.Contains(string(data), `"sows":`) {
		t.Fatalf("saved in the old place: %s", data)
	}

	// An empty old one isn't worth a statement of work.
	if err := os.WriteFile(path, []byte(`{"components":[{"id":"c1","path":"/tmp"}],"contexts":{"c:c1":{"sow":{}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err = loadBoard(path); err != nil || b.ContextFor("c:c1") != nil {
		t.Fatalf("empty old SoW kept: %v %+v", err, b.ContextFor("c:c1"))
	}
}

// TestSoWsDamaged checks that nil entries, blank names and repeated ids in
// a hand-edited board are repaired.
func TestSoWsDamaged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.json")
	raw := `{"components":[{"id":"c1","path":"/tmp"}],"contexts":{"c:c1":{"sows":[
		null,{"id":"x","name":"  A\n  b "},{"id":"x","name":""},{"name":"` + strings.Repeat("n", 500) + `"}]}}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := loadBoard(path)
	if err != nil {
		t.Fatal(err)
	}
	all := b.ContextFor("c:c1").SoWs
	if len(all) != 3 {
		t.Fatalf("%d SoWs, want 3", len(all))
	}
	ids := map[string]bool{}
	for _, s := range all {
		if s.ID == "" || ids[s.ID] {
			t.Fatalf("id %q missing or repeated", s.ID)
		}
		ids[s.ID] = true
	}
	if all[0].Name != "A b" || all[1].Name != sowDefaultName || len([]rune(all[2].Name)) != sowMaxName {
		t.Fatalf("names %q %q %d runes", all[0].Name, all[1].Name, len([]rune(all[2].Name)))
	}
}

// TestSoWNames checks adding statements of work: a name is required and
// tidied, and there is a limit.
func TestSoWNames(t *testing.T) {
	c := &Context{}
	for _, bad := range []string{"", "   ", "\n\t"} {
		if _, err := c.AddSoW(bad); err == nil {
			t.Errorf("AddSoW(%q) worked", bad)
		}
	}
	s, err := c.AddSoW("  Launch \n plan  ")
	if err != nil || s.Name != "Launch plan" || s.ID == "" || s.Used == 0 {
		t.Fatalf("AddSoW: %+v %v", s, err)
	}
	if c.FindSoW(s.ID) != s || c.FindSoW("nope") != nil {
		t.Fatal("FindSoW")
	}
	var nilCtx *Context
	if nilCtx.FindSoW("x") != nil || nilCtx.RecentSoWs(3) != nil {
		t.Fatal("nil context misbehaves")
	}
	nilCtx.RemoveSoW("x")
	for len(c.SoWs) < sowMaxPerComp {
		if _, err := c.AddSoW("n"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.AddSoW("one too many"); err == nil {
		t.Fatal("no limit on statements of work")
	}
}

// TestRecentSoWs checks the most recently used come first, the later added
// first among those used at the same time, and that n limits them.
func TestRecentSoWs(t *testing.T) {
	c := &Context{}
	names := func(n int) []string {
		var out []string
		for _, s := range c.RecentSoWs(n) {
			out = append(out, s.Name)
		}
		return out
	}
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		s, _ := c.AddSoW(n)
		s.Used = 100 // all at once
	}
	if got := names(3); !reflect.DeepEqual(got, []string{"e", "d", "c"}) {
		t.Fatalf("ties: %v", got)
	}
	c.SoWs[0].Used = 200 // a, used last
	c.SoWs[2].Used = 150 // c
	if got := names(3); !reflect.DeepEqual(got, []string{"a", "c", "e"}) {
		t.Fatalf("by use: %v", got)
	}
	if got := names(99); len(got) != 5 {
		t.Fatalf("n beyond the count: %v", got)
	}
	if got := names(0); got != nil {
		t.Fatalf("n=0: %v", got)
	}
	if order := c.SoWs[0].Name + c.SoWs[1].Name; order != "ab" {
		t.Fatalf("RecentSoWs reordered the context's own list: %s", order)
	}
}

func TestSoWDropSlot(t *testing.T) {
	centers := []float32{10, 30, 50}
	for y, want := range map[float32]int{-5: 0, 10: 0, 11: 1, 40: 2, 51: 3, 999: 3} {
		if got := sowDropSlot(centers, y); got != want {
			t.Errorf("slot at %v = %d, want %d", y, got, want)
		}
	}
	if sowDropSlot(nil, 5) != 0 {
		t.Error("slot among no rows")
	}
}

// TestSoWAIPrompt checks the AI prompt carries an example the importer
// reads, and the limits it enforces.
func TestSoWAIPrompt(t *testing.T) {
	p := sowAIPrompt()
	if !strings.Contains(p, sowJSONExample) {
		t.Fatal("prompt lacks the example JSON")
	}
	s, err := parseSoW([]byte(sowJSONExample))
	if err != nil || len(s.Phases) != 1 || len(s.Phases[0].Tasks) != 2 {
		t.Fatalf("the prompt's example doesn't import: %v %+v", err, s)
	}
	for _, want := range []string{"100 phases", "2000 tasks", "4000 characters", `"ignored"`, `"text"`, `"phases"`} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(p, "%!") {
		t.Fatalf("bad format in prompt:\n%s", p)
	}
}

func TestSoWSetAllBatch(t *testing.T) {
	for _, on := range []bool{true, false} {
		s := &SoW{Phases: []*SoWPhase{{Batch: !on}, {Batch: on}, {Batch: !on}}}
		s.setAllBatch(on)
		for i, p := range s.Phases {
			if p.Batch != on {
				t.Fatalf("on=%v: phase %d Batch=%v", on, i, p.Batch)
			}
		}
	}
}
