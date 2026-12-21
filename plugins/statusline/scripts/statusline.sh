#!/usr/bin/env bash
# Claude Code statusLine — based on robbyrussell Oh My Zsh theme
# The c_*/s_* color variables are read and set by name, which shellcheck can't follow
# shellcheck disable=SC2034,SC2154

input=$(cat)

cwd=$(echo "$input" | jq -r '.workspace.current_dir // .cwd')
# Drop the " (1M context)" suffix; the ctx segment already covers the context window
model=$(echo "$input" | jq -r '.model.display_name // "" | sub(" \\([^)]* context\\)$"; "")')
used_pct=$(echo "$input" | jq -r '.context_window.used_percentage // empty')
ctx_tokens=$(echo "$input" | jq -r '.context_window.total_input_tokens // empty')
session_pct=$(echo "$input" | jq -r '.rate_limits.five_hour.used_percentage // empty')
week_pct=$(echo "$input" | jq -r '.rate_limits.seven_day.used_percentage // empty')
reset_at=$(echo "$input" | jq -r '.rate_limits.five_hour.resets_at // empty')
cache_expires=$(echo "$input" | jq -r '.prompt_cache.expires_at // empty | floor')

# Feed agterm's limits panel: one file per Claude config dir, only once the panel's setup made the
# folder. Every open session re-renders with the limits from its own last response, so an idle one
# carries old numbers. Usage only grows within a window, so per window a later window wins, and
# within the same window the higher percent wins. A missing window keeps its last value.
limits_dir="${XDG_STATE_HOME:-$HOME/.local/state}/claude-dlc/limits-panel"
if [ -d "$limits_dir" ]; then
  limits_label=$(basename "${CLAUDE_CONFIG_DIR:-$HOME/.claude}")
  limits_label=${limits_label#.}
  limits_file="$limits_dir/claude-$limits_label.json"
  limits_old=/dev/null
  [ -f "$limits_file" ] && limits_old=$limits_file
  if limits_tmp=$(mktemp "$limits_dir/.claude-$limits_label.XXXXXX" 2>/dev/null); then
    echo "$input" | jq -c --arg label "$limits_label" --argjson now "$(date +%s)" --slurpfile old "$limits_old" '
      def newer($n; $o):
        $n != null and ($o == null or $n.resets_at > $o.resets_at
          or ($n.resets_at == $o.resets_at and $n.used_percentage >= $o.used_percentage));
      ($old[0] // {}) as $o
      | .rate_limits.seven_day as $w | .rate_limits.five_hour as $f
      | if newer($w; $o.seven_day) or newer($f; $o.five_hour) then
          {label: $label, updated_at: $now,
           seven_day: (if newer($w; $o.seven_day) then $w else $o.seven_day end),
           five_hour: (if newer($f; $o.five_hour) then $f else $o.five_hour end)}
        else empty end' > "$limits_tmp" 2>/dev/null
    if [ -s "$limits_tmp" ]; then mv "$limits_tmp" "$limits_file"; else rm -f "$limits_tmp"; fi
  fi
fi

# Basename of current dir (like %c in robbyrussell)
dir=$(basename "$cwd")

# Git branch (skip optional lock to avoid contention)
git_branch=""
if git_out=$(GIT_OPTIONAL_LOCKS=0 git -C "$cwd" symbolic-ref --short HEAD 2>/dev/null); then
  git_branch="$git_out"
elif git_out=$(GIT_OPTIONAL_LOCKS=0 git -C "$cwd" rev-parse --short HEAD 2>/dev/null); then
  git_branch="$git_out"
fi

# SGR code per segment; CLAUDE_STATUSLINE_COLORS overrides them as "key=sgr:key=sgr"
c_arrow='1;32' c_dir='0;36' c_git='1;34' c_branch='0;31' c_dirty='0;33' c_sep='2'
c_model='2' c_ctx='2' c_ctx_warn='0;35' c_cache='2' c_cache_warn='0;33' c_limits='2'
keys='arrow dir git branch dirty sep model ctx ctx_warn cache cache_warn limits'

# A bad pair is skipped: a wrong color beats a broken status line
IFS=: read -r -a pairs <<< "${CLAUDE_STATUSLINE_COLORS:-}"
for pair in "${pairs[@]}"; do
  case "$pair" in *=*) ;; *) continue ;; esac
  key=${pair%%=*}
  val=${pair#*=}
  case "$val" in *[!0-9\;]*) continue ;; esac
  case "$key" in
    arrow | dir | git | branch | dirty | sep | model | ctx | ctx_warn | cache | cache_warn | limits)
      printf -v "c_$key" '%s' "$val" ;;
  esac
