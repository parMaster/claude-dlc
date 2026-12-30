# agterm task list

**Goal:** one shortcut opens a list of all the user's tasks in agterm, where a new task takes one line and nothing typed is ever lost.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and every open question is settled. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

Work arrives from many sides: planned queues, bug reports, customer questions, quick requests, security alerts. A terminal shows sessions, so nothing shows what's left, what's done and what needs the user. Many of these tasks have no agent session at all.

This adds "Tasks": a store, a small local server, and a page in agterm. It is the first iteration of `docs/plans/wbs-task-hub.md`. Later iterations let agents report into the same store, so the store must be able to grow.

The approved look is the clickable mock at `tmp/hub-mock/tasks.html`. The user expects to tune it during real use.

```
┌ New task, Enter to save. @project to pick a project   @web ┐
└────────────────────────────────────────────────────────────┘
6 open   2 needs me   1 waiting   2 done                 Tasks

support 1
 ○ #47  Answer the customer about the export    needs me    4m
web 3
 ○ #45  Button overlaps the footer on small …              50m
 ○ #41  Write the release notes                             1d
 ◌ #43  New logo files from design               waiting    5h
```

## Flow

```
shortcut ──▶ tasks.py open
               ├─ server dead or running older code? ──▶ start the current one
               ├─ row is open and connected? ──▶ select it
               └─ otherwise ──▶ open a new row, close the stale one
                                   │  address holds a one-time code
                                   ▼
page ── code ──▶ server ── secret ──▶ page ── every call carries the secret ──▶ server ──▶ SQLite

agterm "app.launched" ──▶ tasks.py launched ──▶ start the server, replace the row agterm restored
```

## Decisions

**Tasks**

- **A task has a number, a title, a project, a state and notes.** Numbers are global and never reused.
- **Four states: left, needs me, waiting, done.** A new task is "left". The user sets every state by hand in this iteration. Reopening a done task makes it "left".
- **The project is a plain name.** `@name` anywhere in the input picks it; without one the task goes to the last project used. There is no list of projects to maintain.
- **Projects are ordered by their newest task.** Inside one, "needs me" comes first, then left, then waiting, with the newest number on top.

**Store**

- **SQLite, in `claude-dlc/tasks/` under the state folder** (`XDG_STATE_HOME`, else `~/.local/state`). The folder is mode 0700 and the files are 0600. One JSON file per item, as in the inbox, was dropped: agents will write at the same time as the page, and numbers need a counter.
- **The schema has a version, and each start applies the missing steps.** This is how agent, session, steps and conversation arrive later, so no empty columns for them now. Code that meets a newer schema than it knows refuses to write and says so.
- **Drafts are in the store too.** The page saves a half-written task or note a moment after each keystroke. Browser storage was dropped, because it would put customer text outside the store.
- **The page gives each new task and note an id of its own.** A retry after a lost reply then can't save it twice.

**Server**

- **The shortcut and agterm start it; nothing is installed in macOS.** After a crash the page says "Not connected, press the shortcut" and keeps the typed text. launchd was dropped because it needs its own install, update and removal. A visible session was dropped because closing its row would stop the list.
- **A running server reports which code it runs.** `open` replaces a server whose code differs from the file on disk, so a plugin update takes effect at the next press.
- **One server at a time, held by a file lock, not a saved pid.** The system frees the lock when the process dies. The port is chosen by the system at each start.
- **Each start makes a new secret,** stored in a 0600 file beside the store. The page never gets it in its address, because agterm saves addresses (see Traps). It gets a one-time code that expires in 30 seconds, and swaps it for the secret.
- **Every request needs the exact `Host`. Every data call needs the secret in a header. Every write also needs the exact `Origin`.** Loading the page itself returns no task data.

**Page**

- **It is a row of its own in the sidebar** (`session overlay open --url … --page`), so it never competes with a `webrev` overlay. An overlay on the current session was dropped, because agterm refuses a second one there.
- **A page served by address, not a file page.** A file page may run any agterm command, which is too much power next to untrusted text.
- **One row for all windows.** `open` finds it in any window and brings that window forward. Pressing the shortcut on the row goes back to the session the user came from.
- **The input is focused whenever the page gets focus,** unless a draft is being written elsewhere on it.
- **The page asks for changes every 2 seconds,** so later writes from agents show up. Redrawing must never touch a field the user is typing in.

**Setup**

- **A new skill, `/agterm:tasks`, runs `tasks.py setup`.** It creates the folder, adds one `hooks.conf` line and one `keymap.conf` command named "Tasks", and opens the list. Without setup nothing runs.
- **The default shortcut is `cmd+shift+k`.** If it is taken, setup adds the command without a shortcut and says so. A shortcut the user changed later stays.
- **The code that edits `hooks.conf` and `keymap.conf` moves out of `limits-panel.py` into a shared module,** so both setups use it. The sidebar panel's behavior doesn't change.
- **`approve-overlay.sh` approves exactly `tasks.py setup` and `tasks.py open`,** with nothing after them.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- Python standard library only, on macOS system Python 3.9.
- Everything works in manual permission mode with an allowlist.
- Task text is shown with `textContent`, and only `https://` addresses become links.
- Outside agterm, `open` and `setup` say so and start nothing. This iteration adds no Claude Code hook, so it is silent in Codex and in `claude -p`.
- The repo is public: no personal paths, names or machine details, and only made-up tasks in tests and docs.
- Not included: starting agents, reports from agents, answering agents or prompts, a router, search, deleting a task, editing a saved title, project or note.
- If this grows too big, project groups and filters go first, never capture.

