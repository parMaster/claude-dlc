# taskhub: a task starts Claude, and Claude reports back

**Goal:** a button on a task starts Claude in the task's project, and the task's row shows what Claude last reported.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and the user has settled all open questions. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

The task list is a manual to-do list so far. The user wants to build the rest of `docs/plans/wbs-task-hub.md` through it. This is the smallest version that carries real work: start an agent, see what it does, see when it asks, and keep its result.

```
page ── Start ──▶ server ──▶ agtermctl session new ──▶ taskhub agent <start number>
  ▲                 │        (background session)        │ saves its session and pane
  │ every 2 s       ▼                                    ▼ becomes claude "<task + notes + how to report>"
  └────────────── tasks.db ◀── taskhub stage | need | finish ── Claude
```

## What the user sees

The approved look is the clickable mock at `tmp/hub-mock/agents.html`.

```
○ #46  Security alert: bump the yaml parser                          [Open]   6m
       implementing  Changing the three callers of the old parser
○ #44  Rate limit returns 500 instead of 429            needs me     [Open]  12m
       The fix changes the error body too. Should old clients keep …
○ #45  Button overlaps the footer on small screens                   [Start] 50m
```

- **Start** shows on hover and on an opened task. **Open** always shows once a task has a session.
- On `need`, the row is orange. The opened task shows the question, its answers, the recommended one, and "Answer in the session".
- After `finish`, the task is in "done", and opening it shows the result.
- A task without an agent looks as it does today.

## Decisions

**Chosen by the user**

- **The hub asks for a project's folder once.** The first start in a project shows a folder field, with the folders of open sessions as suggestions. The store remembers the folder, and the opened task lets the user change it. One root folder for all repos was dropped, because project names would have to match repo names.
- **A new session goes into the agterm workspace named after its project,** as a top-level session. The hub creates a missing workspace. The session opens in the background, so the user stays on the list.

**Starting**

- **The session runs `taskhub agent <start number>` as its own command.** Nothing is typed into a shell, and the command line holds only a path and a number. `agent` reads the task from the store and replaces itself with Claude. A typed launch line, as in `agterm-spawn.sh`, was dropped: it needs a prompt file, and typing can mix with the user's keys.
- **A start number works once.** agterm can run a session's command again after a relaunch, and that must not begin the task a second time. A used number prints one line that says to press Start again.
- **`agent` saves the session and the pane,** because `session new` returns only the session.
- **The session stays open when its command ends** (`--wait`), so a missing `claude` or another failed start can be read there.
- **One task has at most one live session.** A second Start, from a double click or a retry, starts nothing new. If the session is gone, the page offers Start again.
- **Claude starts with the user's own permission mode.** The hub passes no permission flag.
- **The prompt text lives in the binary, not in a plugin skill.** The commands and their description then always match, and another agent can use the same text later.
- **The prompt tells the agent** to do the task, to report each new stage, to use `need` before it ends a turn with a question, and to use `finish` when everything asked for is done. It also says that `need` approves nothing.

**Reporting**

- **Text goes in through one quoted heredoc,** the shape that `mailbox-chat.py say` already uses. Quoted arguments were dropped, because an apostrophe breaks them.

```
taskhub stage implementing <<'REPORT'      taskhub need <<'REPORT'
Changing the three callers                 Should old clients keep the old body?
REPORT                                     * Keep it and add the new field
                                           - Switch everyone to the new body
                                           REPORT
```

- **In `need`, the lines at the end that start with `- ` or `* ` are the answers,** and `*` marks the recommended one. At most one is recommended. A question without answers is fine. `finish` takes its text the same way as `stage`.
- **The commands write to the store directly,** so a report also arrives while the server is down.
- **A report sets the state:**

| Report | State of the task |
|---|---|
| `stage`: analyzing, planning, implementing, reviewing, finalizing | left |
| `stage waiting` | waiting |
| `need` | needs me |
| `finish` | done |

- **A report on a done task counts too,** so a follow-up in the same session reopens it. The user can still set every state by hand.
- **A wrong report fails with one line that shows the right form.** That covers an unknown stage, an empty text and a session without a task.
- **The store keeps every report, and each start with its agent's name.** The page shows only the last report, an open question and the result. The agent's name is `claude` for now.

**Permissions**

- **`approve-overlay.sh` approves exactly the three report commands in the heredoc shape above.** It accepts any lowercase word as the stage, and taskhub checks the name. `agent` is never approved, because an agent has no reason to call it.

**Test build**

- **`TASKHUB_DATA` names another store folder, and `make try` runs a test build with it.** A test build gets its own store, server and row. Its sessions carry the variable and find the test build first on the `PATH`, so their reports land in the test store. `setup` refuses to run with the variable set, because it would point the user's shortcut at the test build.
- **`make try` also puts a small `claude` wrapper beside the test build,** which adds `--plugin-dir` for this checkout's agterm plugin. The installed plugin comes from GitHub, so it doesn't approve the new commands before a push. The wrapper keeps this out of the product code.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency. All hub code is Go in `taskhub/`, and it reads no plugin files at run time.
- Not included: a list of steps, noticing a silent agent, answering from the page, permission prompts on the page, Codex, closing sessions, a router.
- The old command names keep working. The first migration doesn't change.
- Everything works in manual permission mode.
- The repo is public: no personal paths, names or machine details, and only made-up tasks in tests.
- Edit docs with plain edits, not scripts. Keep commits local; don't push.

## Traps

