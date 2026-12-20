// Package remoteapi holds the JSON wire types and the prompt builder shared
// by the desktop board's HTTP API and the phone app. It must not import Fyne.
package remoteapi

// APIVersion is the value of Ping.API.
const APIVersion = 1

// AppName is the value of Ping.App.
const AppName = "projectboard"

// Task status values (Task.Status, Terminal.State uses the hook subset).
const (
	StatusWaiting   = "waiting"   // open, in no terminal
	StatusDone      = "done"      // ticked done, in no terminal
	StatusRunning   = "running"   // in a terminal, no hook state yet
	StatusActive    = "active"    // agent working
	StatusIdle      = "idle"      // agent finished its turn
	StatusAttention = "attention" // agent needs attention
)

// Error is the body of every non-2xx answer.
type Error struct {
	Error string `json:"error"`
}

// Ping is the answer to GET /api/v1/ping.
type Ping struct {
	App string `json:"app"`
	API int    `json:"api"`
}

// PairRequest is the body of POST /api/v1/pair. Msg is the phone's first
// PAKE message.
type PairRequest struct {
	Name string `json:"name"`
	Msg  []byte `json:"msg"`
}

// PairResponse answers PairRequest with the desktop's PAKE message.
type PairResponse struct {
	PairID string `json:"pair_id"`
	Msg    []byte `json:"msg"`
}

// PairConfirmRequest is the body of POST /api/v1/pair/{pair_id}/confirm.
// MAC is HMAC(key, "phone").
type PairConfirmRequest struct {
	MAC []byte `json:"mac"`
}

// PairConfirmResponse carries the new device's credentials. MAC is
// HMAC(key, "desktop") and Token is sealed with AES-GCM under a key derived
// from the session key.
type PairConfirmResponse struct {
	DeviceID string `json:"device_id"`
	Token    []byte `json:"token"`
	MAC      []byte `json:"mac"`
}

// Project is a project in the board's project tree.
type Project struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Colour string `json:"colour,omitempty"`
	Parent string `json:"parent,omitempty"`
}

// Component is a component as the phone lists it.
type Component struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Path      string `json:"path"` // shown with ~
	ProjectID string `json:"project_id,omitempty"`
	Open      int    `json:"open"`            // open agent task count
	Running   int    `json:"running"`         // tasks in a terminal
	Worst     string `json:"worst,omitempty"` // the busiest task status, "" when none
}

// Board is the answer to GET /api/v1/board. Projects are in tree order.
type Board struct {
	Projects   []Project   `json:"projects"`
	Components []Component `json:"components"`
}

// Task is an agent task with its status.
type Task struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Done     bool   `json:"done"`
	ClosedAt int64  `json:"closed_at,omitempty"` // Unix seconds
	Status   string `json:"status"`              // Status* constants
	Session  string `json:"session,omitempty"`   // tmux session, when in a terminal
	Activity int64  `json:"activity,omitempty"`  // Unix seconds, when in a terminal
}

// AddTaskRequest is the body of POST /api/v1/components/{id}/tasks.
type AddTaskRequest struct {
	Text string `json:"text"`
}

// PatchTaskRequest is the body of PATCH .../tasks/{tid}. Absent fields are
// left alone.
type PatchTaskRequest struct {
	Text *string `json:"text,omitempty"`
	Done *bool   `json:"done,omitempty"`
}

// Model is one choice in Options.Models.
type Model struct {
	Label string `json:"label"`
	ID    string `json:"id"`
}

// Choice is a model and effort pair.
type Choice struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// Options is the answer to GET /api/v1/agent/options: the preflight defaults.
type Options struct {
	Agent        string   `json:"agent"`
	TaskText     string   `json:"task_text"`
	ExtraContext string   `json:"extra_context,omitempty"`
	Subagents    bool     `json:"subagents"`
	Review       bool     `json:"review"`
	Commit       bool     `json:"commit"`
	Models       []Model  `json:"models,omitempty"`
	Efforts      []string `json:"efforts,omitempty"`
	Choice       Choice   `json:"choice"`
}

// StartRequest is the body of POST /api/v1/components/{id}/start.
type StartRequest struct {
	TaskIDs []string `json:"task_ids"`
	Extras  Extras   `json:"extras"`
	Model   string   `json:"model,omitempty"`
	Effort  string   `json:"effort,omitempty"`
}

// StartResult is the answer to a start: the tmux session and the prompt sent.
type StartResult struct {
	Session string `json:"session"`
	Prompt  string `json:"prompt"`
}

// Terminal is a running board terminal, from GET /api/v1/status.
type Terminal struct {
	ComponentID   string   `json:"component_id"`
	ComponentName string   `json:"component_name,omitempty"`
	Session       string   `json:"session"`
	Title         string   `json:"title,omitempty"`
	TaskIDs       []string `json:"task_ids,omitempty"`
	State         string   `json:"state"` // Status* constants
	Activity      int64    `json:"activity,omitempty"`
}
