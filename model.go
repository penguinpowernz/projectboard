package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

// Project groups components together and gives them a shared colour.
type Project struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"` // #rrggbb

	// ParentID makes this a sub-project of another project. Empty means a
	// top-level project.
	ParentID string `json:"parent_id,omitempty"`
}

// Component is a single path on disk shown as a card on the board.
type Component struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	ProjectID string `json:"project_id,omitempty"`

	// Per-component command overrides. Empty means use the board default.
	FilesCmd    string `json:"files_cmd,omitempty"`
	TerminalCmd string `json:"terminal_cmd,omitempty"`

	CustomLabel string `json:"custom_label,omitempty"`
	CustomCmd   string `json:"custom_cmd,omitempty"`

	// Env is KEY=VALUE lines given to terminals started under the
	// component (envvars.go).
	Env string `json:"env,omitempty"`
}

// Settings holds the board-wide default commands.
type Settings struct {
	FilesCmd    string `json:"files_cmd"`
	TerminalCmd string `json:"terminal_cmd"`
	CustomLabel string `json:"custom_label"`
	CustomCmd   string `json:"custom_cmd"`

	// GraphAbsolute turns off the graph's physics: nodes stay exactly where
	// they were put, at the positions kept in Board.GraphPos.
	GraphAbsolute bool `json:"graph_absolute,omitempty"`

	// AgentCmd is the coding agent an agent task is handed to (agent.go),
	// split into words on spaces, e.g. "claude" or "claude --model opus".
	// The task's text is added as one more argument. Empty means "claude".
	AgentCmd string `json:"agent_cmd,omitempty"`

	// PromptGuard asks, in a modal showing the full prompt, before any
	// prompt is sent to an agent (promptlog.go).
	PromptGuard bool `json:"prompt_guard,omitempty"`

	// ExtraContext is text (e.g. "never install an npm package") added to
	// the end of every prompt handed to an agent. Empty adds nothing.
	ExtraContext string `json:"extra_context,omitempty"`

	// AgentInOSTerminal starts agents in an OS terminal, through
	// AgentTerminalCmd, rather than in a tab of the embedded terminal page.
	AgentInOSTerminal bool `json:"agent_in_os_terminal,omitempty"`

	// AgentTerminalCmd opens an OS terminal running the agent. It runs with
	// sh -c in the component's folder, with the agent's argv as the
	// positional parameters ("$@"). Empty means defaultAgentTerminalCmd.
	AgentTerminalCmd string `json:"agent_terminal_cmd,omitempty"`

	// AgentReview and AgentCommit are the last choices in the agent start
	// dialog (agentoptions.go): ask the agent to review its changes for
	// bugs and security issues, and to commit them, when it is done.
	AgentReview bool `json:"agent_review,omitempty"`
	AgentCommit bool `json:"agent_commit,omitempty"`
	// AgentSubagents is the last choice to tell the agent to use subagents.
	AgentSubagents bool `json:"agent_subagents,omitempty"`

	// AgentModels are the models and effort levels the agent start dialog
	// offers, keyed by agent provider (agentmodels.go), e.g. "claude". A
	// provider missing here gets its defaults.
	AgentModels map[string]AgentModelConfig `json:"agent_models,omitempty"`
	// AgentLast is the model and effort last chosen, by agent provider.
	AgentLast map[string]AgentChoice `json:"agent_last,omitempty"`

	// RemoteAPI is the HTTP API the phone app talks to. It is off until
	// turned on in the settings.
	RemoteAPI RemoteAPISettings `json:"remote_api,omitempty"`
}

// RemoteAPISettings configures the HTTP API served to the phone app.
type RemoteAPISettings struct {
	Enabled bool `json:"enabled,omitempty"`
	// Addr is the listen address, e.g. ":8443".
	Addr string `json:"addr,omitempty"`
	// Devices are the paired phones.
	Devices []*RemoteDevice `json:"devices,omitempty"`
}

// RemoteDevice is a phone paired with the remote API. Only the hex SHA-256
// of its token is stored, never the token itself.
type RemoteDevice struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	TokenHash string    `json:"token_hash"`
	PairedAt  time.Time `json:"paired_at"`
	LastSeen  time.Time `json:"last_seen,omitempty"`
	LastAddr  string    `json:"last_addr,omitempty"`
}

// Defaults for the agent settings, used when they are left empty.
const (
	defaultAgentCmd         = "claude"
	defaultAgentTerminalCmd = `x-terminal-emulator -e "$@"`

	// defaultRemoteAddr is the remote API's listen address when none is
	// set. It stays loopback so turning the API on never exposes it by
	// surprise; the settings say to put a LAN or Tailscale address here.
	defaultRemoteAddr = "127.0.0.1:8765"
)

