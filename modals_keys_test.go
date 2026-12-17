package main

import "testing"

func TestActionKeysShift(t *testing.T) {
	var got string
	keys := map[rune]func(){}
	setKey(keys, keyAction{key: 't'}, func() { got = "t" })
	setKey(keys, keyAction{key: 'T'}, func() { got = "T" })
	setKey(keys, keyAction{key: 'f'}, func() { got = "f" })
	setKey(keys, keyAction{key: 'R', disabled: true}, func() { got = "R" })
	setKey(keys, keyAction{key: 'r'}, func() { got = "r" })

	for _, c := range []struct {
		in   rune
		want string
	}{{'t', "t"}, {'T', "T"}, {'f', "f"}, {'F', "f"}, {'r', "r"}, {'R', ""}, {'x', ""}} {
		got = ""
		if f := lookupKey(keys, c.in); f != nil {
			f()
		}
		if got != c.want {
			t.Errorf("key %q ran %q, want %q", c.in, got, c.want)
		}
	}
	if l := keyLabel('t'); l != "T" {
		t.Errorf("keyLabel('t') = %q", l)
	}
	if l := keyLabel('T'); l != "⇧T" {
		t.Errorf("keyLabel('T') = %q", l)
	}
}
