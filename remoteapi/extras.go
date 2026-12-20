package remoteapi

import "strings"

// Extras are the preflight choices that shape the prompt.
type Extras struct {
	Subagents bool   `json:"subagents,omitempty"`
	Review    bool   `json:"review,omitempty"`
	Commit    bool   `json:"commit,omitempty"`
	Context   string `json:"context,omitempty"`
}

// WithExtraContext is prompt followed by the extra context, if any.
func WithExtraContext(prompt, extra string) string {
	extra = strings.TrimSpace(extra)
	if extra == "" || strings.TrimSpace(prompt) == "" {
		return prompt
	}
	return strings.TrimRight(prompt, "\n") + "\n\nExtra context:\n" + extra
}
