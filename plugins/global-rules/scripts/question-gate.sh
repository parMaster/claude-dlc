#!/usr/bin/env bash
# PreToolUse hook (AskUserQuestion): makes ad-hoc questions readable.
#
# - A call with more than one question is denied: the user sees them all at
#   once, and an earlier answer can change what the later ones should be.
# - A call that sets metadata.source is a skill's fixed-option question
#   (Claude or Codex, which model) and passes untouched.
# - Any other call needs a briefing: enough plain chat text right before it,
#   since the last user prompt or tool result. The widget is small, so without
#   a briefing the model crams context into the question and it gets cryptic.
#
# The hook never blocks on its own failure: no transcript, or a transcript
# that never shows this call, allows the question.

MIN_BRIEFING_CHARS=300
# The transcript is written asynchronously, so this call's tool_use line can
# land a moment after the hook starts. Poll for it, in tenths of a second.
MAX_WAIT_TENTHS=30
# A briefing sits right before the call, so a short window of lines is enough
# and keeps a large transcript cheap to read.
WINDOW_LINES=200

INPUT=$(cat)

deny() {
  jq -n --arg r "$1" '{
    hookSpecificOutput: {
      hookEventName: "PreToolUse",
      permissionDecision: "deny",
      permissionDecisionReason: $r
    }
  }'
  exit 0
}

COUNT=$(jq '.tool_input.questions | length' <<<"$INPUT" 2>/dev/null)
if [[ "${COUNT:-0}" =~ ^[0-9]+$ ]] && (( COUNT > 1 )); then
  deny "Ask one question per AskUserQuestion call, then wait for the answer before asking the next. The user sees every question in a call at once, and an earlier answer can change what the later questions should be."
fi

SOURCE=$(jq -r '.tool_input.metadata.source // empty' <<<"$INPUT" 2>/dev/null)
[[ -n "$SOURCE" ]] && exit 0

TRANSCRIPT=$(jq -r '.transcript_path // empty' <<<"$INPUT" 2>/dev/null)
ID=$(jq -r '.tool_use_id // empty' <<<"$INPUT" 2>/dev/null)
[[ -f "$TRANSCRIPT" && -n "$ID" ]] || exit 0

LINE=""
for ((i = 0; i <= MAX_WAIT_TENTHS; i++)); do
  LINE=$(grep -nF "\"$ID\"" "$TRANSCRIPT" | head -1 | cut -d: -f1)
  [[ -n "$LINE" ]] && break
  (( i < MAX_WAIT_TENTHS )) && sleep 0.1
done
[[ -n "$LINE" ]] || exit 0

# Sum the assistant text between the last user line (a prompt or a tool
# result) and this call. Other line types (attachments, API records) don't
# reset the count, and a line that fails to parse is skipped.
CHARS=$(head -n "$LINE" "$TRANSCRIPT" | tail -n "$WINDOW_LINES" | jq -nR '
  reduce (inputs | fromjson? | select(type == "object")) as $l (0;
    if $l.type == "user" then 0
    elif $l.type == "assistant" then
      . + ([($l.message.content // [])[]? | select(type == "object" and .type == "text") | .text | length] | add // 0)
    else . end)' 2>/dev/null)
[[ "$CHARS" =~ ^[0-9]+$ ]] || exit 0

if (( CHARS < MIN_BRIEFING_CHARS )); then
  # The length goes into the message so a model whose briefing was a bit
  # short knows why it was denied, instead of retrying the same text.
  deny "Before asking, explain this decision in chat as ordinary text, a short paragraph or a list: what the decision is, what each option does and what it changes, and which one you recommend and why. Write it in the user's terms, as what they will see or get, not in names of internal mechanisms they never asked about. Then call AskUserQuestion again with a short question that names the decision. The widget covers about five lines above itself, so the question text still names the decision and carries the one-line reason for your recommendation. The chat text right before this call was $CHARS characters; a briefing needs at least $MIN_BRIEFING_CHARS."
fi

exit 0
