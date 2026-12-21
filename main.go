// Command projectboard is a small Fyne desktop board of project components
// (folders on disk) with quick actions to open them in a file manager, a
// terminal, or a custom command.
//
// Only one instance runs at a time: launching it again brings the running
// window forward, and `projectboard --toggle` (handy on a keyboard shortcut)
// shows the window or hides it to the system tray.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"fyne.io/fyne/v2/app"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		os.Exit(runHook(os.Args[2:], os.Stdin))
	}
	if len(os.Args) > 1 && os.Args[1] == daemonExecArg {
		os.Exit(runDaemonExec(os.Args[2:]))
	}
	flag.Usage = usage
	toggle := flag.Bool("toggle", false, "show or hide the running instance's window (starts one if none is running)")
	hidden := flag.Bool("hidden", false, "start hidden in the system tray")
	showVersion := flag.Bool("v", false, "print the git commit this binary was built from and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("projectboard", buildCommit)
		return
	}

	cmd := cmdShow
	if *toggle {
		cmd = cmdToggle
	}
	if sendToRunning(cmd) {
		return
	}

	if !claimInstance(cmd) {
		return
	}

	board, err := loadBoard(boardPath())
	if err != nil {
		log.Fatalf("loading board: %v", err)
	}
	a := app.NewWithID("io.github.penguinpowernz.projectboard")
	u := newUI(a, board)
	u.listen()
	rs := newRemoteServer(u)
	u.remote = rs.hooks()
	rs.apply(board.Settings.RemoteAPI)
	a.Lifecycle().SetOnStopped(rs.stop)
	u.startReminders()
	tray := u.setupTray()
	if !*hidden || !tray {
		u.showWindow()
	}
	a.Run()
	u.ctx.saveOnExit() // wiki edits still waiting for their save
	u.sowSaveOnExit()  // so are those in an open statement of work
	stopAllDaemons()   // the component daemons started from the app
}

// usage is the -h text: the flags plus the hook subcommand, which flag
// knows nothing about.
func usage() {
	out := flag.CommandLine.Output()
	fmt.Fprintf(out, "Usage:\n  projectboard [flags]\n  projectboard hook active|done|attention\n\nFlags:\n")
	flag.PrintDefaults()
	fmt.Fprint(out, hookUsage)
}
