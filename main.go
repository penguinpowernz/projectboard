// Command projectboard is a small Fyne desktop board of project components
// (folders on disk) with quick actions to open them in a file manager, a
// terminal, or a custom command.
package main

import (
	"log"

	"fyne.io/fyne/v2/app"
)

func main() {
	board, err := loadBoard(boardPath())
	if err != nil {
		log.Fatalf("loading board: %v", err)
	}
	a := app.NewWithID("io.github.penguinpowernz.projectboard")
	u := newUI(a, board)
	u.win.ShowAndRun()
}
