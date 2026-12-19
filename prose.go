package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
)

// Rendered markdown (the READMEs, wiki pages and documents) is shown
// under a "prose" theme: the app's own theme with airier spacing between
// paragraphs and headings than Fyne's stock 4px line spacing,
// which packs them together.

// proseGap is the space between one block of markdown and the next, as a
// fraction of the text size.
const proseGap = 0.6

// proseTheme wraps another theme. Its colours and icons are the wrapped
// theme's, and so are its sizes except the line spacing (which RichText puts
// between blocks, not between the wrapped lines of one paragraph).
//
// It leaves the fonts alone: Fyne measures text with the app's font, not
// an override's, so a different one would be laid out with the wrong widths.
type proseTheme struct {
	base fyne.Theme // the theme to wrap, or nil to follow the app's
	app  fyne.App
}

func (t *proseTheme) inner() fyne.Theme {
	if t.base != nil {
		return t.base
	}
	if t.app != nil {
		if th := t.app.Settings().Theme(); th != nil {
			return th
		}
	}
	return theme.DefaultTheme()
}

func (t *proseTheme) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	return t.inner().Color(n, v)
}

func (t *proseTheme) Icon(n fyne.ThemeIconName) fyne.Resource { return t.inner().Icon(n) }

func (t *proseTheme) Size(n fyne.ThemeSizeName) float32 {
	th := t.inner()
	if n == theme.SizeNameLineSpacing {
		return th.Size(theme.SizeNameText) * proseGap
	}
	return th.Size(n)
}

func (t *proseTheme) Font(st fyne.TextStyle) fyne.Resource { return t.inner().Font(st) }

// proseView shows obj (a markdown RichText) under the prose theme, which
// follows the app's theme as it changes.
func proseView(a fyne.App, obj fyne.CanvasObject) *container.ThemeOverride {
	return container.NewThemeOverride(obj, &proseTheme{app: a})
}
