package main

import (
	"image/color"
	"sort"
	"strings"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
)

// Key hints: pressing Space on the graph view toggles a small badge with a
// key inside every node. While the hints show, typing a node's key selects
// it (and hides the hints again, so the selection's action keys work).
// Keys are single letters and digits while there are few enough nodes; with
// more, every node gets a code of the same length, typed one key at a time.

// hintAlphabet is the keys hints are made from: letters first, then digits.
// They are all unshifted keys, so badges show them in lowercase, just as
// they are typed; a capital in a badge would mean Shift (see hintLabel).
const hintAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

var (
	hintBadgeColor = color.NRGBA{0xff, 0xd5, 0x4f, 0xf0} // amber, readable on any project colour
	hintTextColor  = color.NRGBA{0x1a, 0x1a, 0x1a, 0xff}
)

// hintCodes returns n distinct codes, all the same length, so no code is the
// start of another.
func hintCodes(n int) []string {
	if n <= 0 {
		return nil
	}
	base := len(hintAlphabet)
	length, room := 1, base
	for room < n {
		length++
		room *= base
	}
	out := make([]string, n)
	buf := make([]byte, length)
	for i := range out {
		v := i
		for j := length - 1; j >= 0; j-- {
			buf[j] = hintAlphabet[v%base]
			v /= base
		}
		out[i] = string(buf)
	}
	return out
}

// hintLabel is how a code is shown in its badge: unshifted keys as they are
// typed (lowercase), and any capital letter as ⇧ plus the letter, the same
// way Shift is shown elsewhere (⇧A), so a capital always means Shift.
func hintLabel(code string) string {
	var b strings.Builder
	for _, r := range code {
		if unicode.IsUpper(r) {
			b.WriteString("⇧")
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HintsShown reports whether the key hints are on.
func (g *GraphView) HintsShown() bool { return g.hints }

// SetHints shows or hides the key hints.
func (g *GraphView) SetHints(on bool) {
	if g.hints == on {
		return
	}
	g.hints = on
	g.hintBuf = ""
	g.assignHints()
	g.rebuildObjs()
	g.layoutObjects()
	g.Refresh()
}

// assignHints gives every node a code, in reading order of where the nodes
// are now (top to bottom, then left to right), so nearby keys are near each
// other on screen. With hints off it clears them.
func (g *GraphView) assignHints() {
	g.hintKeys = nil
	for _, n := range g.nodes {
		n.hintBg, n.hintText, n.hintCode = nil, nil, ""
	}
	if !g.hints || len(g.nodes) == 0 {
		return
	}
	order := append([]*gnode(nil), g.nodes...)
	const row = 40 // world units: nodes this close vertically count as one row
	sort.SliceStable(order, func(i, j int) bool {
		ri, rj := int(order[i].y/row), int(order[j].y/row)
		if ri != rj {
			return ri < rj
		}
		return order[i].x < order[j].x
	})
	codes := hintCodes(len(order))
	g.hintKeys = make(map[string]*gnode, len(order))
	for i, n := range order {
		code := codes[i]
		g.hintKeys[code] = n
		bg := canvas.NewRectangle(hintBadgeColor)
		bg.CornerRadius = 4
		bg.StrokeColor = color.NRGBA{0, 0, 0, 0x80}
		bg.StrokeWidth = 1
		t := canvas.NewText(hintLabel(code), hintTextColor)
		t.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
		n.hintBg, n.hintText, n.hintCode = bg, t, code
	}
}

// hintRune handles a key typed while hints show: it extends the typed code
// and selects the node once a code is complete. A key that can't start or
// continue any code starts the code over. Keys match exactly as shown: a
// shifted (capital) letter is not the same key as its lowercase badge.
func (g *GraphView) hintRune(r rune) {
	if !strings.ContainsRune(hintAlphabet, r) {
		return
	}
	buf := g.hintBuf + string(r)
	if n := g.hintKeys[buf]; n != nil {
		g.SetHints(false)
		g.Select(n)
		return
	}
	for code := range g.hintKeys {
		if strings.HasPrefix(code, buf) {
			g.hintBuf = buf
			g.layoutObjects() // dim the badges that no longer match
			return
		}
	}
	g.hintBuf = ""
	g.layoutObjects()
}

// layoutHints centres each node's badge on it. Badges whose code doesn't
// start with what has been typed so far are hidden.
func (g *GraphView) layoutHints() {
	if !g.hints {
		return
	}
	size := max(theme.TextSize(), 11)
	for _, n := range g.nodes {
		if n.hintText == nil {
			continue
		}
		if !strings.HasPrefix(n.hintCode, g.hintBuf) {
			n.hintBg.Hide()
			n.hintText.Hide()
			continue
		}
		n.hintText.TextSize = size
		ts := fyne.MeasureText(n.hintText.Text, size, n.hintText.TextStyle)
		pad := fyne.NewSize(6, 2)
		bs := fyne.NewSize(ts.Width+2*pad.Width, ts.Height+2*pad.Height)
		p := g.toScreen(n.x, n.y)
		n.hintBg.Resize(bs)
		n.hintBg.Move(fyne.NewPos(p.X-bs.Width/2, p.Y-bs.Height/2))
		n.hintText.Resize(ts)
		n.hintText.Move(fyne.NewPos(p.X-ts.Width/2, p.Y-ts.Height/2))
		n.hintBg.Show()
		n.hintText.Show()
		n.hintBg.Refresh()
		n.hintText.Refresh()
	}
}
