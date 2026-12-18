package main

import "fyne.io/fyne/v2"

// gitModule is the git section (gitview.go) as a componentModule, so the
// drawer and the component page show it like any other module.
type gitModule struct {
	g         *gitView
	title     string
	onChanged func()
}

func newGitModule(*ui) componentModule {
	m := &gitModule{g: newGitView(), title: "Git"}
	m.g.onLoaded = func(info *gitInfo) {
		m.title = gitTitle(info)
		if m.onChanged != nil {
			m.onChanged()
		}
	}
	return m
}

func (m *gitModule) ID() string                { return "git" }
func (m *gitModule) Title() string             { return m.title }
func (m *gitModule) Object() fyne.CanvasObject { return m.g.obj }
func (m *gitModule) SetOnChanged(f func())     { m.onChanged = f }

func (m *gitModule) Load(c *Component, force bool) {
	if m.g.dir != c.Path {
		m.title = "Git"
	}
	m.g.load(c.Path, force)
}

// newComponentModules makes one of each component module, in their
// default order: git, then moduleFactories'.
func newComponentModules(u *ui) []componentModule {
	mods := []componentModule{newGitModule(u)}
	for _, f := range moduleFactories {
		mods = append(mods, f(u))
	}
	return mods
}
