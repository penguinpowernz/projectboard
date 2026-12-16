package main

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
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

// zoomTheme wraps a theme and scales its text sizes.
type zoomTheme struct {
	base  fyne.Theme
	scale float32
}

func newZoomTheme(scale float64) *zoomTheme {
	return &zoomTheme{base: theme.DefaultTheme(), scale: float32(scale)}
}

func (t *zoomTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	return t.base.Color(n, v)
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

// textZoom is the stored zoom, clamped to the valid range.
func textZoom(a fyne.App) float64 {
	return clampZoom(a.Preferences().FloatWithFallback(textZoomPref, textZoomDefault))
}

// applyTextZoom switches the whole app to the given zoom (not persisted).
func applyTextZoom(a fyne.App, z float64) {
	a.Settings().SetTheme(newZoomTheme(clampZoom(z)))
}

// largeTextTheme is the app theme with extra-large text, for dialog inputs.
func largeTextTheme(a fyne.App) fyne.Theme {
	return newZoomTheme(textZoom(a) * largeTextBoost)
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
