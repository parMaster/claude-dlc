# taskhub: Codex works on a task

**Goal:** the user starts Codex on a task, follows its reports, and answers it from TaskHub, as with Claude.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and this session's context is mostly test output. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

TaskHub can only start Claude. A task for Codex still needs a session that the user opens and watches. After this change a task can go to Codex instead. It reports with the same commands, turns orange when it needs the user, and takes answers from the page. An answer to an old question never reaches it.

```
page ── text ──▶ server ──▶ store: "on its way" ◀──────── takes the text, once ───────┐
                   │                                                                  │
                   └── codex queue: a ring, no text ──▶ Codex is idle: a prompt ──▶ hook on that prompt
                                                        Codex works: after a tool ─▶ hook after the tool
                                                                                      │
                                                 all checks hold: Codex gets the text │ else: it came back,
                                                                                      │ and the ring is blocked
```

## What the tests showed

Tried live on Codex 0.179.0 with a test build and a store of its own.

| Question | Answer |
|---|---|
| Which events fire? | `Stop` at the end of a turn, `Interrupt` after Esc, `PermissionRequest` before a prompt, and `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse` |
| Can a report write to the store? | Not from the sandbox: "operation not permitted". It works outside the sandbox, which needs an approval |
| Do commands see `AGTERM_*`? | Yes with `--no-daemon`. Through Codex's shared background server they saw the values of **another** session |

A whole task then ran in the test build: a stage, a question, the answer "blue" through a ring, and `finish`. None of its reports asked the user. A small test hook stood in for the plugin there: it approved the reports, handed over the answer, and blocked a ring that was marked as stale.

## What the user sees

```
○ #46  Bump the yaml parser                                        [Start]
   opened:  [Start Claude]  [Start Codex]

○ #47  Rename the export flag                          needs me    [Open]  1m
       Codex has not begun. Open its session: it may ask you something there.
```

```
○ #48  Update the changelog script                     needs me    [Open]  now
   ┌ Codex asks for permission, now ──────────────────────────────┐
   │ Run a command: May I fetch the newest tags?                  │
   │   git fetch --tags                                           │
   │ [Allow once]  [Refuse]                                       │
   │ [ Say why, or what to do instead …                         ] │
   │ The session shows this prompt only after "Open the session". │
   └──────────────────────────────────────────────────────────────┘
```

Everything else looks as for Claude, with "Codex asks" and "Write to Codex".

## Decisions

**For the user to check**

- **"Start" on the row stays Claude. The opened task offers both.** Remembering the last agent was dropped, because one click could then start the wrong one.
- **Codex's permission prompts are answered in TaskHub.** The user chose this after the tests; the WBS had left it out. The card offers "Allow once" and "Refuse", with a text. "Always allow" stays in the session, because Codex takes no rule from a hook.
- **While a prompt waits in TaskHub, the Codex session shows no dialog,** only "Running hooks". "Open the session" on the task gives the prompt back, and the dialog then appears there. A user who goes to the session another way sees nothing to answer.
- **After Esc, a text waits until the user's next prompt in that session.** Codex holds queued messages after an interruption, unlike Claude in TaskHub. The page says so on the waiting text.
- **TaskHub starts Codex with `--dangerously-bypass-hook-trust`,** so a plugin update doesn't stop a task with a question about hooks. The flag counts for that one session only. The price: every enabled hook runs there without a review and outside the sandbox. That includes changed hooks of other plugins and of the repo's own `.codex` folder. A Codex that the user starts still asks.

**Starting**

- **Codex starts with `--no-daemon`, the flag for hooks, and `--ask-for-approval on-request`.** The background server would give the reports another session's variables. Without the third flag, Codex refuses each report by itself in a folder that it doesn't know. The sandbox stays the user's own.
- **Two pickers beside "Start Codex" choose the model and the thinking level.** The user asked for them during the build. They begin at the user's Codex settings, and a choice counts for one start. Codex itself lists the models.
- **A start that has shown no `SessionStart` after about 20 seconds turns the row orange,** with the text above. This covers the question whether a folder is trusted, and a missing or old plugin in Codex. The first event clears it.
- **The prompt has a part per agent.** Codex is told to ask for escalated permissions at once for each report, because its first try in the sandbox always fails. It is not told that a background command is fine at the end of a turn.

**Reporting**

- **A hook on `PermissionRequest` approves the report commands,** with the same exact shapes that `approve-overlay.sh` checks today, including `taskhub add`. Two ways were dropped:
  - A rule in `~/.codex/rules` doesn't match a command with a heredoc.
  - Making the store writable for the sandbox would let any Codex command change tasks and answers.
- **In Codex, the hook on `PreToolUse` prints nothing.** Codex doesn't support "allow" there and shows "Hook failed" for each report.
- **An event counts only when it comes from the agent's own process.** The start already saves the process number. The nearest `claude` or `codex` above the hook must be that process. This also fixes a gap for Claude: a `codex exec` that Claude runs inherits `CLAUDE_CODE_ENTRYPOINT=cli`, so its events pass for Claude's.
- **A report from a nested run is refused.** In a Codex task, the command's `CODEX_SESSION_ID` must be the conversation that the hooks noted.

