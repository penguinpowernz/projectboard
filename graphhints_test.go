package main

import (
	"image/color"
	"strings"
	"testing"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestHintCodes(t *testing.T) {
	for _, n := range []int{0, 1, 36, 37, 500, 1296, 1297} {
		codes := hintCodes(n)
		if len(codes) != n {
			t.Fatalf("hintCodes(%d) gave %d codes", n, len(codes))
		}
		seen := map[string]bool{}
		for _, c := range codes {
			if seen[c] {
				t.Fatalf("hintCodes(%d): duplicate %q", n, c)
			}
			seen[c] = true
			if len(c) != len(codes[0]) {
				t.Fatalf("hintCodes(%d): mixed lengths %q and %q", n, codes[0], c)
			}
			for _, r := range c {
				if !strings.ContainsRune(hintAlphabet, r) {
					t.Fatalf("hintCodes(%d): %q has a key outside the alphabet", n, c)
				}
			}
		}
	}
	if got := hintCodes(36); got[0] != "a" || got[35] != "9" {
		t.Fatalf("single keys should run a..z then 0..9, got %q..%q", got[0], got[35])
	}
	if got := hintCodes(37); len(got[0]) != 2 {
		t.Fatalf("37 nodes need two-key codes, got %q", got[0])
	}
}

// Badges show plain keys in lowercase, as typed; a capital only ever
// appears marked with ⇧, meaning Shift.
func TestHintLabel(t *testing.T) {
	for code, want := range map[string]string{
		"a":  "a",
		"z9": "z9",
		"A":  "⇧A",
		"aB": "a⇧B",
	} {
		if got := hintLabel(code); got != want {
			t.Fatalf("hintLabel(%q) = %q, want %q", code, got, want)
		}
	}
	for _, c := range hintCodes(1297) {
		if l := hintLabel(c); l != c || strings.ToLower(l) != l {
			t.Fatalf("code %q is shown as %q; plain keys should show lowercase", c, l)
		}
	}
}

// Typed keys must match what the badges show: a shifted capital is not the
// lowercase key on the badge.
func TestHintRuneMatchesShownKeys(t *testing.T) {
	test.NewTempApp(t).Settings().SetTheme(theme.DefaultTheme())
	g := NewGraphView(nil)
	for i := 0; i < 40; i++ { // more than one key's worth, so codes are two keys
		n := &gnode{x: float32(i * 100), r: componentRadius, label: canvas.NewText("n", color.White)}
		n.w = newNodeWidget(g, n, canvas.NewCircle(color.White))
		g.nodes = append(g.nodes, n)
	}
	g.SetHints(true)
	for _, n := range g.nodes {
		if n.hintText == nil || n.hintText.Text != hintLabel(n.hintCode) || n.hintText.Text != strings.ToLower(n.hintText.Text) {
			t.Fatalf("badge %v for code %q should be the lowercase code", n.hintText, n.hintCode)
		}
	}
	g.hintRune('A')
	if g.hintBuf != "" {
		t.Fatalf("Shift+A should not count as a, buffer %q", g.hintBuf)
	}
	g.hintRune('a')
	if g.hintBuf != "a" {
		t.Fatalf("a should start a code, buffer %q", g.hintBuf)
	}
	g.hintRune('B')
	if g.hintBuf != "a" || !g.HintsShown() {
		t.Fatalf("Shift+B is no hint key and should not select ab, buffer %q", g.hintBuf)
	}
}
