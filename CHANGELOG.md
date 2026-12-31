# Changelog

Personal Claude Code plugins. Version headings use values from `plugins/<name>/.claude-plugin/plugin.json`; they are not git tags.

Entries sorted newest first.

## taskhub 0.10.0 - 2026-12-31

Update the agterm plugin to 4.10.0 together with this, in Claude and in Codex. Without it, a Codex task shows no
reports, prompts or answers.

- "Start Codex" in an opened task runs Codex on it. It reports, asks, and takes your texts like Claude does. "Start" on
  the row stays Claude.
- Two pickers beside it choose the model and the thinking level for that one task. They begin at your Codex settings.
- Codex's permission prompts are answered in TaskHub with "Allow once" or "Refuse". "Open the session" gives the
  dialog back to the session.
- TaskHub starts Codex with `--dangerously-bypass-hook-trust`, so a plugin update doesn't stop a task with a question.
  Every enabled hook then runs there without a review. The README says what that means.
- A Codex that gives no sign for about 20 seconds after its start turns the row orange.
- A `claude` or `codex` that an agent runs by itself no longer changes the task, neither by its hooks nor by a report.

## agterm 4.10.0 - 2026-12-31

Update `taskhub` to 0.10.0 together with this, and update the plugin in Codex too.

- The hooks work in a Codex session that TaskHub started. They tell TaskHub when a turn begins and ends, hand over your
  texts, and pass on permission prompts. In any other Codex session they do nothing.
- The hook approves the exact report commands when Codex asks for permission. Before, Codex showed "Hook failed" for
  each of them.

## taskhub 0.9.0 - 2026-12-31

- "Close the session" in the details of a done task closes its agterm session, also from a tablet. The task and its
  result stay. Undo in agterm brings the session back for a moment.
- A session with companions has to be closed in agterm, because they would close with it.

## taskhub 0.8.2 - 2026-12-31

- A tablet shows TaskHub and reviews in the colors that agterm uses on the Mac, instead of black and white. TaskHub in
  agterm passes them on, and TaskHub on the tablet follows a change of the theme. An open review keeps its colors.
- Until the colors are known, the page is a neutral gray, light or dark as the device is set.
- The text of an open task is larger, on the Mac as well.
- Hints, ages and labels have more contrast, on the Mac as well.

## agterm 4.9.2 - 2026-12-31

- The `webrev` page falls back to a neutral gray, light or dark, in a browser that has no colors from agterm. In
  agterm it looks as before.

## taskhub 0.8.1 - 2026-12-31

- The product is called TaskHub everywhere: on the page, in its sidebar row, in messages and in the texts for agents.
  Texts that you send to an agent now begin with `[TaskHub]`. The `taskhub` commands keep their names.
- The command in agterm's keymap is called "TaskHub" instead of "Tasks". Run `/agterm:tasks` once to rename yours; its
  shortcut stays. Until then the old line keeps working.
- An open row gets the new name when TaskHub replaces it, which the first press of the shortcut after the update does.
  A row that holds unsaved text from before the update still stays open.

## agterm 4.9.1 - 2026-12-31

- The skills and the hook messages say TaskHub instead of "the task list". "Add this to TaskHub" now triggers
  `add-task` as well.

## taskhub 0.8.0 - 2026-12-31

Update the agterm plugin to 4.9.0 as well. Without it, reviews work on a tablet, but their buttons are small there.

- Open the list in a tablet's browser over a VPN. "Devices" at the top of the list switches this on. It is off by
  default, and the list then listens on an address of a connected VPN tunnel, besides 127.0.0.1.
- Each device is paired once with a code that works for 5 minutes. "Remove" shuts a device out at once.
- On the tablet you can add and start tasks, answer questions and permission prompts, and review documents. Sessions
  and question dialogs still open on the Mac only.
- A review opens in a sandboxed frame over the list. Its saved notes survive a reload, and become a note on the task
  if the review ends without them.
- Half-written text stays on the device where it was written.

## agterm 4.9.0 - 2026-12-31

- The `webrev` page fits a tablet's screen, with larger buttons and no key hints there. In agterm it looks as before.

## taskhub 0.7.0 - 2026-12-30

Update the agterm plugin to 4.8.0 together with this. Without it, prompts and reviews show in the session only. The
same goes for sessions that are open during the update.

- Answer permission prompts on the task: "Allow once", "Always allow" with the rule that Claude Code suggests, or
  "Refuse" with a reason. The card shows the whole input, and makes invisible characters visible.
- The dialog in the session still works, and the first answer counts. An answer goes to its own prompt only, and
  nothing but a click allows one.
- A waiting `webrev` review shows on its task and opens in a row beside the list.
- The row is orange while a prompt or a review waits, whatever the state of the task is.
- A prompt that only the session can answer shows as "asks something in its session".
- New commands `taskhub prompt` and `taskhub review`, for the plugin's hooks and its `webrev.py`.

## agterm 4.8.0 - 2026-12-30

Update `taskhub` to 0.7.0 together with this: `go install github.com/parMaster/claude-dlc/taskhub@latest`.

- In a session of the task list, a `PermissionRequest` hook shows the prompt on the task and hands your answer to
  Claude. New lines for `PostToolUse`, `PostToolUseFailure`, `SubagentStop` and `Notification` tell the list when a
  prompt is settled. In other sessions these lines do nothing.
- `webrev` shows its review on the task as well. Outside such a session it works as before.

## taskhub 0.6.0 - 2026-12-30

Update the agterm plugin to 4.7.0 together with this. Without it, you still answer in the session. The same goes for
sessions that are open during the update.

- Answer Claude on its task: click an offered answer, or write your own text. "Write to Claude" also works while
  Claude is busy and when it is finished.
- An answer to an old question never lands on a new one. It comes back with the reason, and you can send it again, keep
  it as a note, or drop it. The same happens after `/clear`, or when Claude is gone.
- `/clear` in a task's session turns the row orange, because Claude no longer knows the task.
- After Esc or an error, only a text that you write later wakes Claude.
- New command `taskhub deliver`, with which the plugin's hooks fetch your texts.

## agterm 4.7.0 - 2026-12-30

Update `taskhub` to 0.6.0 together with this: `go install github.com/parMaster/claude-dlc/taskhub@latest`.

- In a session of the task list, the mailbox receiver also delivers what you write on the task, and it keeps listening
  after Esc. Chat between panes works as before.
- New `PostToolBatch` hook line, which hands your text to a working Claude after its current tool calls.
- A message that wakes Claude now shows as "message received" instead of "chat received".

## taskhub 0.5.0 - 2026-12-30

Update the agterm plugin to 4.6.0 together with this. Without it, `taskhub add` asks for permission.

- New command `taskhub add <folder>`: any session can put a task on the list, with the title on the first line of a
  heredoc and notes below it. The task goes to the project of the folder. It is only added, never started.
- Such a task leaves your half-written line alone, and doesn't change the project that your next task goes to.
- The prompt of a started task no longer calls every note the user's own, because an agent may have written it.

## agterm 4.6.0 - 2026-12-30

Update `taskhub` to 0.5.0 together with this: `go install github.com/parMaster/claude-dlc/taskhub@latest`.

- New skill `add-task`: say "put this on my list", and Claude adds a task with `taskhub add`, without starting it.
- The approve hook also approves `taskhub add <folder>` with the task in one quoted heredoc.

## taskhub 0.4.0 - 2026-12-30

- A folder leads to its project. Give a task a folder, and it moves to the project of that repo; a missing project is
  created and named after the repo. The next session of the task opens in the workspace of that project.
- `@~/path` in the line of a new task does the same.
- "change" on a task moves only that task. Before, it changed the folder of the whole project.
- "general" holds the tasks without a project and no longer has a folder. If yours has one, the first start of the
  server moves the tasks that had a session to the project of that folder.
- When a new task is refused, the reason stays on the page for a few seconds.

## taskhub 0.3.0 - 2026-12-30

Update the agterm plugin to 4.5.0 together with this. Without it, `taskhub plan` asks for permission, and only a closed
session is noticed.

- New command for the agent: `taskhub plan <number>` reports the steps of a task. The row shows "step 2 of 3", and the
  opened task lists the steps. `taskhub finish` is refused while steps after the current one are open.
- A row turns orange when its agent ends a turn without a report, stops on an error, is interrupted, or is gone. It says
  why, and the opened task shows the agent's last message. The next prompt or report clears it.
- A command that still runs in the background after the turn doesn't count as silence. The row names it.
- A task whose agent is gone can be started again, even while agterm still holds the old session open.
- The store moves up to version 3 at the first start. An older `taskhub` can't open it after that. Agents that 0.2.0
  started can still report, but their silence is not noticed.

## agterm 4.5.0 - 2026-12-30

Update `taskhub` to 0.3.0 together with this: `go install github.com/parMaster/claude-dlc/taskhub@latest`.

- New hook `taskhub-turn`: tells the task list when a turn of a task's agent begins or ends. It does nothing in other
  sessions.
- The approve hook also approves `taskhub plan <number>` with its steps in one quoted heredoc.

## taskhub 0.2.0 - 2026-12-30

Update the agterm plugin to 4.4.0 together with this. Without it, the commands that agents report with ask for
permission.

- A Start button on a task runs Claude on it, in a background session in the project's folder and workspace. The first
  start in a project asks for the folder. Open shows the session, and a closed session can be started again.
- New commands for the agent: `taskhub stage`, `taskhub need` and `taskhub finish`. The task's row shows the last
  report and its age, turns orange on a question, and the task keeps the result.
- `TASKHUB_DATA` names another store folder, with a server and a row of its own. `make try` runs a test build with it.
- The store moves up to version 2 at the first start. An older `taskhub` can't open it after that.

## agterm 4.4.0 - 2026-12-30

Update `taskhub` to 0.2.0 together with this: `go install github.com/parMaster/claude-dlc/taskhub@latest`.

- The approve hook also approves an agent's reports on its task: `taskhub stage <name>`, `taskhub need` and
  `taskhub finish`, each with its text in one quoted heredoc.

## taskhub 0.1.0 - 2026-12-30

- The task list is now one Go binary, in the `taskhub/` folder. It holds the store, the server and the page, and
  installs with `go install github.com/parMaster/claude-dlc/taskhub@latest`.
- It opens the store of the Python version and stops its server. `taskhub setup` replaces the Python lines in
  `hooks.conf` and `keymap.conf`, and keeps a shortcut you changed.

## agterm 4.3.0 - 2026-12-30

- `/agterm:tasks` runs `taskhub setup`, and shows how to install `taskhub` when it is missing. The Python version of
  the task list is gone.
- The approve hook approves `taskhub setup` and `taskhub open` instead of the Python script's calls.

## agterm 4.2.0 - 2026-12-30

- New skill `/agterm:tasks`: a list of all your tasks in a sidebar row of its own. A new task takes one line, and
  each task has a project, notes and one of four states: left, needs me, waiting, done.
- Cmd-Shift-K opens the list from any session or window, and goes back when pressed on it. Setup adds the command to
  `keymap.conf`, without the shortcut if it is taken, and one line to `hooks.conf`.
- Tasks, notes and half-written text are kept in a SQLite file under the state folder. A small server on 127.0.0.1
  serves the page. The shortcut and agterm's launch start it, and a plugin update replaces it at the next press.
- The approve hook also approves `tasks.py setup` and `tasks.py open`.
- The code that edits `hooks.conf` and `keymap.conf` moved from `limits-panel.py` to `agterm_conf.py`. The sidebar
  panel works as before.

## agterm 4.1.0 - 2026-12-30

- webrev, annotate and the overlay skill open pages that fill the session, with no margins around them. Before,
  they floated at 95% or 90%. webrev's `--size N` still floats a page, and `--fit` still sizes a short draft.
- The README's Backlog Dashboard and Glow Selection keys do the same. To change your own keys, delete
  `--size-percent 90` from those lines in `keymap.conf`.

## global-rules - style reminder 2.8.1 - 2026-12-29
- "Don't pad it addition" tryouts - supposed to stop 4.6 disgusting practice to pad all the answers until they're the whole screen of bullshit.

## agterm 4.0.0 - 2026-12-27

- Breaking: `/agterm:limits-panel` is now `/agterm:sidebar-panel`. Run it once after the update to get the inbox.
- The sidebar panel has an inbox above the limits. Each branch Claude pushes stays there with its PR and CI state
  until you click its ✓. The text opens GitHub, and the row selects the session that pushed.
- A failed CI job wakes the session that pushed, with the failed jobs and their links. Claude proposes a fix and
  waits for you before it pushes. Green CI changes only the panel.
