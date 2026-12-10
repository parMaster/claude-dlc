---
name: pr
description: Open a ready-for-review PR for the current feature, or a draft PR when asked for one. Composes title from ticket ID/type convention and generates description from the plan file. Activates only when the user asks: "open a PR", "create a PR", "create a draft PR", "open draft PR". Never offer it unprompted after implementation.
allowed-tools: Read, Bash, AskUserQuestion
---

# PR Creation

Open a ready-for-review PR with a structured title and plan-based description. Open it as a draft only when the user asks for a draft or `$ARGUMENTS` contains `draft`.

## Step 1: Find the plan file

1. If `$ARGUMENTS` contains a path, use it (ignore a `draft` word next to it)
2. Otherwise check `docs/plans/completed/` — most recently modified `.md` file
3. Otherwise check `docs/plans/` — most recently modified `.md` file (excluding `completed/` and `wbs-*.md`)

Read the plan file. Its **Goal** line and Intent feed **What**. Its Decisions and Traps can hold **Heads up** items: a dependency, an ordering or a step left for later.

Also read `git log --oneline <base>..HEAD`, where `<base>` is `git merge-base HEAD origin/main` (or the repo's default branch). The commits show what is done and what isn't.

## Step 2: Check for existing PR

```bash
gh pr view --json url,title,number,body 2>/dev/null
```

**If a PR already exists** — skip Steps 3–5 and go to Step 6. The title and ticket were already set when the PR was created.

**If no PR exists** — continue to Step 3.

## Step 3: Detect ticket ID from branch

Run: `git branch --show-current`

If the branch name contains a pattern like `PROJ-1234`, `ABC-42`, or similar (`[A-Z]+-[0-9]+`), extract it as the candidate ticket ID.

## Step 4: Ask for PR details — one question at a time

**Question 1 — PR type:**

```json
{
  "questions": [{
    "question": "What type of change is this?",
    "header": "PR type",
    "options": [
      {"label": "feat", "description": "New feature or capability"},
      {"label": "fix", "description": "Bug fix"},
      {"label": "chore", "description": "Maintenance, refactor, tooling, docs"}
    ],
    "multiSelect": false
  }],
  "metadata": {"source": "pr"}
}
```

**Question 2 — Ticket ID:**

If a ticket ID was detected from the branch, offer it as the first option:

```json
{
  "questions": [{
    "question": "Ticket or epic ID?",
    "header": "Ticket ID",
    "options": [
      {"label": "PROJ-1234", "description": "Detected from branch name"},
      {"label": "No ticket", "description": "Not linked to a ticket"}
    ],
    "multiSelect": false
  }],
  "metadata": {"source": "pr"}
}
```

If no ID was detected, offer:

```json
{
  "questions": [{
    "question": "Ticket or epic ID?",
    "header": "Ticket ID",
    "options": [
      {"label": "No ticket", "description": "Not linked to a ticket"},
      {"label": "Enter ID", "description": "Type the ticket ID (e.g. PROJ-1234)"}
    ],
    "multiSelect": false
  }],
  "metadata": {"source": "pr"}
}
```

(User types their ID via the "Other" input if neither option fits)

**Question 3 — Ticket title:**

Suggest the title from the plan's **Goal** line (strip the "Goal:" prefix). Let the user override via "Other":

```json
{
  "questions": [{
    "question": "PR title (the part after the ticket ID)?",
    "header": "Title",
    "options": [
      {"label": "<goal from plan>", "description": "Use the plan goal as the title"},
      {"label": "Enter title", "description": "Type a different title"}
    ],
    "multiSelect": false
  }],
  "metadata": {"source": "pr"}
}
```

## Step 5: Compose the PR title

Format: `type: TICKET-ID - ticket title`

- With ticket: `feat: PROJ-1234 - Add user authentication`
- Without ticket: `feat: Add user authentication`

## Step 6: Draft and confirm Heads up

Heads up holds only what a reader must act on or wait for:
- **Dependencies** — another PR, branch or repo that must merge or deploy first, in order. A base branch that isn't the default branch counts.
- **Not done yet** — work left for later in this branch or in a connected branch or repo.

Nothing else goes there. Not a summary of the change, not test results, not risks with no action.

Draft the items from the plan, the commits and the conversation. Then ask once, with the draft in the question text:

```json
{
  "questions": [{
    "question": "Heads up items:\n- <item>\n- <item>\nAnything to add or change?",
    "header": "Heads up",
    "options": [
      {"label": "Looks right", "description": "Use these items"},
      {"label": "No Heads up", "description": "Leave the section out"}
    ],
    "multiSelect": false
  }],
  "metadata": {"source": "pr"}
}
```

With no drafted items, ask the same question with "None found" in place of the list. The user types additions or fixes through "Other".

## Step 7: Write the description

Follow writing-style principles: direct, brief, no AI-speak.

```markdown
## Heads up

- [one action or dependency per line, in the order to do them]

## What

[1-2 short paragraphs from the plan's Goal and Intent: the idea and why. Start directly, no "This PR implements..."]
```

- Leave out **Heads up** when it has no items.
- Add a `## Deploy` section after What only when the deploy needs several ordered steps beyond the usual pipeline. One step before deploy is a Heads up item, not a section.
- No file-by-file changes and no testing section. The code and the plan in the commit already hold them, and a list of them goes stale with the next commit.
- No plan link.
- No "This PR...", "This change...", "comprehensive", "robust", "leverage", "utilize", "In order to".

## Step 8: Create or update the PR

**If no PR exists** — create it with the title from Step 5 and the description from Step 7:

```bash
gh pr create --title "type: TICKET-ID - title" --body "$(cat <<'EOF'
[generated description]
EOF
)"
```

Add `--draft` only when the user asked for a draft.

**If a PR already exists** — amend the description from Step 2:

1. **Heads up** — drop the items that are done and add the new ones from Step 6.
2. **What** — rewrite it only if the intent changed.
3. An old body with `## Changes` or `## Testing` sections: remove them.
4. Update the PR:

```bash
gh pr edit --body "$(cat <<'EOF'
[amended description]
EOF
)"
```

Output the PR URL to the user after creation or update.
