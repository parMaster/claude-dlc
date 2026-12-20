# Annotate Claude's replies in webrev, with changes highlighted on reopen

**Goal:** annotate Claude's last reply in webrev, and see what Claude changed each time webrev reopens a file.

**Kind of change:** feature

## Intent

Today the user quotes parts of a long reply with `> ` by hand to comment on them. A new `/agterm:annotate` skill opens
the last exchange in webrev instead. Claude answers the notes and revises the file, then reopens it. That loop has a
second gap, which plans already hit today: a reopened file looks brand new, so the user re-reads all of it to find the
edits. webrev will remember the version the user last saw and mark the blocks that changed since then.

Adapted from the MIT recipe `cookbook/annotate-claude-replies` in umputun/agterm (author p4elkin). It uses revdiff, a
keymap chord and a clipboard paste back into the prompt. Running as a skill drops all of the paste-back.

```
palette: "Annotate last reply" ──> agtermctl types "/agterm:annotate⏎" into the session
/agterm:annotate ──> webrev.py reply <scratchpad>/reply.md   (exchange before this prompt)
                 ──> webrev.py review <scratchpad>/reply.md --title "Reply: ..."
                 ──> notes ──> Claude answers questions, revises the file ──> review again (changes marked)
```

## Decisions

- **Extraction is a `reply` subcommand of `webrev.py`** — the approve hook (`approve-overlay.sh`) then needs one more
  kind in `KINDS`, not a new script rule. The recipe's `annotate-render.py` is dropped: webrev notes already carry
  line ranges of a file Claude can read.
- **The exchange is the one before the latest typed prompt** — the skill always runs in a new turn, so the latest
  typed prompt is the one that invoked it, either `/agterm:annotate` or plain words. Keep the recipe's rules for what
  counts as typed: no `tool_result`, not sidechain, not `isMeta`, not an injected tag. The opening prompt becomes the
  first section, and each reply gets its own `#` section with body headings demoted, up to 12 replies.
- **A `UserPromptSubmit` hook records the transcript path**, keyed by `AGTERM_SESSION_ID` plus pane, in the plugin's
  `hooks/hooks.json`. That hook fires on the very prompt that invokes the skill, so the path is never stale. The
  recipe's Stop hook could be a turn behind, and its record also went wrong after a pane promote. The skill's Bash
  call inherits the same `AGTERM_*` env as the hook, so the key matches. Store only the path, not the message.
- **The reply file goes in Claude's scratchpad**, passed by the skill as an argument. That matches webrev's draft flow,
  and Claude can edit it there without a prompt.
- **webrev keeps a snapshot per absolute path** in its temp workdir. It writes the snapshot when a review opens.
  `difflib` against the previous snapshot gives `changed` line ranges and `deleted` points, both in the new file, and
  `PageData` carries them to the page. The first open has no snapshot and marks nothing. A plan reopened days later
  marks everything since the last view, which is what "changed since you saw it" means.
- **Look: option 1 from the chat** — a colored bar in the left rail on each changed block, a thin marker where lines
  were only deleted, and an "N changed" counter in the header. `c`/`C` jump to the next/previous change. Both keys
  are free today. Word-level inline diff was dropped as too noisy.
- **Palette only, no chord** — README gives a keymap `command` line that types the slash command plus Return.
- **Cards from upstream webrev, ported into our page** — upstream `cookbook/annotate-document` (MIT, umputun) lets
  Claude pin cards to lines with `--notes cards.json`. Take its card schema and result JSON as they are, so its
  SKILL.md rules apply: `kind` question/remark/change, `text`, `lines`, `options` (label, description,
  `recommended`), `multi`. Questions need an answer before Submit, unless a file note is saved, which defers them.
  Remark and change cards take an optional reply. `u` jumps to the next open question.
- **Left out of the port** — `--render`, the Inbox list, `checked` presets and "select all". The look follows the
  user's screenshot: a red left border for questions, the label, a `recommended` tag and a muted description.
  Resyncing our fork with upstream was dropped as too big, because upstream split its assets and is twice our size.
- **Questions in a reply get pinned** — in `/agterm:annotate`, Claude turns the questions in its reply into
  question cards. Each card is pinned to the lines that give it context, not to the end of the reply. In a revised
  reply, Claude adds a change card for each note it acted on.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- Claude Code only. No clipboard use, no automatic submit, no revdiff.
