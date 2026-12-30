#!/usr/bin/env bash
# Hook for the events that begin or end a turn: hands the event to `taskhub turn`, so
# the task list shows when an agent stopped without a report.
#
# Only a session that the task list started has TASKHUB_START. A headless `claude -p`
# inside it inherits the variable, but its turns are not the agent's.
#
# It always exits 0 and prints nothing: exit 2 would keep Claude from stopping, and
# Claude reads what a UserPromptSubmit hook prints.

[ -n "${TASKHUB_START:-}" ] && [ "${CLAUDE_CODE_ENTRYPOINT:-}" = cli ] || exit 0
taskhub turn >/dev/null 2>&1
exit 0
