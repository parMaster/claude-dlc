---
name: limits-panel
description: Show weekly and 5-hour usage for every Claude account and Codex on this machine in an agterm sidebar panel, with day marks and a pace marker, plus a count of sessions that need the user. Activates on "/agterm:limits-panel", "show my limits in the sidebar", "open the limits panel", "set up the limits panel", "add the usage panel to agterm".
allowed-tools: Bash
---

# Limits Panel

Sets up the panel and opens it at the bottom of the sidebar in every open agterm
window. Rerunning it is safe: it refreshes the page, resizes the panel to the
current rows and adds it to windows opened since.

Run exactly this form, one plain command, so the plugin's hook approves it
without a prompt:

```
python3 "${CLAUDE_PLUGIN_ROOT}/scripts/limits-panel.py" setup
```

It prints the rows it found and whether the panel opened. Pass that on in one
or two sentences. Then add only what applies:

- **`rows: none yet`** — the rows appear after the next agent turn. Claude rows
  need the statusline plugin; Codex rows need a Codex session on this machine.
- **`added the status hook`** — say that agterm's `hooks.conf` got one line, which
  refreshes the numbers after each agent turn.
- **a failure line** — pass it on as is and stop; don't retry with raw
  `agtermctl` calls.

## In Codex

Codex's sandbox refuses agterm's socket and files outside the workspace, so
don't run it yourself. Give the user this command to run in a terminal, with
this skill's directory written out in full:

```
python3 "<this skill's directory>/../../scripts/limits-panel.py" setup
```

The hook line then names this plugin version, so tell them to run it again
after a plugin update.
