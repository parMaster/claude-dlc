# Keep new code in existing files

**Goal:** Agents put new functions and tests into the existing file for the area, instead of a new single-function file.

**Kind of change:** feature

## Intent

Implementer agents often create a new file for one small function or one test: `internal/handlers/<specific case>.go`, `<case>_test.go`. The code belongs in a file that already exists. Today the user catches this by hand, by denying the Write or by cleaning up the branch later. A manual deny costs about 2k tokens, because the agent has already written the whole file into the Write call.

The fix has two layers:

```
plan carries the placement rule  ──►  agent reads the existing file first  ──►  Edit         (cheap)
rule missed or ignored           ──►  Write of a new file  ──►  hook denies once  ──►  Edit   (backstop)
```

1. Every plan carries the same placement rule, so the implementer sees it before writing code. The Wrap-up has the implementer check its added files against the rule.
2. A `global-rules` PreToolUse hook catches the rest. It denies the first Write of a new source file, lists the sibling files, and lets a second try through.

## Decisions

- **The plan states a rule, not a file list** — the planner works with limited information and must not decide where code goes. The implementer decides, with the code in front of it. The plan only makes sure the rule is in front of it too.
- **The rule is a fixed line in the template's Constraints section** — the planner copies it as is; it adds no planning work. Wording: "New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case."
- **The Wrap-up check runs at the end, by the implementer** — it lists the files the change adds and moves any single-function file into an existing one. At that point the implementer knows the code, so the judgment is cheap.
- **Plan line is the main fix, the hook is the backstop** — only a rule seen before the Write saves tokens. The hook deny costs the same as a manual deny; it saves the user's attention, not tokens.
- **No new prose rule in `global-rules/CLAUDE.md`** — the hook's deny message carries the rule exactly when it applies. A prose rule loads into every session, and agents already ignore the same advice given by hand.
- **Hook denies once per path, per session, then allows** — a legitimate new file (a new handler with its own test) must stay possible without the user's help. `ask` was dropped: it stalls an implementer that runs unattended. A hard deny was dropped: it has no way out.
- **Only files that existed before the branch count as siblings** — that is, files tracked at the merge-base of `HEAD` and the default branch, or at `HEAD` on the default branch itself. Bootstrapping a project creates dozens of files with one plan. Counting files the agent just wrote would deny almost every one of them. With this rule, a fresh repo (no commits) and a new dir on a branch get no denies at all.
- **Hook allows at once a Go `X_test.go` when `X.go` is new on the branch** — a new source file's own test is the expected pair, not a stray test file. This follows from the sibling rule: a new `X.go` doesn't count as a sibling.
- **Stronger deny for a new test file in a dir that already has tests** — this is the most common case. The message names the existing test files and says a new test goes into one of them.
- **Scope of the hook: new source files inside a git work tree, not ignored by git** — the same extension list as `block-comment-refs.sh`, minus config formats (`yaml`, `yml`, `toml`, `tf`, `sql`). Markdown, JSON and files under ignored dirs like `tmp/` pass. A dir with no other source files passes, because there is nothing to compare with.
- **The deny message asks the agent to say in chat why no existing file fits before it retries** — this makes the retry a choice the user can see, not a reflex.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- The plan skill's rule against file lists and code stays as it is.
- Creating files through Bash (`cat > file`, `tee`) is not caught. Agents almost always use Write.
- A duplicated helper inside an existing file is not caught. Nothing here detects duplicates.
- Codex does not run Claude Code hooks; only the plan's rule reaches it.
- Edit and MultiEdit never create files, so the hook only looks at Write.

## Traps

- The hook needs state across calls to know a path was already denied. Hook input carries `session_id`; key a marker by session and path under `${TMPDIR:-/tmp}`. Without the session in the key, a deny in one session would unlock the path for all later sessions.
- `block-comment-refs.sh` already runs on the same `Edit|Write|MultiEdit` matcher (`plugins/global-rules/hooks/hooks.json`). The new hook must exit silently for Edit and MultiEdit, like that script does for tools it ignores.
- The default branch name varies (`main`, `master`, `develop`). Resolve it from `origin/HEAD` (`git symbolic-ref refs/remotes/origin/HEAD`), and fall back to `HEAD` when there is no remote. A repo with no commits has no `HEAD` either, so `git ls-tree` fails there; treat that as "no siblings".
- At Wrap-up the work is not committed yet. Added files show as untracked (`??`) or staged (`A`) in `git status --porcelain`, not in a branch diff. The moved plan in `docs/plans/completed/` also shows up as added and is expected.

## Definition of Done

- [x] The `plan` skill's template has the placement rule as a fixed line in Constraints — proof: read `plugins/planning/skills/plan/SKILL.md`
- [x] The template's Wrap-up has the added-files check from Decisions — proof: read the template
- [x] The hook denies the first Write of a new `.go` file in a dir with `.go` files tracked before the branch, and the message lists those files — proof: case in `tests/run.sh`
- [x] Bootstrap passes silently: a repo with no commits, and a second new file in a dir whose only other files are new on the branch — proof: cases in `tests/run.sh`
- [x] A second Write of the same path in the same session goes through; the same path in another session is denied — proof: cases in `tests/run.sh`
- [x] A new `_test.go` in a dir with test files gets the stronger message that names them — proof: case in `tests/run.sh`
- [x] `X_test.go` passes at once when `X.go` is new on the branch — proof: case in `tests/run.sh`
- [x] These pass silently: an existing file, a Markdown or JSON file, a git-ignored path, a path outside a git repo, a dir with no other source files, Edit and MultiEdit calls — proof: cases in `tests/run.sh`
- [x] The hook is registered in `plugins/global-rules/hooks/hooks.json` and documented in README.md's hook table — proof: read both
- [x] `planning` bumps to 3.10.0 and `global-rules` to 2.5.0, with CHANGELOG.md entries — proof: read the plugin.json files and CHANGELOG.md

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] added files (`git status --porcelain`, `??` and `A`) are each a new unit, not one function or test that fits an existing file
- [x] README.md / CLAUDE.md updated if behavior or patterns changed
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move