// GraphPoint is a node's position on the graph, in world units.
type GraphPoint struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

// GraphBox is a named rectangle drawn on the graph (graphboxes.go), in
// world units: (X, Y) is its top-left corner.
type GraphBox struct {
	ID   string  `json:"id"`
	Name string  `json:"name,omitempty"`
	X    float32 `json:"x"`
	Y    float32 `json:"y"`
	W    float32 `json:"w"`
	H    float32 `json:"h"`
}

// Board is everything that gets persisted.
type Board struct {
	Settings   Settings     `json:"settings"`
	Projects   []*Project   `json:"projects"`
	Components []*Component `json:"components"`

	// GraphPos is where each graph node sits, keyed by node id ("p:<id>"
	// for a project, "c:<id>" for a component). Used in absolute mode.
	GraphPos map[string]GraphPoint `json:"graph_positions,omitempty"`

	// Couplings are the service-level links drawn on the Service Coupling
	// graph: each joins two components that talk to each other.
	Couplings []Coupling `json:"couplings,omitempty"`

	// GraphBoxes are the named boxes drawn on the graph.
	GraphBoxes []*GraphBox `json:"graph_boxes,omitempty"`

	// Contexts holds the context drawer's notes, tasks, wiki page etc. for
	// each project and component, keyed like GraphPos ("p:<id>" or
	// "c:<id>").
	Contexts map[string]*Context `json:"contexts,omitempty"`

	path string

	// seenMu guards RemoteDevice.LastSeen/LastAddr, which the remote API
	// updates from its own goroutines while Save marshals the board.
	seenMu sync.Mutex

	// writeMu serialises board file writes; writeSeq numbers snapshots.
	writeMu  sync.Mutex
	writeSeq uint64
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func defaultSettings() Settings {
	s := Settings{
		FilesCmd:    `xdg-open "$COMP_PATH"`,
		TerminalCmd: `cd "$COMP_PATH" && x-terminal-emulator`,
		CustomLabel: "Editor",
		CustomCmd:   `code "$COMP_PATH"`,
	}
	if _, err := exec.LookPath("cosmic-files"); err == nil {
		s.FilesCmd = `cosmic-files "$COMP_PATH"`
	}
	if _, err := exec.LookPath("cosmic-term"); err == nil {
		s.TerminalCmd = `cd "$COMP_PATH" && cosmic-term`
	}
	return s
}

func boardPath() string {
	if p := os.Getenv("PROJECTBOARD_FILE"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "projectboard", "board.json")
}

func loadBoard(path string) (*Board, error) {
	b := &Board{Settings: defaultSettings(), path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, b); err != nil {
		return nil, err
	}
	b.path = path
	b.fixParents()
	for _, c := range b.Contexts {
		if c != nil {
			c.normalizeSoWs()
		}
	}
	b.PruneContexts()
	return b, nil
}

// fixParents drops parent links that point at missing projects or form a
// cycle, so a hand-edited or damaged board still loads as a proper tree.
func (b *Board) fixParents() {
	for _, p := range b.Projects {
		if p.ParentID == "" {
			continue
		}
		if b.Project(p.ParentID) == nil || b.IsAncestor(p.ID, p.ParentID) {
			p.ParentID = ""
		}
	}
}

// TouchRemoteDevice records that the paired device id was just seen at addr.
// It only updates memory: the new values reach board.json the next time the
// board is saved for some other reason, so polling doesn't rewrite the file
// every few seconds. It reports whether the device exists.
func (b *Board) TouchRemoteDevice(id, addr string, now time.Time) bool {
	b.seenMu.Lock()
	defer b.seenMu.Unlock()
	for _, d := range b.Settings.RemoteAPI.Devices {
		if d.ID == id {
			d.LastSeen = now
			d.LastAddr = addr
			return true
		}
	}
	return false
}

func (b *Board) Save() error {
	b.seenMu.Lock()
	data, err := json.MarshalIndent(b, "", "  ")
	b.seenMu.Unlock()
	if err != nil {
		return err
	}
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	b.writeSeq++
	return b.writeFile(data)
}

// SaveAsync snapshots the board now and writes it on a background goroutine,
// so fsyncs don't stall the UI. Writes are serialised and a snapshot that a
// newer one has overtaken is dropped. done (may be nil) gets the result.
func (b *Board) SaveAsync(done func(error)) {
	b.seenMu.Lock()
	data, err := json.MarshalIndent(b, "", "  ")
	b.seenMu.Unlock()
	if err != nil {
		if done != nil {
			done(err)
		}
		return
	}
	b.writeMu.Lock()
	b.writeSeq++
	seq := b.writeSeq
	b.writeMu.Unlock()
	go func() {
		b.writeMu.Lock()
		defer b.writeMu.Unlock()
		var err error
		if seq == b.writeSeq { // else a newer snapshot will be written
			err = b.writeFile(data)
		}
		if done != nil {
			done(err)
		}
	}()
}

// writeFile atomically replaces the board file with data. Caller holds writeMu.
func (b *Board) writeFile(data []byte) error {
	// Write through symlinks: update the real target, not the link.
	target := b.path
	if real, err := filepath.EvalSymlinks(b.path); err == nil {
		target = real
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Keep the mode of an existing board; new boards are private.
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(target); err == nil {
		mode = fi.Mode().Perm()
	}
	f, err := os.CreateTemp(dir, ".board-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	fail := func(err error) error {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Chmod(mode); err != nil {
		return fail(err)
	}
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func (b *Board) Project(id string) *Project {
	if id == "" {
		return nil
	}
	for _, p := range b.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// IsAncestor reports whether project ancestorID is id itself or one of the
// projects above id. Walking stops on a repeat, so a corrupt cycle can't
// loop forever.
func (b *Board) IsAncestor(ancestorID, id string) bool {
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		if id == ancestorID {
			return true
		}
		seen[id] = true
		p := b.Project(id)
		if p == nil {
			return false
		}
		id = p.ParentID
	}
	return false
}

// CanSetParent reports whether project id may be moved under parentID
// without becoming its own ancestor. An empty parentID is always allowed.
func (b *Board) CanSetParent(id, parentID string) bool {
	if parentID == "" {
		return true
	}
	if b.Project(parentID) == nil {
		return false
	}
	return id == "" || !b.IsAncestor(id, parentID)
}

// SubProjects returns the direct sub-projects of id in board order; an
// empty id gives the top-level projects.
func (b *Board) SubProjects(id string) []*Project {
	var out []*Project
	for _, p := range b.Projects {
		if p.ParentID == id {
			out = append(out, p)
		}
	}
	return out
}

// ProjectPath returns the names from the top-level project down to p,
// e.g. ["Work", "Website"].
func (b *Board) ProjectPath(p *Project) []string {
	var names []string
	seen := map[string]bool{}
	for p != nil && !seen[p.ID] {
		seen[p.ID] = true
		names = append([]string{p.Name}, names...)
		p = b.Project(p.ParentID)
	}
	return names
}

// TreeProject is a project with its depth in the project tree.
type TreeProject struct {
	*Project
	Depth int
}

// ProjectTree lists every project depth-first, each parent followed by its
// sub-projects, keeping board order among siblings.
func (b *Board) ProjectTree() []TreeProject {
	out := make([]TreeProject, 0, len(b.Projects))
	seen := map[string]bool{}
	var walk func(parentID string, depth int)
	walk = func(parentID string, depth int) {
		for _, p := range b.Projects {
			if p.ParentID != parentID || seen[p.ID] {
				continue
			}
			seen[p.ID] = true
			out = append(out, TreeProject{p, depth})
			walk(p.ID, depth+1)
		}
	}
	walk("", 0)
	// Anything unreachable (a dangling parent link) is shown at the top.
	for _, p := range b.Projects {
		if !seen[p.ID] {
			seen[p.ID] = true
			out = append(out, TreeProject{p, 0})
			walk(p.ID, 1)
		}
	}
	return out
}

// RemoveProject deletes a project. Its components become unassigned and its
// sub-projects move up to the deleted project's parent.
func (b *Board) RemoveProject(id string) {
	parentID := ""
	if p := b.Project(id); p != nil {
		parentID = p.ParentID
	}
	for _, p := range b.Projects {
		if p.ParentID == id {
			p.ParentID = parentID
		}
	}
	out := b.Projects[:0]
	for _, p := range b.Projects {
		if p.ID != id {
			out = append(out, p)
		}
	}
	b.Projects = out
	delete(b.GraphPos, "p:"+id)
	delete(b.Contexts, "p:"+id)
	for _, c := range b.Components {
		if c.ProjectID == id {
			c.ProjectID = ""
		}
	}
}

func (b *Board) RemoveComponent(id string) {
	out := b.Components[:0]
	for _, c := range b.Components {
		if c.ID != id {
			out = append(out, c)
		}
	}
	b.Components = out
	delete(b.GraphPos, "c:"+id)
	delete(b.GraphPos, "k:"+id)
	delete(b.Contexts, "c:"+id)
	b.dropCouplings(id)
}

// Coupling is a service-level link between two components.
type Coupling struct {
	A string `json:"a"`
	B string `json:"b"`
}

func (c Coupling) joins(x, y string) bool {
	return (c.A == x && c.B == y) || (c.A == y && c.B == x)
}

// Coupled reports whether components a and b are linked.
func (b *Board) Coupled(x, y string) bool {
	for _, c := range b.Couplings {
		if c.joins(x, y) {
			return true
		}
	}
	return false
}

// ToggleCoupling links components x and y, or unlinks them if they already
// are, and reports whether they are linked afterwards. A component can't be
// linked to itself.
func (b *Board) ToggleCoupling(x, y string) bool {
	if x == y {
		return false
	}
	if b.Coupled(x, y) {
		out := b.Couplings[:0]
		for _, c := range b.Couplings {
			if !c.joins(x, y) {
				out = append(out, c)
			}
		}
		b.Couplings = out
		return false
	}
	b.Couplings = append(b.Couplings, Coupling{A: x, B: y})
	return true
}

// dropCouplings removes every link to component id.
func (b *Board) dropCouplings(id string) {
	out := b.Couplings[:0]
	for _, c := range b.Couplings {
		if c.A != id && c.B != id {
			out = append(out, c)
		}
	}
	b.Couplings = out
}

// Context is what the context drawer keeps for one project or component.
type Context struct {
	Notes      []*ContextItem `json:"notes,omitempty"`
	Tasks      []*ContextItem `json:"tasks,omitempty"`
	AgentTasks []*ContextItem `json:"agent_tasks,omitempty"`
	Research   []*ContextItem `json:"research,omitempty"`
	Reminders  []*ContextItem `json:"reminders,omitempty"`
	Wiki       string         `json:"wiki,omitempty"` // freeform markdown
	// Daemons are the component's binaries set up to run as children of
	// the app (daemons.go). Only the specs are saved, never running state.
	Daemons []*DaemonSpec `json:"daemons,omitempty"`
	// SoWs are the component's statements of work (sow.go).
	SoWs []*SoW `json:"sows,omitempty"`
	// SoW is the one statement of work that a board saved before there
	// could be several has. Loading moves it into SoWs (normalizeSoWs); it
	// is never set otherwise, so it is never saved again.
	SoW *SoW `json:"sow,omitempty"`
}

// ContextItem is one entry in a context list.
type ContextItem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
	// Created is when the item was added (Unix seconds); 0 for items made
	// before it was kept. Notes are shown newest first by it (notes.go).
	Created int64 `json:"created,omitempty"`
	// ClosedAt is when the item was last ticked done (Unix seconds), so
	// done agent tasks can be listed most recently closed first.
	ClosedAt int64 `json:"closed_at,omitempty"`
	// Agent is the model and effort an agent task was last started with
	// (nil if never), the start dialog's preset for it.
	Agent *AgentChoice `json:"agent,omitempty"`

	// Reminder fields (reminders.go), all optional so older boards load
	// unchanged: Due is the due date (Unix seconds, 0 for none),
	// RemindBefore the minutes before it to remind at (e.g. 1440, 480, 10),
	// Channels where to deliver ("desktop", "phone", "sms"; none means
	// desktop) and Fired the offsets already delivered, so a restart
	// doesn't repeat them.
	Due          int64    `json:"due,omitempty"`
	RemindBefore []int    `json:"remind_before,omitempty"`
	Channels     []string `json:"channels,omitempty"`
	Fired        []int    `json:"fired,omitempty"`
}

// setDone ticks it done or open, noting when it was closed.
func (it *ContextItem) setDone(done bool) {
	if done && !it.Done {
		it.ClosedAt = time.Now().Unix()
	}
	if !done {
		it.ClosedAt = 0
	}
	it.Done = done
}

// empty reports whether there is nothing worth saving in c.
func (c *Context) empty() bool {
	return c == nil || len(c.Notes)+len(c.Tasks)+len(c.AgentTasks)+len(c.Research)+len(c.Reminders)+len(c.Daemons) == 0 && c.Wiki == "" && len(c.SoWs) == 0 && c.SoW.empty()
}

// ContextFor returns the context stored under key ("p:<id>" or "c:<id>"),
// or nil if there is none yet.
func (b *Board) ContextFor(key string) *Context {
	return b.Contexts[key]
}

// EnsureContext returns the context under key, creating it if needed.
func (b *Board) EnsureContext(key string) *Context {
	if c := b.Contexts[key]; c != nil {
		return c
	}
	if b.Contexts == nil {
		b.Contexts = map[string]*Context{}
	}
	c := &Context{}
	b.Contexts[key] = c
	return c
}

// PruneContexts drops empty contexts and those of projects or components
// that are no longer on the board, so the saved file doesn't collect junk.
func (b *Board) PruneContexts() {
	for k, c := range b.Contexts {
		if c.empty() || !b.hasContextOwner(k) {
			delete(b.Contexts, k)
		}
	}
}

// hasContextOwner reports whether key names a project or component that
// is on the board.
func (b *Board) hasContextOwner(key string) bool {
	if len(key) < 3 || key[1] != ':' {
		return false
	}
	id := key[2:]
	switch key[0] {
	case 'p':
		return b.Project(id) != nil
	case 'c':
		for _, c := range b.Components {
			if c.ID == id {
				return true
			}
		}
	}
	return false
}

// RemoveGraphBox takes the graph box with the given id off the board.
func (b *Board) RemoveGraphBox(id string) {
	out := b.GraphBoxes[:0]
	for _, x := range b.GraphBoxes {
		if x.ID != id {
			out = append(out, x)
		}
	}
	clear(b.GraphBoxes[len(out):])
	b.GraphBoxes = out
}

// SetGraphPos records where graph node id sits.
func (b *Board) SetGraphPos(id string, x, y float32) {
	if b.GraphPos == nil {
		b.GraphPos = map[string]GraphPoint{}
	}
	b.GraphPos[id] = GraphPoint{x, y}
}

// The order of Components and Projects in the saved board is their display
// order; these move one item to where another is, keeping the rest in order.

// MoveComponent moves component id to the position of component targetID.
func (b *Board) MoveComponent(id, targetID string) {
	from, to := -1, -1
	for i, c := range b.Components {
		switch c.ID {
		case id:
			from = i
		case targetID:
			to = i
		}
	}
	moveIndex(b.Components, from, to)
}

// MoveProject moves project id to the position of project targetID.
func (b *Board) MoveProject(id, targetID string) {
	from, to := -1, -1
	for i, p := range b.Projects {
		switch p.ID {
		case id:
			from = i
		case targetID:
			to = i
		}
	}
	moveIndex(b.Projects, from, to)
}

// Effective commands, falling back to board defaults.
func (b *Board) FilesCmd(c *Component) string {
	if c.FilesCmd != "" {
		return c.FilesCmd
	}
	return b.Settings.FilesCmd
}

func (b *Board) TerminalCmd(c *Component) string {
	if c.TerminalCmd != "" {
		return c.TerminalCmd
	}
	return b.Settings.TerminalCmd
}

func (b *Board) CustomCmd(c *Component) string {
	if c.CustomCmd != "" {
		return c.CustomCmd
	}
	return b.Settings.CustomCmd
}

func (b *Board) CustomLabel(c *Component) string {
	if c.CustomCmd != "" && c.CustomLabel != "" {
		return c.CustomLabel
	}
	if c.CustomCmd != "" {
		return "Custom"
	}
	if b.Settings.CustomLabel != "" {
		return b.Settings.CustomLabel
	}
	return "Custom"
}

// AgentArgv is the command line that starts the configured agent on a task:
// the agent command's words, then the task text as a single argument. A
// text starting with "-" comes after "--", so the agent can't take it for
// an option. It gives nil for a blank task.
func (b *Board) AgentArgv(task string) []string { return b.AgentArgvWith(task, AgentChoice{}) }

// AgentArgvWith is AgentArgv with the agent's flags for the model and
// effort ch (agentmodels.go) after the agent command's words.
func (b *Board) AgentArgvWith(task string, ch AgentChoice) []string {
	task = strings.TrimSpace(task)
	if task == "" {
		return nil
	}
	argv := strings.Fields(b.Settings.AgentCmd)
	if len(argv) == 0 {
		argv = []string{defaultAgentCmd}
	}
	argv = append(argv, b.agentChoiceArgs(ch)...)
	if strings.HasPrefix(task, "-") {
		argv = append(argv, "--")
	}
	return append(argv, task)
}

// AgentTerminalCmd is the command line that opens an OS terminal running
// an agent, falling back to the default.
func (b *Board) AgentTerminalCmd() string {
	if cmd := strings.TrimSpace(b.Settings.AgentTerminalCmd); cmd != "" {
		return cmd
	}
	return defaultAgentTerminalCmd
}

// WithExtraContext is prompt followed by the extra context setting, if any.
func (s Settings) WithExtraContext(prompt string) string {
	return remoteapi.WithExtraContext(prompt, s.ExtraContext)
}
