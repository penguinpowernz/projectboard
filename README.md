# projectboard

A Fyne desktop board of project components (folders on disk). Organise them
into projects, jump to their terminals, editors and documents, keep notes and
tasks against them, and hand those tasks to a coding agent.

Run `projectboard` to start it, or `projectboard --toggle` (bind it to a key)
to show or hide the running window. Only one instance runs at a time; closing
to the system tray keeps it available. `--hidden` starts in the tray and `-v`
prints the commit the binary was built from.

## Features

### Organising

- **Projects and components.** A component is a folder; projects (and
  sub-projects) group them. Drag folders in from a file manager to add them.
- **Views.** Projects, Cards, Graph, Service Coupling (which components talk to
  each other) and Folders, plus pages listing tasks, agent tasks, research
  tasks, reminders, statements of work, running terminals, Debian packages and
  the prompts log.
- **Graph.** Drag nodes around, draw named boxes (Shift+drag), multi-select
  (Ctrl+drag or Alt+drag), and show each component's git branch.
- **Context drawer.** A wiki, notes, tasks, agent tasks, research tasks and
  reminders for each project or component.

### Working on a component

- Embedded terminals in tabs, backed by tmux so they survive a restart, or an
  OS terminal, file manager or custom command (such as your editor).
- Environment variables per component.
- README and markdown/PDF document viewers.
- Git status, Makefile targets, built binaries, background daemons (with logs,
  ports, memory and CPU) and Debian package info.

### Agents

- Send agent tasks, one or several, to the agent (e.g. Claude Code) with a
  choice of model, effort, subagents, review and commit.
- Research tasks, and "remedial work" passes over a component (bugs, security,
  dead code).
- Statements of work: phased task lists run one task after another.
- See whether each agent is working, done or needs you (Claude Code hooks).
- A phone app for managing agent tasks away from the desk.

## Building

