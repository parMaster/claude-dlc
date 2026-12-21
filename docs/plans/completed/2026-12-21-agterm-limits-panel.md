# agterm limits panel

**Goal:** an agterm sidebar panel shows weekly and 5-hour usage for each Claude account and Codex on the machine, with a pace marker, plus a trial "Needs you" count.

**Kind of change:** feature

## Intent

Today the weekly limit shows only in each agent's status line, and the user works out the daily budget in their head: "reset is Wednesday evening, so I can use up to 70% today." agterm 0.48 added `agtermctl sidebar panel`, an HTML page docked at the bottom of the sidebar. We fill it with one row per account: a 7-day bar with day marks and a "now" marker, the 5-hour percent, and the time to the weekly reset. A machine may have Claude only, Codex only, or both, and shows only the rows it has. A "Needs you" section counts blocked and finished agents across all windows. It is a trial: the user decides later whether to keep it.

The approved look is the mock at `tmp/limits-mock/limits.html` (open it in the panel to compare):

```
WEEKLY            7D    5H   RESETS
claude  ▓▓▓▓▓│░░  53%   33%   3d4h     │ = now: share of the week gone
codex   ▓▓│▓░░░░  20%    4%   6d3h     6 faint marks split the bar into 7 days
cld3    ▓░│░░░░░   9%    –    5d7h     dim row = stale data
──────────────────────────────────
NEEDS YOU                     13:27
Blocked                          1
Done, not seen                   2
```

## Decisions

- **Data flow** — three writers, one reader:

  ```
  Claude status line ─▶ <data>/claude-<label>.json   (only when <data> exists)
                                      │
  agterm "status" event ─▶ hooks.conf ─▶ limits-panel collect ─▶ <data>/limits.js
                                      │                                 │
  ~/.codex/sessions newest rollout ───┘          page (--js) re-reads it on a timer
                                                 page asks agterm for the tree → Needs you
  ```

  `<data>` is `${XDG_STATE_HOME:-$HOME/.local/state}/claude-dlc/limits-panel/`. The page and `limits.js` live there, so the panel path survives plugin updates and `--cwd <data>` covers both.
- **Refresh trigger: an agterm `on status` hook** — chosen by the user. Each agent turn start and end, Claude or Codex, reruns the collector. It works on any mix of agents. Claude numbers can lag one turn, because the status line may render after the `completed` event. Dropped: running the collector from the Claude status line (a Codex-only machine never refreshes), and a launchd timer (one more thing installed, running when no agent does).
- **Claude data comes from the status line** — it is the only place Claude Code hands out `rate_limits`. The status line writes `seven_day` and `five_hour` plus the write time, atomically, and only when `rate_limits` is present and `<data>` exists. Users without the panel get no files and no extra cost.
- **Account label** — the basename of `CLAUDE_CONFIG_DIR` (default `~/.claude`) without its leading dot, so `~/.claude` → `claude` and `~/.claude-work` → `claude-work`. Codex is one row labeled `codex`, from `CODEX_HOME` (default `~/.codex`).
- **Codex weekly is the window with `window_minutes == 10080`** and 5-hour is `300`, picked by length, not by the `primary`/`secondary` name.
- **Page math runs in the page** — countdowns, the now marker (`1 − (resets_at − now) / 7 days`) and staleness are computed from epochs in the browser, so they stay right between collector runs.
- **Colors** — the 7d bar is green below 70%, yellow from 70% and red from 90%. The 5h text is dim, yellow from 70% and red from 90%. All colors come from the `--agterm-*` theme variables.
- **Stale** — a row whose data is older than 1 hour is dim, with the write time in its tooltip. A window whose `resets_at` has passed shows 0% with no marker and `–` for resets, since a new window has started.
- **Needs you** — `blocked` and `completed` session counts summed over every open window (`window.list`, then `tree` per window), polled every few seconds. "Blocked" is red when above 0. A click on either row runs `session go next-attention`. The header time is when the collector last wrote `limits.js`. GitHub/GitLab rows from the developer's screenshot are out of scope.
- **Setup is the `limits-panel` skill in the agterm plugin** — `/agterm:limits-panel` runs one script command: create `<data>`, copy the page, add the `on status` line to `hooks.conf` and reload hooks, collect once, and open the panel in every open window, sized to the rows found. Rerunning it is safe and refreshes the page and height. On a Codex-only machine, the user runs the same script from a checkout. The hook line then points to that script's own path.
- **Hook line path** — when run from the plugin cache, the line points to the marketplace copy, the same way `plugins/agterm/scripts/setup.sh` does for `mailbox-chat.py`, so version bumps don't break it.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- The status line's visible output does not change.
- No removal command: closing the panel uses its header button, and README says which `hooks.conf` line to delete.
- New windows don't get the panel by themselves; rerunning the skill adds it.
- No support for more than one Codex home.

