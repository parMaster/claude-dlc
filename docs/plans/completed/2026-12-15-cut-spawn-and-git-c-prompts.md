# Cut the spawn-session and `-C <dir>` permission prompts

**Goal:** Stop two permission prompts that come up again and again: spawning an agterm session, and `git`/`make`/`go` with `-C <current dir>`.

**Kind of change:** feature

## Intent

Two Bash calls ask for approval on almost every use, and "don't ask again" never helps:

- **Spawn session.** The skill runs `bash "<plugin cache>/agterm/<version>/scripts/agterm-spawn.sh" "<cwd>" "<name>" "<prompt file>"`. A saved rule pins the version, the session name and the prompt file, so it never matches the next call. The same goes for `codex-spawn.sh`.
- **`-C <current dir>`.** Claude adds `-C` with the directory it is already in. Allow rules like `Bash(git fetch:*)` or `Bash(make test:*)` don't match `git -C /path fetch` or `make -C /path test`, so a harmless command asks. `git`, `make` and `go` all take `-C <dir>` this way.

The agterm hook `approve-overlay.sh` already approves plain calls of `overlay.sh`, `webrev.py` and `mailbox-chat.py`. It gains a branch for the two spawn scripts. strict-bash gains a hook that denies `git`, `make` or `go` with `-C` when the path is the current directory. The denial tells Claude to drop `-C`, so the retry matches the allow rules.

## Decisions

- **Spawn scripts only, not handoff.** `agterm-handoff.sh` starts Claude in auto mode, and `codex-handoff.sh` starts Codex with `danger-full-access`. The user chose to keep the prompt there, as a check before a session that edits without asking.
- **Approve only a strict shape.** Both spawn scripts type their 4th argument raw into the new session's shell (`printf 'claude %s ...'`). An argument like `--model x; curl evil` would run there. The hook approves only this shape:
  - 3 or 4 arguments, each in double quotes;
  - no `$`, backtick, `;`, `|`, `&`, `<`, `>`, `\`, `"` inside an argument, and no newline or CR anywhere;
  - the 4th argument, if present, is empty or exactly `--model <name>`, where the name matches `[A-Za-z0-9._-]+`.

  Anything else gets no output, so the normal prompt still shows. `--permission-mode` and `--dangerously-skip-permissions` are left to the prompt on purpose.
- **Script path checks stay as they are.** The new branch uses the existing `strip_prefix` helper, which accepts the absolute `$CLAUDE_PLUGIN_ROOT` path or the literal `${CLAUDE_PLUGIN_ROOT}` form. A file with the same name elsewhere is not approved.
- **Deny `-C` only for the current directory.** The new hook denies when the `-C` path resolves to the hook input's `cwd`. For `git` only, the toplevel of the repo that `cwd` is in also counts. For `make` and `go`, the toplevel from a subdir reads a different Makefile or package set, so dropping `-C` would change the command. `-C` on another directory is a real use (the plan skill runs `git -C` from a parent folder), so it passes. Dropped alternative: deny every `-C`. That blocks real cross-repo work.
- **`git`, `make` and `go` only.** These three use `-C` to mean "run in this directory", and they match the user's Go repos. `tar -C` stays out, because there it sets the extract target and changes what the command does. Other tools (`pnpm`, `ninja`) can join later if they show up.
- **Same mode rule as block-escaped-space.** The hook stays silent in `bypassPermissions` and `auto` modes, because those modes don't prompt for Bash, so a retry gains nothing.
- **The denial message is the teaching.** It names the tool and says the command already runs in that directory, so Claude should run it without `-C`. A rule in global CLAUDE.md prose is not added (harness before prose).

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- The new `-C` hook is a new unit, so it gets its own script in `plugins/strict-bash/scripts/` and its own entry in that plugin's `hooks.json`.
- `approve-overlay.sh` never denies; that stays true.
- No change to the spawn or handoff scripts, or to the skills that call them.

