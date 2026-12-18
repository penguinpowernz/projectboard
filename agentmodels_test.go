package main

import (
	"reflect"
	"testing"
)

func TestAgentArgvWith(t *testing.T) {
	b := &Board{}
	got := b.AgentArgvWith("do it", AgentChoice{Model: "claude-opus-5-5", Effort: "xhigh"})
	if want := []string{"claude", "--model", "claude-opus-5-5", "--effort", "xhigh", "do it"}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
	if got := b.AgentArgvWith("do it", AgentChoice{Model: "default", Effort: " Default "}); !reflect.DeepEqual(got, []string{"claude", "do it"}) {
		t.Errorf("default choice argv = %q, want no flags", got)
	}
	got = b.AgentArgvWith("-x", AgentChoice{Effort: "low"})
	if want := []string{"claude", "--effort", "low", "--", "-x"}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
	b.Settings.AgentCmd = "/opt/bin/claude --verbose"
	got = b.AgentArgvWith("do it", AgentChoice{Model: "opus"})
	if want := []string{"/opt/bin/claude", "--verbose", "--model", "opus", "do it"}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
	b.Settings.AgentCmd = "myagent"
	if got := b.AgentArgvWith("do it", AgentChoice{Model: "opus", Effort: "max"}); !reflect.DeepEqual(got, []string{"myagent", "do it"}) {
		t.Errorf("unknown agent argv = %q, want no flags", got)
	}
}

func TestAgentModelConfigDefaults(t *testing.T) {
	b := &Board{}
	cfg := b.AgentModelConfig("claude")
	var labels []string
	for _, m := range cfg.Models {
		labels = append(labels, m.Label)
	}
	if want := []string{"Default", "Sonnet 4.8", "Sonnet 5.5", "Opus 4.8", "Opus 5.5"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("models = %q, want %q", labels, want)
	}
	if want := []string{"default", "low", "medium", "high", "xhigh", "max"}; !reflect.DeepEqual(cfg.Efforts, want) {
		t.Errorf("efforts = %q, want %q", cfg.Efforts, want)
	}
	if cfg := b.AgentModelConfig("nope"); len(cfg.Models) != 0 || len(cfg.Efforts) != 0 {
		t.Errorf("unknown provider config = %+v, want none", cfg)
	}
}

func TestAgentModelsFormatParse(t *testing.T) {
	def := claudeModelDefaults()
	if got := parseAgentModels(formatAgentModels(def.Models)); !reflect.DeepEqual(got, def.Models) {
		t.Errorf("models round trip = %+v", got)
	}
	got := parseAgentModels("  Fast = claude-haiku \n\nopus\n = sonnet\nDefault=default\n")
	want := []AgentModel{{"Fast", "claude-haiku"}, {"opus", "opus"}, {"sonnet", "sonnet"}, {"Default", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parsed = %+v, want %+v", got, want)
	}
	if got := parseAgentEfforts(formatAgentEfforts(def.Efforts)); !reflect.DeepEqual(got, def.Efforts) {
		t.Errorf("efforts round trip = %q", got)
	}
	if got := parseAgentEfforts(" low,high  max,,"); !reflect.DeepEqual(got, []string{"low", "high", "max"}) {
		t.Errorf("efforts = %q", got)
	}
}

func TestSetAgentModelConfig(t *testing.T) {
	b := &Board{}
	def := claudeModelDefaults()
	b.setAgentModelConfig("claude", formatAgentModels(def.Models), formatAgentEfforts(def.Efforts))
	if b.Settings.AgentModels != nil {
		t.Errorf("defaults stored: %+v", b.Settings.AgentModels)
	}
	b.setAgentModelConfig("claude", "Opus = opus", "")
	want := AgentModelConfig{Models: []AgentModel{{"Opus", "opus"}}, Efforts: def.Efforts}
	if got := b.AgentModelConfig("claude"); !reflect.DeepEqual(got, want) {
		t.Errorf("config = %+v, want %+v", got, want)
	}
	b.setAgentModelConfig("claude", "", "")
	if b.Settings.AgentModels != nil {
		t.Errorf("blank lists stored: %+v", b.Settings.AgentModels)
	}
	b.setAgentModelConfig("nope", "x", "y")
	if b.Settings.AgentModels != nil {
		t.Errorf("unknown provider stored: %+v", b.Settings.AgentModels)
	}
}

func TestModelEffortIndex(t *testing.T) {
	def := claudeModelDefaults()
	if i := modelIndex(def.Models, "claude-opus-4-8"); i != 3 {
		t.Errorf("modelIndex = %d", i)
	}
	if i := modelIndex(def.Models, "gone"); i != 0 {
		t.Errorf("modelIndex of unknown = %d, want the default's", i)
	}
	if i := modelIndex([]AgentModel{{"A", "a"}, {"Default", ""}}, ""); i != 1 {
		t.Errorf("modelIndex of default = %d, want 1", i)
	}
	if i := effortIndex(def.Efforts, "HIGH"); i != 3 {
		t.Errorf("effortIndex = %d", i)
	}
	if i := effortIndex([]string{"low", "high"}, ""); i != 0 {
		t.Errorf("effortIndex with no default = %d, want 0", i)
	}
}
