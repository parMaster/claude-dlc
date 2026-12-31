# WBS: TaskHub for agterm

- **Scope source:** ad hoc, no ticket system. The idea comes from Umputun's description of his own agterm-hub, whose code is not published.
- **Definition of Done (epic-level):** With auto mode unavailable, I can run a full day from TaskHub: every task shows whether it's left, done or needs me, and I open a session only when I want to.

---

## Why

Work arrives from many sides at once: two planned queues, bug reports, customer questions, "quick" requests, and security alerts that touch a dozen repos. After a few interruptions it's hard to say what's left, what's done and what needs attention.

A terminal shows sessions. TaskHub shows **tasks**. A task has a number, a title, a project, a state, steps, a conversation and a result. Which session does the work is a detail, and some tasks have no session at all.

## The full picture

```
you ──▶ TaskHub page (agterm overlay)
          │  HTTP on 127.0.0.1
          ▼
    TaskHub server ◀──▶ task store (SQLite) ◀── report commands ── agent sessions
          │                                                            ▲
          ├── opens and closes sessions ───────────────────────────────┤
          └── ring, no text ───▶ pane mailbox ──▶ hook wakes the agent ┘

later: router (a small Claude session) decides where your text goes
```

- **The server does the mechanical work:** it stores, delivers, opens, closes, and notices silence. It uses no model.
- **Agents report on themselves** with short commands that write to the store.
- **A model is used only for judgment:** where a text belongs, and what an agent meant when it stopped without a report.

## Scope

| Ticket | Title |
|--------|-------|
| T1 | Task store and local server |
| T2 | TaskHub page in an agterm overlay |
| T3 | Quick capture, with or without an agent; notes, done, reopen |
| T4 | Start an agent session from a task |
| T5 | Report commands: `stage`, `need`, `finish` |
| T6 | Notice an agent that stopped, or whose session closed, without a report |
| T7 | Deliver a reply from TaskHub to the right agent |
| T8 | Refuse a stale answer; never lose the user's text |
| T9 | Show and answer Claude Code permission prompts in TaskHub |
| T10 | Show waiting `webrev` reviews in TaskHub |
| T11 | One request across many repos, as a parent with one task per repo |
| T12 | Show the CI state from the sidebar inbox on the task |
| T13 | Close the session of a finished task |
| T14 | Continue a finished task in a new session that reads its history |
| T15 | Router: new task, message to an existing task, or a plain answer |
| T16 | Router: explain a stop without a report |
| T17 | Autopilot: take the recommended answer after a countdown |
| T18 | GitHub list: PRs and issues that wait for the user |
| T19 | Day summary and a progress bar based on minutes left |
| T20 | Tell parallel tasks about each other |
| T21 | Codex as a task's agent: start, report, notice a stop |
| T22 | Deliver a reply to Codex, with the stale check |
| T23 | Move TaskHub from Python to one Go binary |
| T24 | Report command `plan`: the steps of a task, and which one it is at |
| T25 | Take the project from the folder |
| T26 | Command `add`: a Claude session adds a task to TaskHub |
| T27 | Open TaskHub on a tablet over the user's VPN |

## Chunking Decision

Tickets share an iteration when building one alone would mean a stub that the next one throws away:

- **T1–T3:** a store without a page shows nothing. A static page can't save a new task, so it would be replaced as soon as capture arrives.
- **T23:** stands alone, and comes before T4. Every later iteration adds to the server and the store, so each one built in Python first would be written twice.
- **T4–T5:** report commands have no caller until a session is started with instructions to use them.
- **T6 and T24:** split off so that real work can run through TaskHub as early as possible. Until T6, the age of the last report is the only hint that an agent went silent.
- **T26:** stands alone, and comes after T25, because the folder is how a session names the project.
- **T7–T8:** delivery without the stale check would need its message format changed right after.
- **T21–T22:** a Codex task that can ask but can't hear the answer still sends the user to its session.
- **T9–T10:** both take a question that the agent asked elsewhere and show it as the same "needs you" card.
- **T11–T12:** work across many repos ends in many CI runs, so the parent needs their states to say "done".
- **T13–T14:** closing sessions is only safe once a closed task can continue.
- **T15–T16:** the same session with the same rules file.
- **T17–T20:** grouped only because they come last. They are independent; split them when they come up.

Order: the earlier an iteration, the more it helps with losing track. Prompts and reviews (iteration 5) come before the router, because without auto mode the prompts are the most common interruption.

