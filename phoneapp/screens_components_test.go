package main

import (
	"context"
	"image/color"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"github.com/penguinpowernz/projectboard/remoteapi"
)

type compsAPI struct {
	fakeAPI
	board remoteapi.Board
}

func (c compsAPI) Board(context.Context) (remoteapi.Board, error) { return c.board, c.err }

var testProjects = []remoteapi.Project{
	{ID: "p1", Name: "Web", Colour: "#ff0000"},
	{ID: "p2", Name: "Infra", Colour: "#0f0"},
	{ID: "p3", Name: "Empty"},
}

var testComps = []remoteapi.Component{
	{ID: "c1", Name: "api", Path: "~/src/api", ProjectID: "p2", Open: 2, Worst: remoteapi.StatusActive},
	{ID: "c2", Name: "site", Path: "~/src/site", ProjectID: "p1"},
	{ID: "c3", Name: "lonely", Path: "~/x/Lonely", ProjectID: "gone"},
	{ID: "c4", Name: "none", Path: "~/n"},
}

func names(rows []compRow) []string {
	var out []string
	for _, r := range rows {
		if r.Header {
			out = append(out, "#"+r.Title)
		} else {
			out = append(out, r.Comp.Name)
		}
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFilterComponents(t *testing.T) {
	cases := map[string][]string{
		"":       {"api", "site", "lonely", "none"},
		"API":    {"api"},
		"lonely": {"lonely"},
		"~/src":  {"api", "site"},
		"infra":  {"api"},
		"zzz":    nil,
	}
	for q, want := range cases {
		var got []string
		for _, c := range filterComponents(testComps, testProjects, q) {
			got = append(got, c.Name)
		}
		if !eq(got, want) {
			t.Errorf("query %q: got %v want %v", q, got, want)
		}
	}
}

func TestBuildRowsGrouping(t *testing.T) {
	got := names(buildRows(testComps, testProjects))
	want := []string{"#Web", "site", "#Infra", "api", "#No project", "lonely", "none"}
	if !eq(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if rows := buildRows(nil, testProjects); len(rows) != 0 {
		t.Errorf("empty board gave %v", rows)
	}
}

func TestStatusDotAndColour(t *testing.T) {
	for _, s := range []string{remoteapi.StatusActive, remoteapi.StatusAttention, remoteapi.StatusIdle, remoteapi.StatusRunning} {
		if _, ok := statusDot(s); !ok {
			t.Errorf("%s should have a dot", s)
		}
	}
	for _, s := range []string{"", remoteapi.StatusWaiting, remoteapi.StatusDone} {
		if _, ok := statusDot(s); ok {
			t.Errorf("%q should have no dot", s)
		}
	}
	g, _ := statusDot(remoteapi.StatusActive)
	o, _ := statusDot(remoteapi.StatusAttention)
	if g == o {
		t.Error("active and attention share a colour")
	}
	if c := parseColour("#ff0000"); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("rrggbb: %v", c)
	}
	if c := parseColour("#0f0"); c != (color.NRGBA{0, 255, 0, 255}) {
		t.Errorf("rgb: %v", c)
	}
	for _, bad := range []string{"", "red", "#12", "#gggggg"} {
		if parseColour(bad) != color.Color(neutralColour) {
			t.Errorf("%q should be neutral", bad)
		}
	}
}

func TestComponentsScreenFilterAndTap(t *testing.T) {
	u := newTestApp(t, compsAPI{board: remoteapi.Board{Projects: testProjects, Components: testComps}})
	storePairing(u)
	u.start()
	for i := 0; i < 200 && (lastComps == nil || len(lastComps.list.Objects) == 0); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	v := lastComps
	if v == nil || len(v.list.Objects) != 7 {
		t.Fatalf("view = %+v", v)
	}
	v.query = "site"
	v.rebuild()
	if n := len(v.list.Objects); n != 2 {
		t.Fatalf("filtered rows = %d", n)
	}
	// tapping a component row reaches its callback
	tapped := false
	row := newCompRow(compRow{Comp: testComps[0]}, func() { tapped = true })
	test.Tap(row)
	if !tapped {
		t.Error("tap did not call back")
	}
}