## Traps

- `approve-overlay.sh` reads stdin with `jq` directly. The new `-C` hook needs `.cwd` and `.permission_mode` as well as the command, so it reads stdin once into a variable, like `block-escaped-space.sh` does.
- The test helper `run_hook` in `tests/run.sh` sends only `{tool_input:{command}}`. Tests for the `-C` hook must build their own input with `cwd` and `permission_mode`.
- `block-chained.sh` already denies chains, but pipes into filters pass. So `git -C <cwd> log | head` reaches the new hook, and it must still deny. Only the first command of a pipe matters.
- Each tool puts `-C` in a different place:

  | tool | where `-C` goes | spellings | a `-C` elsewhere |
  |------|-----------------|-----------|------------------|
  | `git` | among global options, before the subcommand (`git --no-pager -C <dir> log`) | `-C <dir>` | a different flag (`git commit -C <commit>`); ignore it |
  | `make` | anywhere among the arguments (`make test -C <dir>`) | `-C <dir>`, `-C<dir>`, `--directory=<dir>`, `--directory <dir>` | — |
  | `go` | first flag after the subcommand (`go test -C <dir> ./...`) | `-C <dir>`, `-C=<dir>` | go rejects it, so no decision is needed |

- GNU make applies several `-C` flags one after another, each relative to the last. With more than one `-C`, the hook gives no decision.
- The `-C` path can be relative (`.`, `..`), quoted, or start with `~`. The hook resolves it against `cwd` before it compares. On macOS `/tmp` resolves to `/private/tmp`, so compare resolved (`pwd -P`) paths on both sides. A path that doesn't exist gets no decision.
- `cwd` in a test may not be a git repo. Then only the exact-cwd comparison applies.

## Definition of Done

- [x] A plain spawn call is approved for both scripts, with and without `--model <name>`, in both path spellings — proof: `tests/run.sh` allow cases, including the exact command from the user's prompt shape.
- [x] A spawn call outside the shape gets no decision — proof: `tests/run.sh` cases with `; rm`, `&&`, `$(...)`, backticks, a newline, `--permission-mode auto`, `--model "x; y"`, 2 or 5 arguments, an unquoted argument, and a same-named script outside the plugin root.
- [x] Handoff scripts still get no decision — proof: `tests/run.sh` case for `agterm-handoff.sh` and `codex-handoff.sh`.
- [x] `git -C <cwd> fetch`, `git -C . status`, `git --no-pager -C "<cwd>" log | head`, and `git -C <repo toplevel>` from a subdir are denied with a message that says to drop `-C` — proof: `tests/run.sh` deny cases.
- [x] `make -C <cwd> test`, `make test -C .`, `make -C<cwd> lint`, `make --directory=<cwd> test`, `go test -C <cwd> ./...` and `go build -C=. ./cmd/x` are denied — proof: `tests/run.sh` deny cases.
- [x] `git -C <other repo> status`, `make -C <other dir> test`, `go test -C <other dir> ./...`, `git commit -C HEAD`, `make -C a -C b`, `tar -C <cwd> -xf x.tar`, `git status`, a missing `-C` path, and any `-C <cwd>` call in `auto` or `bypassPermissions` mode get no decision — proof: `tests/run.sh` cases.
- [x] agterm and strict-bash get a minor version bump and CHANGELOG entries — proof: `plugin.json` versions and `CHANGELOG.md` headings.
- [x] README describes the spawn approval in the agterm hook row and adds a strict-bash row for the new hook — proof: README diff.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] linter passes: `shellcheck` on the changed scripts, if installed
- [x] each added file (`git status --porcelain`, `??` and `A`) is a new unit; move one more function or test that fits an existing file into that file
- [x] README.md / CLAUDE.md updated if behavior or patterns changed
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- Push, then run `/plugin marketplace update` and `/reload-plugins` so the installed agterm and strict-bash pick up the change.
