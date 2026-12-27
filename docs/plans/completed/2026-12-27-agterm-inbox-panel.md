# agterm inbox panel

**Goal:** every branch Claude pushes stays in an inbox in the agterm sidebar, with its CI state, until the user marks it done.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and the planning conversation was long. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

The user runs 3–5 sessions at once. After a push, the work still needs them: fix a red CI, check a preview, merge. Nothing tracks that today, so they have to remember which session to go back to. Claude also improvises a new CI watcher each time, and those hang or report false errors.

The sidebar panel gets an inbox above the limits. A push adds the branch, CI results update it, and only the user removes it. The goal is an empty inbox. One tested script watches CI, so Claude never writes its own.

The approved look is the mock at `tmp/inbox-mock/inbox.html`:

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

## Flow

```
git push / gh pr create (Claude's Bash call)
   │
   ├─ sync hook ───▶ add or update the item, tell Claude CI is being watched
   │
   └─ async hook ──▶ poll GitHub for that commit ──▶ update the item
                        ├─ green, no CI, timeout ──▶ exit quietly
                        └─ red ────────────────────▶ wake the session

agterm "status" event ──┐
agterm "app.launched" ──┴▶ refresh open items (PR merged, CI re-run, session gone)
                            └─ CI running, no live watcher ──▶ start a detached one

✓ click ──▶ page puts the item id in its title ──▶ keymap.run "Inbox Done"
        ──▶ script reads the title from `agtermctl tree`, deletes the item
```

## Decisions

**Items**

- **One line per branch** — two branches in one repo are two lines, and a second push to a branch updates its line. The item's id is a hash of the repo and the branch name together.
- **Only the user removes an item.** A merged or closed PR changes the mark and stays in the list, because the preview or the deploy may still need a check.
- **Newest change on top.** These set the "changed" time: a push of a new commit, the PR being opened, merged or closed, the first failed job, and CI finishing. A passing job or a refresh that finds nothing new does not.
- **The name is repo, then `#number title`, or the branch name until a PR exists.** The branch loses its prefix up to the first `/`. The tooltip has the full branch and the CI counts, with the names of failed jobs.
- **Two click targets.** The PR or branch text opens GitHub. The rest of the row selects the session that pushed. If that session is closed, only the link works.

**CI**

- **A hook watches, not Claude** — an `asyncRewake` hook on PostToolUse, the way the mailbox chat already wakes a session. `gh run watch` was dropped: it needs a run id, which may not exist right after a push.
- **It follows the pushed commit.** One GraphQL query per poll returns the commit's `statusCheckRollup` (check runs and old-style statuses) and the branch's PR. The query was tried against this repo and works.
- **CI counts as finished after two polls in a row with every job complete and the same job count,** because later jobs can appear after the first ones finish. A failed job is reported at once.
- **It always ends.** No jobs after 2 minutes means "no CI". It gives up after 60 minutes and the item says so. It exits without a wake-up when a newer push replaces its commit or the user marks the item done.
- **Only red wakes the session.** The message names the PR or branch, the failed jobs and their links. It asks Claude to read the logs, find the cause and propose a fix, then wait for the user before it pushes. Green changes the item only, so it costs no tokens.
- **An agterm restart loses no items.** They are files on disk, and agterm reopens the panel with its window. A watcher may die with its session, so agterm's `app.launched` event runs the refresh. The refresh starts a detached watcher for each item whose CI still runs without one. That watcher updates the item but can't wake a session. The same path covers a session the user closed.
- **Own watchers are blocked by a hook, not by a rule in CLAUDE.md** — a PreToolUse hook denies `gh run watch` and `gh pr checks --watch`, and the reason says the inbox already watches. The sync hook's `additionalContext` after a push covers improvised loops.

**Panel**

- **The caption is "Inbox", from the page's `<title>`.** The limits table's first heading changes from "Weekly" to "Limits". "Needs you" goes away.
- **The inbox scrolls by itself,** so the limits always stay in view.
- **Done goes through a custom command,** `Inbox Done`, which setup adds to `keymap.conf` with no shortcut. A panel page can't write files. The other route, a page calling `session.new` with a command, was tried: it works, but a row flashes for a second and the session lands in the recently closed list.
- **The skill is renamed to `/agterm:sidebar-panel`,** a major version bump. The data folder and `limits-panel.py` keep their names, because the statusline plugin writes to that folder and users' `hooks.conf` names that script.
- **The inbox is active only once the panel is set up,** so the hooks do nothing for users without it.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- GitHub only, through `gh`. macOS system Python 3.9, standard library only, like `limits-panel.py`.
- Limits keep working with no `gh`, no network and no items.
- Hooks never fail a push or show an error for it. A failed GitHub call keeps the item's last state.
- Not included: pushes from a plain terminal or from Codex, review comments, notifications, automatic removal.

