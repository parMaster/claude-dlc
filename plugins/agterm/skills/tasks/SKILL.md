---
name: tasks
description: Set up and open the agterm task list - every task of the user in one page of its own, with a shortcut, quick capture, notes, four states, and a button that starts Claude on a task, shows its steps and when it stops, and takes the user's answers, also to permission prompts and reviews. Explicit-only, /agterm:tasks.
disable-model-invocation: true
allowed-tools: Bash
---

# Tasks

Sets up the task list and opens it in a sidebar row of its own. Rerunning it is
safe: it adds only what is missing and shows the list again.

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

If it printed only `opened the task list`, say that and stop. Otherwise pass on
in one or two sentences what applies:

- **`added the hook line`** — agterm's `hooks.conf` got one line, which
  reconnects the list after agterm starts.
- **`added the Tasks command`** — agterm's `keymap.conf` got one command. Name
  its shortcut: it opens the list from anywhere, and goes back when pressed on
  the list.
- **`updated the Tasks command`** — the command now runs this `taskhub`. Its
  shortcut stayed as it was.
- **`without a shortcut`** — the default shortcut is taken. The user can put
  another one after `command "Tasks"` in `keymap.conf`, then run
  `agtermctl keymap reload`. Until then the command is in agterm's palette.
- **`left … alone`** or **`already has another command`** — pass it on. The list
  works, but it has no command yet.
- **a failure line** — pass it on as is and stop; don't retry with raw
  `agtermctl` calls.

Task text is the user's own and may hold customer details. Don't read the store
unless the user asks.
