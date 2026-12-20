# Phone app plan

A Fyne mobile app (Android first, iOS if built on a Mac) for managing a
component's **agent tasks** from the phone. It talks to the running desktop
board over an HTTP API the board serves, which is off until it is turned on
in the settings.

From the phone you can:

- browse and search components, grouped by project
- list a component's agent tasks and add, edit, delete and tick them done (or open again)
- send one task, or several marked ones, to the agent (Claude) through the
  same preflight choices as the desktop start dialog: payload preview,
  additional context, subagents / review / commit, model and effort
- see what each task's terminal is doing: not started, running, agent
  working, agent done or agent needs attention

Not in scope for now: terminal output, killing terminals, statements of
work, the other context sections (notes, plain tasks, research, reminders),
the wiki, daemons, editing components or projects, and push notifications
while the app is closed.

---

## 1. Layout in the repository

One Go module, as now. Two new directories:

```
remoteapi/      package remoteapi: wire types and the prompt builder; no Fyne imports
phoneapp/       package main: the Fyne mobile app
  main.go
  client.go     HTTP client, TLS pinning, auth
  screens_*.go  connect, components, tasks, preflight, status
  FyneApp.toml  app id, name, icon, version for `fyne package`
  Icon.png
```

The desktop code stays `package main` at the root. It imports `remoteapi`,
and so does `phoneapp`. That way the phone and the desktop agree on the JSON
types and build **the same prompt**, so the phone's payload preview matches
what is actually sent.