- With the panel set up, a hook denies `gh run watch` and `gh pr checks --watch`, because the inbox already watches.
- Setup adds two more lines to `hooks.conf` and an "Inbox Done" command to `keymap.conf`. The inbox reads GitHub
  through `gh`.
- The lines setup writes use `~` paths, and a conf file that is a link stays one, so machines can share them.
- "Needs you" is gone from the panel.

## strict-bash 1.6.0 - 2026-12-25

- `block-inline-edit` denies every perl command, in every permission mode. Before, it denied only `perl -i`, and
  missed flags with a digit, like `perl -0pi`. The exception for `docs/plans/` is gone.
  Commands that only name perl, like `grep perl f`, pass.
- The session-start message tells Claude not to run perl.

## agterm 3.0.0 - 2026-12-24

- Breaking: the code explorer is gone from this plugin, so a key that runs `explorer.py` stops working. It is a
  tool of its own now, [overlook](https://github.com/parMaster/overlook), with its own releases. Install it as
  its README says, then use this line in `keymap.conf`:
  `command "Overlook" cmd+shift+e /bin/zsh -c 'exec "$0"' ~/.local/bin/overlook`

## agterm 2.12.0 - 2026-12-24

- The code explorer works in plain Ghostty on macOS too. The same command opens the page in a window of its own,
  and Submit types the line into the terminal it was started from. The README has an example key for it.
- `⌘P` in the code explorer finds ignored files too, while `i` shows them.

## agterm 2.11.0 - 2026-12-24

- The code explorer shows a file icon in the file list, the changes list and the `⌘P` list. The icons are VS
  Code's default set, Seti (MIT), and come with the plugin.

## agterm 2.10.0 - 2026-12-24

- The code explorer finds a file with `⌘P`, as VS Code does. `/` now searches the text of the open file with
  webrev's keys: `]` and `[` step through the matches, and `esc` clears them.

## agterm 2.9.0 - 2026-12-24

- The code explorer takes review notes on code, markdown, diff lines and whole files. Submit saves them to a
  file and types a one-line prompt with its path into the pane the key was pressed in, without Return.
- Closing the explorer keeps the notes, a half-written one included. A note follows its line when the file
  changes, and is marked outdated when the line is gone.
- `Shift` with the arrows or page keys scrolls the file while the file list keeps the focus.

## agterm 2.8.1 - 2026-12-24

- The code explorer no longer flashes white as it opens. Its page now opens as a local file, as webrev's
  does, and fetches the repo from the server on 127.0.0.1. A page loaded from the server showed the web
  view's white until it was first drawn.

## agterm 2.8.0 - 2026-12-23

- New code explorer: an agterm key opens the session's repo in an overlay, read only. It shows the file
  tree, highlighted code, rendered markdown, and the staged and unstaged diffs. `explorer.py` serves the
  page on 127.0.0.1 and stops once the overlay closes. The README has the `keymap.conf` line.
- webrev's colors, highlighting and markdown rendering moved into `shared.css` and `shared.js`, which both
  pages use. The review page looks the same.
- `webrev.py` also loads on macOS's own `python3` (3.9).

## global-rules 2.8.0 - 2026-12-23

Removes the `block-new-files` hook. It mostly denied files that had to be created. The placement rule and
the Wrap-up check in `/planning:plan` cover the rest.

## planning 3.11.1 - 2026-12-23

The Wrap-up check for unnecessary new files is shorter and clearer.

## planning 3.11.0 - 2026-12-22

`plan` recommends who implements the plan: this session, a fresh one, parallel sessions, or a fresh one
driven by this session. The choice and its reason go into a new **Execution** line in the plan header, so
the user reviews it with the plan. The final report repeats it.

## global-rules 2.7.0 - 2026-12-22

- The plan rule has a higher bar. "Non-trivial" produced plans for changes that didn't need one. A plan is
  now for a design choice worth reviewing, a change that is hard to undo, or one too big for a single diff.
- `setup.sh` sets `attribution.sessionUrl` to `false`, also on machines that already have an `attribution`
  object. The claude.ai session link has its own key, so the empty `commit` and `pr` strings left it on.
- `setup.sh` denies `EnterPlanMode`. This replaces the sentence about it in the rules.

## brainstorm 1.1.2 - 2026-12-22

Drops the "Plan mode" next step, because global-rules now denies `EnterPlanMode`.

## planning 3.10.2 - 2026-12-22

`plan` no longer lists `EnterPlanMode` in its allowed tools. It never used it.

## agterm 2.7.1 - 2026-12-21

`limits-panel` is explicit-only (`disable-model-invocation: true`). It is a one-time setup, so its
description no longer loads into every context; `/agterm:limits-panel` still runs it.

## statusline 1.4.1 - 2026-12-21

The limits file no longer jumps between numbers. Every open Claude session re-renders every 60s with the
limits from its own last response, so an idle session wrote its old, lower weekly percent over a fresh
one. Now a window is replaced only by a later window, or by the same window with an equal or higher
percent.

## agterm 2.7.0 - 2026-12-21

New `limits-panel` skill (`/agterm:limits-panel`). It docks a page at the bottom of the agterm sidebar
(agterm 0.48+) with one row per Claude account and Codex: a 7-day bar split into 7 days with a marker for
the share of the week gone, the 5-hour percent and the time to the weekly reset. A "Needs you" block counts
blocked and finished sessions across all windows. `limits-panel.py setup` adds an `on status` line to
agterm's `hooks.conf`, so `limits-panel.py collect` merges the numbers after each agent turn.
`approve-overlay` approves `limits-panel.py setup`.

## statusline 1.4.0 - 2026-12-21

When the agterm limits panel's folder exists, each render writes the account's 5h and 7d usage there as
`claude-<label>.json`, labeled after `CLAUDE_CONFIG_DIR`. A window missing from a render keeps its last
value. Without the folder, nothing is written.

## statusline 1.3.4 - 2026-12-21

`ctx N%` turns magenta above 70% of the autocompact window, and never later than 300k input tokens.
A 400k autocompact window warns at 280k, and a 1M window still warns at 300k. Claude Code measures
`used_percentage` against the autocompact window, so the old rule (above 30%) went magenta at 120k
on a 400k window, on most tasks.

## global-rules 2.6.0 - 2026-12-21

Removes the `question-gate` hook. It denied every question without 300 characters of chat text before it, so
a short lead-in got denied again and again, sometimes four times in a row, without making the questions any
clearer. Skills keep their `metadata.source` tags, which now do nothing.

## agterm 2.6.2 - 2026-12-21

- webrev has its own README with a screenshot, the feature list, the page keys and the look settings. The root
  README links to it.
- webrev's `SKILL.md` drops what Claude never acts on: the page controls, the look of the change marks and the
  look settings. That saves context on every review.

## agterm 2.6.1 - 2026-12-21

- `webrev.py reply` skips local slash commands such as `/plugin` and `/reload-plugins`. They get no reply, so
  `/agterm:annotate` run right after one found nothing to annotate.
- When Submit refuses an open question, the outlined card says how to answer it, or to save a file note to
  leave it open as deferred.

## agterm 2.6.0 - 2026-12-21

- New `annotate` skill (`/agterm:annotate`). It opens Claude's last reply on the webrev page, pins the reply's
  questions to the lines they are about, and revises the reply until you submit with nothing left. A
  `UserPromptSubmit` hook records each pane's transcript path for it (`webrev.py record-transcript`), and
  `webrev.py reply` extracts the exchange. Adapted from agterm's annotate-claude-replies recipe (MIT, p4elkin).
- webrev marks what changed since the last review of the same file: a green bar beside changed blocks, a red
  tick where lines were deleted, a "Changed N" counter, and `c`/`C` to jump between changes.
- webrev takes `--notes cards.json`: question, remark and change cards pinned to lines, ported from upstream
  webrev's annotate-document recipe (MIT, Umputun). Questions hold Submit until answered, `u` jumps to the
  next open one, and the result becomes JSON. A card on blank lines is refused, since that is a miscounted line.
- `approve-overlay` also approves `webrev.py reply`.

## statusline 1.3.3 - 2026-12-20

Reverts 1.3.2. The status line reads `NO_COLOR` again, and
`CLAUDE_STATUSLINE_NO_COLOR` is gone. The grey status line had another cause.

## statusline 1.3.2 - 2026-12-20

The status line no longer reads `NO_COLOR`. strict-bash exports `NO_COLOR=1`
into the session env, and that reached the status line too, so 1.3.0 drew it
all in grey. `CLAUDE_STATUSLINE_NO_COLOR` now turns the colors off instead.

## strict-bash 1.5.0 - 2026-12-15

New `block-cwd-flag` hook. It denies `git`, `make` or `go` with `-C <dir>`
when the dir is the one the command already runs in. Allow rules like
`Bash(git fetch:*)` don't match `git -C /repo fetch`, so the call asked for
nothing. The denial tells Claude to drop `-C`. For `git`, the current repo's
toplevel counts as the same dir; for `make` and `go` it doesn't, because there
it picks a different Makefile or package set. Silent in auto and bypass modes.

## agterm 2.5.0 - 2026-12-15

The `approve-overlay` hook now approves plain calls of `agterm-spawn.sh` and
`codex-spawn.sh`, so spawning a session no longer asks every time. A saved
rule couldn't match, because the script path holds the plugin version. The
hook approves only double-quoted arguments without shell metacharacters. The
flags argument may only be empty or `--model <name>`, because the script types
it into the new session's shell. The handoff scripts still ask.

## planning 3.10.1 - 2026-12-14

`/plan` now reports the plan's absolute path. A session started in a subfolder
or a parent folder can open it directly. The skill also says that
`docs/plans/` sits at the root of the repo the change touches.
`/review-plan` uses the path `/plan` reported earlier in the conversation
before it looks in `docs/plans/`.

## statusline 1.3.1 - 2026-12-11

The color settings moved from the root README into the plugin's own
`plugins/statusline/README.md`, with a table of SGR codes and three example
looks. The root README links to it.

## statusline 1.3.0 - 2026-12-11

The status line colors are now configurable. `NO_COLOR` set to a non-empty
value turns all colors off. `CLAUDE_STATUSLINE_COLORS` overrides single
segments with SGR codes, like `arrow=32:git=34`. Keys left out keep their
default, and the default look doesn't change. The README lists the 12 keys.

## global-rules 2.5.0 - 2026-12-11

New `block-new-files` hook. It denies the first Write of a new source file
when the same dir already had files of that kind before the branch started.
The deny lists those files, and a new test file gets a list of the existing
tests. The same Write sent again in the session goes through. Files written
on the branch don't count, so bootstrapping a project or a new package is
never denied.

## planning 3.10.0 - 2026-12-11

The `plan` template's Constraints section starts with a fixed placement
rule: new code and tests go into the existing file for the area, and a new
file is for a new unit. The Wrap-up asks the implementer to check each added
file against it. The plan still lists no files.

## planning 3.9.1 - 2026-12-10

`pr` and `oversight` tag their fixed-option questions with
`metadata.source`, so the `question-gate` hook lets them through. Before,
`pr` asked for a briefing before each question and could loop on the
title question.

## global-rules 2.4.2 - 2026-12-10

The `question-gate` deny message now says how long the chat text before
the call was and that a briefing needs at least 300 characters. Before, a
briefing of 200 or so characters was denied with no reason given, and the
model retried with text just as short.

## planning 3.9.0 - 2026-12-10

`pr` opens a PR ready for review by default. It adds `--draft` only when
the user asks for a draft, such as "open a draft PR" or `/planning:pr draft`.

## global-rules 2.4.1 - 2026-12-10

`atlassian-caller` gets the Atlassian MCP server's current tool names. The
old list named tools the server no longer has, such as
`addCommentToJiraIssue`, so the agent could not post comments or run JQL.
The list now includes `addOrEditJiraIssueComment`,
`searchJiraIssuesUsingJql`, `discover`, and the three execute tools. The
prompt tells the agent to reach anything else through `discover`. It also
drops the advice to pass `fields` on every read, because the server now
returns a compact view by default.

## global-rules 2.4.0 - 2026-12-10

New `question-gate` hook on `AskUserQuestion`. A call with more than one
question is denied, so each answer arrives before the next question is
asked. Any other question needs a briefing first: at least 300 characters
of plain chat text right before the call. The deny message asks for the
briefing in the user's terms. A question that sets `metadata.source` is a
skill's fixed-option question and passes without a briefing. If the hook
can't read the transcript, it allows the question.

## planning 3.8.1 - 2026-12-10

`review-plan` tags its reviewer question with `metadata.source`, so the
global-rules question gate lets it through without a briefing.

## agterm 2.4.3 - 2026-12-10

`spawn-session` and `handoff` tag their runtime and model questions with
`metadata.source`, so the global-rules question gate lets them through
without a briefing.

## brainstorm 1.1.1 - 2026-12-10

`brainstorm` tags its next-step question with `metadata.source`, so the
global-rules question gate lets it through without a briefing.

## planning 3.8.0 - 2026-12-07

The `pr` skill writes a description with only two sections. **Heads up**
comes first and lists dependencies and work not done yet. The skill
confirms its items with you. **What** gives the idea and why. The
`Changes` and `Testing` sections are gone, because a file list went stale
with the next commit and buried the items that need action. A `Deploy`
section appears only for a deploy with several ordered steps. Amending a
PR updates Heads up and drops the old sections.

## planning 3.7.3 - 2026-12-04

The oversight WBS template writes iteration fields and header fields as
bullet lists. Before, they were bare lines that Markdown joined into one
paragraph.

## global-rules 2.3.0 - 2026-12-04

The setup hook sets `autoMemoryEnabled: false`, so Claude no longer offers
to save things to memory or saves them unasked. The "Auto-Memory Discipline"
rules are gone. Their "propose and ask" line caused the constant offers.

## agterm 2.4.2 - 2026-11-26

The sidebar info line shows commits ahead (`↑N`) in mint instead of blue.
Blue was unreadable on a gray, selected row.

## agterm 2.4.1 - 2026-11-24

Claude waits for a freshly started Codex with one
`mailbox-chat.py status --wait-codex` call. The call returns as soon as Codex
registers, or gives an error after 60 seconds. The PreToolUse hook approves it,
so Claude no longer writes its own polling loop or Monitor. That loop needed
approval, and Codex was ready long before the user gave it.

## strict-bash 1.4.2 - 2026-11-17

The session-start hint tells Claude never to mention tmp/ or offer to delete
it. The hook also adds tmp/ to the clone's `info/exclude` when the global
gitignore doesn't already cover it, so git status never lists tmp/.

## statusline 1.2.2 - 2026-11-13

The session reset time (`↺2:40am`) now shows on Linux too. GNU `date` reads
`-r` as a file path, so the script falls back to `date -d @epoch` there.

## strict-bash 1.4.1 - 2026-11-12

The deny message and the session-start hint no longer point to the Grep and
Glob tools, which some Claude Code sessions don't have. They now say to search
with grep or find as a single Bash call.

## planning 3.7.2 - 2026-11-12

The `plan-review` agent searches with grep or find through Bash. Its tool list
drops Grep and Glob, which some Claude Code sessions don't have.

## agterm 2.4.0 - 2026-11-11

The webrev page can search the document text. The overlay has no browser
find, and `t` only filters headings.

- `/` (or the Search button) opens the picker as a text search: every block
  that contains the query, ignoring case, in document order.
- Each row shows the line number and a snippet around the first match, with
  the match in bold. The row at or after the current block is preselected.
- Enter or a click jumps there and highlights every match in the page. `]`/`[`
  step to the next and previous match, wrapping at the ends, and the Search
  button shows the position, like "Search 3/17".
- `Esc` first clears an active search; only the next `Esc` cancels the review.

## strict-bash 1.4.0 - 2026-11-11

Temp files go to `tmp/` at the repo root instead of the session scratchpad,
so Bash commands show `tmp/e2e.out` rather than a screen-wide path.

- `session-start` tells Claude to use `tmp/<name>` and says this replaces the
  scratchpad rule. It also creates `tmp/` when the session starts in a git repo.
- New `block-scratchpad` hook denies a Bash call that names the scratchpad.
- `setup.sh` appends `tmp/` to the global gitignore once.

## strict-bash 1.3.1 - 2026-11-11

`block-inline-edit`: an inline edit script is blocked even when flags come
before the script, as in `python3 -I - <<'EOF'` or `python3 -Ic "..."`. Before,
any flag such as `-I` let the edit through.

## planning 3.7.1 - 2026-11-11

`review-plan`: the message to Codex limits "read-only" to the repo and allows
the `/tmp` message file that `mailbox-chat` needs. Before, Codex read "don't
create files" literally and refused to send its review.

## planning 3.7.0 - 2026-11-11

`review-plan` can hand the review to Codex in the other agterm pane.

- Step 1 asks Opus, Sonnet or Codex. Codex shows only inside agterm.
- Codex gets the path to `agents/plan-review.md`, so it follows the same
  checklist and Output format as the subagent. The send goes through
  `/agterm:mailbox-chat`.
- Step 3 treats every finding as a claim. It names the grounds to reject one:
  the code doesn't back it, it asks for what the checklist says not to flag,
  it is padding, or it reverses a user decision with no new fact. This applies
  to both reviewers.
- Claude reports rejected findings to the user only; it doesn't argue with
  Codex.

## agterm 2.3.0 - 2026-11-11

`mailbox-chat`: a `[peer chat]` message that is a plan review Claude asked for
goes through `/planning:review-plan` Step 3. Claude checks every finding
before applying it, and doesn't answer the review with `say`.

## agterm 2.2.0 - 2026-11-08

New `mailbox-chat` skill: Claude and Codex in the two panes of an agterm
split talk to each other through agterm's pane mailboxes. Say "ask codex …"
or "discuss this with codex". With no Codex beside it, Claude opens the split
and starts one.

- `scripts/mailbox-chat.py` and its tests come from agterm's
  `two-agent-mailbox-chat` recipe (MIT, Umputun), unchanged except for the
  credit line and the test's path to the script.
- One skill serves both agents, since Codex installs this plugin too.
- `hooks.json` adds the Claude receiver (`asyncRewake` on SessionStart,
  UserPromptSubmit and Stop) and the Codex SessionStart receiver.
- A new setup hook (`claude --init-only`) links `mailbox-chat.py` into
  `~/.local/bin`, adds the Codex sandbox rule, and adds agterm's
  `on message` hook line.
- `approve-overlay.sh` also approves `mailbox-chat.py status`, and
  `say --stdin` fed by one quoted heredoc.

Codex asks you to re-trust the agterm hooks in `/hooks` after this update.

## agterm 2.1.4 - 2026-11-07

`spawn-session` no longer prefixes the session name with `Spawn:`. The
companion indent and the spawn flag already mark a spawned session.

## global-rules 2.2.0 - 2026-11-07

The setup hook turns off claude.ai-synced skills that never get used in the
CLI. It writes `"off"` entries to `skillOverrides`:

- `docs`, `docx`, `pdf`, `pptx`, `xlsx`
- `google-workspace`, `import-memory`, `morning`
- `built-in-browser`, `computer-use`, `deep-research`

Toggles made in `/skills` only reach the project's `settings.local.json`,
so they never carried over to other projects or machines. The skills stay on
in the claude.ai app, and `skill-creator` is left alone. Setup adds only
skills that have no entry, so one you set back to `"on"` stays on.

## agterm 2.1.3 - 2026-11-07

The sidebar line now cuts a branch name without a ticket at 20 characters
instead of 10. Ten cut most names before they said anything, and 20 still
fits the sidebar.

## global-rules 2.1.1 - 2026-11-07

Trimmed the shared CLAUDE.md. These rules were dropped because the model
already follows them, the system prompt covers them, or the harness enforces
them:

- Honesty About Uncertainty
- CLI Best Practices
- the auto-commit, rename-grep and duplicate-declaration checks
- the Atlassian field-scoping rule, which `atlassian-caller` already carries
- the extra memory guards against over-triggering

The remaining rules were shortened.

## agterm 2.1.2 - 2026-11-05

Sessions opened by `handoff` and `spawn-session` get a purple icon in the
sidebar, so a hand-off stands out from sessions you opened yourself. Purple
doesn't clash with any status glyph color.

## planning 3.6.0 - 2026-11-03

`review-plan` no longer asks which findings to apply. Nearly every answer was
"apply the ones that hold up", typed as free text. The skill now checks each
finding against the code, applies the ones that hold, and lists the rejected
ones with a reason so you can overrule a skip.

## global-rules 2.1.0 - 2026-11-03

The setup hook sets `preferredNotifChannel` to `notifications_disabled`
unless you've already chosen a channel. Claude's 60s idle "waiting for input"
ping showed up as an unread badge on sessions where nothing had happened.

## agterm 2.1.1 - 2026-11-03

The `git-info` sidebar line drops the orange count of changed files. Local
edits that never get committed kept drawing the eye for nothing. The line
now shows only the ticket key and commits ahead and behind. The hook no
longer runs after file edits, since an edit can't change those.

## agterm 2.1.0 - 2026-11-03

New `git-info` hook, adapted from agterm's `claude-git-info` cookbook recipe.
It sets the line under the session's sidebar row on SessionStart, after each
edit or shell command, and on Stop, and clears it on SessionEnd. The line
shows the ticket key from the branch name (or the branch cut to 10
characters), then changed files, commits ahead and commits behind. Changes
from upstream: the ticket key, the shorter name, and no clean, local-only or
emoji markers. Needs agterm 0.40.0+.

## global-rules 2.0.1 - 2026-11-03

Drops the rule that sent rich questions to huddle inside agterm. The
plan-first rule no longer names revdiff as the way to review a plan.

## agterm 2.0.0 - 2026-11-03

New `webrev` skill, adapted from agterm's `annotate-document` cookbook
recipe. It opens a markdown or text file as a page over the session. You
attach notes to blocks, code lines or the whole file, and Claude applies them
and reopens the page. "Open the plan" with no file opens the newest plan.
Changes from upstream:

- `review` writes its backup file itself, so a review is one approved call
  with no `mktemp` step.
- New `wait <page-id>` attaches to a page that is still open, so a review can
  outlast Claude Code's 10-minute call limit.
- The document text is 16px, weight 500, line-height 1.4, and a step softer
  than the theme foreground. The page uses the terminal background instead of
  the darker sidebar tint.
- `WEBREV_BACKGROUND` and `WEBREV_FOREGROUND` replace the theme's page
  colors.

Breaking: `overlay` no longer opens markdown in glow; it keeps `html` and
`url`. The `approve-overlay` hook now approves `webrev.py review|wait|result`
and stops approving `overlay.sh md`.

## planning 3.5.2 - 2026-11-03

`plan` and `review-plan` list `/agterm:webrev` among the next steps, next to
`revdiff:revdiff`.

## agterm 1.4.1 - 2026-10-30

`spawn-session` no longer needs a chained Bash call, which `strict-bash`
blocks. It writes the prompt file with Write, then runs the spawn script as
one plain command. The check that refuses a first line like "Spawn a new
session to..." moved into `agterm-spawn.sh` and `codex-spawn.sh`.

## agterm 1.4.0 - 2026-10-30

`spawn-session` and `handoff` open the new session as an agterm companion of
the calling session (`agtermctl session new --parent`), indented under it in
the sidebar. Slices of a larger job no longer get their own named workspace;
they group under their parent instead. The spawn scripts drop the
workspace-name argument, so the flags argument moves to slot 4.

## planning 3.5.1 - 2026-10-30

`pr` drops the brackets around the type in PR titles:
`feat: PROJ-1234 - Add user authentication` instead of `[feat]: ...`.

## statusline 1.2.1 - 2026-10-19

The usage pair drops its labels and shows the weekly rate in parentheses. The
model name loses its leading `│` and sits after a plain gap:
`Opus 5.5 │ ctx 5% │ cache 5m │ 33% (53%) ↺3:50pm`.

## statusline 1.2.0 - 2026-10-19

A dim `│` now separates the segments after git, so they no longer blur
together. The usage pair gets labels, and the colons go:
`Opus 5.5 │ ctx 5% │ cache 5m │ 5h 33% · 7d 53% ↺3:50pm`.

## statusline 1.1.1 - 2026-10-19

The model name drops the ` (1M context)` suffix, so `Opus 5.5 (1M context)`
shows as `Opus 5.5`. The `ctx:` segment already reports the context window.

## statusline 1.1.0 - 2026-10-19

The status line shows how many minutes are left before the prompt cache goes
cold, as `cache:18m`. It turns yellow at 5 minutes or less and reads
`cache:cold` once the cache expires. The value comes from
`prompt_cache.expires_at`, so it needs Claude Code v2.1.251 or later. The setup
hook now also writes `refreshInterval: 60`, so the countdown keeps ticking in an
idle session. It keeps an interval the user already set.

## strict-bash 1.3.0 - 2026-10-14

New hook `block-escaped-space`. Claude Code asks for permission on any Bash
command with a backslash-escaped space, like `Application\ Support`, even when
an allow rule matches it. The hook denies such a call and tells Claude to put
the path in double quotes, so the retry runs without a prompt. Backslashes
inside quotes pass. Like `block-chained`, it does nothing in
`bypassPermissions` or auto mode. The session-start reminder also says to
double-quote paths with spaces.

## brainstorm 1.1.0 - 2026-10-14

- `converge` — new manual skill, the reverse of `brainstorm`. The agent states
  the task in one sentence, then answers each user question in one sentence
  and stops. It offers no menus and does no work until the user says go.

## planning 3.5.0 - 2026-10-14

Backlog dashboard:

- `↑`/`↓` move a cursor through the items, and `Enter` opens or closes the
  item under it, so the page works without a mouse. From the search box,
  `↓` or `Enter` jumps into the list. A click moves the cursor too.

## planning 3.4.0 - 2026-10-14

Backlog dashboard:

- `f` focuses the search box, like `/`. It does nothing while you type in it.
- Search matches the file name as the row shows it. Before, `<slug>.md`
  found nothing, because the search held the slug without `.md`.

## planning 3.3.0 - 2026-10-13

Backlog dashboard rows:

- A row shows the item's file name (`<slug>.md`), not the bare slug. Click it
  to copy the path from the repo root, such as `docs/backlog/<slug>.md`.
- The dates moved to their own line under the file, `where` and area.
- Item bodies use weight 300.
- Item bodies render as markdown: headings, lists, quotes, fenced code, inline
  code, bold, italic and links. A table is shown as typed, in a code block. The
  renderer is a small script inside the page, so the page still loads nothing.

## planning 3.2.0 - 2026-10-13

Backlog dashboard, from daily use:

- `q` closes the overlay, unless the search box or the sort menu has focus.
- The default sort is newest first.
- Dates read `YY-MM-DD HH:MM`, not "16d ago". `added` takes its time from the
  commit that created the file when that commit landed on the same day;
  otherwise it stays a bare date.
- Item titles and bodies use JetBrains Mono at 16px, weight 600, with the
  system monospace font as the fallback.
- The `where` not found, uncommitted and oldest item tiles are gone. Rows still
  flag a `where` that isn't found and an uncommitted item.

## strict-bash 1.2.0 - 2026-10-13

New hook `block-inline-edit`, moved here from `global-rules`. It denies file
edits through an inline python/node/ruby script or `sed -i` / `perl -i`, and
points Claude to the Edit tool, so the change shows as a readable diff. It runs
in every permission mode, auto mode included. `perl -i` on `docs/plans/` is
still allowed for ticking plan checkboxes. The plugin description now covers
both hooks.

## global-rules 2.0.0 - 2026-10-13

Breaking: the `block-inline-edit` hook moved to `strict-bash`, so teammates
can get it without the personal rules in this plugin. Install `strict-bash`
to keep it. Update both plugins together. Otherwise the hook is missing, or it
runs twice for a while, which is harmless.

## global-rules 1.11.2 - 2026-10-12

`block-root-find` now also denies a `find` rooted at a home dir: `~`,
`$HOME`, `/Users/<name>`, `/home/<name>`, `/root`, or `/Users` itself.
An agent blocked on `find /` simply retried with its home dir, which
is nearly as slow. A `find` below a home dir, like `~/go/src`, still runs.

## global-rules 1.11.1 - 2026-10-12

New "Reproduce, then fix" rule under Verification Before Commit. When a
test fails, Claude sees it fail first, and a CI log counts as that proof.
After the fix, one passing run is enough. Claude no longer stashes a
finished fix to watch the test fail again. No hook can enforce this,
because a `git stash` hook can't tell this case from a valid stash.

## no-worktrees 1.0.0 - 2026-10-10

New plugin. It stops Claude from creating git worktrees, so all work stays in
the checkout you have open. A `WorktreeCreate` hook fails a worktree that
Claude Code makes inside a session, such as for a subagent with worktree
isolation. A `PreToolUse` hook denies the `EnterWorktree` tool and a Bash
`git worktree add`. `git worktree list`, `remove` and `prune` stay allowed.

Starting a session with `claude --worktree` is not blocked: the hook does not
fire for it, with the plugin installed or loaded through `--plugin-dir`.

The block is hooks only, with no edits to `settings.json`, so disabling the
plugin in `/plugin` removes all of it.

## global-rules 1.11.0 - 2026-10-09

New `style-reminder` hook. It adds a short reminder to every prompt: answer
first, one idea per sentence, no noun stacks, keep the small words. Rules
loaded at session start lose weight as the context grows. Past sessions show
dense replies from about 80k of context on, often by the third prompt. The
reminder costs about 60 tokens a prompt.

Response Brevity rewritten so each rule can be checked against a reply. New
rules borrowed from ASD-STE100 (Simplified Technical English) target dense
text: one idea per sentence, at most 3 nouns in a row, keep articles and
linking words, verbs for actions, name who acts, one name per thing, lists
for 3+ points. Dropped the "stays fixed once corrected" and "reread the
draft" rules: nothing enforced them. The huddle rule moved to Workflow, since
it is about how to ask, not about length.

## agterm 1.3.1 - 2026-10-08

The footer on spawned and handed-off sessions is now just "Spawned from Claude
session <name>." with no instruction. Any wording about reporting back made the
new session message the parent unasked, because task prompts use "report back"
to mean "tell me when you're done".

## global-rules 1.10.0 - 2026-10-07

New rule: inside agterm, with the `huddle` skill installed, Claude asks
questions whose options need explaining through a huddle page instead of
AskUserQuestion. The page can show trade-offs, diagrams and numbers next to
each option. Quick yes/no questions stay in the terminal.

## strict-bash 1.1.1 - 2026-10-07

The session-start reminder also tells Claude to write paths out literally.
A command with `$VAR` in it, like `$TMPDIR/test.log`, always asks for
permission, because Claude Code can't check what the variable holds.

## strict-bash 1.1.0 - 2026-10-07

New `session-start` hook. It tells Claude the one-command-per-call rule at
session start, so the first chained call isn't wasted on a denial, and it
sets `NO_COLOR=1` for Bash commands through `CLAUDE_ENV_FILE`. Without color
codes Claude stops piping output through `sed` to strip them, which prompted
every time because `sed` isn't allowlisted.

## strict-bash 1.0.0 - 2026-10-06

New plugin for machines where auto mode is off. Claude often chains several
commands into one Bash call, and no allow rule can match that, so every call
prompts. The `block-chained` hook denies chained calls (`&&`, `||`, `;`,
background `&`, newlines, `$(...)`, backticks, loops, groups) and tells Claude
to run each command on its own. Pipes, operators inside quotes or heredocs,
and the `"$(cat <<'EOF' ... EOF)"` commit-message form pass. The setup hook
adds read-only output filters (`head`, `tail`, `grep`, `wc`, `sort`, `uniq`,
`jq`) to `permissions.allow`, so piped output doesn't prompt either.

## agterm 1.3.0 - 2026-10-06

A Claude session started by `handoff` or `spawn-session` can report back to
the session that started it. Both skills call `ListAgents` for this session's
Claude name and end the new session's prompt with a footer: report the result
there with `SendMessage` when the task or the user asks. `agterm-handoff.sh`
takes the name as a new optional third argument. Codex sessions get no footer.
Typing a report into the parent's terminal was tried and dropped: the
keystrokes answer a permission dialog that's open in the parent.

## planning 3.1.0 - 2026-10-06

`review-plan` always reviews in the current session and no longer asks where
to run. Plans are short and the review is quick, and the subagent's findings
land in the session that has the context to apply them, so the "spawn a
separate session" option went unused. It now asks only for the model.

## planning 3.0.1 - 2026-10-01

`oversight` and `review-plan` now check up front whether a session can be
spawned (inside agterm and `agterm:spawn-session` available) and no longer
call the skill to find out, so a machine without agterm sees no
"Unknown skill" error.

Where it can't spawn, `oversight`'s "Kick off an iteration" is a manual
kick-off: it prints the prompt in a code block to paste into your own session
and logs "prompt handed over for manual kick-off" in the Progress Log.
`review-plan` doesn't offer the spawn option there.

## agterm 1.2.1 - 2026-10-01

`spawn-session` now takes the whole argument as the task prompt. It read
`$0`, which is only the first word, so a prompt passed by another skill
(`review-plan`, `oversight`) arrived as a single word.

## planning 3.0.0 - 2026-10-01

Breaking: the `handoff` and `spawn-session` skills and their scripts moved to
the `agterm` plugin. `/planning:handoff` is now `/agterm:handoff`, and
`planning:spawn-session` is `agterm:spawn-session`; install `agterm` to keep
them.

`review-plan`'s "Spawn Codex session" option is now "Spawn a separate session"
and goes through `agterm:spawn-session`, so the review can run on Claude or
Codex. `codex-review-handoff.sh` is gone, and with it the fixed
`--sandbox workspace-write --ask-for-approval never` flags: a Codex review
session may now prompt for approvals.

Without the `agterm` plugin, `review-plan` reviews in the current session and
`oversight`'s "Kick off an iteration" prints the iteration prompt to paste
into a session you open yourself.

## agterm 1.2.0 - 2026-10-01

Adds the `handoff` and `spawn-session` skills, moved from `planning` with
their scripts (`agterm-handoff.sh`, `agterm-spawn.sh`, `agterm-session-new.sh`,
`codex-handoff.sh`, `codex-spawn.sh`, `handoff-prompt.sh`). No behavior
change. `build_review_prompt` is removed from `handoff-prompt.sh`; the review
prompt now lives in `planning`'s `review-plan` skill.

## planning 2.1.0 - 2026-10-01

`/planning:backlog --dashboard` builds one self-contained HTML page of every
`docs/backlog/` item and opens it through `agterm:overlay`; outside agterm it
prints the file's path. The page has stat tiles that filter (worth, added in
the last 7 days, `where` not found, uncommitted), search, sort, area chips and
rows that expand to the item body, plus a warning when the branch isn't the
default one. It is written to the temp dir, never into the repo.

