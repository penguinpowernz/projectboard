package remoteapi

import (
	"fmt"
	"strings"
)

// Extra instructions the agent start dialog can add to an agent task.
const (
	ReviewText    = "When the work is done, do a static analysis of your changes for bugs and security issues, and fix any you find."
	CommitText    = "When the work is done, commit the changes to the repository with a relevant commit message."
	SubagentsText = "Use subagents to do the work: give each one a task, or an independent part of one, and run them in parallel where they don't depend on each other."
)

// Prompt is task with the chosen extra instructions after it: the subagents
// first, then the review before the commit so that its fixes are committed
// too.
func Prompt(task string, e Extras) string {
	task = strings.TrimSpace(task)
	if c := strings.TrimSpace(e.Context); c != "" && task != "" {
		task += "\n\nAdditional context:\n" + c
	}
	var extra []string
	if e.Subagents {
		extra = append(extra, SubagentsText)
	}
	if e.Review {
		extra = append(extra, ReviewText)
	}
	if e.Commit {
		if e.Review {
			extra = append(extra, "After that, commit all the changes, fixes included, to the repository with a relevant commit message.")
		} else {
			extra = append(extra, CommitText)
		}
	}
	if task == "" || len(extra) == 0 {
		return task
	}
	return task + "\n\n" + strings.Join(extra, "\n")
}

// TasksText is one prompt asking for all of tasks to be done, each
// numbered; a single task is its own text.
func TasksText(tasks []string) string {
	var parts []string
	for _, t := range tasks {
		if t = strings.TrimSpace(t); t != "" {
			parts = append(parts, t)
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Do each of the following %d tasks.", len(parts))
	for i, t := range parts {
		fmt.Fprintf(&b, "\n\nTask %d:\n%s", i+1, t)
	}
	return b.String()
}
