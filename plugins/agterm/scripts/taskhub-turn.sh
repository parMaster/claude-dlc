#!/usr/bin/env bash
# Hook for the events that begin or end a turn or a conversation: hands the event to
# `taskhub turn`, so TaskHub shows when an agent stopped without a report.
#
# With `deliver`, for the end of a batch of tool calls: prints what the user wrote to the
# agent in TaskHub, in the form that Claude reads in the middle of a turn.
#
# With `turn-or-deliver`, for a new prompt and the end of a tool: the same in Codex, which
# has no event for the end of a batch and gets its ring as a prompt. In Claude it is a
# plain turn event.
#
# With `prompt`, for a permission prompt: waits until the user answers in TaskHub and
# prints that answer. In Claude the dialog in the session works meanwhile, and Claude Code
# ends this script when the user says no there. Codex shows no dialog while this waits. It
# also asks here for the agent's reports, which are approved at once: another hook for them
# would not help, because Codex waits for all of its hooks.
#
# Only a session that TaskHub started has TASKHUB_START. A headless `claude -p`
# inside it inherits the variable, but its turns are not the agent's. TASKHUB_AGENT names
# the agent there. A run of another agent inside the session is told apart by taskhub.
#
# It always exits 0 and prints nothing else: exit 2 would keep the agent from stopping, and
# Claude reads what a UserPromptSubmit hook prints.

[ -n "${TASKHUB_START:-}" ] || exit 0
MODE=${1:-}
if [ "${TASKHUB_AGENT:-}" = codex ]; then
  [ "$MODE" = turn-or-deliver ] && MODE=deliver
  [ "$MODE" = prompt ] && MODE=codex-prompt
else
  [ "${CLAUDE_CODE_ENTRYPOINT:-}" = cli ] || exit 0
fi
case "$MODE" in
  # what a failing or older taskhub printed is not for the agent
  deliver) text=$(taskhub deliver working 2>/dev/null) && [ -n "$text" ] && printf '%s\n' "$text" ;;
  prompt) text=$(taskhub prompt 2>/dev/null) && [ -n "$text" ] && printf '%s\n' "$text" ;;
  codex-prompt)
    event=$(cat)
    text=$(printf '%s' "$event" | bash "$(dirname "${BASH_SOURCE[0]}")/approve-overlay.sh" report 2>/dev/null)
    if [ -z "$text" ]; then
      text=$(printf '%s' "$event" | taskhub prompt 2>/dev/null) || text=
    fi
    [ -n "$text" ] && printf '%s\n' "$text"
    ;;
  *) taskhub turn >/dev/null 2>&1 ;;
esac
exit 0
