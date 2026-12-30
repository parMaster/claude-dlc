# taskhub: a row shows its step, and notices an agent that went silent

**Goal:** a task's row shows "step 3 of 5", and turns into "needs me" when its agent stops or dies without a report.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and the planning session's context is mostly research. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

A row shows the last thing the agent said. If the agent then ends its turn, hits an API error or loses its session, the row still says "implementing", and only its age hints that nothing happens. The row also doesn't show how far the work is. After this change the user can trust a row without opening its session.

```
the agent ends a turn ──▶ plugin hook ──▶ taskhub turn ──┐
the agent's process dies ◀── checked by the server ──────┤
                                                         ▼
                              did it report need, finish or waiting?
                                │ yes                    │ no
                                ▼                        ▼
                            row stays               row "needs me", with the reason
                                                         │
                 next report, or next prompt in the session ──▶ row "left" again
```

## What the user sees

```
○ #46  Bump the yaml parser                                       [Open]   6m
       implementing  step 3 of 5  Changing the three callers
○ #44  Rate limit returns 500 instead of 429           needs me   [Open]   2m
       stopped without a report  I changed the handler. The tests …
○ #43  Export drops the last column                    needs me   [Start]  1m
       the agent is gone
○ #41  Slow search on large projects                              [Open]   4m
       in the background  Run the full test suite
```

An opened task lists its steps as done, current or open. For a silent stop it shows the reason and the agent's last message.

## Decisions

**Steps**

- **`taskhub plan <current>` takes its steps through the quoted heredoc,** one step per line, as the other reports do. The WBS shows quoted arguments, but an apostrophe breaks those. Every call sends the whole list, and it replaces the old one.

```
taskhub plan 2 <<'REPORT'
Find the callers of the old parser
Change them
Run the tests
REPORT
```

- **Steps before the current one are done.** The current number is between 1 and the number of steps, with at most 20 steps. A list marker in front of a step (`- `, `1. `) is dropped.
- **`finish` refuses while a step after the current one is open.** Its message names the open steps, and says to do them or to send a plan without them. `finish` on the last step completes that step, so no extra call is needed. Without a plan, `finish` works as today.
- **A plan belongs to one start.** A new agent on the same task doesn't know the old plan, so that plan must not block its `finish`.
- **`plan` counts as a report:** it sets the state to "left" and moves the age. It doesn't replace the sentence of the last stage.
- **The prompt asks for steps whose result the user can see,** about two to seven. A task with a single result needs no plan.

**Silence**

- **The hub marks the task at once and doesn't push the agent to report.** Making the Stop hook block until the agent reports was dropped. It costs an extra turn after every plain chat answer, and the WBS asks for an orange row.
- **The plugin calls a new command, `taskhub turn`,** which reads the hook's JSON from its standard input. The rules live in the binary, and the plugin only passes the event on.

| Event | Task is "left" | Task is "waiting" | "needs me" or "done" |
|---|---|---|---|
| `Stop`, nothing in the background | needs me: "stopped without a report" | stays | stays |
| `Stop`, with background work or a scheduled wake-up | stays, the row names the work | stays | stays |
| `StopFailure` (API error, usage limit) | needs me, with the error | needs me, with the error | stays |
| `Interrupt` (Esc) | needs me: "interrupted" | needs me: "interrupted" | stays |
| The agent's process is gone | needs me: "the agent is gone" | needs me: "the agent is gone" | stays, but the button is corrected |

- **The next prompt in the session (`UserPromptSubmit`) or the next report clears the mark.** The state goes back to "left" only if the mark had changed it. An open `need` is never cleared by a prompt, because a finished background command also arrives as one.
- **The mark is stored on the start, not as a report.** The last stage, the question and the result then stay what the agent said itself.
- **The mark keeps the agent's last message,** so the user can often see what it wants without opening the session. It is cut to a fixed length on a whole character.
- **A closed session is noticed by its process, not by agterm's list of sessions.** `taskhub agent` saves its process number and start time before it becomes Claude, and both stay the same. The server checks them every few seconds, and once when it starts. Dropped: polling `tree` and the `session.closed` event. Both also report a session in a closed window, whose agent may still run.
- **The start time is read with `ps`,** so there is no new dependency.
- **A dead agent can be started again,** also while agterm still holds its old session open. The server asks agterm once whether that session is there, so the opened task can still offer it.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency. All hub code is Go in `taskhub/`, and the plugin only gets hook lines and the wider approval.
- Outside a session that the hub started, the new hook lines run no program and print nothing.
- Tasks, reports and command names of 0.2.0 keep working, and the released migrations don't change.
- An agent started by 0.2.0 has no saved process, so its silence is not noticed. It can still report and finish.
- Not included: permission prompts and question dialogs in the middle of a turn, answering from the page, Codex, judging what a silent agent meant, notifications outside the page.
- The repo is public: only made-up tasks in tests, no personal paths. Keep commits local; don't push.

## Traps

**Claude Code** (tried on 2.1.358 unless it says otherwise)

