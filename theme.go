package main

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Text zoom: a multiplier on Fyne's stock text sizes. The default makes text
// 50% larger than stock and sits in the middle of the settings slider.
const (
	textZoomPref    = "textZoom"
	textZoomMin     = 1.0
	textZoomMax     = 2.0
	textZoomDefault = 1.5
	textZoomStep    = 0.05

	// largeTextBoost is applied on top of the zoom for the text boxes and
	// fuzzy-find lists of the new project / new component dialogs.
	largeTextBoost = 1.25
)

// clampZoom keeps a (possibly corrupt) stored zoom inside the slider range.
func clampZoom(z float64) float64 {
	if math.IsNaN(z) || math.IsInf(z, 0) {
		return textZoomDefault
	}
	return math.Max(textZoomMin, math.Min(textZoomMax, z))
}

// zoomTheme wraps a theme, scales its text sizes and, unless the palette
// is nil (the stock theme following the OS light/dark setting), swaps in
// one of the colour palettes below.
type zoomTheme struct {
	base    fyne.Theme
	scale   float32
	palette *themePalette
}

func newZoomTheme(scale float64, name string) *zoomTheme {
	return &zoomTheme{base: theme.DefaultTheme(), scale: float32(scale), palette: paletteFor(name)}
}

func (t *zoomTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	if t.palette == nil {
		return t.base.Color(n, v)
	}
	if c, ok := t.palette.colors[n]; ok {
		return c
	}
	// Anything a palette leaves out comes from the stock dark theme, which
	// suits all of them.
	return t.base.Color(n, theme.VariantDark)
}

func (t *zoomTheme) Font(s fyne.TextStyle) fyne.Resource { return t.base.Font(s) }

func (t *zoomTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return t.base.Icon(n) }

func (t *zoomTheme) Size(n fyne.ThemeSizeName) float32 {
	s := t.base.Size(n)
	switch n {
	case theme.SizeNameText, theme.SizeNameCaptionText,
		theme.SizeNameHeadingText, theme.SizeNameSubHeadingText:
		return s * t.scale
	}
	return s
}

// App colour themes. themeSystem is Fyne's stock theme, light or dark as the
// OS says; the others are always dark.
const (
	themePref        = "theme"
	themeSystem      = "system"
	themeDim         = "dim"
	themeBlack       = "black"
	themeSolarized   = "solarized"
	themeTerminal    = "terminal"
	themeOldTerminal = "oldterminal"
	themeNord        = "nord"
	themeDracula     = "dracula"
)

// themeNames are the stored theme values, in the order the settings show
// them; themeLabels are their labels there.
var (
	themeNames  = []string{themeSystem, themeDim, themeBlack, themeSolarized, themeTerminal, themeOldTerminal, themeNord, themeDracula}
	themeLabels = []string{"System (stock Fyne)", "Dim", "Black", "Solarized dark", "Terminal (green on black)", "Old Terminal (amber on black)", "Nord", "Dracula"}
)

// themePalette is a theme's colours by name.
type themePalette struct {
	colors map[fyne.ThemeColorName]color.Color
}

func rgb(r, g, b uint8) color.NRGBA { return color.NRGBA{r, g, b, 0xff} }

// white and black with an alpha: translucent fills that let whatever is
// beneath (in the end, the window background) show through.
func white(a uint8) color.NRGBA { return color.NRGBA{0xff, 0xff, 0xff, a} }
func black(a uint8) color.NRGBA { return color.NRGBA{0, 0, 0, a} }

