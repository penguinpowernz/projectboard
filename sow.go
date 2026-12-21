package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// A statement of work (SoW) belongs to a component, which can have several,
// each with a name: a description and phases, each with a description and
// its tasks. It is pasted in as JSON or built by hand on the SoW page
// (sowpage.go), where tasks can be ignored or dragged to another phase.
//
// The pasted JSON is read leniently, since it is often written by an agent
// or a person rather than by this program:
//
//	{
//	  "description": "What the work is",
//	  "phases": [
//	    {"name": "Phase 1", "description": "Groundwork",
//	     "tasks": ["Set up the repo", {"text": "Write the parser", "ignored": true}]}
//	  ]
//	}
//
// A phase's name may be given as "title" and a task's text as "title" or
// "name"; a task may be just a string. Any "id" in it is ignored: ids are
// made here, so pasted JSON can't clash with them.

// Limits on what is accepted, so that a huge or hostile paste (or board
// file) can't stall the UI.
const (
	sowMaxJSONBytes = 1 << 20 // pasted JSON
	sowMaxPhases    = 100
	sowMaxTasks     = 2000 // across all phases
	sowMaxText      = 4000 // runes in any one text field
	sowMaxName      = 80   // runes in a SoW's name
	sowMaxPerComp   = 100  // statements of work on one component
)

// sowDefaultName names a statement of work that came without one, e.g. the
// single one of a board saved before components could have several.
const sowDefaultName = "Statement of work"

// SoW is one of a component's statements of work.
type SoW struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	// Used is when it was last opened or changed (Unix seconds), so the
	// most recently used can be offered first.
	Used        int64       `json:"used,omitempty"`
	Description string      `json:"description,omitempty"`
	Phases      []*SoWPhase `json:"phases,omitempty"`
	// NoPhasePause turns off the pause between phases when the SoW is
	// played; by default (false) the run pauses after each phase.
	NoPhasePause bool `json:"no_phase_pause,omitempty"`
	// EndPrompt is a task sent to the agent at the end of each phase
	// (e.g. "review the code for bugs and security issues"); "" for none.
	EndPrompt string `json:"end_prompt,omitempty"`
	// Model and Effort are what the agent is started with for the SoW's
	// phases that don't choose their own; "" is the agent's last choice.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// SoWPhase is one phase of a statement of work.
type SoWPhase struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description,omitempty"`
	Tasks       []*SoWTask `json:"tasks,omitempty"`
	// Batch sends all of the phase's tasks as one prompt, telling the
	// agent to use subagents, instead of one task at a time.
	Batch bool `json:"batch,omitempty"`
	// Model and Effort override the SoW's for this phase; "" uses its.
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
	// EndSent is set once the SoW's EndPrompt has been done for the phase.
	EndSent bool `json:"end_sent,omitempty"`
	// Done is set by the user (the phase's checkbox), or by a run when the
	// phase finishes. A run skips a done phase, unless it is played from
	// that phase on purpose.
	Done bool `json:"done,omitempty"`
}

// pausesBetween reports whether a run pauses after each phase.
func (s *SoW) pausesBetween() bool { return s != nil && !s.NoPhasePause }

// choiceFor is the model and effort to start the agent with for phase p:
// the phase's own, else the SoW's, else def (the agent's last choice).
func (s *SoW) choiceFor(p *SoWPhase, def AgentChoice) AgentChoice {
	ch := def
	if s != nil {
		if s.Model != "" {
			ch.Model = s.Model
		}
		if s.Effort != "" {
			ch.Effort = s.Effort
		}
	}
	if p != nil {
		if p.Model != "" {
			ch.Model = p.Model
		}
		if p.Effort != "" {
			ch.Effort = p.Effort
		}
	}
	return ch.normalized()
}

// resetPhaseChoices sets every phase's model and effort to the SoW's.
func (s *SoW) resetPhaseChoices() {
	for _, p := range s.Phases {
		p.Model, p.Effort = s.Model, s.Effort
	}
}

// setAllBatch sets whether every phase is sent as one prompt (uses
// subagents).
func (s *SoW) setAllBatch(on bool) {
	for _, p := range s.Phases {
		p.Batch = on
	}
}

// SoWTask is one task of a phase. The user can mark it ignored, which
// leaves it where it is but out of the work.
type SoWTask struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	Description string `json:"description,omitempty"`
	Ignored     bool   `json:"ignored,omitempty"`
	// Done is set once the agent has finished the task when the statement
	// of work is played (sowrun.go), or by the user.
	Done bool `json:"done,omitempty"`
	// Session is the tmux session of the terminal the agent is working on
	// the task in, while the statement of work is played: set when the task
	// is sent, cleared when it is done or its terminal has gone. It is kept
	// with the board, so the task still shows as in progress, and its run
	// is tied back to the terminal, after the board restarts (sowrun.go).
	Session string `json:"session,omitempty"`
}