```
1 page ──▶ 1b Go port ──▶ 2a agents report ──▶ 2b steps and silence ──▶ 2c project from folder ──▶ 2d add ──▶ 3 answer ──▶ 5 prompts and reviews
                                                       │                                                         ├──▶ 4 Codex
                                                       │                                                         ├──▶ 7 tasks outlive sessions
                                                       │                                                         ├──▶ 8 router
                                                       └──▶ 6 many repos                                         └──▶ 9 autopilot and extras
```

**Real use starts after 2a.** From then on, the rest of this epic is built through TaskHub itself. If every session still gets opened anyway, find out why before starting 3. The epic's Definition of Done needs 1, 1b, 2a, 2b, 3 and 5, and also 4 if Codex runs tasks of its own. 6–9 are worth building only if daily use asks for them.

## Rules for every iteration

**Permissions**

- **Everything works with auto mode unavailable.** Test in manual mode with an allowlist. Auto mode may save prompts, but nothing may depend on it.
- **TaskHub's own commands never prompt.** The plugin's PreToolUse hook approves them, as it does for `webrev.py` and `mailbox-chat.py`. The binary's path doesn't change with the plugin version, so a saved allow rule works too.
- **TaskHub never answers a permission prompt by itself.** Only the user's click does. This also holds for autopilot.

**Safety**

- The server can start agents and answer prompts, so listening on 127.0.0.1 is not enough. It also needs a secret per start and a check of the `Origin` and `Host` headers, because any web page can send requests to a local port.
- Task text can hold customer details. The store stays outside every repo, readable by the user only.
- Text from PRs, issues and agents is untrusted. The page shows it with `textContent` or a sanitizer, and links only to `https://`.

**Behavior**

- The user's text is never lost, and silence never counts as success.
- The store is the only shared state, so any part can restart in the middle of work.
- TaskHub stays silent outside agterm, in a Codex session that it didn't start, and in a headless `claude -p` or `codex exec`, unless an iteration says otherwise.

**Code**

- **TaskHub is one Go binary.** It holds the server, the store, the embedded page and the report commands. No new TaskHub code in Python.
- **It lives in this repo for now,** in a folder of its own with its own `go.mod`. It moves to its own repo once TaskHub has proved itself, so nothing outside that folder may import from it, and it reads no plugin files at run time.
- **The plugin stays thin:** skills, and the hooks that approve commands and wake agents.
- **The other Python scripts stay as they are.** `webrev.py`, `inbox.py` and `mailbox-chat.py` work, so there is no rewrite for its own sake.
- **SQLite through a pure Go driver,** so the build needs no cgo.
- **The user decides on languages, new dependencies and where code lives.** A plan asks about them and never assumes.
- Each iteration ships with tests, a version bump, a changelog entry and a README update. Go code passes `go test ./...` and `golangci-lint run ./...`, and CI runs its tests.

## What exists already

| Need | Existing part in `plugins/agterm` |
|------|-----------------------------------|
| Start a session with a task | `agterm-spawn.sh`, `agterm-session-new.sh`, the `spawn-session` skill |
| Wake an idle agent with a message | `Waiter` in `mailbox-chat.py` |
| Start Codex on a task, and deliver messages to it | `codex-spawn.sh`, `Courier` in `mailbox-chat.py` |
| Approve own commands in manual mode | `approve-overlay.sh` |
| Questions pinned to a document | `webrev.py` |
| Follow CI and wake the session on red | `inbox.py` |
| Page style and markdown rendering | `assets/shared.css`, `assets/shared.js` |
| Task store, server, page and the setup of agterm's lines | the Go program in `taskhub/` |

## Iterations

### Iteration 1: TaskHub page
- **Tickets:** T1, T2, T3
- **Status:** done
- **Grouping rationale:** A store without a page shows nothing, and a static page can't save a new task, so the server, the store and the page come together.
- **What you get:** One shortcut opens TaskHub. A new task takes one line of text and a few seconds. Tasks are grouped by project and show left, needs me, waiting for someone, or done. A task without an agent, such as "answer the customer about the export", is a normal task.
- **Done when:** a day's interruptions can be captured and closed from the page alone, and they survive a restart of the server and of agterm.
- **Watch for:**
  - "Inbox" already names the list of pushed branches in the sidebar panel, so this product needs another name.
  - agterm refuses a second overlay on the same session, so TaskHub needs a session of its own.
  - Decide who starts the server and restarts it after a crash or a plugin update.