**Noticing silence**

| Event | What TaskHub does |
|---|---|
| `Stop` without a report | "stopped without a report", also while a background command runs, because Codex doesn't go on when it ends |
| `Interrupt` | "interrupted" |
| the process is gone, `/clear` | as for Claude |

**Permission prompts**

- **The waiting command `taskhub prompt` serves Codex too,** with its card, its number per prompt and its rule that only a click allows something.
- **One hook line handles `PermissionRequest` in Codex.** It approves an exact report command at once, and only then waits for the user. Two lines were dropped: Codex waits for all of its hooks, so each report would hang.
- **Without a running TaskHub server, the command gives the prompt back at once.** Nobody could click then, and the session would show no dialog.
- **"Open the session" gives back every open prompt of a Codex task,** not only those of subagents as for Claude. A prompt that was given back stays visible on the task without buttons.
- **A prompt is settled by whatever comes first:** the click, `PostToolUse` with the same command, `Stop`, `Interrupt`, the next prompt of the user, or the end of the waiting command.

**Delivery**

- **The text stays in the store, and the ring carries none.** This replaces the WBS idea of a check right before `codex queue`. A queued message can wait through a long turn, so a check before it can be out of date on arrival.
- **The server calls `codex queue` itself,** with the conversation from the store and through the user's login shell. The way through the mailbox and `Courier` was dropped, because it needs a line in agterm's `hooks.conf` and a registration of its own.
- **The hook on `UserPromptSubmit` hands over the texts** as added context, on a ring and also on a prompt that the user typed. A ring with nothing to deliver is blocked, so it costs no turn.
- **The hook on `PostToolUse` hands over texts while Codex works.** Codex has no `PostToolBatch`.
- **The rules of the stale check don't change.** They live in `settle`, and both hooks go through `taskhub deliver`.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency. The only new migration adds the chosen model and thinking level to a start. Released migrations and command names don't change.
- Claude tasks behave as before, apart from the nested `codex exec`.
- TaskHub changes nothing in `~/.codex`, and causes no prompt with Codex's default settings.
- Outside a session that TaskHub started, the hook lines do nothing. The chat between two panes works as before.
- TaskHub never answers a permission prompt by itself, apart from the report commands. There is no timer and no default.
- Not included: "Always allow" for Codex, answering its question dialogs, `webrev` reviews from Codex, resuming a closed Codex session.
- The repo is public: only made-up tasks in tests, no personal paths. Keep commits local; don't push.

## Traps

**Codex** (tried, unless it says otherwise)

- Codex keeps its own copy of the plugin. It replaced 4.0.0 with 4.9.2 while a test session was starting. That session's hooks then pointed to missing files, `python3` exited with 2, and Codex blocked the first prompt.
- After that update, 28 hooks needed trust again. Untrusted hooks don't run without the flag. In a session that skipped the question they show as "Hook failed".
- After `/clear`, `SessionStart` with the source `clear` and the new conversation comes only with the next prompt. Until then a ring goes to the old conversation and is lost, but the text stays in the store.
- `codex queue` also accepts messages for a conversation that nobody runs. Success doesn't mean delivery.
- A blocked prompt fires `UserPromptSubmit` but no `Stop`. `taskhub turn` must not take a ring for the begin of a turn, or it clears a mark that stays true.
- For a shell command, `PermissionRequest` has `description` and `sandbox_permissions` in its input, and `PostToolUse` has not. The digest in `prompt.go` covers the whole input, so for Codex it must cover the command only.
- A file change comes as the tool `apply_patch`, with the whole patch in `command` and no description.
- After a refusal with a text, Codex went on and followed the text. No `PostToolUse` came for the refused command.
- A hook that ended without an answer made the dialog appear in the session.
- Esc while the hook waited ended the hook without a signal that it could catch, and fired `Interrupt`. So the waiting command can't settle its own prompt there.
- `PermissionRequest` also fires for the reports. Those must not show as a prompt.
- agterm's own status hook says that `PermissionRequest` also fires when Codex reviews a request automatically. Not tried: with that setting, TaskHub could ask the user about requests that Codex would have approved itself.
- The documentation limits an `Interrupt` hook to 3 seconds. It also has no event for an API error.
- `last_assistant_message` is there at `Stop`, but `background_tasks` is not. `ending` would read that as "nothing in the background", which is right here.
- Not tried: `CODEX_SESSION_ID` in a subagent's command, compaction, how long added context may be, and whether `SessionStart` comes after the user trusts a new folder at the start.

**TaskHub and the plugin**

