package main

import (
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

// Each tab of a component's terminal page (componentpage.go) is its own
// tmux session, named after the component's ID and the tab's number:
// "pb-<id>" for tab 1 (the name task 23 gave the single terminal, so old
// sessions are picked up as tab 1) and "pb-<id>_<n>" for tab n. The ID part
// never holds "_", so the names of different components can't collide.

// tmuxSession names tab 1 of a component's terminal page.
func tmuxSession(c *Component) string { return tmuxPrefix(c.ID) }

// tmuxPrefix is the session name of a component's first tab and the prefix
// of all its others. Component IDs are hex, but anything other than
// [A-Za-z0-9-] is dropped anyway: tmux treats "." and ":" in a session name
// as target separators and "_" separates the tab number.
func tmuxPrefix(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		b.WriteString("component")
	}
	return "pb-" + b.String()
}

// tabSession names tab n (from 1) of the component with the given ID.
func tabSession(id string, n int) string {
	if n <= 1 {
		return tmuxPrefix(id)
	}
	return tmuxPrefix(id) + "_" + strconv.Itoa(n)
}

// parseTabSession reports which tab of the component with the given ID the
// named session is, if it is one of that component's.
func parseTabSession(id, session string) (n int, ok bool) {
	p := tmuxPrefix(id)
	if session == p {
		return 1, true
	}
	rest, found := strings.CutPrefix(session, p+"_")
	if !found || rest == "" {
		return 0, false
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 2 {
		return 0, false
	}
	return n, true
}

// tmuxSessions lists the sessions on the tmux server, none if it isn't
// running.
func tmuxSessions() []string {
	out, err := exec.Command("tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return nil
	}
	var names []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			names = append(names, l)
		}
	}
	return names
}

// componentTabNumbers picks the tab numbers of the component with the given
// ID out of a list of session names, in order.
func componentTabNumbers(id string, sessions []string) []int {
	var ns []int
	for _, s := range sessions {
		if n, ok := parseTabSession(id, s); ok {
			ns = append(ns, n)
		}
	}
	sort.Ints(ns)
	return ns
}

// tmuxKill ends a session and everything running in it. The "=" makes tmux
// match the name exactly rather than as a prefix or pattern.
func tmuxKill(session string) error {
	return exec.Command("tmux", "kill-session", "-t", "="+session).Run()
}

// tmuxPane is what tmux says about the active pane of a session.
type tmuxPane struct {
	Session string
	PWD     string // the pane's working directory
	Command string // what is running in it, e.g. "bash" or "claude"
	PID     int    // the pane's first process
	// Activity is when the session last had activity (output or input),
	// in Unix seconds; 0 if tmux didn't say.
	Activity int64
	// Task is the IDs of the agent or research tasks the session is tied
	// to, comma separated (its @pb_task option, see tmuxTagArgs and
	// splitTasks), "" if none.
	Task string
	// Title is the tab title it was started with (@pb_title), "" if none.
	Title string
	// State is what a Claude Code hook last reported about the agent in
	// the session (@pb_state, see hook.go): "active", "done" or
	// "attention"; "" if none has.
	State string
}

// The first field is "11" for the active pane of the active window.
const tmuxPaneFormat = "#{window_active}#{pane_active}\t#{session_name}\t#{pane_current_path}\t#{pane_current_command}\t#{pane_pid}\t#{session_activity}\t#{@pb_task}\t#{@pb_title}\t#{@pb_state}"

// tmuxPanes lists the active pane of every session on the tmux server,
// none if it isn't running.
func tmuxPanes() []tmuxPane {
	out, err := exec.Command("tmux", "list-panes", "-a", "-F", tmuxPaneFormat).Output()
	if err != nil {
		return nil
	}
	return parseTmuxPanes(string(out))
}

func parseTmuxPanes(out string) []tmuxPane {
	var panes []tmuxPane
	seen := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 9 || f[0] != "11" || f[1] == "" || seen[f[1]] {
			continue
		}
		seen[f[1]] = true
		pid, _ := strconv.Atoi(strings.TrimSpace(f[4]))
		act, _ := strconv.ParseInt(strings.TrimSpace(f[5]), 10, 64)
		panes = append(panes, tmuxPane{Session: f[1], PWD: f[2], Command: f[3], PID: pid, Activity: act,
			Task: f[6], Title: f[7], State: f[8]})
	}
	return panes
}

// tmuxHasSession reports whether the named session is running.
func tmuxHasSession(session string) bool {
	return exec.Command("tmux", "has-session", "-t", "="+session).Run() == nil
}

// tmuxTagArgs are tmux commands to follow new-session with, in the same
// command sequence, that keep the tab's title and task in the session's
// user options, so a tab reattached after a restart (or listed on the
// terminals page) still knows them. The options end with the session.
// The trailing ":" makes "=name" a session target in set-option.
func tmuxTagArgs(session, title, task string) []string { // task may list several, see joinTasks
	var args []string
	for _, o := range []struct{ name, val string }{{"@pb_title", title}, {"@pb_task", task}} {
		if o.val != "" {
			args = append(args, ";", "set-option", "-t", "="+session+":", o.name, o.val)
		}
	}
	return args
}

// tmuxSetTask replaces the tasks (see joinTasks) the session is tied to.
func tmuxSetTask(session, tasks string) error {
	return exec.Command("tmux", "set-option", "-t", "="+session+":", "@pb_task", tasks).Run()
}

// shellJoin quotes argv into one POSIX shell command line. tmux runs a
// single shell-command argument with the default shell, so every word is
// single-quoted to reach the program exactly as given.
func shellJoin(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(q, " ")
}