- **INVEST notes:** the largest of the early iterations. If the plan grows too big, move grouping and filters out, not capture.

### Iteration 1b: Go port
- **Tickets:** T23
- **Status:** done
- **Grouping rationale:** Ungrouped, stands alone. It comes before agents report, because every later iteration adds to the server and the store.
- **What you get:** The same TaskHub, with the same shortcut and the same tasks, from one Go binary.
- **Done when:** the binary has replaced `tasks.py`, tasks saved by the prototype are still there, and `tasks.py` with its tests is deleted.
- **Carry over:** the page, the HTTP routes, the schema and its version, the one-time code and secret, the checks of `Host` and `Origin`, and every case in `tests/test_tasks.py`. The traps in `docs/plans/completed/2026-12-30-agterm-tasks.md` still apply.
- **Watch for:**
  - The store stays at the same path. Test the first start on a store that the prototype wrote.
  - A running Python server holds `server.lock`. The binary has to stop it the way `ensure_server` does, or the two block each other.
  - Setup must replace the Python lines in `hooks.conf` and `keymap.conf`, and keep a shortcut the user changed.
  - agterm starts commands with its own `PATH`, so those lines need the binary's full path.
  - The plugin install only copies files. Decide how the binary gets onto a machine, and what the skill says when it is missing. `go install` works for a module in a subfolder, but its release tags need the folder's name in front.
  - The plugin and the binary now update separately. Decide what happens when their versions don't match.
- **INVEST notes:** no new feature for the user, so "Valuable" rests on the iterations after it. Keep it a port: new features belong to later iterations. Real use starts after iteration 2a, because until then this is a manual to-do list.

### Iteration 2a: Agents report
- **Tickets:** T4, T5
- **Status:** done
- **Grouping rationale:** Report commands have no caller until a session starts with instructions to use them. Kept as small as possible, because the rest of the epic is built through TaskHub once this works.
- **What you get:** A button starts Claude on a task, in the task's project. Its row shows what the agent last said it is doing, and how long ago. The row turns orange when the agent asks something. One click opens the session, and the answer is given there.
- **Commands,** each with its text in a quoted heredoc:
  - `stage <name>` with a sentence: analyzing, planning, implementing, reviewing, finalizing, or waiting for something outside
  - `need` with a question, then an answer per line: `- ` for each, and `* ` for the recommended one
  - `finish` with the result: the task is done, and the result stays on it
- **Done when:** in manual mode, a real task from this epic goes from start to finish with no prompt caused by TaskHub.
- **Watch for:**
  - A project is only a name today. Starting an agent needs its folder, so decide where that comes from.
  - TaskHub will be changed while it runs real work. A test build needs its own store and server, or it could upgrade the real store and lock out the installed version.
  - The agent never passes a task number. The command finds the task from `AGTERM_SESSION_ID`, `AGTERM_PANE_ID` and the conversation, so a copied placeholder can't hit the wrong task.
  - `approve-overlay.sh` approves exact shapes only. Report text contains quotes and punctuation, so decide on the input form first; `mailbox-chat.py say` uses a quoted heredoc.
  - Closing a row in agterm also closes its companions. Agent sessions must not sit under TaskHub's own row, because `open` replaces that row.
  - `agterm-session-new.sh` pins the new session under the caller's session. The server has no session, so it must name the project's session or open one.
  - Nothing in the store or the commands may assume Claude. Each task records which agent runs it. Only Claude is supported in this iteration.
  - `need` approves nothing. A push, a merge or a public comment still goes through the normal permission flow.
- **INVEST notes:** needs iteration 1b.

### Iteration 2b: Steps and silence
- **Tickets:** T6, T24
- **Status:** done
- **Grouping rationale:** Both make the row tell the truth about work in progress: how far it is, and whether it still runs.
- **What you get:** The row shows "step 3 of 5". It turns orange when an agent stops, or its session closes, without saying that it finished or needs something.
- **Command:** `plan <current>`, with one step per line in a quoted heredoc: steps the user can see done, not the agent's own checklist. From now on, `finish` refuses while steps are open.
- **Done when:** killing the session of a running task turns its row into "needs me", and so does an agent that ends its turn without a report.
- **Watch for:** a turn can end while something still runs in the background, such as tests. That is not silence yet.
- **INVEST notes:** needs iteration 2a. The first one to be built through TaskHub.

