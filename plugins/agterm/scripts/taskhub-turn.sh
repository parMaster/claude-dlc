#!/usr/bin/env bash
# Hook for the events that begin or end a turn or a conversation: hands the event to
# `taskhub turn`, so the task list shows when an agent stopped without a report.
#
# With `deliver`, for the end of a batch of tool calls: prints what the user wrote to the
# agent in the task list, in the form that Claude reads in the middle of a turn.
#
# Only a session that the task list started has TASKHUB_START. A headless `claude -p`
# inside it inherits the variable, but its turns are not the agent's.
#
# It always exits 0 and prints nothing else: exit 2 would keep Claude from stopping, and
# Claude reads what a UserPromptSubmit hook prints.

[ -n "${TASKHUB_START:-}" ] && [ "${CLAUDE_CODE_ENTRYPOINT:-}" = cli ] || exit 0
if [ "${1:-}" = deliver ]; then
  # what a failing or older taskhub printed is not for Claude
  text=$(taskhub deliver working 2>/dev/null) && [ -n "$text" ] && printf '%s\n' "$text"
else
  taskhub turn >/dev/null 2>&1
fi
exit 0
