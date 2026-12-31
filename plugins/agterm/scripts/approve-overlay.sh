#!/usr/bin/env bash
# PreToolUse hook (Bash): approves a single plain call of this plugin's
# overlay.sh with a viewer kind (html, url), of its webrev.py with review,
# wait, result or reply, of limits-panel.py setup, or of agterm-spawn.sh /
# codex-spawn.sh, so opening a page or spawning a session works without a
# permission rule in settings. A saved rule can't do it: the script path holds
# the plugin version. Skill allowed-tools can't either: it doesn't bypass the
# auto-mode classifier. It also approves `taskhub setup` and `taskhub open`, and
# the reports `taskhub stage`, `plan`, `need` and `finish`, and `taskhub add <folder>`,
# each with its text in a heredoc.
#
# Anything else gets no output, leaving the normal permission flow in charge;
# this hook never denies.
#
# Codex runs the same hook, but it knows no approval there and shows one as a failure, so
# its calls, which are the ones with a turn_id, get no output either. With `report`,
# taskhub-turn.sh asks for a PermissionRequest of Codex. Then only the reports and `add`
# are approved, in the form of that event.

MODE=${1:-}
EVENT=$(cat)
if [ "$MODE" = report ]; then
  COMMAND=$(jq -r 'select(.tool_name == "Bash") | .tool_input.command // empty' <<< "$EVENT")
else
  COMMAND=$(jq -r 'select(.turn_id == null) | .tool_input.command // empty' <<< "$EVENT")
fi
[ -n "$COMMAND" ] || exit 0

# Must be this plugin's script, not any file with the same name.
ROOT="${CLAUDE_PLUGIN_ROOT:-}"
[ -n "$ROOT" ] || [ "$MODE" = report ] || exit 0

# Strips "<runner> <script path> " in any of its spellings; prints the rest.
strip_prefix() {
  local runner=$1 script=$2 prefix
  for prefix in "$runner \"$ROOT/scripts/$script\" " "$runner $ROOT/scripts/$script " \
                "$runner \"\${CLAUDE_PLUGIN_ROOT}/scripts/$script\" " "$runner \${CLAUDE_PLUGIN_ROOT}/scripts/$script "; do
    if [ "${COMMAND#"$prefix"}" != "$COMMAND" ]; then printf '%s' "${COMMAND#"$prefix"}"; return 0; fi
  done
  return 1
}

allow() {
  if [ "$MODE" = report ]; then
    printf '%s\n' '{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}'
    exit 0
  fi
  jq -n --arg reason "$1" '{
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: "allow",
      permissionDecisionReason: $reason
    }
  }'
  exit 0
}

# Prints what stands before the `<<` when a command is one call fed by one quoted
# heredoc, and fails for anything else. A quoted heredoc expands nothing, so its body
# is plain text; the end marker must be the last line, or the shell would run whatever
# follows it. The caller must check all of what this prints, because a shell may expand it.
before_heredoc() {
  local text=$1 first call tag body line
  local re="^([^<]+) <<'([A-Za-z_][A-Za-z0-9_]*)'\$"
  case "$text" in *$'\r'*) return 1 ;; esac
  first=${text%%$'\n'*}
  [ "$first" != "$text" ] || return 1
  [[ "$first" =~ $re ]] || return 1
  call=${BASH_REMATCH[1]} tag=${BASH_REMATCH[2]}
  body=${text#*$'\n'}
  [ "$body" != "$tag" ] && [ "${body##*$'\n'}" = "$tag" ] || return 1
  while IFS= read -r line; do
    [ "$line" = "$tag" ] && return 1
  done <<< "${body%$'\n'*}"
  printf '%s' "$call"
}

# An agent's reports on its own task, and `taskhub add` with one folder, plain or in double
# quotes, which only writes a task down. taskhub checks the name of the stage.
# `taskhub agent` starts an agent, and no agent has a reason to call it.
approve_report() {
  local call plain='[A-Za-z0-9/._~-]+' quoted='"[^"$`\]+"'
  call=$(before_heredoc "$COMMAND")
  [[ "$call" =~ ^taskhub\ (stage\ [a-z]+|plan\ [0-9]+|need|finish)$ ]] && allow "TaskHub: report on this session's task"
  [[ "$call" =~ ^taskhub\ add\ ($plain|$quoted)$ ]] && allow "TaskHub: add a task without starting it"
  exit 0
}

[ "$MODE" = report ] && approve_report

# mailbox-chat.py:`status`, `status --wait-codex`, or `say --stdin` with a heredoc.
if REST=$(strip_prefix python3 mailbox-chat.py); then
  [ "$REST" = status ] && allow "agterm mailbox chat: status of the other pane"
  [ "$REST" = "status --wait-codex" ] && allow "agterm mailbox chat: wait for Codex in the other pane"
  [ "$(before_heredoc "$REST")" = "say --stdin" ] && allow "agterm mailbox chat: send a message to the other pane"
  exit 0
fi

# limits-panel.py: only the bare `setup`, which writes the panel's own files and opens it
if REST=$(strip_prefix python3 limits-panel.py); then
  [ "$REST" = setup ] && allow "agterm limits panel: set up and open it in the sidebar"
  exit 0
fi

# taskhub, a binary the user installed: only the bare `setup` and `open`, which write
# TaskHub's own files and show it. Its name is looked up on the PATH, like python3.
case "$COMMAND" in
  "taskhub setup" | "taskhub open") allow "TaskHub: set up and open it" ;;
  "taskhub "*) approve_report ;;
esac

# Spawn scripts: "<cwd>" "<name>" "<prompt file>" ["<flags>"]. The script types
# the flags raw into the new session's shell, so they may only pick a model.
# The handoff scripts are left out on purpose: they start a session that
# edits without asking, so they keep the prompt.
for script in agterm-spawn.sh codex-spawn.sh; do
  REST=$(strip_prefix bash "$script") || continue
  case "$REST" in *$'\n'* | *$'\r'*) exit 0 ;; esac
  C='[^]"$`;|&<>\]'
  [[ "$REST" =~ ^\"($C+)\"\ \"($C+)\"\ \"($C+)\"(\ \"($C*)\")?$ ]] || exit 0
  FLAGS=${BASH_REMATCH[5]}
  [ -z "$FLAGS" ] || [[ "$FLAGS" =~ ^--model\ [A-Za-z0-9._-]+$ ]] || exit 0
  allow "agterm: spawn a new session for a task"
done

if REST=$(strip_prefix bash overlay.sh); then
  KINDS="html url"
  REASON="agterm overlay viewer (html/url) on the current session"
elif REST=$(strip_prefix python3 webrev.py); then
  # a bare review opens the newest plan
  KINDS="review wait result reply"
  [ "$REST" = review ] && REST="review "
  REASON="agterm webrev review page on the current session"
else
  exit 0
fi

# No chaining, substitution, redirects or expansions in the arguments.
case "$REST" in
  *[\;\&\|\<\>\`\$]* | *$'\n'* | *$'\r'*) exit 0 ;;
esac

MATCHED=
for kind in $KINDS; do
  [ "${REST#"$kind "}" != "$REST" ] && MATCHED=1
done
[ -n "$MATCHED" ] || exit 0

jq -n --arg reason "$REASON" '{
  hookSpecificOutput: {
    hookEventName: "PreToolUse",
    permissionDecision: "allow",
    permissionDecisionReason: $reason
  }
}'
exit 0