var palettes = map[string]*themePalette{
	// Dim: a soft charcoal dark theme with muted text and accent.
	themeDim: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0x1e, 0x1f, 0x22),
		theme.ColorNameButton:              white(0x0f),
		theme.ColorNameDisabledButton:      white(0x08),
		theme.ColorNameInputBackground:     white(0x08),
		theme.ColorNameInputBorder:         rgb(0x3a, 0x3c, 0x42),
		theme.ColorNameHeaderBackground:    white(0x06),
		theme.ColorNameMenuBackground:      rgb(0x2b, 0x2d, 0x31),
		theme.ColorNameOverlayBackground:   rgb(0x25, 0x26, 0x2a),
		theme.ColorNameForeground:          rgb(0xc4, 0xc7, 0xcc),
		theme.ColorNamePlaceHolder:         rgb(0x7d, 0x81, 0x8a),
		theme.ColorNameDisabled:            rgb(0x5a, 0x5d, 0x64),
		theme.ColorNameSeparator:           rgb(0x34, 0x36, 0x3b),
		theme.ColorNameHover:               white(0x0d),
		theme.ColorNamePressed:             white(0x1a),
		theme.ColorNamePrimary:             rgb(0x5b, 0x86, 0xd6),
		theme.ColorNameFocus:               color.NRGBA{0x5b, 0x86, 0xd6, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0x5b, 0x86, 0xd6, 0x40},
		theme.ColorNameHyperlink:           rgb(0x6f, 0x9b, 0xe8),
		theme.ColorNameScrollBar:           white(0x30),
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0x66),
	}},
	// Black: a pure black window for OLED screens. Panels, buttons and
	// inputs are translucent white over it rather than solid colours, so
	// the black shows through; only popups (dialogs, menus) are solid,
	// since what is under them must not.
	themeBlack: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0, 0, 0),
		theme.ColorNameButton:              white(0x12),
		theme.ColorNameDisabledButton:      white(0x08),
		theme.ColorNameInputBackground:     white(0x0a),
		theme.ColorNameInputBorder:         white(0x24),
		theme.ColorNameHeaderBackground:    color.Transparent,
		theme.ColorNameMenuBackground:      rgb(0x10, 0x10, 0x10),
		theme.ColorNameOverlayBackground:   rgb(0x0a, 0x0a, 0x0a),
		theme.ColorNameForeground:          rgb(0xcc, 0xcc, 0xcc),
		theme.ColorNamePlaceHolder:         rgb(0x77, 0x77, 0x77),
		theme.ColorNameDisabled:            rgb(0x4d, 0x4d, 0x4d),
		theme.ColorNameSeparator:           white(0x1c),
		theme.ColorNameHover:               white(0x10),
		theme.ColorNamePressed:             white(0x20),
		theme.ColorNamePrimary:             rgb(0x3d, 0x7b, 0xd9),
		theme.ColorNameFocus:               color.NRGBA{0x3d, 0x7b, 0xd9, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0x3d, 0x7b, 0xd9, 0x40},
		theme.ColorNameHyperlink:           rgb(0x5c, 0x95, 0xe8),
		theme.ColorNameScrollBar:           white(0x28),
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0xcc),
	}},
	// Solarized dark: Ethan Schoonover's low-contrast palette.
	themeSolarized: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0x00, 0x2b, 0x36), // base03
		theme.ColorNameButton:              rgb(0x07, 0x36, 0x42), // base02
		theme.ColorNameDisabledButton:      rgb(0x04, 0x31, 0x3c),
		theme.ColorNameInputBackground:     color.NRGBA{0x07, 0x36, 0x42, 0xa0},
		theme.ColorNameInputBorder:         rgb(0x0e, 0x4a, 0x5a),
		theme.ColorNameHeaderBackground:    rgb(0x07, 0x36, 0x42),
		theme.ColorNameMenuBackground:      rgb(0x07, 0x36, 0x42),
		theme.ColorNameOverlayBackground:   rgb(0x03, 0x30, 0x3c),
		theme.ColorNameForeground:          rgb(0x93, 0xa1, 0xa1), // base1
		theme.ColorNamePlaceHolder:         rgb(0x65, 0x7b, 0x83), // base00
		theme.ColorNameDisabled:            rgb(0x4a, 0x60, 0x68),
		theme.ColorNameSeparator:           rgb(0x0e, 0x4a, 0x5a),
		theme.ColorNameHover:               color.NRGBA{0x93, 0xa1, 0xa1, 0x14},
		theme.ColorNamePressed:             color.NRGBA{0x93, 0xa1, 0xa1, 0x26},
		theme.ColorNamePrimary:             rgb(0x26, 0x8b, 0xd2), // blue
		theme.ColorNameFocus:               color.NRGBA{0x26, 0x8b, 0xd2, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0x26, 0x8b, 0xd2, 0x40},
		theme.ColorNameHyperlink:           rgb(0x2a, 0xa1, 0x98), // cyan
		theme.ColorNameSuccess:             rgb(0x85, 0x99, 0x00), // green
		theme.ColorNameWarning:             rgb(0xb5, 0x89, 0x00), // yellow
		theme.ColorNameError:               rgb(0xdc, 0x32, 0x2f), // red
		theme.ColorNameScrollBar:           color.NRGBA{0x93, 0xa1, 0xa1, 0x40},
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0x80),
	}},
	// Terminal: bright green on black, like a classic phosphor screen.
	themeTerminal: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0, 0, 0),
		theme.ColorNameButton:              color.NRGBA{0x00, 0xff, 0x41, 0x14},
		theme.ColorNameDisabledButton:      color.NRGBA{0x00, 0xff, 0x41, 0x08},
		theme.ColorNameInputBackground:     color.NRGBA{0x00, 0xff, 0x41, 0x0c},
		theme.ColorNameInputBorder:         rgb(0x0b, 0x5a, 0x1e),
		theme.ColorNameHeaderBackground:    color.Transparent,
		theme.ColorNameMenuBackground:      rgb(0x04, 0x10, 0x06),
		theme.ColorNameOverlayBackground:   rgb(0x02, 0x0a, 0x04),
		theme.ColorNameForeground:          rgb(0x33, 0xff, 0x66),
		theme.ColorNamePlaceHolder:         rgb(0x1f, 0x99, 0x3d),
		theme.ColorNameDisabled:            rgb(0x14, 0x66, 0x28),
		theme.ColorNameSeparator:           rgb(0x0b, 0x3d, 0x16),
		theme.ColorNameHover:               color.NRGBA{0x00, 0xff, 0x41, 0x18},
		theme.ColorNamePressed:             color.NRGBA{0x00, 0xff, 0x41, 0x30},
		theme.ColorNamePrimary:             rgb(0x00, 0xff, 0x41),
		theme.ColorNameFocus:               color.NRGBA{0x00, 0xff, 0x41, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0x00, 0xff, 0x41, 0x40},
		theme.ColorNameHyperlink:           rgb(0x7a, 0xff, 0x9c),
		theme.ColorNameScrollBar:           color.NRGBA{0x00, 0xff, 0x41, 0x50},
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0xcc),
	}},
	// Old Terminal: Terminal in the amber of old CRT monitors. Success and
	// warning are set too, so the stock green doesn't show; the disabled
	// button is opaque because the embedded terminal writes reverse-video
	// text in it.
	themeOldTerminal: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0, 0, 0),
		theme.ColorNameButton:              color.NRGBA{0xff, 0xb0, 0x00, 0x14},
		theme.ColorNameDisabledButton:      rgb(0x0c, 0x08, 0x00),
		theme.ColorNameInputBackground:     color.NRGBA{0xff, 0xb0, 0x00, 0x0c},
		theme.ColorNameInputBorder:         rgb(0x5a, 0x3e, 0x00),
		theme.ColorNameHeaderBackground:    color.Transparent,
		theme.ColorNameMenuBackground:      rgb(0x10, 0x0b, 0x00),
		theme.ColorNameOverlayBackground:   rgb(0x0a, 0x07, 0x00),
		theme.ColorNameForeground:          rgb(0xff, 0xb0, 0x00),
		theme.ColorNamePlaceHolder:         rgb(0x99, 0x6a, 0x00),
		theme.ColorNameDisabled:            rgb(0x66, 0x46, 0x00),
		theme.ColorNameSeparator:           rgb(0x3d, 0x2a, 0x00),
		theme.ColorNameHover:               color.NRGBA{0xff, 0xb0, 0x00, 0x18},
		theme.ColorNamePressed:             color.NRGBA{0xff, 0xb0, 0x00, 0x30},
		theme.ColorNamePrimary:             rgb(0xff, 0xb0, 0x00),
		theme.ColorNameFocus:               color.NRGBA{0xff, 0xb0, 0x00, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0xff, 0xb0, 0x00, 0x40},
		theme.ColorNameHyperlink:           rgb(0xff, 0xcc, 0x55),
		theme.ColorNameSuccess:             rgb(0xff, 0xe2, 0xa8), // pale amber
		theme.ColorNameWarning:             rgb(0xff, 0xee, 0x32), // yellow
		theme.ColorNameScrollBar:           color.NRGBA{0xff, 0xb0, 0x00, 0x50},
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0xcc),
	}},
	// Nord: Arctic Ice Studio's cool blue-grey palette.
	themeNord: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0x2e, 0x34, 0x40), // nord0
		theme.ColorNameButton:              rgb(0x3b, 0x42, 0x52), // nord1
		theme.ColorNameDisabledButton:      rgb(0x34, 0x3b, 0x48),
		theme.ColorNameInputBackground:     color.NRGBA{0x3b, 0x42, 0x52, 0xa0},
		theme.ColorNameInputBorder:         rgb(0x4c, 0x56, 0x6a), // nord3
		theme.ColorNameHeaderBackground:    rgb(0x3b, 0x42, 0x52),
		theme.ColorNameMenuBackground:      rgb(0x3b, 0x42, 0x52),
		theme.ColorNameOverlayBackground:   rgb(0x34, 0x3b, 0x48),
		theme.ColorNameForeground:          rgb(0xd8, 0xde, 0xe9), // nord4
		theme.ColorNamePlaceHolder:         rgb(0x81, 0x8c, 0xa3),
		theme.ColorNameDisabled:            rgb(0x5e, 0x69, 0x7f),
		theme.ColorNameSeparator:           rgb(0x4c, 0x56, 0x6a),
		theme.ColorNameHover:               color.NRGBA{0xd8, 0xde, 0xe9, 0x14},
		theme.ColorNamePressed:             color.NRGBA{0xd8, 0xde, 0xe9, 0x26},
		theme.ColorNamePrimary:             rgb(0x88, 0xc0, 0xd0), // nord8
		theme.ColorNameFocus:               color.NRGBA{0x88, 0xc0, 0xd0, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0x88, 0xc0, 0xd0, 0x40},
		theme.ColorNameHyperlink:           rgb(0x81, 0xa1, 0xc1), // nord9
		theme.ColorNameSuccess:             rgb(0xa3, 0xbe, 0x8c),
		theme.ColorNameWarning:             rgb(0xeb, 0xcb, 0x8b),
		theme.ColorNameError:               rgb(0xbf, 0x61, 0x6a),
		theme.ColorNameScrollBar:           color.NRGBA{0xd8, 0xde, 0xe9, 0x40},
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0x80),
	}},
	// Dracula: the purple-accented dark palette.
	themeDracula: {colors: map[fyne.ThemeColorName]color.Color{
		theme.ColorNameBackground:          rgb(0x28, 0x2a, 0x36),
		theme.ColorNameButton:              rgb(0x44, 0x47, 0x5a), // current line
		theme.ColorNameDisabledButton:      rgb(0x35, 0x37, 0x46),
		theme.ColorNameInputBackground:     color.NRGBA{0x44, 0x47, 0x5a, 0x90},
		theme.ColorNameInputBorder:         rgb(0x62, 0x72, 0xa4), // comment
		theme.ColorNameHeaderBackground:    rgb(0x21, 0x22, 0x2c),
		theme.ColorNameMenuBackground:      rgb(0x34, 0x36, 0x46),
		theme.ColorNameOverlayBackground:   rgb(0x2f, 0x31, 0x3f),
		theme.ColorNameForeground:          rgb(0xf8, 0xf8, 0xf2),
		theme.ColorNamePlaceHolder:         rgb(0x8a, 0x95, 0xbd),
		theme.ColorNameDisabled:            rgb(0x62, 0x72, 0xa4),
		theme.ColorNameSeparator:           rgb(0x44, 0x47, 0x5a),
		theme.ColorNameHover:               color.NRGBA{0xf8, 0xf8, 0xf2, 0x14},
		theme.ColorNamePressed:             color.NRGBA{0xf8, 0xf8, 0xf2, 0x26},
		theme.ColorNamePrimary:             rgb(0xbd, 0x93, 0xf9), // purple
		theme.ColorNameFocus:               color.NRGBA{0xbd, 0x93, 0xf9, 0x80},
		theme.ColorNameSelection:           color.NRGBA{0xbd, 0x93, 0xf9, 0x40},
		theme.ColorNameHyperlink:           rgb(0x8b, 0xe9, 0xfd), // cyan
		theme.ColorNameSuccess:             rgb(0x50, 0xfa, 0x7b),
		theme.ColorNameWarning:             rgb(0xf1, 0xfa, 0x8c),
		theme.ColorNameError:               rgb(0xff, 0x55, 0x55),
		theme.ColorNameScrollBar:           color.NRGBA{0xf8, 0xf8, 0xf2, 0x40},
		theme.ColorNameScrollBarBackground: color.Transparent,
		theme.ColorNameShadow:              black(0x80),
	}},
}

