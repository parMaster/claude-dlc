# Question gate for AskUserQuestion

**Goal:** Ad-hoc AskUserQuestion calls come with a readable briefing in chat and ask one question at a time. Fixed-option questions from skills stay as they are.

**Kind of change:** feature

## Intent

Ad-hoc questions arrive as cryptic two-option widgets. The model packs context into the question text because the widget is small, so the text gets unreadable. It also batches dependent questions into one call, so the user sees all of them before answering the first. A rule in CLAUDE.md fades after a few hundred thousand tokens, so this needs a hook: a hook's message reaches the model at the moment of the call.

Skill questions with fixed options (review-plan's reviewer, spawn-session's runtime and model) are useful as they are. They must pass untouched.

```
model calls AskUserQuestion
  ├─ questions > 1                          → deny: one per call
  ├─ metadata.source set (skill's fixed Q)  → allow
  ├─ assistant text since last user line
  │  < 300 characters                       → deny: brief first, then ask
  └─ otherwise                              → allow
```

## Decisions

- **A hook in global-rules, not prose** — the earlier prose rule ("use a 3rd-party tool for complex questions") faded in long sessions. The hook lives in `plugins/global-rules/hooks/hooks.json` next to the other PreToolUse hooks.
- **Fixed questions are marked with `metadata.source`** — AskUserQuestion already has an optional `metadata.source` field. A skill sets it to its own name, e.g. `"review-plan"`. Any non-empty value passes the briefing check. An allowlist of skill names in the hook was dropped: global-rules would then have to know the names of other plugins' skills. The deny message never mentions the tag, so the model isn't told how to skip the briefing.
- **One question per call, always** — the hook denies any call with more than one question, tagged or not. No current skill batches questions, and an answer can change what the next question should be.
- **Briefing = assistant text since the last user line** — the hook sums the length of assistant `text` blocks between the last `type: "user"` line and this call's own `tool_use` line. A user line is either a user prompt or a tool result. So the briefing must come right before the question, not earlier in the turn. A deny is itself a tool result, so the retry needs a fresh briefing after the deny. That is the intended effect.
- **Threshold: 300 characters** — a line like "Now asking about X." passes nothing; a two-option briefing with a reason is well over 300. The number is a constant at the top of the script, so it is easy to tune.
- **Deny text for a missing briefing** says:
  - Write the context in chat first: what the decision is, what each option does and changes, and which one you recommend and why.
  - Write it in the user's terms, as what they will see or get. Don't use names of internal mechanisms they never asked about.
  - Then ask a short question that names the decision. The widget covers about five lines above itself, so the question text still names the decision and carries the one-line reason for the recommendation.
- **"Chat about it" is left as it is** — Claude Code fires no hook when the user picks it: the spike logged neither `PostToolUseFailure` nor `PermissionDenied`. So the model still replies "What would you like to clarify?". With the briefing already on screen, that reply is fair, and the user agreed to keep it. A Stop hook that forces a follow-up explanation was dropped: it would repeat what the briefing already said.
- **webrev for questions — dropped** — it moves the conversation into a document, and the model starts answering in the document. The plan itself is already the webrev-reviewed place for big decisions.
- **Which skill questions get the tag** — only questions whose options are written out in the skill text:
  - `planning:review-plan` — reviewer
  - `agterm:spawn-session` — runtime, model
  - `agterm:handoff` — runtime, model
  - `brainstorm:brainstorm` — next step

  Backlog's questions already print a briefing before asking, so they pass the gate untagged. `plan`'s Goal/Scope/Constraints and approach questions are ad-hoc by nature and must get a briefing.

## Constraints / out of scope

- The existing PreToolUse hooks for Bash and Edit/Write keep working as they are.
- The hook checks that a briefing exists and is long enough. It doesn't judge its quality.
- No change to auto-memory: `autoMemoryEnabled: false` already ships in `setup.sh`.
- No prose rule about questions in `plugins/global-rules/CLAUDE.md`.

## Traps

- The transcript is written asynchronously. When PreToolUse fires, the briefing's `text` line is usually not in the file yet. The hook input carries `tool_use_id`. Poll the transcript until the line with that id appears (about 100 ms in the spike), then read the text before it. Cap the wait at a few seconds and allow on timeout.
- The transcript holds one content block per line. One API message becomes several `type: "assistant"` lines: `thinking`, `text`, then one line per `tool_use`. Parallel tool calls are consecutive `tool_use` lines before their `tool_result` lines. Count only `text` blocks.
- The transcript has many line types besides messages: `attachment`, `api-request`, `api-request-blob`, `last-prompt` and others. Stop only at `type: "user"`.
- `tool_input.metadata.source` does reach PreToolUse (checked in an interactive session).
- `run_hook` in `tests/run.sh` builds `{tool_input:{command: ...}}` for Bash hooks only. The new tests need their own helper that builds a full AskUserQuestion input plus a fixture transcript file.
- Installed plugins come from GitHub. Manual checks against the real harness need `claude --plugin-dir plugins/global-rules`.

## Definition of Done

- [x] A call with 2+ questions is denied with the one-per-call message, tagged or not — proof: tests/run.sh case
- [x] A call with `metadata.source` set and one question is allowed with no transcript check — proof: tests/run.sh case with an empty transcript
- [x] An untagged call with less than 300 characters of assistant text since the last user line is denied with the briefing message — proof: tests/run.sh cases for no text, short text, and long text written before the last tool result
- [x] An untagged call with 300+ characters of text since the last user line is allowed — proof: tests/run.sh case, including text split over two `text` lines with a `thinking` line between them
- [x] A missing transcript, or one where the call's own `tool_use` line never shows up, allows the call; the hook never blocks on its own failure — proof: tests/run.sh cases
- [x] The four fixed questions listed in Decisions pass `metadata.source` set to the skill's name — proof: grep of the four SKILL.md files
- [x] Repo CLAUDE.md "Skill files" convention says: a fixed-option AskUserQuestion in a skill sets `metadata.source` to the skill's name — proof: the line is there
- [x] README describes the question gate under global-rules — proof: section present
- [x] Versions bumped with CHANGELOG entries: global-rules minor; planning, agterm, brainstorm patch — proof: plugin.json diffs + CHANGELOG headings

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`
- [x] README.md / CLAUDE.md updated if behavior or patterns changed
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv docs/plans/2026-12-10-question-gate.md docs/plans/completed/`)
- [x] single commit: all changes + plan move

## Post-Completion

- Push, then `/plugin marketplace update` and `/reload-plugins` on each machine.
- Watch a few real planning sessions. If briefings come out padded or still cryptic, tune the threshold or the deny text.
