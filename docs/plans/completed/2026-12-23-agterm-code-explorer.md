# Code explorer in an agterm overlay

**Goal:** One key opens a read-only code explorer over the current agterm session: file tree, highlighted code, rendered markdown, and staged/unstaged diffs.

**Kind of change:** feature

**Execution:** fresh session, because the plan is self-contained and the planning conversation is already long. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

Reading a few lines of code or checking the staged diff now means opening VS Code, which costs too much memory, or revdiff, whose TUI is awkward for browsing. The agterm plugin already has webrev, whose look the user likes, but it shows one file at a time. This adds an explorer with the same look that covers the whole repo. It is mainly for Go and markdown.

```
key in keymap.conf
   └─> explorer.py ──> finds the repo root of the session's folder
          ├─> HTTP server on 127.0.0.1, random port and token
          ├─> agtermctl session overlay open --url ... --js --chromeless
          └─> exits once the overlay is gone

page ──/tree──> git ls-files + git status
     ──/file──> file text        → code, or rendered markdown
     ──/diff──> git diff [--cached] → unified diff
```

```
┌ repo / internal / api / handler.go            main   Files | Changes  ✕ ┐
│ ▾ internal        │  41  func (h *Handler) Get(...) {                   │
│   ▾ api           │  42      ...                                        │
│     handler.go  M │                                                     │
├───────────────────┴─────────────────────────────────────────────────────┤
│ j/k move  h/l fold/open  tab pane  / find file  d diff  z wrap  q close │
└─────────────────────────────────────────────────────────────────────────┘
```

## Decisions

- **A small Python server, opened with `--url`** — folders and diffs are read when clicked, so a big repo opens fast. A static `--html` page was dropped: it cannot run git, and embedding the whole repo would be slow and stale. As a bonus, a `--url` page has no bridge to agterm, so repo content can never run agterm commands.
- **Python standard library only** — webrev already needs only Python, so there is nothing to install or build. A Go binary was dropped because the plugin would have to ship or compile it.
- **The first version is read only** — notes and code navigation come in later iterations. Until then, webrev and revdiff keep the notes.
- **Two sidebar views** — *Files* is the whole tree with change marks. *Changes* lists Staged, Unstaged and Untracked files. A file with both staged and unstaged edits appears in both groups, and each entry opens its own diff.
- **Unified diff with old and new line numbers** — it fits a floating panel. Side-by-side was dropped for the first version.
- **Markdown opens rendered**, and one key switches to its source.
- **webrev and the explorer share code** — the theme colors, the highlight colors and the pure rendering functions move from `page.html` into shared assets that both pages use. Copying them was dropped because the two looks would drift apart.
- **Git decides what the tree shows** — tracked plus untracked files, without ignored ones. A key shows ignored files, and loads them per folder. `vendor/` starts folded.
- **Data refreshes when the page gets focus, and on `r`** — no file watcher. A refresh keeps the open file, the scroll position and the unfolded folders.
- **Started from a key, not a skill** — README gives the `keymap.conf` line and suggests `cmd+shift+e`. A skill would cost context in every session, and Claude does not need to open this.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- webrev and annotate must look and behave exactly as before.
- The server listens on 127.0.0.1 only. It refuses a request with a wrong token or a foreign `Host` header, and any path that resolves outside the repo, symlinks included.
- The server never changes the repo or the index.
- No personal paths or key choices in the plugin; the key is only a README example.
- Planned for later iterations, so not built now: notes on code and diff lines, text search across the repo, go to definition. Two things keep the way open. Every code and diff row carries its file, its line number and, in a diff, its old or new side. The page can also open a given file at a given line. Add no other hooks for them.
- Out of scope: editing, commit history, side-by-side diffs, folders outside a Git repo.

## Traps

