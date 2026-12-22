package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
)

func TestAppendPromptLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "prompts.log")
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := appendPromptLog(p, time.Now(), "comp", "claude", "line1\nline2"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	b, _ := os.ReadFile(p)
	if n := strings.Count(string(b), "component: comp | agent: claude"); n != 5 {
		t.Fatalf("entries = %d", n)
	}
	if !strings.Contains(string(b), "line1\nline2") {
		t.Fatal("prompt missing")
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestGatePrompt(t *testing.T) {
	ask := func(ok bool) func(string, func(bool)) {
		return func(_ string, a func(bool)) { a(ok); a(ok) }
	}
	run, den := 0, 0
	f := func() { run++ }
	g := func() { den++ }
	gatePrompt(false, "p", ask(false), f, g)
	if run != 1 || den != 0 {
		t.Fatal("guard off should run")
	}
	gatePrompt(true, "p", ask(true), f, g)
	if run != 2 {
		t.Fatal("allow should run once")
	}
	gatePrompt(true, "p", ask(false), f, g)
	if run != 2 || den != 1 {
		t.Fatal("deny should not run")
	}
}

func TestParsePromptLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "prompts.log")
	at := time.Now()
	appendPromptLog(p, at, "a", "claude", "first\n\nmulti")
	appendPromptLog(p, at, "b", "claude", "second")
	b, _ := os.ReadFile(p)
	es := parsePromptLog(string(b))
	if len(es) != 2 || es[0].Body != "first\n\nmulti" || es[1].Body != "second" ||
		!strings.Contains(es[1].Header, "component: b") {
		t.Fatalf("entries = %+v", es)
	}
	if len(parsePromptLog("")) != 0 {
		t.Fatal("empty log has entries")
	}
}

func TestPromptsPage(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	u := newUI(a, b)
	u.promptsPage.path = filepath.Join(t.TempDir(), "prompts.log")
	appendPromptLog(u.promptsPage.path, time.Now(), "a", "claude", "one")
	appendPromptLog(u.promptsPage.path, time.Now(), "b", "claude", "two")
	u.setView(viewPrompts)
	p := u.promptsPage
	if !p.pane.Visible() || u.cardsPane.Visible() {
		t.Fatal("prompts page not shown")
	}
	if n := len(p.rows.Objects); n != 2 {
		t.Fatalf("%d rows, want 2", n)
	}
	u.setView(viewCards)
	if p.pane.Visible() {
		t.Fatal("page still shown")
	}
}

// launchAgent must log to the fake prompts.log set up by TestMain (beside
// PROJECTBOARD_FILE), never to the user's real one.
func TestLaunchAgentUsesFakeLog(t *testing.T) {
	real, err := os.UserConfigDir()
	if err == nil && strings.HasPrefix(promptLogPath(), filepath.Join(real, "projectboard")) {
		t.Fatalf("prompt log %s is in the real config dir", promptLogPath())
	}
	a := test.NewApp()
	defer a.Quit()
	b := &Board{path: filepath.Join(t.TempDir(), "board.json")}
	u := newUI(a, b)
	t.Setenv("PROJECTBOARD_FILE", filepath.Join(t.TempDir(), "board.json"))
	ran := false
	u.launchAgent(&Component{Name: "c", Path: "/x"}, "do the thing", func() { ran = true }, nil)
	if !ran {
		t.Fatal("agent not run")
	}
	got, err := os.ReadFile(promptLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "component: c (/x)") || !strings.Contains(string(got), "do the thing") {
		t.Fatalf("log = %q", got)
	}
}
