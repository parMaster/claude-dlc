# claude-dlc

Personal Claude Code plugins and skills.

## Install

```
/plugin marketplace add parmaster/claude-dlc
/plugin install <plugin-name>@parmaster-claude-dlc
```

### Updating

Installed plugins stay pinned to their version. To pick up a newer one:

```
/plugin marketplace update parmaster-claude-dlc    # refresh the catalog first
/plugin install <plugin-name>@parmaster-claude-dlc # re-running install is the upgrade
/reload-plugins
```

Skip the `marketplace update` step and `install` just says "already installed". To automate this, enable auto-update under `/plugin` → **Marketplaces** → `parmaster-claude-dlc`.

## Planning workflow

Every step is optional, drop in at any point:

```mermaid
flowchart TD
    OV(["planning:oversight"])
    BS(["brainstorm"])
    PL(["planning:plan"])
    RP(["planning:review-plan"])
    WR(["agterm:webrev"])
    RD(["revdiff:revdiff"])
    IM["implement"]
    DPR(["planning:pr"])

    OV -.->|optional, multi-plan epics| PL
    BS -.->|optional warmup| PL
    PL -.->|optional| RP
    PL -.->|optional, annotate in agterm| WR
    PL -.->|optional| RD
    PL --> IM
    RP --> IM
    WR --> IM
    RD --> IM
    IM -.->|manual, when you want one| DPR
```

## Plugins

### [statusline](plugins/statusline)

Custom status line (robbyrussell-style).

#### Claude Code

```
/plugin install statusline@parmaster-claude-dlc
```

Shows: current dir, git branch + dirty state (`✗`), model name, context % of the autocompact window (magenta above 70%, and never later than 300k input tokens), minutes left on the prompt cache (`cache 18m`, yellow at 5m or less, `cache cold` once expired), 5h usage rate with the 7d rate in parentheses and the reset time. A dim `│` separates the segments after the model name, e.g. `Opus 5.5 │ ctx 5% │ cache 5m │ 33% (53%) ↺3:50pm`.

After install, run `claude --init-only` once to trigger the setup hook — it writes `statusLine` into `~/.claude/settings.json`, with `refreshInterval: 60` so the cache countdown keeps ticking in an idle session. Then relaunch Claude normally.

