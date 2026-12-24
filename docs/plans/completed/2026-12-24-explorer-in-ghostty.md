# Code explorer in plain Ghostty

**Goal:** the code explorer opens, takes notes and submits them in plain Ghostty on macOS, from one command that users bind as they like.

**Kind of change:** feature

**Execution:** this session, because a prototype was built and measured here and the change is small. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

The explorer runs only inside agterm. Without `AGTERM_SESSION_ID` it stops with an error, because it opens its page, notices the close and types the notes through agterm. In Ghostty the same command should open the same page in its own window and paste the submitted line into the terminal it was started from.

```
                       ┌─ AGTERM_SESSION_ID ─▶ agterm overlay (as today)
command ─▶ explorer.py ┤
                       └─ Ghostty ─▶ own window ─▶ submit ─▶ pasted into the same terminal
```

## Decisions

- **Ship a command, not a launcher.** It is the script at the path the agterm key already uses. Raycast was dropped, because it adds a dependency.
- **The README shows one Ghostty key as an example.** Ghostty 1.3.1 has no key action that runs a program. Its `text:` action can type a line and Return, so the key types `! python3 <path>`. The `!` makes the same line run in zsh and at Claude's prompt; both were tested.
- **Own window, not a browser.** `osascript` runs a small JavaScript file that opens a macOS web view. It needs no install, has no browser bars, and its process ends when the window closes, so the server knows when to stop. A browser tab gives no such signal.
- **The command returns at once.** It checks the repo and finds the terminal first, so those errors are printed where the user typed. Then the server and the window continue in the background. Otherwise the prompt stays blocked while the window is open.
- **One window per terminal and repo.** A second start says the explorer is already open. Two windows would overwrite each other's notes.
- **agterm wins.** When `AGTERM_SESSION_ID` or `AGT_SESSION_ID` is set, nothing changes. Otherwise `TERM_PROGRAM=ghostty` picks the window.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- The agterm path keeps its behavior, and its tests pass unchanged.
- macOS's own `python3` (3.9) stays enough.
- Out of scope: other terminals, Ghostty on Linux, tmux inside Ghostty, and webrev or the other overlays outside agterm. Other terminals get an error that names agterm and Ghostty.

## Traps

- A key bound to `text:` types into whatever has the focus: a half-written prompt, or vim. The README must say so.
- `ghostty +show-config` lists only the settings the user changed. The 16 palette colors need `+show-config --default` underneath.
- The page reads its theme from the `--agterm-*` CSS variables, which agterm injects. The window must set them before the page loads (`plugins/agterm/assets/shared.css`).
- The page file holds the server's token. `explore()` deletes it when the window closes, so the background process must own that cleanup (`plugins/agterm/scripts/explorer.py`, `explore`).
- `say()` shows its messages through agterm only (`plugins/agterm/scripts/explorer.py`, `say`).
- The focused terminal must be read at the very start, before the window takes the focus. Its id is what `input text` needs later.
- Without a menu, a web view has no `⌘C`, `⌘V` or `⌘W`. The window has to add those menu items itself.
- The first use may bring up a macOS question about controlling Ghostty. If the user refuses it, neither the terminal's id nor typing works, and the error must say what to allow.

## Definition of Done

- [x] In Ghostty the command opens the page in its own window, and the prompt is free again at once — proof: a unit test with stand-ins for `osascript` and `ghostty`, and a live run
- [x] Closing the window with `q`, `✕` or `⌘W` stops the server and deletes the page file — proof: a unit test for the process, and a live run of all three
- [x] Submit pastes one line into the terminal that started the explorer, without Return, even when another tab has the focus by then — proof: a unit test on the terminal id, and a live run with two tabs
- [x] When that terminal is gone, or macOS refuses, the page shows the reason and the notes stay — proof: a unit test
- [x] A second start for the same terminal and repo opens nothing and says why — proof: a unit test
- [x] Outside a Git repo, or in another terminal, the command prints a clear error and exits with 1 — proof: a unit test
- [x] The page uses Ghostty's colors, also with a named `theme` in its config — proof: a unit test on the merge of defaults and changes, and a live run with a theme
- [x] `⌘P`, `/`, and copy and paste in a note work in the window — proof: the user tries them
- [x] The README's example key opens the explorer from zsh and from an idle Claude — proof: a live run with the exact line from the README
- [x] agterm still works as before — proof: the existing explorer tests pass unchanged, and one live run in agterm
- [x] ➕ `⌘P` finds ignored files while `i` shows them — proof: a unit test on the list, and a run in the real page
- [x] ➕ The README says that a busy Claude gets the key's line as a message
- [x] `docs/backlog/explorer-untested-in-vanilla-ghostty.md` is removed with `git rm` in the final commit

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] explorer tests pass on macOS's own Python: `/usr/bin/python3 tests/test_explorer.py`
- [x] no unnecessary new files: the window script is the only new one
- [x] README.md: the command, the example key and its limits, and how it works in Ghostty
- [x] agterm 2.12.0 in `plugin.json` and `CHANGELOG.md`
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move, after the user has seen it working
