# taskhub: answer permission prompts and reviews from the list

**Goal:** the user answers "Allow this command?" and a waiting `webrev` review on the task, without opening the agent's session.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and this session's context is mostly test output. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

In manual mode, permission prompts are the most common interruption, and today the row doesn't even show them. A waiting review is just as invisible. After this change both turn the row orange, show what is asked in full, and take the answer on the task.

```
Claude wants to run a command
   ├──▶ dialog in the session, as today ◀── the user may still answer here
   └──▶ PermissionRequest hook ──▶ taskhub prompt ──▶ store ──▶ card on the task
                                        ▲                          │
          Claude goes on ◀── decision ──┘◀── store ◀── your click ─┘
```

## What the user sees

```
○ #46  Bump the yaml parser                           needs me   [Open]  now
       asks for permission  npm view left-pad version
   ┌ Claude asks for permission, now ─────────────────────────────┐
   │ Run a command: Show the latest version of left-pad           │
   │   npm view left-pad version                                  │
   │ [Allow once]  [Always allow: npm view *]  [Refuse]           │
   │ [ Say why, or what to do instead …                         ] │
   └──────────────────────────────────────────────────────────────┘
   ┌ Claude waits for your review, 3m ────────────────────────────┐
   │ docs/plan.md                                                 │
   │ [Review]  [Cancel the review]                                │
   └──────────────────────────────────────────────────────────────┘
```

## Decisions

**For the user to check**

- **The choices are "Allow once", "Always allow" and "Refuse", not an exact copy of the dialog.** Claude Code doesn't tell a hook which lines its dialog shows. "Always allow" appears only when Claude Code suggests a rule, and the button names that rule. The page says where it is saved. "Switch to auto mode" and "accept all edits" stay in the session.
- **"Refuse" lets Claude go on,** and the text tells it why. "No" in the session stops the turn instead.
- **A prompt of a background subagent shows in the list first.** Its session shows no dialog while the list waits. "Open the session" on the task gives the prompt back to the session. A user who goes to the session another way sees nothing to answer there.
- **A review opens as a page of its own beside the list, not over it,** because agterm allows no overlay on a page row. After Submit the user is back on the list.
- **Closing that page only puts the review off.** "Cancel the review" on the card ends it.
- **Question dialogs and plan approvals are shown with their text, and answered in the session.** Agents of the list are told not to use them.

**Prompts**

- **A hook carries the answer, not keys typed into the session.** The hook gets the whole command and answers only its own prompt. Reading the screen and typing "1" was dropped: a long command is cut off there, and with two open prompts the same key approved another one a moment later.
- **A new command `taskhub prompt` runs for the `PermissionRequest` event.** It saves the prompt, waits for an answer in the store, and prints the decision. It works while the server is down. It is not auto-approved.
- **Each prompt has its own number, and a click names it.** An answer to a settled prompt is refused with "answered already". Several prompts can be open, and each gets its card.
- **A prompt is settled by whatever comes first:**

| What happens | How the hub knows |
|---|---|
| answered in the list | the waiting command took the answer |
| "No" or Esc in the session | the waiting command gets SIGTERM |
| "Yes" in the session | `PostToolUse` or `PostToolUseFailure` with the same input and the same agent |
| anything missed | the end of that agent's batch or turn, or the next prompt of the user |
| the waiting command or the agent died | the server's process check, as for a silent agent |

- **After "Yes" in the session, the card stays until the command has finished.** Claude Code reports nothing earlier. A click in that time does no harm.
- **"Needs me" is worked out from open prompts and reviews, and not written into the task's state.** Nothing then has to be restored afterwards. It counts in every state, also in "waiting" and "done".
- **A `Notification` of a prompt that the hub doesn't know shows "asks something in its session".** This covers network prompts of the sandbox, which fire no `PermissionRequest`.
- **The whole input is shown,** as command, file content, or old and new text, and by field name for any other tool. The working folder shows when it isn't the project's. Invisible and direction-changing characters are made visible. Input over 200,000 characters gets no Allow button.
- **The input is deleted from the store once the prompt is settled,** because it can hold file contents.

**Reviews**

- **`webrev.py` tells the list about its page with a new command `taskhub review`,** only in a session that the list started. A failure there never disturbs the review.
- **The page still opens in the session as today, and the list opens a second copy.** The server hands the answer of the copy to the original page with `session overlay submit`, so `webrev.py` waits exactly as before.
- **The server asks agterm every few seconds whether the original page is still pending.** A review answered in the session, or whose session closed, then leaves the task. An open copy is closed.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency. All hub code is Go in `taskhub/`; the plugin only gets hook lines and the call in `webrev.py`.
- The hub never answers a prompt by itself. There is no timer, no default and no "allow all".
- Outside a session that the hub started, the new hook lines run no program and print nothing.
- Everything works in manual mode, and the hub causes no prompt. Released migrations and old command names keep working.
- Not included: Codex prompts, answering question dialogs, changing the permission mode, notifications outside the page.
- The repo is public: only made-up tasks in tests, no personal paths. Keep commits local; don't push.

## Traps

**Claude Code** (tried live on 2.1.358 in manual mode, unless it says otherwise)

