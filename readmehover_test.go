package main

import "testing"

func TestReadmeBriefOf(t *testing.T) {
	cases := []struct{ name, md, title, para string }{
		{"basic", "# Foo\n\nFirst para\nstill first.\n\nSecond.\n", "Foo", "First para still first."},
		{"badges and comment", "<!-- x\ny -->\n# Foo\n\n[![ci](a)](b)\n![img](c)\n\nReal text.\n## Next\n", "Foo", "Real text."},
		{"fence skipped", "# T\n```\ncode\n```\nAfter.\n", "T", "After."},
		{"no heading", "Just text.\n\nMore.", "", "Just text."},
		{"heading only", "# Only\n", "Only", ""},
		{"empty", "", "", ""},
		{"heading ends para", "# A\ntext\n## B\nmore", "A", "text"},
	}
	for _, c := range cases {
		b := readmeBriefOf(c.md)
		if b.title != c.title || b.para != c.para {
			t.Errorf("%s: got %q / %q, want %q / %q", c.name, b.title, b.para, c.title, c.para)
		}
	}
}
