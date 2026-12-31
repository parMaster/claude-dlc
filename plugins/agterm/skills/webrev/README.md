# webrev

Review a plan, a document or a draft as a rendered page over the agterm session, and hand your notes back to
Claude.

![webrev page with change marks, a note and question cards](webrev.png)

Needs agterm 0.38.1+ and `python3` 3.9+. Adapted from agterm's
[annotate-document](https://github.com/umputun/agterm/tree/master/cookbook/annotate-document) recipe (MIT,
Umputun).

## What it does

- **Notes.** webrev opens a markdown or text file as a page that fills the session. Click a paragraph, table row
  or code line to attach a note, or add a note for the whole file, then press Submit (`q`). Claude gets the notes
  with their source lines. It answers the questions, applies the rest, and reopens the page until you submit
  with no notes.
- **Plans.** "Open the plan" with no file picks the newest file in `docs/plans/`, then `docs/plans/completed/`.
- **Drafts.** "Review this draft before posting" works for a PR body, an issue comment or a commit message.
  Claude writes the draft to a temp file and applies your notes until a review comes back clean. A commit
  message is committed after the clean review. Anything posted to a forge still waits for your go-ahead.
- **Change marks.** Reopening a file marks what changed since you last reviewed it: a green bar beside each
  changed block, a red tick where lines were deleted, and a "Changed N" counter.
- **Cards.** Claude can pin cards to lines: questions with options (one marked `recommended`) or a typed answer,
  remarks, and notes on what it changed. You can reply to any card. Submit waits until every question has an
  answer. A saved file note lets you submit with questions still open: they go back to Claude as deferred, and
  your file note says what you need to decide.
- **Long reviews.** A review can outlast Claude Code's 10-minute call limit. Claude reattaches to the open page
  with `webrev.py wait`.
- **TaskHub.** In a session that [TaskHub](https://github.com/parMaster/taskhub) started, the review also shows on the
  task. You can review there or in the session, and the first answer counts.

The [`annotate`](../annotate/SKILL.md) skill uses the same page for Claude's own last reply.

## Page controls

| Key | Action |
|-----|--------|
| click, `Enter`, `a` | annotate the block, code line or card under the cursor |
| `f`, `A` | the note for the whole file |
| `j`/`k`, arrows | move between blocks |
| Page Up/Down, Home/End | scroll, and move with the view |
| `n`/`p` | next and previous note |
| `c`/`C` | next and previous change |
| `u` | next open question |
| `t` | heading list with fuzzy search (Contents) |
| `m` | note list (Notes) |
| `/` | text search; `]`/`[` step through the matches, `Esc` clears them |
| `⌘↵` | save a note; outside an editor, submit |
| `q` | submit |
| `Esc`, `Q` | close the editor, or cancel the review |

The left rail shows each block's first source line. Hovering a block shows a `+` there, and an annotated block
keeps an amber `✎`. Click a note to edit or delete it.

An open editor keeps its text and the keyboard until you save or close it. A click elsewhere, and keys typed
after selecting page text, go back to it, while `⌘C` copies the selection.

Submit guards against a slip:

- With saved notes, `⌘↵` needs a second press within 3 seconds. A habitual extra press after saving can't send
  the review. The Submit button and `q` send at once.
- With an open question and no file note, Submit shows a red count. Pressing it outlines the open cards and
  moves to the first. Each outlined card says how to answer it, or to save a file note.
- With notes, `Esc` and Cancel ask for a second press within 3 seconds before discarding them.

Saved notes survive a page reload after a theme change, but not closing the page. Text still open in an editor
does not survive a reload.

## Look

The page follows the agterm theme. Set these in the `env` block of `~/.claude/settings.json`:

- `WEBREV_STYLE=terminal` switches to a flat, terminal-like look.
- `WEBREV_BACKGROUND` and `WEBREV_FOREGROUND` (`#rrggbb`) replace the theme's page colors.

Any other value is an error.