### Iteration 2c: Project from the folder
- **Tickets:** T25
- **Status:** done
- **Grouping rationale:** Ungrouped, stands alone. It comes right after 2b, because the first real task already landed in the wrong project.
- **What you get:** Give a task a folder, and TaskHub finds the project from it. The task's group in TaskHub and its agterm workspace then match the folder.
- **Done when:** a new task that gets only the folder of a repo shows up under that repo's project, and its session opens in that project's workspace.
- **Watch for:**
  - Today the link goes one way, from a project's name to its folder. A task added without a project falls into "general", and the folder typed on it becomes the folder of "general".
  - The user's store already has "general" pointing at a repo's folder. Decide how that gets corrected.
  - A folder may already belong to a project with another name, and two repos can have the same folder name.
- **INVEST notes:** clean. Needs iteration 2a only.

### Iteration 2d: Add a task from a session
- **Tickets:** T26
- **Status:** done
- **Grouping rationale:** Ungrouped, stands alone. It needs the project from the folder (2c), and nothing in iteration 3.
- **What you get:** A Claude session can add a task to TaskHub with `taskhub add`: a folder, and a heredoc with the title on the first line and notes below it. The skill `add-task` teaches it, so "put this on my list" is enough. The task is only added, never started.
- **Done when:** a session that TaskHub didn't start adds a task in manual mode without a prompt, and the task shows up under the project of its folder.
- **Watch for:**
  - Saving a new task on the page clears the half-written one, and the next one goes to the same project. A task from a session must do neither.
  - The text comes from an agent, so the prompt of a started task must not call its note the user's own.
  - The command works in any session, also outside agterm and in a headless run, because it only writes to the store and only when it is called.
- **INVEST notes:** clean. Needs iteration 2c only.

### Iteration 3: Answer from TaskHub
- **Tickets:** T7, T8
- **Status:** done
- **Grouping rationale:** The stale check decides what a message carries, so delivery without it would be rebuilt at once.
- **What you get:** Pick an offered answer or write your own on the task, and the agent continues. A text that could not be delivered stays visible with the reason.
- **Design:** the mailbox carries only a ring without a number, and the text stays in the store. Before showing it, the hook's call of `taskhub deliver` checks the pane, the conversation and the number of the latest question. A "yes" to an old question goes back to TaskHub and never answers a new one.
- **Done when:** replies reach an idle agent and a working one, and tests cover `/clear`, a newer question, a lost message and a closed session.
- **Watch for:**
  - `Waiter` takes every message of its pane. A second waiter would compete for the same mail, so extend this one.
  - `Waiter` is Python and the store belongs to the binary. Let the hook call the binary for the check and the text, and never open the store itself.
  - `Waiter` holds mail until the turn ends. Reaching a working agent needs a PostToolUse hook as well.
  - Esc fires no Stop event, so after an interrupted turn mail waits until the next turn ends.
  - Take a message and mark it delivered under one write lock, or a retry can deliver it twice.
- **INVEST notes:** needs iteration 2b. The hardest one to get right.

### Iteration 4: Codex as a task's agent
- **Tickets:** T21, T22
- **Status:** done
- **Grouping rationale:** A Codex task that can ask but can't hear the answer still sends the user to its session, so reporting and delivery come together.
- **What you get:** Pick Claude or Codex when starting a task, and for Codex also the model and the thinking level. A Codex task reports with the same commands, takes answers from TaskHub, and turns orange when it needs you.
- **Permission prompts:** you allow or refuse them in TaskHub. Meanwhile the Codex session shows no dialog, until you open it from the task.
- **Done when:** a Codex task goes from start to finish with one question answered from TaskHub, and a stale answer is refused.
- **Watch for:**
  - Test first: which hook events does Codex fire at the end of a turn and at a permission prompt? Noticing a silent stop depends on it.
  - Codex runs commands in a sandbox, which may block writing to the store. The report commands may need an allow rule in Codex.
  - Codex may strip the `AGTERM_*` variables from its tool commands, and the report commands find their task through them.
  - `Courier` hands over the whole message with `codex queue`, which can wait there through a long turn. So TaskHub queues only a ring, and a hook takes the text from the store and makes the stale check on arrival.
  - A nested `codex exec` fires the same hooks and must not report for the task.
- **INVEST notes:** needs iteration 3. Can move after iteration 5 if Codex only reviews in the second pane for now.

