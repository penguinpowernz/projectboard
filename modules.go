package main

import "fyne.io/fyne/v2"

// componentModule is a self-contained section shown for a component, in the
// context drawer and on the component page. Each place makes its own
// instance (a fyne object can only sit in one container), so anything that
// must be shared between the two (e.g. running daemons) lives outside the
// module.
//
// All methods are called on the UI thread; a module that does work in the
// background hands its result back with fyne.Do.
type componentModule interface {
	// ID is a short stable name, e.g. "git-status", used to remember the
	// order and the open/closed state of the sections.
	ID() string
	// Title is the section's heading as it should be shown now, e.g.
	// "Binaries (4)".
	Title() string
	// Object is what is put in the section's body.
	Object() fyne.CanvasObject
	// Load shows the component c (never nil). It is called when the
	// section is shown for another component and on each redraw, so a
	// module that reads from disk should skip the work when c.Path is the
	// same as last time and was read moments ago, unless force is set.
	Load(c *Component, force bool)
	// SetOnChanged gives the module a func to call (on the UI thread) when
	// its title or content changes by itself, e.g. after a background load.
	SetOnChanged(func())
}

// moduleFactories makes the component modules, in their default order.
// The drawer and the component page each call these once when built
// (newComponentModules, gitmodule.go, which puts the git section first).
var moduleFactories = []func(u *ui) componentModule{
	newGitStatusModule,
	newBinariesModule,
	newDaemonsModule,
	newDebianModule,
}