- Annotation output format of webrev does not change. The diff marks are display only.
- The terminal style (`WEBREV_STYLE=terminal`) gets the marks too.

## Traps

- Only paragraphs, headings, table rows and `hr` carry `data-ls`/`data-le`. Code blocks and plain text files mark
  each line row on its own. A changed line maps to the block whose range holds it, or to its code row
  (`assets/page.html`, `renderMarkdown`, `codeHTML`).
- Front matter is blanked before markdown-it parses, so line numbers stay aligned with the file. Diff against the raw
  source, not the parsed body (`renderMarkdown`).
- `approve-overlay.sh` rejects any argument with `$`, `;`, `|` or redirects. The skill must write the scratchpad path
  out literally. Existing hook cases in `tests/run.sh` pin the accepted forms, so add the `reply` form there.
- `/agterm:annotate` lands in the transcript as a user record with `<command-name>` tags. The recipe's `INJECTED`
  regex does not list that tag. It is still the boundary to skip, not a prompt to show.
- Keys `n`/`p`/`[`/`]`/`m`/`t`/`f`/`a`/`q` are already taken (`page.html`, keydown handler). Check the TOC and
  editor handlers too, so `c` typed into an editor stays text.
- Before writing the palette line, check that agterm's keymap `command` accepts no chord. The recipe only says a
  colliding chord falls back to palette-only.

## Definition of Done

- [x] Look approved: a sample page with changed, new and deleted-only spots opens in an overlay, in both styles,
      before the rest of the page work — proof: the user approved the default style; the terminal style was rendered
      but not shown
- [x] `webrev.py reply <out>` writes the exchange before the latest typed prompt — proof: unit tests on fixture
      transcripts cover tool results, sidechain, `isMeta`, injected tags, a `<command-name>` prompt, multiple replies
      and the 12-reply cap; also run against this session's own transcript
- [x] `reply` exits 1 with a clear message when the hook has no record for this session and pane — proof: unit test
- [x] The hook stores the transcript path keyed by session and pane, and does nothing outside agterm — proof: unit
      tests, which `tests/run.sh` runs
- [x] A second review of an edited file marks changed, new and deleted-only spots, and the first review marks none —
      proof: unit tests on the diff ranges and on two reviews in a row, plus three rounds in a real overlay
- [ ] `c`/`C` step through changes and the counter shows the count — proof: manual check in the overlay
- [x] `review --notes cards.json` shows question, remark and change cards under their lines. It returns upstream's
      result JSON, and without `--notes` the output stays the plain records — proof: unit tests on card validation
      and on the result shape, plus three real rounds the user answered
- [x] A bad cards file exits 1 before anything opens, and names the card id — proof: unit tests
- [ ] Submit with an open question stays on the page and moves to it. With a file note, the open question comes
      back deferred — proof: manual check in the overlay
- [ ] `/agterm:annotate` runs end to end: reply opens, notes come back, the revised reply reopens with marks — proof:
      a manual run in an agterm session, which needs the plugin pushed and updated
- [x] The approve hook allows `webrev.py reply <path>` and still refuses chained forms — proof: cases in `tests/run.sh`
- [x] webrev `SKILL.md` documents the marks and keys, and the new skill documents its loop — proof: read them
- [x] README lists the skill and the palette line, and credits the recipe — proof: read it
- ➕ [x] A card pinned only to blank lines is refused with the card id — proof: unit test

## Work order

1. ✅ The diff plus a sample page. The user approved the look.
2. ✅ The page marks and keys, then the snapshot in `review`.
3. ✅ Cards, then show a sample with cards as a **real review**, so the user's answers come back.
4. ✅ The hook, `reply`, the skill, and the approve rule.

## Wrap-up

- [ ] full test suite passes: `bash tests/run.sh`
- [ ] linter passes: none configured; `python3 -m py_compile` on the changed scripts
- [ ] each added file (`git status --porcelain`, `??` and `A`) is a new unit; move one more function or test that fits an existing file into that file
- [ ] README.md / CLAUDE.md updated if behavior or patterns changed
- [ ] agterm plugin minor bump in `plugin.json`, with a `CHANGELOG.md` entry
- [ ] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [ ] single commit: all changes + plan move

## Post-Completion

- Push, run `/plugin marketplace update`, then add the palette line to `~/.config/agterm/keymap.conf` and reload it.
