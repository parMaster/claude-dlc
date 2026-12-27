---
name: sidebar-panel
description: Set up and open the agterm sidebar panel - an inbox of pushed branches with their CI state, above weekly and 5-hour usage for every Claude account and Codex. Explicit-only, /agterm:sidebar-panel.
disable-model-invocation: true
allowed-tools: Bash
---

# Sidebar Panel

Sets up the panel and opens it at the bottom of the sidebar in every open agterm
window. Rerunning it is safe: it refreshes the page, resizes the panel to the
current rows and adds it to windows opened since.

Run exactly this form, one plain command, so the plugin's hook approves it
without a prompt:

```
python3 "${CLAUDE_PLUGIN_ROOT}/scripts/limits-panel.py" setup
```

It prints the usage rows it found and whether the panel opened. Pass that on in
one or two sentences. Then add only what applies:

- **`rows: none yet`** — the rows appear after the next agent turn. Claude rows
  need the statusline plugin; Codex rows need a Codex session on this machine.
- **`added the hook lines`** — say that agterm's `hooks.conf` got three lines,
  which refresh the numbers and the inbox.
- **`added the Inbox Done command`** — say that agterm's `keymap.conf` got one
  command with no shortcut, which the inbox's ✓ runs.
- **`left … keymap.conf alone`** — pass the error on. The ✓ does nothing until
  the user fixes that file and runs this skill again.
- **`gh not found`** — the inbox needs GitHub's `gh`, logged in.
- **a failure line** — pass it on as is and stop; don't retry with raw
  `agtermctl` calls.

## In Codex

Codex's sandbox refuses agterm's socket and files outside the workspace, so
don't run it yourself. Give the user this command to run in a terminal, with
this skill's directory written out in full:

```
python3 "<this skill's directory>/../../scripts/limits-panel.py" setup
```

The hook and keymap lines then name this plugin version, so tell them to run it
again after a plugin update. The inbox collects only what Claude pushes.
