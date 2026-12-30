# taskhub: answer an agent from the list

**Goal:** the user answers or writes to an agent on its task, and the agent goes on without anyone opening its session.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and the planning session's context is mostly research. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

A row turns orange when an agent asks something, but the answer still has to be typed in the session. After this change the user picks an offered answer or writes their own text on the task. The agent gets it within seconds when it is idle, and after its current tool call when it works. An answer to an old question never lands on a new one, and no text gets lost on the way.

```
page ── text ──▶ server ──▶ store: "on its way" ◀────── takes the text, once ──────┐
                   │                                                               │
                   └── ring (no text) ──▶ pane mailbox ──▶ Waiter, agent is idle ──┤ taskhub deliver
                                                                                   │
                              after each batch of tool calls, agent is working ────┘

taskhub deliver checks:  same pane?  same conversation?  no newer question?
                           │ all yes                       │ one no
                           ▼                               ▼
                    "delivered", the agent reads it    "came back", with the reason
```

## What the user sees

```
○ #44  Rate limit returns 500 instead of 429              needs me   [Open]  2m
       Should old clients keep the old body?
   ┌ Claude asks, 2m ─────────────────────────────────────────────┐
   │ Should old clients keep the old body?                        │
   │ [Keep it and add the new field]  recommended                 │
   │ [Switch everyone to the new body]                            │
   │ [ Write to Claude …                                        ] │
   └──────────────────────────────────────────────────────────────┘
   ┌ Not delivered: Claude asked something new in the meantime ───┐
   │ yes, go ahead                                                │
   │ [Send it now]  [Keep as a note]  [Drop]                      │
   └──────────────────────────────────────────────────────────────┘
   [ Add a note … ]
```

- A text on its way shows "on its way" and its age. A delivered one stays on the task as part of its history.
- "Open the session" stays next to the question, so answering there still works.

## Decisions

**For the user to check**

- **A click on an offered answer sends it at once.** A second click to confirm was dropped, because it slows down every answer. The risk is a wrong click, and an idle agent picks the answer up too fast for an undo.
- **"Write to Claude" is a field of its own, above "Add a note".** One shared field was dropped: a private note could then go to the agent by mistake. The field shows whenever the agent can be reached, also without a question and on a done task. ⌘Enter sends, and a half-written text is kept as for notes.
- **An answer from the hub counts as the user's own words,** exactly like one typed in the session. "Yes, push it" therefore answers a question about a push. Permission prompts still appear as before.

**Delivery**

- **The mailbox only rings; the text stays in the store.** The ring holds no message number, unlike in the WBS. The receiver asks for everything that waits for its pane, so a lost ring delays a text and never loses it.
- **A new command `taskhub deliver` does the checks and hands out the text.** The hooks never open the store themselves. It takes `idle` or `working`: `idle` prints plain text for the `Waiter`, `working` prints the JSON that a hook must answer with. The agent has no reason to call it, so it is not auto-approved.
- **Checking and marking as delivered happen in one write transaction.** Two receivers at the same moment then deliver a text once.
- **An idle agent is reached by the existing `Waiter`.** In a hub session it asks `taskhub deliver` after a ring, and also after every wait round of 30 seconds without one. Chat between panes works as before.
- **A working agent is reached by a `PostToolBatch` hook.** `PostToolUse` was dropped: it fires once per tool, and not for failed or refused calls.
- **After Esc, a text written later still wakes the agent.** A text or chat message from before Esc waits for the next turn, so stopping an agent doesn't restart it.
- **The server saves the text first and rings after it has answered the page.** A slow or missing agterm then can't lose a text.

**The stale check**

| Since the user wrote the text | An answer to question N | Any other text |
|---|---|---|
| nothing changed | delivered | delivered |
| the agent went on without the answer (`stage`, `plan` or `finish`) | comes back | delivered |
| the agent asked something new | comes back | comes back |
| `/clear`, or another conversation was resumed in the session | comes back | comes back |
| the agent is gone, or a newer start took the task over | comes back | comes back |