## agterm 1.1.0 - 2026-10-01

`overlay.sh html <file>` takes an optional trailing `--js`, like the `url`
kind, so a local page can run its own JavaScript. Without the flag nothing
changes.

## planning 2.0.3 - 2026-09-29

Plans no longer end with a `planning:pr` wrap-up box, and the `pr` skill no
longer triggers "as the final step after implementation". Opening a PR is
manual now, so finishing a plan doesn't end with an offer to open one.

## agterm 1.0.0 - 2026-09-29

New plugin. The `overlay` skill opens a markdown file in `glow`, a local HTML
file or a URL in an agterm overlay over the current session. With no file
named, it opens the latest plan. A bundled PreToolUse hook approves only the
skill's own viewer calls, so it works in auto mode without a settings rule.

## global-rules 1.9.1 - 2026-09-27

The "tests pass before commit" rule names the project's own test suite
(`make test`, the CI test step, or `go test ./...`) instead of only
`go test ./...`, so non-Go repos aren't pointed at the wrong command.

## planning 2.0.2 - 2026-09-27

`plan` draws what moves: a change to a flow, sequence or structure gets a
small plain-text diagram (before → after for an existing flow), and grid-shaped
content gets a table instead of prose. No mermaid — plans are read in the
terminal.

## global-rules 1.9.0 - 2026-09-27