// paletteFor is the named theme's palette; nil for the stock theme and for
// unknown (e.g. corrupt) names.
func paletteFor(name string) *themePalette { return palettes[name] }

// validTheme maps an unknown stored theme name to themeSystem.
func validTheme(name string) string {
	if paletteFor(name) == nil {
		return themeSystem
	}
	return name
}

// themeIndex is the name's position in themeNames (0, the stock theme, if
// unknown).
func themeIndex(name string) int {
	for i, n := range themeNames {
		if n == name {
			return i
		}
	}
	return 0
}

// themeName is the stored theme.
func themeName(a fyne.App) string {
	return validTheme(a.Preferences().StringWithFallback(themePref, themeSystem))
}

// textZoom is the stored zoom, clamped to the valid range.
func textZoom(a fyne.App) float64 {
	return clampZoom(a.Preferences().FloatWithFallback(textZoomPref, textZoomDefault))
}

// applyTheme switches the whole app to the given zoom and colour theme
// (not persisted). Widgets redraw themselves; views drawn on canvas
// objects re-read their colours when refreshed.
func applyTheme(a fyne.App, z float64, name string) {
	a.Settings().SetTheme(newZoomTheme(clampZoom(z), validTheme(name)))
}

// largeTextTheme is the app theme with extra-large text, for dialog inputs.
// It takes the zoom and colours from the theme in use (which, while the
// settings preview them, may not be the stored ones).
func largeTextTheme(a fyne.App) fyne.Theme {
	if t, ok := a.Settings().Theme().(*zoomTheme); ok {
		return &zoomTheme{base: t.base, scale: t.scale * largeTextBoost, palette: t.palette}
	}
	return newZoomTheme(textZoom(a)*largeTextBoost, themeName(a))
}