## Traps

- agterm allows one panel per window, and `sidebar panel open` replaces it. The height is shown at most 40% of the sidebar (`agterm` reference, "Sidebar panel").
- The panel's page is a separate copy in each window. Removing an item in one window has to show in the others through the data file.
- `keymap.run` passes no arguments, so the title carries the id. Two quick clicks would overwrite each other: send the next one only after the first item has left the data file. The command gets the window in `AGT_WINDOW_ID`. `tree` reports title changes live (tested on 0.48.0).
- `keymap.run` needs a session and defaults to the window's selected one. A window with none refuses it, so the page must put the row back.
- A page can run commands. Branch names and PR titles are untrusted: use `textContent`, accept only `https://` links, and accept only a hex id in the done script.
- Watchers from several sessions write at the same time. Give each item its own file, written atomically, and build the page's data file from them. A watcher must not recreate an item the user has deleted.
- `mailbox-chat.py` (`Waiter`) hands over mail only between turns and tracks a busy mark for it. The docs don't say what `asyncRewake` does with exit 2 in the middle of a turn. Test it before relying on it.
- The docs don't say whether an async hook survives when an interactive session closes. The refresh on agterm's status event has to finish the job either way.
- PostToolUse fires after a successful call; failures have their own event. A successful `git push` can still push nothing, delete a branch, push only tags or be a dry run. Compare the upstream commit with the item instead of trusting the command text.
- `git -C <dir> push` pushes another folder's repo, so the hook's `cwd` can be the wrong one.
- The hook's `if` filter is best-effort by its docs. The script must check the command itself.
- `hooks.json` also runs in Codex, and a headless `claude -p` inherits `AGTERM_*`. `git-info.sh` shows the `CLAUDE_CODE_ENTRYPOINT` check.
- agterm runs one process per `hooks.conf` line at a time and queues the rest, and it shows a banner when a hook fails. The refresh must be short, run at most once a minute, and exit 0.
- With agterm's "Live sessions" restore mode, shells and Claude survive an agterm restart; in the other modes they end (`agterm` skill, "Restore modes"). A saved watcher pid may belong to another process by then, so checking that the pid exists is not enough.
- `add_hook_line` in `limits-panel.py` replaces any `status` line that names `limits-panel.py`. A second line for the inbox must not match that.
- `approve-overlay.sh` approves only `limits-panel.py setup`, and tests pin its behavior.

## Definition of Done

- [x] A push adds one item; a second push to the branch updates it; a push of nothing, tags, a deletion or a dry run changes nothing — proof: tests with a temporary git remote
- [x] CI states are right: no jobs, running, running with a failure, passed, failed, late jobs, timeout, replaced commit, GitHub errors — proof: tests with a fake `gh` that plays back responses
- [x] The "changed" time moves only for the events listed in Decisions — proof: tests
- [x] An item marked done stays gone while its watcher still runs — proof: test
- [x] After an agterm restart during a CI run, the item is still there, reaches its final state with no agent turn, and its row still selects the session — proof: tests for the refresh with a dead watcher, and a real restart
- [x] Hooks stay silent and exit 0 without the panel, outside agterm, in Codex and in `claude -p` — proof: tests
- [x] `gh run watch` and `gh pr checks --watch` are denied when the panel is set up, and plain `gh pr checks` is not — proof: tests
- [x] Setup adds the keymap and hook lines once, keeps the user's other lines, and passes `agtermctl keymap check` — proof: tests, and a second run that changes nothing
- [x] The panel matches the mock with real items — proof: the user looks at it in agterm
- [ ] The ✓ removes an item in every window, with no flash and no stray session — proof: click it with two windows open
- [x] Clicking a row selects its session, also in another window — proof: click it
- [x] A real failing push wakes the session, both idle and in the middle of a turn, and Claude proposes a fix without pushing — proof: a throwaway branch with a broken check
- [x] The item goes from branch name to PR, and shows the merge — proof: the same throwaway branch, with a PR the user merges

## Work order

1. Test the two unknowns first: `asyncRewake` in the middle of a turn, and after the session closes. If the wake-up is unreliable, stop and tell the user.
2. Item store and GitHub polling, with tests.
3. Hooks.
4. Page, setup and the done command.
5. Live checks.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] linter passes: the same script and the checks in `.github/workflows/test.yml`
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: the panel section, the skill table, the approve hook, the new hooks, and the GitHub access through `gh`
- [x] agterm version is a major bump, with a `CHANGELOG.md` entry that names the skill rename
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- After the push, update the plugin and run `/agterm:sidebar-panel` once on each machine.
