package main

import (
	"os"

	"fyne.io/fyne/v2"
)

// restart saves what is pending, releases the instance socket and lock, then
// replaces the process with a fresh copy of itself (same args and
// environment). It only returns if that failed, after a toast says so.
func (u *ui) restart() {
	exe, err := os.Executable()
	if err != nil {
		u.toast.show("Restart failed: " + err.Error())
		return
	}
	u.save()
	u.ctx.saveOnExit()
	u.sowSaveOnExit()
	stopAllDaemons()
	if p := socketPath(); p != "" {
		os.Remove(p)
		if instanceLock != nil {
			instanceLock.Close() // releases the lock for the new process
			instanceLock = nil
		}
	}
	if err := execSelf(exe, os.Args, os.Environ()); err != nil {
		fyne.LogError("restarting", err)
		u.toast.show("Restart failed: " + err.Error())
	}
}