New `block-comment-refs` PreToolUse hook on Edit, Write and MultiEdit. It
denies a new comment line in a code file that holds a ticket ID, a
Jira/Confluence/PR link, a commit SHA, a slice marker, or a path to a plan or
spec doc, and asks for a comment that explains instead. Only added lines are
checked, so existing comments never block an edit. Markdown, JSON and other
non-code files are skipped. A new "Code Comments" section in `CLAUDE.md`
covers the part a grep can't: state the why, in 1–2 lines. These rules used
to live in planning's plan template, which no longer holds code.

## planning 2.0.1 - 2026-09-27

`pr` uses a neutral `PROJ-1234` in its ticket-ID examples.

## planning 2.0.0 - 2026-09-27

Plans move from code to intent. `plan` now writes goal, kind of change,
intent, decisions, constraints, traps and a Definition of Done where every
item names its proof, short enough to read and think through in about ten
minutes (past ~150 lines
it suggests splitting the change), with no pre-written code. The
implementer picks files, code and tests. The "TDD or regular?" question is
gone: a bug fix plan starts with a failing test that reproduces the bug, a
refactor plan pins behavior with tests first, and a feature plan leaves test
order to the implementer. "Verified Dependency Behaviors" becomes "Traps".

`review-plan` runs one pass, with no repeat rounds, Haiku pre-pass,
MECHANICAL/REASONED tags or `verify:` commands. The `plan-review` agent checks
four things: does the DoD prove the intent, do the decisions hold up against
the code, is a trap missing, is scope right. Finding nothing is a normal result.