- **The start remembers its open question.** `need` sets it. Every other report and a delivered answer clear it. A question takes one answer; a second one is refused at once.
- **The start remembers two conversations:** the one that knows the task (from its beginning or its last report), and the one that runs now. A text goes out only when they are the same.
- **After `/clear` the row turns into "needs me: the conversation was cleared".** The agent no longer knows its task, so the hub doesn't pretend that it can be reached.
- **"Send it now" checks again against what the page shows at that moment.** "Keep as a note" helps when the agent is gone, because the next start reads the notes.

**State and words**

- **The task leaves "needs me" on delivery, not on sending.** Until then the user can see that nothing has happened yet. On delivery it goes to "left" and marks of silence are cleared. If the agent then stops without a report, the known rules apply.
- **A text that waits for more than a minute says so,** and offers to open the session. This is what the user sees while the agent sits in a dialog or a long command.
- **The agent gets each text with a fixed first line** that names the task list, the task and, for an answer, the question. The prompt of a started task says that these texts come from the user.
- **The prompt also says to ask as plain text at the end of the turn,** never in a question dialog. An open dialog keeps the turn running, so no answer from the hub could get in.
- **A text is limited to 8,000 characters.** The page says so before sending and keeps the text. Several waiting texts go out in order, as many as fit, and the rest follow at the next chance.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency. The hub code is Go; `mailbox-chat.py` and the hook lines only get what the delivery needs.
- Everything works in manual permission mode, and the hub causes no prompt.
- Outside a session that the hub started, the new hook line runs no program and prints nothing.
- Old command names, stores from 0.5.0 and the released migrations keep working.
- Sessions that were started before the update get no field to write in. They are answered in the session, as today.
- Not included: answering permission prompts and question dialogs, Codex, continuing a task whose session is closed, taking back a text on its way, a router.
- The repo is public: only made-up tasks in tests, no personal paths. Keep commits local; don't push.

## Traps

**Claude Code**

- `PostToolBatch` with `additionalContext` reached Claude in the middle of a turn, also when the only tool call was refused. Tried headless on 2.1.358; the documentation caps it at 10,000 characters and puts longer text into a file.
- Tool events also fire inside subagents, with an `agent_id` in the input. A text handed over there never reaches the agent itself, so skip those events.
- A nested `claude -p` inherits `TASKHUB_START` and the `AGTERM_*` variables. `taskhub-turn.sh` tells it apart by `CLAUDE_CODE_ENTRYPOINT`, and the new hook line needs the same check.
- Hooks get the conversation as `session_id`, and commands get it as `CLAUDE_CODE_SESSION_ID`. Both were the same in the test.
- Not tried yet: that `/clear` changes this id, and that compaction keeps it. `SessionStart` names its `source`, so rely on that as well: `compact` must never count as a new conversation.
- `Interrupt` can't start an `asyncRewake` hook. After a wake-up the `Waiter` has exited, so when that turn ends with Esc, nobody listens any more. `UserPromptSubmit` can start one, and it does fire after a wake-up. The comment in `Waiter.loop` says the opposite and is wrong.

**The mailbox**

- `Waiter` keeps running through `/clear`, because the new one finds its lock taken by the same Claude (`take_lock`). Its own hook input is then out of date, so the conversation must come from the store.
- The busy mark stays after Esc, because `Waiter.run` clears it only on `Stop` and `SessionStart`.
- `msg read` returns the same mail again until it is acknowledged. A ring left in the mailbox while the agent works makes `loop` spin once a second.
- A mailbox is emptied when agterm quits or the pane's program restarts, and it rejects mail after 256 messages.
- An older plugin shows a ring to Claude as ordinary mail. Its text should therefore make sense alone and say that the plugin needs an update.
- An unknown `taskhub` command exits with 2, and in a hook that code can block Claude. Every failure must become 0, as in `taskhub-turn.sh`.

