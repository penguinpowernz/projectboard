package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
)

// debianModule is the Debian section of a component (componentModule): the
// component's DEBIAN/control file(s), or a note that it has none. The 'b'
// action still opens them in a modal (showDebianModal).
type debianModule struct {
	box   *fyne.Container
	title string
	onCh  func()
}

func newDebianModule(*ui) componentModule {
	return &debianModule{box: container.NewStack(), title: "Debian"}
}

func (m *debianModule) ID() string                { return "debian" }
func (m *debianModule) Title() string             { return m.title }
func (m *debianModule) Object() fyne.CanvasObject { return m.box }
func (m *debianModule) SetOnChanged(f func())     { m.onCh = f }

func (m *debianModule) Load(c *Component, force bool) {
	files := quickDebControls(expandPath(c.Path))
	m.box.Objects = []fyne.CanvasObject{debControlView(files)}
	m.box.Refresh()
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
