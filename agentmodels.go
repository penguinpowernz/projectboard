package main

import (
	"reflect"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// Models and effort levels an agent task can be started with. Every agent
// provider (the agent command's program name, e.g. "claude") has its own
// list of models and effort levels, configurable in the settings
// (Settings.AgentModels), and its own way of turning the chosen ones into
// command line arguments (agentProvider.args). An agent with no provider
// entry gets no model or effort choice.

// AgentModel is one model offered for an agent: Label is shown, ID is
// passed to the agent. An ID of "" or "default" passes no model flag, so
// the agent uses its own default.
type AgentModel struct {
	Label string `json:"label"`
	ID    string `json:"id"`
}

// AgentModelConfig is what the agent start dialog offers for one provider:
// the models (picked from a list) and the effort levels (picked with a
// slider, lowest first). An effort level of "default" passes no effort
// flag.
type AgentModelConfig struct {
	Models  []AgentModel `json:"models"`
	Efforts []string     `json:"efforts"`
}

// AgentChoice is the model ID and effort level an agent is started with;
// empty means the agent's default (no flag).
type AgentChoice struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// normalized is ch with "default" (in any case) and blanks made empty.
func (ch AgentChoice) normalized() AgentChoice {
	return AgentChoice{Model: choiceValue(ch.Model), Effort: choiceValue(ch.Effort)}
}

// choiceValue is v trimmed, or "" if it means the default.
func choiceValue(v string) string {
	v = strings.TrimSpace(v)
	if strings.EqualFold(v, "default") {
		return ""
	}
	return v
}

// agentProvider is an agent the board knows how to pass a model and an
// effort level to.
type agentProvider struct {
	label    string                     // e.g. "Claude Code", for the settings
	defaults func() AgentModelConfig    // offered when the settings have none
	args     func(AgentChoice) []string // the flags for a normalized choice
}

// agentProviders are keyed by the agent command's program name (agentName).
// More (e.g. "codex", local models) go here.
var agentProviders = map[string]agentProvider{
	"claude": {label: "Claude Code", defaults: claudeModelDefaults, args: claudeArgs},
}

// agentProviderKeys are agentProviders' keys, sorted.
func agentProviderKeys() []string {
	keys := make([]string, 0, len(agentProviders))
	for k := range agentProviders {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func claudeModelDefaults() AgentModelConfig {
	return AgentModelConfig{
		Models: []AgentModel{
			{Label: "Default", ID: ""},
			{Label: "Sonnet 4.8", ID: "claude-sonnet-4-8"},
			{Label: "Sonnet 5.5", ID: "claude-sonnet-5-5"},
			{Label: "Opus 4.8", ID: "claude-opus-4-8"},
			{Label: "Opus 5.5", ID: "claude-opus-5-5"},
		},
		Efforts: []string{"default", "low", "medium", "high", "xhigh", "max"},
	}
}

// claudeArgs are Claude Code's flags for ch: --model and --effort.
func claudeArgs(ch AgentChoice) []string {
	var args []string
	if ch.Model != "" {
		args = append(args, "--model", ch.Model)
	}
	if ch.Effort != "" {
		args = append(args, "--effort", ch.Effort)
	}
	return args
}

// agentProviderKey is the key of the configured agent in agentProviders
// (whether it has an entry or not).
func (b *Board) agentProviderKey() string { return agentName(b) }

// AgentModelConfig is what the start dialog offers for the agent provider
// key: the settings' lists, else the provider's defaults (none for an
// unknown provider).
func (b *Board) AgentModelConfig(key string) AgentModelConfig {
	if c, ok := b.Settings.AgentModels[key]; ok {
		return c
	}
	if p, ok := agentProviders[key]; ok {
		return p.defaults()
	}
	return AgentModelConfig{}
}

// agentChoiceArgs are the configured agent's flags for ch (nil for an
// agent with no provider entry, or the default choice).
func (b *Board) agentChoiceArgs(ch AgentChoice) []string {
	p, ok := agentProviders[b.agentProviderKey()]
	if !ok {
		return nil
	}
	return p.args(ch.normalized())
}

// lastAgentChoice is the model and effort last chosen for the configured
// agent, the start dialog's preset for a task that has none.
func (b *Board) lastAgentChoice() AgentChoice {
	return b.Settings.AgentLast[b.agentProviderKey()]
}

// modelIndex is the index in models of the model with ID id, else of the
// first default model, else 0.
func modelIndex(models []AgentModel, id string) int {
	id = choiceValue(id)
	def := -1
	for i, m := range models {
		mid := choiceValue(m.ID)
		if mid == id {
			return i
		}
		if def < 0 && mid == "" {
			def = i
		}
	}
	return max(def, 0)
}

// effortIndex is the index in efforts of level, else of the first
// default level, else 0.
func effortIndex(efforts []string, level string) int {
	level = choiceValue(level)
	def := -1
	for i, e := range efforts {
		e = choiceValue(e)
		if strings.EqualFold(e, level) {
			return i
		}
		if def < 0 && e == "" {
			def = i
		}
	}
	return max(def, 0)
}

// formatAgentModels is models as the settings edit them: one per line,
// "Label = id", with "default" for an empty ID.
func formatAgentModels(models []AgentModel) string {
	lines := make([]string, len(models))
	for i, m := range models {
		id := choiceValue(m.ID)
		if id == "" {
			id = "default"
		}
		lines[i] = strings.TrimSpace(m.Label) + " = " + id
	}
	return strings.Join(lines, "\n")
}

// parseAgentModels reads formatAgentModels' format back. A line with no
// "=" is both label and ID; blank lines are skipped. An ID of "default"
// becomes "".
func parseAgentModels(text string) []AgentModel {
	var models []AgentModel
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		label, id, found := strings.Cut(line, "=")
		label, id = strings.TrimSpace(label), strings.TrimSpace(id)
		if !found {
			id = label
		}
		if label == "" {
			label = id
		}
		if label == "" {
			continue
		}
		models = append(models, AgentModel{Label: label, ID: choiceValue(id)})
	}
	return models
}

// formatAgentEfforts is efforts as the settings edit them, comma
// separated.
func formatAgentEfforts(efforts []string) string { return strings.Join(efforts, ", ") }

// parseAgentEfforts reads a comma (or space) separated list of effort
// levels, lowest first.
func parseAgentEfforts(text string) []string {
	var efforts []string
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
		efforts = append(efforts, f)
	}
	return efforts
}

// effortLabel is how an effort level is shown in the start dialog.
func effortLabel(level string) string {
	if choiceValue(level) == "" {
		return "default"
	}
	return level
}

// agentModelSettingsForm is the settings dialog's part for the models and
// effort levels of each agent provider: a list of models ("Label = id",
// one per line) and the effort levels, lowest first, for each.
type agentModelSettingsForm struct {
	items []*widget.FormItem
	save  func() // stores the edited lists in the settings
}

// agentModelSettings builds the settings dialog's model and effort fields.
// Lists left as the provider's defaults (or blanked) are not stored, so
// they follow the defaults.
func (u *ui) agentModelSettings() agentModelSettingsForm {
	var f agentModelSettingsForm
	var saves []func()
	for _, key := range agentProviderKeys() {
		key, p := key, agentProviders[key]
		cfg := u.board.AgentModelConfig(key)
		def := p.defaults()
		models := newEscEntry()
		models.MultiLine = true
		models.Wrapping = fyne.TextWrapOff
		models.SetMinRowsVisible(min(max(len(cfg.Models), 2), 8))
		models.SetText(formatAgentModels(cfg.Models))
		models.SetPlaceHolder(formatAgentModels(def.Models))
		efforts := newEscEntry()
		efforts.SetText(formatAgentEfforts(cfg.Efforts))
		efforts.SetPlaceHolder(formatAgentEfforts(def.Efforts))
		f.items = append(f.items,
			widget.NewFormItem(p.label+" models", models),
			widget.NewFormItem(p.label+" efforts", efforts))
		saves = append(saves, func() {
			u.board.setAgentModelConfig(key, models.Text, efforts.Text)
		})
	}
	f.save = func() {
		for _, s := range saves {
			s()
		}
	}
	return f
}

// setAgentModelConfig stores the settings' edited model and effort lists
// for provider key: blank ones mean the defaults, and lists that are the
// defaults are not stored.
func (b *Board) setAgentModelConfig(key, modelsText, effortsText string) {
	p, ok := agentProviders[key]
	if !ok {
		return
	}
	def := p.defaults()
	cfg := AgentModelConfig{Models: parseAgentModels(modelsText), Efforts: parseAgentEfforts(effortsText)}
	if strings.TrimSpace(modelsText) == "" {
		cfg.Models = def.Models
	}
	if strings.TrimSpace(effortsText) == "" {
		cfg.Efforts = def.Efforts
	}
	if reflect.DeepEqual(cfg, def) {
		delete(b.Settings.AgentModels, key)
		if len(b.Settings.AgentModels) == 0 {
			b.Settings.AgentModels = nil
		}
		return
	}
	if b.Settings.AgentModels == nil {
		b.Settings.AgentModels = map[string]AgentModelConfig{}
	}
	b.Settings.AgentModels[key] = cfg
}
