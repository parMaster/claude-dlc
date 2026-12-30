# taskhub: the task list as one Go binary

**Goal:** the same task list, with the same shortcut and the same tasks, runs from one Go binary, and `tasks.py` is gone.

**Kind of change:** migration

**Execution:** fresh session, because the plan is self-contained and all decisions are settled. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

`/agterm:tasks` works, but it is a Python prototype, and the user doesn't want a Python server. The next iterations of `docs/plans/wbs-task-hub.md` let agents report into the same store and add to the same server. The port comes first, or each of them would be written twice.

Nothing changes for the user. `docs/plans/completed/2026-12-30-agterm-tasks.md` holds the behavior to keep, and its decisions and traps still apply, except the ones about Python.

```
before   shortcut, app.launched ─▶ python3 …/tasks.py ─▶ server (tasks.py) ─▶ tasks.db
         /agterm:tasks ──────────▶ python3 …/tasks.py setup

after    shortcut, app.launched ─▶ ~/go/bin/taskhub ───▶ server (taskhub) ──▶ the same tasks.db
         /agterm:tasks ──────────▶ taskhub setup
```

## Decisions

**Chosen by the user**

- **The binary and its folder are named `taskhub`.** The folder is at the root of this repo. Its module is `github.com/parMaster/claude-dlc/taskhub`, and its release tags look like `taskhub/v0.1.0`.
- **The SQLite driver is `github.com/ncruces/go-sqlite3`,** used through `database/sql`. `modernc.org/sqlite` was dropped because it brings 9 indirect modules instead of 3. This is the only direct dependency. Any other one needs the user's approval.
- **Install is `go install github.com/parMaster/claude-dlc/taskhub@latest`,** or `make install` in a checkout, as in overlook. If `taskhub` is missing, the skill shows that command and stops. It doesn't install anything itself. Prebuilt binaries were dropped because they need a release workflow.
- **There is no version check between the plugin and the binary.** The plugin calls commands by name, and taskhub keeps old names working. A command it doesn't know exits 2 and prints the install line as the way to update.

**The binary**

- **The commands stay `setup`, `open`, `launched` and `serve`.** One table of commands maps names to functions, so the report commands can join later. Don't add stubs for them. The usage text also prints the build's version from Go's build info.
- **The layout is flat, like overlook's:** one `main` package, the page embedded from `assets/`, and a Makefile with `install`, `update` and `test`.
- **The contract with a running prototype stays:** the folder, the file names in it, `flock` on `server.lock` and `open.lock`, `server.json`, `origin.json`, the routes, the page path `/agterm-tasks` and the header `X-Tasks-Secret`. This is what lets taskhub stop the Python server and recognize its row.
- **A server's version is the hash of its own executable file.** The page is embedded, so one hash covers the code and the page. `open` replaces a server whose hash differs, as today.
- **The schema stays at version 1, with the same statements.** The port adds no migration. The text for a store that is too new now says to update taskhub.
- **`main` sets the umask to 077 before anything else,** for every command (see Traps).

**The plugin**

- **The conf code is rewritten in Go inside taskhub,** because taskhub reads no plugin files. `agterm_conf.py` stays as it is, for the sidebar panel's setup.
- **Setup writes the full path of the running binary into the conf lines,** starting with `~` where the prototype did that.
- **The skill runs `taskhub setup` by its bare name.** `approve-overlay.sh` approves exactly `taskhub setup` and `taskhub open`. This trusts the user's `PATH`, as it already does for `python3`. A wrapper script that looks for the binary was dropped, because the report commands will be called by name too.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new features, and no change to how the page looks or behaves.
- Not included: report commands, agents, answers, prompts, a router.
- `webrev.py`, `inbox.py`, `mailbox-chat.py` and the sidebar panel don't change.
- Nothing outside `taskhub/` imports from it, and it reads no plugin files at run time.
- The build works with `CGO_ENABLED=0`. No new hub code in Python, test helpers included.
- Everything works in manual permission mode.
- The repo is public: no personal paths, names or machine details, and only made-up tasks in tests and fixtures.
- Edit docs with plain edits, not scripts. Keep commits local; don't push.

## Traps

**Store**

- The driver creates SQLite's side files with mode 0666 minus the umask, not with the store's mode (`vfs/file.go` in the driver). In a trial, `tasks.db-journal` came out as 0644. The Python code relied on SQLite copying the mode.
- `database/sql` keeps a pool of connections, and `foreign_keys` and `busy_timeout` count per connection. Set them with `_pragma` in the address, not with one `Exec`.
- The driver starts transactions with `BEGIN IMMEDIATE` by default, but a read-only one with `BEGIN DEFERRED`. Writes need the first, and the snapshot needs the second.
- The address is a URI, so a store path with `?`, `#` or `%` must be escaped.
- Times are `REAL` seconds since 1970, and the page computes ages from them (`age` in `tasks.html`). Don't store `time.Time`.

**Server**