- `taskhub-turn.sh` exits unless `CLAUDE_CODE_ENTRYPOINT` is `cli`, so today it ignores every Codex event.
- `ownConversation` in `agent.go` reads only Claude's variables. `addReport` makes the conversation that reports the known one.
- `takeStart` runs before the program is looked up, so a missing `codex` must give the same message as a missing `claude`.
- `reminder` in `message.go` repeats the form of a report with each delivery. For Codex it must also repeat the escalated permissions.
- `releasePrompts` in `prompt.go` gives back only the prompts of subagents.
- `decide` in `prompt.go` can add `updatedPermissions`. The documentation says that Codex refuses an answer with it.
- `startTask` takes no agent. A start from an older page sends none and must mean Claude.
- `make try` puts a `claude` beside the test build that loads this checkout's plugin. Codex has no such flag, so a live run needs another way to load the changed hooks. A `.codex/config.toml` in a work folder below this repo did that in the tests.

## Definition of Done

- [x] A Codex task goes from start to finish with one question answered from the page, and its reports cause no prompt. Proof: a live run in the test build with Codex's default settings
- [x] A stale answer comes back with its reason, its ring is blocked, and Codex starts no turn. Proof: the same live run, and the table test of the stale check run for Codex
- [x] A text reaches a working Codex after its current tool call, and an idle one within about 5 seconds. Proof: the live run
- [x] A text that is lost on the way stays visible as "on its way", also after Esc and `/clear`. Proof: tests, and the live run
- [x] Two hooks at the same moment deliver a text once. Proof: a test
- [x] Every row of the table under "Noticing silence" holds. Proof: a table test
- [x] "Allow once" and "Refuse" with a text each reach Codex, for a command and for a file change. Proof: the live run
- [x] An answer goes to its own prompt only, and nothing but a click allows one: not a restart, a stopped server, a lost store or a broken answer. Proof: tests
- [x] "Open the session" makes the dialog appear in the session, and so does a prompt without a running server. Proof: tests, and the live run
- [x] Every way to settle a prompt works, also Esc in the session. Proof: a table test, and Esc live
- [x] A report is approved at once and never shows as a prompt. Proof: cases in `tests/run.sh`, and the live run
- [x] A start without `SessionStart` turns orange, and the first event clears it. Proof: tests, and a live run in a folder that Codex doesn't trust yet
- [x] After a change of the plugin's hooks, a Codex task starts without a question about them. Proof: the live run
- [x] The hook approves the report commands in Codex in the exact shape only, and prints nothing on `PreToolUse` there. In Claude its answers are unchanged. Proof: cases in `tests/run.sh`
- [x] A nested `codex exec` changes nothing, in a Codex task and in a Claude task, neither by its hooks nor by a report. Proof: tests with a real child process, and cases in `tests/run.sh`
- [x] Codex starts with `--no-daemon`, and its reports land on its own task while the background server runs. Proof: a test on the started command, and the live run
- [x] A missing `codex` is named in the session, and the task can be started again. Proof: a test
- [x] Task text never appears in a call to `codex queue`. Proof: a test on the recorded calls
- [x] An old plugin with the new binary, and a new plugin with the old binary, disturb no session. Proof: cases in `tests/run.sh`
- [ ] The page matches the picture above, also on a tablet. Proof: the user looks at it live
- [x] ➕ Two pickers beside "Start Codex" set the model and the thinking level for one start, and one click without them uses the user's settings. Proof: a test on the started command, and a start from the page in the live run

Two points were proven in parts:

- "Open the session": a test covers the button. In the live run the prompt was given back in the store, and the dialog then appeared.
- The folder that Codex doesn't know: it asked nothing and refused each report by itself. With `--ask-for-approval on-request` the request reached a test hook. A whole task was not run there.

## Work order

1. Try live what is marked "not tried". If a subagent has another `CODEX_SESSION_ID`, settle first how its reports are told apart.
2. The check of the agent's own process, for Claude and Codex.
3. Starting Codex, its prompt, and the approval of its reports.
4. Silence, and the start that shows no sign.
5. Delivery.
6. The page for all of this, then a live run.
7. Permission prompts with their card, then the rest of the live run.

If the plan turns out too big, ship after step 6 and make the prompts an iteration of their own. Until then, a hook that returns at once turns the row orange, and the user answers in the session.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`
- [x] linter passes: `golangci-lint run ./...` in `taskhub/`, which `make test` runs too
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: starting Codex, what the flag for hooks means, and what differs from Claude; the usage text of the binary and `/agterm:tasks` still match
- [x] taskhub 0.10.0 and agterm 4.10.0, each with a `CHANGELOG.md` entry that says both must be updated together, and the plugin in Codex too
- [x] iteration 4 is marked done in `docs/plans/wbs-task-hub.md`, its text about `Courier` names the check on arrival, the rule "stays silent in Codex" is corrected, and the progress log has a line
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.10.0` with the user's approval.
- Update the plugin in Claude and in Codex, run `make install`, and press the shortcut. For the chat between two panes, trust the hooks in Codex with `/hooks`.
