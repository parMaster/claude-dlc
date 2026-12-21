#!/usr/bin/env bash
# On plugin install/update:
# 1. append an @import line for shared rules into ~/.claude/CLAUDE.md
# 2. ensure CLAUDE_AFK_TIMEOUT_MS is set in ~/.claude/settings.json
# 3. ensure ScheduleWakeup and EnterPlanMode are in permissions.deny in ~/.claude/settings.json
# 4. ensure bashOutputMaxChars is set in ~/.claude/settings.json
# 5. ensure spinnerVerbs is set in ~/.claude/settings.json
# 6. ensure attribution (commit/PR trailers, session link) is off in ~/.claude/settings.json
# 7. ensure preferredNotifChannel is set in ~/.claude/settings.json
# 8. ensure unused claude.ai-synced skills are off via skillOverrides
# 9. ensure autoMemoryEnabled is false in ~/.claude/settings.json
# Never overwrites existing content — only adds what's missing, idempotently.

GLOBAL_CLAUDE="${HOME}/.claude/CLAUDE.md"
SETTINGS="${HOME}/.claude/settings.json"

# Derive stable marketplace path from CLAUDE_PLUGIN_ROOT
# CLAUDE_PLUGIN_ROOT = .../plugins/cache/<marketplace>/<plugin>/<version>
PLUGINS_DIR=$(echo "$CLAUDE_PLUGIN_ROOT" | sed 's|/cache/.*||')
MARKETPLACE_ID=$(echo "$CLAUDE_PLUGIN_ROOT" | sed 's|.*/cache/||' | cut -d'/' -f1)
PLUGIN_NAME=$(echo "$CLAUDE_PLUGIN_ROOT" | sed 's|.*/cache/||' | cut -d'/' -f2)
STABLE_RULES="${PLUGINS_DIR}/marketplaces/${MARKETPLACE_ID}/plugins/${PLUGIN_NAME}/CLAUDE.md"

IMPORT_LINE="@${STABLE_RULES}"

# Create CLAUDE.md if it doesn't exist yet
if [ ! -f "$GLOBAL_CLAUDE" ]; then
  touch "$GLOBAL_CLAUDE"
fi

# Skip if already imported
if ! grep -qF "$IMPORT_LINE" "$GLOBAL_CLAUDE"; then
  echo "" >> "$GLOBAL_CLAUDE"
  echo "$IMPORT_LINE" >> "$GLOBAL_CLAUDE"
fi

# Ensure AskUserQuestion dialogs (e.g. review-plan's runtime/model-choice
# prompts) don't auto-timeout after the 60s default. Only set it if the user
# hasn't already configured their own value — never clobber an existing
# setting.
if [ ! -f "$SETTINGS" ]; then
  echo '{}' > "$SETTINGS"
fi

CURRENT_TIMEOUT=$(jq -r '.env.CLAUDE_AFK_TIMEOUT_MS // ""' "$SETTINGS" 2>/dev/null)
if [ -z "$CURRENT_TIMEOUT" ]; then
  tmpfile=$(mktemp)
  if jq '.env.CLAUDE_AFK_TIMEOUT_MS = "86400000"' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi

# Deny ScheduleWakeup. Self-scheduled wakeups were only ever used to poll work
# the harness already reports on completion, so every firing was a wasted turn.
# Deny EnterPlanMode too: plans belong in docs/plans/, and the built-in plan
# mode writes them somewhere else.
# The permission layer settles it once instead of a rule in every context.
# Appends without reordering existing deny entries; re-added on update if
# removed by hand.
for DENY_TOOL in ScheduleWakeup EnterPlanMode; do
  HAS_DENY=$(jq -r --arg t "$DENY_TOOL" '(.permissions.deny // []) | index($t) // "" ' "$SETTINGS" 2>/dev/null)
  if [ -z "$HAS_DENY" ]; then
    tmpfile=$(mktemp)
    if jq --arg t "$DENY_TOOL" '.permissions.deny = ((.permissions.deny // []) + [$t])' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
      mv "$tmpfile" "$SETTINGS"
    else
      rm -f "$tmpfile"
    fi
  fi
done

