package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"fyne.io/fyne/v2/theme"
	"image/color"
)

// Claude Code hooks report what the agent in a terminal is doing with
//
//	projectboard hook active|done|attention
//
// (for UserPromptSubmit/PreToolUse, Stop and Notification). The command
// finds the tmux session it runs in, keeps the state in the session's
// @pb_state option (like @pb_task, so it survives the board restarting and
// goes with the session), and tells the running board over its socket so it
// can refresh and toast. It never fails a hook: outside tmux, or with no
// board running, it does what it can and exits 0.

// Agent states a hook can report.
const (
	stateActive    = "active"
	stateDone      = "done"
	stateAttention = "attention"
)

// cmdState is the socket command: "state <state> <session>".
const cmdState = "state"

func validState(s string) bool {
	return s == stateActive || s == stateDone || s == stateAttention
}

// parseStateCmd splits a socket line sent by runHook.
func parseStateCmd(line string) (state, session string, ok bool) {
	f := strings.Fields(line)
	if len(f) != 3 || f[0] != cmdState || !validState(f[1]) {
		return "", "", false
	}
	return f[1], f[2], true
}

// agentStateLabel is how a state shows in the terminals list.
func agentStateLabel(state string) (string, color.Color) {
	switch state {
	case stateActive:
		return "agent working", theme.Color(theme.ColorNameSuccess)
	case stateDone:
		return "agent done", theme.Color(theme.ColorNamePrimary)
	case stateAttention:
		return "agent needs attention", theme.Color(theme.ColorNameWarning)
	}
	return "", nil
}

// hookUsage documents the hook subcommand in the CLI help.
const hookUsage = `
Hook subcommand (for Claude Code hooks, run inside the agent's tmux session):
  projectboard hook active      the agent is working   (UserPromptSubmit, PreToolUse)
  projectboard hook done        the agent finished     (Stop)
  projectboard hook attention   the agent needs you    (Notification)
`

// runHook implements `projectboard hook <state>`; it returns the exit code.
// stdin carries the hook's JSON, which is only drained.
func runHook(args []string, stdin io.Reader) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help" || args[0] == "help") {
		fmt.Fprint(os.Stdout, "Usage: projectboard hook active|done|attention\n"+hookUsage)
		return 0
	}
	if len(args) != 1 || !validState(args[0]) {
		fmt.Fprintln(os.Stderr, "usage: projectboard hook active|done|attention")
		return 2
	}
	if stdin != nil {
		var ignore json.RawMessage
		_ = json.NewDecoder(io.LimitReader(stdin, 1<<20)).Decode(&ignore)
	}
	session := hookSession()
	if session == "" {
		return 0 // not in a tmux session: nothing to tag
	}
	_ = exec.Command("tmux", "set-option", "-t", "="+session+":", "@pb_state", args[0]).Run()
	sendToRunning(fmt.Sprintf("%s %s %s", cmdState, args[0], session))
	return 0
}

// hookSession names the tmux session the hook runs in, "" if none.
func hookSession() string {
	pane := os.Getenv("TMUX_PANE")
	if os.Getenv("TMUX") == "" || pane == "" {
		return ""
	}
	out, err := exec.Command("tmux", "display-message", "-p", "-t", pane, "#{session_name}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// stateToast words the toast for a reported state, "" for none (an agent
// starting work isn't worth one). comps is searched for the session's owner.
func stateToast(comps []*Component, state, session string) string {
	var verb string
	switch state {
	case stateDone:
		verb = "is done"
	case stateAttention:
		verb = "needs your attention"
	default:
		return ""
	}
	name := session
	for _, c := range comps {
		if n, ok := parseTabSession(c.ID, session); ok {
			name = strings.TrimSpace(c.Name)
			if name == "" {
				name = tildePath(c.Path)
			}
			if n > 1 {
				name = fmt.Sprintf("%s #%d", name, n)
			}
			break
		}
	}
	return "Agent in " + name + " " + verb
}

// agentStateReported runs on the UI goroutine when a hook reports a state.
func (u *ui) agentStateReported(state, session string) {
	u.refreshTaskTerms()
	if state == stateDone {
		u.sowAgentDone(session) // a played statement of work sends its next task
	}
	if msg := stateToast(u.board.Components, state, session); msg != "" && u.toast != nil {
		u.toast.show(msg)
	}
}
