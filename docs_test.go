package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func writeDocFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func docRels(docs []docFile) []string {
	var out []string
	for _, d := range docs {
		out = append(out, d.Rel)
	}
	return out
}

// TestFindDocs checks which files the documents page lists: markdown and
// PDFs, not in hidden or dependency folders, symlinks only to regular
// files.
func TestFindDocs(t *testing.T) {
	root := t.TempDir()
	writeDocFile(t, filepath.Join(root, "README.md"), "# hi")
	writeDocFile(t, filepath.Join(root, "docs", "Guide.MARKDOWN"), "x")
	writeDocFile(t, filepath.Join(root, "docs", "deep", "spec.pdf"), "%PDF")
	writeDocFile(t, filepath.Join(root, "main.go"), "package main")
	writeDocFile(t, filepath.Join(root, ".git", "x.md"), "hidden")
	writeDocFile(t, filepath.Join(root, "vendor", "lib", "README.md"), "dep")
	writeDocFile(t, filepath.Join(root, "node_modules", "a", "README.md"), "dep")
	os.Symlink(filepath.Join(root, "README.md"), filepath.Join(root, "link.md"))
	os.Symlink("/dev/null", filepath.Join(root, "dev.md"))
	os.Symlink(filepath.Join(root, "docs"), filepath.Join(root, "docslink"))
	writeDocFile(t, filepath.Join(root, "run.sh"), "#!/bin/sh")
	os.Symlink(filepath.Join(root, "run.sh"), filepath.Join(root, "notes.md")) // not a document really

	docs, truncated, err := findDocs(root)
	if err != nil || truncated {
		t.Fatalf("err %v truncated %v", err, truncated)
	}
	sortDocs(docs, func(string) bool { return false })
	got := strings.Join(docRels(docs), " ")
	want := "link.md README.md docs/Guide.MARKDOWN docs/deep/spec.pdf"
	if got != want {
		t.Fatalf("found %q, want %q", got, want)
	}
	if docs[3].dir() != "docs/deep/" || docs[0].dir() != "./" || docs[3].name() != "spec.pdf" || !docs[3].isPDF() {
		t.Fatalf("bad name/dir: %+v", docs[3])
	}

	// A component folder that is a symlink is followed; paths stay under it.
	alias := filepath.Join(t.TempDir(), "alias")
	os.Symlink(root, alias)
	docs, _, err = findDocs(alias)
	if err != nil || len(docs) != 4 || !strings.HasPrefix(docs[0].Path, alias+"/") {
		t.Fatalf("via symlinked folder: %v %+v", err, docs)
	}

	if _, _, err := findDocs(filepath.Join(root, "README.md")); err == nil {
		t.Fatal("a file listed as a folder")
	}
	if _, _, err := findDocs(filepath.Join(root, "nope")); err == nil {
		t.Fatal("missing folder gave no error")
	}
}

// TestDocLinks checks that only web and mail links stay clickable.
func TestDocLinks(t *testing.T) {
	md := "[w](https://x.org) [f](file:///etc/passwd) [r](docs/a.md) [m](mailto:a@b.c)\n\n- [s](steam://run/1)\n"
	var links []string
	var walk func([]widget.RichTextSegment)
	walk = func(segs []widget.RichTextSegment) {
		for _, s := range segs {
			switch t := s.(type) {
			case *widget.HyperlinkSegment:
				links = append(links, t.URL.String())
			case *widget.ParagraphSegment:
				walk(t.Texts)
			case *widget.ListSegment:
				walk(t.Items)
			}
		}
	}
	walk(docSegments(md, false, nil))
	if got := strings.Join(links, " "); got != "https://x.org mailto:a@b.c" {
		t.Fatalf("clickable links %q", got)
	}
}

func TestSortDocsStarredFirst(t *testing.T) {
	docs := []docFile{{Path: "/r/a.md", Rel: "a.md"}, {Path: "/r/b.md", Rel: "b.md"}, {Path: "/r/z/c.md", Rel: "z/c.md"}}
	sortDocs(docs, func(p string) bool { return p == "/r/z/c.md" })
	if got := strings.Join(docRels(docs), " "); got != "z/c.md a.md b.md" {
		t.Fatalf("order %q", got)
	}
}

func TestDocIsNew(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		age  time.Duration
		want bool
	}{{time.Hour, true}, {23 * time.Hour, true}, {25 * time.Hour, false}, {-30 * time.Second, true}, {-time.Hour, false}} {
		if got := (docFile{ModTime: now.Add(-c.age)}).isNew(now); got != c.want {
			t.Errorf("age %v: new %v, want %v", c.age, got, c.want)
		}
	}
}

func TestReadDoc(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "big.md")
	writeDocFile(t, p, strings.Repeat("x", docsMaxBytes+5))
	md, cut, err := readDoc(p)
	if err != nil || !cut || len(md) != docsMaxBytes {
		t.Fatalf("len %d cut %v err %v", len(md), cut, err)
	}
	if _, _, err := readDoc(dir); err == nil {
		t.Fatal("read a folder")
	}
}

func TestClampDocZoom(t *testing.T) {
	for in, want := range map[float64]float64{0: docsZoomMin, 1.2: 1.2, 99: docsZoomMax} {
		if got := clampDocZoom(in); got != want {
			t.Errorf("clamp(%v) = %v, want %v", in, got, want)
		}
	}
}

// TestDocsPage drives the page: it opens over the board, Down picks the
// next document, f stars it to the top, Shift is needed for the text
// size, and Esc goes back.
func TestDocsPage(t *testing.T) {
	a := test.NewTempApp(t)
	root := t.TempDir()
	writeDocFile(t, filepath.Join(root, "a.md"), "# A")
	writeDocFile(t, filepath.Join(root, "b.md"), "# B")
	b := &Board{
		path:       filepath.Join(t.TempDir(), "board.json"),
		Components: []*Component{{ID: "c1", Name: "thing", Path: root}},
	}
	var u *ui
	on := func(f func()) { fyne.DoAndWait(f) } // as the app would: on the UI thread
	on(func() {
		u = newUI(a, b)
		u.showDocsPage(b.Components[0])
	})
	on(func() {
		if !u.docs.visible() || u.root.Visible() {
			t.Error("page not shown over the board")
		}
	})
	waitFor(t, func() (ok bool) {
		on(func() { ok = len(u.docs.docs) == 2 && u.docs.cur == 0 })
		return ok
	})

	on(func() {
		u.docs.typedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
		if u.docs.cur != 1 || u.docs.docs[1].Rel != "b.md" {
			t.Errorf("cur %d after Down", u.docs.cur)
		}
		u.docs.typedRune('f')
		if u.docs.docs[0].Rel != "b.md" || u.docs.cur != 0 {
			t.Errorf("starred doc not first: %v cur %d", docRels(u.docs.docs), u.docs.cur)
		}
		if got := a.Preferences().StringList(docsStarsPref); len(got) != 1 || got[0] != filepath.Join(root, "b.md") {
			t.Errorf("stars saved %v", got)
		}
		u.docs.typedRune('f')
		if len(a.Preferences().StringList(docsStarsPref)) != 0 {
			t.Error("unstar not saved")
		}

		zoom := u.docs.zoom
		u.docs.setZoom(zoom + docsZoomStep)
		if u.docs.zoom <= zoom {
			t.Error("zoom didn't grow")
		}

		u.docs.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
		if u.docs.visible() || !u.root.Visible() {
			t.Error("Esc didn't go back to the board")
		}
	})
}

// waitFor polls cond (the page loads off the UI thread).
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
