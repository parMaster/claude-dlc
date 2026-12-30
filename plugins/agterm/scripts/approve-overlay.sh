#!/usr/bin/env bash
# PreToolUse hook (Bash): approves a single plain call of this plugin's
# overlay.sh with a viewer kind (html, url), of its webrev.py with review,
# wait, result or reply, of limits-panel.py setup, or of agterm-spawn.sh /
# codex-spawn.sh, so opening a page or spawning a session works without a
# permission rule in settings. A saved rule can't do it: the script path holds
# the plugin version. Skill allowed-tools can't either: it doesn't bypass the
# auto-mode classifier. It also approves `taskhub setup` and `taskhub open`.
#
# Anything else gets no output, leaving the normal permission flow in charge;
# this hook never denies.

COMMAND=$(jq -r '.tool_input.command // empty')
[ -n "$COMMAND" ] || exit 0

# Must be this plugin's script, not any file with the same name.
ROOT="${CLAUDE_PLUGIN_ROOT:-}"
[ -n "$ROOT" ] || exit 0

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
  jq -n --arg reason "$1" '{
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: "allow",
      permissionDecisionReason: $reason
    }
  }'
  exit 0
}

# mailbox-chat.py: `status`, `status --wait-codex`, or `say --stdin` fed by one
# quoted heredoc. A quoted heredoc expands nothing, so its body is plain text; the
# end marker must be the last line, or the shell would run whatever follows it.
if REST=$(strip_prefix python3 mailbox-chat.py); then
  [ "$REST" = status ] && allow "agterm mailbox chat: status of the other pane"
  [ "$REST" = "status --wait-codex" ] && allow "agterm mailbox chat: wait for Codex in the other pane"
  case "$REST" in *$'\r'*) exit 0 ;; esac
  FIRST=${REST%%$'\n'*}
  [ "$FIRST" != "$REST" ] || exit 0
  [[ "$FIRST" =~ ^say\ --stdin\ \<\<\'([A-Za-z_][A-Za-z0-9_]*)\'$ ]] || exit 0
  TAG=${BASH_REMATCH[1]}
  BODY=${REST#*$'\n'}
  [ "${BODY##*$'\n'}" = "$TAG" ] || [ "$BODY" = "$TAG" ] || exit 0
  case "$BODY" in "$TAG") ;; *) BODY=${BODY%$'\n'*} ;; esac
  [ "$BODY" = "$TAG" ] && exit 0
  while IFS= read -r line; do
    [ "$line" = "$TAG" ] && exit 0
  done <<< "$BODY"
  allow "agterm mailbox chat: send a message to the other pane"
fi

# limits-panel.py: only the bare `setup`, which writes the panel's own files and opens it
if REST=$(strip_prefix python3 limits-panel.py); then
  [ "$REST" = setup ] && allow "agterm limits panel: set up and open it in the sidebar"
  exit 0
fi

# taskhub, a binary the user installed: only the bare `setup` and `open`, which write
# the list's own files and show it. Its name is looked up on the PATH, like python3.
case "$COMMAND" in
  "taskhub setup" | "taskhub open") allow "agterm task list: set up and open it" ;;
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