// themeRect is a rectangle filled and outlined with theme colours that
// follows theme changes (a bare canvas.Rectangle keeps the colour it was
// made with). An empty stroke name draws no outline.
type themeRect struct {
	widget.BaseWidget
	fill, stroke fyne.ThemeColorName
	radius       float32
	strokeWidth  float32
}

func newThemeRect(fill, stroke fyne.ThemeColorName, radius, strokeWidth float32) *themeRect {
	r := &themeRect{fill: fill, stroke: stroke, radius: radius, strokeWidth: strokeWidth}
	r.ExtendBaseWidget(r)
	return r
}

func (r *themeRect) CreateRenderer() fyne.WidgetRenderer {
	rect := canvas.NewRectangle(color.Transparent)
	rr := &themeRectRenderer{r: r, rect: rect}
	rr.Refresh()
	return rr
}

type themeRectRenderer struct {
	r    *themeRect
	rect *canvas.Rectangle
}

func (rr *themeRectRenderer) Layout(s fyne.Size)           { rr.rect.Resize(s) }
func (rr *themeRectRenderer) MinSize() fyne.Size           { return fyne.NewSize(0, 0) }
func (rr *themeRectRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{rr.rect} }
func (rr *themeRectRenderer) Destroy()                     {}

func (rr *themeRectRenderer) Refresh() {
	rr.rect.FillColor = theme.ColorForWidget(rr.r.fill, rr.r)
	rr.rect.CornerRadius = rr.r.radius
	if rr.r.stroke != "" {
		rr.rect.StrokeColor = theme.ColorForWidget(rr.r.stroke, rr.r)
		rr.rect.StrokeWidth = rr.r.strokeWidth
	} else {
		rr.rect.StrokeWidth = 0
	}
	rr.rect.Refresh()
}