Needs Go (see `go.mod` for the version), a C compiler and the
[Fyne prerequisites](https://docs.fyne.io/started/). Terminals need `tmux`.

```
make build     # ./projectboard
make install   # build and copy to ~/bin
make deb       # Debian package (needs ian)
```

## Keystrokes

> **These are liable to change.** The app is under active development and key
> bindings are still being moved around. The hints shown on screen are the
> most up-to-date guide.

`Ctrl` is `Cmd` on macOS. `Esc` closes the topmost dialog, or goes back.

### Anywhere on the board

| Keys | Action |
|------|--------|
| `Ctrl+N` | New component (new project on the Projects view) |
| `Ctrl+P` | Find or open a component |
| `Ctrl+K` | Switch project |
| `Ctrl+Space` | Find a node (Graph view) |
| `Ctrl+Shift+P` | Go to a view, change theme, toggle prompt guard, restart |
| `Ctrl+Shift+G` | Go to the Graph view |
| `Ctrl+G` | Actions for the current (last selected) component |
| `Ctrl+R` | Research tasks for the component in hand |
| `Ctrl+T` | Running terminals (on a component page: unlock its actions) |
| `Ctrl+Shift+L` | Running terminals |
| `Ctrl+\` | Show or hide the sidebar |
| `Ctrl+/` | Show or hide the context drawer |

`Ctrl+G`, `Ctrl+Shift+G`, `Ctrl+Shift+L` and `Ctrl+Shift+P` also work from
inside an embedded terminal.

### Component actions

On the graph's action bar, the `Ctrl+G` menu and (after `Ctrl+T`) the component
page. Some appear only when they apply to the component.

| Key | Action |
|-----|--------|
| `P` | Show README (`P` again opens the component page) |
| `T` | Terminal: `T` embedded, `O` OS terminal, `E` environment variables |
| `A` | Start the agent on a task |
| `D` | Documents |
| `S` | Statements of work: `N` create, `L` list, `O` import file, `I` import, `P` AI prompt, `1`–`3` recent |
| `N` | Notes: `N` new, `L` list |
| `I` | Remedial work |
| `F` | Open folder |
| `O` | Open in editor / custom command |
| `E` | Edit component |
| `C` | Copy path |
| `R` | Remove (asks to confirm) |
| `B` | Debian package info |
| `M` | Make targets |
| `G` | Git status |

In the `Ctrl+G` menu, `1`–`9` go to the listed running terminals.

A project node on the graph has: `S` show only this project, `P` project page,
`N` new sub-project, `E` edit, `D` delete.

### Adding context

With the context drawer, an action bar or a component page focused:

| Key | Adds a |
|-----|--------|
| `W` | note |
| `K` | task |
| `A` | agent task (where actions are showing, `A` starts the agent instead) |
| `X` | research task |
| `M` | reminder (where actions are showing, `M` is Make) |

### Graph view

| Keys | Action |
|------|--------|
| `Space` | Show key hints; type a node's hint to select it |
| `B` | With nothing selected, draw a box with the next drag |
| `Ctrl+B` | Show or hide git branches |

### Terminal page

| Keys | Action |
|------|--------|
| `Ctrl+PgUp` / `Ctrl+PgDn` | Previous / next tab |
| `Ctrl+Shift+←` / `→` (or `PgUp` / `PgDn`) | Previous / next tab |
| `Ctrl+Shift+T` | New tab |
| `Ctrl+Shift+W` | Close tab |
| `Ctrl+Shift+B` | Leave the terminal (then the keys below work) |
| `←` / `→`, `PgUp` / `PgDn` | Switch tab |
| `N` | New tab |
| `X` | Kill the tab's terminal (press again or `Enter` to confirm) |
| `A` | Agent tasks |
| `B` | Back |
| `Tab` | Focus the terminal |

### Lists and pickers

Type to filter, `↑`/`↓` to move, `Enter` to choose, `Esc` to close.

| Where | Keys |
|-------|------|
| Project switcher | `Tab` shows all projects |
| Running terminals | `X` kill, `B` new terminal in its folder (`Ctrl+X` / `Ctrl+B` while filtering) |
| Agent task picker | `Enter` for the task's buttons, then `Enter` to start; `M` mark, `E` edit, `D` delete, `L` link to shown terminal, `X` kill terminals, `Space` done. `Ctrl` + the letter works while typing |

### Agent start and remedial work dialogs

| Keys | Action |
|------|--------|
| `Enter` | Start |
| `M` / `Shift+M` | Next / previous model |
| `←` / `→`, `-` / `+` | Lower / raise effort |
| `C` | Toggle commit |
| `X` | Toggle additional context |
| `S`, `B` | Agent start: toggle subagents, review |
| `B`, `S`, `D`, `F` | Remedial work: toggle bugs, security, dead code, fix |

### Documents, README and text entry

| Keys | Action |
|------|--------|
| `↑` / `↓` | Documents: previous / next document. README: scroll |
| `Shift+↑` / `Shift+↓` | Documents: zoom in / out |
| `J` / `K` | Documents: scroll down / up |
| `PgUp` / `PgDn`, `Home`, `End`, `Space` | Scroll |
| `F` | Documents: star |
| `O` / `D` | Documents: open / show in file manager |
| `Ctrl+Enter` | Save a task being edited |
| `Ctrl+N` | Save an edited statement of work task |

On the Folders view, `Enter` opens the actions for the current folder and
`Backspace` or `↑` goes up.

## Claude Code hooks

Agents started from the board run in tmux sessions. Claude Code hooks can report
what the agent is doing with `projectboard hook <state>`:

| State       | Meaning                          | Suggested hook events          |
|-------------|----------------------------------|--------------------------------|
| `active`    | the agent is working             | `UserPromptSubmit`, `PreToolUse` |
| `done`      | the agent finished its turn      | `Stop`                         |
| `attention` | the agent needs you              | `Notification`                 |

The state is kept in the tmux session (`@pb_state`) and shown in the terminals
list (Ctrl+T); `done` and `attention` also pop a toast in the running board. The
command reads and ignores the hook's JSON on stdin, does nothing outside tmux,
and always exits 0 so it never blocks Claude Code.

Add to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "UserPromptSubmit": [{ "hooks": [{ "type": "command", "command": "projectboard hook active" }] }],
    "PreToolUse":       [{ "hooks": [{ "type": "command", "command": "projectboard hook active" }] }],
    "Stop":             [{ "hooks": [{ "type": "command", "command": "projectboard hook done" }] }],
    "Notification":     [{ "hooks": [{ "type": "command", "command": "projectboard hook attention" }] }]
  }
}
```

## Phone app

The `phoneapp/` directory is a Fyne mobile app (Android first) for managing a
component's agent tasks from your phone: browse components, add, edit, delete
and tick agent tasks, send them to Claude with the same preflight choices as
the desktop, and see what each task's terminal is doing.

### Turning on the API

The board serves an HTTPS API for the phone, **off by default**. In Settings
tick **Serve the phone app API** and set the **Listen address**. The default,
`127.0.0.1:8765`, is loopback only and no use from a phone: put your Tailscale
address (e.g. `100.x.y.z:8765`) or `0.0.0.0:8765` there. Saving applies it at
once, and the Status line shows what it is listening on or why it failed.

### Pairing

1. In Settings press **Pair a phone…**. A 6-digit code shows for 2 minutes.
2. In the app enter the board's address, a name for the phone and the code,
   then tap **Pair**.

The code never crosses the network (it is the password of a PAKE run inside
TLS), and it is mixed with the certificate fingerprint, so a man in the middle
makes pairing fail. Three wrong codes close the window. Pairing is accepted
only while the dialog is open. The phone then pins the board's certificate and
keeps a per-phone token. Paired phones are listed in Settings, each with a
**Revoke** button that cuts it off on its next request.

### Security notes

- The API can start Claude with any prompt in any component's folder, which is
  running code on your desktop. Only turn it on on a network you trust.
- Traffic is always TLS with a self-signed certificate (`remote-key.pem` and
  `remote-cert.pem`, next to `board.json`). If the certificate changes the
  phone refuses to connect until you pair again.
- Only a hash of each token is stored, so `board.json` doesn't give access.
- Repeated bad tokens from one address are blocked for a while.
- The phone keeps its token in the app's plain preferences. If a phone is
  lost, **Revoke** it.
- Every remote start, add and delete pops a toast on the desktop.

### Tailscale

Don't port-forward the API to the internet. Put the desktop and the phone on
[Tailscale](https://tailscale.com) (or a WireGuard VPN), set the listen address
to the desktop's Tailscale IP and use that address in the app. Only your own
devices can then reach it.

### Building

```
make runapk      # phone-shaped window on the desktop, for quick checks
make apk         # Android release APK
```

`make apk` needs the Android NDK (the path is set in the `Makefile`) and the `fyne` CLI matching Fyne v2.8
(`go install fyne.io/tools/cmd/fyne@latest`). iOS needs a Mac.

## Statement of work

A component can have several statements of work (SoWs), each with a name, a
description, and phases with a description and tasks. Press `S` on a
component's actions (the Ctrl+G menu, the graph's action bar or the component
page) for a sub-menu:

- `N` **Create** asks for a name and opens the new, empty SoW.
- `L` **List** shows all of them, most recently used first: press one (or its
  number) to open it, or the bin button to delete it.
- `O` **Import from file…** and `I` **Import…** make a new one from JSON, and
  `P` shows an example AI prompt.
- `1`, `2` and `3` open the three most recently used, named on their buttons.

In a SoW, its name can be changed at the top, and **Delete…** removes it.

- **Paste JSON…** replaces the SoW's content (not its name) with some read from JSON, or build it by
  hand with **Add phase** and the "Add task…" box in each phase. **Copy JSON**
  puts it on the clipboard in the same form. **AI prompt…**, in the paste
  dialog, shows a prompt that has an AI model turn a markdown document into
  this JSON; copy it into an agent chat, followed by the document.
- The eye button on a task marks it ignored (or includes it again). Drag a
  task by its row to another phase, or to another place in its phase.
- **Play** sends the SoW's tasks to the agent one at a time, in order, skipping
  ignored and done ones. Each goes to a new terminal tab; when the agent's Stop
  hook reports it is done (see `projectboard hook`), the task is ticked off and
  the next is sent. **Pause** lets the running task carry on but sends nothing
  more once it finishes, until Play is pressed again. The run also pauses by
  itself when a phase's last task finishes, so you can check the phase before
  pressing Play for the next. The task being worked on shows as *in progress*;
  that is saved with the board along with its terminal's tmux session, so after
  a restart the task is tied back to its still-running terminal (as a paused
  run) and is ticked off when the agent finishes. The tick button on a task
  marks it done (or not). Detaching from a running task's terminal leaves the
  run going; killing its terminal stops the run and leaves the task not done. A
  turn that ends with the agent asking a question counts as done.

```json
{
  "description": "What the work is",
  "phases": [
    {
      "name": "Phase 1",
      "description": "Groundwork",
      "tasks": ["Set up the repository", {"text": "Write the parser", "ignored": true}]
    }
  ]
}
```

A phase may use `title` for `name`, and a task may use `title` or `name` for
`text`, have its own `description`, or be just a string. Any `id` is ignored.