**agterm** (the first point was tried on 0.50.0, the others come from its reference)

- `session new --no-select --command … --wait` runs at once in the background. Its process gets `AGTERM_SESSION_ID` and `AGTERM_PANE_ID`, and with `zsh -lc` it found `claude`. That was in Live sessions mode. In the other modes agterm starts commands with a bare `PATH`, so go through the user's login shell.
- In "Re-run commands" mode, a restored session runs its `--command` again. This is why a start number works once.
- agterm skips a captured command that holds a control character. A prompt of several lines is therefore not started again after a reboot. Keep it that way.
- The prompt is an argument of `claude`, so `ps` and `tree` show it, as for every spawned session today. Keep it out of `server.log` and out of error texts.
- `session select` doesn't raise the window. `show` in `agterm.go` does both.
- Closing a row closes its companions, and `open` replaces the list's row. Never pass `--parent`.

**Server**

- `serverEnv` drops every variable that starts with `AGTERM`. That includes `AGTERM_SOCKET`, which the server now needs to reach the right agterm, and `AGTERMCTL`, which the tests use for the fake one. Keep these two only. `TestTheServerForgetsTheSessionThatStartedIt` pins today's rule.
- The page gives up on a call after 12 seconds, while one `agtermctl` call may take 15. A start can go on after the page reported a failure, so the check for a live session must be on the server.
- `rowPage` matches the list's page on any port. Without a page path of its own, a test build would take the real list's row for a stale one and close it.
- A newer report command moves the store up while the old server still runs. The old server then refuses every call until the shortcut is pressed. This is fine, but don't mistake it for a bug.

**Commands and page**

- `run` in `main.go` accepts exactly one argument. An unknown command must still exit 2 with the install line.
- A report command without a heredoc would wait for the terminal forever. Refuse a terminal as input.
- `block-inline-edit.sh` in the strict-bash plugin also reads heredoc text. A report that quotes `sed -i` or a line starting with `perl` is denied, not prompted. Tell the agent in the prompt to describe commands in words.
- `setState` leaves `changed` alone when the state stays the same. The row must show the age of the last report, so two `stage` reports in a row have to move it.
- `detail` in `tasks.html` reuses its node and finds its parts by position. A redraw every 2 seconds must not clear the folder field.
- `pagePolicy` allows the page's script by its hash. Inline event attributes don't run.
- Report text is untrusted. Show it with `textContent` or `linked`, never as HTML.

## Definition of Done

- [ ] In manual mode, a real task goes from Start to done with at least one `need`, and the hub causes no permission prompt. Proof: a live run with the user in the test build, on a task from the epic or the backlog
- [ ] A store from version 1 moves up and keeps its tasks, notes and drafts, and the first migration is unchanged. Proof: a test on the existing fixture
- [ ] Start opens a background session in the project's folder and workspace, and the prompt holds the title, all notes and the report commands. Proof: tests with the fake `agtermctl` and a fake `claude`
- [ ] Task text never appears in a call to `agtermctl`, also with quotes, `$(…)` and line breaks in it. Proof: a test on the recorded calls
- [ ] The first start in a project asks for its folder, a folder that doesn't exist is refused, and the next start doesn't ask. Proof: server tests, and the live run
- [ ] Two starts at once open one session, a used start number starts nothing, and a closed session can be started again. Proof: tests
- [ ] A failed start leaves the task startable, and the page says why. Proof: a test with a failing `agtermctl`
- [ ] Each report sets the state from the table, moves the age, and survives quotes, `$`, backticks and several lines. Proof: tests
- [ ] A report finds its task by session and pane only. The other pane of the same session, and a session without a task, get an error and change nothing. Proof: tests
- [ ] A report arrives while the server is down. Proof: a test
- [ ] The hook approves the three commands in the exact shape. It stays silent for an unquoted end marker, text after the marker, a second command, extra arguments, a pipe, and `taskhub agent`. Proof: cases in `tests/run.sh`
- [ ] Open shows the session and raises its window, and a closed session gives a clear message. Proof: tests with the fake `agtermctl`
- [ ] The server's environment holds the socket but no session or pane. Proof: a changed test
- [ ] A test build runs next to the real list: neither closes the other's row, a report from its session lands in the test store, and the real store keeps its version. Proof: a live run of `make try`, with the versions of both stores shown
- [ ] The page matches the mock, and a half-typed folder survives the redraw. Proof: the user looks at it live

## Work order

1. `TASKHUB_DATA` and `make try`, so that everything after it is tried away from the real store.
2. The migration and the three report commands.
3. `agent` and the start on the server.
4. The page.
5. The approve hook.
6. The live run of a real task in the test build.

## Wrap-up

- [ ] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`, which also runs the linter
- [ ] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [ ] README.md updated: starting an agent, the three commands, the project folder, the test build and the approve hook
- [ ] CLAUDE.md updated: use `make try` for changes to the hub
- [ ] `/agterm:tasks` still describes the list correctly
- [ ] taskhub 0.2.0 and a minor bump of the agterm plugin, each with a `CHANGELOG.md` entry that says both must be updated together
- [ ] iteration 2a is marked done in `docs/plans/wbs-task-hub.md`, and its command forms match the heredoc shape
- [ ] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [ ] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.2.0` with the user's approval.
- Back up the user's store, update the plugin, then run `make install` and press the shortcut. Until the plugin is updated, the report commands prompt.
- Start iteration 2b from the real list. It is the first task that runs through the installed hub.