## Traps

- Claude Code sends `rate_limits` only to Pro/Max/Ultra subscribers and only after the first API response. Each window may be missing, and a window is dropped once its `resets_at` passes. The status line must not overwrite a good file with a partial or empty one (Claude Code statusline docs, `rate_limits`).
- The status line runs on every render in every session. The write must stay one `jq` plus a `mv`, skipped entirely when `<data>` is missing (`plugins/statusline/scripts/statusline.sh`).
- Codex writes `rate_limits` inside `event_msg` records of type `token_count`, many per file. The collector needs only the last one in the newest `rollout-*.jsonl` under `sessions/YYYY/MM/DD/`. Read from the newest day dir backwards, not a full tree walk.
- Codex status events reach agterm only when Codex runs without the shared app-server daemon (agterm troubleshooting, "agent-status glyph updates the wrong session"). If they don't arrive, the codex row goes stale and dim. That is visible, not wrong.
- A `hooks.conf` hook gets the event on stdin and `AGT_SOCKET` in env, and runs one process per line, with no timeout. The collector must finish fast, and its exit status must be 0 when a source is missing, or agterm banners the failure (agterm reference, "hooks").
- `agtermctl` never reads `AGTERM_SOCKET`; every call passes `--socket` (`plugins/agterm/scripts/setup.sh`).
- A panel page takes clicks but never the keyboard, and runs its scripts again at each launch. A page without `--cwd` reads no files (`agtermctl help sidebar panel open`).
- The `approve-overlay.sh` PreToolUse hook auto-approves only known script forms. The skill's command needs a case there, or every run prompts (`plugins/agterm/scripts/approve-overlay.sh`).

## Definition of Done

- [x] The status line writes `claude-<label>.json` with both windows and a timestamp when `<data>` exists; it writes nothing when `<data>` is missing or `rate_limits` is absent, and keeps the old file then — proof: `tests/run.sh` cases with a temp `XDG_STATE_HOME`.
- [x] The label follows `CLAUDE_CONFIG_DIR` — proof: run.sh case with a custom config dir.
- [x] The collector merges every Claude file and the newest Codex record into `limits.js`, picks windows by length, and skips missing sources — proof: `tests/test_limits_panel.py`, run by run.sh, for Claude-only, Codex-only, both, and neither, on fixture files.
- [x] The collector exits 0 and prints nothing on stdout in every case above — proof: the same unit tests assert it.
- [x] Setup adds the `on status` line once, pointing to the marketplace path from a cache install, and to its own path otherwise — proof: unit tests with a fake `agtermctl` and a temp `XDG_CONFIG_HOME`, run twice.
- [x] ➕ Codex has no marketplace copy: the hook names the cached script there, and rerunning setup replaces a limits line that names another path — proof: unit tests.
- [x] The skill's command runs without a permission prompt — proof: run.sh case on `approve-overlay.sh`.
- [x] The panel matches the mock with real data: day marks, now marker, colors, stale dimming, Needs you counts — proof: opened in agterm from sandbox folders, `sidebarPanel.state` read `loaded`, and the user confirmed the look and the bottom margin.
- [ ] The panel updates after an agent turn without a manual reload — proof: note the 5h percent, finish a Claude turn, and watch the row change. ⚠️ Needs the pushed version installed, so the hook line and the status line come from the marketplace copy.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] linter passes: `shellcheck plugins/statusline/scripts/*.sh plugins/agterm/scripts/*.sh`
- [x] each added file (`git status --porcelain`, `??` and `A`) is a new unit; move one more function or test that fits an existing file into that file
- [x] README.md (agterm and statusline sections) and both plugin READMEs: what the panel shows, the agterm 0.48 requirement, the Codex-only setup, the `hooks.conf` line
- [x] agterm plugin.json minor bump, statusline plugin.json minor bump, CHANGELOG entries
- [ ] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [ ] single commit: all changes + plan move
