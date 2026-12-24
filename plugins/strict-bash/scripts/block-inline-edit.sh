#!/usr/bin/env bash
# PreToolUse hook (Bash): blocks editing files through an inline script —
# a python/node/ruby heredoc or -c/-e one-liner that writes a file, or an
# in-place `sed -i`.
#
# The approval prompt then shows the user a script they have to decode to
# find the one line being changed. The Edit tool (with replace_all for
# repeated text) does the same job and shows up as a readable diff.
#
# Perl is denied outright, whatever it does. Commands that only name it, like
# `grep perl f`, pass.

COMMAND=$(jq -r '.tool_input.command // empty')
[[ -z "$COMMAND" ]] && exit 0

B='(^|[[:space:];&|(`])'

# Flags such as -I or -u may come before the script source; -Ic counts as -c.
INTERP="${B}(python[0-9.]*|node|ruby)([[:space:]]+-[A-Za-z]+)*[[:space:]]+(-[[:space:]]|-$|-[A-Za-z]*[ce][[:space:]]|<<)"
WRITES="open\([^)]*['\"]([wax]|r\+)[bt+]*['\"]|write_text\(|write_bytes\(|writeFile(Sync)?\(|File\.write\("
SED_I="${B}sed[[:space:]]+([^|;&]*[[:space:]])?(-[A-Za-z]*i|--in-place)"

# Perl where a command name can start, also after VAR=x, sudo, xargs and such.
WRAP="([A-Za-z_][A-Za-z0-9_]*=[^[:space:]]*|([^[:space:]]*/)?(sudo|env|xargs|exec|time|nohup|timeout)([[:space:]]+(-[^[:space:]]+|[0-9]+[smh]?))*|command|do|then)[[:space:]]+"
PERL="(^|[;&|]|\\$\\(|-exec(dir)?[[:space:]])[[:space:]]*(${WRAP})*([^[:space:]]*/)?perl[0-9.]*([[:space:];|&)]|$)"
SH_PERL="${B}(ba|z)?sh[[:space:]]+-[a-z]*c[[:space:]]+['\"][[:space:]]*([^[:space:]]*/)?perl[0-9.]*[[:space:]]"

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

MSG="Editing files through an inline script or in-place sed is blocked: the user has to read the script to see what changes. Use the Edit tool instead (replace_all: true for text that repeats), so the change shows as a diff."

if echo "$COMMAND" | grep -Eq "$INTERP" && echo "$COMMAND" | grep -Eq "$WRITES"; then
  deny "$MSG"
fi

if echo "$COMMAND" | grep -Eq "$SED_I"; then
  deny "$MSG"
fi

# Quoted text is dropped first, so `grep -E "sed|perl "` passes.
if echo "$COMMAND" | sed -E "s/\"[^\"]*\"//g; s/'[^']*'//g" | grep -Eq "$PERL" ||
  echo "$COMMAND" | grep -Eq "$SH_PERL"; then
  deny "Running perl is blocked, in every form. Use the Edit tool to change a file, Read to view one, and grep or jq to filter text. Do not look for another way to run perl."
fi

exit 0
