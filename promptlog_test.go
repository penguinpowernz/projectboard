package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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
