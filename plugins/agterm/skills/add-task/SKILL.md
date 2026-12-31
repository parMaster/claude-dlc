---
name: add-task
description: Add a task to TaskHub, the user's own task list, without starting it. Use when the user says "add this to TaskHub", "put this on my list", "add this to my task list", "add a task for this", "make a task out of this", or "note this for later on my list". Not for Claude's own to-do list, not for the repo's docs/backlog/ (that is planning:backlog), and not for starting work in a new session (that is spawn-session).
# no allowed-tools: with it, Claude Code asks before it loads the skill in manual mode
---

# Add a task

Only add what the user asked for. When you find something worth a task yourself,
suggest it and wait for a yes.

Run one plain command per task in exactly this form, so the plugin's hook
approves it without a prompt:

```
taskhub add "/full/path/of/the/repo" <<'TASK'
The title in one short line
Notes below it, as many lines as needed
TASK
```

- **Folder:** the repo that the work belongs to, which may not be the current
  one. It decides the project. Write it out, without variables.
- **Title:** what has to be done, clear without this conversation.
- **Notes:** what a new session needs to begin: what was seen, where, and links.
  Leave them out when the title says it all. Never put in secrets.
- If a line of the text is just `TASK`, use another word for both markers.

Then tell the user the number and the project that the command printed. The task
is not started: the user does that in TaskHub.

If the command fails, pass its message on. `command not found` or `no command
"add"` means that `taskhub` is missing or too old. Show the user this line, and
don't run it yourself:

```
go install github.com/parMaster/claude-dlc/taskhub@latest
```
