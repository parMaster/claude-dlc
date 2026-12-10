#!/usr/bin/env bash
# PreToolUse hook (Write): pushes back once on a new source file in a dir that
# already holds files of the same kind, so one more function or test lands in
# an existing file instead of a new single-function file.
#
# Only files that existed before the branch count as siblings: those tracked at
# the merge-base of HEAD and the default branch. Files the agent wrote on this
# branch don't count, so bootstrapping a project or a new package is never
# denied. The deny is once per path and session; the same Write sent again goes
# through, so a real new unit stays possible without the user's help.

INPUT=$(cat)
TOOL=$(jq -r '.tool_name // empty' <<<"$INPUT")
[[ "$TOOL" == "Write" ]] || exit 0
FILE=$(jq -r '.tool_input.file_path // empty' <<<"$INPUT")
[[ -z "$FILE" || -e "$FILE" ]] && exit 0

NAME=${FILE##*/}
EXT=$(tr '[:upper:]' '[:lower:]' <<<"${NAME##*.}")
[[ "$NAME" == *.* ]] || exit 0
case "$EXT" in
  go|js|jsx|ts|tsx|mjs|cjs|py|sh|bash|zsh|rb|java|kt|kts|rs|swift|c|h|cc|cpp|hpp) ;;
  *) exit 0 ;;
esac

DIR=$(dirname "$FILE")
[[ -d "$DIR" ]] || exit 0
ROOT=$(git -C "$DIR" rev-parse --show-toplevel 2>/dev/null) || exit 0
PREFIX=$(git -C "$DIR" rev-parse --show-prefix 2>/dev/null) || exit 0
git -C "$DIR" check-ignore -q -- "$NAME" 2>/dev/null && exit 0

# The commit the branch started from. With no remote default branch, HEAD.
BASE=HEAD
DEFAULT=$(git -C "$ROOT" symbolic-ref -q refs/remotes/origin/HEAD 2>/dev/null)
if [[ -n "$DEFAULT" ]]; then
  MB=$(git -C "$ROOT" merge-base HEAD "$DEFAULT" 2>/dev/null) && BASE=$MB
fi
# A repo with no commits has nothing that existed before.
git -C "$ROOT" rev-parse -q --verify "${BASE}^{commit}" >/dev/null 2>&1 || exit 0

is_test() {
  case "$1" in
    *_test.*|*.test.*|*.spec.*|*_spec.*|test_*.py|*Test.java|*Test.kt|*Tests.swift) return 0 ;;
  esac
  return 1
}

# The source file a test file covers: foo_test.go -> foo.go, test_foo.py -> foo.py.
subject_of() {
  local n="$1" e="${1##*.}"
  case "$n" in
    test_*.py) echo "${n#test_}" ;;
    *_test.*|*_spec.*) echo "${n%_*}.$e" ;;
    *.test.*|*.spec.*) local s="${n%.*}"; echo "${s%.*}.$e" ;;
    *Tests.swift) echo "${n%Tests.swift}.swift" ;;
    *Test.*) echo "${n%Test.*}.$e" ;;
  esac
}

SIBLINGS=()
while IFS= read -r path; do
  [[ -z "$path" ]] && continue
  base=${path##*/}
  [[ "$(tr '[:upper:]' '[:lower:]' <<<"${base##*.}")" == "$EXT" ]] || continue
  [[ -f "$ROOT/$path" ]] || continue
  SIBLINGS+=("$base")
done < <(git -C "$ROOT" ls-tree --name-only "$BASE" -- ${PREFIX:+"$PREFIX"} 2>/dev/null)
[[ ${#SIBLINGS[@]} -eq 0 ]] && exit 0

IS_TEST=false
if is_test "$NAME"; then
  IS_TEST=true
  # A new source file's own test is the expected pair.
  SUBJECT=$(subject_of "$NAME")
  if [[ -n "$SUBJECT" && -f "$DIR/$SUBJECT" ]]; then
    for s in "${SIBLINGS[@]}"; do [[ "$s" == "$SUBJECT" ]] && { SUBJECT=""; break; }; done
    [[ -n "$SUBJECT" ]] && exit 0
  fi
  TESTS=()
  for s in "${SIBLINGS[@]}"; do is_test "$s" && TESTS+=("$s"); done
  if [[ ${#TESTS[@]} -gt 0 ]]; then SIBLINGS=("${TESTS[@]}"); else IS_TEST=false; fi
fi

# Deny once per path in this session.
SID=$(jq -r '.session_id // "nosession"' <<<"$INPUT")
MARKS="${TMPDIR:-/tmp}/claude-new-file-gate/${SID//\//_}"
MARK="$MARKS/$(printf '%s' "$FILE" | cksum | cut -d' ' -f1)"
[[ -e "$MARK" ]] && exit 0
mkdir -p "$MARKS" && : >"$MARK"

SHOW=$(printf '%s\n' "${SIBLINGS[@]}" | head -15 | paste -sd ',' - | sed 's/,/, /g')
[[ ${#SIBLINGS[@]} -gt 15 ]] && SHOW+=", and $(( ${#SIBLINGS[@]} - 15 )) more"
REL="${PREFIX}${NAME}"
RETRY="If none fits, say in chat why, then send the same Write again; it goes through."

if $IS_TEST; then
  REASON="$REL is a new test file, but ${PREFIX:-the repo root} already has tests: $SHOW. Add the test to the one that covers this area, and reuse its helpers instead of writing new ones. $RETRY"
else
  REASON="$REL is a new file, but ${PREFIX:-the repo root} already has: $SHOW. Put this code into the one it fits. A new file is for a new unit (a type, a handler, a package), not one more function. $RETRY"
fi

jq -n --arg r "$REASON" '{
  hookSpecificOutput: {
    hookEventName: "PreToolUse",
    permissionDecision: "deny",
    permissionDecisionReason: $r
  }
}'
exit 0
