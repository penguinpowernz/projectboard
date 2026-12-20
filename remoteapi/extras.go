package remoteapi

// Extras are the preflight choices that shape the prompt.
type Extras struct {
	Subagents bool   `json:"subagents,omitempty"`
	Review    bool   `json:"review,omitempty"`
	Commit    bool   `json:"commit,omitempty"`
	Context   string `json:"context,omitempty"`
}