- At a `Stop`, `background_tasks` lists running background commands with `type`, `status` and `description`, and `session_crons` lists scheduled wake-ups. Both were empty lists when nothing ran. The plugin's own `asyncRewake` hooks did not appear there.
- When a background command ends, Claude Code fires `UserPromptSubmit` and later another `Stop`. So the second `Stop` settles the question, and no timer is needed.
- `Stop` doesn't fire after Esc or an API error. Those are `Interrupt` (needs 2.1.335) and `StopFailure`. Esc was tried in the live run. `StopFailure` is from the documentation, and only tests cover it.
- A hook that exits with 2 on `Stop` blocks the stop. `run` in `main.go` exits with 2 for an unknown command, so the hook line must turn every failure into 0.
- The standard output of a `UserPromptSubmit` hook goes into Claude's context. `taskhub turn` must print nothing there.
- A headless `claude -p` inside the agent's session fires the same hooks with the same `AGTERM_*` variables. It is told apart by `CLAUDE_CODE_ENTRYPOINT`: `sdk-cli` there, `cli` in the real session. `claude_hook` in `mailbox-chat.py` uses the same check.
- A wake-up by an `asyncRewake` hook fires `UserPromptSubmit` too. The live run showed it: a mailbox message to an idle agent cleared the mark.

**Processes and agterm**

- `ps -o lstart=` prints local time, so a change of the time zone would make every agent look dead. Run it with a fixed `TZ` and `LC_ALL`.
- `ps` exits with 1 and prints nothing when the process is gone. Any other failure means "unknown" and must not mark a task.
- A plain `agtermctl session close` ended the agent within a moment. An undoable close, such as ⌘W, keeps it running until the undo time is over, so the row turns a little later.
- `sessions` in `agterm.go` skips closed windows, so a missing session doesn't prove that its agent is dead.
- `startTask` does nothing when the session is still in the tree. With `--wait`, agterm holds a dead agent's session there, so Start would silently do nothing.

**Hub**

- `before_heredoc` in `approve-overlay.sh` accepts only letters, spaces and dashes before the `<<`. A step number needs digits, and `mailbox-chat.py say` uses the same function.
- `addAgents` in `store.go` takes the newest report per task as "last". A plan saved as an ordinary report would hide the stage sentence.
- `asks` in `tasks.html` shows a question only while the last report is a `need`. A mark needs its own card.
- The row is drawn again only when its `sign` changes, so every new part has to be in it.
- The agent's last message is untrusted text. Show it with `textContent` or `linked`.
- `agent` can fail after `takeStart`, for example when `claude` is missing. The task then has a saved process that is gone, and correctly turns orange.

## Definition of Done

- [x] Killing the session of a running task turns its row into "needs me" within about 10 seconds. Proof: a live run in the test build, and a test with a real child process
- [x] An agent that ends its turn without a report turns its row into "needs me", with its last message. Proof: the same live run, and a test
- [x] A turn that ends while a background command runs doesn't mark the task, and the row names the command. The later silent stop does. Proof: a live run, and a test with both events
- [x] Every cell of the table under "Silence" holds. Proof: a table test
- [x] A prompt and a report each clear a mark, a prompt doesn't clear a `need`, and a state the user set by hand isn't overwritten by an old mark. Proof: tests
- [x] A dead process is noticed after a server restart, a reused process number doesn't count as alive, and a failing `ps` marks nothing. Proof: tests
- [x] A dead agent's task can be started again while its old session is held open, and a live one still gets no second session. Proof: tests with the fake `agtermctl`
- [ ] The row shows "step 3 of 5" and the opened task lists the steps. Proof: the user looks at it live. Checked so far on a picture of the page with made-up tasks
- [x] `finish` refuses with open steps and names them, works on the last step and without a plan, and ignores the plan of an earlier start. Proof: tests
- [x] A wrong plan (no number, a number out of range, no steps, too many) fails with one line that shows the right form. Proof: tests
- [x] The hook approves `taskhub plan 2` in the heredoc shape, and stays silent for `plan` without a number, `plan 2 3` and `taskhub turn`. Mailbox approvals are unchanged. Proof: cases in `tests/run.sh`
- [x] The new hook lines print nothing and exit 0 outside a hub session, in a headless run, and with a missing or old `taskhub`. Proof: cases in `tests/run.sh`
- [x] A store from 0.2.0 moves up with its tasks, starts and reports, and its running agent can still report. Proof: a test on a version 2 store
- [x] In manual mode, the hub causes no permission prompt. Proof: a headless run in the default permission mode, where the hook approved `taskhub plan`

## Work order

1. The migration, and `plan` with the check in `finish`.
2. `taskhub turn`, the hook lines and the approval.
3. The process check in the server, and starting a dead agent's task again.
4. The page.
5. The live run with `make try`: a silent stop, a background command, Esc, a killed session, and a mailbox message to an idle agent.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`, which also runs the linter
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: steps, silence and `taskhub plan`; the usage text of the binary and `/agterm:tasks` still match
- [x] taskhub 0.3.0 and agterm 4.5.0, each with a `CHANGELOG.md` entry that says both must be updated together
- [x] iteration 2b is marked done in `docs/plans/wbs-task-hub.md`, its command form matches the heredoc shape, and the progress log has a line
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.3.0` with the user's approval.
- Update the plugin, run `make install`, and press the shortcut. Sessions that are open during the update keep the 0.2.0 behavior.