`pr` takes its Changes list from the branch diff, since plans no longer list
files. The hand-off prompts point the implementer at the DoD.

The previous version is tagged `planning-v1.24.1`. To use it for a session:
`git worktree add <dir> planning-v1.24.1` then
`claude --plugin-dir <dir>/plugins/planning`.

## planning 1.24.1 - 2026-09-26

Claude plan hand-offs (`agterm-handoff.sh`) now start the new session in auto
mode, falling back to accept-edits when a settings file sets
`permissions.disableAutoMode` to `"disable"` (managed settings, the
server-managed cache, user or project settings, or the macOS MDM profile).
Asking for auto there would start the session in Manual instead.

## global-rules 1.8.2 - 2026-09-26

The setup hook now sets `attribution` to `{"commit": "", "pr": ""}` in
`~/.claude/settings.json`, so Claude Code stops adding the Co-Authored-By
trailer and PR attribution line instead of having the `block-coauthor` hook
deny each commit first. Skipped if `attribution` is already set.

## planning 1.24.0 - 2026-09-26

New `backlog` skill keeps deferred work in `docs/backlog/`, one file per
item with `worth` / `where` / `added` frontmatter. It lists, briefs, fixes
or drops items (`/planning:backlog`, `<slug>`, `--all`). Adapted from
cc-thingz's `workflow:backlog`, with a different branch check: new items go
on the default branch, or without asking on a feature branch whose diff
(stack included) touches the item's `where` file; anything else asks. The
default branch comes from `origin/HEAD` or the remote, never from a list of
common names. Items take an optional `ticket: PROJ-123` field linking a
tracker ticket filed for the bigger ones.

`plan` now offers to fold `worth: yes` backlog items on files it modifies
into the plan. `review-plan` offers to file out-of-scope findings to the
backlog instead of editing them into the plan.

## global-rules 1.8.1 - 2026-09-26

The setup hook (`claude --init-only`) now sets `spinnerVerbs` in
`~/.claude/settings.json` to replace mode with `Thinking` / `Processing` /
`Working`, instead of the default whimsical verbs. Skipped if `spinnerVerbs`
is already set.

## global-rules 1.8.0 - 2026-09-25

New `block-inline-edit` PreToolUse hook denies editing files through an
inline python/node/ruby script or in-place `sed -i` / `perl -i`, and points
the agent at the Edit tool so the change shows as a readable diff instead of
a script the user has to decode. `perl -i` on a plan under `docs/plans/`
stays allowed for the planning skill's checkbox one-liner.

## planning 1.23.4 - 2026-09-24

Checkbox-ticking guidance now leads with the `perl` range one-liner for a
finished task and keeps Edit for a single box mid-task. Edit resends every
long checkbox line twice, so it costs more output tokens than even a script
when ticking a whole section.

## planning 1.23.3 - 2026-09-24

Plan template's Progress Tracking section now says how to tick boxes: Edit
one at a time (with the line above for context, since checkbox text repeats
across tasks), or a portable `perl` range one-liner to tick a whole task.
Stops agents from writing Python scripts to flip a few checkboxes.

## planning 1.23.2 - 2026-09-24

`plan-review` agent's "Test setup preconditions" check now covers full test
lifecycle, not just setup ordering: verifies each new/modified test file is
actually registered with the test runner, and traces interactions with
earlier/later ordered tests, suite cleanup hooks, and repeat-run/`KEEP_*`
flows. Flags a test that's never invoked, or a created resource that
contaminates later specs or survives a declared cleanup path, as CRITICAL.

## statusline 1.0.6 - 2026-09-24

Add an opt-in Codex support path: `scripts/setup-codex.sh` configures Codex's
native footer (`tui.status_line`) to mirror the Claude status line as closely
as Codex's native item set allows — current dir, Git branch, model +
reasoning effort, context use, five-hour use, weekly use. Comment-preserving,
idempotent TOML edit via an embedded Python updater; validates before and
after, atomic replace. README documents the command and Codex's native
rendering limits (no prompt symbol, dirty marker, custom colors, or reset
time).

## global-rules 1.7.1 - 2026-09-21

`block-coauthor` hook now also denies commit/PR commands carrying a claude.ai
session link: the `Claude-Session:` trailer on commits and the bare
`claude.ai/code/session_…` URL on PR descriptions, both injected by Claude
Code's attribution system-reminder even when `attribution` is set to `""` in
settings. The script keeps its name.

## planning 1.23.1 - 2026-09-24

`spawn-session` Step 5 now gates against a real failure: a spawned session
whose prompt opens with "Spawn a new session to..." instead of a direct
imperative, so the recipient tries to spawn yet another session rather than
doing the work. Before invoking the spawn script, the first line of
`$PROMPT_FILE` is checked against known hand-off phrasing ("spawn", "start",
"delegate", "hand off" + "session"/"agent"); a match exits non-zero with a
message telling the author to fix line 1 and rerun. Recovery is a one-line
`Edit` on the already-written prompt file, not a full re-author, since the
expensive part (the task body) is untouched by the check.

## planning 1.23.0 - 2026-09-16

`oversight` skill now closes out an epic instead of leaving it at "every
iteration done" with no next step. Once all iterations in the WBS doc are
`done`, Step 5 routes to a new Step 6: ask whether any housekeeping is needed
before closing out, do it (or spawn a session for it) if so, then append a
final Progress Log entry marking the epic complete and move the WBS doc into
`docs/plans/completed/`, matching the convention plan docs already follow.
Based on feedback from the skill's first successful real-world run.

## global-rules 1.7.0 - 2026-09-16

`setup.sh` now sets `bashOutputMaxChars` to 4000 (the harness floor) in
`~/.claude/settings.json` if the user hasn't already set their own value.
Motivated by a real recurring problem: models running commands like `go test
./... > log; tail -300 log` and dumping hundreds of lines into context
despite CLAUDE.md instructions not to. A `tail`-pattern-matching PreToolUse
hook was considered and rejected — a model can trivially reproduce the same
dump via Python/awk/cat, defeating a command-shape match. `bashOutputMaxChars`
instead caps by actual output size regardless of the command that produced
it: anything over the limit is saved to a file and the model sees a preview
plus the path, which is the workflow the CLAUDE.md rule was already asking
for.

## planning 1.22.1 - 2026-09-16

