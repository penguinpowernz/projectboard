package main

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestThemeNamesAndLabelsMatch(t *testing.T) {
	if len(themeNames) != len(themeLabels) {
		t.Fatalf("%d names but %d labels", len(themeNames), len(themeLabels))
	}
	if themeNames[0] != themeSystem {
		t.Fatalf("first theme is %q, want the stock theme", themeNames[0])
	}
	for i, n := range themeNames {
		if themeIndex(n) != i {
			t.Errorf("themeIndex(%q) = %d, want %d", n, themeIndex(n), i)
		}
		if i > 0 && paletteFor(n) == nil {
			t.Errorf("theme %q has no palette", n)
		}
	}
	if len(themeNames) < 7 {
		t.Errorf("want at least 3 themes besides the stock one")
	}
}

func TestValidTheme(t *testing.T) {
	for in, want := range map[string]string{
		"": themeSystem, "bogus": themeSystem, themeSystem: themeSystem,
		themeBlack: themeBlack, themeDim: themeDim, themeSolarized: themeSolarized,
		themeTerminal: themeTerminal, themeNord: themeNord, themeDracula: themeDracula,
		themeOldTerminal: themeOldTerminal,
	} {
		if got := validTheme(in); got != want {
			t.Errorf("validTheme(%q) = %q, want %q", in, got, want)
		}
	}
	if themeIndex("bogus") != 0 {
		t.Errorf("unknown theme should select the stock one")
	}
}

func TestTerminalThemeIsGreenOnBlack(t *testing.T) {
	zt := newZoomTheme(1, themeTerminal)
	if got := toNRGBA(zt.Color(theme.ColorNameBackground, theme.VariantLight)); got != (color.NRGBA{0, 0, 0, 0xff}) {
		t.Errorf("terminal background = %v, want black", got)
	}
	for _, n := range []fyne.ThemeColorName{theme.ColorNameForeground, theme.ColorNamePrimary} {
		c := toNRGBA(zt.Color(n, theme.VariantLight))
		if c.G < 0xc0 || c.R > 0x40 || c.B > 0x80 {
			t.Errorf("terminal %s = %v, want bright green", n, c)
		}
	}
}

func TestOldTerminalThemeIsAmberOnBlack(t *testing.T) {
	zt := newZoomTheme(1, themeOldTerminal)
	if got := toNRGBA(zt.Color(theme.ColorNameBackground, theme.VariantLight)); got != (color.NRGBA{0, 0, 0, 0xff}) {
		t.Errorf("old terminal background = %v, want black", got)
	}
	for _, n := range []fyne.ThemeColorName{theme.ColorNameForeground, theme.ColorNamePrimary} {
		c := toNRGBA(zt.Color(n, theme.VariantLight))
		if c.R < 0xc0 || c.G < 0x80 || c.G > 0xd0 || c.B > 0x40 {
			t.Errorf("old terminal %s = %v, want amber", n, c)
		}
	}
	// Nothing, including what falls back to the stock theme by default, is green.
	for n := range paletteFor(themeTerminal).colors {
		if c := toNRGBA(zt.Color(n, theme.VariantLight)); c.G > c.R {
			t.Errorf("old terminal %s = %v, greener than red", n, c)
		}
	}
	if c := toNRGBA(zt.Color(theme.ColorNameSuccess, theme.VariantLight)); c.G > c.R {
		t.Errorf("old terminal success = %v, want amber", c)
	}
}

func TestZoomThemeColours(t *testing.T) {
	// Stock theme follows the variant.
	sys := newZoomTheme(1, themeSystem)
	for _, v := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		if got, want := sys.Color(theme.ColorNameBackground, v), theme.DefaultTheme().Color(theme.ColorNameBackground, v); got != want {
			t.Errorf("system background (variant %d) = %v, want %v", v, got, want)
		}
	}
	// Black is black whatever the OS variant, with translucent panels.
	blk := newZoomTheme(1, themeBlack)
	for _, v := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		if got := toNRGBA(blk.Color(theme.ColorNameBackground, v)); got != (color.NRGBA{0, 0, 0, 0xff}) {
			t.Errorf("black background = %v", got)
		}
	}
	for _, n := range []fyne.ThemeColorName{theme.ColorNameButton, theme.ColorNameInputBackground} {
		if a := toNRGBA(blk.Color(n, theme.VariantLight)).A; a == 0xff {
			t.Errorf("black theme %s is opaque; want it translucent over the background", n)
		}
	}
	// Popups must be opaque or the content under them shows through.
	for _, name := range themeNames[1:] {
		zt := newZoomTheme(1, name)
		for _, n := range []fyne.ThemeColorName{theme.ColorNameOverlayBackground, theme.ColorNameMenuBackground, theme.ColorNameBackground} {
			if a := toNRGBA(zt.Color(n, theme.VariantLight)).A; a != 0xff {
				t.Errorf("%s %s alpha %#x, want opaque", name, n, a)
			}
		}
		// Names the palette leaves out fall back to the stock dark theme.
		if got, want := zt.Color(theme.ColorNameInnerWindowBorder, theme.VariantLight), theme.DefaultTheme().Color(theme.ColorNameInnerWindowBorder, theme.VariantDark); got != want {
			t.Errorf("%s fallback = %v, want %v", name, got, want)
		}
	}
}

func TestApplyThemeAndLargeText(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	applyTheme(a, 1.2, themeSolarized)
	zt, ok := a.Settings().Theme().(*zoomTheme)
	if !ok {
		t.Fatalf("theme is %T", a.Settings().Theme())
	}
	if zt.palette != paletteFor(themeSolarized) {
		t.Errorf("palette not applied")
	}
	lt := largeTextTheme(a).(*zoomTheme)
	if lt.palette != zt.palette {
		t.Errorf("large text theme lost the palette")
	}
	if want := zt.scale * largeTextBoost; lt.scale != want {
		t.Errorf("large text scale %v, want %v", lt.scale, want)
	}
	applyTheme(a, 1.2, "bogus")
	if a.Settings().Theme().(*zoomTheme).palette != nil {
		t.Errorf("unknown theme should fall back to the stock one")
	}
}

func TestOver(t *testing.T) {
	got := over(color.NRGBA{0xff, 0xff, 0xff, 0x80}, color.NRGBA{0, 0, 0, 0xff})
	if got.A != 0xff || got.R < 0x7f || got.R > 0x81 {
		t.Errorf("half white over black = %v", got)
	}
	if got := over(color.NRGBA{1, 2, 3, 0xff}, color.NRGBA{9, 9, 9, 0xff}); got != (color.NRGBA{1, 2, 3, 0xff}) {
		t.Errorf("opaque src = %v", got)
	}
	if got := over(color.NRGBA{}, color.NRGBA{}); got != (color.NRGBA{}) {
		t.Errorf("transparent over transparent = %v", got)
	}
}

func TestThemeRectFollowsTheme(t *testing.T) {
	a := test.NewApp()
	defer test.NewApp()
	applyTheme(a, 1, themeBlack)
	r := newThemeRect(theme.ColorNameInputBackground, theme.ColorNameSeparator, 4, 1)
	rr := test.WidgetRenderer(r).(*themeRectRenderer)
	if rr.rect.FillColor != paletteFor(themeBlack).colors[theme.ColorNameInputBackground] {
		t.Errorf("fill %v", rr.rect.FillColor)
	}
	applyTheme(a, 1, themeSolarized)
	r.Refresh()
	if rr.rect.FillColor != paletteFor(themeSolarized).colors[theme.ColorNameInputBackground] {
		t.Errorf("fill after theme change %v", rr.rect.FillColor)
	}
}
