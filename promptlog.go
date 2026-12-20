package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// promptLogName is the file, next to board.json (in the app's config
// directory, e.g. ~/.config/projectboard/), that every prompt actually
// handed to an agent is appended to.
const promptLogName = "prompts.log"

func promptLogPath() string { return filepath.Join(filepath.Dir(boardPath()), promptLogName) }

var promptLogMu sync.Mutex

// appendPromptLog appends an entry (time, component, agent, the full
// prompt) to the file at path, creating it with mode 0600.
func appendPromptLog(path string, at time.Time, comp, agent, prompt string) error {
	promptLogMu.Lock()
	defer promptLogMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "=== %s | component: %s | agent: %s ===\n%s\n\n",
		at.Format(time.RFC3339), oneLine(comp), oneLine(agent), prompt)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// gatePrompt runs proceed at once if guard is off; otherwise it calls ask,
// which must show the prompt and call answer(true) to allow or
// answer(false) to deny, and runs proceed only on allow (at most once).
func gatePrompt(guard bool, prompt string, ask func(prompt string, answer func(bool)), proceed func(), denied func()) {
	if !guard {
		proceed()
		return
	}
	done := false
	ask(prompt, func(ok bool) {
		if done {
			return
		}
		done = true
		if ok {
			proceed()
		} else if denied != nil {
			denied()
		}
	})
}

// launchAgent is the one gate every agent launch goes through: with the
// prompt guard on it asks first; once allowed, it logs the prompt to
// prompts.log and calls run. denied (may be nil) runs if the user denies.
func (u *ui) launchAgent(c *Component, prompt string, run func(), denied func()) {
	gatePrompt(u.board.Settings.PromptGuard, prompt, u.askPrompt, func() {
		name := "?"
		if c != nil {
			name = c.Path
			if c.Name != "" {
				name = c.Name + " (" + c.Path + ")"
			}
		}
		if err := appendPromptLog(promptLogPath(), time.Now(), name, agentName(u.board), prompt); err != nil {
			u.commandErr(fmt.Errorf("writing %s: %w", promptLogName, err))
		}
		run()
	}, denied)
}

// askPrompt shows prompt read-only in a modal with Allow and Deny.
func (u *ui) askPrompt(prompt string, answer func(bool)) {
	fyne.Do(func() {
		e := widget.NewMultiLineEntry()
		e.Wrapping = fyne.TextWrapWord
		e.SetText(prompt)
		e.Disable()
		scroll := container.NewScroll(e)
		scroll.SetMinSize(fyne.NewSize(560, 320))
		d := dialog.NewCustomWithoutButtons("Allow this prompt to be sent to "+agentName(u.board)+"?", scroll, u.win)
		allowed, done := false, false
		deny := newIconButton("Deny", theme.CancelIcon(), d.Hide)
		allow := newIconButton("Allow", theme.ConfirmIcon(), func() { allowed = true; d.Hide() })
		allow.Importance = widget.HighImportance
		d.SetButtons([]fyne.CanvasObject{deny, allow})
		d.SetOnClosed(func() {
			if !done {
				done = true
				answer(allowed)
			}
		})
		d.Resize(fyne.NewSize(640, 460))
		modals.show(d)
	})
}
