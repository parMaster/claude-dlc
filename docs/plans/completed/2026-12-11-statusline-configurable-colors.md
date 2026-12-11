# Statusline: configurable colors and NO_COLOR

**Goal:** Let users override every color in the Claude status line and turn all color off with `NO_COLOR`, without changing today's look.

**Kind of change:** feature

## Intent

GitHub issue #1 says the bold arrow, the bold `git:(` wrapper and the red branch are too loud in some terminal themes. Today every color is a hardcoded escape code in `plugins/statusline/scripts/statusline.sh`. The script gains two inputs:

- `NO_COLOR` — when set to a non-empty value, the line prints with no escape codes at all (per no-color.org).
- `CLAUDE_STATUSLINE_COLORS` — `key=sgr` pairs joined by `:`, like `LS_COLORS`/`GREP_COLORS`. Each pair overrides one segment. Segments left out keep today's color.

With neither variable set, the output stays byte-for-byte the same as now.

## Decisions

- **One env var with SGR pairs** — familiar from `LS_COLORS`/`GREP_COLORS`. It lets one value set both bold and color (`1;32`). Dropped: reading the zsh theme (the script runs in bash with no access to the prompt, and `zsh -ic` on every refresh costs hundreds of ms); a config file (more to document, and nothing else in the plugin reads one).
- **Keys and defaults** — one key per code the script uses today:

  | Key | Default | Covers |
  |---|---|---|
  | `arrow` | `1;32` | `➜` |
  | `dir` | `0;36` | directory name |
  | `git` | `1;34` | `git:(` and `)` |
  | `branch` | `0;31` | branch name |
  | `dirty` | `0;33` | `✗` |
  | `sep` | `2` | `│` between segments |
  | `model` | `2` | model name |
  | `ctx` | `2` | `ctx N%` at 30% or below |
  | `ctx_warn` | `0;35` | `ctx N%` above 30% |
  | `cache` | `2` | `cache Nm` and `cache cold` |
  | `cache_warn` | `0;33` | `cache Nm` at 5m or less |
  | `limits` | `2` | usage pair and reset time |

- **Value rules** — a value must match `^[0-9;]*$`. An empty value (`arrow=`) prints that segment plain, as `ESC[m` (a reset). A missing escape would let the color before it bleed in, for example into the branch inside `git:(`. A pair with an unknown key, no `=`, or a value with other characters is ignored, and that segment keeps its default. The script never fails or prints an error on a bad pair, because a broken status line is worse than a wrong color.
- **`NO_COLOR` wins** — when it is non-empty, `CLAUDE_STATUSLINE_COLORS` is not read.
- **How users set it** — README points to the `env` block in `~/.claude/settings.json`. It does not suggest prefixing the `statusLine.command` (see Traps).
- **Version** — statusline 1.2.2 → 1.3.0, a new feature.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- Default output must not change. The text, the spacing and every escape code stay as they are when neither variable is set.
- The Codex footer (`setup-codex.sh`) is out of scope. Codex draws its own colors.
- No new subprocess per segment. The script runs on every refresh, so parse the variable with bash builtins.
- The backlog item `statusline-cache-countdown-stuck-at-5m` is about what the cache segment shows, not its color. It stays as it is.

## Traps

- macOS `/bin/bash` is 3.2, and `setup.sh` writes `bash <script>` as the command. So `bash` resolves through `PATH` and may be 3.2: no `declare -A`, no `${var,,}`. (`plugins/statusline/scripts/setup.sh`)
- The current colors live inside printf **format strings** as `'\033[...m'`, and printf turns `\033` into ESC there. A color moved into a `%s` argument prints a literal `\033`. Either build the escape with a real ESC byte or keep it in the format string. A user value must never land in a format string, because a stray `%` would break the line. The value rule above blocks `%`, but keep the escape out of the format anyway. (`statusline.sh`, the `ctx_color` and `cache_color` printf calls)
- The git segment switches colors three times in one printf: wrapper, branch, wrapper again. Both `git:(` and `)` take the `git` key. (`statusline.sh`, the `git_branch` block)
- `setup.sh` rewrites `statusLine.command` whenever it contains `/plugins/` but isn't exactly `bash <stable path>`. A command prefixed with `CLAUDE_STATUSLINE_COLORS=... bash ...` gets overwritten on the next plugin update. That is why the README points to `env` instead. (`setup.sh`, the `CURRENT` checks)
- `NO_COLOR=` (set but empty) must **not** turn color off. The no-color.org spec says "present and not an empty string".
- Existing tests in `tests/run.sh` (section `statusline/statusline.sh`) match text only. So they won't catch a lost or changed escape code. The new tests must compare escape codes.

## Definition of Done

- [x] With neither variable set, the output for a full input (dir, dirty branch, model, ctx above and below 30%, warm/low/cold cache, limits) matches today's output exactly — proof: a test compares against the output of the script at `HEAD`, or against a stored expected string with the escapes in it.
- [x] `NO_COLOR=1` gives output with no ESC byte, and the visible text is the same as the colored output — proof: tests in `tests/run.sh`.
- [x] `NO_COLOR=` (empty) still gives colored output — proof: test.
- [x] `CLAUDE_STATUSLINE_COLORS="arrow=32:git=34"` changes only the arrow and the wrapper. Other segments keep their defaults — proof: test checks `ESC[32m➜`, `ESC[34mgit:(` and an untouched default such as `ESC[0;36m` for the dir.
- [x] Each of the 12 keys in the Decisions table changes its segment — proof: tests, including `ctx_warn` and `cache_warn` in their warn state.
- [x] `arrow=` prints the arrow plain, after a reset `ESC[m` — proof: test.
- [x] Bad pairs (`foo=1`, `arrow`, `arrow=1;3x`, `arrow=%s`) are ignored, and the line still renders with defaults — proof: test, exit code 0.
- [x] The script runs under bash 3.2 syntax — proof: no associative arrays or bash-4 expansions in the diff; on macOS, run the tests with `/bin/bash`.
- [x] README's statusline section documents `NO_COLOR`, `CLAUDE_STATUSLINE_COLORS`, the key table with defaults, a short SGR cheat sheet (`0`, `1`, `2`, `30`–`37`, `90`–`97`), and an `env` example for `settings.json` that tones down the bold parts.
- [x] `plugin.json` is at 1.3.0, and `CHANGELOG.md` has `## statusline 1.3.0 - <date>`.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] linter passes: no linter in CI; run `shellcheck plugins/statusline/scripts/statusline.sh` if it's installed
- [x] each added file (`git status --porcelain`, `??` and `A`) is a new unit; move one more function or test that fits an existing file into that file
- [x] README.md / CLAUDE.md updated if behavior or patterns changed
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- Check by hand that an `env` entry in `~/.claude/settings.json` reaches the status line command, by setting `NO_COLOR` there and relaunching.
- Prepare muted examples for the issue reply. Propose 2–3 `CLAUDE_STATUSLINE_COLORS` values, such as "no bold" (`arrow=32:git=34`), "all dim" (every key `2`), and `NO_COLOR=1`. Show the user each config one at a time, so they can set it and take a screenshot.
- Push, then draft the reply on issue #1: one section per example, with its `env` block and the user's screenshot. Show the draft to the user before posting it or closing the issue.
