package main

import (
	"fyne.io/fyne/v2/widget"
)

// linkPolicy says what to do with hyperlinks while sanitising.
type linkPolicy int

const (
	linksWebOnly linkPolicy = iota // keep http/https/mailto, others become text
	linksNone                      // every link becomes text
)

// sanitizeSegments replaces images with their alt text and, if
// keepWebLinks, turns every link that isn't http/https/mailto into text
// (with !keepWebLinks every link becomes text). It walks every container
// segment Fyne has: paragraphs, lists and tables.
func sanitizeSegments(segs []widget.RichTextSegment, keepWebLinks bool) []widget.RichTextSegment {
	if keepWebLinks {
		return sanitize(segs, linksWebOnly)
	}
	return sanitize(segs, linksNone)
}

func sanitize(segs []widget.RichTextSegment, links linkPolicy) []widget.RichTextSegment {
	for i, s := range segs {
		switch t := s.(type) {
		case *widget.ImageSegment:
			label := "[image]"
			if t.Title != "" {
				label = "[image: " + t.Title + "]"
			}
			segs[i] = &widget.TextSegment{Text: label, Style: widget.RichTextStyleEmphasis}
		case *widget.HyperlinkSegment:
			if links == linksNone || (links == linksWebOnly && (t.URL == nil || !safeLinkScheme(t.URL.Scheme))) {
				segs[i] = &widget.TextSegment{Text: t.Text, Style: widget.RichTextStyleInline}
			}
		case *widget.ParagraphSegment:
			t.Texts = sanitize(t.Texts, links)
		case *widget.ListSegment:
			t.Items = sanitize(t.Items, links)
		case *widget.TableSegment:
			for j := range t.Headers {
				t.Headers[j] = sanitize(t.Headers[j], links)
			}
			for r := range t.Rows {
				for c := range t.Rows[r] {
					t.Rows[r][c] = sanitize(t.Rows[r][c], links)
				}
			}
		case *widget.TextSegment, *widget.SeparatorSegment, *widget.CodeBlockSegment, *widget.CheckBoxSegment:
			// leaf segments with nothing to load or click
		default:
			// An unknown container (a future Fyne segment type) could hide
			// images or links: keep only its text.
			segs[i] = &widget.TextSegment{Text: s.Textual(), Style: widget.RichTextStyleInline}
		}
	}
	return segs
}

// setSafeMarkdown renders user-written markdown (the wiki) into rt without
// images, and with only web and mail links left clickable.
func setSafeMarkdown(rt *widget.RichText, md string) {
	rt.Segments = sanitizeSegments(widget.NewRichTextFromMarkdown(md).Segments, true)
	rt.Refresh()
}
