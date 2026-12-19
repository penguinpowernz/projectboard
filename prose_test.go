package main

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

// TestProseThemeSpacing checks that rendered markdown gets more space
// between blocks than the stock theme gives, scaled with the text, and
// that everything else is the app's.
func TestProseThemeSpacing(t *testing.T) {
	a := test.NewApp()
	a.Settings().SetTheme(newZoomTheme(1.5, themeDim))
	app := a.Settings().Theme()
	p := &proseTheme{app: a}

	if got, base := p.Size(theme.SizeNameLineSpacing), app.Size(theme.SizeNameLineSpacing); got <= base*2 {
		t.Fatalf("line spacing %v, want well over the app's %v", got, base)
	}
	if got, want := p.Size(theme.SizeNameText), app.Size(theme.SizeNameText); got != want {
		t.Fatalf("text size %v, want the app's %v", got, want)
	}
	if got, want := p.Color(theme.ColorNameForeground, theme.VariantDark), app.Color(theme.ColorNameForeground, theme.VariantDark); got != want {
		t.Fatalf("foreground %v, want the app's %v", got, want)
	}

	// Follows the app's theme as it changes, and survives having none.
	a.Settings().SetTheme(newZoomTheme(2.0, themeDim))
	if got := p.Size(theme.SizeNameLineSpacing); got <= app.Size(theme.SizeNameText)*proseGap {
		t.Fatalf("line spacing %v didn't follow the zoom", got)
	}
	if got := (&proseTheme{}).Size(theme.SizeNameText); got <= 0 {
		t.Fatalf("text size %v without an app", got)
	}
}
