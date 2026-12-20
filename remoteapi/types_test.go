package remoteapi

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestJSONRoundTrip(t *testing.T) {
	s, b := "new", true
	cases := []any{
		&Ping{App: AppName, API: APIVersion},
		&Error{Error: "nope"},
		&PairRequest{Name: "Pixel", Msg: []byte{1, 2, 3}},
		&PairResponse{PairID: "p", Msg: []byte{4}},
		&PairConfirmRequest{MAC: []byte{5}},
		&PairConfirmResponse{DeviceID: "d", Token: []byte{6}, MAC: []byte{7}},
		&Board{
			Projects:   []Project{{ID: "p1", Name: "P", Colour: "#fff", Parent: "p0"}},
			Components: []Component{{ID: "c1", Name: "C", Path: "~/c", ProjectID: "p1", Open: 2, Running: 1, Worst: StatusActive}},
		},
		&Task{ID: "t", Text: "x", Done: true, ClosedAt: 9, Status: StatusDone, Session: "s", Activity: 3},
		&AddTaskRequest{Text: "x"},
		&PatchTaskRequest{Text: &s, Done: &b},
		&Options{Agent: "claude", TaskText: "t", ExtraContext: "e", Subagents: true, Commit: true,
			Models: []Model{{Label: "Opus", ID: "opus"}}, Efforts: []string{"low", "high"}, Choice: Choice{Model: "opus", Effort: "high"}},
		&StartRequest{TaskIDs: []string{"a", "b"}, Extras: Extras{Subagents: true, Review: true, Commit: true, Context: "c"}, Model: "opus", Effort: "high"},
		&StartResult{Session: "s", Prompt: "p"},
		&Terminal{ComponentID: "c", ComponentName: "C", Session: "s", Title: "t", TaskIDs: []string{"a"}, State: StatusAttention, Activity: 5},
	}
	for _, in := range cases {
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatalf("%T: %v", in, err)
		}
		out := reflect.New(reflect.TypeOf(in).Elem()).Interface()
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%T: %v", in, err)
		}
		if !reflect.DeepEqual(in, out) {
			t.Errorf("%T round trip: got %+v, want %+v (json %s)", in, out, in, data)
		}
	}
}

func TestPatchTaskAbsentFields(t *testing.T) {
	var p PatchTaskRequest
	if err := json.Unmarshal([]byte(`{"done":false}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.Text != nil || p.Done == nil || *p.Done {
		t.Errorf("got %+v", p)
	}
}

func TestWireNames(t *testing.T) {
	data, _ := json.Marshal(Ping{App: AppName, API: APIVersion})
	if string(data) != `{"app":"projectboard","api":1}` {
		t.Errorf("ping = %s", data)
	}
}
