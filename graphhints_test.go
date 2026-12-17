package main

import (
	"strings"
	"testing"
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
