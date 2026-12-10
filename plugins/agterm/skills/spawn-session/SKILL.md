---
name: spawn-session
description: Hand off an arbitrary task to a freshly spawned, independent agterm session running its own `claude` or `codex` process — not a background subagent. Activates on "spawn a new session for this", "hand this off to a new session", "start a separate session for this job", "delegate this to a new terminal session", "run this in a separate/parallel session", "spin up a session for this slice", or when the user is slicing a larger job into pieces to hand off one at a time.
argument-hint: "[task description]"
allowed-tools: Bash, Write, Edit, AskUserQuestion, ListAgents
---

# Spawn a Task in a Separate Session

Hand a task prompt to a new agterm session running its own `claude` or
`codex` process — a visible terminal session the user can switch to and
drive, which keeps running after this conversation ends. Not an `Agent`
subagent: those are in-process, hidden, and die with this conversation.

## Step 1: Resolve the task prompt

The task prompt passed as the argument, if any:

<task-prompt>
$ARGUMENTS
</task-prompt>

- If it isn't empty, use it verbatim, every line of it.
- Otherwise write a self-contained prompt: what to do, which files/areas are
  involved, how to verify it's done. The new session cannot see this
  conversation.

## Step 2: Name

- Session name: short sidebar label, e.g. `parser`. No `Spawn:` prefix —
  the companion indent and the spawn flag already mark it.
- The session opens as a companion of this one, indented under it in the
  sidebar, so slices of a larger job group there with no extra step.
- Slices sharing a stateful resource (database, lock, port): spawn one at a
  time, not back to back.

## Step 3: Choose a runtime

Ask with `AskUserQuestion` — question "Which CLI should the new session run?",
header "Runtime", single-select, `metadata.source` "spawn-session", options:

- **Claude** (Recommended) — a `claude` process, matching this session
- **Codex** — a `codex` process (Codex CLI)

## Step 4: Choose a model

Check the Step 3 answer before asking — do not default to the Claude tier
list out of habit just because it's the familiar one. Codex gets its own, different question.

**If Claude was chosen**, ask with `AskUserQuestion` — question "Which model
should the new session use?", header "Model", single-select, `metadata.source`
"spawn-session", options:

- **Inherit** — whatever `claude` launches with by default
- **Opus** — most capable; complex or subtle work
- **Sonnet** — faster and cheaper; straightforward tasks
- **Haiku** — fastest and cheapest; simple mechanical changes

`MODEL_FLAGS` is `--model <lower-cased label>`, or empty for **Inherit**.

**If Codex was chosen**, ask with `AskUserQuestion` — question "Which model
should the new Codex session use?", header "Model", single-select,
`metadata.source` "spawn-session", options:

- **Inherit** (Recommended) — no `-m` flag; Codex uses whatever model it's
  configured to use by default
- **Enter a model name** — type the exact Codex model name (e.g. as shown in
  `codex --help` or your `~/.codex/config.toml`) via the "Other" free-text
  choice; Codex has no built-in model tiers to pick from instead

`MODEL_FLAGS` is `--model <exact text the user provided>`, or empty for
**Inherit**. Never guess or substitute a model name of your own — use exactly
what the user typed.

## Step 5: Write the prompt, then spawn

**Claude runtime only:** call `ListAgents` first. Its first line reads
"This session is <name> [<ref>]"; `PARENT_NAME` is the bare `<name>`, without
the bracketed ref. End the prompt with the footer below so the new session
knows where it came from. The footer carries no instruction: any "report back"
wording led spawned sessions to message this one unasked. Codex gets no footer (it
has no `SendMessage`), and neither does a Claude spawn where `ListAgents`
isn't available or gives no name — spawn anyway.

```
---
Spawned from Claude session PARENT_NAME.
```

Two calls, no shell chaining, so each one can match an allow rule:

1. **Write** the task prompt from Step 1, plus the footer when there is one,
   to a new file. Use your scratchpad directory if the system prompt lists
   one, otherwise `/tmp`. Name it `agterm-spawn-<slug>.md`. Don't delete it
   afterwards — agtermctl is fire-and-forget, so the new session may not have
   read it yet.
2. **Bash**, one plain command with every path written out literally (no
   `$PWD` or other variables):

```bash
bash "${CLAUDE_PLUGIN_ROOT}/scripts/SPAWN_SCRIPT" "<current working directory>" "SESSION_NAME" "<prompt file path>" [MODEL_FLAGS]
```

Don't pre-check agterm availability; the script does that and exits non-zero
with a reason. The script also refuses a prompt whose first line reads as a
hand-off description ("Spawn a new session to..."). If it does: don't rewrite
the whole prompt. `Edit` just line 1 of the file into a direct imperative,
then rerun the same command.

`SPAWN_SCRIPT` is `agterm-spawn.sh` for the Claude runtime, `codex-spawn.sh`
for the Codex runtime:

```bash
# Claude, model chosen
... "/path/to/repo" "parser" "/tmp/agterm-spawn-parser.md" "--model opus"
# Codex, model chosen
... "/path/to/repo" "parser" "/tmp/agterm-spawn-parser.md" "--model gpt-5.1-codex"
# Claude, Inherit
... "/path/to/repo" "parser" "/tmp/agterm-spawn-parser.md"
```

## Step 6: Report the outcome

Exit 0: the last stdout line is the new session's display name. Report the
hand-off with that name, the runtime (Claude/Codex), the model unless
Inherit, and that it sits under this session for the user to switch to.
Non-zero: report the failure, quoting stderr; if it's the "not available"
message, ask whether they want a background subagent instead of silently
falling back to one.

Either way, stop — do not implement the task in this session.