## Traps

Checked on agterm 0.50.0 with a throwaway page, unless a source is named.

- agterm writes a page row's full address, the part after `#` included, to `recent-closed.json` and shows it in `tree`. Its state files are mode 0644.
- A page row comes back after a relaunch with its old address (`agterm` reference, `--page`). By then the port and the code are dead, and another program may own the port. That is why `launched` replaces the row.
- A page opened by address can't run agterm commands or start a program. It can set its title, and `tree` shows it. Use that to mark unsaved text: `open` must leave such a row open next to the new one.
- `sessionStorage` survives a reload of the row, so the page keeps its secret there. The one-time code is used up by then.
- WebKit sends `Origin` on writes from the page itself, but not on reads. Requiring it on reads breaks the page.
- A strict content policy silently blocks agterm's theme: the `--agterm-*` variables come back empty. `style-src 'unsafe-inline'` fixes it. Scripts can stay strict.
- The page still reports itself as visible when another session is selected. Only `focus` and `blur` fire, so don't use visibility to pause work.
- `tree` without `--window` covers only the frontmost window (`agterm` skill). Finding the row means asking each open window.
- The docs don't say that `session select` raises a window; `window select` does.
- A server started from a session's shell inherits its `AGTERM_*` variables and would act as that session later. Remove them. A command run by agterm gets `AGT_SOCKET` instead, and `agtermctl` reads neither by itself.
- agterm runs one process per `hooks.conf` line at a time and shows a banner when it fails. The server must be fully detached from `launched`, which exits 0.
- The shortcut runs the marketplace copy of the script, the skill the versioned one (`limits-panel.py`, `hook_script`). If each started its own file, the two would keep replacing each other's server. Always start the marketplace copy when there is one.
- `limits-panel.py` has a dash in its name, so other scripts can't import it. `inbox.py` is the one it imports.
- `write_atomic` in `inbox.py` creates 0600 files. SQLite uses the process umask, and it also creates side files next to the store.
- `git-info.sh`, `approve-overlay.sh` and the panel setup are pinned by tests in `tests/run.sh` and `tests/test_limits_panel.py`. CI runs them on Linux with no agterm.

## Definition of Done

- [x] A task can be added, noted, moved through all four states, finished and reopened, and its number is never reused — proof: tests against a real server on a temporary store
- [x] Tasks, notes and drafts survive a killed server — proof: a test that kills it with SIGKILL and starts another
- [x] Two writers at once lose nothing, and a repeated save makes one task — proof: tests with parallel writers and a repeated id
- [x] An older store moves up to the current schema, and a newer one is refused without being changed — proof: tests
- [x] Requests with a wrong `Host`, a missing or foreign `Origin` on a write, no secret, an old secret, or a used or expired code get no data and change nothing — proof: one test per case
- [x] The secret never appears in the row's address, a command line or a log, and the store is readable by the user only — proof: tests on file modes and on the calls to a fake `agtermctl`
- [x] `open` starts a missing server, replaces an outdated one, reuses a good one, and two calls at once leave one server — proof: tests
- [x] `open` selects the existing row, replaces a stale one, and keeps a stale one with unsaved text — proof: tests with a fake `agtermctl`
- [x] Task text with HTML or a `javascript:` link shows as plain text — proof: the user-visible page checked live with such a task
- [x] Setup adds its lines once, keeps the user's lines and a changed shortcut, handles a taken shortcut, and passes `agtermctl keymap check` — proof: tests, and a second run that changes nothing
- [x] The sidebar panel's setup works as before — proof: its existing tests pass with unchanged expectations
- [x] In manual mode, the skill causes no permission prompt; anything added to its commands does — proof: tests of the approve hook, and one live run
- [x] The list survives a restart of agterm: one row, connected, with all tasks — proof: a real restart, done with the user
- [x] The shortcut opens the list from a session, from the list itself and from a second window, and the input has focus — proof: press it in each place
- [x] After a killed server, the page says it isn't connected, keeps the typed text, and one press brings the list back — proof: try it live
- [x] The page matches the mock, in a light and a dark theme — proof: the user looks at it. Checked in the dark theme only; the user skipped the light one for now

## Work order

1. Test the unknown first: does an `app.launched` hook see the restored row in `tree`, and can it replace the row without a flash or a lost place in the sidebar? If not, stop and tell the user.
2. Store, with tests.
3. Server and its request checks, with tests.
4. Page.
5. `open`, `launched`, setup, the approve hook and the skill.
6. Live checks.

## Found while building

- [x] A relaunch shows "Could not connect" for about 0.6 seconds plus the server's start, but only if the list was the selected row and its server died too, as after a reboot. Tested on a separate agterm copy with its own `AGTERM_STATE_DIR`. The user accepted this. When only agterm restarts, the server lives on and the restored page stays blank until its row is replaced.
- [x] Closing a row also closes its companions, so `open` and `launched` leave a stale row with companions open next to the new one.
- [x] The lock files that setup created were readable by others. They are 0600 now, with a test.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] linter passes: the repo has none; CI runs the same script
- [x] new Python files run under `/usr/bin/python3` (3.9)
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: the skill, the shortcut, where tasks are stored, the server and the approve hook
- [x] agterm version is a minor bump, with a `CHANGELOG.md` entry
- [x] iteration 1 is marked done in `docs/plans/wbs-task-hub.md`
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the push, update the plugin and run `/agterm:tasks` once on each machine.
- Use the list for a full day of interruptions. That day is the real test, and it decides what to tune.