// relTextScale is how much larger the current text is than Fyne's stock
// size; custom-drawn views use it to scale shapes that hold text.
func relTextScale() float32 {
	return theme.TextSize() / theme.DefaultTheme().Size(theme.SizeNameText)
}

// largeField shows a form widget under the large text theme while still
// passing validation through to the form.
type largeField struct {
	widget.BaseWidget
	content *container.ThemeOverride
	v       fyne.Validatable

	// Validator mirrors the wrapped entry's validator. widget.Form looks
	// for this field by reflection to decide whether to show the
	// validation hint under the item.
	Validator fyne.StringValidator
}

var _ fyne.Validatable = (*largeField)(nil)

func newLargeField(a fyne.App, w fyne.CanvasObject) *largeField {
	f := &largeField{content: container.NewThemeOverride(w, largeTextTheme(a))}
	f.v, _ = w.(fyne.Validatable)
	switch e := w.(type) {
	case *widget.Entry:
		f.Validator = e.Validator
	case *escEntry:
		f.Validator = e.Validator
	case *escTextArea:
		f.Validator = e.Validator
	}
	f.ExtendBaseWidget(f)
	return f
}

func (f *largeField) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(f.content)
}

func (f *largeField) Validate() error {
	if f.v == nil {
		return nil
	}
	return f.v.Validate()
}

func (f *largeField) SetOnValidationChanged(cb func(error)) {
	if f.v != nil {
		f.v.SetOnValidationChanged(cb)
	}
}

// over composites src onto dst (source-over), giving an opaque colour when
// dst is opaque.
func over(src, dst color.NRGBA) color.NRGBA {
	a := float64(src.A) / 255
	da := float64(dst.A) / 255
	oa := a + da*(1-a)
	if oa == 0 {
		return color.NRGBA{}
	}
	mix := func(s, d uint8) uint8 {
		return uint8(math.Round((float64(s)*a + float64(d)*da*(1-a)) / oa))
	}
	return color.NRGBA{mix(src.R, dst.R), mix(src.G, dst.G), mix(src.B, dst.B), uint8(math.Round(oa * 255))}
}