### Iteration 5: Prompts and reviews in TaskHub
- **Tickets:** T9, T10
- **Status:** done
- **Grouping rationale:** Both show a question the agent asked elsewhere as the same "needs you" card, and both send the answer back to where it was asked.
- **What you get:** "Allow this command?" appears on the task with the full command, and a `PermissionRequest` hook hands the click to Claude. A waiting `webrev` review appears too and opens beside TaskHub.
- **Done when:** a task that hits several permission prompts and one review is finished without opening its session.
- **Watch for:**
  - Test first: can a prompt be read reliably from the transcript and the screen, and answered with `agtermctl session type`? If not, show the prompt and link to the session.
  - Read the prompt again right before sending a key. If it changed, send nothing, or the key could approve a different command.
  - Show the whole command. A shortened one hides what is being approved.
  - This covers Claude Code prompts only. Codex has its own dialogs and log format.
- **INVEST notes:** needs iteration 3. T9 rests on an untested technique, so its size is uncertain until that test is done.

### Iteration 5b: TaskHub on a tablet
- **Tickets:** T27
- **Status:** done
- **Grouping rationale:** Ungrouped, stands alone.
- **What you get:** TaskHub opens in a tablet's browser over the VPN that both devices are already in. Adding and starting tasks, answers, permission prompts and `webrev` reviews all work there, without touching agterm. agterm still runs on the computer, because the sessions live in it.
- **Done when:** on the tablet, a task goes from capture through a question, a permission prompt and a review to done, and a device that was not paired gets nothing.
- **Watch for:**
  - Whoever opens the page can start agents and approve commands. Being in the VPN is not enough: pair each device once, for example with a QR code, and let the user revoke it.
  - Off by default. When on, listen on 127.0.0.1 and the VPN's address only, never on all addresses. The VPN may be down when the server starts, and its address can change.
  - The secret changes with each start of the server, so pairing needs something that survives a restart. Store it like a password.
  - The checks of `Host` and `Origin` must accept the VPN's address, and nothing wider.
  - The VPN encrypts the traffic, but the browser still sees plain HTTP. Some browser features, such as the clipboard, may be missing there.
  - Reviews open in an agterm row today, from a file that needs agterm to submit and to close. "Open" on a session has nothing to show on a tablet.
  - The page was built for a mouse and a keyboard. Check touch, the on-screen keyboard and a page that wakes up after sleep.
- **INVEST notes:** needs iteration 5. If the plan grows too big, move reviews out, not pairing.

### Iteration 6: Many repos at once
- **Tickets:** T11, T12
- **Status:** not started
- **Grouping rationale:** A parent across many repos can only say "done" when it knows each repo's CI state.
- **What you get:** "Update this dependency in these twelve repos" becomes one parent with twelve tasks. The parent shows how many are done, running and stuck.
- **Done when:** a real dependency update across at least three repos runs under one parent, and one failed CI makes only that task need attention.
- **Watch for:**
  - Limit how many agents run at once. Each one costs usage, and in manual mode each one can ask for permission.
  - `inbox.py` already follows CI and wakes the session on red. Read its state; don't add another watcher.
- **INVEST notes:** needs iteration 2b only, so it can move ahead of 3 when an alert makes it urgent. It is much more comfortable after 5.

### Iteration 7: Tasks outlive sessions
- **Tickets:** T13, T14
- **Status:** not started
- **Grouping rationale:** Closing a session is only safe when the task can continue without it.
- **What you get:** A finished task closes its session and moves to Done. Writing to it a day later opens a new session that first reads the task's history.
- **Done when:** a task finished yesterday takes a follow-up and continues with the right context under the same number.
- **Watch for:** close only sessions TaskHub opened, and only with the undoable close. First check that the session is not on screen, not busy, and has no typed text.
- **INVEST notes:** needs iterations 2 and 3.

### Iteration 8: Router
- **Tickets:** T15, T16
- **Status:** not started
- **Grouping rationale:** Both are judgment calls made by the same small session with the same rules file.
- **What you get:** One text field for everything. The router starts a task in the right project, passes a remark to the right task, splits a text with several requests, or answers a question. It also reads the last words of an agent that stopped and says whether that was a question or a result.
- **Done when:** on a saved set of real texts, it routes well enough that correcting it is rare. Set the number in the plan.
- **Watch for:**
  - It is not an orchestrator. It doesn't plan tasks, split them for agents or check results.
  - It never passes on an approval. "Yes, push it" is placed on the matching task, and the user sends it.
  - Text written on an open task goes straight to its agent and skips the router.
  - Choose the model by measuring on the saved set, for speed as well as correctness.