`codex-handoff.sh` (the `handoff` skill's implementation hand-off) now
launches Codex with `--sandbox danger-full-access --ask-for-approval
on-request` instead of `--sandbox workspace-write --ask-for-approval
never`. Real-world use found workspace-write too restrictive for
implementation sessions: `gofmt`, `golangci-lint`, and `docker` all need to
write to caches/temp dirs outside the repo, and workspace-write blocked
that with no way to grant an exception. `on-request` still lets Codex pause
and ask when it judges an action risky, rather than dropping all gating.
`codex-review-handoff.sh` (the `review-plan` skill's review hand-off) is
unaffected — it stays on `workspace-write`/`never` since review sessions
don't run formatters/linters/containers, only edit the plan file directly.

## planning 1.22.0 - 2026-09-15

Adds `oversight`, a new skill for the epic-scoping phase before any
individual iteration gets planned — the owner's "Over" session, which
previously had no skill and got re-derived from scratch at the start of
every epic. Gathers scope, proposes grouping tickets into iterations only
when planning them one-by-one would produce throwaway stubs discarded
minutes later by a grouped ticket's real implementation, then checks each
proposed iteration against INVEST (not the raw tickets — a ticket can
legitimately fail INVEST alone precisely because it's meant to be
grouped), and pins down an epic-level Definition of Done. Persists to a
new doc type, `docs/plans/wbs-<epic-slug>.md`, distinct from per-iteration
plans — `review-plan`, `handoff`, and `pr`'s "most recent plan" discovery
now all exclude `wbs-*.md` so an epic-scope doc never gets picked up as an
implementation plan to review or hand off. Unlike `plan`/`review-plan`
(which report and stop), `oversight` is meant to be revisited across an
epic's lifetime: its iteration hub can kick off an iteration — which
spawns a new session via the existing `planning:spawn-session` skill,
passing a self-contained prompt (tickets + grouping rationale) so the new
session never has to read the WBS doc itself — mark an iteration done, or
add/re-scope tickets, and resumes from the WBS doc if the session
restarts mid-epic instead of re-deriving everything. Status tracking is
deliberately just two states (`not started`/`done`), not a finer-grained
machine, since nobody would reliably remember to update intermediate
states by hand.

## planning 1.21.1 - 2026-09-15

Trims two unused options from `review-plan`'s prompts, both observed live:
the per-round model question now offers only Opus and Sonnet (Inherit and
Haiku dropped — the owner always makes an explicit choice, never falls
back to a default or picks the mechanical tier for a full round), and the
NEEDS REVISION menu drops "Switch to revdiff" (the owner never switches to
revdiff mid-review — it's still reachable afterward, manually, same as
`/planning:handoff`).

## global-rules 1.6.3 - 2026-09-15

Adds a `block-coauthor` PreToolUse hook that denies any `git commit`/`git
commit --amend` or `gh pr create`/`gh pr edit` whose command string contains
a `Co-Authored-By` line — observed live: Claude Code's own attribution
system-reminder tells the model to add one to every commit and PR, which
conflicts with this repo's "never include a co-authored tag line" rule, and
the model doesn't reliably notice the conflict. Moves the enforcement from
CLAUDE.md prose to this hook, per the repo's own "harness before prose"
principle, and removes the now-redundant prose line.

## planning 1.21.0 - 2026-09-15

`review-plan` can now hand the whole review off to a freshly spawned Codex
CLI session running this same skill there, instead of always reviewing in
the current session — a new Step 0.3 asks "this session or spawn Codex
session," gated on agterm availability same as the existing hand-off
options. The Codex path uses a new `codex-review-handoff.sh` (mirroring
`codex-handoff.sh`, sharing its canned-prompt infrastructure via a new
`build_review_prompt` in `handoff-prompt.sh`) and, per owner's explicit
call, never asks which model to run on — the spawned session always uses
whatever model Codex is configured to use by default.

Separately, removes the two end-of-skill "what's next" menus — `plan` Step
3 and `review-plan` Step 5 — now that `review-plan`, `revdiff:revdiff`, and
`handoff` are all directly invocable, making the menus' options a stale
duplicate of that same surface (the "Implement in a Separate Session"
option, in particular, only ever offered a Claude session, unlike
`handoff`'s Claude/Codex choice). Both skills now just report what they did
and stop. This also means `plan`/`review-plan` no longer offer one-click
"implement in a background subagent" — that capability now lives only in
`handoff`/`spawn-session`, or by asking directly in plain language.

## global-rules 1.6.2 - 2026-09-15

Fixes a stale code comment in `setup.sh` referencing `review-plan`'s
post-review menu, which planning 1.21.0 removes. No behavior change.

## planning 1.20.1 - 2026-09-14

Hardens the runtime-branch instructions in `spawn-session` and `handoff`'s
model-choice step. Observed live: a session picked Codex as the runtime but
was then asked the Claude Inherit/Opus/Sonnet/Haiku question anyway — the
executing model defaulted to the familiar tier list from other planning
skills instead of checking the runtime answer first. Both skills now open
that step with an explicit instruction not to do that.

## planning 1.20.0 - 2026-09-14

Adds Codex CLI as an alternative runtime for `spawn-session` and `handoff`,
so a task or plan can be handed to a fresh `codex` session instead of always
assuming `claude`. Both skills ask which CLI to run before the model
question. `agterm-spawn.sh`'s session-creation logic (workspace resolution,
`agtermctl session new`, flagging) is factored into a new agent-agnostic
`agterm-session-new.sh`, reused by a new `codex-spawn.sh`; the canned
plan-hand-off prompt is factored into a sourced `handoff-prompt.sh`, reused
by a new `codex-handoff.sh` alongside the existing `agterm-handoff.sh`.
Codex has no Opus/Sonnet/Haiku-style model tiers, so its model question is
Inherit-or-free-text instead of a fixed list; its nearest equivalent to
`--permission-mode acceptEdits` is `--sandbox workspace-write
--ask-for-approval never`, confirmed against `codex --help` output rather
than guessed. `plan` and `review-plan` are unchanged — both still hand off
to `claude` only, via the untouched `agterm-handoff.sh` signature.

## planning 1.19.1 - 2026-09-14

Removes the automatic `SendMessage`-back-to-caller machinery from `handoff`
and `spawn-session`: they no longer call `ListAgents` to learn this session's
own name, thread a `CALLER_NAME` through `agterm-handoff.sh`, or splice a
"message this session back when done" paragraph into every spawned prompt.
Owner reported it doesn't work reliably in practice (a multi-session
oversight/plan/impl chain never got the ping back) and that the addressing
step doesn't need to be pre-baked into the skill at all — a spawned session
already has `SendMessage` and `ListAgents` as ordinary tools, so a one-off
callback request can just be written into the prompt by hand at spawn time
if actually needed, no dedicated plumbing required. `agterm-handoff.sh` drops
its `[caller-session-name]` parameter (now just `<plan-file> [model]`); both
skills drop `ListAgents` from `allowed-tools`.

## global-rules 1.6.1 - 2026-09-10

Fixes the Atlassian MCP Hygiene rule's `subagent_type` reference — plugin
agents register under their plugin's name (`global-rules:atlassian-caller`),
not the bare agent name. Confirmed live: `subagent_type: atlassian-caller`
failed with "Agent type not found" until corrected.

## global-rules 1.6.0 - 2026-09-10

Adds a dedicated `atlassian-caller` subagent (Haiku, 40 Atlassian MCP tools,
no Agent tool) and points the Atlassian MCP Hygiene rule at it by name
instead of a generic Agent-tool subagent. Observed live: a Jira subagent
broke its own delegated goal into sub-steps and spawned a second nested
subagent for one of them — the generic subagent type has every tool,
including Agent, so the rule's "don't re-delegate" instruction depended on
each nested agent correctly recognizing it already was that subagent, and
that reasoning isn't reliable. `atlassian-caller`'s `tools:` allowlist
omits Agent entirely (plus `disallowedTools: Agent` as an explicit
backstop), so it's structurally unable to spawn a child regardless of how
it reasons about the task.

## global-rules 1.5.1 - 2026-09-10

Rewrites the two Atlassian MCP bullets from ~180 words to ~80 and adds the
missing scope rule: a delegation covers a whole goal, and a Jira subagent
makes its own calls rather than re-delegating.

Measured from 20 Jira subagent transcripts: a spawn costs ~32K tokens of
context (median; 2 tokens of it uncached — the rest is cache write and read),
for a median of 6 Jira calls. That price is worth paying once per goal and not
once per call. Reusing a live subagent via `SendMessage` was considered and
dropped: by the time the next Jira request arrives the prompt cache has
usually expired, and the agent's grown context then costs more to resume than
a fresh spawn.

## global-rules 1.5.0 - 2026-09-10

Replaces 1.4.0's wakeup-discipline prose with a `permissions.deny` entry for
`ScheduleWakeup`, added to `~/.claude/settings.json` by the setup hook. Four
bullets carried through every context of every session, still relying on the
model to follow them, to prevent something the permission layer refuses
outright for free. Side effect worth knowing: a bare `/loop` with no interval
now runs once rather than pacing itself — `/loop <interval>` is unaffected.

Also adds an "Enforcement: Harness Before Prose" section to the repo's own
CLAUDE.md. The 1.4.0 rule got written because the proposed wording was
reviewed and improved without anyone asking whether it should be a rule at
all; the section says to check for a mechanism — a deny rule, a `disable*`
setting, a hook, an agent `tools:` list — before adding prose, including when
the user is the one proposing it.

## global-rules 1.4.0 - 2026-09-09

New "Background Work: Wakeup Discipline" section. Sessions were calling
`ScheduleWakeup` on 120–150s intervals to "check back" on spawned subagents
— work the harness already re-invokes them for the instant it finishes — so
the wakeups fired after the work was done, each one a fresh turn repeating
the same prompt. Two turns in one observed session went to re-deriving that
the task was already handled instead of stopping the loop. The rule keeps
the distinction that matters: in a dynamic /loop a wakeup is what keeps the
loop alive, so it isn't optional — it just has to be a long fallback rather
than a poll, and `stop: true` the moment a fire shows the task is complete.

## planning 1.19.0 - 2026-09-10

`plan` now reads, in full, every existing file a task lists under Create or
Modify before writing that task — plus the sibling test files any new test code
will reuse. Step 0's 5-file discovery cap is explicitly scoped to discovery and
no longer caps this pass. Test helpers and fixtures are called out as
dependencies whose real signatures have to be right, and Step 2.5's
type-consistency check now compares names against those real files rather than
only against other tasks.

`review-plan` gains a Haiku mechanical pre-pass (Step 0.5) that clears
grep-provable findings before the first reasoned round. It is deliberately not
numbered as a round: it does not consume the 1–3 budget and its fixes are not
passed into round 1 as a fix list, because `plan-review.md`'s step 8 would then
narrow round 1 against a plan nothing had reasoned over. The agent gained a
matching `Mode: mechanical` that skips its four expensive verification steps and
emits no verdict.

`review-plan`'s fix step now verifies its own REASONED fixes against the source
they make claims about, instead of leaving that to the next round.

Measured from 111 review transcripts across 44 plans (see
`docs/analysis/2026-09-10-plan-review-loop-measurement.md`, and
`docs/analysis/measure-review-rounds.py` to re-run it): 69% of round-1 critical
findings cite a concrete `file:line` in the repo, and 24% are wrong helper
signatures, fixtures, or stale assertions in files the plan itself listed as
Modify. Peak review context is 108K median, of which only 28K is the prompt plus
the plan — the other 79K is codebase reading the planner could have done first.
116 of 296 round-1 findings were grep-provable. Of 569 fixes the reviewer later
judged, 45 were incomplete and 26 had introduced a new problem.

The round limit stays at 3 and the reviewer's severity language is untouched: at
a median of 2 criticals per round-1 review, with a fifth finding none, it was
measured as well-calibrated. Capping the findings list would have lost real
findings without touching the cause.

## planning 1.18.2 - 2026-09-09

`spawn-session` and `handoff` rewritten as instructions rather than prose:
the narrative intros, the re-explanations of rationale, and the redundant
`AGTERM_ENABLED` pre-check (both scripts already check it themselves) are
gone, the 15-line AskUserQuestion JSON blocks are compact option lists, and
the positional-argument rules are shown as example command lines instead of
described. `spawn-session` also gains `AskUserQuestion` in `allowed-tools`,
which Step 3 needed but the frontmatter never listed. Both files had a
`ListAgents` example that wrapped the session name in backticks the real
output doesn't have — following it literally yielded a name with backticks
in it.

## global-rules 1.3.0 - 2026-09-09

Three additions: Jira MCP delegation now has no carve-out for single calls,
skills should be re-invoked via the Skill tool rather than replayed from
memory on repeat use, and the "no co-authored-by tag lines" rule is
reinstated under Git Hygiene (the `attribution.commit`/`attribution.pr`
settings.json fields it was dropped for stopped suppressing the tag line).

## planning 1.18.1 - 2026-09-09

`spawn-session`'s report-back callback note is worded as conditional ("if
asked at any point to return a result there") — fine for most tasks, but a
task the user explicitly wants reported back (e.g. "make it return the
result") never got a follow-up ask, so the spawned session answered in its
own terminal and stopped without ever calling `SendMessage` (confirmed live:
two Haiku *and* two Sonnet spawns both answered locally and went idle).
Step 1 now says to state the report-back requirement unconditionally in the
task prompt itself when the request calls for it, instead of relying on the
generic callback note alone.

## planning 1.18.0 - 2026-09-08

Every agterm hand-off (`spawn-session`, `handoff`, and `plan`'s/`review-plan`'s
"Implement in a Separate Session") now asks which model the new session
should run on (Inherit/Opus/Sonnet/Haiku), matching the question the
background-subagent path already asked. Passed through as `claude --model
<alias>`: `agterm-handoff.sh` gained an optional `[model]` parameter that
appends `--model` alongside its existing `--permission-mode acceptEdits`;
`spawn-session` passes it straight to `agterm-spawn.sh`'s existing
`[claude-flags]` parameter.

## planning 1.17.0 - 2026-09-08

Implementation hand-offs to a fresh agterm session (`handoff`, and `plan`'s/
`review-plan`'s "Implement in a Separate Session") now launch with
`--permission-mode acceptEdits`, so the new session starts implementing right
away instead of asking permission for every edit. `agterm-spawn.sh` gained an
optional `[claude-flags]` parameter to carry this; `spawn-session` (arbitrary,
possibly non-implementation tasks) is unaffected and still starts in the
default permission mode.

## planning 1.16.3 - 2026-09-08

`plan-review` findings could describe a problem category ("needs more test
coverage", "reconcile the docs") without stating the actual fix, forcing
whoever applies the fix to invent specifics — and an invented fix is exactly
what produced the next round's finding on the same issue. Added an explicit
requirement that every finding's "how to fix it" be the literal concrete
change, plus a note keeping specific problems out of the Summary paragraph
and into their own prescriptive findings.

## planning 1.16.2 - 2026-09-08

Fixed `review-plan` skipping straight from "review agent finished" to applying
fixes without ever printing the round's report — the "print the report first"
rule existed but read as a should-statement buried in prose, so it got skipped
once findings were in hand. Reworded Step 2 as an explicit ordering constraint:
no Grep/Read/Edit/fix action of any kind, including the all-MECHANICAL fast
path, may happen before the report is posted.

## planning 1.16.1 - 2026-09-08

Fixed 1.16.0's comment-hygiene check turning into a narrated, separately-announced
Bash step every time it ran — once per plan, then again every single `review-plan`
round — because it was the only Step 2.5 item phrased as a command ("grep the
plan's code blocks") instead of a reasoning check like the other seven. Reworded
`plan`'s Step 2.5 so all 8 checks are explicit internal reasoning, not an announced
procedure, and `review-plan`'s fix step to re-run only the specific finding's own
`verify:` command silently instead of a broader "sanity check" rescan of the whole
plan.

## planning 1.16.0 - 2026-09-08

`plan`'s Step 2.5 self-review now runs the same deep verification the separate
`plan-review` agent applies — error/status tracing, test-precondition ordering,
multi-phase state, and a new comment-hygiene grep — so the author catches these
before the reviewer ever sees the plan. Step 0 discovery and the dependency-contract
check gain a self-declared "deep-discovery mode" for multi-plan/large-feature work,
dropping the flat 5-file / 3-6-function caps when the plan says so.

`review-plan`'s fix step now scans the whole plan for every instance of a
reviewer-flagged pattern instead of fixing one occurrence per round, and no longer
resolves "needs more explanation" findings by pointing back to a spec or ticket.

Both `plan` and `plan-review` gained an explicit code-comment-content rule: no
ticket IDs, links, PR numbers, commit SHAs, `(Slice N)` markers, or
docs/specs/Technical-Details pointers in example code — comments must be
self-contained. Plan-level cross-references are unaffected.

The plan template drops the `Solution Overview` section — it duplicated the
top-level `Architecture` field and `Context` section.

## planning 1.15.0 - 2026-09-04

`spawn-session` and `handoff` now unconditionally tell every
spawned/handed-off session this session's own cross-session address (via
`ListAgents`) and how to send a result back with `SendMessage` — so a
result can still be routed back even if you only decide you want one
after the session is already running, not just when you say so up front.
`agterm-handoff.sh` gained an optional second `caller-session-name`
argument; omitted (as `plan`/`review-plan` still call it), the prompt is
unchanged. Both skills' `allowed-tools` gained `ListAgents`.

## global-rules 1.2.0 - 2026-09-03

Added "Atlassian MCP Hygiene" rule: scope Jira MCP calls (`getJiraIssue`,
`searchJiraIssuesUsingJql`) with an explicit minimal `fields` array and
`responseContentFormat: "markdown"` instead of relying on the default
field set, which pulls in nested `assignee`/`reporter`/`project` objects
full of avatar URLs and self-links even for a one-line status check.
Also documents delegating multi-step Jira work (status transition +
comment + subtask listing, bulk JQL) to a subagent so raw multi-call
output stays out of the main session. Considered and rejected a
`PreToolUse` hook enforcing this on the same two tool names — too narrow
against the ~40-tool Atlassian MCP surface, would give false confidence.

## planning 1.14.0 - 2026-08-31

Added `spawn-session` — hand off an arbitrary task (not just a plan file)
to a fresh, independent agterm session. Triggers from natural language
("spawn a new session for this", "hand this off to a separate session",
etc.) as well as `/planning:spawn-session [task]`. Can group related
slices of one job under a shared named workspace. The new session's
terminal shows the launch command (`claude "$(cat <tmpfile>)"`) rather
than the prompt text itself — cosmetic, the spawned Claude session
receives and echoes the real prompt once it starts. Split the agterm
hand-off script into a generic primitive (`agterm-spawn.sh`) and a thin
plan-specific wrapper (`agterm-handoff.sh`) — no behavior change for
`plan`/`review-plan`/`handoff`.

## planning 1.13.3 - 2026-08-31

Renamed the `implement-in-session` skill to `handoff` — shorter and clearer
now that `/planning:implement-in-session` is `/planning:handoff`. No
behavior change.

## planning 1.13.2 - 2026-08-31

plan-review agent instructions were telling it to shell out via Bash for
`grep`/`rg`/`cat`/`ls`/`find`, triggering needless permission prompts even
though the agent already has the no-prompt Grep/Glob/Read tools. Now
points it at those tools for search/read and reserves Bash for `go doc`
and `go env`.

## global-rules 1.1.5 - 2026-08-31

Auto-Memory Discipline reworked into two gates instead of one. Previously
any write just needed the user's confirmation; now a save must first pass
relevance checks — not already recorded elsewhere (code/CLAUDE.md/git
history) and useful in a future unrelated session — before confirmation
is even asked, so feedback/corrections stop auto-triggering a save
proposal on their own. Also narrowed the "explicit ask" exception so it
only fires on an unambiguous instruction to write to memory itself
("remember this", "save that to memory"), not a colloquial "remember" used
about a task ("we should remember to update the ticket").

## planning 1.13.1 - 2026-08-31

`review-plan`'s Step 2 now explicitly requires printing the review agent's
full report as a chat message before moving to Step 3's AskUserQuestion.
Previously the step just said "show the report", which a background-agent
round could satisfy without ever printing it — once a background agent
finishes there is no panel left to expand, so the user would see the "Fix
and re-review?" prompt with the findings nowhere in the conversation.

## planning 1.13.0 - 2026-08-31

`plan` skill no longer hardcodes `go test ./...` as the full-suite test
command. Step 0 context gathering now resolves the repo's actual test
command (`make test` if a Makefile has a `test` target, else the invocation
from `.github/workflows/*.yml`/`.gitlab-ci.yml`, else falls back to
`go test ./...`), and generated plans use that resolved command. Also adds
guidance to retry once with `-p=1` when full-suite failures look like
shared-state flakiness between parallel tests rather than a real bug —
distinguished by whether the failure reproduces when the same test is run
alone.

## go-tools — removed 2026-08-27

Removed the plugin entirely, at the owner's request. All three hooks
(`block-explore-in-go`, `block-go-symbol-grep`, `block-gosymdb-pipe`) existed
only to enforce use of gosymdb, which was disabled over a month ago because
it didn't work as intended and won't be used going forward. Dropped from
`marketplace.json` and README.md along with it.

## agterm-hooks — removed 2026-08-27

Removed the plugin entirely. Its `Stop`/`Notification` sidebar-status hooks
duplicated agterm's own built-in agent-status glyphs (`~/.config/agterm/agent-status/`,
wired directly into `~/.claude/settings.json`, predating this plugin), and the
one thing it added on top — a completion sound — never worked. Only the
auto-flag-on-hand-off change (`planning` v1.12.0, `agterm-handoff.sh`) is kept.

## agterm-hooks v1.0.1 - 2026-08-27

### Fixes

- `stop-status.sh`/`notification-status.sh` resolved `agtermctl` via `command -v agtermctl` (PATH lookup), which silently fails: a Claude Code hook runs with a restricted PATH that doesn't include `/opt/homebrew/bin` or wherever an interactive shell's PATH resolves it, so the hooks never actually called `agtermctl` and no status/sound ever fired. Fixed by adding `resolve-agtermctl.sh`, a shared resolver mirroring the approach agterm's own installer already uses for its bundled agent-status hook (`~/.config/agterm/agent-status/agterm-agent-status.sh`): check `$AGTERMCTL` override, then `/usr/local/bin/agtermctl`, then the bundled `/Applications/agterm.app/Contents/MacOS/agtermctl`, then bare `agtermctl` on PATH as a last resort. Both scripts also now forward `--socket "$AGTERM_SOCKET"` when set, and gate on `AGTERM_SESSION_ID` alone instead of also requiring `AGTERM_ENABLED=1` (redundant — both are always set together), matching that same reference script.

## agterm-hooks v1.0.0 - 2026-08-27

### Features

- New plugin: `Stop` and `Notification` hooks that flag the current agterm session's sidebar status (`completed`/`blocked`, with sound on completion) when Claude Code running inside agterm finishes responding or needs attention. Not planning-specific — applies to any Claude Code session hosted in an agterm pane, not just plan hand-offs. No-op outside agterm.

## planning v1.12.0 - 2026-08-27

### Features

- `agterm-handoff.sh` (shared by `plan`, `review-plan`, `implement-in-session`) now flags the newly created session (`agtermctl session flag on`), so every hand-off shows up in agterm's flagged sidebar view / flagged-dashboard grid instead of having to be found and flagged by hand.

## planning v1.11.1 - 2026-08-26

### Fixes

- Deduped the agterm hand-off sequence: `plan`, `review-plan`, and `implement-in-session` each embedded their own copy of the `agtermctl` session-creation/type sequence. All three now call one shared `plugins/planning/scripts/agterm-handoff.sh`. A `Skill`-tool-based dedup (having `plan`/`review-plan` invoke `implement-in-session` directly) wasn't possible: `implement-in-session` has `disable-model-invocation: true`, which blocks any Claude-initiated `Skill` call, not just natural-language auto-triggering — a bundled shell script has no such gate.

## planning v1.11.0 - 2026-08-26

### Features

- Added `implement-in-session` — an explicit-only skill (`disable-model-invocation: true`) that hands a plan straight to a fresh agterm session, skipping `plan`'s and `review-plan`'s menus entirely. Resolves the plan file from an argument or falls back to the most recently modified plan under `docs/plans/`, then runs the same agterm hand-off sequence those two skills already offer inline.

## planning v1.10.1 - 2026-08-26

### Fixes

- `review-plan`: fixed `subagent_type` — the skill called `plan-review`, but plugin agents are namespaced (`planning:plan-review`), causing an "Agent type not found" error before the harness fell back to the correct name.

## planning v1.10.0 - 2026-08-26

### Features

- `plan` and `review-plan`: added "Implement in a Separate Session" alongside the existing "Implement in a Subagent" option — hands off implementation to a brand-new agterm terminal session (a fresh `claude` CLI invocation) in the same workspace, instead of a background subagent. Runs interactively; the user can switch to it and watch or drive it directly. `plan`'s Step 3 menu also gained "Implement in a Subagent" itself (copied verbatim from `review-plan`'s), so both menus now offer the same four terminal options. Both hand-offs are gated on `AGTERM_ENABLED=1` and `agtermctl` resolving on PATH — silently omitted from the menu when the session isn't running inside agterm.

## global-rules v1.1.4 - 2026-08-19

### Fixes

- Response Brevity: added "Conclusion before justification, always" and "No self-critique preamble" rules — responses were leaking self-correction monologue and process commentary ("You're right, that was made up...", "I made this harder than it needed to be...") before the actual answer, forcing the user to read through it to reach content that turned out not to matter. Conclusion now leads unconditionally; any reasoning trail worth keeping goes after it, and self-critique of the prior turn gets cut rather than fronted.

## statusline v1.0.5 - 2026-08-01

### Improvements

- `ctx:N%` now renders in magenta once context usage exceeds 30% (was always dim), as an early visual warning before compaction.

## planning v1.9.0 - 2026-08-13

### Fixes

- `review-plan`: the review agent ran as `general-purpose` (all tools), so its prompt-only "READ-ONLY" instruction was advisory, not enforced — it was observed writing plan-derived `.go` files and tests, running them, then deleting them, in the name of "verification." It's now a dedicated `plan-review` subagent (`plugins/planning/agents/plan-review.md`) restricted to Read/Glob/Grep/Bash — Write, Edit, and NotebookEdit aren't in its tool list, so it cannot create, modify, or delete files regardless of what its prompt says. Its instructions also now explicitly forbid executing code (`go run`/`go test`/etc.) or redirecting Bash output to a file, even "to check."
- `review-plan`: round > 1 was re-running the expensive verification steps (dependency behavior, error tracing, test preconditions, multi-phase state) against the *entire* plan every time, on top of a fresh full read of source and vendor code — burning hundreds of thousands of tokens per round for mostly-repeat findings. Rounds > 1 now scope those steps to just the sections/tasks the last round's fixes touched (plus shared dependencies); the cheap checklist pass still covers the whole plan.

## planning v1.8.0 - 2026-08-13

### Features

- `review-plan`: every time the review agent is about to spawn — first review, a "Fix and re-review" continuation, or "Run auto-review" from the post-review menu — asks which model should run that round (Inherit/Opus/Sonnet/Haiku), matching the existing model choice for the implementer handoff.

## global-rules v1.1.3 - 2026-08-13

### Improvements

- Response Brevity: the "plain words" rule now names concrete swaps (utilize→use, leverage→use, facilitate→help, ...), caps technical terms at one per sentence, and requires a reread-before-send check — the old wording was a soft aspiration that kept fading back into jargon over the course of a session. Added a stickiness clause: a correction on this holds for the rest of the session, not just the next reply.

## global-rules v1.1.2 - 2026-07-30

### Improvements

- Removed the "never include co-authored tag line" prompt rule — superseded by the `attribution.commit`/`attribution.pr` settings (see `~/.claude/settings.json`), which is the mechanism Claude Code actually consults to build the commit/PR trailer, rather than a prompt instruction that has to be re-followed every commit.

## planning v1.7.0 - 2026-07-28

### Features

- `review-plan`: reviewer now classifies each finding as MECHANICAL (provable by a command — counts, stale identifiers, un-updated locations) or REASONED (needs judgment), and every MECHANICAL finding must ship a `verify:` command with expected output.
- `review-plan`: after a fix pass, the orchestrating session re-runs the `verify:` command for every MECHANICAL finding before continuing — an unverified mechanical fix can't trigger a new round.
- `review-plan`: if a round's findings were all MECHANICAL, the loop skips spawning another review agent (all fixes are already verified by command) and goes straight to the post-review menu instead of burning a full round on bookkeeping.
- `review-plan`: round 2+ prompts now carry a concrete "fixes applied since last round" list, and the reviewer must return a correct/incomplete/introduced-a-new-problem verdict per fix instead of a vague independence reminder.
- `review-plan`: added a "Decision conflict" checklist item (Critical) — flags plans that contradict a recorded decision elsewhere in the repo (decision log, WBS scope note, prior plan) without a full, command-backed enumeration of every stale location.

### Why

Owner reported that after the Opus 4.8 → 5 upgrade, later review rounds stopped finding real issues and instead manufactured minor nitpicks to justify NEEDS REVISION — because the reviewer reasons well but never counts, and fix passes mostly introduce bookkeeping errors (missed locations, stale references) that reasoning alone doesn't reliably catch. Distinguishing provable findings from judgment calls, and gating rounds on actually running the proof, targets that failure mode directly.

## planning v1.6.0 - 2026-07-21

### Features

- `review-plan`: the "Implement in a Subagent" hand-off now asks which model the implementer should run on (Inherit / Opus / Sonnet / Haiku) and passes it via the Agent tool's `model` parameter. Previously the subagent always inherited the main session's model with no way to choose.

## global-rules v1.1.1 - 2026-07-17

### Improvements

- Added a "Dependency source lookup" rule to the Go codebases section: check `./vendor/<module-path>` in the current repo before falling back to `go env GOMODCACHE` when reading a dependency's source. Owner kept catching Claude going straight to GOMODCACHE despite the repo already having the dependency vendored.

## planning v1.5.2 - 2026-07-17

### Improvements

- `review-plan`: added a "When NOT to flag" counter-list (reasonable abstractions, domain-inherent complexity, patterns matching existing conventions) and a confidence-framing rule — uncertain over-engineering calls should be raised as a question, not a finding. Adapted from cc-thingz's `plan-review` agent, which had this as an explicit checklist but our skill only had a one-line "do not nitpick style" reminder.

## global-rules v1.1.0 - 2026-07-06

### New Features

- Add `block-root-find` — PreToolUse hook on Bash that denies `find` commands rooted at `/` (a full-filesystem scan). Regex-matches the raw command string, so it catches the pattern even inside `$(...)` command substitution or a variable assignment, which a plain `permissions.deny` rule can't see into. Triggered by an owner catching an agent running `find / -type d ...` unprompted. Covered by `tests/run.sh`.

## global-rules v1.0.9 - 2026-07-03

### New Features

- Add "Response Brevity" rule — short answers to simple questions, plain vocabulary over jargon, small text diagrams instead of prose for describing flows/relationships, no recaps or restating the question before acting. Owner reported feeling overwhelmed by multi-paragraph, jargon-heavy responses across both Opus and Sonnet 5.

## planning v1.5.1 - 2026-07-03

### Bug Fixes

- `review-plan`: Step 4 ("Behavior verification") now tells the review subagent to check `vendor/` (or `go env GOMODCACHE`) for dependency source before grepping, and explicitly forbids whole-filesystem `find /` searches. Without this, a fresh `general-purpose` subagent had no way to know dependencies are vendored in-repo and resorted to scanning the entire filesystem to locate a library's source.

## global-rules v1.0.8 - 2026-07-03

### New Features

- Add "Auto-Memory Discipline" rule — confirm with the user before writing to the auto-memory system instead of saving silently, except when the user explicitly asked to remember something. Prevents unconfirmed memory writes from stacking up several at a time.

## global-rules v1.0.7 - 2026-07-03

### New Features

- Setup hook now also ensures `CLAUDE_AFK_TIMEOUT_MS` is set to `86400000` (24h) in `~/.claude/settings.json`, so `AskUserQuestion` dialogs (e.g. review-plan's post-review menu) don't auto-submit after the 60s default on every machine the plugin is installed/updated on. Idempotent and non-destructive — only sets it if the user hasn't already configured their own value.

## global-rules v1.0.6 - 2026-07-02

### New Features

- Add "Git Hygiene" section with a "Stale branch" rule — check `git fetch`/`git status` against the remote tracking branch before planning/implementing and again right before the final commit, resyncing (`git pull --rebase`) immediately instead of discovering drift only when `git push` is rejected.

### Bug Fixes

- Removed the "Go codebases" gosymdb rule and its stray reference under "Verification Before Commit" — gosymdb is temporarily disabled, so the instruction was steering every project (Go or not, gosymdb-equipped or not) toward a tool that isn't available. The unrelated "Vendored dependencies" rule stays, since it doesn't depend on gosymdb.

## planning v1.5.0 - 2026-07-02

### New Features

- `review-plan`: added "Implement in a Subagent" to the post-review menu — dispatches a background `general-purpose` agent with the plan file and a plain hand-off prompt (no per-task review scaffolding), reports back on completion. Lighter-weight alternative to superpowers' `subagent-driven-development` for people who found the per-task review loop token-heavy for little visible benefit.

## planning v1.4.5 - 2026-07-01

### Bug Fixes

- `review-plan`: removed the inline gosymdb rule and its use in the dependency-behavior-verification step. The review subagent already inherits the gosymdb rule from global-rules CLAUDE.md, so restating it here was redundant — and gosymdb is temporarily disabled, so the explicit instruction was steering the agent toward a tool it can't use. Falls back to grep/Read for symbol lookup.

## planning v1.4.4 - 2026-07-01

### Bug Fixes

- `plan`: Step 1 questions must each go through their own AskUserQuestion call — the tool's schema requires ≥2 options per question, and batching several questions into one call risked one of them (e.g. "Scope," built from discovered files) landing with a single fabricated option and failing validation. The Scope question now falls back to free text when discovery finds only one file/component.

## planning v1.4.3 - 2026-07-01

### Bug Fixes

- `review-plan`: after an APPROVE verdict or hitting the round limit, the skill used to stop silently with "ready for implementation," dead-ending the review loop. It now lands on a "what's next" menu (run auto-review again, switch to revdiff, or Done) and keeps re-asking after every revdiff pass — only an explicit "Done" ends the loop.

## planning v1.4.2 - 2026-06-30

### Bug Fixes

- `plan` + `review-plan`: after a review completes (APPROVE verdict, round limit, or revdiff with no annotations), stop completely — do NOT proceed to implementation. The model was treating "planning is done" as a cue to begin implementing; now both skills have an explicit hard stop with "do NOT suggest or begin implementation."

## global-rules v1.0.5 - 2026-06-26

### Bug Fixes

- Plan-First rule: name the mechanism explicitly — use the `planning:plan` skill (writes `docs/plans/`), even when planning arises organically without the trigger words, and do NOT substitute built-in plan mode (which only prints the plan and saves no document). Closes the trigger-word gap that let the model fall back to plan mode.

## global-rules v1.0.4 - 2026-06-26

### New Features

- Go codebases: add "Vendored dependencies" rule — on stale/inconsistent vendoring (after branch switches or merges), run `go mod tidy && go mod vendor` to resync instead of investigating. Stops agents burning tokens on investigations the user has to interrupt.

## planning v1.4.1 - 2026-06-26

### Bug Fixes

- `plan`: the final "move this plan to completed/" task now specifies plain `mkdir -p && mv` instead of leaving it open (the model was reaching for `git mv`, which fails because the plan is untracked until the single summary commit at the end). Plain `mv` + the final `git add -A` stages the move whether or not the plan was already tracked.

## global-rules v1.0.3 - 2026-06-26

### New Features

- CLI Best Practices: don't prepend `cd <path>` to a Bash command when the session is already rooted in that directory — the shell resets to the working dir each call, so it's redundant. Only `cd` (or `make -C`) when operating outside the session root.

## statusline v1.0.4 - 2026-06-26

### Changes

- statusline: show minutes in the rate-limit reset time — `↺3pm` becomes `↺3:51pm` (format `%l:%M%p`). The epoch was already available; only the hour was being rendered.

## go-tools v1.1.0 - 2026-06-26

### New Features

- `block-go-symbol-grep`: new Bash PreToolUse hook that enforces the "never grep Go symbols" rule. Denies grep/rg/egrep/git-grep when it targets `.go` files, or searches for a Go declaration keyword (`func`/`type`/`interface`/`struct`) inside a Go module, and redirects to `gosymdb:sym` / `gosymdb:trace` / `gosymdb:impact`. The existing `block-gosymdb-pipe` hook only covered gosymdb output piping, so raw symbol greps slipped through with nothing but CLAUDE.md guidance behind them. The go.mod gate keeps it from firing on non-Go projects (e.g. `grep type styles.css`).

### Changes

- `block-explore-in-go`: narrowed from blocking *every* Explore agent in a Go project to only blocking when the Explore prompt/description signals Go-symbol intent (mentions `func`/`type`/`interface`/`struct`/`method`/`receiver`/`symbol`/`caller`/`implementation`/`signature`/`definition`/`.go`, etc.). General exploration of a Go repo (docs, YAML/CI config, Dockerfiles, frontend) is no longer over-blocked.

## planning v1.4.0 - 2026-06-17

### New Features

- `plan`: add "Dependency contract check" step before task writing — for external functions the plan calls, read their bodies and record actual guarantees (privileges, error wrapping, side effects, state); skip for net-new plans with no existing dependencies
- `plan`: add "Verified Dependency Behaviors" section to plan template — quotes source behavior, not names
- `plan`: add dependency behavior check to Step 2.5 self-review
- `review-plan`: replace existence check with behavior verification — read function bodies, confirm plan's claims match implementation
- `review-plan`: add 4 standing checks: (1) behavioral claim vs body, (2) error/status tracing end-to-end through wrapping chain, (3) test setup against API preconditions/ordering, (4) multi-phase state inspection
- `review-plan`: add "Verified Dependency Behaviors" section check to review checklist

## planning v1.3.2 - 2026-06-17

### Bug Fixes

- `review-plan`: bake gosymdb rule directly into agent prompt — subagents don't inherit CLAUDE.md, so the "never grep Go symbols" rule wasn't enforced; now explicitly blocks grep/rg/find for symbol lookup and requires gosymdb:sym/gosymdb:trace with --auto-reindex

## planning v1.3.1 - 2026-06-16

### Bug Fixes

- `pr`: move existing-PR check to Step 2, before any questions — skip type/ticket/title prompts entirely when PR already exists and go straight to amending the description

## planning v1.3.0 - 2026-06-16

### New Features

- `review-plan` — new skill: structured agent-based plan critique loop; spawns a general-purpose agent (gosymdb-capable) that checks correctness, over-engineering, test coverage, task granularity, and convention adherence; presents findings by severity (Critical/Important/Minor) with APPROVE/NEEDS REVISION verdict; iterates up to 3 rounds on user approval; invocable manually on any plan file
- `plan`: "Auto-review" added as a third post-creation option alongside revdiff and Done

## planning v1.2.0 - 2026-06-16

### New Features

- `plan`: testing approach (TDD vs Regular) is now asked as Q2 — before scope — since it shapes every task in the plan
- `plan`: task template has two explicit variants based on the chosen approach: TDD (failing tests → implementation → passing tests) vs Regular (implementation → tests → passing tests)
- `plan`: "No placeholders" rule now explicitly bans single happy-path tests — all test blocks must enumerate error cases, boundary values, and edge cases by name

## planning v1.1.3 - 2026-06-16

### Bug Fixes

- `plan`: restore "Review with revdiff" question at end of planning — invokes `revdiff:revdiff` skill and lets it handle the full annotation loop; no longer manages the loop from the planning side

## planning v1.1.2 - 2026-06-16

### Bug Fixes

- `pr`: check for existing PR before creating — if one exists, read current description and amend it with new plan content rather than replacing it; use `gh pr edit` for updates

## planning v1.1.1 - 2026-06-16

### Bug Fixes

- `plan`: stop invoking `revdiff:revdiff` as a nested skill — instead tell the user to run `/revdiff:revdiff <plan-file>` directly; fixes overlay not opening due to timeout/terminal detection issues in nested skill context
- `plan`: remove auto-commit of plan file after creation — user decides if/when to commit

## global-rules v1.0.2 - 2026-06-15

### New Features

- Verification Before Commit: require linter check before committing (e.g. `golangci-lint run ./...` for Go, `eslint .` for JS/TS)

## git-tools v1.0.1 - 2026-06-11

### Bug Fixes

- `squash-rebase`: when heuristic cut point looks wrong, show `git log --oneline <parent-branch>` to help user pick the correct one manually

## git-tools v1.0.0 - 2026-06-11

### New Features

- `squash-rebase` — rebase current branch onto main after its parent was squash-merged; auto-detects cut point via file overlap heuristic, confirms with user before running `git rebase --onto`

## statusline v1.0.3 - 2026-06-10

### Bug Fixes

- hooks.json: add `matcher: "init"` to Setup hook — fires on install/init only, not on maintenance runs
- README: document that `claude --init-only` must be run once after install to activate setup

## global-rules v1.0.1 - 2026-06-10

### Bug Fixes

- hooks.json: add `matcher: "init"` to Setup hook — fires on install/init only, not on maintenance runs
- README: document that `claude --init-only` must be run once after install to activate setup

## statusline v1.0.2 - 2026-06-10

### Bug Fixes

- Replace non-functional `statusLine` key in hooks.json with a `Setup` hook that writes the correct `statusLine` entry to `~/.claude/settings.json` on install
- Uses stable marketplace path so version bumps don't break the config

## global-rules v1.0.0 - 2026-06-10

### New Features

- setup hook appends `@import` line to `~/.claude/CLAUDE.md` on install — non-destructive, idempotent
- ships plan-first workflow, commit hygiene, Go tooling (gosymdb), CLI best practices rules

## statusline v1.0.1 - 2026-06-10

### Bug Fixes

- hooks.json: add required `hooks` key to satisfy plugin schema validator (was causing "Hook load failed" on install)

## statusline v1.0.0 - 2026-06-09

### New Features

- custom status line script (robbyrussell-style): dir, git branch + dirty indicator, model name, context %, 5h/7d usage rates with reset time

## planning v1.1.0 - 2026-06-09

### New Features

- `pr` — draft PR creation skill; interactive title composition (type/ticket/title), description generated from plan file following writing-style principles
- plan template: final task now includes `planning:pr` invocation step

## planning v1.0.0 - 2026-06-09

### New Features

- `plan` — implementation plan creation skill with context gathering, approach exploration, revdiff review loop; adapted from cc-thingz (MIT), exec machinery and custom rules removed, single-summary-commit constraint baked in

## brainstorm v1.0.0 - 2026-06-09

### New Features

- `brainstorm` — collaborative design dialogue skill; adapted from cc-thingz (MIT), custom rules machinery removed

## style v1.0.0 - 2026-06-09

### New Features

- `writing-style` — direct, brief style guide for PRs, tickets, code review comments, and commit messages; adapted from cc-thingz (MIT)

## go-tools v1.0.0 - 2026-06-09

### New Features

- `block-explore-in-go` — PreToolUse hook that blocks the Explore agent in Go projects and redirects to gosymdb skills
- `block-gosymdb-pipe` — PreToolUse hook that blocks piping gosymdb output to python/jq
