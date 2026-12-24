# Review notes in the code explorer

**Goal:** Leave notes on code, markdown and diff lines in the code explorer, then hand them all to the agent in the pane.

**Kind of change:** feature

**Execution:** this session, because it has just read the explorer and webrev in full, and the change is one connected piece. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

The explorer shows the repo and its diffs, but it is read only. To comment on a change, the user has to open revdiff or describe the place in words. webrev already has a good way to write notes, but only for one file. This brings webrev's notes to every file and diff in the explorer, so one review can cover a whole change.

```
key ─▶ explorer ─▶ write notes in any file or diff ─▶ ⌘↵ submit
                        │                                │
                        ▼                                ├─ save the notes to a file
                 draft kept on disk                      ├─ type one line into the pane, no Return
                 (closing loses nothing)                 └─ close the overlay
```

The user ends up here, free to add words before pressing Return:

```
> Address my code review notes in /…/webrev/review-1a2b3c.md
```

## Decisions

- **Submit types one line into the pane where the key was pressed, without Return** — the user chose this. It works with Claude and Codex, and a plain shell runs nothing by itself. Dropped: pressing Return too, clipboard only, and a skill that waits for the notes.
- **The keys follow webrev** where they are free:

  | Key | Action |
  |---|---|
  | `Enter` or `a`, in the file pane | write or edit a note on the current line |
  | `f` | note on the whole file |
  | `n` / `p` | next / previous note, across files |
  | `m` | list all notes, pick one to jump to it |
  | `⌘↵` | in the editor: save the note. Elsewhere: submit, with a second press to confirm |
  | `esc` | cancel the editor |
  | `q` | close and keep the notes for next time |

- **A click on the line number opens the editor; a click on the code only moves the current line** — webrev opens the editor on any click. In the explorer people also click just to read, so that would get in the way.
- **`Shift+↑`/`Shift+↓` and `Shift+PgUp`/`Shift+PgDn` scroll the code while the file list keeps the focus** — today the user must press `tab` or take the mouse to read a file opened from the list. In the file pane they do the same as the plain keys. This comes from the backlog and is folded in because it changes the same key handling.
- **The header gets a Notes count and a Submit button**, and the sidebar shows how many notes each file has.
- **The server keeps the draft in a file, one per session and repo, in webrev's temp folder** — `q` is pressed often here, so closing must not lose notes, and no "discard?" question is needed. Browser storage was dropped, because each opening is a new local file and the storage may not carry over. A submit clears the draft. The page saves the draft as the user types, so a half-written note also survives `✕` or Cmd-W, and comes back in an open editor.
- **A note belongs to a version of the file, not only to a line number.** In a partly staged file, line 40 of the staged diff is not line 40 on disk.

  | Written on | Also shown in |
  |---|---|
  | the file, or a new or context line of the unstaged or untracked diff | each other |
  | a new or context line of the staged diff | only there |
  | a removed line | only the diff it was written in |

- **Each note stores the text of its line** — the agent may edit files while a draft is open. If the text moved, the note follows it to the nearest match. If the text is gone, the note stays in the list and in the submit, marked as outdated.
- **The submitted file uses webrev's and revdiff's record format**, with the line quoted, because line numbers go stale as the agent edits. `(+)`, `(-)` and `( )` give the diff side, and `staged` names a staged diff:

  ```
  ## internal/api/handler.go:43 (+) staged
  > return nil
  this swallows the error
  ```

  The file opens with a short instruction for the agent: answer questions in chat, treat every other note as a change to make.
- **webrev and the explorer share the look of notes and editors, not the editor code** — the styles move to `shared.css`. webrev's editor code is tied to its question cards, and splitting it would risk webrev for little gain.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- webrev and annotate must look and behave exactly as before.
- The server still never changes the repo or the index. Drafts and submitted notes live outside it.
- The new endpoints check the token and `Host` like the existing ones, and limit the size of a request.
- Out of scope: notes on a range of code lines, agent cards, replies inside the explorer, posting notes to a forge, and a skill that opens the explorer.

