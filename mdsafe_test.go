package main

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/widget"
)

// walkSegments calls f on every segment, going into paragraphs, lists
// and table cells.
func walkSegments(segs []widget.RichTextSegment, f func(widget.RichTextSegment)) {
	for _, s := range segs {
		f(s)
		switch t := s.(type) {
		case *widget.ParagraphSegment:
			walkSegments(t.Texts, f)
		case *widget.ListSegment:
			walkSegments(t.Items, f)
		case *widget.TableSegment:
			for _, h := range t.Headers {
				walkSegments(h, f)
			}
			for _, row := range t.Rows {
				for _, cell := range row {
					walkSegments(cell, f)
				}
			}
		}
	}
}

const tableMD = "| ![h](https://example.invalid/h.png) | [hl](file:///etc/passwd) |\n|---|---|\n" +
	"| ![px](https://example.invalid/p.png) | [x](file:///etc/passwd) [ok](https://x.org) |\n" +
	"| [s](steam://run/1) | [r](docs/a.md) |\n"

func TestTablesSanitised(t *testing.T) {
	raw := widget.NewRichTextFromMarkdown(tableMD)
	if _, ok := raw.Segments[0].(*widget.TableSegment); !ok {
		t.Fatalf("table parsed as %T, test needs updating", raw.Segments[0])
	}
	cases := map[string][]widget.RichTextSegment{
		"readme": readmeSegments(tableMD, false, nil),
		"docs":   docSegments(tableMD, false, nil),
	}
	for name, segs := range cases {
		var links []string
		sawTable := false
		walkSegments(segs, func(s widget.RichTextSegment) {
			switch seg := s.(type) {
			case *widget.TableSegment:
				sawTable = true
			case *widget.ImageSegment:
				t.Errorf("%s: image left in a table: %v", name, seg.Source)
			case *widget.HyperlinkSegment:
				links = append(links, seg.URL.String())
			}
		})
		if !sawTable {
			t.Errorf("%s: table disappeared", name)
		}
		if name == "docs" {
			if got := strings.Join(links, " "); got != "https://x.org" {
				t.Errorf("docs: clickable links %q", got)
			}
		}
	}
}

func TestSanitizeSegmentsUnknownContainer(t *testing.T) {
	segs := sanitizeSegments([]widget.RichTextSegment{&unknownSeg{}}, true)
	ts, ok := segs[0].(*widget.TextSegment)
	if !ok || ts.Text != "hidden" {
		t.Fatalf("unknown segment became %T %v", segs[0], segs[0])
	}
}

type unknownSeg struct{ widget.TextSegment }

func (*unknownSeg) Textual() string { return "hidden" }
