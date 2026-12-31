---
name: tasks
description: Set up and open TaskHub - every task of the user in one page of its own, with a shortcut, quick capture, notes, four states, and buttons that start Claude or Codex on a task, show its steps and when it stops, and take the user's answers, also to permission prompts and reviews. Explicit-only, /agterm:tasks.
disable-model-invocation: true
allowed-tools: Bash
---

# TaskHub

Sets up TaskHub and opens it in a sidebar row of its own. Rerunning it is
safe: it adds only what is missing and shows TaskHub again.

Run exactly this form, one plain command, so the plugin's hook approves it
without a prompt:

```
taskhub setup
```

If the shell says `command not found`, the binary is missing. Show the user this
command, say that it needs Go and that the folder of Go's binaries (`~/go/bin` by
default) must be on the `PATH`, and stop. Don't install it yourself:

```
go install github.com/parMaster/claude-dlc/taskhub@latest
```

If it printed only `opened TaskHub`, say that and stop. Otherwise pass on
in one or two sentences what applies:

- **`added the hook line`** — agterm's `hooks.conf` got one line, which
  reconnects TaskHub after agterm starts.
- **`added the TaskHub command`** — agterm's `keymap.conf` got one command. Name
  its shortcut: it opens TaskHub from anywhere, and goes back when pressed on
  TaskHub.
- **`updated the TaskHub command`** — the command is called "TaskHub" and runs
  this `taskhub`. Its shortcut stayed as it was.
- **`without a shortcut`** — the default shortcut is taken. The user can put
  another one after `command "TaskHub"` in `keymap.conf`, then run
  `agtermctl keymap reload`. Until then the command is in agterm's palette.
- **`left … alone`** or **`already has another command`** — pass it on. TaskHub
  works, but it has no command yet.
- **a failure line** — pass it on as is and stop; don't retry with raw
  `agtermctl` calls.

Task text is the user's own and may hold customer details. Don't read the store
unless the user asks.