done

# s_<key> holds the escape itself; NO_COLOR (non-empty, per no-color.org) blanks every one
esc=$'\033'
rst="${esc}[0m"
[ -n "${NO_COLOR:-}" ] && rst=''
for key in $keys; do
  code="c_$key"
  if [ -n "${NO_COLOR:-}" ]; then
    printf -v "s_$key" '%s' ''
  else
    printf -v "s_$key" '%s[%sm' "$esc" "${!code}"
  fi
done

# Build the line
printf '%s➜%s ' "$s_arrow" "$rst"
printf '%s%s%s' "$s_dir" "$dir" "$rst"

if [ -n "$git_branch" ]; then
  printf ' %sgit:(%s%s%s)%s' "$s_git" "$s_branch" "$git_branch" "$s_git" "$rst"
  git_status=$(GIT_OPTIONAL_LOCKS=0 git -C "$cwd" status --porcelain 2>/dev/null)
  if [ -n "$git_status" ]; then
    printf ' %s✗%s' "$s_dirty" "$rst"
  fi
fi

# Dim pipe before each segment after git, so the dim segments don't blur together
sep() { printf ' %s│%s ' "$s_sep" "$rst"; }

if [ -n "$model" ]; then
  printf '   %s%s%s' "$s_model" "$model" "$rst"
fi

if [ -n "$used_pct" ]; then
  # used_percentage counts against the autocompact window, so warn above 70% of it,
  # and never later than 300k tokens when that window is big
  ctx_color=$s_ctx
  if awk -v p="$used_pct" -v t="$ctx_tokens" 'BEGIN { exit !(p > 70 || t + 0 > 300000) }'; then
    ctx_color=$s_ctx_warn
  fi
  sep
  printf '%sctx %.0f%%%s' "$ctx_color" "$used_pct" "$rst"
fi

# Minutes until the prompt cache goes cold; refreshInterval keeps it ticking while idle
if [ -n "$cache_expires" ]; then
  cache_left=$((cache_expires - $(date +%s)))
  sep
  if [ "$cache_left" -le 0 ]; then
    printf '%scache cold%s' "$s_cache" "$rst"
  else
    cache_min=$(((cache_left + 59) / 60))
    cache_color=$s_cache
    if [ "$cache_min" -le 5 ]; then
      cache_color=$s_cache_warn
    fi
    printf '%scache %dm%s' "$cache_color" "$cache_min" "$rst"
  fi
fi

if [ -n "$session_pct" ] && [ -n "$week_pct" ]; then
  reset_time=""
  if [ -n "$reset_at" ]; then
    # BSD date takes the epoch with -r; GNU date reads -r as a file, so it needs -d @epoch
    reset_time=$({ date -r "$reset_at" "+%l:%M%p" || date -d "@$reset_at" "+%l:%M%p"; } 2>/dev/null | tr -d ' ' | tr '[:upper:]' '[:lower:]')
  fi
  sep
  if [ -n "$reset_time" ]; then
    printf '%s%.0f%% (%.0f%%) ↺%s%s' "$s_limits" "$session_pct" "$week_pct" "$reset_time" "$rst"
  else
    printf '%s%.0f%% (%.0f%%)%s' "$s_limits" "$session_pct" "$week_pct" "$rst"
  fi
fi

printf '\n'
