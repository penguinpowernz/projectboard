package main

import (
	"sort"
	"time"
)

// newContextItem makes an item with text, stamped as created now.
func newContextItem(text string) *ContextItem {
	return &ContextItem{ID: newID(), Text: text, Created: time.Now().Unix()}
}

// notesNewestFirst returns items ordered by Created, most recent first. Items
// without a timestamp (made before it was kept) follow, in their own order.
// items itself is left as it was.
func notesNewestFirst(items []*ContextItem) []*ContextItem {
	out := append([]*ContextItem(nil), items...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out
}

// noteDate is the small zero-padded "dd/mm" shown at the left of a note, or
// "" if it has no timestamp.
func noteDate(it *ContextItem) string {
	if it == nil || it.Created == 0 {
		return ""
	}
	return time.Unix(it.Created, 0).Format("02/01")
}

// noteFullDate is the full date and time shown as a note's tooltip, or "".
func noteFullDate(it *ContextItem) string {
	if it == nil || it.Created == 0 {
		return ""
	}
	return time.Unix(it.Created, 0).Format("Monday 2 January 2006, 15:04")
}