- **INVEST notes:** needs iteration 3. Until then the user picks the project by hand, which may turn out to be enough.

### Iteration 9: Autopilot and extras
- **Tickets:** T17, T18, T19, T20
- **Status:** not started
- **Grouping rationale:** Grouped only because they come last. They are independent of each other.
- **What you get:** A countdown that takes the recommended answer, a list of PRs and issues to start tasks from, a summary of the day, a progress bar, and notes between parallel tasks on one machine.
- **Done when:** decided for each ticket after the split.
- **Watch for:**
  - Autopilot answers only `need` questions and reviews. It is a TaskHub feature and works without auto mode.
  - A recommended answer can be "merge it". Autopilot is off by default, is switched on per task, and marks each answer it gave.
  - The author's first progress bar counted finished steps and stood still most of the time. Minutes left, reported by the agent, worked better.
- **INVEST notes:** fails "Small" as one iteration. Split it into single tickets before planning.

## Out of scope

- A phone version. A tablet is covered by iteration 5b.
- Jira integration. It is postponed until after this epic.
- GitLab and chat tools as sources of tasks.
- Sharing TaskHub between people or machines.

## Progress Log
- 2026-12-30: WBS created. 8 iterations defined.
- 2026-12-30: Codex added as a task's agent (T21, T22) in a new iteration 4; later iterations moved down by one. Jira postponed until after this epic. 9 iterations defined.
- 2026-12-30: Iteration 1 (Task list) kicked off for planning.
- 2026-12-30: Iteration 1 done, shipped as `/agterm:tasks` in agterm 4.2.0.
- 2026-12-30: Ground rules changed: the hub is a Go binary in its own folder of this repo, not Python. Iteration 1b (Go port, T23) added before iteration 2. The Python version of iteration 1 is a prototype.
- 2026-12-30: Iteration 1b (Go port) kicked off for planning.
- 2026-12-30: Iteration 1b done: the task list is the Go program `taskhub` 0.1.0, and the Python version is deleted.
- 2026-12-30: Iteration 2 split into 2a (agents report) and 2b (steps and silence), so real work can run through the hub sooner. Iteration 2a kicked off for planning.
- 2026-12-30: Iteration 2a done: `taskhub` 0.2.0 starts Claude on a task and shows its reports. It needs agterm plugin 4.4.0.
- 2026-12-30: Iteration 2b (Steps and silence) kicked off for planning.
- 2026-12-30: Iteration 2b done: `taskhub` 0.3.0 shows a task's steps and notices an agent that went silent. It needs agterm plugin 4.5.0.
- 2026-12-30: Iteration 2c (project from the folder, T25) added, to be done right after 2b.
- 2026-12-30: Iteration 2c done: in `taskhub` 0.4.0 a folder leads to its project, and "general" has no folder any more.
- 2026-12-30: Iteration 2d (add a task from a session, T26) added and done without a plan: `taskhub` 0.5.0 has the command `add`. It needs agterm plugin 4.6.0.
- 2026-12-30: Iteration 3 (Answer from the hub) kicked off for planning.
- 2026-12-30: Iteration 3 done: `taskhub` 0.6.0 delivers answers and other texts from the page to the agent. It needs agterm plugin 4.7.0.
- 2026-12-30: Iteration 5 (Prompts and reviews in the hub) kicked off for planning. The test it asked for succeeded: a `PermissionRequest` hook reads and answers prompts, so no keys are typed into a session.
- 2026-12-30: Iteration 5 done: `taskhub` 0.7.0 takes answers to permission prompts and opens reviews from the list. It needs agterm plugin 4.8.0. Prompts and a review were tried live in two separate tasks.
- 2026-12-31: Iteration 5b (the list on a tablet, T27) added as the next one, and kicked off for planning.
- 2026-12-31: Iteration 5b done: `taskhub` 0.8.0 opens the list for paired devices over a VPN. It needs agterm plugin 4.9.0. A question and a review were answered live on an iPad; a permission prompt was not tried there yet.
- 2026-12-31: Iteration 4 (Codex as a task's agent) kicked off for planning. The three tests it asked for are done, and the plan holds the results. Answering Codex's permission prompts in TaskHub is now part of it, because the tests showed that a hook can do it.
- 2026-12-31: Iteration 4 done: `taskhub` 0.10.0 starts Codex on a task, with a model and a thinking level of the user's choice. It needs agterm plugin 4.10.0, in Codex too. It was tried live with a test build; the page on a tablet was not tried yet.
