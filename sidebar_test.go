package main

import (
	"strings"
	"testing"
)

func TestSideRowsTreeAndAlphabetical(t *testing.T) {
	b := &Board{
		Projects: []*Project{
			{ID: "w", Name: "Work"},
			{ID: "h", Name: "Home"},
			{ID: "s", Name: "Site", ParentID: "w"},
		},
		Components: []*Component{
			{ID: "1", Name: "zeta", ProjectID: "w"},
			{ID: "2", Name: "Alpha", ProjectID: "w"},
			{ID: "3", Name: "css", ProjectID: "s"},
			{ID: "4", Name: "loose"},
			{ID: "5", Name: "garden", ProjectID: "h"},
			{ID: "6", Name: "Beta", ProjectID: "w"},
		},
	}
	u := &ui{board: b}
	u.buildSideRows()
	var got []string
	for _, r := range u.sideRows {
		ind := strings.Repeat(" ", r.depth)
		switch r.kind {
		case sideAll:
			got = append(got, "ALL")
		case sideUnassigned:
			got = append(got, "UNASSIGNED")
		case sideProject:
			got = append(got, ind+"P:"+r.proj.Name)
		case sideComponent:
			got = append(got, ind+r.comp.Name)
		}
	}
	want := []string{
		"ALL",
		"UNASSIGNED",
		" loose",
		"P:Work",
		" P:Site",
		"  css",
		" Alpha",
		" Beta",
		" zeta",
		"P:Home",
		" garden",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("sidebar rows:\n%s\n\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