The root `go build .` (the Makefile's `build`) only builds the root package,
so the phone app never ends up in the desktop binary. `go vet ./...` and
`go test ./...` will cover the new packages too. `vendor/` is gitignored and
local, so run `go mod vendor` again if the phone app pulls in anything new.
Fyne's mobile driver is already in the vendored `fyne.io/fyne/v2`.

### Moving the prompt builder

Move these out of `agentoptions.go` and `agent.go` into `remoteapi/prompt.go`.
Keep thin wrappers in the root package, or call them directly:

- `agentReviewText`, `agentCommitText`, `agentSubagentsText`
- `agentExtras` becomes `remoteapi.Extras{Subagents, Review, Commit bool; Context string}`
- `agentPrompt` becomes `remoteapi.Prompt(task string, e Extras) string`
- `agentTasksText` becomes `remoteapi.TasksText(tasks []string) string`
- `Settings.WithExtraContext` gets a pure counterpart,
  `remoteapi.WithExtraContext(prompt, extra string) string`. The phone uses it
  for the preview, and the server sends `extra_context` in the options.

The existing tests (`agentoptions_test.go`, `agent_test.go`) keep passing
through the wrappers. Copy the pure-function cases into
`remoteapi/prompt_test.go`.

---

## 2. Desktop: the HTTP API

### 2.1 Settings

Add to `Settings` (model.go):

```go
// RemoteAPI is the HTTP API the phone app uses (remote.go). Off unless
// Enabled.
RemoteAPI RemoteAPISettings `json:"remote_api,omitempty"`

type RemoteAPISettings struct {
    Enabled bool            `json:"enabled,omitempty"`
    Addr    string          `json:"addr,omitempty"`    // host:port; empty means defaultRemoteAddr
    Devices []*RemoteDevice `json:"devices,omitempty"` // paired phones (2.3)
}

// RemoteDevice is a phone paired with the board. Each has its own token,
// so one can be revoked without touching the others.
type RemoteDevice struct {
    ID        string `json:"id"`         // newID()
    Name      string `json:"name"`       // what the phone called itself, e.g. "Pixel 8"
    TokenHash string `json:"token_hash"` // hex SHA-256 of the token; the token itself is never stored
    PairedAt  int64  `json:"paired_at"`  // Unix seconds
    LastSeen  int64  `json:"last_seen,omitempty"`
    LastAddr  string `json:"last_addr,omitempty"`
}
```

- `defaultRemoteAddr = "127.0.0.1:8765"`. Loopback is safe but useless from a
  phone, so the settings say to put a LAN or Tailscale address here, e.g.
  `100.x.y.z:8765` or `0.0.0.0:8765`. The default stays loopback, so turning
  the API on never exposes it by surprise.
- There are no tokens to copy by hand. A phone gets its token by pairing
  (2.3), and only the token's hash is kept, so reading board.json doesn't
  give anyone access. `LastSeen` and `LastAddr` are updated in memory on each
  request and saved only when the board is next saved for another reason, so
  polling doesn't rewrite board.json every 3 s.
- The TLS key and certificate do **not** go in board.json. They live next to
  it as `remote-key.pem` (0600) and `remote-cert.pem`, generated once
  (self-signed ECDSA P-256, valid for 10 years, CN `projectboard`).

On the settings page (settingspage.go), add a **Remote API** group under the
agent fields:

| Field | Widget |
|-------|--------|
| Remote API | Check "Serve the phone app API" |
| Listen address | `escEntry`, placeholder `127.0.0.1:8765` |
| Pairing | **Pair a phone…** button, which opens the pairing dialog (2.3). Disabled while the API is off |
| Paired phones | one row per `RemoteDevice`: name, "paired 3 Dec", "last seen 2 min ago from 100.64.1.7", and a **Revoke** button that asks "Really?" first |
| Status | "Listening on https://…" / "Off" / the listen error, in red |

Save applies the change live: `u.remote.apply(settings)` stops the old
server (`http.Server.Shutdown` with a 2 s timeout) and starts a new one if
enabled. Nothing needs a restart. Add a line to the settings help text
about the phone app and the security caveat (2.3).

### 2.2 Server lifecycle (new `remote.go`)

```go
type remoteServer struct {
    u      *ui
    mu     sync.Mutex
    srv    *http.Server
    status string // shown on the settings page
}

func (u *ui) startRemote()                    // in main.go after u.listen(), if enabled
func (r *remoteServer) apply(s RemoteAPISettings) // on settings save
func (r *remoteServer) stop()                 // a.Lifecycle().SetOnStopped
```

- `http.Server` timeouts: `ReadHeaderTimeout 5s`, `ReadTimeout 10s`,
  `WriteTimeout 15s`, `IdleTimeout 60s`, `MaxHeaderBytes 8<<10`.
- Every request body goes through `http.MaxBytesReader` (64 KiB; a task's text
  plus additional context fits easily).
- Routes use the Go 1.22+ `http.ServeMux` patterns (`GET /api/v1/...`,
  `{id}` path values). No router dependency.

### 2.3 Security and pairing

The API can start the agent with any prompt in any component's folder,
which amounts to running code on the desktop. So:

1. **Off by default.** It binds only to the configured address, and defaults
   to loopback.
2. **TLS always**, with the self-signed cert above. Go handles the TLS
   itself, so Android's cleartext/network-security rules don't come into it.
   The phone learns which certificate to trust by pairing (below), and pins
   its SHA-256 fingerprint from then on (`tls.Config.InsecureSkipVerify` plus
   `VerifyPeerCertificate` comparing the leaf's hash).
3. **A token per phone**, given out only by pairing. Every route except
   `GET /api/v1/ping` and the two pairing routes needs
   `Authorization: Bearer <device id>.<token>`. The server looks up the
   device, hashes the token and compares it with `subtle.ConstantTimeCompare`.
   The lookup happens on every request, so **Revoke** works at once: the
   phone's next request gets `401`.
4. **Back-off on bad tokens.** After 10 failures from one remote IP within a
   minute, answer `429` to that IP for 5 minutes. Keep this in a small
   in-memory map, trimmed as it goes.
5. **No shell strings.** Starting a task goes through `AgentArgvWith` and
   `shellJoin`, exactly as the desktop does, so prompt text stays one argv
   word.
6. **Visible on the desktop.** Each remote start (and add/delete) shows a toast
   such as "Phone started claude on <component>", so starts never happen
   silently.
7. Recommend Tailscale/WireGuard in the README rather than port-forwarding.
   The plan doesn't depend on it.

#### Pairing with a 6-digit code

The desktop shows a 6-digit code and you type it on the phone. The code
never goes over the network. It is the password for a **PAKE**, a
password-authenticated key exchange, run inside the TLS connection.

**Why not just send the code?** On first connect the phone doesn't yet know
it is talking to the real desktop. If it sent the code, or any hash or MAC
of it, someone in the middle could pass the code on, or try all million
codes offline against what the phone sent and pass on the right answer.
With a PAKE, each try at the code needs a live exchange with the real
desktop or phone, so an attacker gets one guess per attempt and nothing to
work on offline. Both sides also mix the certificate fingerprint they see
into the exchange. If someone is in the middle, the fingerprints differ and
the exchange fails, so you never have to compare fingerprints by eye.

Use a small, reviewed PAKE library rather than writing one.
`filippo.io/cpace` (CPace over ristretto255) is the first candidate, with
`github.com/schollz/pake/v3` (SPAKE2-style, used by croc) as the fallback.
Check the API, licence and maintenance when building.

The flow:

1. **Desktop.** Settings › **Pair a phone…** opens a dialog: "Enter this
   code on the phone: **482 913**", a 2-minute countdown and **Cancel**. The
   code is 6 uniform random digits from `crypto/rand`. Pairing requests are
   accepted only while this dialog is open. At any other time `/pair` answers
   `403` without showing anything, so nobody on the network can make dialogs
   pop up on your desktop.
2. **Phone.** On the Connect screen, enter the address, a name for the phone
   ("Pixel 8"; Fyne can't read the model, so the user types it) and the
   code, then tap **Pair**.
3. **`POST /api/v1/pair`** `{"name", "msg"}`. The phone records the
   fingerprint of the certificate it was shown and sends the first PAKE
   message, built with the code and the associated data
   `"projectboard-pair-v1" || fingerprint`. The desktop answers it using its
   own fingerprint, keeps the attempt (id, name, address, session key,
   expiring in 30 s) and returns `{"pair_id", "msg"}`. Only one attempt runs
   at a time; a second request gets `409`. The dialog changes to "Pixel 8
   (192.168.1.23) is pairing…".
4. **`POST /api/v1/pair/{pair_id}/confirm`** `{"mac"}`. The phone finishes
   the PAKE and sends `HMAC(key, "phone")`. The desktop checks it:
   - **It doesn't match** (a wrong code or someone in the middle): the
     attempt fails and the failure count goes up. After 3 failures the
     window closes and the dialog says "Too many wrong codes. Pairing
     stopped." The phone says "Wrong code, or something is intercepting the
     connection." It can't tell which.
   - **It matches**: the desktop creates the `RemoteDevice` with a fresh
     32-byte token (keeping only its hash), saves the board, and returns
     `{"device_id", "token", "mac": HMAC(key, "desktop")}`, with the token
     also sealed with AES-GCM under a key derived from the session key. The
     dialog shows "Paired Pixel 8" and closes, a toast says the same, and the
     phone appears in Settings › Paired phones.
5. **Phone.** It checks the desktop's MAC, opens the token, and stores the
   device id, token, pinned fingerprint and address in its preferences.

A guesser gets 3 tries at a one-in-a-million code, and only while you have
the dialog open. The code is used once: closing the dialog, a successful
pairing, or the countdown running out all discard it.

**After pairing:**
- If the desktop's certificate changes (the key files were deleted, or it's
  a different machine at the same address), the phone refuses to connect,
  shows a warning, and offers **Pair again**. It never trusts a new
  certificate silently.
- A revoked phone gets `401` on its next request and goes back to the
  Connect screen: "This phone was removed from the board. Pair it again to
  reconnect."

### 2.4 Threading

The board is only ever touched on the Fyne UI thread. Handlers must not read
or write `u.board` directly:

- **Reads** take a snapshot inside `fyne.DoAndWait`: copy the components,
  projects and agent tasks into `remoteapi` types, and nothing else.
- **Writes** run the whole check-then-change inside `fyne.DoAndWait`, then
  call `u.itemsChanged()`, which saves, prunes and redraws the item pages,
  the drawer and the info page. The open desktop views then show the change
  at once.
- **tmux** calls (`tmuxPanes`, `new-session`) happen **outside** the UI
  thread, in the handler goroutine, before or after the `DoAndWait`.

Give the handlers a small interface (`remoteBoard`) whose `ui`
implementation does the `DoAndWait` wrapping. Tests can then use a plain
in-memory fake and `httptest`, without a Fyne app, which matches how the
taskterm tests avoid threading problems (`taskTermsInline`).

### 2.5 Endpoints (v1)

All JSON. Errors are `{"error": "…"}` with a fitting status code. IDs are the
existing hex IDs. Agent tasks are `Context("c:<id>").AgentTasks`.

| Method & path | Does |
|---|---|
| `GET /api/v1/ping` | `{"app":"projectboard","api":1}`, with no auth, so the phone can check that the address answers before pairing |
| `POST /api/v1/pair` | no auth, and only while the pairing dialog is open (otherwise `403`): the first PAKE step (2.3) |
| `POST /api/v1/pair/{pair_id}/confirm` | no auth: checks the phone's MAC and returns the device id and token (2.3) |
| `GET /api/v1/board` | projects (id, name, colour, parent) and components (id, name, path shown with `~`, project id, open task count, running count, worst state) |
| `GET /api/v1/components/{id}/tasks` | the agent tasks in `openFirst` order (open in drawer order, then done ones, most recently closed first), each with status (2.6) |
| `POST /api/v1/components/{id}/tasks` | `{"text"}` adds a task at the end, like `contextDrawer.addItem`. Blank text gives `400`; text a task already has gives `409` |
| `PATCH /api/v1/components/{id}/tasks/{tid}` | `{"text"?, "done"?}`. Edits text, ticks with `setDone` (so `ClosedAt` is kept right) |
| `DELETE /api/v1/components/{id}/tasks/{tid}` | removes the task. Its terminals are left running, as in the drawer |
| `GET /api/v1/agent/options?component={id}&tasks={tid,…}` | preflight defaults (2.7) |
| `POST /api/v1/components/{id}/start` | `{"task_ids":[…], "extras":{…}, "model", "effort"}` starts the agent and returns `{"session","prompt"}` (2.8) |
| `GET /api/v1/status` | every running board terminal: component, session, title, task IDs, state, last activity. This is the phone's status screen |

`GET` responses carry a weak `ETag`, a hash of the body. The phone sends
`If-None-Match` while polling, and gets `304` when nothing changed.

### 2.6 Task status

Status is worked out per request, off the UI thread, from `tmuxPanes()` and
`taskTermsFrom` (the code the desktop uses for its task-row terminal
buttons):

| `status` | When |
|---|---|
| `waiting` | open, in no terminal (the desktop's clock icon) |
| `done` | ticked done, in no terminal |
| `running` | in a terminal, no hook state yet |
| `active` | in a terminal, `@pb_state = active` (agent working) |
| `idle` | in a terminal, `@pb_state = done` (the agent finished its turn; the task may not be ticked) |
| `attention` | in a terminal, `@pb_state = attention` |

Every task also gets `session` and `activity` (Unix seconds) when it has a
terminal. Hook states only appear if the hooks in the README are set up. The
phone says so (once, under the list) when nothing has ever reported a state.

### 2.7 Preflight options

`GET /api/v1/agent/options` gives the phone everything the desktop
`agentOptions` dialog uses:

```json
{
  "agent": "claude",
  "task_text": "…",              // the one task's text, or TasksText of several
  "extra_context": "…",          // Settings.ExtraContext, for the preview
  "subagents": true, "review": false, "commit": true,   // last choices
  "models":  [{"label":"Opus","id":"opus"}, …],          // AgentModelConfig(provider)
  "efforts": ["low","medium","high","max"],
  "choice":  {"model":"opus","effort":"high"}            // the first task's Agent preset, else lastAgentChoice
}
```

The phone builds the payload preview locally with `remoteapi.Prompt` and
`remoteapi.WithExtraContext`, so it updates as boxes are ticked without a
round trip each time.

### 2.8 Starting the agent remotely

On the desktop, `startAgentTitled` → `openTab` creates an embedded terminal
**and switches the window to it**. That's wrong for a remote start: it would
grab the screen of a desk that may be in use, and the embedded terminal can't
start its pty until it is on the canvas.

Add `startAgentDetached(c, title, prompt, taskID, ch) (session string, err error)`:

1. In `DoAndWait`: check the component and tasks still exist, apply the same
   settings bookkeeping as `agentOptions.run` (save the last subagents,
   review and commit choices and `AgentLast`), call `keepAgentChoice`, and
   build `argv` with `WithExtraContext` + `AgentArgvWith`. Pick the session
   name `tabSession(c.ID, set.nextTabNumber(tmuxSessions()))`. Factor
   `nextTabNumber` out so it works without a `termSet`, since the component's
   page may never have been opened.
2. Outside the UI thread: `tmux new-session -d -s <session> -c <path> --
   <shellJoin(argv)>` followed by `tmuxTagArgs(session, title, taskIDs)`, in
   one tmux command sequence, as `addTerminalTab` does.
3. In `fyne.Do`: `linkTaskTerm`, then refresh the component's terminal page if
   it is built, so the new session shows up as a tab (existing sessions are
   picked up through `componentTabNumbers`), plus a toast.

Remote starts **always use a detached tmux session**, even when
`AgentInOSTerminal` is set. An OS terminal on an unattended desktop can't be
tracked or reached later. Say so in the settings help.

Several tasks at once works as `startAgentOnTasks` does: one prompt from
`TasksText`, the tab tied to all the task IDs (`joinTasks`). The desktop
version only ties the first task; tying all of them is a small improvement
and gives each one a status on the phone.

### 2.9 Status push (later, optional)

`agentStateReported` already hears every hook. A later step can add
`GET /api/v1/events` (Server-Sent Events) that sends
`{"session","state"}` as hooks arrive, so the phone doesn't need to poll. v1
polls, which is simpler and enough.

---

## 3. Phone app (`phoneapp/`)

### 3.1 Stack

- `fyne.io/fyne/v2` mobile driver, the same version as the desktop.
- `container.Navigation` (in the vendored Fyne 2.8) for the page stack and
  back button.
- Server address, device id, token and pinned fingerprint are kept in
  `app.Preferences()`. This is the app's private storage. A keystore would
  be better but Fyne has no API for it, so note that as a known limit. A
  revoke on the desktop is the fix for a lost phone.
- The only third-party dependency is the PAKE library, which the desktop
  uses too (2.3).

### 3.2 Client (`client.go`)

```go
type client struct {
    base        string        // https://host:port
    deviceID    string
    token       string        // sent as "Bearer <deviceID>.<token>"
    fingerprint [32]byte      // pinned at pairing
    http        *http.Client  // Timeout 10s, pinned TLS transport
}

func (c *client) Ping(ctx) error
// Pair runs the whole pairing exchange (2.3) against addr: it records the
// certificate it was shown, runs the PAKE with code, checks the desktop's
// MAC and returns a client with the device id, token and pinned
// fingerprint, ready to be saved.
func Pair(ctx, addr, name, code string) (*client, error)
func (c *client) Board(ctx) (*remoteapi.Board, error)
func (c *client) Tasks(ctx, compID) ([]remoteapi.Task, error)
func (c *client) AddTask / EditTask / SetDone / DeleteTask
func (c *client) Options(ctx, compID string, taskIDs []string) (*remoteapi.Options, error)
func (c *client) Start(ctx, compID string, req remoteapi.StartRequest) (*remoteapi.StartResult, error)
func (c *client) Status(ctx) ([]remoteapi.Terminal, error)
```

Every call runs off the UI thread and comes back through `fyne.Do`. Errors
show as a dialog, or as a bar under the toolbar when polling fails ("Can't
reach the board: retrying…"), so a dropped connection doesn't keep popping up
dialogs.

### 3.3 Screens

**Connect** (first run, and from a gear icon later):
- Entries for the address (`host:port`), the phone's name (remembered) and
  the 6-digit code (numeric keyboard, `widget.Entry` with a validator).
  Hint: "On the desktop, open Settings › Remote API › Pair a phone…".
- **Pair** pings the address first, so a bad address gets its own message
  ("Nothing answered at 100.64.1.7:8765"). It then runs `Pair` and maps the
  failures to plain messages: `403` "Pairing isn't open on the desktop", `409`
  "Another phone is pairing right now", a bad MAC "Wrong code, or something
  is intercepting the connection", and too many tries "Pairing was stopped
  on the desktop; start again there". On success it saves the client and goes
  on to Components.
- Later launches skip this screen and go straight to Components. A changed
  certificate or a `401` (revoked) brings it back with an explanation (2.3),
  and its **Pair again** keeps the address and name filled in.

**Components:**
- A search entry on top filters by name, path and project (a plain substring
  match first; the desktop's `fuzzy.go` could be shared later).
- A list grouped by project, in the project tree's order, with the project's
  colour as a strip on the left. Each row has the name, the `~` path in small
  type, the open task count, and a status dot for the busiest task: green
  working, orange attention, blue done, grey running.
- Tapping a row opens Tasks. The toolbar has **Status** and settings.

**Tasks** (one component):
- An "Add agent task…" entry with an add button at the top. Enter adds.
- A list of open tasks, then a "Done" section of done tasks, dimmed. Each row
  has a status icon (clock / terminal / spinner-ish "working" / warning /
  tick) and the text clipped to three lines.
- Tapping a row opens an action sheet: **Send to Claude**, **Edit**,
  **Mark done / Mark open**, **Delete** (asks "Really?"), **Cancel**.
- **Select** in the toolbar turns on multi-select (tick boxes on rows). With
  some ticked, the toolbar shows **Send N to Claude** and **Mark done**. This
  is the phone's version of the desktop's `m` marking.
- Pull-to-refresh isn't in Fyne, so add a refresh button to the toolbar. The
  screen also polls every 3 s while it is shown and the app is in the
  foreground (`app.Lifecycle()` `OnEnteredForeground` /
  `OnExitedForeground`), using ETags.

**Preflight** (pushed on Send). It copies the desktop dialog, top to bottom:
- The title "Start claude – <component>".
- The task text as a preview (low importance, wrapped).
- A **Payload** accordion with the full prompt, rebuilt live with
  `remoteapi.Prompt` + `WithExtraContext`.
- An **Additional context** accordion with a multi-line entry, not remembered.
- Checks for **Use subagents**, **Bug and security review after the
  changes** and **Commit the changes when the work is done**, preset from
  the options.
- A **Model** select and an **Effort** slider with its label, shown only when
  there are two or more of each, as in `agentModelPicker`.
- **Cancel** / **Start** (high importance). Start is disabled while the request
  runs, so a double tap can't start two agents. On success it pops back to
  Tasks with a toast-like banner "Started in <session>", and the task's
  status turns to running on the next poll.
- Keyboard hotkeys from the desktop (S/B/C/X/M) aren't needed on a phone.

**Status:**
- Every running board terminal, newest activity first: component name, the
  task text (or the tab title), state chip, and "active 2 min ago".
- Tapping one opens that component's Tasks.
- Polls every 3 s in the foreground.
- When a terminal goes to `attention` or `done` between polls, call
  `fyne.CurrentApp().SendNotification`. This only works while the app is
  running; real push would need FCM/APNs, which is out of scope.

### 3.4 Packaging

`phoneapp/FyneApp.toml`:

```toml
[Details]
Icon = "Icon.png"          # reuse dpkg/usr/share/icons/.../projectboard.svg rendered to PNG
Name = "Projectboard"
ID = "io.github.penguinpowernz.projectboard.phone"
Version = "0.1.0"
Build = 1
```

Makefile targets:

```make
phone-apk:
	cd phoneapp && fyne package -os android -release
phone-run:   # desktop preview of the phone UI
	cd phoneapp && go run -tags mobile .
```

`fyne package -os android` needs the Android NDK (`ANDROID_NDK_HOME`) and the
`fyne` CLI (`go install fyne.io/tools/cmd/fyne@<version matching v2.8>`). The
`-tags mobile` run gives a phone-shaped window on the desktop for quick work
without a device.

---

## 4. Testing

- `remoteapi`: table tests for `Prompt`, `TasksText` and `WithExtraContext`
  (moved from the root tests), and JSON round trips of the wire types.
- Desktop handlers (`remote_test.go`), using `httptest` and the fake
  `remoteBoard`:
  - auth: a missing, wrong or revoked device token gives 401, and the
    back-off gives 429
  - pairing: `403` with the window shut; `409` for a second attempt while one
    runs; the right code pairs and stores only the token's hash; a wrong code
    fails, and the third failure closes the window; a different fingerprint
    on the phone's side fails as a wrong code would (simulates someone in the
    middle); an attempt left unconfirmed for 30 s expires; the code is unusable
    after success, cancel or timeout
  - each CRUD route: success, unknown component or task gives 404, blank text
    gives 400, an oversized body gives 413
  - `done` sets and clears `ClosedAt`
  - start: argv built through `AgentArgvWith` (text starting with `-` goes
    after `--`), extras applied, last choices saved, multi-task prompt,
    the session tagged with all the task IDs. Swap the tmux runner for a fake
    as the existing tmux tests do.
  - status mapping from a canned `tmuxPane` list: every row of the 2.6 table
- Server lifecycle: enabling, disabling and changing the address on a
  loopback port; certificate generation is idempotent and creates the key
  with 0600.
- Phone (`phoneapp/*_test.go`) with `fyne/test` and a fake client: the
  preflight payload updates as boxes are ticked; Start is disabled while the
  request runs; a changed fingerprint or a `401` goes back to Connect with
  the right message. A test also runs the phone's `Pair` against the real
  desktop handlers through `httptest.NewTLSServer`, end to end.
- By hand: Android emulator or device on the LAN or Tailscale against a
  running board, with Claude Code hooks set up, checking that states move
  waiting → active → idle/attention and that the desktop shows the new tab
  and toast without changing view.

---

## 5. Milestones

Each is one commit that builds and passes tests.

1. **`remoteapi` package**: wire types, plus `Prompt` / `TasksText` /
   `WithExtraContext` moved out of the root package with wrappers left behind.
2. **Settings + server shell**: `RemoteAPISettings`, the settings page group,
   cert/key generation, start/stop on save, `ping`, device-token auth,
   back-off.
3. **Pairing**: the PAKE library, the pairing dialog, the `pair` routes, the
   paired phones list with Revoke, and a Go-only `Pair` client function
   tested end to end against the handlers.
4. **Read endpoints**: `board`, `tasks`, `status`, with the status mapping and
   ETags.
5. **Write endpoints**: add, edit, done, delete through `DoAndWait` +
   `itemsChanged`, plus toasts.
6. **Remote start**: `options`, `startAgentDetached`, `start`, and the
   terminal page picking up the detached session.
7. **Phone: client + connect screen**, with pairing, pinning and stored
   preferences.
8. **Phone: components and tasks** (CRUD, multi-select).
9. **Phone: preflight + start.**
10. **Phone: status screen, polling, in-app notifications.**
11. **Packaging + docs**: Makefile targets, `FyneApp.toml`, icon, and a README
    section on turning on the API, pairing, the security notes and
    Tailscale.

Later: SSE events (2.9), terminal output (read-only `tmux capture-pane`),
killing terminals, the other context sections, playing statements of work
from the phone.

---

## 6. Decisions taken (change before building if wrong)

- **"Tasks" means agent tasks** (`Context.AgentTasks`), the ones that can be
  sent to Claude. Plain tasks and the other sections can use the same routes
  later with a `section` path segment.
- **One module, shared `remoteapi` package**, rather than a separate
  `go.mod` for the phone. This keeps the prompt builder in one place.
- **TLS with a pinned self-signed certificate**, rather than plain HTTP. It
  costs little and keeps tokens off the wire.
- **Pairing with a 6-digit code shown on the desktop and typed on the
  phone**, run as a PAKE bound to the certificate fingerprint. This means
  there's no token to copy, no fingerprint to compare by eye, and no Allow
  click. It needs one dependency; sending the code itself would not be
  safe (2.3).
- **A token per phone, stored hashed**, with Revoke in the settings, rather
  than one shared token.
- **Remote starts always use a detached tmux session** and never move the
  desktop window to the terminal page.
- **Polling (3 s, ETags) in v1**; SSE later.
