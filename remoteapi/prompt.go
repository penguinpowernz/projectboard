package remoteapi

// Extra instructions the agent start dialog can add to an agent task.
const (
	ReviewText    = "When the work is done, do a static analysis of your changes for bugs and security issues, and fix any you find."
	CommitText    = "When the work is done, commit the changes to the repository with a relevant commit message."
	SubagentsText = "Use subagents to do the work: give each one a task, or an independent part of one, and run them in parallel where they don't depend on each other."
)