- The dialog shows and works while the hook waits. Only for a background subagent it appears after the hook has ended.
- "Yes" in the session does not end the hook. It keeps waiting, the session says "running PermissionRequest hook", and its late answer is ignored. The command must notice a settled prompt and exit.
- "No" and Esc send SIGTERM, which also reached a program started by a shell script. A hook killed with SIGKILL left the dialog working.
- `PermissionRequest` input has no `tool_use_id`. `PostToolUse` has one, so match on the input and `agent_id`. Two equal prompts at once must settle one each.
- Parallel Bash calls asked one after the other. Parallel Read calls asked together, each with its own hook.
- A hook that printed nothing or exited with 2 left the dialog alone.
- `AskUserQuestion` fires `PermissionRequest` too, and the documentation says the same of `ExitPlanMode`. A plain "allow" is not an answer there.
- `permission_suggestions` can hold `setMode` and `addDirectories`. Offer `addRules` with behavior "allow" only.
- A returned rule for `session` worked at once. One for `localSettings` was saved in the `.claude` folder of the repo root; that it also counts at once is not proven, because the test session didn't load that file.
- The hook's default timeout is 600 seconds, after which its answer is lost. Set a long one, as for `Waiter`.
- `Notification` with `permission_prompt` comes about 6 seconds after every prompt, also for known ones.
- A nested `claude -p` inherits `TASKHUB_START`. Waiting there would hang it, so keep the check of `CLAUDE_CODE_ENTRYPOINT`.

**agterm** (tried on 0.50.0)

- `session overlay open` on a page row fails with "not available on a page session". `--page` opens a row of its own, and `overlay result --page` returns its answer.
- `overlay submit --value` answered a page in a background session, and `overlay result --page` showed that value. It names a session and pane, not a page, so check first that the review's page is still in that slot.
- Not tried: which row is selected after a page row submits. Select the list's row explicitly.
- Don't open the copy as a companion: `closeStale` keeps a list row that has companions, and closing the list would close the review.
- agterm restores page rows after a relaunch, and `webrev.py` deletes its file. A restored copy must be closed.
- A submit and a closed page both end the row. Only the outcome tells them apart.

**Hub**

- `taskhub-turn.sh` turns every failure into exit 0 and hides errors. The new call must print the decision and nothing else.
- `PostToolBatch` skips subagents in `deliver`. Settling must not.
- `write` in `store.go` takes the write lock, so the waiting command must only read while it polls.
- `asks`, `said`, `row` and `detail` in `tasks.html` use the task's state and redraw on a `sign`. Prompts must be in the sign, and a half-written reason must survive the redraw.
- A review file is an HTML page with full control over agterm. `taskhub review` must never be auto-approved for agents.

## Definition of Done

- [ ] A task that hits several prompts and one review is finished without opening its session. Proof: a live run in the test build, in manual mode, with no prompt caused by the hub
- [ ] Allow once, Always allow and Refuse with a text each reach Claude, and the saved rule stops the next prompt. Proof: the same live run
- [x] An answer goes to its own prompt only: with two open, answering the second leaves the first open, and a settled one takes no answer. Proof: tests
- [ ] Every row of the settling table holds, also for a subagent and for two equal prompts. Proof: a table test, and "Yes" and "No" in the session live
- [ ] "Open the session" gives a background subagent's prompt back to its session. Proof: a test, and the live run
- [x] Nothing but a click allows a prompt: not a restart, a timeout, a lost store or a broken answer. Proof: tests
- [ ] A long command shows to its last line, and hidden characters are visible. Proof: the user looks at it live, and a test for the characters
- [x] An unknown prompt shows "asks something in its session", and a known one doesn't show twice. Proof: tests
- [x] The row turns orange with an open prompt or review and gets its former state back. Proof: tests
- [x] A review's notes from the list reach `webrev.py` unchanged, with quotes, line breaks and `--notes` cards. Proof: tests with the fake `agtermctl`, and the live run
- [x] Closing the copy keeps the review open, and answering in the session closes the copy. Proof: tests
- [x] `webrev.py` behaves as before outside a hub session and with a missing or old `taskhub`. Proof: `tests/test_webrev.py`
- [x] The new hook lines do nothing outside a hub session, in a headless run, and with an old binary. Proof: cases in `tests/run.sh`
- [x] The input of a settled prompt is gone from the store. Proof: a test
- [x] A store from 0.6.0 moves up, and its running agent can still report. Proof: a test on a version 4 store
- [ ] The page matches the picture above. Proof: the user looks at it live

**What the live runs left open.** Two tasks ran: one with a review in auto mode, one with four prompts in manual mode. All answers reached Claude, also the one for a background subagent. The lines above without a tick lack only this:

- prompts and a review in one task, in manual mode
- a prompt that the saved rule stops: the rule was saved, but no matching command came after it
- "Yes" and "No" in the session, and "Open the session", with a real Claude; tests cover them
- the user's own look at a long command, and their word on the page as a whole

## Work order

1. Try live what is marked "not proven" or "not tried".
2. The migration, `taskhub prompt` and the settling, with their tests.
3. The hook lines and the cards for prompts. The live run of prompts is possible from here.
4. Reviews.
5. The live run with `make try`.

If the plan turns out too big, ship after step 3 and make reviews an iteration of their own.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`
- [x] linter passes: `golangci-lint run ./...` in `taskhub/`, which `make test` runs too
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: prompts, reviews and the new hook lines; the usage text of the binary, `/agterm:tasks` and the webrev README still match
- [x] taskhub 0.7.0 and agterm 4.8.0, each with a `CHANGELOG.md` entry that says both must be updated together
- [x] iteration 5 is marked done in `docs/plans/wbs-task-hub.md`, its text says "beside the list" and names the hook, and the progress log has a line
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.7.0` with the user's approval.
- Update the plugin, run `make install`, and press the shortcut. Sessions that are open during the update still ask in the session.
