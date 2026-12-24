# Move the code explorer into its own repo, overlook

**Goal:** the code explorer lives in `parMaster/overlook`, with its own command and releases, and agterm no longer ships it.

**Kind of change:** migration

**Execution:** this session, because it has just read all the code involved, and the work stops once to wait for the user's keys. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

The explorer outgrew this repo. Claude never loads it: a key runs a plain script, and it also works in Ghostty without agterm. Yet each explorer change bumps the agterm plugin, and the key depends on a path inside the marketplace folder. After the move, overlook has its own versions, and `overlook update` updates it alone.

```
before:  key ─▶ ~/.claude/plugins/marketplaces/…/explorer.py     updated by /plugin marketplace update

after:   key ─▶ ~/.local/bin/overlook ─▶ ~/.local/share/overlook/overlook.py
                                              └─ a clone at the newest release tag, moved by `overlook update`
```

## Decisions

- **Fully detached** — overlook is not listed in this marketplace. Claude would install it into a cache folder with the version in its path, so a key could not point at it.
- **A clone and a link, no installer** — the README gives the commands: clone over https, link `overlook` into `~/.local/bin`, run `overlook update`. Homebrew was dropped for now, because it adds a formula to bump on each release.
- **`overlook update` goes to the newest `v*` tag** — unfinished work on `main` never reaches the installed copy. It prints the old and the new version. It refuses when the clone has uncommitted changes or commits that are not on the remote. There is no automatic check for updates.
- **Development happens in a second clone**, `~/go/src/overlook`, and runs `./overlook.py` directly.
- **Shared code is copied** — overlook gets `shared.js`, `shared.css`, the markdown and highlight libraries, and the few helpers it uses from `webrev.py`. The helpers go into `overlook.py`. A later fix to shared code must be made in both repos. A dependency between the repos would bring back the coupling this move removes.
- **Everything is renamed** — messages, window title, page placeholders, temp folder. The color settings become `OVERLOOK_BACKGROUND` and `OVERLOOK_FOREGROUND`, with no fallback to `WEBREV_*`, which the user does not set.
- **Git history comes along** through `git fast-export` with a path list, piped into `git fast-import`. A trial run gave 8 clean commits, and it needs no extra tool. The move to the new layout is one commit on top.
- **First release is `v1.0.0`**, because the tool is in daily use.
- **agterm becomes 3.0.0**, because removing the explorer breaks keys that point at the old path.

Layout of the new repo:

```
overlook/
├─ overlook.py        server, git, notes, `update`
├─ window.js          the window for Ghostty
├─ assets/            page, shared.js/.css, libraries, icons, their licenses
├─ tests/
├─ .github/workflows/ runs the tests
└─ README.md  CHANGELOG.md  LICENSE
```

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No feature or look changes to the explorer in this move.
- It keeps running on macOS's own python3 (3.9), with no packages to install.
- webrev's behavior does not change. `shared.js` and `shared.css` stay in agterm, because the review page uses them.
- The explorer stays in agterm until the user confirms that every machine's key is switched.

## Traps

- `explorer.py` is not executable (mode 644), because keys run it through `python3`. A linked command needs the executable bit.
- Python resolves the link before it sets its import path, and the script finds its assets through `Path(__file__).resolve()`. Keep the `resolve()`, or the linked command looks for assets in `~/.local/bin`.
- Without `AGTERM_SESSION_ID` or Ghostty, `main()` stops with an error. `update` must be handled before that check, so it works in any terminal.
- The agterm key runs through `/bin/zsh -c`, which reads `~/.zshenv`. Keep that wrapper, because color settings live there.
- `~/.config/agterm/keymap.conf` is a link into `~/env`, a Git repo of its own. If other machines pull it before they install overlook, their key breaks.
- Drafts are kept in the temp folder `webrev/drafts` (`draft_path`). The new folder name leaves unsent notes behind, so they must be submitted before the switch.
- The tests pin the old names: `SCRIPTS`, `explorer.webrev` mocks, the `webrev/explorer-*.html` path and the "Code explorer:" messages (`tests/test_explorer.py`).
- A fresh clone sits on `main`, not on a tag, so the first `overlook update` starts from a branch.

## Definition of Done

Overlook:

- [x] the repo holds the explorer's history — proof: `git log --follow overlook.py` reaches the commit that first added the explorer
- [x] nothing refers to this repo any more — proof: a case-insensitive grep for `webrev`, `claude-dlc` and `explorer.py` finds only changelog or credit lines
- [x] the existing explorer tests pass with only names and paths changed — proof: the test run, locally on `/usr/bin/python3` and in CI
- [x] it starts through a link from another folder — proof: a test that runs the linked command
- [x] `overlook update` picks the newest version, so `v1.10.0` wins over `v1.9.0`; it does nothing when up to date; it refuses with local changes or local commits; it works outside agterm and Ghostty — proof: tests against a local remote
- [x] the README's install commands work as written — proof: run them on this machine, then `overlook update` reports `v1.0.0`
- [x] the overlay opens with no white flash, and the tree, a diff and a submitted note work — proof: the user tries it from the key in agterm
- [ ] the same in plain Ghostty — proof: the user tries it once; so far only the tests with a fake window cover it
- [x] `v1.0.0` is tagged and pushed with CI green — proof: the CI run
- [x] ➕ CI checks out the repo, which GitHub created in SHA-256 format — proof: the CI run, with `GIT_DEFAULT_HASH` set on the checkout step. CI runs on Linux only, because macOS runners are slow to get

This repo:

- [x] agterm ships no explorer: script, window script, page, icons, tests and README section are gone — proof: grep for `explorer` finds only the changelog and completed plans
- [x] webrev still works — proof: `tests/test_webrev.py` passes unchanged
- [x] agterm is 3.0.0, its descriptions in `plugin.json` and `marketplace.json` no longer mention browsing the repo, and the changelog says where the explorer went and which key line to use — proof: the diff

## Work order

1. Build overlook in `~/go/src/overlook`: history, new layout, names, `update`, tests, README.
2. Push it, wait for CI, tag `v1.0.0`.
3. Install it on this machine and switch the key in `~/env/.config/agterm/keymap.conf`. The user tests it.
4. **Stop.** The user installs overlook on the other machines, then confirms.
5. Remove the explorer from agterm.

## Wrap-up

- [x] full test suite passes here: `bash tests/run.sh`; and in overlook: its test command from the README
- [x] linter passes: neither repo has one
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md / CLAUDE.md updated if behavior or patterns changed
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit in this repo: the removal + plan move

## Post-Completion

- Commit and push the key change in `~/env`. That is the user's call.
- On each other machine: install overlook, pull `~/env`, run `agtermctl keymap reload`, and only then update the marketplace.