Colors are configurable per segment, and `NO_COLOR` turns them off. See [Colors](plugins/statusline/README.md#colors) in the plugin's README.

Once the agterm [limits panel](#limits-panel) is set up, the status line also writes each account's 5h and 7d usage to the panel's folder. Without the panel it writes nothing.

#### Codex

Codex uses its native footer renderer. From this repository, run:

```bash
bash plugins/statusline/scripts/setup-codex.sh
```

Restart Codex after setup. The footer shows the current directory, Git branch, model and reasoning effort, context use, five-hour use, and weekly use. Codex controls the colors and labels; its native footer does not expose the Claude line's prompt symbol, dirty-tree marker, custom context color, or reset time.

---

### [planning](plugins/planning)

Plans, plan reviews, a backlog, and PRs. Handing work to a fresh session goes through the `agterm` plugin below.

```
/plugin install planning@parmaster-claude-dlc
```

| Skill | What it does |
|-------|--------------|
| [`oversight`](plugins/planning/skills/oversight/SKILL.md) | Scopes a multi-plan epic: groups tickets into iterations, checks each against INVEST, sets an epic-level Definition of Done. Tracks progress in `docs/plans/wbs-<epic>.md` and can spawn a session per iteration through `agterm:spawn-session`. Meant to be revisited over the epic's lifetime. |
| [`plan`](plugins/planning/skills/plan/SKILL.md) | Writes `docs/plans/YYYY-MM-DD-<name>.md` at the level of intent: goal, decisions, constraints, traps (code that doesn't do what its name says, leftover state), and a Definition of Done where each item names its proof. No code — the implementer picks it. Every plan carries one fixed placement rule: new code and tests go into the existing file for the area, and the Wrap-up checks each added file against it. Test order follows the kind of change: a bug fix starts with a failing test that reproduces it, a refactor pins behavior with tests first. An **Execution** line recommends who implements the plan and why: this session, a fresh one, parallel sessions, or a fresh one driven by this session. Edit the line if you disagree. Sized to read and think through in about ten minutes; past ~150 lines it suggests splitting the change. Stops after writing the file and reports its absolute path, so it opens from a session started in a subfolder or a parent folder. |
| [`review-plan`](plugins/planning/skills/review-plan/SKILL.md) | One review pass via a read-only [`plan-review`](plugins/planning/agents/plan-review.md) subagent: does the DoD prove the intent, do the decisions hold up against the code, is a trap missing, is scope right. "Nothing to flag" is a normal result. Findings are "Should fix" or "Consider". Inside agterm, you can pick Codex as the reviewer instead: it gets the same `plan-review.md` instructions through [`mailbox-chat`](#mailbox-chat). Either way, the session treats each finding as a claim and checks it against the code. It applies the ones that hold up, then lists what it applied and what it rejected and why. |
| [`backlog`](plugins/planning/skills/backlog/SKILL.md) | Keeps deferred work in `docs/backlog/<slug>.md`, one file per item, triaged `worth: yes/later/no`. Lists items, walks them one at a time (`--all`) or opens one (`<slug>`) to fix or drop; a fix deletes the file in the same commit. `--dashboard` opens a searchable HTML page of the whole backlog. `plan` and `review-plan` feed it. Adapted from [cc-thingz](https://github.com/umputun/cc-thingz). |
| [`pr`](plugins/planning/skills/pr/SKILL.md) | Opens a PR ready for review, or a draft when you ask for one ("open a draft PR" or `/planning:pr draft`). If a PR already exists, it amends the description. The description has a **Heads up** section on top with dependencies and work not done yet, then **What**: the idea and why, from the plan. No file-by-file changes or testing notes, because the code and the plan in the commit hold them. |

Without the `agterm` plugin, `oversight` prints the iteration prompt for you to paste into a session you open yourself.

**Tip:** to keep a long-lived `oversight` session's prompt cache warm between check-ins, run `/loop 50m keepalive ping — no action, one-word ack` in it.

---

### [brainstorm](plugins/brainstorm)

Dialogue skills: one opens up an idea, the other narrows down an explanation.

```
/plugin install brainstorm@parmaster-claude-dlc
```

| Skill | What it does |
|-------|--------------|
| [`brainstorm`](plugins/brainstorm/skills/brainstorm/SKILL.md) | Turns ideas into designs through one-at-a-time questions and incremental validation. |
| [`converge`](plugins/brainstorm/skills/converge/SKILL.md) | The reverse of `brainstorm`: run it when an explanation gets too long to follow. The agent says what the task is in one sentence. Then you ask questions, and it answers each in one sentence. It does no work until you say go. |

---

### [style](plugins/style)

Writing style for technical communication.

```
/plugin install style@parmaster-claude-dlc
```

| Skill | What it does |
|-------|--------------|
| [`writing-style`](plugins/style/skills/writing-style/SKILL.md) | Direct, brief style for PRs, tickets, issue comments, and commit messages. No AI-speak. |

---

### [git-tools](plugins/git-tools)

```
/plugin install git-tools@parmaster-claude-dlc
```

| Skill | What it does |
|-------|--------------|
| [`squash-rebase`](plugins/git-tools/skills/squash-rebase/SKILL.md) | Rebases onto main after a parent branch was squash-merged. Finds the cut point, shows what gets dropped vs replayed, and asks before running `git rebase --onto`. |

---

### [agterm](plugins/agterm)

Helpers for [agterm](https://github.com/umputun/agterm): review a plan, a document or Claude's last reply on a page you can annotate, open HTML files and URLs in an overlay (it fills the current session, closes on Cmd-W or its close button, and Cmd-Shift-J hides or shows it), hand a plan or a task off to a fresh session, and chat with Codex in the other pane.

```
/plugin install agterm@parmaster-claude-dlc
```

| Skill | What it does |
|-------|--------------|
| [`webrev`](plugins/agterm/skills/webrev/README.md) | Opens a plan, a document or a draft as a rendered page over the session. You attach notes to its lines, and Claude applies them and reopens the page with the changes marked. Claude can also pin questions to lines for you to answer. See the [webrev README](plugins/agterm/skills/webrev/README.md) for features, keys and a screenshot. |
| [`annotate`](plugins/agterm/skills/annotate/SKILL.md) | Opens Claude's last reply, everything since your previous prompt, on the `webrev` page. Questions from the reply become cards pinned to the lines they are about. Annotate the reply and answer the cards, then submit. Claude revises the reply and reopens it with the changes marked, until you submit with nothing left. Triggers on `/agterm:annotate` or "let me annotate your reply". A prompt hook saves each pane's transcript path, so the skill finds the right reply. See [Optional agterm key commands](#optional-agterm-key-commands) for a palette entry. Adapted from agterm's [annotate-claude-replies](https://github.com/umputun/agterm/tree/master/cookbook/annotate-claude-replies) recipe (MIT, p4elkin). |
| [`overlay`](plugins/agterm/skills/overlay/SKILL.md) | Opens a local HTML file or a URL. Triggers on "open <file.html> in an overlay", "show <file.html> in agterm", "open <url> in an overlay", or `/agterm:overlay [file\|url]`. HTML files and URLs open with JavaScript off unless `--js` is added. |
| [`handoff`](plugins/agterm/skills/handoff/SKILL.md) | Sends a plan from `docs/plans/` to a fresh agterm session on Claude or Codex. Explicit-only: `/agterm:handoff [plan-file]`. |
| [`spawn-session`](plugins/agterm/skills/spawn-session/SKILL.md) | Sends an arbitrary task to a fresh agterm session on Claude or Codex. Also triggers from natural language ("spawn a new session for this"). |
| [`sidebar-panel`](plugins/agterm/skills/sidebar-panel/SKILL.md) | Docks a panel at the bottom of the sidebar in every open window: an inbox of pushed branches with their CI state, above the usage limits. See [Sidebar panel](#sidebar-panel). Explicit-only: `/agterm:sidebar-panel`, so its description costs no context. |
| [`tasks`](plugins/agterm/skills/tasks/SKILL.md) | Sets up and opens TaskHub, a list of all your tasks in a sidebar row of its own, with a shortcut. A button on a task starts Claude or Codex on it, and you answer its questions right there. See [TaskHub](#taskhub). Explicit-only: `/agterm:tasks`. |
| [`add-task`](plugins/agterm/skills/add-task/SKILL.md) | Adds a task to TaskHub without starting it. Triggers on "add this to TaskHub", "put this on my list", "add a task for this" and similar. |
| [`mailbox-chat`](plugins/agterm/skills/mailbox-chat/SKILL.md) | A live back-and-forth with the agent in the other pane of the split, usually Codex, through agterm's pane mailboxes. Triggers on "ask codex …", "discuss this with codex", "get a second opinion from codex", "chat with claude" and similar. With no Codex beside it, Claude opens the split and starts one. `/planning:review-plan` uses it to have Codex review a plan. See [Mailbox chat](#mailbox-chat) for the one-time setup. |

`handoff` and `spawn-session` open the new session as an agterm companion of the calling session (`agtermctl session new --parent`), so it sits indented under its parent in the sidebar with a purple icon. Claude hand-off sessions start in auto mode, or accept-edits when an org setting turns auto mode off. Hand-off sessions are flagged (`agtermctl session flag on`) so in-flight work shows up in agterm's flagged view.

A Claude session started by `handoff` or `spawn-session` knows which session started it: its prompt ends with a plain "Spawned from Claude session <name>." line (the name comes from `ListAgents`). The line carries no instruction, so the new session messages the parent only when you tell it to. Codex sessions don't get the footer.

A PreToolUse hook ([`approve-overlay`](plugins/agterm/scripts/approve-overlay.sh)) approves the `webrev`, `overlay`, `spawn-session`, `sidebar-panel` and `tasks` skills' own script calls, so they work in auto mode with no permission rule in settings. The hook approves only a single plain call of the plugin's `webrev.py` with `review`, `wait`, `result` or `reply`, of its `overlay.sh` with `html` or `url`, or of its `limits-panel.py` with `setup`, and stays silent for anything else. It also approves exactly `taskhub setup` and `taskhub open`; your `PATH` decides which `taskhub` that is. The same goes for an agent's reports, `taskhub stage <name>`, `taskhub plan <number>`, `taskhub need` and `taskhub finish`, but only with their text in one quoted heredoc and nothing after it. In Codex, it approves these commands when Codex asks for permission. `taskhub add <folder>` is approved in the same form, with one folder that holds no shell expansion. It also approves `agterm-spawn.sh` and `codex-spawn.sh` called with three or four double-quoted arguments that hold no shell metacharacters. The fourth argument may only be empty or `--model <name>`, because the script types it into the new session's shell. A saved "don't ask again" rule can't do this: the script path holds the plugin version. The handoff scripts still ask, because they start a session that edits without asking. `overlay.sh` only ever runs `agtermctl session overlay open` against `$AGTERM_SESSION_ID`, and fails with a clear message outside agterm or when an overlay is already open. It can't run arbitrary programs; use agterm's own `agterm` skill for that.

In a session that TaskHub started, more hook lines ([`taskhub-turn`](plugins/agterm/scripts/taskhub-turn.sh)) hand Claude's turns, tool calls and permission prompts to `taskhub`. A `PermissionRequest` hook waits there for your click in TaskHub. It answers nothing by itself, and in any other session these lines do nothing.

A second hook ([`git-info`](plugins/agterm/scripts/git-info.sh)) keeps a line under the session's sidebar row while Claude runs. It updates when Claude starts, after each shell command, and when a turn ends:

- `TASK-123`: the ticket key from the branch (`feat/TASK-123-add-something`). Without one, the branch name cut to 20 characters, or the commit on a detached HEAD.
- `↑2` (mint) and `↓4` (purple): commits ahead of and behind the upstream, as of the last fetch.

A count shows only when it is above zero. The line goes away when Claude exits or works outside git. **Settings ▸ Interface ▸ Session info** hides it. Needs agterm 0.40.0+ and `jq`. Adapted from agterm's [claude-git-info](https://github.com/umputun/agterm/tree/master/cookbook/claude-git-info) recipe (MIT, Umputun).

#### Sidebar panel

`/agterm:sidebar-panel` docks a panel at the bottom of the sidebar, with an inbox of pushed branches above the usage limits:

```
INBOX
 ◔  web         TASK-123-add-a-but…  now
 ◔  claude-dlc  #69 Add an inbox p…   1m
 ✗  api-server  #412 Retry failed …   5m
 ✓  api-server  #409 Drop the old …   3h
 ──────────────────────────────────────
 LIMITS                  7d   5h  resets
 work      ▓▓▓▓▓▓░░|░   74%  31%   2d15h
```

The inbox answers "which session do I go back to?" after a push. Each branch Claude pushes gets one line, and it stays until you remove it.

- **Mark:** a dashed ring waits for CI, and the ring fills as jobs finish. ✓ is green CI and ✗ is red. A dash means the commit has no CI, and a clock means CI still ran after an hour. A merged PR shows the merge sign, and a closed one a crossed ring.
- **Name:** the repo, then the PR's number and title, or the branch until a PR exists. Hover it for the full branch, the job counts and the failed jobs.
- **Click:** the PR or branch text opens GitHub. The rest of the line selects the session that pushed, in any window. If that session is closed, only the link works.
- **Done:** hover a line and click its ✓. Nothing else removes a line, not even a merge, because a deploy may still need a check.
- **Order:** the newest change is on top. A push, a PR that opens, merges or closes, the first failed job and the end of CI count as changes.

```
Claude runs git push / gh pr create
   ├─ inbox.py hook ───────▶ adds or updates the line
   └─ inbox.py watch-hook ─▶ polls GitHub every 15 s
                               ├─ green, no CI, or an hour passed ─▶ ends quietly
                               └─ a job failed ─▶ wakes the session; Claude proposes a fix and waits for you

agterm "status" and "app.launched" events ─▶ inbox.py refresh ─▶ merges, re-runs, items nobody watches
```

A watcher that ends with its session is replaced by a detached one, which updates the line but wakes nobody. While the panel is set up, a PreToolUse hook (`inbox.py guard`) denies `gh run watch` and `gh pr checks --watch`, because the inbox already watches. Plain `gh pr checks` still runs.

The inbox reads GitHub through [`gh`](https://cli.github.com), with your login: each poll asks for the commit's checks and the branch's PR. It writes nothing there. It covers pushes Claude makes in an agterm session to `github.com`. It doesn't see a push from your own terminal or from Codex, or a PR from a fork.

##### Limits panel

The lower part shows usage for every Claude account and Codex on the machine. The bar covers the week from reset to reset, split into 7 days.

- **Rows:** one per Claude config dir, named after it (`~/.claude` → `claude`, `~/.claude-work` → `claude-work`), plus `codex`. A machine shows only the rows it has.
- **Pace:** the days start at the weekly reset. A fill that runs past the now marker means you spend faster than the week allows.
- **Colors:** the bar turns yellow at 70% and red at 90%. A row with no report for an hour turns dim; hover it for the time of the last report.

```
Claude status line ──▶ claude-<label>.json ─┐
Codex session logs ─────────────────────────┼─▶ limits.js ─▶ panel page
agterm "status" event ─▶ hooks.conf ─▶ limits-panel.py collect
```

The files live in `${XDG_STATE_HOME:-~/.local/state}/claude-dlc/limits-panel/`. Claude numbers come from the [statusline](#statusline) plugin, which writes them only once this folder exists. Codex numbers come from the newest log in `~/.codex/sessions/`. The inbox keeps one file per line in `inbox/` there; delete that folder to turn the inbox and its hooks off.

Setup adds these lines, and a rerun changes nothing that is already right. The paths start with `~`, and a conf file that is a link stays one, so you can share both files between machines:

- `hooks.conf`: `on status … limits-panel.py collect`, `on status … inbox.py refresh` and `on app.launched … inbox.py refresh --now`. Delete a line to stop that refresh.
- `keymap.conf`: the `Inbox Done` command, with no shortcut. A panel page can't write files, so the ✓ runs this command.

Close the panel from its header. Run the skill again to add the panel to new windows or resize it to the current rows.

On a machine with only Codex, run `python3 plugins/agterm/scripts/limits-panel.py setup` from a checkout of this repo, or the command the skill gives inside Codex. Needs agterm 0.48+.

#### TaskHub

TaskHub is a list of everything you have to do, whether an agent works on it or not. It is a program of its own, `taskhub`, because a plugin install only copies files. Install it first; it needs Go and no C compiler:

```
go install github.com/parMaster/claude-dlc/taskhub@latest
```

The same command updates it. Update the agterm plugin at the same time, because its hook approves the commands that agents report with. In a checkout, `make install` in [`taskhub/`](taskhub) installs what is there.

`/agterm:tasks` sets it up. After that, Cmd-Shift-K opens TaskHub from any session or window, and goes back when pressed on TaskHub:

```
┌ New task, Enter to save. @project or @~/folder …      @web ┐
└────────────────────────────────────────────────────────────┘
6 open   2 needs me   1 waiting   2 done               TaskHub

support 1
 ○ #47  Answer the customer about the export    needs me    4m
web 2
 ○ #45  Button overlaps the footer on small …              50m
 ◌ #43  New logo files from design               waiting    5h
```

- **Add a task:** type one line and press Enter. `@name` anywhere in it picks the project. Without one, the task goes to the project shown at the right, which is the one of the newest task.
- **Or name a folder:** `@~/src/api Fix the export` puts the task into the project of that folder.
- **Finish it:** click the circle. Click it again under "done" to reopen the task.
- **Click a task** to set its state (left, needs me, waiting, done) and to add notes. Cmd-Enter saves a note. Addresses that start with `https://` become links.
- **Half-written text is kept,** also when the page or agterm closes.

**Start** on a task runs Claude on it, in a background session in the project's folder. The session goes into the agterm workspace that is named after the project; a missing one is created. Claude gets the title and all notes, and runs with your own permission mode.

```
○ #46  Security alert: bump the yaml parser              [Open]   6m
       implementing  step 2 of 3  Changing the three callers of the …
○ #44  Rate limit returns 500 instead of 429   needs me  [Open]  12m
       The fix changes the error body too. Should old clients keep …
○ #43  Export drops the last column            needs me  [Open]   2m
       stopped without a report  I changed the handler. The tests …
```

- **The first start in a project asks for its folder,** and suggests the folders of open sessions.
- **A folder leads to its project.** Open a task and press "change" or "set" to give it a folder. Only that task moves. The folder of a project is the root of its repo, so any folder inside the repo works too.
- **A folder without a project gets one,** named after the root of its repo. If another folder has that name already, the parent folder's name goes in front, like `work-api`. A name you chose with `@name` stays when its first start asks for the folder.
- **"general" holds the tasks without a project,** and never has a folder. Such a task moves to the project of the folder you give it.
- **The row shows what Claude last reported,** and how long ago. It turns orange when Claude asks something. The opened task shows the question with its answers.
- **Answer on the task.** A click on an offered answer sends it at once. Or write your own text under "Write to Claude" and press Cmd-Enter. That field is there whenever Claude can be reached, also while it works and when it is finished.
- **Claude gets the text within seconds when it waits for you,** and after its current tool calls when it works. It counts as your own words, but it approves nothing.
- **Permission prompts show on the task,** with the whole command or file content, and the row turns orange. Press "Allow once", "Always allow" or "Refuse", and write a reason or another instruction with "Refuse" if you like. "Always allow" names its rule and where it is saved. Characters that would be invisible are shown by their number, like `⟨U+202E⟩`.
- **The dialog in the session works too.** After a "yes" there, the card stays until the command has finished. "Refuse" lets Claude go on with something else, while "No" in the session stops the turn. A prompt of a background subagent shows only in TaskHub, until you press "Open the session" on it.
- **Some prompts are answered in the session only:** questions and plans in a dialog, network access from the sandbox, and an input of more than 200,000 characters. The task says that Claude waits there.
- **A review waits on the task too.** When Claude opens a page with [`webrev`](plugins/agterm/skills/webrev/README.md), "Review" shows it in a row beside TaskHub. After Submit you are back in TaskHub. Closing the page only puts the review off, and "Cancel the review" ends it.
- **An answer to an old question never lands on a new one.** The text comes back with the reason when Claude has asked something new, went on without the answer, is gone, or its conversation was cleared. You can then send it again, keep it as a note, or drop it.
- **After Esc,** only a text you write later wakes Claude. An older one waits for the next turn.
- **Open shows the session.** You can answer there too. When the session is closed, the button turns back into Start.
- **When Claude is finished,** the task moves to "done" and keeps the result.
- **Close a session you no longer need.** Open the done task and press "Close the session". Claude ends with it, and the task stays. Undo in agterm (Cmd-Z) brings the session back for a moment, unless agterm's settings turn undo off. A session with companions has to be closed in agterm, because they would close too.
- **The opened task lists the steps,** if Claude reported some, and marks the ones that are done.
- **Silence turns the row orange too.** The row says why: Claude ended its turn without a report, hit an error or a usage limit, was interrupted with Esc, lost the task because its conversation was cleared, or is gone because its session closed. The opened task shows Claude's last message. Your next prompt in the session clears it, and so does the next report.
- **Work in the background is not silence.** While a command still runs after the turn, the row names that command.

**Codex can work on a task too.** Open the task and press "Start Codex"; "Start" on the row is always Claude. Codex needs the agterm plugin as well, in the same version, and keeps its own copy of it. Two pickers beside the button choose the model and the thinking level. They begin at your Codex settings, and a choice counts for that one task. Without a list of models from Codex there are no pickers, and "Start Codex" still works.

```
[Start Claude]  [Start Codex]  [GPT-6.1 Terra (default) ⌄]  [medium (default) ⌄]
```

A Codex task reports, asks and takes your texts like one of Claude. These things differ:

- **A permission prompt shows in TaskHub only.** The session shows just that a hook runs. "Open the session" on the task gives the prompt back, and the dialog then appears there. Without a running TaskHub it appears there by itself.
- **There is no "Always allow",** because Codex takes no rule from a hook. Use the dialog in the session for that.
- **With automatic review in Codex,** TaskHub still asks you first. Codex doesn't tell a hook which requests it would review itself.
- **After Esc,** a text from TaskHub waits until your next prompt in the session.
- **A background command doesn't count as work after the turn,** because Codex doesn't go on when it ends.
- **"Codex has not begun"** means that no sign came within about 20 seconds. Codex may ask something in its session, or the plugin is missing there.

TaskHub starts Codex with these flags, for that one session only:

- `--dangerously-bypass-hook-trust`: an update of a plugin doesn't stop the task with a question about hooks. The price is that every enabled hook runs without your review and outside the sandbox. That includes hooks of other plugins and of the repo's own `.codex` folder, so start Codex only in folders that you trust.
- `--ask-for-approval on-request`: Codex asks when it needs more than its sandbox allows, whatever your settings say. Without it, Codex refuses that by itself in a folder it doesn't know, and no report gets through.
- `--no-daemon`: its reports land on its own task.

Your texts stay in the store of TaskHub. The plugin's hooks fetch them with `taskhub deliver`. Only a ring without the text wakes the agent, through the pane's [mailbox](#mailbox-chat) for Claude and through `codex queue` for Codex:

```
page ──▶ store ◀── taskhub deliver ◀── hook, when the agent waits or after its tool calls
  └────▶ ring ──▶ pane mailbox or codex queue ──▶ wakes an agent that waits
```

The agent reports with these commands, which work only in a session that TaskHub started:

| Command | State of the task |
|---|---|
| `taskhub stage <name>`: analyzing, planning, implementing, reviewing, finalizing | left |
| `taskhub stage waiting`: something outside holds it up | waiting |
| `taskhub need`: a question. Lines at its end that start with `- ` are answers, and `* ` marks the recommended one | needs me |
| `taskhub plan <number>`: all steps, one per line, and the number of the one it is at | left |
| `taskhub finish`: the result. It is refused while steps after the current one are open | done |

The text goes in through a quoted heredoc:

```
taskhub need <<'REPORT'
Should old clients keep the old body?
* Keep it and add the new field
- Switch everyone to the new body
REPORT
```

A report approves nothing: a push or a merge still asks you as usual.

Say "add this to TaskHub" or "put this on my list" in any Claude session, also one that TaskHub didn't start. The [`add-task`](plugins/agterm/skills/add-task/SKILL.md) skill then runs this:

```
taskhub add "/Users/me/src/api" <<'TASK'
Rate limit returns 500 instead of 429
Seen while testing the export.
The handler drops the error type.
TASK
```

The first line is the title, and everything below it becomes a note. The folder leads to the project, as above, and `.` is the folder the session is in. The task is only added; you decide when to start it. The line you are typing on the page stays, and so does the project it goes to.

The plugin's hook [`taskhub-turn`](plugins/agterm/scripts/taskhub-turn.sh) tells `taskhub` when a turn begins or ends, and does nothing in other sessions. The server itself looks every few seconds whether Claude's process is still there.

```
shortcut ─▶ taskhub open ──▶ starts the server if needed ─▶ shows the row
                                                             │
page in the row ◀── HTTP on 127.0.0.1, with a secret ──▶ server ─▶ tasks.db
```

The tasks live in `${XDG_STATE_HOME:-~/.local/state}/claude-dlc/tasks/tasks.db`, a SQLite file that only you can read. A small local server reads and writes it. The shortcut and agterm's launch start the server, so nothing is installed in macOS. After an update of `taskhub`, the next press replaces the running server. It listens on 127.0.0.1 only, unless you open TaskHub [on a tablet](#taskhub-on-a-tablet). Each start makes a new secret, and a request without it gets no data, so other web pages can't reach your tasks.

If the page says "Not connected, press the shortcut", the server is gone. One press starts it again and opens a new row. A row with text that could not be saved stays open next to it, so you can copy the text. After a reboot, agterm may show a connection error in the row for about a second, until the server runs again.

Setup adds two lines, and a rerun changes nothing that is already right:

- `hooks.conf`: `on app.launched … taskhub launched`. It reconnects TaskHub after agterm starts.
- `keymap.conf`: the `TaskHub` command with `cmd+shift+k`. If that shortcut is taken, the command is added without one. A shortcut you change or remove stays that way. A line from before 0.8.1 is called `Tasks`; setup renames it.

To remove TaskHub, delete both lines and close its row. The server runs until you log out or run `pkill -f "taskhub serve"`. Deleting the folder deletes your tasks. Needs agterm 0.50+.

Both lines hold the full path of `taskhub`, because agterm has a `PATH` of its own. If you move the binary, run `/agterm:tasks` again.

To try a change to `taskhub`, run `make try` in `taskhub/` from an agterm session. It builds the checkout and opens it as "TaskHub (test build)" next to your real one. The test build has a store, a server and a row of its own, in `${XDG_STATE_HOME:-~/.local/state}/claude-dlc/tasks-try/`. Sessions it starts report to that store, and load the agterm plugin of the checkout. Delete that folder to start over. The variable `TASKHUB_DATA` is what names another store folder; `taskhub setup` refuses to run with it.

##### TaskHub on a tablet

A tablet can use TaskHub in its browser, over a VPN in which this Mac has a fixed address. It is off by default:

1. Connect the VPN on the Mac. A VPN that runs only on the router is not enough.
2. Press "Devices" at the top of TaskHub, then "Switch on". The address of TaskHub appears.
3. Press "Pair a device", open the address on the tablet, and type the code. It works once, for 5 minutes.

You can add and start tasks there, close the sessions of done tasks, answer questions and permission prompts, and review documents. What needs agterm on the screen stays on the Mac: opening a session, question dialogs, and prompts that are too long to show. The Mac has to be awake, with the VPN connected and the server of TaskHub running.

- **Whoever holds a paired device can start agents and approve commands.** "Remove" in the panel shuts a device out at once. A device that isn't paired gets an empty page.
- **The page is plain http inside the VPN.** Whoever runs the VPN server could read along.
- **Only addresses of a VPN tunnel are offered,** never one of the local network. While the VPN is down, TaskHub listens on 127.0.0.1 only.
- **The colors are those of agterm on the Mac.** TaskHub in agterm passes them on, so open it there once. Until then the tablet shows a neutral gray.
- **The address stays the same,** so a bookmark works. The key of the device is in its browser; if the browser deletes it, pair the device again.

#### Mailbox chat

Each agent sends with `mailbox-chat.py say`. A hook on the other side turns the mail into a new turn, so nothing is typed into either prompt.

```
Claude pane ── say ──► agterm mailbox ──► on message hook ──► codex queue ──► Codex turn
Claude turn ◄── asyncRewake hook ◄── agterm mailbox ◄── say ── Codex pane
```

The plugin works in both agents, because Codex installs plugins from this marketplace too (`[plugins."agterm@parmaster-claude-dlc"]` in `~/.codex/config.toml`). The skill holds the steps for both sides, and `hooks/hooks.json` carries both receivers. Each receiver does nothing in the other agent.

One-time setup:

1. Install `agterm` from this marketplace in Claude and in Codex.
2. Run `claude --init-only` once. The setup hook ([`setup.sh`](plugins/agterm/scripts/setup.sh)) adds only what is missing:
   - a `~/.local/bin/mailbox-chat.py` link to the marketplace copy, so Codex can call it by name (`~/.local/bin` must be on `PATH`)
   - a rule in `~/.codex/rules/default.rules` that runs `mailbox-chat.py say --file` outside Codex's sandbox, which blocks agterm's socket
   - an `on message … agterm-hook` line in agterm's `hooks.conf`, which hands mail to Codex, then `agtermctl hooks reload`
3. In Codex, open `/hooks` and trust the agterm plugin hooks. Codex asks again whenever `hooks.json` changes.

Claude starts Codex as `codex --no-daemon "Answer with the single word READY."`. The first prompt matters, because Codex can take mail only after its first prompt runs. If you start Codex yourself, use the same line. Claude then waits for it with one `mailbox-chat.py status --wait-codex` call, which returns as soon as Codex registers.

The PreToolUse hook also approves Claude's `mailbox-chat.py status` and `status --wait-codex`, and `say --stdin` fed by one quoted heredoc. It approves nothing else from that script.

Limits: unread mail is lost when agterm quits or the pane closes. After `/clear` in Codex, give it a prompt before the chat goes on. Needs agterm 0.40.0+, Codex with `codex queue`, and `python3` 3.9+. Adapted from agterm's [two-agent-mailbox-chat](https://github.com/umputun/agterm/tree/master/cookbook/two-agent-mailbox-chat) recipe (MIT, Umputun).

#### Optional agterm key commands

Four custom commands for agterm's `~/.config/agterm/keymap.conf`. Three open an overlay straight from a key, without going through Claude; one starts `annotate` from the palette. Paste the ones you want, change the chords to taste, then run `agtermctl keymap reload`. Each is a single line.

**Backlog Dashboard** builds the `planning` plugin's backlog dashboard for the session's repo and opens it. It needs the `planning` plugin from this marketplace, `git` and `jq`. In a folder with no backlog it shows the reason as a short message.

```
command "Backlog Dashboard" cmd+shift+b cd "$AGT_SESSION_PWD" && f=$(bash ~/.claude/plugins/marketplaces/parmaster-claude-dlc/plugins/planning/scripts/backlog-dashboard.sh 2>&1) && { agtermctl session overlay open --html "$f" --cwd "$(dirname "$f")" --navigation --js --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"; exit; }; agtermctl session hud "${f:-Backlog Dashboard failed}" --hide-after 4 --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"
```

**Glow Selection** opens the selected file path in `glow`. With nothing selected it uses the clipboard.

```
command "Glow Selection" cmd+shift+g f=$AGT_SELECTION; [ -n "$f" ] || f=$(pbpaste); f=$(printf %s "$f" | head -1 | sed 's/^[[:space:]`]*//; s/[[:space:]`]*$//' | cut -c1-200); cd "$AGT_SESSION_PWD" && [ -f "$f" ] && { agtermctl session overlay open "zsh -lc 'glow -p \"\$1\"' glow $(printf %q "$f")" --cwd "$AGT_SESSION_PWD" --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"; exit; }; agtermctl session hud "Glow Selection: no such file: $f" --hide-after 4 --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"
```

**Webrev Selection** opens the selected file path in the `webrev` page, without Claude. With nothing selected it uses the clipboard. No agent reads the notes, so when you submit any, they go to the clipboard to paste into a session. It needs the `agterm` plugin from this marketplace. The `PATH` puts Homebrew first because agterm's GUI `PATH` finds macOS's older `/usr/bin/python3` (3.9) first. Claude Code's `env` doesn't reach key commands, and neither does `~/.zshrc`. The command runs webrev through `zsh -c`, which reads `~/.zshenv`, so to use your own page colors there, export `WEBREV_BACKGROUND` and `WEBREV_FOREGROUND` (`#rrggbb`) in `~/.zshenv`.

```
command "Webrev Selection" cmd+shift+w f=$AGT_SELECTION; [ -n "$f" ] || f=$(pbpaste); f=$(printf %s "$f" | head -1 | sed 's/^[[:space:]`(]*//; s/[[:space:]`.,;:!?)]*$//' | cut -c1-200); case $f in "~/"*) f=$HOME/${f#"~/"};; esac; cd "$AGT_SESSION_PWD" && [ -f "$f" ] && { n=$(AGTERM_SESSION_ID="$AGT_SESSION_ID" AGTERM_SOCKET="$AGT_SOCKET" /bin/zsh -c 'PATH="/opt/homebrew/bin:/usr/local/bin:$PATH" exec python3 "$0" review "$1"' ~/.claude/plugins/marketplaces/parmaster-claude-dlc/plugins/agterm/scripts/webrev.py "$f" 2>/dev/null); rc=$?; [ $rc = 1 ] && agtermctl session hud "Webrev failed; run webrev.py review in a shell to see why" --hide-after 6 --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"; [ $rc = 0 ] && [ -n "$n" ] && printf %s "$n" | pbcopy && agtermctl session hud "Webrev: notes copied to the clipboard" --hide-after 4 --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"; exit; }; agtermctl session hud "Webrev Selection: no such file: $f" --hide-after 4 --target "$AGT_SESSION_ID" --socket "$AGT_SOCKET"
```

**Annotate last reply** types `/agterm:annotate` and Return into the pane you run it from, so Claude opens its last reply for annotation. It has no chord, so it shows only in the palette (`ctrl+shift+o`). Run it while Claude is idle; mid-turn, the command waits in the queue for the next turn.

```
command "Annotate last reply" printf '/agterm:annotate\n' | agtermctl session type --stdin --target "$AGT_SESSION_ID" --pane "$AGT_PANE" --socket "$AGT_SOCKET"
```

---

### [global-rules](plugins/global-rules)

Shared global `CLAUDE.md` rules, synced across machines.

```
/plugin install global-rules@parmaster-claude-dlc
```

Run `claude --init-only` once after install. The setup hook is additive and idempotent, and never overrides values you've set. It:

- adds an `@import` line to `~/.claude/CLAUDE.md` pointing at the plugin's rules
- sets `CLAUDE_AFK_TIMEOUT_MS` to 24h so `AskUserQuestion` dialogs don't auto-submit after 60s
- denies `EnterPlanMode`, because plans go through `/planning:plan` into `docs/plans/`
- denies `ScheduleWakeup` (a bare `/loop` with no interval then runs once; `/loop <interval>` still works)
- sets `bashOutputMaxChars: 4000` so large Bash output is saved to a file and previewed instead of flooding context
- replaces the spinner's whimsical verbs ("Kerfuffling…") with `Thinking` / `Processing` / `Working`
- sets `attribution` to `{"commit": "", "pr": "", "sessionUrl": false}` so Claude Code doesn't add a Co-Authored-By trailer, PR attribution line or claude.ai session link
- sets `preferredNotifChannel: "notifications_disabled"` so the 60s idle "waiting for input" ping doesn't mark a quiet session as unread
- turns off unused claude.ai-synced skills in `skillOverrides` (`docs`, `docx`, `pdf`, `pptx`, `xlsx`, `google-workspace`, `import-memory`, `morning`, `built-in-browser`, `computer-use`, `deep-research`). They stay on in the claude.ai app, and a skill you set back to `"on"` stays on
- sets `autoMemoryEnabled: false` so Claude stops offering to save things to memory and never saves on its own

The rules cover plan-first workflow, git hygiene, tests and lint before commit, short and readable replies (with rules borrowed from ASD-STE100, Simplified Technical English), and Atlassian MCP discipline.

| Hook | Effect |
|------|--------|
| [`block-root-find`](plugins/global-rules/scripts/block-root-find.sh) | Denies `find` rooted at `/` or at a home dir (`~`, `$HOME`, `/Users/<name>`). Scope the search to a project directory. |
| [`block-coauthor`](plugins/global-rules/scripts/block-coauthor.sh) | Denies `git commit` / `gh pr create` / `gh pr edit` with a `Co-Authored-By` line or a claude.ai session link (`Claude-Session:` trailer). |
| [`block-comment-refs`](plugins/global-rules/scripts/block-comment-refs.sh) | Denies Edit/Write when a *new* comment line in a code file points somewhere instead of explaining: a ticket ID, a Jira/Confluence/PR link, a commit SHA, a slice marker, or a path to a `docs/plans`/`docs/specs` doc. Standard names (UTF-8, SHA-256, RFC-7231…), Markdown and existing comments pass. |
| [`style-reminder`](plugins/global-rules/scripts/style-reminder.sh) | Adds a short reminder of the reply rules to every prompt: answer first, one idea per sentence, no noun stacks, keep the small words. Rules loaded at session start fade as the context grows; this keeps them near the end. About 60 tokens a prompt. Measured results are in [`tools/readability.md`](tools/readability.md). |

---

### [strict-bash](plugins/strict-bash)

Keeps Claude's Bash calls small and readable. It does four things:

- **One command per call.** With auto mode off, every Bash call that isn't on the allowlist asks for permission. Claude often glues several commands into one call, and no allow rule can match that. `block-chained` makes Claude send one command per call, so your allow rules match. It does nothing in auto mode.
- **Quoted paths.** `block-escaped-space` makes Claude put the path in double quotes, because a backslash-escaped space, like `Application\ Support`, always asks for permission.
- **Edits as diffs.** Claude sometimes edits files through a python heredoc or `sed -i`. To approve that, you have to decode a script to find the one line it changes. `block-inline-edit` sends Claude to the Edit tool instead, so you see a diff. It runs in every mode, auto mode too, so the transcript shows readable diffs.
- **Short temp paths.** Claude Code tells Claude to save temp output in a session scratchpad, like `/private/tmp/claude-501/-Users-me-repo/<session-id>/scratchpad/e2e.out`. That path is wider than the screen. `session-start` sends Claude to `tmp/` at the repo root instead, so you read `make test > tmp/e2e.out 2>&1`. `block-scratchpad` catches a drift back. Setup adds `tmp/` to your global gitignore. Claude is told never to mention `tmp/` or offer to delete it.

```
/plugin install strict-bash@parmaster-claude-dlc
```

Run `claude --init-only` once after install. The setup hook adds `head`, `tail`, `grep`, `wc`, `sort`, `uniq` and `jq` to `permissions.allow` in `~/.claude/settings.json`. It only adds what's missing and never touches your other rules. It never adds `xargs`, `sh` or `bash`: anything piped into those can run any command. Setup also appends `tmp/` to your global gitignore: the file `core.excludesFile` names, else `~/.config/git/ignore`. It adds the line once and never rewrites the file.

| Hook | Effect |
|------|--------|
| [`block-chained`](plugins/strict-bash/scripts/block-chained.sh) | Denies a Bash call that chains commands: `&&`, `\|\|`, `;`, a background `&`, a newline between commands, `$(...)`, backticks, `<(...)`, loops and `if`/`case` blocks, `( ... )` / `{ ... }` groups. The denial tells Claude to run each command as its own call. |
| [`block-inline-edit`](plugins/strict-bash/scripts/block-inline-edit.sh) | Denies file edits through an inline python/node/ruby script or `sed -i`, and points to the Edit tool instead. Also denies every perl command, whatever it does. Commands that only name perl, like `grep perl f`, pass. |
| [`block-escaped-space`](plugins/strict-bash/scripts/block-escaped-space.sh) | Denies a Bash call with a backslash-escaped space or tab outside quotes, and tells Claude to double-quote the path. Backslashes inside quotes pass. |
| [`block-scratchpad`](plugins/strict-bash/scripts/block-scratchpad.sh) | Denies a Bash call that names the session scratchpad (`/tmp/claude-<uid>/...` or `/private/tmp/claude-<uid>/...`), and tells Claude to use `tmp/<name>` at the repo root. Runs in every mode. |
| [`block-cwd-flag`](plugins/strict-bash/scripts/block-cwd-flag.sh) | Denies `git`, `make` or `go` with `-C <dir>` when the dir is the one the command already runs in, like `git -C /repo fetch` from `/repo`. Allow rules don't match the `-C` form, so the call would ask. The denial tells Claude to drop `-C`. For `git`, the current repo's toplevel counts as the same dir. A `-C` to any other dir passes. |
| [`session-start`](plugins/strict-bash/scripts/session-start.sh) | Tells Claude the one-command-per-call rule when a session starts, resumes or is compacted, so it doesn't learn it from a denial, and to write paths out literally: a command with `$VAR` in it, like `$TMPDIR/x.log`, always prompts. It also says to double-quote a path with spaces. Also sets `NO_COLOR=1` for Bash commands only (your terminal and Claude's own UI keep their colors), so Claude doesn't pipe output through `sed` to strip color codes. `sed` stays off the allowlist because it can write files. It tells Claude to save temp files in `tmp/` at the repo root instead of the scratchpad, and creates that `tmp/` when the session starts inside a git repo. If git doesn't ignore `tmp/` there yet, it adds `tmp/` to that clone's `.git/info/exclude`. It also tells Claude never to mention `tmp/`, list it as untracked, or offer to clean it up. |

Pipes stay allowed. Claude Code checks each side of a pipe against your allow rules, so `make test 2>&1 | tail -5` runs without a prompt once `make test` is allowed. Operators inside quotes or heredoc bodies are just text and pass. So does the `"$(cat <<'EOF' ... EOF)"` form Claude uses for multi-line commit messages. `block-chained` does nothing when the session is in `bypassPermissions` or auto mode.

---

### [no-worktrees](plugins/no-worktrees)

Stops Claude from creating git worktrees. All work stays in the checkout you have open. Install it if a worktree only costs you:

- You never run two writing sessions in one repo, so you don't need the isolation.
- A worktree is a different folder, so the edits don't show in your open editor window.
- Your allow rules for the repo don't match the new folder, so with auto mode off every command prompts.

```
/plugin install no-worktrees@parmaster-claude-dlc
```

| Hook | Effect |
|------|--------|
| [`block-worktree-create`](plugins/no-worktrees/scripts/block-worktree-create.sh) | Fails a worktree that Claude Code creates inside a session, such as for a subagent with `isolation: "worktree"`. Claude sees the reason and carries on in the checkout. |
| [`block-worktree-tools`](plugins/no-worktrees/scripts/block-worktree-tools.sh) | Denies the `EnterWorktree` tool and a Bash `git worktree add`, with or without global options such as `-C <dir>`. `git worktree list`, `remove` and `prune` stay allowed, so you can still clean up an old worktree. A mention inside quotes, like a commit message or a grep pattern, passes. |

The block runs in every permission mode. It covers what Claude does inside a session. Starting one with `claude --worktree` still works, because a plugin's hook does not fire for that flag. To allow worktrees again, disable the plugin in `/plugin` and run `/reload-plugins`.

---

## Local development

```
claude --plugin-dir plugins/<name>   # load a plugin straight from the working tree
/reload-plugins                      # pick up edits without restarting
```

To test the marketplace catalog itself, edit `.claude-plugin/marketplace.json` and re-run `/plugin marketplace add parmaster/claude-dlc`.