- agterm runs a key's command outside a login shell, and `/usr/bin/python3` is 3.9. `webrev.py` uses `str | None` in dataclasses, which fails there. Write the explorer to run on 3.9, or extend PATH as the user's existing webrev key does.
- A key's command gets `$AGT_SESSION_ID`, `$AGT_SESSION_PWD` and `$AGT_SOCKET`, not the `AGTERM_*` names that `webrev.py` reads. `agtermctl` never reads a socket variable, so `--socket` must be passed (`plugins/agterm/scripts/webrev.py`, `agtermctl`).
- `session overlay result --page` is documented only for `--html` pages. To learn that the explorer closed, look for the page id under `htmlOverlays` in `agtermctl tree --json`. Without `--window`, `tree` covers only the frontmost window, so a missing id there does not mean the page closed.
- An overlay can be hidden and shown again. Don't stop the server just because the page went quiet; WebKit may pause a hidden page's timers.
- `window.close()` may be refused by the web view, and a `--url` page has no bridge to close itself. `q` needs a fallback: the server runs `agtermctl session overlay close`.
- `--chromeless` with `--url` works only on `127.0.0.1`, `::1` or `localhost`, and not together with `--navigation`.
- A `--url` page gets the `--agterm-*` color variables but no default background or text color. It picks up a theme change only on its next load.
- The render functions in `page.html` read page-level variables (`renderMarkdown` uses `data` and `srcLines`), so they need parameters before they can be shared.
- webrev shows non-markdown files without highlighting: `page.html` passes an empty language to `codeHTML`. The explorer has to map file names to languages itself. The bundled highlighter has Go, YAML, JSON, SQL, shell and Makefile, but not Dockerfile or `go.mod`; those show as plain text.
- `build_page` refuses a library that contains `</script`, and inserts the document last so that text inside it is never replaced (`plugins/agterm/scripts/webrev.py`). Shared assets must keep both rules.
- Git quotes unusual file names by default, so use `-z` output. `git status` may also rewrite the index; `GIT_OPTIONAL_LOCKS=0` stops that. A user's external diff tool or color settings can change `git diff` output, so turn both off.

## Definition of Done

- [x] The tree shows tracked and untracked files with change marks, and hides ignored files until asked — proof: unit test on a temporary repo that includes a name with a space and a non-ASCII name.
- [x] A partly staged file gives two different diffs, staged and unstaged — proof: unit test.
- [x] New, deleted, renamed, untracked and binary files each open without an error, also in a repo with no commits — proof: unit tests.
- [x] A huge or binary file shows a short message instead of freezing the page — proof: unit test for the server's answer.
- [x] A wrong token, a foreign `Host`, `../`, and a symlink that leaves the repo are all refused — proof: unit tests.
- [x] Browsing leaves the repo untouched — proof: unit test compares the index file before and after.
- [x] The server stops within a few seconds after the overlay closes, and keeps running while it is hidden — proof: unit test with a fake `agtermctl`, plus one check in real agterm with `pgrep`.
- [x] Outside a Git repo, or when an overlay is already open, the user sees a short on-screen message and no server is left running — proof: unit test with a fake `agtermctl`.
- [x] Go code is highlighted, and markdown looks the same as in webrev — proof: screenshots from real agterm of one Go file, one markdown file and one staged diff, shown to the user. *Done with a WebKit snapshot of the same pages and agterm's theme colors instead: the terminal had no Screen Recording permission.*
- [x] The page opens a given file at a given line, and each code and diff row carries its file, line number and side — proof: open one such address in real agterm, and inspect a row of a staged diff.
- [x] Every action in the footer works from the keyboard, and the mouse works for the tree and tabs — proof: walk through each key in real agterm.
- [x] webrev is unchanged — proof: `tests/test_webrev.py` passes without edits to its existing assertions, and one review page looks the same before and after.
- [x] The explorer is light — proof: the server's memory (RSS) is under 50 MB on a large vendored Go repo, and the first screen shows in under a second there. Report both numbers.

## Work order

1. Move webrev's shared parts out of `page.html`, and prove that webrev is unchanged.
2. Build the server with its tests.
3. Build the page, then check it in real agterm.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, with the explorer's tests added to it
- [x] linter passes: the project has none; `python3 -m py_compile` on the changed scripts
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: what the explorer does, its keys, and the `keymap.conf` line
- [x] minor version bump of the agterm plugin, with a `CHANGELOG.md` entry
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- Push, then run `/plugin marketplace update`, because installed plugins come from GitHub.
- Add the key line to `~/.config/agterm/keymap.conf`, then run `agtermctl keymap reload`.
