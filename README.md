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
