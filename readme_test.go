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
	var walk func([]widget.RichTextSegment)
	walk = func(ss []widget.RichTextSegment) {
		for _, s := range ss {
			switch seg := s.(type) {
			case *widget.ImageSegment:
				t.Fatalf("image segment left in: %v", seg.Source)
			case *widget.ParagraphSegment:
				walk(seg.Texts)
			case *widget.ListSegment:
				walk(seg.Items)
			}
		}
	}
	walk(segs)
}