// inProgress reports whether the agent is working on t.
func (t *SoWTask) inProgress() bool { return t.Session != "" && !t.Done }

// empty reports whether there is nothing worth saving in s.
func (s *SoW) empty() bool {
	return s == nil || (strings.TrimSpace(s.Description) == "" && len(s.Phases) == 0)
}

// touch notes that s is being used now.
func (s *SoW) touch() { s.Used = time.Now().Unix() }

// summary is s's size in words, e.g. "2 phases · 5 tasks · 1 ignored".
func (s *SoW) summary() string {
	total, ignored, done := s.taskCounts()
	phases := 0
	if s != nil {
		phases = len(s.Phases)
	}
	sum := fmt.Sprintf("%d phase%s · %d task%s", phases, plural(phases), total, plural(total))
	if ignored > 0 {
		sum += fmt.Sprintf(" · %d ignored", ignored)
	}
	if done > 0 {
		sum += fmt.Sprintf(" · %d done", done)
	}
	return sum
}

// taskCount is how many tasks there are in all, and how many of them are
// ignored.
func (s *SoW) taskCount() (total, ignored int) {
	total, ignored, _ = s.taskCounts()
	return total, ignored
}

// taskCounts is taskCount with how many of the tasks are done.
func (s *SoW) taskCounts() (total, ignored, done int) {
	if s == nil {
		return 0, 0, 0
	}
	for _, p := range s.Phases {
		for _, t := range p.Tasks {
			total++
			if t.Ignored {
				ignored++
			}
			if t.Done {
				done++
			}
		}
	}
	return total, ignored, done
}

// Phase finds a phase by id, or nil.
func (s *SoW) Phase(id string) *SoWPhase {
	if s == nil {
		return nil
	}
	for _, p := range s.Phases {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// FindTask finds a task by id, with its phase and its index there.
func (s *SoW) FindTask(id string) (*SoWPhase, int, *SoWTask) {
	if s != nil {
		for _, p := range s.Phases {
			for i, t := range p.Tasks {
				if t.ID == id {
					return p, i, t
				}
			}
		}
	}
	return nil, -1, nil
}

// AddPhase appends an empty phase. A blank name becomes "Phase N".
func (s *SoW) AddPhase(name string) *SoWPhase {
	p := &SoWPhase{ID: newID(), Name: clipText(strings.TrimSpace(name))}
	if p.Name == "" {
		p.Name = fmt.Sprintf("Phase %d", len(s.Phases)+1)
	}
	s.Phases = append(s.Phases, p)
	return p
}

// RemovePhase deletes a phase with its tasks.
func (s *SoW) RemovePhase(id string) {
	out := s.Phases[:0]
	for _, p := range s.Phases {
		if p.ID != id {
			out = append(out, p)
		}
	}
	clear(s.Phases[len(out):])
	s.Phases = out
}

// MovePhase moves a phase one place up (dir < 0) or down (dir > 0),
// reporting whether it moved.
func (s *SoW) MovePhase(id string, dir int) bool {
	from := -1
	for i, p := range s.Phases {
		if p.ID == id {
			from = i
		}
	}
	to := from + 1
	if dir < 0 {
		to = from - 1
	}
	if from < 0 || to < 0 || to >= len(s.Phases) {
		return false
	}
	moveIndex(s.Phases, from, to)
	return true
}

// AddTask appends a task to the phase, giving nil for blank text.
func (p *SoWPhase) AddTask(text string) *SoWTask {
	text = clipText(strings.TrimSpace(text))
	if text == "" {
		return nil
	}
	t := &SoWTask{ID: newID(), Text: text}
	p.Tasks = append(p.Tasks, t)
	return t
}

// RemoveTask deletes a task wherever it is.
func (s *SoW) RemoveTask(id string) {
	p, i, _ := s.FindTask(id)
	if p == nil {
		return
	}
	p.Tasks = append(p.Tasks[:i], p.Tasks[i+1:]...)
}

// MoveTask takes the task out of its phase and puts it in phase toID at
// index (counted without the task, so it is where the task will end up;
// out of range is the end or the start). It reports whether it moved
// anything: false if the task or phase is missing, or it is already there.
func (s *SoW) MoveTask(taskID, toID string, index int) bool {
	from, i, t := s.FindTask(taskID)
	to := s.Phase(toID)
	if t == nil || to == nil {
		return false
	}
	rest := len(to.Tasks)
	if from == to {
		rest--
	}
	index = max(0, min(index, rest))
	if from == to && i == index {
		return false
	}
	from.Tasks = append(from.Tasks[:i], from.Tasks[i+1:]...)
	to.Tasks = append(to.Tasks, nil)
	copy(to.Tasks[index+1:], to.Tasks[index:])
	to.Tasks[index] = t
	return true
}

// normalize makes a statement of work read from a hand-edited or damaged
// board file safe to use: every phase and task gets an id, ids are unique
// (moves go by id), and nothing is nil.
func (s *SoW) normalize() {
	s.EndPrompt = clipText(s.EndPrompt)
	seen := map[string]bool{}
	fresh := func(id string) string {
		if id == "" || seen[id] {
			id = newID()
		}
		seen[id] = true
		return id
	}
	phases := s.Phases[:0]
	for _, p := range s.Phases {
		if p == nil {
			continue
		}
		p.ID = fresh(p.ID)
		tasks := p.Tasks[:0]
		for _, t := range p.Tasks {
			if t == nil {
				continue
			}
			t.ID = fresh(t.ID)
			tasks = append(tasks, t)
		}
		clear(p.Tasks[len(tasks):])
		p.Tasks = tasks
		phases = append(phases, p)
	}
	clear(s.Phases[len(phases):])
	s.Phases = phases
}

// clipName makes a SoW name of s: on one line, with its spaces tidied and
// cut to sowMaxName runes. It is "" if there is nothing in s.
func clipName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= sowMaxName {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:sowMaxName]))
}

