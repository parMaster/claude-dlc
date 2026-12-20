---
name: annotate
description: Open Claude's last reply - everything said since the user's previous prompt - as a page in an agterm overlay, where the user marks it up with notes and answers Claude's questions as cards pinned to the lines they are about; Claude then revises the reply and reopens it with the changes marked. Use when the user says "/annotate", "annotate your reply", "annotate the last answer", "let me annotate that", "I have notes on your answer", "webrev your reply", or "let me mark up your answer". Not for files on disk (that is webrev).
allowed-tools: Bash, Read, Write, Edit
---

# annotate

Requires agterm (`AGTERM_SESSION_ID` set). Outside agterm, say so and stop. The page itself is webrev's, so
its launch rules, result codes, page controls and recovery after a timeout all apply as `/webrev` describes.

## 1. Extract the reply

Run this as one plain command, with the scratchpad path written out in full:

```
python3 "${CLAUDE_PLUGIN_ROOT}/scripts/webrev.py" reply <scratchpad>/reply-<HHMMSS>.md
```

Use a new file name for each run of this skill, and the same name for every round within it. webrev marks
changes against the last review of the same path, so a reused name would mark the whole first round as changed.
Below, `reply.md` means this file.

It writes the exchange before the prompt that started this skill. The prompt that opened it comes first, then
each reply in its own `#` section. On exit 1, report the stderr text and stop.

## 2. Pin the questions

When the replies ask the user something, turn each question into a question card. A question at the end of a
reply often depends on a paragraph far above it, so pin each card to the lines that give it context, never to the
closing paragraph that asks it. Read `reply.md` with the Read tool and take every line number from its output.
Never count lines by hand: webrev refuses a card that points at blank lines.

Write the cards with the Write tool to `<scratchpad>/cards.json`, using `/webrev`'s card format. Give options
when the question has them: list the recommended one first, mark it `recommended`, and give the reason in its
`description`. Use `remark` for a doubt worth seeing next to the text. Skip this step when there are no
questions.

## 3. Review

```
python3 "${CLAUDE_PLUGIN_ROOT}/scripts/webrev.py" review <scratchpad>/reply.md --title "Reply: <topic>" [--notes <scratchpad>/cards.json]
```

## 4. Act on the result

- exit 2: the user cancelled. Stop.
- exit 0 with no notes and no replies: the user is done. Stop.
- Otherwise, split the user's notes into questions and directives as `/webrev` describes. Answer questions in
  chat. Apply each directive and each answered card to `reply.md`, so it becomes the revised answer. A picked
  option is a decision: write it into the text, in place of the question.
- Write a new `cards.json` for the next round. Add one `change` card per edit, pinned to the edited lines,
  saying what changed and which note asked for it. Add question cards for anything still open, including a
  question that came back `deferred`, with the context its file note asks for.
- Review again with step 3. webrev marks the lines that changed since the last round. Repeat until a round
  comes back with nothing left to act on.

When the loop ends, the revised `reply.md` is the answer. Do not paste it into chat; give one line on what the
user decided.
