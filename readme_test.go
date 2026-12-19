package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"fyne.io/fyne/v2/widget"
)

func TestReadReadme(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := readReadme(dir); !os.IsNotExist(err) {
		t.Fatalf("empty folder: err %v, want not exist", err)
	}
	// A FIFO named README.md is skipped rather than blocking.
	if err := syscall.Mkfifo(filepath.Join(dir, "README.md"), 0o600); err == nil {
		if _, _, err := readReadme(dir); !os.IsNotExist(err) {
			t.Fatalf("fifo: err %v, want not exist", err)
		}
		os.Remove(filepath.Join(dir, "README.md"))
	}
	os.WriteFile(filepath.Join(dir, "readme.md"), []byte("# Hi\n"), 0o600)
	md, cut, err := readReadme(dir)
	if err != nil || cut || md != "# Hi\n" {
		t.Fatalf("got %q %v %v", md, cut, err)
	}
	big := strings.Repeat("x", readmeMaxBytes+10)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte(big), 0o600)
	md, cut, err = readReadme(dir)
	if err != nil || !cut || len(md) != readmeMaxBytes {
		t.Fatalf("big: len %d cut %v err %v", len(md), cut, err)
	}
}

func TestReadmeImagesNotLoaded(t *testing.T) {
	raw := widget.NewRichTextFromMarkdown("![logo](https://example.com/t.png)")
	if _, ok := raw.Segments[0].(*widget.ImageSegment); !ok {
		t.Fatalf("markdown image parsed as %T, test needs updating", raw.Segments[0])
	}
	segs := readmeSegments("intro\n\n![logo](https://example.com/t.png)\n\n- ![x](/etc/passwd)\n", false, nil)
	walkSegments(segs, func(s widget.RichTextSegment) {
		if seg, ok := s.(*widget.ImageSegment); ok {
			t.Fatalf("image segment left in: %v", seg.Source)
		}
	})
}

func TestReadmeLinksFiltered(t *testing.T) {
	md := "[web](https://example.com/a)\n\n[f](file:///tmp/x.desktop) [v](vscode://open) [r](docs/a.md)\n\n- item [nested](file:///etc/passwd)\n"
	raw := widget.NewRichTextFromMarkdown(md)
	nraw := 0
	walkSegments(raw.Segments, func(s widget.RichTextSegment) {
		if _, ok := s.(*widget.HyperlinkSegment); ok {
			nraw++
		}
	})
	if nraw != 5 {
		t.Fatalf("markdown parsed with %d links, test needs updating", nraw)
	}
	var kept []string
	walkSegments(readmeSegments(md, false, nil), func(s widget.RichTextSegment) {
		if h, ok := s.(*widget.HyperlinkSegment); ok {
			kept = append(kept, h.URL.String())
		}
	})
	if len(kept) != 1 || kept[0] != "https://example.com/a" {
		t.Fatalf("surviving links = %v, want only the https one", kept)
	}
}