// ----------------------------------------------- a component's SoWs

// FindSoW finds one of c's statements of work by id, or nil.
func (c *Context) FindSoW(id string) *SoW {
	if c != nil {
		for _, s := range c.SoWs {
			if s.ID == id {
				return s
			}
		}
	}
	return nil
}

// AddSoW makes an empty statement of work with the given name and adds it,
// as the most recently used. The name is required, and there is a limit to
// how many there can be.
func (c *Context) AddSoW(name string) (*SoW, error) {
	name = clipName(name)
	if name == "" {
		return nil, errors.New("a statement of work needs a name")
	}
	if len(c.SoWs) >= sowMaxPerComp {
		return nil, fmt.Errorf("too many statements of work (at most %d)", sowMaxPerComp)
	}
	s := &SoW{ID: newID(), Name: name}
	s.touch()
	c.SoWs = append(c.SoWs, s)
	return s, nil
}

// RemoveSoW deletes the statement of work with that id.
func (c *Context) RemoveSoW(id string) {
	if c == nil {
		return
	}
	out := c.SoWs[:0]
	for _, s := range c.SoWs {
		if s.ID != id {
			out = append(out, s)
		}
	}
	clear(c.SoWs[len(out):])
	c.SoWs = out
}

// RecentSoWs lists up to n of c's statements of work, the most recently
// used first. Of those used in the same second, the one added last is
// first.
func (c *Context) RecentSoWs(n int) []*SoW {
	if c == nil || n <= 0 {
		return nil
	}
	all := make([]*SoW, len(c.SoWs))
	for i, s := range c.SoWs {
		all[len(all)-1-i] = s
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Used > all[j].Used })
	return all[:min(n, len(all))]
}

// normalizeSoWs makes the statements of work read from a hand-edited or
// damaged board file safe to use: a board from before components had
// several has its one (in SoW) moved into SoWs, nothing is nil, and every
// one has an id (unique) and a name.
func (c *Context) normalizeSoWs() {
	if old := c.SoW; old != nil {
		c.SoW = nil
		if !old.empty() {
			c.SoWs = append(c.SoWs, old)
		}
	}
	seen := map[string]bool{}
	out := c.SoWs[:0]
	for _, s := range c.SoWs {
		if s == nil {
			continue
		}
		if s.ID == "" || seen[s.ID] {
			s.ID = newID()
		}
		seen[s.ID] = true
		if s.Name = clipName(s.Name); s.Name == "" {
			s.Name = sowDefaultName
		}
		s.normalize()
		out = append(out, s)
	}
	clear(c.SoWs[len(out):])
	c.SoWs = out
}

// clipText cuts text to sowMaxText runes.
func clipText(s string) string {
	if utf8.RuneCountInString(s) <= sowMaxText {
		return s
	}
	r := []rune(s)
	return string(r[:sowMaxText])
}

// ----------------------------------------------------------- reading JSON

// sowTaskIn is a task as pasted: a string, or an object.
type sowTaskIn struct {
	Text        string
	Description string
	Ignored     bool
}

func (t *sowTaskIn) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &t.Text)
	}
	var o struct {
		Text        string `json:"text"`
		Title       string `json:"title"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Ignored     bool   `json:"ignored"`
	}
	if err := json.Unmarshal(data, &o); err != nil {
		return err
	}
	t.Text = firstNonBlank(o.Text, o.Title, o.Name)
	t.Description, t.Ignored = o.Description, o.Ignored
	return nil
}

func firstNonBlank(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

type sowPhaseIn struct {
	Name        string      `json:"name"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Tasks       []sowTaskIn `json:"tasks"`
	Done        bool        `json:"done"`
}