## Traps

- A page refresh runs on every window focus and replaces the whole document when the file changed (`explorer.html`, `refresh` and `draw`). It must not destroy an open editor and its unsaved text.
- The page is a local file, so its requests are cross-origin. A POST with a JSON content type triggers an `OPTIONS` preflight, and the server has no handler for it. A plain-text body avoids the preflight (`explorer.py`, `Handler`).
- The process exits soon after the overlay closes, and request threads are daemons, so work left for after the close can be cut off (`explorer.py`, `explore`). Save the file and type the line before closing. If typing fails, the page is then still open to show the error, and the draft stays.
- A line break sent through `agtermctl session type` acts as Return. The typed line must have none.
- The key passes the pane as `AGT_PANE`, and `main` does not read it today. Without `--pane`, `session type` goes to the primary pane, which is wrong for an agent in a split or in the scratch pane.
- Page keys are single letters handled on `document` (`explorer.html`, `KEYS`). They must not fire while the user types a note.
- webrev's editor has an inner `.row`, and `.row` is the sidebar's entry style in the explorer. `.add` also means two things: webrev's gutter button and the explorer's added line.
- The line numbers are `::before` content with `pointer-events: none`, so a click on them arrives as a click on the row or the rail.
- Rendered markdown blocks cover a range of lines, while source and diff rows cover one. A note on lines 12-15 needs a place in the source view, and a note on line 13 needs one in the rendered view. A note under a table row needs its own row (`page.html`, `placeAfter`).
- With wrapping off, the code block is as wide as its longest line, so a note inside it would stretch off screen.

## Definition of Done

- [x] A note can be written, edited and deleted on a Go line, a markdown paragraph, a table row, an added line, a removed line and a whole file — proof: walk through each in the real page.
- [x] A note on a disk line shows in both the file and its unstaged diff, and a staged note never shows on a disk line — proof: check on a partly staged file whose line numbers differ.
- [x] Closing with `q`, `✕` or Cmd-W and reopening brings back every note, a half-written one included; another repo or session has its own — proof: unit tests for the server, plus one reopen in real agterm for each way to close. *Cmd-W was checked with `agtermctl session overlay close`, which also closes the page from agterm's side.*
- [x] Submit writes every note in the format above, sorted by file and line, and types one line without a line break into the right pane — proof: unit test with a fake `agtermctl`, for the split and scratch panes too.
- [x] A note whose text contains a line that starts with `## ` cannot be read as a new record — proof: unit test.
- [x] After a submit the draft is empty; when typing fails, the draft stays and the page shows why — proof: unit test.
- [x] A note follows its line when lines are added above it, and is marked outdated when the line is gone — proof: edit the file on disk while the page is open.
- [x] A refresh while the editor is open keeps the unsaved text — proof: type a note, change the file on disk, focus the window again.
- [x] The new endpoints refuse a wrong token, a foreign `Host` and an oversized body — proof: unit tests.
- [x] Every key in the table works, and no page key fires while typing a note — proof: walk through the keys in the real page.
- [x] The shifted arrows and page keys scroll the open file while the selection and focus stay in the file list; `docs/backlog/explorer-scroll-code-from-file-list.md` is deleted in the final commit — proof: open three files in a row and scroll each without `tab` or the mouse.
- [x] webrev is unchanged — proof: `tests/test_webrev.py` passes without edits, and a review page with a note and an open editor looks the same before and after, in both styles.
- [x] An agent acts on the submitted notes — proof: submit two notes, one of them a question, to Claude in a pane. *Claude in the pane stopped at its permission prompt for the temp folder, so a fresh agent got the same typed line instead.*

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] linter passes: the project has none; `python3 -m py_compile` on the changed scripts
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: how notes work and the new keys
- [x] minor version bump of the agterm plugin, with a `CHANGELOG.md` entry
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- Push, then run `/plugin marketplace update`, because installed plugins come from GitHub.
