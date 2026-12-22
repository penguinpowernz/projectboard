package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"fyne.io/fyne/v2/theme"
)

// maxMakeTasks is how many Makefile targets the Make sub-menu offers.
const maxMakeTasks = 12

// makeTargetRe matches a rule line such as "build:" or "install: build",
// but not a variable assignment ("A := 1", "B ::= 2", "C:=3").
var makeTargetRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9_./+-]*)\s*:($|[^=]|:[^=])`)

// makeTargets lists the targets in the Makefile in dir, in file order:
// no pattern rules, special (dot) targets, variables or recipe lines.
func makeTargets(dir string) []string {
	var data []byte
	for _, n := range []string{"GNUmakefile", "makefile", "Makefile"} {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			data = b
			break
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '\t' || line[0] == ' ' || line[0] == '#' {
			continue
		}
		m := makeTargetRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		// "a b: dep" lists several targets; the regexp only matches the
		// single-name form, which is what the menu wants.
		if t := m[1]; !seen[t] && !strings.ContainsAny(t, "%$") {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// makePriority are the targets that go first, with the key each gets.
// deb, pkg and package share d (the first of them found wins).
var makePriority = []struct {
	key   rune
	names []string
}{
	{'a', []string{"all"}},
	{'r', []string{"release"}},
	{'b', []string{"build"}},
	{'c', []string{"clean"}},
	{'d', []string{"deb", "pkg", "package"}},
	{'p', []string{"push"}},
}

// makeMenuTargets picks at most max targets, the priority ones first (in
// makePriority order), each with its key; the rest follow in file order
// and take the first unused letter of their name.
func makeMenuTargets(targets []string, max int) (names []string, keys []rune) {
	has := map[string]bool{}
	for _, t := range targets {
		has[t] = true
	}
	used := map[rune]bool{}
	picked := map[string]bool{}
	for _, p := range makePriority {
		for _, n := range p.names {
			if has[n] {
				names, keys = append(names, n), append(keys, p.key)
				used[p.key], picked[n] = true, true
				break
			}
		}
	}
	for _, p := range makePriority {
		used[p.key] = true // keep these free for later Makefile edits
	}
	for _, t := range targets {
		if len(names) >= max {
			break
		}
		if picked[t] {
			continue
		}
		var k rune
		for _, r := range strings.ToLower(t + "abcdefghijklmnopqrstuvwxyz0123456789") {
			if (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') && !used[r] {
				k = r
				break
			}
		}
		if k == 0 {
			continue
		}
		used[k] = true
		names, keys = append(names, t), append(keys, k)
	}
	if len(names) > max {
		names, keys = names[:max], keys[:max]
	}
	return names, keys
}

// makeActions is the Make sub-menu for c: one entry per Makefile target,
// each running "make <target>" in c's folder in a new embedded terminal.
// It is empty when c has no Makefile targets.
func (u *ui) makeActions(c *Component) []keyAction {
	names, keys := makeMenuTargets(makeTargets(c.Path), maxMakeTasks)
	var acts []keyAction
	for i, n := range names {
		n := n
		acts = append(acts, keyAction{key: keys[i], label: "make " + n, short: n, icon: theme.MediaPlayIcon(),
			run: func() { u.OpenTerminalTab(c, "make "+n, "make", n) }})
	}
	return acts
}
