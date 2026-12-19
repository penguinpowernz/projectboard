package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// debianModule is the Debian section of a component (componentModule): the
// component's DEBIAN/control file(s), or a note that it has none. The 'b'
// action still opens them in a modal (showDebianModal).
type debianModule struct {
	label *widget.Label
	title string
	onCh  func()
}

func newDebianModule(*ui) componentModule {
	l := widget.NewLabel("")
	l.TextStyle = fyne.TextStyle{Monospace: true}
	l.Wrapping = fyne.TextWrapWord
	return &debianModule{label: l, title: "Debian"}
}

func (m *debianModule) ID() string                { return "debian" }
func (m *debianModule) Title() string             { return m.title }
func (m *debianModule) Object() fyne.CanvasObject { return m.label }
func (m *debianModule) SetOnChanged(f func())     { m.onCh = f }

func (m *debianModule) Load(c *Component, force bool) {
	files := quickDebControls(expandPath(c.Path))
	m.label.SetText(debControlText(files))
	title := "Debian"
	if len(files) == 0 {
		title = "Debian · none"
	}
	if title != m.title {
		m.title = title
		if m.onCh != nil {
			m.onCh()
		}
	}
}
