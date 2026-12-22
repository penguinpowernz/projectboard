# bugwork: security and bug fixes from the 2026-12-20 code review

This is a work list for agents. Each item is independent and can be done in
its own commit. Items are ordered by priority; do them top to bottom unless
told otherwise.

## Ground rules

- Commit on the branch that is checked out (master). **Do not create
  branches.** (The user's global CLAUDE.md requires this.)
- One item per commit. Name the item ID (e.g. `BW-1`) in the commit message.
- Every fix needs a regression test that fails before the fix and passes
  after it. The existing tests show the style (e.g. `readme_test.go`,
  `docs_test.go`, `daemons_test.go`).
- Run `go vet ./...` and `go test -count=1 .` before committing. Both pass on
  `bd70d20`.
- Don't use `go test -race` as a pass/fail gate. It reports about 337
  races on a clean tree. All but one come from Fyne's *test* driver, which
  runs `fyne.Do` on the calling goroutine. The other is inside
  `fyne-io/terminal` (`Terminal.Resize`). None of them points at a bug in
  this repo except BW-7.
- When an item is done, tick its box below and add the commit hash.

## Status

| ID   | Sev    | Title                                                                  | Done |
|------|--------|------------------------------------------------------------------------|------|
| BW-1 | Medium | Markdown tables get past `stripImages`/`stripLinks`                    | [x] 277053e |
| BW-2 | Medium | README links aren't filtered (the docs page filters them)              | [x] 9d131a5 |
| BW-3 | Low    | Wiki markdown is rendered without any sanitising                       | [x] 308f7a7 |
| BW-4 | Low    | `board.json` is world-readable; Save resets its mode and replaces a symlink | [x] 42a3673 |
| BW-5 | Low    | The daemon "no privilege elevation" guard is easy to get around        | [x] 6d10f0a |
| BW-6 | Low    | Single-instance socket: blocking/unbounded reads, startup race, exit removes another instance's socket | [x] 276ae6d |
| BW-7 | Low    | Data race: Debian packages scan reads `Component.Path` off the UI thread | [x] 08ce194 |

---

## BW-1 (Medium): markdown tables get past `stripImages` / `stripLinks`

**Where:** `readme.go:76` (`stripImages`) and `docs.go:240` (`stripLinks`).
README rendering (`readme.go:61`, `readmeSegments`) and the docs page
(`docs.go:224`, `docSegments`) both use them.

**Problem.** Fyne v2.8's markdown parser has the goldmark table extension on
and returns a `*widget.TableSegment`. Its cells are in `Headers
[][]RichTextSegment` and `Rows [][][]RichTextSegment`. Both strip
functions only walk into `*widget.ParagraphSegment` and
`*widget.ListSegment`, so any image or link inside a table cell is left as
it is.

**Impact.**
- Simply **opening** a README or markdown doc from an untrusted repository
  with `| ![x](https://attacker/pixel.png) |` makes the board fetch that URL
  (Fyne registers an http/https storage repository in `app.New`). That leaks
  the user's IP and the time they opened the repo, and can send GET requests
  to hosts on the local network. This is exactly what the comment on
  `readmeSegments` says can't happen.
- A `file:`, custom-scheme (`vscode://`, `ssh://`, …) or relative link inside
  a table cell can be clicked on the docs page and goes to `xdg-open`. This is
  what `stripLinks` exists to prevent.

**Reproduction (confirmed during review).** This test logs
`*widget.ImageSegment` and `*widget.HyperlinkSegment` surviving in the table
cells:

```go
md := "| a | b |\n|---|---|\n| ![px](https://example.invalid/p.png) | [x](file:///etc/passwd) |\n"
segs := stripLinks(stripImages(widget.NewRichTextFromMarkdown(md).Segments))
// segs[0] is *widget.TableSegment; Rows[0][0][0] is still *widget.ImageSegment,
// Rows[0][1][0] is still a *widget.HyperlinkSegment with a file: URL.
```

The existing tests miss this because their walkers (e.g. `walk` in
`docs_test.go` near line 98) don't go into tables either.

**Fix.**
1. Replace the two functions with one recursive sanitiser, e.g. in a new
   `mdsafe.go`:
   ```go
   // sanitizeSegments replaces images with their alt text and, if
   // keepWebLinks, turns every link that isn't http/https/mailto into
   // text (with !keepWebLinks every link becomes text). It walks every
   // container segment Fyne has: paragraphs, lists and tables.
   func sanitizeSegments(segs []widget.RichTextSegment, keepWebLinks bool) []widget.RichTextSegment
   ```
   It must recurse into `ParagraphSegment.Texts`, `ListSegment.Items`,
   `TableSegment.Headers[i]` and `TableSegment.Rows[r][c]`. Keep
   `stripImages`'s label format (`[image]` / `[image: title]`) and
   `safeLinkScheme` as they are.
2. Add a `default:` branch that handles unknown container types so a future
   Fyne segment type can't silently slip through. Simplest: if the segment
   type is not one of the known leaf types (`TextSegment`,
   `SeparatorSegment`, `CodeBlockSegment`, `CheckBoxSegment`) or a container
   handled above, replace it with a `TextSegment` of its `Textual()`.
3. Use it in `readmeSegments` and `docSegments`. Delete or rewrite
   `stripImages`/`stripLinks` so nothing calls the old, partial versions.
4. Check `grep -rn 'TableSegment\|Segment struct' vendor/fyne.io/fyne/v2/widget/`
   for any other container segment types and handle them too.

**Tests.**
- A table with an image and a `file:` link in header *and* body cells, run
  through both README and docs rendering. Assert that no `*ImageSegment`
  remains anywhere and that no `*HyperlinkSegment` with a non-web scheme
  remains anywhere.
- Update the test walkers in `docs_test.go`/`readme_test.go` to go into
  tables, so they really check what they claim to.

---

## BW-2 (Medium): README links aren't filtered

**Where:** `readme.go:61-72` (`readmeSegments`). It is used by the README modal
(`readme.go`, about line 197) and the component page (`componentinfo.go:436`,
`loadReadme`).

**Problem.** `readmeSegments` strips images but not links. The docs page
renders the *same kind of file* (markdown from someone else's repo) and
runs `stripLinks` on it, because a clicked link goes to `xdg-open`. A
README with `[Build instructions](file:///home/user/Downloads/x.desktop)` or
`[open](someapp://…)` is clickable on the component page and in the README
modal. Custom URI handlers have a long history of being turned into code
execution, so the docs page's rule should hold for READMEs too.

**Fix.** Once BW-1 is done, call `sanitizeSegments(segs, true)` in
`readmeSegments`. That keeps http/https/mailto links and turns the rest into
text. Update the comment on `readmeSegments` to say so.

**Tests.** In `readme_test.go`: a README with an `https:` link (kept as a
`HyperlinkSegment`), plus `file:`, `vscode:` and relative links (all turned
into `TextSegment`), including one nested in a list item.

---

## BW-3 (Low): wiki markdown is rendered without sanitising

**Where:** `componentinfo.go:621-626` (`renderWiki` → `p.wikiView.ParseMarkdown`),
`contextdrawer.go:322` and `contextdrawer.go:580` (`d.wikiPreview.ParseMarkdown`).

**Problem.** The user writes the wiki text, but it is often pasted from
elsewhere (agent output, web pages). A pasted `![](https://…)` is
fetched whenever the wiki is rendered, and `file:`/custom-scheme links can
be clicked. That's inconsistent with the rest of the app.

**Fix.** Add a helper and use it at all three places, instead of
`ParseMarkdown`:
```go
func setSafeMarkdown(rt *widget.RichText, md string) {
    rt.Segments = sanitizeSegments(widget.NewRichTextFromMarkdown(md).Segments, true)
    rt.Refresh()
}
```
(Depends on BW-1.) The placeholder strings passed to `ParseMarkdown`
elsewhere (`"*Loading…*"` etc.) are constants and can stay.

**Tests.** Render a wiki holding an image and a `file:` link on the info page
and in the drawer preview, then assert neither survives. The existing info
page and drawer tests show how to build the UI under the test driver.

---

## BW-4 (Low): `board.json` is world-readable; Save resets its mode and replaces a symlink

**Where:** `model.go:199-212` (`Board.Save`).

**Problem.**
- The directory is created `0o755` and the file written `0o644`. The board
  holds every wiki page, agent task, research task, statement of work and the
  "extra context" setting, which can easily include private notes or
  secrets. Any other local user can read it (confirmed:
  `~/.config/projectboard/board.json` is `-rw-r--r--` on the dev machine).
- Each save writes `board.json.tmp` with a fixed `0o644` mode and renames it
  over the board. So a user who `chmod 600`s their board has it reset to
  `0644` at the next save.
- If `board.json` (or `$PROJECTBOARD_FILE`) is a symlink, e.g. into a
  dotfiles repo, the rename replaces the link with a regular file and the
  real target stops getting updates.
- There's no `fsync`. A crash right after a save can leave an empty or
  truncated board on file systems that don't order rename after data.

**Fix.**
1. Resolve the real path first: `real, err := filepath.EvalSymlinks(b.path)`.
   If it doesn't exist yet, use `b.path`. Write the temp file *next to the
   real target* and rename onto the real target.
2. Mode: if the target exists, reuse its `Mode().Perm()`, otherwise use
   `0o600`. Create the directory with `0o700` (`MkdirAll` leaves an existing
   directory alone).
3. Create the temp file with `os.CreateTemp(dir, ".board-*.json")` rather
   than a fixed `.tmp` name. `Chmod` it, write, `Sync`, `Close`, `Rename`, then
   `Sync` the directory (open it and call `Sync`; ignore errors from that last
   step). Remove the temp file on any error.
4. Don't chmod an existing user's file from `0644` to `0600` silently. Just
   keep whatever mode it has (step 2). Mention in the commit message that
   existing users can `chmod 600` it themselves.

**Tests** (use `t.TempDir()` and `PROJECTBOARD_FILE`-style paths):
- New board → file mode `0600`.
- Existing file at `0640` → still `0640` after Save.
- `board.json` is a symlink to `real.json` → after Save the link is still a
  link and `real.json` has the new content.
- No `*.tmp` / `.board-*` files are left in the directory after Save.

---

## BW-5 (Low): the daemon "no privilege elevation" guard is easy to get around

**Where:** `daemons.go:166-217` (`daemonManager.start`), `daemons.go:388`
(`validateDaemonBinary`), `deniedBinaries` at `daemons.go:51`.

**Problem.** The file comment says daemons run "never sudo or any other way of
gaining privileges". The checks only refuse files whose *name* is on a
deny list, and files with their own setuid/setgid bit. Any of these still
gains privileges:
- a script in the component folder with `#!/usr/bin/sudo /bin/sh` (the kernel
  honours the setuid bit of the *interpreter*);
- a binary with file capabilities (`setcap cap_setuid+ep ./x`), which
  `validateDaemonBinary` doesn't look at;
- any allowed binary or script that runs `sudo`/`pkexec` itself.

This isn't exploitable from outside, because the user picks the binary. But the
guarantee in the code and UI isn't true, and a cloned repo's "server"
binary or script is exactly what people start here.

**Fix:** make the kernel enforce it with `no_new_privs`, which stops setuid
bits and file capabilities working for the daemon and everything it starts:
1. Add a hidden subcommand to `main()` (next to `hook`, `main.go:20`):
   `projectboard __daemon-exec <argv0> <resolved-bin> [args...]`. It must:
   `runtime.LockOSThread()`; call
   `unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0)` (from
   `golang.org/x/sys/unix`, which is already in `vendor/`; check
   `go.mod` and add it as a direct dependency if needed); then
   `syscall.Exec(resolvedBin, append([]string{argv0}, args...), os.Environ())`.
   On any failure it prints to stderr and exits 127. Lock the thread because
   the prctl is per-thread and `Exec` must run on that same thread.
2. In `daemonManager.start`, build the command as
   `exec.Command(selfExe, "__daemon-exec", spec.Binary, bin, spec.Args...)`,
   where `selfExe` comes from `os.Executable()`. Keep `Dir`, `Setpgid`,
   `Pdeathsig`, `WaitDelay` and the output ring as they are. Process group
   and pdeath signal survive `execve`, so stop/kill keep working.
3. **Do not** set `PR_SET_NO_NEW_PRIVS` in the board process itself. It would
   carry over to the embedded terminals and break `sudo` there.
4. Keep `deniedBinaries` and the setuid check as early, friendlier errors.
   Change the file comment to say no_new_privs is what actually enforces it.
5. On non-Linux builds keep the current behaviour. Put the prctl behind a
   `//go:build linux` file, matching how `sockowner_unix.go` /
   `sockowner_windows.go` are split.

**Tests.**
- Unit: `start` builds an argv of `[self, "__daemon-exec", spec.Binary, resolved, args...]`.
  Factor out a `daemonCommand(...) *exec.Cmd` helper to test this without
  starting anything.
- Integration (Linux only, skip elsewhere): start a daemon that is a shell
  script running `grep NoNewPrivs /proc/self/status`. Its log must show
  `NoNewPrivs:	1`. Use `os.Executable()` of the test binary. `TestMain` in
  `main_test.go` must send `__daemon-exec` to the same code path, as
  `main()` does.
- Existing `daemons_test.go` tests (stop, logs, stats) must still pass.

---

## BW-6 (Low): single-instance socket robustness

**Where:** `tray.go:65-79` (`sendToRunning`), `tray.go:82-120` (`listen`).

**Problems.**
1. The accept loop handles connections one at a time and calls
   `bufio.NewReader(conn).ReadString('\n')` with **no deadline and no size
   limit**. A client that connects and stalls (a hook process that gets
   stopped, a stray `nc -U`) blocks every later `--toggle` and every hook
   state report until it goes away. One without a newline can make the board
   buffer as much as it is sent.
2. Startup race: two instances started together (e.g. autostart plus a
   keyboard shortcut) both fail `sendToRunning`. Then both `os.Remove(path)`
   and `net.Listen`. The second takes the socket from the first, and both
   run against the same `board.json`. Each save overwrites the other's
   changes, so data is lost.
3. On exit, `SetOnStopped` removes `path` without checking that it is still
   this instance's socket. After (2), the first instance to quit deletes the
   socket the other one is listening on.

**Fix.**
1. Handle each connection in its own goroutine. Call
   `conn.SetReadDeadline(time.Now().Add(2 * time.Second))` and read through
   `bufio.NewReader(io.LimitReader(conn, 512))`. The commands are a few words,
   so 512 bytes is plenty. Keep `fyne.Do` for anything that touches the UI.
2. Take an exclusive lock before listening:
   `syscall.Flock(fd, LOCK_EX|LOCK_NB)` on `socketPath()+".lock"`, opened with
   `O_CREATE|O_RDWR`, mode `0600`, in the same private directory. Keep the
   fd open for the life of the process. If the lock is held, another
   instance is starting: retry `sendToRunning` a few times over ~2s and exit,
   rather than starting a second board. Only the lock holder may remove and
   create the socket. Put this behind `//go:build !windows`, as with
   `sockowner_*.go`.
3. On exit, remove the socket only while holding the lock. With (2) in place,
   that is always this instance.

**Tests.**
- A client that connects and sends nothing doesn't stop a second client's
  `show` from being handled (use a `ui` from the existing test helpers, or
  factor the per-connection handler into a function and test that).
- A line longer than the limit is ignored, not buffered.
- `acquireInstanceLock` (or whatever it ends up being called) refuses a
  second lock in the same process on a different fd. `flock` locks belong
  to open file descriptions, so this works in one process.

---

## BW-7 (Low): data race in the Debian packages scan

**Where:** `debpkgs.go:194-230` (`loadDebPkgs`), reads at `debpkgs.go:213` and
`debpkgs.go:216`.

**Problem.** The background goroutine reads `t.comp.Path` through the shared
`*Component`. The UI thread can change `Component.Path` at the same time
(component edit dialog), which is a real data race in the production
build, not a test-driver artifact. Every other background loader
(`binaries.go`, `gitstatus.go`, `gitview.go`, `docs.go`) copies the path
before starting its goroutine.

**Fix.** Add `path string` to the local `target` struct, fill it with
`c.Path` on the UI thread while building `targets`, and use `t.path` in the
goroutine. Only use `t.comp` in the goroutine as an opaque pointer to put in
`debPkgRow`.

**Test.** Optional. A test that starts `loadDebPkgs` and then edits a
component's `Path` would show the race under `-race`, but the test driver's
noise (see Ground rules) makes it hard to isolate. A code-level fix plus a
short comment is enough.

---

## Reviewed and found OK (don't redo)

These were checked and need no work:

- **Shell/argv handling:** `runCommandArgs` (`run.go`) passes values as
  `"$@"` and env vars, never spliced into the shell string.
  `AgentArgvWith` passes the task as one argv entry, with `--` before a task
  that starts with `-`. `shellJoin` (`tmux.go`) single-quotes every word for
  tmux.
- **tmux targets** use `=name` (exact match). Session names are filtered to
  `[A-Za-z0-9-]` by `tmuxPrefix`.
- **Socket location:** `socketPath`/`privateDir` (`tray.go`) refuse
  symlinks, other owners and loose permissions.
- **Hook subcommand:** `runHook` only accepts the three known states.
  `parseStateCmd` validates the line.
- **Docs page:** `findDocs` checks that a symlinked document points at a
  document. `readDoc`/`readReadme` refuse FIFOs and cap the size.
  `renderPDF`/`openWithDefault` refuse relative paths (option injection).
- **Daemon path checks:** `validateDaemonBinary` resolves symlinks and keeps
  the binary inside the component folder (BW-5 covers the privilege part).
- **SoW JSON import:** `parseSoW` caps the input size, number of phases,
  number of tasks and text length, and rejects trailing data.
- **Git:** `runGit` uses `-C dir`, a timeout, `GIT_TERMINAL_PROMPT=0`, and
  parses NUL-separated porcelain v2.
- **Embedded terminals inheriting `$TMUX`** (board started from inside tmux)
  is fine. tmux's nesting check compares the client's tty with pane ttys,
  and the embedded terminal's pty isn't one of them.