- Go encodes an empty slice that was never made as `null`. The page checks `if (got.tasks)`, so with `null` an empty list never starts. `t.notes.slice` fails on `null` as well.
- An `os.File` that nothing refers to is closed by the garbage collector, and that frees the `flock`. The server must hold on to its lock file until it exits.
- `ensure_server` shows the last line of `server.log` as the reason for a failed start. A Go panic ends in a stack trace, so an expected failure must print one line and exit.
- `net/http` logs its own errors to stderr, which is `server.log`. Requests hold customer text, so that logging must be off.
- Python refuses `true` and `1.0` as a task number (`need_task`), and a body above 8 MB before reading it. Bad JSON types must give 400, not 500.

**agterm and setup**

- `hooks.conf` can hold other `on app.launched` lines, such as the panel's `inbox.py refresh`. Only the line that runs `tasks.py` or taskhub may be replaced.
- `add_command` changes only the end of the keymap line, from `python3` on. That is how a changed or removed shortcut survives. It has to recognize the Python form, quoted or not, and any older path of taskhub.
- `go run . setup` runs from a temporary folder that disappears. Setup must refuse to write such a path into the conf files.
- The conf lines on this machine run `tasks.py` from this checkout. Once the file is deleted, the shortcut is dead until `taskhub setup` has run.
- A press of the old shortcut replaces the Go server with the Python one, because their versions differ. Close no gap in code for this; just run setup right after the install.
- A command that agterm runs gets `AGT_SOCKET`, `AGT_SESSION_ID` and `AGT_WINDOW_ID`. A session's shell gets `AGTERM_*` names (`in_agterm`, `open_command`).
- `go install …@latest` finds taskhub only after a push. Until then, `make install` is the only way to get it.
- The repo's CI job runs `tests/run.sh` on Linux and sets up no Go. The driver needs Go 1.26.

## Definition of Done

- [x] taskhub opens a store that the prototype wrote, shows its tasks, notes and drafts, and gives the next task the next number. Proof: a test on a small fixture written by `tasks.py` with made-up tasks, made before `tasks.py` is deleted
- [x] `taskhub open` stops a running Python server, starts its own, and replaces the prototype's row in its place. Proof: a live run against the real `tasks.py serve` on a temporary `XDG_STATE_HOME`, with its output shown to the user
- [x] Every case in `tests/test_tasks.py` has a Go test that checks the same thing, with a fake `agtermctl` written in Go. Proof: a table in the final report that maps each old case to its Go test
- [x] An empty store gives `[]` for the tasks, and a task without notes gives `[]` for its notes. Proof: a test on the raw JSON
- [x] The store, its side files and all other files are 0600, also when the umask was 022 before. Proof: a test that looks at them during an open write
- [x] A lock survives garbage collection. Proof: a test that forces a collection in a running server and then fails to take the lock
- [x] Setup turns both Python lines into taskhub lines, keeps a changed or removed shortcut and all other lines, and a second run changes nothing. Proof: tests on conf files with the prototype's lines, quoted and unquoted
- [x] Setup from `go run` writes nothing and says to install first. Proof: test
- [x] An unknown command exits 2 and prints the install line. Proof: test
- [x] The approve hook allows exactly `taskhub setup` and `taskhub open`, and stays silent for `serve`, `launched`, added arguments, chained commands and other paths. Proof: cases in `tests/run.sh`
- [x] Without the binary, `/agterm:tasks` shows the install command and stops. Proof: one live run with taskhub off the `PATH`
- [x] In manual mode, `/agterm:tasks` causes no permission prompt. Proof: one live run
- [x] The sidebar panel's setup works as before. Proof: its existing tests pass unchanged
- [x] The user's own list moved over: all tasks are there, the shortcut works from a session and from the list, and the page looks the same. Proof: the user checks it live, after a backup of the store
- [x] The list survives a restart of agterm. Proof: a real restart, done with the user
- [x] `tasks.py`, `assets/tasks.html`, `tests/test_tasks.py` and their block in `tests/run.sh` are deleted. Proof: `grep` for the names finds only the changelog, the plans, and the code and tests that replace old conf lines
- [x] CI runs `go vet` and `go test` for `taskhub/` in a job of its own, with the Go version from `go.mod`. Proof: the workflow file; the first real run comes after the push. Without `-race`, because the tests start hundreds of processes and each race build takes over a second to start: minutes instead of 10 seconds

## Work order

1. Write the fixture with `tasks.py`.
2. Store, then server, each with its tests.
3. `open`, `launched` and setup, with their tests.
4. The live handover from the real Python server, on a temporary store.
5. The skill, the approve hook and CI.
6. Back up the user's store, run `make install` and `taskhub setup`, and check live with the user.
7. Only then delete the Python version. Deleting it earlier breaks the user's shortcut.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `go test ./...` in `taskhub/`
- [x] linter passes: `golangci-lint run ./...` in `taskhub/`
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: the install step, the flow, the conf lines, how to stop the server, and the approve hook
- [x] CLAUDE.md updated: the `taskhub/` folder, its tests and its release tags
- [x] `.gitignore` covers the built binary
- [x] agterm version is a minor bump with a `CHANGELOG.md` entry, and taskhub 0.1.0 has an entry of its own
- [x] iteration 1b is marked done in `docs/plans/wbs-task-hub.md`, and its table of existing parts names taskhub
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.1.0` and push the tag, with the user's approval.
- Then run the `go install` command once from outside the repo, to prove that route works.
