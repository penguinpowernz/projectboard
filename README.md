# projectboard

A Fyne desktop board of project components. Run `projectboard` to start it, or
`projectboard --toggle` (bind it to a key) to show or hide the running window.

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

## Statement of work

A component can have several statements of work (SoWs), each with a name, a
description, and phases with a description and tasks. Press `S` on a
component's actions (the Ctrl+G menu, the graph's action bar or the component
page) for a sub-menu:

- `N` **Create** asks for a name and opens the new, empty SoW.
- `L` **List** shows all of them, most recently used first: press one (or its
  number) to open it, or the bin button to delete it.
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