type sowIn struct {
	Description string       `json:"description"`
	Phases      []sowPhaseIn `json:"phases"`
}

// parseSoW reads a statement of work from pasted JSON. Phases without a
// name are called "Phase N" and tasks without text are dropped; the ids
// are made fresh. It is an error for the JSON to be invalid, to have
// anything after the one value, to be too big, or to have neither a
// description nor a phase.
func parseSoW(data []byte) (*SoW, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("nothing to import: paste the statement of work's JSON")
	}
	if len(data) > sowMaxJSONBytes {
		return nil, fmt.Errorf("the JSON is too big (over %d KiB)", sowMaxJSONBytes>>10)
	}
	var in sowIn
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("not valid statement of work JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("not valid statement of work JSON: more after the first value")
	}
	if len(in.Phases) > sowMaxPhases {
		return nil, fmt.Errorf("too many phases (%d, at most %d)", len(in.Phases), sowMaxPhases)
	}
	s := &SoW{Description: clipText(strings.TrimSpace(in.Description))}
	tasks := 0
	for _, pi := range in.Phases {
		p := s.AddPhase(firstNonBlank(pi.Name, pi.Title))
		p.Description = clipText(strings.TrimSpace(pi.Description))
		p.Done = pi.Done
		for _, ti := range pi.Tasks {
			t := p.AddTask(ti.Text)
			if t == nil {
				continue
			}
			if tasks++; tasks > sowMaxTasks {
				return nil, fmt.Errorf("too many tasks (at most %d)", sowMaxTasks)
			}
			t.Description = clipText(strings.TrimSpace(ti.Description))
			t.Ignored = ti.Ignored
		}
	}
	if s.empty() {
		return nil, errors.New("the statement of work has no description and no phases")
	}
	return s, nil
}

// JSON is s as pretty JSON in the form parseSoW reads (less the ids, which
// are made again on import).
func (s *SoW) JSON() string {
	type task struct {
		Text        string `json:"text"`
		Description string `json:"description,omitempty"`
		Ignored     bool   `json:"ignored,omitempty"`
	}
	type phase struct {
		Name        string `json:"name"`
		Description string `json:"description,omitempty"`
		Done        bool   `json:"done,omitempty"`
		Tasks       []task `json:"tasks"`
	}
	out := struct {
		Description string  `json:"description"`
		Phases      []phase `json:"phases"`
	}{Description: s.Description, Phases: []phase{}}
	for _, p := range s.Phases {
		ph := phase{Name: p.Name, Description: p.Description, Done: p.Done, Tasks: []task{}}
		for _, t := range p.Tasks {
			ph.Tasks = append(ph.Tasks, task{t.Text, t.Description, t.Ignored})
		}
		out.Phases = append(out.Phases, ph)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(b)
}

// ------------------------------------------------------------ AI prompt

// sowAIPrompt is a prompt for an AI model that turns a markdown document
// into the JSON parseSoW reads. The user can view it from the paste dialog
// and copy it into an agent chat, with the document after it. The schema
// and limits are the ones above, so it can't drift from the parser (the
// example in it is checked by a test).
func sowAIPrompt() string {
	return fmt.Sprintf(`Turn the markdown document I give you into a statement of work (SoW) as one JSON object, for import into a project board.

Reply with only the JSON: no markdown fences, no commentary before or after it.

The JSON has this shape:

%s

Fields:
- "description" (string): what the work is, in a sentence or a short paragraph.
- "phases" (array): the stages of the work, in the order they are to be done.
  - "name" (string, required): a short phase name.
  - "description" (string, optional): what the phase is for.
  - "tasks" (array): the phase's tasks, in order. Each task is either a plain string (its text) or an object:
    - "text" (string, required): one concrete, actionable step.
    - "description" (string, optional): details, acceptance criteria or notes.
    - "ignored" (boolean, optional): true only if the document says the task is out of scope, skipped or already decided against. Leave it out otherwise.

Rules:
- Use only the keys above. Do not include ids: they are made on import.
- Group the document's headings, milestones or sections into phases; if it has no structure, make one phase. Turn its bullet points, checklist items and requirements into tasks. Do not invent work that is not in the document.
- Keep wording close to the document's. Text is plain text, not markdown.
- Limits: at most %d phases, %d tasks in all, and %d characters in any one text.
- The result must be valid JSON: double-quoted strings, no comments, no trailing commas.

The markdown document follows.

---
`, sowJSONExample, sowMaxPhases, sowMaxTasks, sowMaxText)
}
