#!/usr/bin/env bash
# PreToolUse hook (Bash): denies git, make or go with a -C flag that points
# at the directory the command already runs in, like `git -C /repo fetch`
# from /repo. Allow rules such as Bash(git fetch:*) don't match the -C form,
# so the call asks for permission for nothing. The denial tells Claude to
# drop -C. A -C to any other directory passes. For git, the toplevel of the
# current repo counts as the same place; for make and go it doesn't, because
# there it picks a different Makefile or package set.
# This hook never approves anything; it only denies or stays silent.

INPUT=$(cat)

# These modes don't prompt for Bash, so a retry buys nothing there.
case "$(jq -r '.permission_mode // empty' <<< "$INPUT")" in
  bypassPermissions | auto) exit 0 ;;
esac

CMD=$(jq -r '.tool_input.command // empty' <<< "$INPUT")
CWD=$(jq -r '.cwd // empty' <<< "$INPUT")
[ -n "$CMD" ] && [ -n "$CWD" ] || exit 0
[[ $CMD == *-C* || $CMD == *--directory* ]] || exit 0

# Byte indexing; in a UTF-8 locale ${CMD:i:1} rescans the string every time.
export LC_ALL=C

# Splits the first command (up to an unquoted |, ;, & or newline) into words,
# removing quotes the way the shell would.
TOKENS=()
tok='' have=0 state=normal i=0 n=${#CMD}
while (( i < n )); do
  c=${CMD:i:1}
  case $state in
    sq)
      if [ "$c" = "'" ]; then state=normal; else tok+=$c; fi ;;
    dq)
      case $c in
        '"') state=normal ;;
        "\\")
          nx=${CMD:i+1:1}
          if [[ $nx == [\"\$\`\\] ]]; then tok+=$nx; ((i++)); else tok+=$c; fi ;;
        *) tok+=$c ;;
      esac ;;
    normal)
      case $c in
        ' ' | $'\t')
          if (( have )); then TOKENS+=("$tok"); fi
          tok='' have=0 ;;
        "'") state=sq have=1 ;;
        '"') state=dq have=1 ;;
        "\\") tok+=${CMD:i+1:1}; ((i++)); have=1 ;;
        '|' | ';' | '&' | $'\n') break ;;
        *) tok+=$c; have=1 ;;
      esac ;;
  esac
  ((i++))
done
if (( have )) && [ "$state" = normal ]; then TOKENS+=("$tok"); fi

(( ${#TOKENS[@]} >= 2 )) || exit 0
TOOL=${TOKENS[0]}
DIRS=()

case $TOOL in
  git)
    # -C is a global option: it sits before the subcommand. After it, -C is
    # another flag (git commit -C <commit>).
    j=1
    while (( j < ${#TOKENS[@]} )); do
      t=${TOKENS[j]}
      case $t in
        -C) DIRS+=("${TOKENS[j+1]}"); ((j += 2)); continue ;;
        -c) ((j += 2)); continue ;;
        -*) ((j++)); continue ;;
        *) break ;;
      esac
    done ;;
  make)
    # make takes options anywhere among its arguments.
    j=1
    while (( j < ${#TOKENS[@]} )); do
      t=${TOKENS[j]}
      case $t in
        -C | --directory) DIRS+=("${TOKENS[j+1]}"); ((j++)) ;;
        --directory=*) DIRS+=("${t#--directory=}") ;;
        -C?*) DIRS+=("${t#-C}") ;;
      esac
      ((j++))
    done ;;
  go)
    # go takes -C only as the first flag after the subcommand.
    t=${TOKENS[2]:-}
    case $t in
      -C | --C) DIRS+=("${TOKENS[3]:-}") ;;
      -C=* | --C=*) DIRS+=("${t#*=}") ;;
    esac ;;
  *) exit 0 ;;
esac

# Several make -C flags stack on each other; leave that to the normal flow.
(( ${#DIRS[@]} == 1 )) || exit 0
DIR=${DIRS[0]}
[ -n "$DIR" ] || exit 0

# A quoted ~ reaches the hook as a literal ~, so expand it here.
# shellcheck disable=SC2088
case $DIR in
  '~') DIR=$HOME ;;
  '~/'*) DIR=$HOME/${DIR#'~/'} ;;
  /*) ;;
  *) DIR=$CWD/$DIR ;;
esac

# pwd -P on both sides, so /tmp and /private/tmp compare equal on macOS.
REAL_DIR=$(cd "$DIR" 2>/dev/null && pwd -P) || exit 0
REAL_CWD=$(cd "$CWD" 2>/dev/null && pwd -P) || exit 0

SAME=
if [ "$REAL_DIR" = "$REAL_CWD" ]; then
  SAME="already runs in $CWD"
elif [ "$TOOL" = git ]; then
  TOP=$(git -C "$REAL_CWD" rev-parse --show-toplevel 2>/dev/null)
  if [ -n "$TOP" ] && [ "$REAL_DIR" = "$(cd "$TOP" && pwd -P)" ]; then
    SAME="already runs inside the repo at $TOP"
  fi
fi
[ -n "$SAME" ] || exit 0

jq -n --arg reason "This $TOOL command $SAME, so -C changes nothing. Run it again without -C: allow rules don't match the -C form, so it asks for permission for no reason." '{
  hookSpecificOutput: {
    hookEventName: "PreToolUse",
    permissionDecision: "deny",
    permissionDecisionReason: $reason
  }
}'
exit 0