**The hub**

- `plan` is saved on the start and not among the reports (`saveReport`), so the newest report can still be a `need` after the agent went on. The open question needs a place of its own.
- `end` in `store.go` notes nothing for a task in "needs me" with an open question. An Esc there leaves no trace today, and the rule for Esc needs one.
- `serverEnv` keeps `AGTERM_SOCKET` and drops the session. The server's ring is therefore sent without a sender, which `msg send` allows.
- The page gives up on a call after 12 seconds, and one `agtermctl` call may take 15.
- `detail` in `tasks.html` finds its parts by position and redraws `cards` when the agent's data changes. A text field inside `cards` would lose what the user is typing.
- `draftName` in `store.go` allows only `new` and `note:<number>`.

## Definition of Done

- [x] An offered answer and an own text each reach an idle agent within about 5 seconds, and it goes on without its session being opened. Proof: a live run in the test build, in manual mode, with no prompt caused by the hub
- [x] A text reaches a working agent after its current tool calls, also when one of them failed. Proof: the same live run, a headless run with a refused call, and a case in `tests/run.sh` for the hook line
- [x] Every cell of the stale-check table holds. Proof: a table test
- [x] After `/clear` a waiting text comes back and the row says why. After compaction a text is still delivered. Proof: tests with both events, and a live run of both
- [x] A lost ring only delays a text. Proof: a test in which the ring never arrives and the `Waiter` still delivers
- [x] Two receivers at the same moment deliver a text once, and a double click sends it once. Proof: tests
- [x] A text survives a restart of the server, a missing `agtermctl` and a closed session. It is then on its way or came back with a reason. Proof: tests
- [x] After Esc a new text wakes the agent, and an older text or chat message doesn't. Proof: tests, and the live run
- [x] A subagent, a nested `claude -p` and a session that the hub didn't start take no text. Proof: cases in `tests/run.sh` and Go tests
- [x] Chat between two panes works as before, also in a hub session. Proof: the existing cases in `tests/test_mailbox_chat.py` pass unchanged; only their setup now removes `TASKHUB_START`
- [x] The state changes on delivery only, and a silent stop after an answer turns the row orange again. Proof: tests
- [x] Text with quotes, `$(…)`, line breaks and markup arrives unchanged and never appears in a call to `agtermctl`. Proof: a test on the recorded calls
- [x] A store from 0.5.0 moves up, and its running agent can still report. Proof: a test on a version 3 store
- [x] A new plugin with an old binary, and an old plugin with a new binary, disturb no session. Proof: cases in `tests/run.sh`, and a test in which an older plugin's session takes no text
- [ ] The page matches the picture above, and a half-written text survives the redraw and a reload. Proof: the user looks at it live. Checked so far in a headless Firefox with made-up tasks, without the reload
- [x] ➕ Each delivery repeats the form of the reports. In the live run a compacted agent had lost it, and manual mode asked for permission. Proof: the same live run after the change

## Work order

1. Try live what is marked "not tried yet". If `/clear` keeps the id, the check has to rest on `SessionStart` alone.
2. The migration, the stale check and `taskhub deliver`, with their tests.
3. The `Waiter` and the ring.
4. The `PostToolBatch` hook line.
5. The page and the prompt text.
6. The live run with `make try`.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`
- [x] linter passes: `golangci-lint run ./...` in `taskhub/`, which `make test` runs too
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: answering from the list, `taskhub deliver` and the new hook line; the usage text of the binary and `/agterm:tasks` still match
- [x] taskhub 0.6.0 and agterm 4.7.0, each with a `CHANGELOG.md` entry that says both must be updated together
- [x] iteration 3 is marked done in `docs/plans/wbs-task-hub.md`, its design line says that the ring holds no number, and the progress log has a line
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.6.0` with the user's approval.
- Update the plugin, run `make install`, and press the shortcut. Sessions that are open during the update are still answered in the session.