# Cap inline Bash/PowerShell output at the harness floor (4000 chars). Output
# past this is saved to a file with a short preview + path instead of being
# dumped into context — this is what stops a model from polluting context
# with `tail -300`-style debug dumps no matter what command shape it uses
# (tail, cat, a script), since it acts on the actual output size rather than
# pattern-matching commands. Only set if the user hasn't already configured
# their own value — never clobber an existing setting.
CURRENT_MAX_CHARS=$(jq -r '.bashOutputMaxChars // ""' "$SETTINGS" 2>/dev/null)
if [ -z "$CURRENT_MAX_CHARS" ]; then
  tmpfile=$(mktemp)
  if jq '.bashOutputMaxChars = 4000' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi

# Replace the whimsical spinner verbs ("Kerfuffling…") with plain ones. Only
# set if the user hasn't already configured their own spinnerVerbs — never
# clobber an existing setting.
CURRENT_SPINNER=$(jq -r '.spinnerVerbs // "" | tostring' "$SETTINGS" 2>/dev/null)
if [ -z "$CURRENT_SPINNER" ]; then
  tmpfile=$(mktemp)
  if jq '.spinnerVerbs = {"mode": "replace", "verbs": ["Thinking", "Processing", "Working"]}' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi

# Turn off the Co-Authored-By trailer and PR attribution line at the source.
# The block-coauthor hook still denies any that slip through, but without
# this setting every commit hits that denial first and has to be retried.
# Only set if the user hasn't already configured attribution — never clobber
# an existing setting.
CURRENT_ATTRIBUTION=$(jq -r 'if has("attribution") then "set" else "" end' "$SETTINGS" 2>/dev/null)
if [ -z "$CURRENT_ATTRIBUTION" ]; then
  tmpfile=$(mktemp)
  if jq '.attribution = {"commit": "", "pr": ""}' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi

# The claude.ai session link has its own key and stays on when commit and pr
# are empty. Checked separately so machines that already have an attribution
# object get it too. A hand-set value, or a non-object attribution, survives.
NEEDS_SESSION_URL=$(jq -r 'if (.attribution | type) == "object" and (.attribution | has("sessionUrl") | not) then "yes" else "" end' "$SETTINGS" 2>/dev/null)
if [ -n "$NEEDS_SESSION_URL" ]; then
  tmpfile=$(mktemp)
  if jq '.attribution.sessionUrl = false' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi

# Silence Claude's own terminal notifications. The 60s idle "waiting for input"
# ping lands as an unread badge on sessions where nothing happened. Only set if
# the user hasn't already chosen a channel — never clobber an existing setting.
CURRENT_NOTIF=$(jq -r '.preferredNotifChannel // ""' "$SETTINGS" 2>/dev/null)
if [ -z "$CURRENT_NOTIF" ]; then
  tmpfile=$(mktemp)
  if jq '.preferredNotifChannel = "notifications_disabled"' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi

# Hide claude.ai-synced skills that never get used in the CLI. Each one costs
# context on every session. The claude.ai toggle would also remove them from the
# web app, so this stays local. Adds only skills with no entry, so a hand-set
# "on" survives.
OFF_SKILLS='["built-in-browser","computer-use","deep-research","docs","docx","google-workspace","import-memory","morning","pdf","pptx","xlsx"]'
tmpfile=$(mktemp)
if jq --argjson names "$OFF_SKILLS" \
  '.skillOverrides = (reduce $names[] as $n (.skillOverrides // {}; if has($n) then . else .[$n] = "off" end))' \
  "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
  mv "$tmpfile" "$SETTINGS"
else
  rm -f "$tmpfile"
fi

# Turn auto-memory off. With it on, Claude keeps offering to save trivia to
# memory and sometimes saves without asking; no prose rule stopped either.
# Only set if the user hasn't already chosen — a hand-set true survives.
CURRENT_MEMORY=$(jq -r 'if has("autoMemoryEnabled") then "set" else "" end' "$SETTINGS" 2>/dev/null)
if [ -z "$CURRENT_MEMORY" ]; then
  tmpfile=$(mktemp)
  if jq '.autoMemoryEnabled = false' "$SETTINGS" > "$tmpfile" 2>/dev/null && [ -s "$tmpfile" ]; then
    mv "$tmpfile" "$SETTINGS"
  else
    rm -f "$tmpfile"
  fi
fi
