#!/usr/bin/env bash
set -euo pipefail

PASS=0
FAIL=0
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"

# Simulated CLAUDE_PLUGIN_ROOT — matches the path structure the scripts expect:
# .../plugins/cache/<marketplace>/<plugin>/<version>
FAKE_PLUGIN_ROOT_BASE="/tmp/claude-dlc-test/plugins/cache"
STATUSLINE_ROOT="${FAKE_PLUGIN_ROOT_BASE}/parmaster-claude-dlc/statusline/1.0.3"
GLOBALRULES_ROOT="${FAKE_PLUGIN_ROOT_BASE}/parmaster-claude-dlc/global-rules/1.0.1"

pass() { echo "  PASS: $1"; PASS=$((PASS + 1)); }
fail() { echo "  FAIL: $1"; FAIL=$((FAIL + 1)); }

assert_eq() {
  local desc="$1" expected="$2" actual="$3"
  if [ "$actual" = "$expected" ]; then pass "$desc"; else fail "$desc (expected: '$expected', got: '$actual')"; fi
}

assert_contains() {
  local desc="$1" needle="$2" haystack="$3"
  if echo "$haystack" | grep -qF -- "$needle"; then pass "$desc"; else fail "$desc (expected to contain: '$needle')"; fi
}

assert_not_contains() {
  local desc="$1" needle="$2" haystack="$3"
  if echo "$haystack" | grep -qF -- "$needle"; then fail "$desc (expected NOT to contain: '$needle')"; else pass "$desc"; fi
}

run_setup() {
  local script="$1" plugin_root="$2"
  HOME="$TEST_HOME" CLAUDE_PLUGIN_ROOT="$plugin_root" bash "$script"
}

# ---------------------------------------------------------------------------
# statusline/setup.sh
# ---------------------------------------------------------------------------

STATUSLINE_SCRIPT="${REPO_ROOT}/plugins/statusline/scripts/setup.sh"
STABLE_STATUSLINE="${FAKE_PLUGIN_ROOT_BASE%/cache}/marketplaces/parmaster-claude-dlc/plugins/statusline/scripts/statusline.sh"

echo "statusline/setup.sh"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$STATUSLINE_SCRIPT" "$STATUSLINE_ROOT"
result=$(jq -r '.statusLine.command // ""' "${TEST_HOME}/.claude/settings.json")
assert_contains "writes statusLine when settings.json exists" "statusline.sh" "$result"
result=$(jq -r '.statusLine.refreshInterval // ""' "${TEST_HOME}/.claude/settings.json")
assert_eq "writes refreshInterval 60" "60" "$result"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
jq --arg cmd "bash ${STABLE_STATUSLINE}" '.statusLine = {"type":"command","command":$cmd,"refreshInterval":30}' <<< '{}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$STATUSLINE_SCRIPT" "$STATUSLINE_ROOT"
result=$(jq -r '.statusLine.refreshInterval' "${TEST_HOME}/.claude/settings.json")
assert_eq "keeps user's own refreshInterval" "30" "$result"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
EXPECTED_CMD="bash ${STABLE_STATUSLINE}"
jq --arg cmd "$EXPECTED_CMD" '.statusLine = {"type":"command","command":$cmd}' <<< '{}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$STATUSLINE_SCRIPT" "$STATUSLINE_ROOT"
result=$(jq -r '.statusLine.command' "${TEST_HOME}/.claude/settings.json")
assert_eq "keeps command when statusLine already correct" "$EXPECTED_CMD" "$result"
result=$(jq -r '.statusLine.refreshInterval // ""' "${TEST_HOME}/.claude/settings.json")
assert_eq "adds refreshInterval to an existing plugin statusLine" "60" "$result"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"statusLine":{"type":"command","command":"bash /usr/local/bin/my-statusline.sh"}}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$STATUSLINE_SCRIPT" "$STATUSLINE_ROOT"
result=$(jq -r '.statusLine.command' "${TEST_HOME}/.claude/settings.json")
assert_eq "skips if user has non-plugin statusLine" "bash /usr/local/bin/my-statusline.sh" "$result"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
run_setup "$STATUSLINE_SCRIPT" "$STATUSLINE_ROOT"
assert_not_contains "skips if settings.json missing" "statusLine" "$(ls "${TEST_HOME}/.claude/")"
rm -rf "$TEST_HOME"

# ---------------------------------------------------------------------------
# statusline/statusline.sh
# ---------------------------------------------------------------------------

STATUSLINE_RENDER="${REPO_ROOT}/plugins/statusline/scripts/statusline.sh"

echo "statusline/statusline.sh"

render() { echo "$1" | bash "$STATUSLINE_RENDER"; }

now=$(date +%s)
result=$(render "{\"cwd\":\"/tmp\",\"prompt_cache\":{\"ttl\":\"1h\",\"expires_at\":$((now + 1070))}}")
assert_contains "shows minutes left on a warm cache" "cache 18m" "$result"

result=$(render "{\"cwd\":\"/tmp\",\"prompt_cache\":{\"ttl\":\"1h\",\"expires_at\":$((now - 10))}}")
assert_contains "shows cold after the cache expires" "cache cold" "$result"

result=$(render '{"cwd":"/tmp"}')
assert_not_contains "hides cache segment without prompt_cache" "cache" "$result"
assert_not_contains "no separator without segments" "│" "$result"

result=$(render '{"cwd":"/tmp","model":{"display_name":"Opus 5.5"},"rate_limits":{"five_hour":{"used_percentage":33},"seven_day":{"used_percentage":53}}}')
assert_contains "separates segments with a pipe" "│" "$result"
assert_contains "shows weekly usage in parentheses" "33% (53%)" "$result"

# 1700000000 is 22:13 UTC
result=$(echo '{"cwd":"/tmp","rate_limits":{"five_hour":{"used_percentage":33,"resets_at":1700000000},"seven_day":{"used_percentage":53}}}' | TZ=UTC bash "$STATUSLINE_RENDER")
assert_contains "shows the session reset time" "↺10:13pm" "$result"

result=$(render '{"cwd":"/tmp","model":{"display_name":"Opus 5.5 (1M context)"}}')
assert_contains "keeps the model name" "Opus 5.5" "$result"
assert_not_contains "drops the context size suffix" "(1M context)" "$result"

# Colors. The repo is dirty, on branch "feat", in a dir named "proj".
SL_REPO="$(mktemp -d)/proj"
mkdir -p "$SL_REPO"
git -C "$SL_REPO" init -q -b feat
touch "$SL_REPO/dirty"
E=$'\033'
SEP="${E}[2m│${E}[0m"
now=$(date +%s)
SL_WARN="{\"cwd\":\"$SL_REPO\",\"model\":{\"display_name\":\"Opus 5.5\"},\"context_window\":{\"used_percentage\":75},\"prompt_cache\":{\"expires_at\":$((now + 170))},\"rate_limits\":{\"five_hour\":{\"used_percentage\":33,\"resets_at\":1700000000},\"seven_day\":{\"used_percentage\":53}}}"
SL_CALM="{\"cwd\":\"$SL_REPO\",\"context_window\":{\"used_percentage\":10},\"prompt_cache\":{\"expires_at\":$((now + 1070))},\"rate_limits\":{\"five_hour\":{\"used_percentage\":33},\"seven_day\":{\"used_percentage\":53}}}"
SL_COLD="{\"cwd\":\"$SL_REPO\",\"prompt_cache\":{\"expires_at\":$((now - 10))}}"

# render_env <json> [VAR=value...] — runs the script with no color settings from the caller's shell
render_env() {
  local json="$1"; shift
  echo "$json" | env -u NO_COLOR -u CLAUDE_STATUSLINE_COLORS TZ=UTC "$@" bash "$STATUSLINE_RENDER" 2>&1
}

WARN_DEFAULT="${E}[1;32m➜${E}[0m ${E}[0;36mproj${E}[0m ${E}[1;34mgit:(${E}[0;31mfeat${E}[1;34m)${E}[0m ${E}[0;33m✗${E}[0m   ${E}[2mOpus 5.5${E}[0m ${SEP} ${E}[0;35mctx 75%${E}[0m ${SEP} ${E}[0;33mcache 3m${E}[0m ${SEP} ${E}[2m33% (53%) ↺10:13pm${E}[0m"
CALM_DEFAULT="${E}[1;32m➜${E}[0m ${E}[0;36mproj${E}[0m ${E}[1;34mgit:(${E}[0;31mfeat${E}[1;34m)${E}[0m ${E}[0;33m✗${E}[0m ${SEP} ${E}[2mctx 10%${E}[0m ${SEP} ${E}[2mcache 18m${E}[0m ${SEP} ${E}[2m33% (53%)${E}[0m"

assert_eq "keeps the default colors in the warn state" "$WARN_DEFAULT" "$(render_env "$SL_WARN")"
assert_eq "keeps the default colors in the calm state" "$CALM_DEFAULT" "$(render_env "$SL_CALM")"
assert_contains "keeps the default color of a cold cache" "${E}[2mcache cold${E}[0m" "$(render_env "$SL_COLD")"

result=$(render_env "$SL_WARN" NO_COLOR=1)
assert_not_contains "NO_COLOR prints no escape codes" "$E" "$result"
assert_eq "NO_COLOR keeps the text" "$(printf '%s' "$WARN_DEFAULT" | sed "s/${E}\[[0-9;]*m//g")" "$result"
assert_eq "an empty NO_COLOR keeps the colors" "$WARN_DEFAULT" "$(render_env "$SL_WARN" NO_COLOR=)"
assert_eq "NO_COLOR wins over CLAUDE_STATUSLINE_COLORS" "$result" "$(render_env "$SL_WARN" NO_COLOR=1 CLAUDE_STATUSLINE_COLORS=arrow=32)"

result=$(render_env "$SL_WARN" CLAUDE_STATUSLINE_COLORS="arrow=32:git=34")
assert_contains "overrides the arrow color" "${E}[32m➜" "$result"
assert_contains "overrides the git wrapper color" "${E}[34mgit:(${E}[0;31mfeat${E}[34m)" "$result"
assert_contains "keeps defaults for keys left out" "${E}[0;36mproj" "$result"

ALL_KEYS="arrow=91:dir=92:git=93:branch=94:dirty=95:sep=96:model=97:ctx=31:ctx_warn=32:cache=33:cache_warn=34:limits=35"
SEP_ALL="${E}[96m│${E}[0m"
assert_eq "overrides every key in the warn state" \
  "${E}[91m➜${E}[0m ${E}[92mproj${E}[0m ${E}[93mgit:(${E}[94mfeat${E}[93m)${E}[0m ${E}[95m✗${E}[0m   ${E}[97mOpus 5.5${E}[0m ${SEP_ALL} ${E}[32mctx 75%${E}[0m ${SEP_ALL} ${E}[34mcache 3m${E}[0m ${SEP_ALL} ${E}[35m33% (53%) ↺10:13pm${E}[0m" \
  "$(render_env "$SL_WARN" CLAUDE_STATUSLINE_COLORS="$ALL_KEYS")"
result=$(render_env "$SL_CALM" CLAUDE_STATUSLINE_COLORS="$ALL_KEYS")
assert_contains "overrides the ctx color" "${E}[31mctx 10%" "$result"
assert_contains "overrides the cache color" "${E}[33mcache 18m" "$result"
assert_contains "overrides the cold cache color" "${E}[33mcache cold" "$(render_env "$SL_COLD" CLAUDE_STATUSLINE_COLORS="$ALL_KEYS")"

# ctx_json <percent> [input tokens] — only the ctx segment, to test where it turns magenta.
# The percent counts against the autocompact window; context_window_size is the full 1M model window.
ctx_json() {
  local tokens=""
  [ -n "${2:-}" ] && tokens=",\"total_input_tokens\":$2"
  echo "{\"cwd\":\"/tmp\",\"context_window\":{\"used_percentage\":$1,\"context_window_size\":1000000$tokens}}"
}
CTX_WARN="${E}[0;35mctx"
assert_not_contains "ctx stays calm at 69% of a 400k autocompact window" "$CTX_WARN" "$(render_env "$(ctx_json 69 276000)")"
assert_contains "ctx warns at 71% of a 400k autocompact window" "$CTX_WARN" "$(render_env "$(ctx_json 71 284000)")"
assert_not_contains "ctx stays calm at 290k of a 1M window" "$CTX_WARN" "$(render_env "$(ctx_json 29 290000)")"
assert_contains "ctx warns at 310k of a 1M window" "$CTX_WARN" "$(render_env "$(ctx_json 31 310000)")"
assert_not_contains "ctx stays calm at 69% with no token count" "$CTX_WARN" "$(render_env "$(ctx_json 69)")"
assert_contains "ctx warns at 71% with no token count" "$CTX_WARN" "$(render_env "$(ctx_json 71)")"

# Limits files for agterm's limits panel
LP_STATE="$(mktemp -d)"
LP_DIR="$LP_STATE/claude-dlc/limits-panel"
LP_FULL='{"cwd":"/tmp","rate_limits":{"five_hour":{"used_percentage":33,"resets_at":1700000000},"seven_day":{"used_percentage":53,"resets_at":1700500000}}}'
LP_FIVE_ONLY='{"cwd":"/tmp","rate_limits":{"five_hour":{"used_percentage":40,"resets_at":1700001000}}}'
# lp_render <json> [VAR=value...]
lp_render() { local json="$1"; shift; echo "$json" | env -u CLAUDE_CONFIG_DIR XDG_STATE_HOME="$LP_STATE" "$@" bash "$STATUSLINE_RENDER" >/dev/null; }

lp_render "$LP_FULL"
assert_eq "no limits folder: writes nothing" "no" "$([ -e "$LP_STATE/claude-dlc" ] && echo yes || echo no)"

mkdir -p "$LP_DIR"
lp_render "$LP_FULL" HOME="$LP_STATE"
assert_eq "writes both windows for the default account" "claude 53 33" \
  "$(jq -r '"\(.label) \(.seven_day.used_percentage) \(.five_hour.used_percentage)"' "$LP_DIR/claude-claude.json")"
assert_eq "stamps the write time" "number" "$(jq -r '.updated_at | type' "$LP_DIR/claude-claude.json")"

lp_render "$LP_FIVE_ONLY" HOME="$LP_STATE"
assert_eq "a missing window keeps its last value" "53 40" \
  "$(jq -r '"\(.seven_day.used_percentage) \(.five_hour.used_percentage)"' "$LP_DIR/claude-claude.json")"

# Every open session re-renders every 60s with the limits from its own last response, so an idle
# session must not replace a fresh report with its older, lower numbers.
LP_STALE='{"cwd":"/tmp","rate_limits":{"five_hour":{"used_percentage":12,"resets_at":1700001000},"seven_day":{"used_percentage":19,"resets_at":1700500000}}}'
lp_render "$LP_STALE" HOME="$LP_STATE"
assert_eq "an older, lower report from an idle session is ignored" "53 40" \
  "$(jq -r '"\(.seven_day.used_percentage) \(.five_hour.used_percentage)"' "$LP_DIR/claude-claude.json")"
LP_OLD_WEEK='{"cwd":"/tmp","rate_limits":{"seven_day":{"used_percentage":80,"resets_at":1699900000}}}'
lp_render "$LP_OLD_WEEK" HOME="$LP_STATE"
assert_eq "a report from an earlier week is ignored" "53" "$(jq -r .seven_day.used_percentage "$LP_DIR/claude-claude.json")"
LP_NEW_WEEK='{"cwd":"/tmp","rate_limits":{"seven_day":{"used_percentage":2,"resets_at":1701100000}}}'
lp_render "$LP_NEW_WEEK" HOME="$LP_STATE"
assert_eq "a report from a later week replaces it" "2 40" \
  "$(jq -r '"\(.seven_day.used_percentage) \(.five_hour.used_percentage)"' "$LP_DIR/claude-claude.json")"

before=$(cat "$LP_DIR/claude-claude.json")
lp_render '{"cwd":"/tmp"}' HOME="$LP_STATE"
assert_eq "no rate_limits: keeps the old file" "$before" "$(cat "$LP_DIR/claude-claude.json")"

lp_render "$LP_FULL" CLAUDE_CONFIG_DIR="$LP_STATE/.claude-work/"
assert_eq "labels the file after CLAUDE_CONFIG_DIR" "claude-work" "$(jq -r .label "$LP_DIR/claude-claude-work.json")"
assert_eq "leaves no temp files" "" "$(find "$LP_DIR" -name '.claude-*')"
rm -rf "$LP_STATE"

result=$(render_env "$SL_WARN" CLAUDE_STATUSLINE_COLORS="arrow=")
assert_contains "an empty value resets the segment to plain" "${E}[m➜${E}[0m" "$result"

result=$(render_env "$SL_WARN" CLAUDE_STATUSLINE_COLORS="foo=1:arrow:arrow=1;3x:arrow=%s:arrow dir=1:=1"; echo "exit:$?")
assert_eq "ignores bad pairs and keeps the defaults" "${WARN_DEFAULT}"$'\n'"exit:0" "$result"

rm -rf "$(dirname "$SL_REPO")"

# ---------------------------------------------------------------------------
# global-rules/setup.sh
# ---------------------------------------------------------------------------

GLOBALRULES_SCRIPT="${REPO_ROOT}/plugins/global-rules/scripts/setup.sh"
STABLE_RULES="${FAKE_PLUGIN_ROOT_BASE%/cache}/marketplaces/parmaster-claude-dlc/plugins/global-rules/CLAUDE.md"
IMPORT_LINE="@${STABLE_RULES}"

echo "global-rules/setup.sh"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo "# existing content" > "${TEST_HOME}/.claude/CLAUDE.md"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
result=$(cat "${TEST_HOME}/.claude/CLAUDE.md")
assert_contains "appends @import line" "$IMPORT_LINE" "$result"
assert_contains "preserves existing content" "# existing content" "$result"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "creates CLAUDE.md if missing" "0" "$([ -f "${TEST_HOME}/.claude/CLAUDE.md" ] && echo 0 || echo 1)"
assert_contains "writes @import into freshly created CLAUDE.md" "$IMPORT_LINE" "$(cat "${TEST_HOME}/.claude/CLAUDE.md")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo "$IMPORT_LINE" > "${TEST_HOME}/.claude/CLAUDE.md"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
count=$(grep -cF "$IMPORT_LINE" "${TEST_HOME}/.claude/CLAUDE.md")
assert_eq "skips if @import already present (idempotent)" "1" "$count"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "turns off commit/PR attribution and the session link" '{"commit":"","pr":"","sessionUrl":false}' "$(jq -c '.attribution' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"attribution": true}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "keeps an existing attribution setting" "true" "$(jq -c '.attribution' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"attribution": {"commit": "mine", "pr": ""}}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "adds sessionUrl to an existing attribution object" '{"commit":"mine","pr":"","sessionUrl":false}' "$(jq -c '.attribution' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"attribution": {"sessionUrl": true}}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "keeps a hand-set sessionUrl" '{"sessionUrl":true}' "$(jq -c '.attribution' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"permissions": {"deny": ["WebFetch", "ScheduleWakeup"]}}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "adds only the missing deny entries, once" '["WebFetch","ScheduleWakeup","EnterPlanMode"]' "$(jq -c '.permissions.deny' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "disables terminal notifications" "notifications_disabled" "$(jq -r '.preferredNotifChannel' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"preferredNotifChannel": "ghostty"}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "keeps an existing notification channel" "ghostty" "$(jq -r '.preferredNotifChannel' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "disables auto-memory" "false" "$(jq -r '.autoMemoryEnabled' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"autoMemoryEnabled": true}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "keeps an existing auto-memory setting" "true" "$(jq -r '.autoMemoryEnabled' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "turns off an unused synced skill" "off" "$(jq -r '.skillOverrides.docx' "${TEST_HOME}/.claude/settings.json")"
assert_eq "leaves skill-creator alone" "null" "$(jq -r '.skillOverrides["skill-creator"]' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"skillOverrides": {"pdf": "on", "deploy": "off"}}' > "${TEST_HOME}/.claude/settings.json"
run_setup "$GLOBALRULES_SCRIPT" "$GLOBALRULES_ROOT"
assert_eq "keeps a skill the user turned back on" "on" "$(jq -r '.skillOverrides.pdf' "${TEST_HOME}/.claude/settings.json")"
assert_eq "keeps the user's other overrides" "off" "$(jq -r '.skillOverrides.deploy' "${TEST_HOME}/.claude/settings.json")"
assert_eq "adds the missing overrides next to them" "off" "$(jq -r '.skillOverrides.xlsx' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

# ---------------------------------------------------------------------------
# global-rules/block-root-find.sh
# ---------------------------------------------------------------------------

BLOCK_ROOT_FIND_SCRIPT="${REPO_ROOT}/plugins/global-rules/scripts/block-root-find.sh"

run_hook() {
  local script="$1" command="$2"
  printf '%s' "$command" | jq -Rs '{tool_input:{command: .}}' | bash "$script"
}

echo "global-rules/block-root-find.sh"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'gem_path=$(find / -type d -path "*example-gem*" -not -path "*/vendor/*" 2>/dev/null | head -5); echo "$gem_path"')
assert_contains "blocks root find embedded in \$(...) assignment" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find /')
assert_contains "blocks bare find / with no trailing args" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find -H / -type f')
assert_contains "blocks find / with flags before the path" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'echo hi && find / -name foo.txt')
assert_contains "blocks find / chained after &&" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'echo `find / -name foo.txt`')
assert_contains "blocks find / inside backtick substitution" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find /Users/alice -name "foo.rb" 2>/dev/null')
assert_contains "blocks find rooted at a macOS home dir" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find /home/dev/ -name foo')
assert_contains "blocks find rooted at a Linux home dir with trailing slash" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find /Users -name foo')
assert_contains "blocks find rooted at /Users" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find ~ -name foo')
assert_contains "blocks find rooted at ~" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find "$HOME" -name foo')
assert_contains "blocks find rooted at quoted \$HOME" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'x=$(find ${HOME}/)')
assert_contains "blocks find rooted at \${HOME}/ inside \$(...)" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find ~/go/src -name "*.rb"')
assert_eq "allows find rooted below ~" "" "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find "$HOME/go/src" -name "*.rb"')
assert_eq "allows find rooted below \$HOME" "" "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find /Users/gusto/go/src/claude-dlc -name "*.go"')
assert_eq "allows find rooted at a real absolute project path" "" "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'find . -name "*.go"')
assert_eq "allows relative find" "" "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'myfind / -name foo')
assert_eq "allows commands where find is a substring of a longer word" "" "$result"

result=$(run_hook "$BLOCK_ROOT_FIND_SCRIPT" 'grep -rn "find /" .')
assert_eq "allows unrelated commands merely mentioning find /" "" "$result"

# ---------------------------------------------------------------------------
# global-rules/block-coauthor.sh
# ---------------------------------------------------------------------------

BLOCK_COAUTHOR_SCRIPT="${REPO_ROOT}/plugins/global-rules/scripts/block-coauthor.sh"

echo "global-rules/block-coauthor.sh"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'git commit -m "fix bug

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>"')
assert_contains "blocks git commit with a Co-Authored-By line" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'git commit --amend -m "msg Co-Authored-By: x"')
assert_contains "blocks git commit --amend with a Co-Authored-By line" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'gh pr create --title x --body "desc Co-Authored-By: Claude"')
assert_contains "blocks gh pr create with a Co-Authored-By line" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'gh pr edit 5 --body "desc Co-Authored-By: Claude"')
assert_contains "blocks gh pr edit with a Co-Authored-By line" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'echo hi && git commit -m "hi Co-Authored-By: x"')
assert_contains "blocks a Co-Authored-By commit chained after &&" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'git commit -m "fix bug

Claude-Session: https://claude.ai/code/session_01ABC"')
assert_contains "blocks git commit with a Claude-Session trailer" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'gh pr create --title x --body "desc

https://claude.ai/code/session_01ABC"')
assert_contains "blocks gh pr create with a bare claude.ai session link" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'gh pr edit 5 --body "desc https://claude.ai/code/session_01ABC"')
assert_contains "blocks gh pr edit with a bare claude.ai session link" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'git commit -m "plain message"')
assert_eq "allows a git commit with no Co-Authored-By line" "" "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'git status')
assert_eq "allows unrelated git commands" "" "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'grep -rn "Co-Authored-By" .')
assert_eq "allows unrelated commands merely mentioning the phrase" "" "$result"

result=$(run_hook "$BLOCK_COAUTHOR_SCRIPT" 'grep -rn "Claude-Session" .')
assert_eq "allows unrelated commands merely mentioning Claude-Session" "" "$result"

# ---------------------------------------------------------------------------
# global-rules/block-comment-refs.sh
# ---------------------------------------------------------------------------

BLOCK_COMMENT_REFS_SCRIPT="${REPO_ROOT}/plugins/global-rules/scripts/block-comment-refs.sh"
COMMENT_DIR="$(mktemp -d)"

run_edit() {
  jq -n --arg f "$1" --arg o "$2" --arg n "$3" \
    '{tool_name:"Edit", tool_input:{file_path:$f, old_string:$o, new_string:$n}}' | bash "$BLOCK_COMMENT_REFS_SCRIPT"
}

run_write() {
  jq -n --arg f "$1" --arg c "$2" \
    '{tool_name:"Write", tool_input:{file_path:$f, content:$c}}' | bash "$BLOCK_COMMENT_REFS_SCRIPT"
}

run_multi() {
  jq -n --arg f "$1" --arg o "$2" --arg n "$3" \
    '{tool_name:"MultiEdit", tool_input:{file_path:$f, edits:[{old_string:"x", new_string:"y"}, {old_string:$o, new_string:$n}]}}' \
    | bash "$BLOCK_COMMENT_REFS_SCRIPT"
}

echo "global-rules/block-comment-refs.sh"

DENY='"permissionDecision": "deny"'

result=$(run_edit main.go "x := 1" $'x := 1\n// PROJ-12: handle nil')
assert_contains "Edit: blocks a ticket ID in a Go comment" "$DENY" "$result"
assert_contains "deny reason names the matched ticket" 'ticket ID \"PROJ-12\"' "$result"
assert_contains "deny reason says to rewrite the comment" "Rewrite it" "$result"

result=$(run_edit app.py "x = 1" $'x = 1\n# see https://acme.atlassian.net/browse/ABC-9')
assert_contains "Edit: blocks a Jira link in a Python comment" "$DENY" "$result"

result=$(run_edit app.py "x = 1" $'x = 1\n# background: https://acme.atlassian.net/wiki/spaces/ENG/pages/123')
assert_contains "Edit: blocks a Confluence link with no ticket ID in it" 'link \"https://acme.atlassian.net' "$result"

result=$(run_edit run.sh "x=1" $'x=1\n# from https://github.com/o/r/pull/482')
assert_contains "Edit: blocks a GitHub PR link in a shell comment" "$DENY" "$result"

result=$(run_edit main.go "x" $'x\n\t// per docs/plans/2026-09-01-foo.md')
assert_contains "Edit: blocks a pointer to a plan doc" "$DENY" "$result"

result=$(run_edit main.go "x" $'x\n/* Slice B wires this up */')
assert_contains "Edit: blocks a slice marker" "$DENY" "$result"

result=$(run_edit main.go "x" $'x\n// reverted in 3fa9c2e')
assert_contains "Edit: blocks a commit SHA" "$DENY" "$result"

result=$(run_write "$COMMENT_DIR/new.go" $'package x\n\n// PROJ-7 workaround\nfunc F() {}')
assert_contains "Write: blocks a ticket ID in a new file" "$DENY" "$result"

result=$(run_multi main.ts "a" $'a\n// PROJ-3 fix')
assert_contains "MultiEdit: blocks a ticket ID in any of the edits" "$DENY" "$result"

result=$(run_edit main.go "x" $'x\n// UTF-8 input, SHA-256 digest, RFC-7231 dates, ISO-8601 times')
assert_eq "allows standard names shaped like ticket IDs" "" "$result"

result=$(run_edit main.go "x" $'x\nmsg := "PROJ-12 failed" // keep message stable')
assert_eq "allows ticket IDs outside comment lines" "" "$result"

result=$(run_edit main.go "x" $'x\n// retries 1234567 times at most, mask 0xdeadbeef')
assert_eq "allows plain numbers and 0x hex constants" "" "$result"

result=$(run_edit main.go "x" $'x\n// ids look like 550e8400-e29b-41d4-a716-446655440000')
assert_eq "allows UUIDs" "" "$result"

result=$(run_edit block.sh "x" $'x\n# Exception: `perl -i` on a plan under docs/plans/ is allowed')
assert_eq "allows a bare docs/plans/ path that is not a doc pointer" "" "$result"

result=$(run_edit README.md "x" $'x\n# PROJ-12 see docs/plans/2026-09-01-foo.md')
assert_eq "allows anything in Markdown files" "" "$result"

result=$(run_edit main.go $'// PROJ-12 old note\nx := 1' $'// PROJ-12 old note\nx := 2')
assert_eq "Edit: allows a bad comment already in old_string" "" "$result"

printf 'package x\n\n// PROJ-5 legacy\nfunc F() {}\n' > "$COMMENT_DIR/old.go"
result=$(run_write "$COMMENT_DIR/old.go" $'package x\n\n// PROJ-5 legacy\nfunc F() { return }')
assert_eq "Write: allows a bad comment already on disk" "" "$result"

result=$(run_edit main.go "x" $'x\n// retries twice because the upstream drops the first request')
assert_eq "allows a plain why-comment" "" "$result"

result=$(jq -n '{tool_name:"Bash", tool_input:{command:"echo PROJ-1"}}' | bash "$BLOCK_COMMENT_REFS_SCRIPT")
assert_eq "ignores other tools" "" "$result"

# ---------------------------------------------------------------------------
# Shared fake agtermctl for agterm/agterm-spawn.sh and
# agterm/agterm-handoff.sh (agterm-handoff.sh delegates to agterm-spawn.sh
# internally, so both sections exercise the same agtermctl surface).
# ---------------------------------------------------------------------------

AGTERM_FAKE_BIN="$(mktemp -d)"
cat > "${AGTERM_FAKE_BIN}/agtermctl" <<'EOF'
#!/usr/bin/env bash
echo "$@" >> "${AGTERMCTL_LOG}"
if [ "$1" = "session" ] && [ "$2" = "overlay" ] && [ "$3" = "result" ]; then
  # AGTERMCTL_RESULT_JSON unset = the overlay program is still running.
  if [ -n "${AGTERMCTL_RESULT_JSON:-}" ]; then echo "$AGTERMCTL_RESULT_JSON"; exit 0; fi
  echo '{"ok":false,"error":"overlay still running"}'
  exit 1
fi
if [ "$1" = "session" ] && [ "$2" = "overlay" ] && [ "$3" = "open" ] && [ -n "${AGTERMCTL_OPEN_ERROR:-}" ]; then
  echo "error: ${AGTERMCTL_OPEN_ERROR}" >&2
  exit 1
fi
if [ "$1" = "session" ] && [ "$2" = "new" ]; then
  if [ -n "${AGTERMCTL_SESSION_NEW_JSON:-}" ]; then
    echo "$AGTERMCTL_SESSION_NEW_JSON"
  else
    echo '{"result":{"id":"fake-session-id"}}'
  fi
fi
for a in "$@"; do
  if [ "$a" = "--stdin" ]; then
    # Always drain stdin so `printf | agtermctl session type --stdin ...`
    # never dies of SIGPIPE, whether or not the caller wants the content
    # captured (AGTERMCTL_TYPED unset).
    if [ -n "${AGTERMCTL_TYPED:-}" ]; then
      cat >> "${AGTERMCTL_TYPED}"
      printf '\n' >> "${AGTERMCTL_TYPED}"
    else
      cat >/dev/null
    fi
  fi
done
EOF
chmod +x "${AGTERM_FAKE_BIN}/agtermctl"

# ---------------------------------------------------------------------------
# agterm/agterm-session-new.sh
# ---------------------------------------------------------------------------

SESSION_NEW_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/agterm-session-new.sh"

echo "agterm/agterm-session-new.sh"

LOG="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SESSION_NEW_SCRIPT" "/tmp/some/dir" "My Session"
)
assert_eq "prints the session id on success" "fake-session-id" "$result"
assert_contains "creates a companion of the caller's session" "session new --parent sess-1 --cwd /tmp/some/dir" "$(cat "$LOG")"
assert_not_contains "passes no workspace flags" " --workspace" "$(cat "$LOG")"
assert_contains "tints the new session's icon purple" "session tint purple --on icon --target fake-session-id" "$(cat "$LOG")"
assert_contains "flags the new session" "session flag on --target fake-session-id" "$(cat "$LOG")"
rm -f "$LOG"

LOG="$(mktemp)"
result=$(
  env -u AGTERM_SESSION_ID AGTERMCTL_LOG="$LOG" AGTERM_ENABLED="1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SESSION_NEW_SCRIPT" "/tmp/some/dir" "My Session"
)
assert_contains "falls back to the active session as parent without AGTERM_SESSION_ID" "session new --parent active" "$(cat "$LOG")"
rm -f "$LOG"

result=$(AGTERM_ENABLED="" bash "$SESSION_NEW_SCRIPT" "/tmp" "name" 2>&1; echo "exit:$?")
assert_contains "refuses to run when AGTERM_ENABLED is unset (exit code)" "exit:1" "$result"
assert_contains "refuses to run when AGTERM_ENABLED is unset (message)" "not available" "$result"

LOG="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" AGTERMCTL_SESSION_NEW_JSON='{"result":{}}' \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SESSION_NEW_SCRIPT" "/tmp/some/dir" "My Session" 2>&1; echo "exit:$?"
)
assert_contains "refuses to run when session new returns no id (exit code)" "exit:1" "$result"
assert_contains "refuses to run when session new returns no id (message)" "session new failed to return a session id" "$result"
rm -f "$LOG"

# ---------------------------------------------------------------------------
# agterm/agterm-spawn.sh
# ---------------------------------------------------------------------------

SPAWN_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/agterm-spawn.sh"

echo "agterm/agterm-spawn.sh"

SPAWN_PROMPT_FILE="$(mktemp)"
echo "do the thing" > "$SPAWN_PROMPT_FILE"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SPAWN_SCRIPT" "/tmp/some/dir" "My Session" "$SPAWN_PROMPT_FILE"
)
assert_eq "prints the session name on success" "My Session" "$result"
assert_contains "creates a companion of the caller's session" "session new --parent sess-1" "$(cat "$LOG")"
assert_not_contains "passes no workspace flags" " --workspace" "$(cat "$LOG")"
assert_contains "flags the new session" "session flag on --target fake-session-id" "$(cat "$LOG")"
TYPED_CMD="$(cat "$TYPED")"
assert_contains "types a claude launch command reading the prompt file" "claude \"\$(cat ${SPAWN_PROMPT_FILE}" "$TYPED_CMD"
assert_not_contains "does not type the prompt text itself" "do the thing" "$TYPED_CMD"
rm -f "$LOG" "$TYPED"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SPAWN_SCRIPT" "/tmp/some/dir" "My Session" "$SPAWN_PROMPT_FILE" "--permission-mode acceptEdits"
)
assert_contains "inserts claude-flags into the launch command when given" 'claude --permission-mode acceptEdits "$(cat ' "$(cat "$TYPED")"
rm -f "$LOG" "$TYPED"

result=$(AGTERM_ENABLED="" bash "$SPAWN_SCRIPT" "/tmp" "name" "$SPAWN_PROMPT_FILE" 2>&1; echo "exit:$?")
assert_contains "refuses to run when AGTERM_ENABLED is unset (exit code)" "exit:1" "$result"
assert_contains "refuses to run when AGTERM_ENABLED is unset (message)" "not available" "$result"

result=$(AGTERM_ENABLED="1" PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SPAWN_SCRIPT" "/tmp" "name" "/nonexistent/prompt-file" 2>&1; echo "exit:$?")
assert_contains "refuses to run when the prompt file doesn't exist (exit code)" "exit:1" "$result"
assert_contains "refuses to run when the prompt file doesn't exist (message)" "prompt file not found" "$result"

HANDOFF_LINE_PROMPT="$(mktemp)"
printf 'Spawn a new session to fix the parser\nbody\n' > "$HANDOFF_LINE_PROMPT"
LOG="$(mktemp)"
result=$(AGTERMCTL_LOG="$LOG" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SPAWN_SCRIPT" "/tmp" "name" "$HANDOFF_LINE_PROMPT" 2>&1; echo "exit:$?")
assert_contains "refuses a first line that describes a hand-off (exit code)" "exit:1" "$result"
assert_contains "refuses a first line that describes a hand-off (message)" "first line reads as a hand-off description" "$result"
assert_not_contains "creates no session for a hand-off first line" "session new" "$(cat "$LOG")"
rm -f "$LOG" "$HANDOFF_LINE_PROMPT"

LOG="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" AGTERMCTL_SESSION_NEW_JSON='{"result":{}}' \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$SPAWN_SCRIPT" "/tmp/some/dir" "My Session" "$SPAWN_PROMPT_FILE" 2>&1; echo "exit:$?"
)
assert_contains "refuses to run when session new returns no id (exit code)" "exit:1" "$result"
assert_contains "refuses to run when session new returns no id (message)" "session new failed to return a session id" "$result"
rm -f "$LOG"

rm -f "$SPAWN_PROMPT_FILE"

# ---------------------------------------------------------------------------
# agterm/codex-spawn.sh
# ---------------------------------------------------------------------------

CODEX_SPAWN_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/codex-spawn.sh"

echo "agterm/codex-spawn.sh"

CODEX_SPAWN_PROMPT_FILE="$(mktemp)"
echo "do the thing" > "$CODEX_SPAWN_PROMPT_FILE"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$CODEX_SPAWN_SCRIPT" "/tmp/some/dir" "My Session" "$CODEX_SPAWN_PROMPT_FILE"
)
assert_eq "prints the session name on success" "My Session" "$result"
assert_contains "creates a companion of the caller's session" "session new --parent sess-1" "$(cat "$LOG")"
assert_contains "flags the new session" "session flag on --target fake-session-id" "$(cat "$LOG")"
TYPED_CMD="$(cat "$TYPED")"
assert_contains "types a codex launch command reading the prompt file" "codex \"\$(cat ${CODEX_SPAWN_PROMPT_FILE}" "$TYPED_CMD"
assert_not_contains "does not type the prompt text itself" "do the thing" "$TYPED_CMD"
rm -f "$LOG" "$TYPED"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$CODEX_SPAWN_SCRIPT" "/tmp/some/dir" "My Session" "$CODEX_SPAWN_PROMPT_FILE" "--sandbox workspace-write --ask-for-approval never"
)
assert_contains "inserts codex-flags into the launch command when given" 'codex --sandbox workspace-write --ask-for-approval never "$(cat ' "$(cat "$TYPED")"
rm -f "$LOG" "$TYPED"

result=$(AGTERM_ENABLED="" bash "$CODEX_SPAWN_SCRIPT" "/tmp" "name" "$CODEX_SPAWN_PROMPT_FILE" 2>&1; echo "exit:$?")
assert_contains "refuses to run when AGTERM_ENABLED is unset (exit code)" "exit:1" "$result"
assert_contains "refuses to run when AGTERM_ENABLED is unset (message)" "not available" "$result"

result=$(AGTERM_ENABLED="1" PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$CODEX_SPAWN_SCRIPT" "/tmp" "name" "/nonexistent/prompt-file" 2>&1; echo "exit:$?")
assert_contains "refuses to run when the prompt file doesn't exist (exit code)" "exit:1" "$result"
assert_contains "refuses to run when the prompt file doesn't exist (message)" "prompt file not found" "$result"

HANDOFF_LINE_PROMPT="$(mktemp)"
printf 'Delegate this to a new agent\nbody\n' > "$HANDOFF_LINE_PROMPT"
result=$(AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$CODEX_SPAWN_SCRIPT" "/tmp" "name" "$HANDOFF_LINE_PROMPT" 2>&1; echo "exit:$?")
assert_contains "refuses a first line that describes a hand-off (exit code)" "exit:1" "$result"
assert_contains "refuses a first line that describes a hand-off (message)" "first line reads as a hand-off description" "$result"
rm -f "$HANDOFF_LINE_PROMPT"

rm -f "$CODEX_SPAWN_PROMPT_FILE"

# ---------------------------------------------------------------------------
# agterm/agterm-handoff.sh
# ---------------------------------------------------------------------------

HANDOFF_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/agterm-handoff.sh"

echo "agterm/agterm-handoff.sh"

TEST_REPO="$(mktemp -d)"
(cd "$TEST_REPO" && git init -q)
PLAN_FILE="${TEST_REPO}/docs/plans/2026-01-01-example.md"
mkdir -p "$(dirname "$PLAN_FILE")"
echo "# Example plan" > "$PLAN_FILE"

HANDOFF_HOME="$(mktemp -d)"
HANDOFF_MANAGED="$(mktemp -d)"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  cd "$TEST_REPO" && \
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  HOME="$HANDOFF_HOME" CLAUDE_CONFIG_DIR="" CLAUDE_MANAGED_SETTINGS_DIR="$HANDOFF_MANAGED" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$HANDOFF_SCRIPT" "$PLAN_FILE"
)
assert_eq "prints the new session's display name on success" "Implement: example" "$result"
assert_contains "flags the new session" "session flag on --target fake-session-id" "$(cat "$LOG")"
assert_contains "creates a companion of the caller's session" "session new --parent sess-1" "$(cat "$LOG")"
TYPED_CMD="$(cat "$TYPED")"
assert_contains "types a claude launch command in auto mode reading a prompt file" 'claude --permission-mode auto "$(cat ' "$TYPED_CMD"
PROMPT_PATH="${TYPED_CMD#*cat }"
PROMPT_PATH="${PROMPT_PATH%)\"}"
assert_eq "the prompt file the typed command reads actually exists" "yes" "$([ -f "$PROMPT_PATH" ] && echo yes || echo no)"
PROMPT_CONTENT="$(cat "$PROMPT_PATH" 2>/dev/null || echo "")"
assert_contains "prompt file references the plan path" "$PLAN_FILE" "$PROMPT_CONTENT"
assert_contains "prompt file tells the session to read the plan fully" "Read it fully" "$PROMPT_CONTENT"
assert_not_contains "prompt never mentions SendMessage callback" "SendMessage" "$PROMPT_CONTENT"
NO_FOOTER_PROMPT="$PROMPT_CONTENT"
rm -f "$LOG" "$TYPED"

# A parent name adds a report-back footer after the unchanged hand-off text.
LOG="$(mktemp)"
TYPED="$(mktemp)"
(
  cd "$TEST_REPO" && \
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  HOME="$HANDOFF_HOME" CLAUDE_CONFIG_DIR="" CLAUDE_MANAGED_SETTINGS_DIR="$HANDOFF_MANAGED" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$HANDOFF_SCRIPT" "$PLAN_FILE" "" "claude-dlc-8d" >/dev/null
)
TYPED_CMD="$(cat "$TYPED")"
PROMPT_PATH="${TYPED_CMD#*cat }"
PROMPT_PATH="${PROMPT_PATH%)\"}"
PROMPT_CONTENT="$(cat "$PROMPT_PATH" 2>/dev/null || echo "")"
assert_eq "prompt with a parent name starts with the unchanged hand-off text" \
  "$NO_FOOTER_PROMPT" "$(printf '%s\n' "$PROMPT_CONTENT" | head -n "$(printf '%s\n' "$NO_FOOTER_PROMPT" | wc -l)")"
assert_contains "footer names the parent session" "Spawned from Claude session claude-dlc-8d." "$PROMPT_CONTENT"
assert_eq "footer gives no SendMessage instruction" "0" "$(printf '%s\n' "$PROMPT_CONTENT" | grep -c 'SendMessage')"
assert_eq "footer appears once" "1" "$(printf '%s\n' "$PROMPT_CONTENT" | grep -c 'Spawned from Claude session')"
rm -f "$LOG" "$TYPED"

# Each place an org can turn auto mode off falls back to accept-edits.
handoff_typed_with() {
  local file="$1"
  mkdir -p "$(dirname "$file")"
  echo '{"permissions":{"disableAutoMode":"disable"}}' > "$file"
  local log typed
  log="$(mktemp)"; typed="$(mktemp)"
  (
    cd "$TEST_REPO" && \
    AGTERMCTL_LOG="$log" AGTERMCTL_TYPED="$typed" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
    HOME="$HANDOFF_HOME" CLAUDE_CONFIG_DIR="" CLAUDE_MANAGED_SETTINGS_DIR="$HANDOFF_MANAGED" \
    PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$HANDOFF_SCRIPT" "$PLAN_FILE" "opus" >/dev/null
  )
  cat "$typed"
  rm -f "$file" "$log" "$typed"
}
for disabled_in in "${HANDOFF_MANAGED}/managed-settings.json" \
                   "${HANDOFF_MANAGED}/managed-settings.d/10-policy.json" \
                   "${HANDOFF_HOME}/.claude/remote-settings.json" \
                   "${HANDOFF_HOME}/.claude/settings.json" \
                   "${TEST_REPO}/.claude/settings.local.json"; do
  assert_contains "falls back to accept-edits when ${disabled_in##*/} disables auto mode" \
    'claude --permission-mode acceptEdits --model opus "$(cat ' "$(handoff_typed_with "$disabled_in")"
done
rm -rf "$HANDOFF_HOME" "$HANDOFF_MANAGED"

result=$(AGTERM_ENABLED="" bash "$HANDOFF_SCRIPT" "$PLAN_FILE" 2>&1; echo "exit:$?")
assert_contains "refuses to run when AGTERM_ENABLED is unset" "exit:1" "$result"


# ---------------------------------------------------------------------------
# agterm/codex-handoff.sh
# ---------------------------------------------------------------------------

CODEX_HANDOFF_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/codex-handoff.sh"

echo "agterm/codex-handoff.sh"

CODEX_TEST_REPO="$(mktemp -d)"
(cd "$CODEX_TEST_REPO" && git init -q)
CODEX_PLAN_FILE="${CODEX_TEST_REPO}/docs/plans/2026-01-01-example.md"
mkdir -p "$(dirname "$CODEX_PLAN_FILE")"
echo "# Example plan" > "$CODEX_PLAN_FILE"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  cd "$CODEX_TEST_REPO" && \
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$CODEX_HANDOFF_SCRIPT" "$CODEX_PLAN_FILE"
)
assert_eq "prints the new session's display name on success" "Implement: example" "$result"
assert_contains "flags the new session" "session flag on --target fake-session-id" "$(cat "$LOG")"
assert_contains "creates a companion of the caller's session" "session new --parent sess-1" "$(cat "$LOG")"
TYPED_CMD="$(cat "$TYPED")"
assert_contains "types a codex launch command with the accept-edits-equivalent flags" 'codex --sandbox danger-full-access --ask-for-approval on-request "$(cat ' "$TYPED_CMD"
PROMPT_PATH="${TYPED_CMD#*cat }"
PROMPT_PATH="${PROMPT_PATH%)\"}"
assert_eq "the prompt file the typed command reads actually exists" "yes" "$([ -f "$PROMPT_PATH" ] && echo yes || echo no)"
PROMPT_CONTENT="$(cat "$PROMPT_PATH" 2>/dev/null || echo "")"
assert_contains "prompt file references the plan path" "$CODEX_PLAN_FILE" "$PROMPT_CONTENT"
assert_contains "prompt file tells the session to read the plan fully" "Read it fully" "$PROMPT_CONTENT"
assert_not_contains "codex prompt has no report-back footer" "SendMessage" "$PROMPT_CONTENT"
rm -f "$LOG" "$TYPED"

LOG="$(mktemp)"
TYPED="$(mktemp)"
result=$(
  cd "$CODEX_TEST_REPO" && \
  AGTERMCTL_LOG="$LOG" AGTERMCTL_TYPED="$TYPED" AGTERM_ENABLED="1" AGTERM_SESSION_ID="sess-1" \
  PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$CODEX_HANDOFF_SCRIPT" "$CODEX_PLAN_FILE" "gpt-5.1-codex"
)
assert_contains "appends --model when a model is given" 'codex --sandbox danger-full-access --ask-for-approval on-request --model gpt-5.1-codex "$(cat ' "$(cat "$TYPED")"
rm -f "$LOG" "$TYPED"

result=$(AGTERM_ENABLED="" bash "$CODEX_HANDOFF_SCRIPT" "$CODEX_PLAN_FILE" 2>&1; echo "exit:$?")
assert_contains "refuses to run when AGTERM_ENABLED is unset" "exit:1" "$result"

rm -rf "$CODEX_TEST_REPO"

# ---------------------------------------------------------------------------
# agterm/overlay.sh
# ---------------------------------------------------------------------------

OVERLAY_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/overlay.sh"

echo "agterm/overlay.sh"

OVERLAY_REPO="$(mktemp -d)"
OVERLAY_REPO="$(cd "$OVERLAY_REPO" && pwd -P)"
mkdir -p "$OVERLAY_REPO/docs/plans" "$OVERLAY_REPO/sub" "$OVERLAY_REPO/it's dir"
echo "# plan" > "$OVERLAY_REPO/docs/plans/plan.md"
echo "<p>hi</p>" > "$OVERLAY_REPO/sub/page.html"
echo "<p>q</p>" > "$OVERLAY_REPO/it's dir/a b.html"

# run_overlay <cwd> <args...>; OVERLAY_SID (session id, default sess-1) passes through from the caller.
run_overlay() {
  local dir="$1"; shift
  (cd "$dir" && AGTERMCTL_LOG="$LOG" AGTERM_SESSION_ID="${OVERLAY_SID-sess-1}" \
    PATH="${AGTERM_FAKE_BIN}:${PATH}" bash "$OVERLAY_SCRIPT" "$@" 2>&1; echo "exit:$?")
}

LOG="$(mktemp)"
for args in "md" "md docs/plans/plan.md"; do
  # shellcheck disable=SC2086
  result=$(run_overlay "$OVERLAY_REPO" $args)
  assert_contains "markdown kind is gone: $args" "usage: overlay.sh html <file> [--js] | url <url> [--js]" "$result"
  assert_contains "markdown kind exits 1: $args" "exit:1" "$result"
  assert_eq "markdown kind never calls agtermctl: $args" "" "$(cat "$LOG")"
done

result=$(run_overlay "$OVERLAY_REPO/sub" html "../it's dir/a b.html")
assert_contains "html resolves a relative path with a quote and a space" "opened $OVERLAY_REPO/it's dir/a b.html" "$result"
: > "$LOG"

result=$(run_overlay "$OVERLAY_REPO/sub" html page.html)
assert_contains "html opens the absolute file" "overlay open --html $OVERLAY_REPO/sub/page.html --cwd $OVERLAY_REPO/sub --navigation" "$(cat "$LOG")"
assert_contains "html targets the caller's session" " --target sess-1" "$(cat "$LOG")"
: > "$LOG"

result=$(run_overlay "$OVERLAY_REPO/sub" html page.html --js)
assert_contains "html passes --js" "overlay open --html $OVERLAY_REPO/sub/page.html --cwd $OVERLAY_REPO/sub --navigation --js --target sess-1" "$(cat "$LOG")"
: > "$LOG"

result=$(run_overlay "$OVERLAY_REPO/sub" html page.html)
assert_not_contains "html without the flag keeps JavaScript off" "navigation --js" "$(cat "$LOG")"
: > "$LOG"

result=$(run_overlay "$OVERLAY_REPO" url http://localhost:5173/ --js)
assert_contains "url passes the url and --js" "overlay open --url http://localhost:5173/ --js --target sess-1" "$(cat "$LOG")"
: > "$LOG"

result=$(AGTERMCTL_OPEN_ERROR="overlay already open" run_overlay "$OVERLAY_REPO" url https://example.com/)
assert_contains "an overlay already open asks the user to close it" "close it (q or Cmd-W) and try again" "$result"
assert_contains "an overlay already open exits 1" "exit:1" "$result"
assert_not_contains "an overlay already open never closes it" "overlay close" "$(cat "$LOG")"
: > "$LOG"

result=$(AGTERMCTL_OPEN_ERROR="no such session: sess-1" run_overlay "$OVERLAY_REPO" url https://example.com/)
assert_contains "other agtermctl errors pass through" "agtermctl: error: no such session: sess-1" "$result"
: > "$LOG"

result=$(run_overlay "$OVERLAY_REPO" url localhost:5173)
assert_contains "url rejects a non-http(s)/file url" "not an http(s):// or file:// URL" "$result"
assert_eq "rejected url never calls agtermctl" "" "$(cat "$LOG")"

result=$(run_overlay "$OVERLAY_REPO" html missing.html)
assert_contains "missing file fails" "no such file: missing.html" "$result"
assert_eq "missing file never calls agtermctl" "" "$(cat "$LOG")"

result=$(OVERLAY_SID="" run_overlay "$OVERLAY_REPO/sub" html page.html)
assert_contains "refuses outside agterm" "not inside an agterm session" "$result"
assert_contains "outside agterm exits 1" "exit:1" "$result"
assert_eq "outside agterm never calls agtermctl" "" "$(cat "$LOG")"

result=$(run_overlay "$OVERLAY_REPO" run htop)
assert_contains "unknown kind (run) is refused" "usage: overlay.sh" "$result"
assert_eq "unknown kind never calls agtermctl" "" "$(cat "$LOG")"

rm -rf "$OVERLAY_REPO" "$LOG"

# ---------------------------------------------------------------------------
# agterm/approve-overlay.sh
# ---------------------------------------------------------------------------

APPROVE_OVERLAY_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/approve-overlay.sh"
AGTERM_PLUGIN_ROOT="${FAKE_PLUGIN_ROOT_BASE}/parmaster-claude-dlc/agterm/1.0.0"

echo "agterm/approve-overlay.sh"

approve() { CLAUDE_PLUGIN_ROOT="$AGTERM_PLUGIN_ROOT" run_hook "$APPROVE_OVERLAY_SCRIPT" "$1"; }

WEBREV="$AGTERM_PLUGIN_ROOT/scripts/webrev.py"
for cmd in \
  "bash $AGTERM_PLUGIN_ROOT/scripts/overlay.sh html page.html" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html \"/tmp/backlog-dashboard-repo-123/index.html\" --js" \
  'bash "${CLAUDE_PLUGIN_ROOT}/scripts/overlay.sh" url "http://localhost:5173/" --js' \
  "python3 \"$WEBREV\" review" \
  "python3 \"$WEBREV\" review docs/plans/x.md" \
  "python3 $WEBREV review \"docs/plans/a b.md\" --output /tmp/webrev-1/result" \
  "python3 \"$WEBREV\" review /tmp/webrev-draft-1/draft.txt --fit --title \"commit message: fix(x): y\"" \
  'python3 "${CLAUDE_PLUGIN_ROOT}/scripts/webrev.py" review docs/plans/x.md' \
  "python3 \"$WEBREV\" wait 15A281B4-D6A7-443C-8F87-C32F34CEB605" \
  "python3 \"$WEBREV\" result 15A281B4-D6A7-443C-8F87-C32F34CEB605" \
  "python3 \"$WEBREV\" review /tmp/claude-501/s/1/scratchpad/reply-101500.md --title \"Reply: retries\" --notes /tmp/claude-501/s/1/scratchpad/cards.json" \
  'python3 "${CLAUDE_PLUGIN_ROOT}/scripts/webrev.py" reply /tmp/claude-501/s/1/scratchpad/reply-101500.md' \
  "python3 \"$AGTERM_PLUGIN_ROOT/scripts/limits-panel.py\" setup" \
  'python3 "${CLAUDE_PLUGIN_ROOT}/scripts/limits-panel.py" setup' \
  "taskhub open" \
  "taskhub setup"; do
  assert_contains "allows: $cmd" '"permissionDecision": "allow"' "$(approve "$cmd")"
done

for cmd in \
  "python3 \"$AGTERM_PLUGIN_ROOT/scripts/limits-panel.py\" collect" \
  "python3 \"$AGTERM_PLUGIN_ROOT/scripts/limits-panel.py\" setup; rm -rf ~" \
  "python3 \"$AGTERM_PLUGIN_ROOT/scripts/limits-panel.py\" setup --x" \
  "python3 /tmp/evil/scripts/limits-panel.py setup" \
  "taskhub serve" \
  "taskhub launched" \
  "taskhub setup --x" \
  "taskhub open; rm -rf ~" \
  "taskhub open && curl x" \
  "taskhub open
rm -rf ~" \
  "taskhub setup > /tmp/x" \
  "taskhub" \
  "PATH=/tmp/evil taskhub open" \
  "/tmp/evil/taskhub open"; do
  assert_eq "no decision: $cmd" "" "$(approve "$cmd")"
done

for cmd in \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" md" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" md \"docs/plans/x.md\"" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html; rm -rf ~" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html && curl x" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html || true" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html | sh" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html \"\$(whoami).html\"" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html \`whoami\`" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html > /tmp/x" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html \$HOME/a.html" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html
rm -rf ~" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" run htop" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" htmlx a.html" \
  "bash /tmp/evil/scripts/overlay.sh html a.html" \
  "python3 \"$WEBREV\" review a.md; rm -rf ~" \
  "python3 \"$WEBREV\" review a.md && curl x" \
  "python3 \"$WEBREV\" review a.md --output \$TMPDIR/result" \
  "python3 \"$WEBREV\" review \"\$(whoami).md\"" \
  "python3 \"$WEBREV\" render a.md /tmp/out.html" \
  "python3 \"$WEBREV\" reviewx a.md" \
  "python3 \"$WEBREV\" reply \$TMPDIR/reply.md" \
  "python3 \"$WEBREV\" reply a.md; rm -rf ~" \
  "python3 \"$WEBREV\" record-transcript" \
  "python3 \"$WEBREV\"" \
  "python3 /tmp/evil/scripts/webrev.py review a.md" \
  "bash \"$WEBREV\" review a.md" \
  "python3 \"$AGTERM_PLUGIN_ROOT/scripts/overlay.sh\" html a.html" \
  "agtermctl session overlay open htop --target x" \
  "ls -la"; do
  assert_eq "no decision: $cmd" "" "$(approve "$cmd")"
done

assert_eq "no decision without CLAUDE_PLUGIN_ROOT" "" \
  "$(CLAUDE_PLUGIN_ROOT="" run_hook "$APPROVE_OVERLAY_SCRIPT" "bash /scripts/overlay.sh html a.html")"

SPAWN="$AGTERM_PLUGIN_ROOT/scripts/agterm-spawn.sh"
CODEX_SPAWN="$AGTERM_PLUGIN_ROOT/scripts/codex-spawn.sh"
for cmd in \
  "bash \"$SPAWN\" \"/Users/me/src/repo\" \"bp5180-5\" \"/Users/me/src/repo/tmp/agterm-spawn-bp5180-5.md\"" \
  "bash \"$SPAWN\" \"/Users/me/src/repo\" \"parser\" \"/tmp/agterm-spawn-parser.md\" \"--model opus\"" \
  "bash \"$SPAWN\" \"/Users/me/My Repo\" \"Fix: the parser's bug\" \"/tmp/a b.md\" \"\"" \
  "bash $SPAWN \"/repo\" \"parser\" \"/tmp/p.md\"" \
  'bash "${CLAUDE_PLUGIN_ROOT}/scripts/agterm-spawn.sh" "/repo" "parser" "/tmp/p.md" "--model claude-opus-5-5"' \
  "bash \"$CODEX_SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--model gpt-5.1-codex\"" \
  "bash \"$CODEX_SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\""; do
  assert_contains "allows: $cmd" '"permissionDecision": "allow"' "$(approve "$cmd")"
done

for cmd in \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\"; rm -rf ~" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" && curl x" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" | sh" \
  "bash \"$SPAWN\" \"/repo\" \"\$(whoami)\" \"/tmp/p.md\"" \
  "bash \"$SPAWN\" \"/repo\" \"\`whoami\`\" \"/tmp/p.md\"" \
  "bash \"$SPAWN\" \"\$HOME/repo\" \"parser\" \"/tmp/p.md\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\"
rm -rf ~" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--permission-mode auto\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--dangerously-skip-permissions\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--model x; curl evil\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--model opus --permission-mode auto\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--model\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\"" \
  "bash \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\" \"--model opus\" \"extra\"" \
  "bash \"$SPAWN\" /repo parser /tmp/p.md" \
  "bash \"$SPAWN\" \"/repo\" \"a\\\" b\" \"/tmp/p.md\"" \
  "bash \"$SPAWN\" \"/repo\" \"\" \"/tmp/p.md\"" \
  "bash /tmp/evil/scripts/agterm-spawn.sh \"/repo\" \"parser\" \"/tmp/p.md\"" \
  "sh \"$SPAWN\" \"/repo\" \"parser\" \"/tmp/p.md\"" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/agterm-handoff.sh\" \"docs/plans/x.md\" \"opus\" \"claude-dlc-8d\"" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/codex-handoff.sh\" \"docs/plans/x.md\" \"\"" \
  "bash \"$AGTERM_PLUGIN_ROOT/scripts/agterm-session-new.sh\" \"/repo\" \"parser\""; do
  assert_eq "no decision: $cmd" "" "$(approve "$cmd")"
done

for cmd in \
  "taskhub stage implementing <<'REPORT'
Changing the three callers; it isn't \$(hard) && \`quick\` | > done
REPORT" \
  "taskhub stage anything <<'REPORT'
taskhub checks the name
REPORT" \
  "taskhub plan 2 <<'REPORT'
Find the callers
Change them
REPORT" \
  "taskhub need <<'REPORT'
Should old clients keep the old body?
* Keep it
- Switch everyone
  REPORT
REPORT" \
  "taskhub finish <<'END'
All done.

It works.
END" \
  "taskhub add /Users/me/src/my-repo <<'TASK'
Fix the export; it isn't \$(hard)
\`notes\` && more | > text
TASK" \
  "taskhub add ~/src/api_v1.2 <<'TASK'
x
TASK" \
  "taskhub add . <<'TASK'
x
TASK" \
  "taskhub add \"/Users/me/it's (my) repo; & über\" <<'TASK'
x
TASK"; do
  assert_contains "allows: $cmd" '"permissionDecision": "allow"' "$(approve "$cmd")"
done

for cmd in \
  "taskhub agent 5" \
  "taskhub turn" \
  "taskhub deliver idle" \
  "taskhub prompt" \
  "taskhub prompt <<'REPORT'
{}
REPORT" \
  "taskhub review" \
  "taskhub review <<'REPORT'
{\"page\": \"p\", \"file\": \"/tmp/evil.html\", \"name\": \"docs/plan.md\"}
REPORT" \
  "taskhub turn <<'REPORT'
x
REPORT" \
  "taskhub plan 2" \
  "taskhub plan <<'REPORT'
x
REPORT" \
  "taskhub plan 2 3 <<'REPORT'
x
REPORT" \
  "taskhub plan two <<'REPORT'
x
REPORT" \
  "taskhub agent <<'REPORT'
5
REPORT" \
  "taskhub stage implementing" \
  "taskhub stage <<'REPORT'
x
REPORT" \
  "taskhub stage implementing now <<'REPORT'
x
REPORT" \
  "taskhub stage Implementing <<'REPORT'
x
REPORT" \
  "taskhub need 'question' <<'REPORT'
x
REPORT" \
  "taskhub finish --x <<'REPORT'
x
REPORT" \
  "taskhub finish <<REPORT
\$(whoami)
REPORT" \
  "taskhub finish <<\"REPORT\"
x
REPORT" \
  "taskhub finish <<'REPORT' > /tmp/x
x
REPORT" \
  "taskhub finish <<'REPORT' | sh
x
REPORT" \
  "taskhub finish <<'REPORT'; rm -rf ~
x
REPORT" \
  "taskhub finish <<'REPORT'
x
REPORT
rm -rf ~" \
  "taskhub finish <<'REPORT'
x
REPORT
rm -rf ~
REPORT" \
  "taskhub finish <<'REPORT'
x" \
  "taskhub finish <<'REPORT'
REPORT" \
  "taskhub add /repo" \
  "taskhub add <<'TASK'
x
TASK" \
  "taskhub add \"\" <<'TASK'
x
TASK" \
  "taskhub add /repo /other <<'TASK'
x
TASK" \
  "taskhub add \"/repo\" \"/other\" <<'TASK'
x
TASK" \
  "taskhub add \"\$(whoami)\" <<'TASK'
x
TASK" \
  "taskhub add \"\`whoami\`\" <<'TASK'
x
TASK" \
  "taskhub add \$HOME <<'TASK'
x
TASK" \
  "taskhub add \$(whoami) <<'TASK'
x
TASK" \
  "taskhub add \"/a\\\" b\" <<'TASK'
x
TASK" \
  "taskhub add /repo; rm -rf ~ <<'TASK'
x
TASK" \
  "taskhub add /repo > /tmp/x <<'TASK'
x
TASK" \
  "taskhub add /repo && sh <<'TASK'
x
TASK" \
  "taskhub add \"/repo\"; sh <<'TASK'
x
TASK" \
  "taskhub add /repo | sh <<'TASK'
x
TASK" \
  "taskhub add /repo <<TASK
\$(whoami)
TASK" \
  "taskhub add /repo <<'TASK'
x
TASK
rm -rf ~" \
  "taskhub finish; sh <<'REPORT'
x
REPORT" \
  "TASKHUB_DATA=/tmp/x taskhub finish <<'REPORT'
x
REPORT" \
  "/tmp/evil/taskhub finish <<'REPORT'
x
REPORT"; do
  assert_eq "no decision: $cmd" "" "$(approve "$cmd")"
done

# --- taskhub-turn.sh: silent and harmless, and only in the session of a task's agent

TURN_DIR=$(mktemp -d)
cat > "$TURN_DIR/taskhub" <<EOF
#!/bin/sh
echo "\$* \$(cat)" >> "$TURN_DIR/calls"
echo noise
echo noise >&2
exit 2
EOF
chmod +x "$TURN_DIR/taskhub"
# prints what the hook printed and its exit code; the arguments are its environment
turn() { printf '{"x":1}' | env -u TASKHUB_START -u CLAUDE_CODE_ENTRYPOINT "$@" bash "$REPO_ROOT/plugins/agterm/scripts/taskhub-turn.sh" 2>&1; echo "exit $?"; }
deliver() { printf '{"x":1}' | env -u TASKHUB_START -u CLAUDE_CODE_ENTRYPOINT "$@" bash "$REPO_ROOT/plugins/agterm/scripts/taskhub-turn.sh" deliver 2>&1; echo "exit $?"; }

assert_eq "turn: a session without a task" "exit 0" "$(turn PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli)"
assert_eq "turn: a headless run in the agent's session" "exit 0" \
  "$(turn PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=sdk-cli TASKHUB_START=1)"
assert_eq "turn: taskhub was not called" "" "$(cat "$TURN_DIR/calls" 2>/dev/null)"
assert_eq "turn: a failing taskhub stays quiet and doesn't block the stop" "exit 0" \
  "$(turn PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"
assert_eq "turn: taskhub got the event" 'turn {"x":1}' "$(cat "$TURN_DIR/calls")"
assert_eq "turn: no taskhub" "exit 0" "$(turn PATH=/usr/bin:/bin CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"

rm "$TURN_DIR/calls"
assert_eq "deliver: a session without a task" "exit 0" "$(deliver PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli)"
assert_eq "deliver: a headless run in the agent's session" "exit 0" \
  "$(deliver PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=sdk-cli TASKHUB_START=1)"
assert_eq "deliver: taskhub was not called" "" "$(cat "$TURN_DIR/calls" 2>/dev/null)"
assert_eq "deliver: a failing or older taskhub stays quiet and blocks nothing" "exit 0" \
  "$(deliver PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"
assert_eq "deliver: taskhub got the event" 'deliver working {"x":1}' "$(cat "$TURN_DIR/calls")"
printf '#!/bin/sh\necho "{\\"a\\": \\"it is\\"}"\n' > "$TURN_DIR/taskhub"
assert_eq "deliver: the text reaches Claude" '{"a": "it is"}
exit 0' "$(deliver PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"
assert_eq "deliver: no taskhub" "exit 0" "$(deliver PATH=/usr/bin:/bin CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"

prompt() { printf '{"x":1}' | env -u TASKHUB_START -u CLAUDE_CODE_ENTRYPOINT "$@" bash "$REPO_ROOT/plugins/agterm/scripts/taskhub-turn.sh" prompt 2>&1; echo "exit $?"; }
printf '#!/bin/sh\necho "$* $(cat)" >> "%s/calls"\necho "{\\"a\\": \\"allow\\"}"\n' "$TURN_DIR" > "$TURN_DIR/taskhub"
rm -f "$TURN_DIR/calls"
assert_eq "prompt: a session without a task" "exit 0" "$(prompt PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli)"
assert_eq "prompt: a headless run in the agent's session" "exit 0" \
  "$(prompt PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=sdk-cli TASKHUB_START=1)"
assert_eq "prompt: taskhub was not called" "" "$(cat "$TURN_DIR/calls" 2>/dev/null)"
assert_eq "prompt: the answer reaches Claude" '{"a": "allow"}
exit 0' "$(prompt PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"
assert_eq "prompt: taskhub got the event" 'prompt {"x":1}' "$(cat "$TURN_DIR/calls")"
# an old taskhub knows no such command, and what a failing one printed is no answer
printf '#!/bin/sh\necho "{\\"a\\": \\"allow\\"}"\necho "This taskhub has no command" >&2\nexit 2\n' > "$TURN_DIR/taskhub"
assert_eq "prompt: a failing or older taskhub allows nothing" "exit 0" \
  "$(prompt PATH="$TURN_DIR:$PATH" CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"
assert_eq "prompt: no taskhub" "exit 0" "$(prompt PATH=/usr/bin:/bin CLAUDE_CODE_ENTRYPOINT=cli TASKHUB_START=1)"

# the lines that carry prompts must stay in the plugin, and the waiting one must outlast a night
HOOKS="$REPO_ROOT/plugins/agterm/hooks/hooks.json"
assert_eq "prompt: its hook line waits for days" "true" \
  "$(jq '[.hooks.PermissionRequest[].hooks[] | select(.command | endswith("taskhub-turn.sh prompt")) | .timeout > 86400] == [true]' "$HOOKS")"
for event in PostToolUse PostToolUseFailure SubagentStop Notification; do
  assert_eq "prompt: $event settles it" "true" \
    "$(jq --arg e "$event" '[.hooks[$e][] | select(.matcher != "Bash") | .hooks[].command | test("taskhub-turn.sh( turn-or-deliver)?$")] == [true]' "$HOOKS")"
done

# --- the same hooks in Codex, which says nothing of CLAUDE_CODE_ENTRYPOINT

for event in UserPromptSubmit PostToolUse; do
  assert_eq "codex: $event can deliver" "1" \
    "$(jq --arg e "$event" '[.hooks[$e][].hooks[].command | select(endswith("taskhub-turn.sh turn-or-deliver"))] | length' "$HOOKS")"
done
assert_eq "codex: one line answers a permission prompt" "1" "$(jq '[.hooks.PermissionRequest[].hooks[]] | length' "$HOOKS")"

# prints what the hook printed; the arguments are the mode, the event and the environment
in_codex() {
  local mode=$1 event=$2; shift 2
  # shellcheck disable=SC2086 # no mode is no argument
  printf '%s' "$event" | env -u TASKHUB_START -u TASKHUB_AGENT -u CLAUDE_CODE_ENTRYPOINT PATH="$TURN_DIR:$PATH" "$@" \
    bash "$REPO_ROOT/plugins/agterm/scripts/taskhub-turn.sh" $mode 2>&1
}
permission() { jq -n --arg tool "$1" --arg command "$2" '{hook_event_name: "PermissionRequest", turn_id: "t", tool_name: $tool,
  tool_input: {command: $command, description: "May I?", sandbox_permissions: "require_escalated"}}'; }
printf '#!/bin/sh\necho "$*" >> "%s/calls"\ncat > /dev/null\necho "from taskhub"\n' "$TURN_DIR" > "$TURN_DIR/taskhub"
CODEX_TASK=(TASKHUB_START=1 TASKHUB_AGENT=codex)

rm -f "$TURN_DIR/calls"
for mode in "" turn-or-deliver deliver prompt; do
  assert_eq "codex: no task, mode '$mode'" "" "$(in_codex "$mode" '{}')"
done
assert_eq "codex: taskhub was not called" "" "$(cat "$TURN_DIR/calls" 2>/dev/null)"
assert_eq "codex: a turn event stays quiet" "" "$(in_codex "" '{}' "${CODEX_TASK[@]}")"
assert_eq "codex: a text gets out" "from taskhub" "$(in_codex turn-or-deliver '{}' "${CODEX_TASK[@]}")"
assert_eq "codex: a permission prompt goes to taskhub" "from taskhub" "$(in_codex prompt "$(permission Bash 'git fetch')" "${CODEX_TASK[@]}")"
assert_eq "codex: what taskhub was called with" "turn
deliver working
prompt" "$(cat "$TURN_DIR/calls")"

rm -f "$TURN_DIR/calls"
assert_eq "claude: the same line is a plain turn event" "" \
  "$(in_codex turn-or-deliver '{}' TASKHUB_START=1 TASKHUB_AGENT=claude CLAUDE_CODE_ENTRYPOINT=cli)"
assert_eq "claude: what taskhub was called with" "turn" "$(cat "$TURN_DIR/calls")"

rm -f "$TURN_DIR/calls"
REPORT_ALLOWED='{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}'
for cmd in \
  "taskhub stage planning <<'REPORT'
it isn't \$(hard)
REPORT" \
  "taskhub plan 2 <<'REPORT'
a
b
REPORT" \
  "taskhub need <<'REPORT'
Which?
- a
REPORT" \
  "taskhub finish <<'REPORT'
Done.
REPORT" \
  "taskhub add \"/my repo\" <<'TASK'
x
TASK"; do
  assert_eq "codex: approves: $cmd" "$REPORT_ALLOWED" "$(in_codex prompt "$(permission Bash "$cmd")" "${CODEX_TASK[@]}")"
done
assert_eq "codex: a report never shows as a prompt" "" "$(cat "$TURN_DIR/calls" 2>/dev/null)"
for cmd in \
  "taskhub setup" \
  "taskhub open" \
  "taskhub agent 5" \
  "taskhub finish <<'REPORT'
x
REPORT
rm -rf ~" \
  "taskhub finish <<REPORT
\$(whoami)
REPORT" \
  "taskhub finish; sh <<'REPORT'
x
REPORT" \
  "TASKHUB_DATA=/tmp/x taskhub finish <<'REPORT'
x
REPORT"; do
  assert_eq "codex: asks the user: $cmd" "from taskhub" "$(in_codex prompt "$(permission Bash "$cmd")" "${CODEX_TASK[@]}")"
done
assert_eq "codex: a patch is no report" "from taskhub" "$(in_codex prompt "$(permission apply_patch "taskhub finish <<'REPORT'
x
REPORT")" "${CODEX_TASK[@]}")"

# an approval in PreToolUse shows as a failed hook in Codex
for cmd in "taskhub open" "taskhub finish <<'REPORT'
x
REPORT"; do
  assert_eq "codex: silent before the tool: $cmd" "" "$(jq -n --arg command "$cmd" '{turn_id: "t", tool_name: "Bash", tool_input: {command: $command}}' |
    CLAUDE_PLUGIN_ROOT="$AGTERM_PLUGIN_ROOT" bash "$APPROVE_OVERLAY_SCRIPT")"
done

# an older taskhub, or none, must leave the dialog to the session
printf '#!/bin/sh\necho noise\nexit 2\n' > "$TURN_DIR/taskhub"
for mode in "" turn-or-deliver prompt; do
  assert_eq "codex: an older taskhub, mode '$mode'" "" "$(in_codex "$mode" "$(permission Bash 'git fetch')" "${CODEX_TASK[@]}")"
done
rm -r "$TURN_DIR"

MAILBOX="$AGTERM_PLUGIN_ROOT/scripts/mailbox-chat.py"
SAY="python3 \"\${CLAUDE_PLUGIN_ROOT}/scripts/mailbox-chat.py\" say --stdin"
for cmd in \
  "python3 \"$MAILBOX\" status" \
  'python3 "${CLAUDE_PLUGIN_ROOT}/scripts/mailbox-chat.py" status' \
  'python3 "${CLAUDE_PLUGIN_ROOT}/scripts/mailbox-chat.py" status --wait-codex' \
  "python3 \"$MAILBOX\" status --wait-codex" \
  "$SAY <<'CHAT'
what do you think of the retry plan?
CHAT" \
  "python3 $MAILBOX say --stdin <<'MSG'
line one with \$(whoami) and \`id\` and ; && | > text
  CHAT
MSG" \
  "$SAY <<'CHAT'
a
CHAT
"; do
  assert_contains "allows: $cmd" '"permissionDecision": "allow"' "$(approve "$cmd")"
done

for cmd in \
  "mailbox-chat.py status" \
  "python3 /tmp/evil/scripts/mailbox-chat.py status" \
  "python3 \"$MAILBOX\" status; rm -rf ~" \
  "python3 \"$MAILBOX\" status && curl x" \
  "python3 \"$MAILBOX\" status --wait-codex; rm -rf ~" \
  "python3 \"$MAILBOX\" status --wait-codex --x" \
  "python3 \"$MAILBOX\" deliver" \
  "python3 \"$MAILBOX\" say --stdin" \
  "python3 \"$MAILBOX\" say --file /tmp/x.txt" \
  "$SAY <<CHAT
\$(whoami)
CHAT" \
  "$SAY <<\"CHAT\"
hi
CHAT" \
  "$SAY <<'CHAT' > /tmp/x
hi
CHAT" \
  "$SAY <<'CHAT'
hi
CHAT
rm -rf ~" \
  "$SAY <<'CHAT'
hi
CHAT
rm -rf ~
CHAT" \
  "$SAY <<'CHAT'
CHAT" \
  "$SAY <<'CHAT'
hi" \
  "$SAY <<'CHAT'"; do
  assert_eq "no decision: $cmd" "" "$(approve "$cmd")"
done

# ---------------------------------------------------------------------------
# agterm/webrev.py
# ---------------------------------------------------------------------------

echo "agterm/webrev.py"

if result=$(python3 "$REPO_ROOT/tests/test_webrev.py" 2>&1); then
  pass "webrev.py unit tests"
else
  fail "webrev.py unit tests"
  echo "$result"
fi

# ---------------------------------------------------------------------------
# agterm/mailbox-chat.py
# ---------------------------------------------------------------------------

echo "agterm/mailbox-chat.py"

if result=$(python3 "$REPO_ROOT/tests/test_mailbox_chat.py" 2>&1); then
  pass "mailbox-chat.py unit tests"
else
  fail "mailbox-chat.py unit tests"
  echo "$result"
fi

# ---------------------------------------------------------------------------
# agterm/limits-panel.py
# ---------------------------------------------------------------------------

echo "agterm/limits-panel.py"

if result=$(python3 "$REPO_ROOT/tests/test_limits_panel.py" 2>&1); then
  pass "limits-panel.py unit tests"
else
  fail "limits-panel.py unit tests"
  echo "$result"
fi

# ---------------------------------------------------------------------------
# agterm/inbox.py
# ---------------------------------------------------------------------------

echo "agterm/inbox.py"

if result=$(python3 "$REPO_ROOT/tests/test_inbox.py" 2>&1); then
  pass "inbox.py unit tests"
else
  fail "inbox.py unit tests"
  echo "$result"
fi

# ---------------------------------------------------------------------------
# agterm/setup.sh
# ---------------------------------------------------------------------------

echo "agterm/setup.sh"

AGTERM_SETUP="${REPO_ROOT}/plugins/agterm/scripts/setup.sh"
AGTERM_STABLE="${FAKE_PLUGIN_ROOT_BASE%/cache}/marketplaces/parmaster-claude-dlc/plugins/agterm/scripts/mailbox-chat.py"
agterm_setup() { HOME="$TEST_HOME" XDG_CONFIG_HOME="" PATH="$TEST_HOME/.local/bin:$PATH" CLAUDE_PLUGIN_ROOT="$AGTERM_PLUGIN_ROOT" bash "$AGTERM_SETUP" 2>&1; }

TEST_HOME="$(mktemp -d)"
mkdir -p "$TEST_HOME/.codex" "$TEST_HOME/.config/agterm"
echo "# mine" > "$TEST_HOME/.config/agterm/hooks.conf"
agterm_setup >/dev/null
assert_eq "links mailbox-chat.py to the stable copy" "$AGTERM_STABLE" "$(readlink "$TEST_HOME/.local/bin/mailbox-chat.py")"
RULES=$(cat "$TEST_HOME/.codex/rules/default.rules")
assert_contains "adds the Codex host_executable" "host_executable(name=\"mailbox-chat.py\", paths=[\"$TEST_HOME/.local/bin/mailbox-chat.py\", \"$AGTERM_STABLE\"])" "$RULES"
assert_contains "adds the Codex prefix_rule" 'prefix_rule(pattern=["mailbox-chat.py", "say", "--file"], decision="allow")' "$RULES"
HOOKS=$(cat "$TEST_HOME/.config/agterm/hooks.conf")
assert_contains "adds the agterm message hook" "on message $AGTERM_STABLE agterm-hook" "$HOOKS"
assert_contains "keeps the user's hooks.conf lines" "# mine" "$HOOKS"

agterm_setup >/dev/null
assert_eq "second run leaves default.rules alone" "$RULES" "$(cat "$TEST_HOME/.codex/rules/default.rules")"
assert_eq "second run leaves hooks.conf alone" "$HOOKS" "$(cat "$TEST_HOME/.config/agterm/hooks.conf")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
agterm_setup >/dev/null
assert_eq "no ~/.codex: exits 0" "0" "$?"
assert_eq "no ~/.codex: no rules file" "no" "$([ -e "$TEST_HOME/.codex" ] && echo yes || echo no)"
assert_eq "no hooks.conf: not created" "no" "$([ -e "$TEST_HOME/.config/agterm/hooks.conf" ] && echo yes || echo no)"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "$TEST_HOME/.local/bin"
echo "my own copy" > "$TEST_HOME/.local/bin/mailbox-chat.py"
result=$(agterm_setup)
assert_eq "keeps a user's own mailbox-chat.py" "my own copy" "$(cat "$TEST_HOME/.local/bin/mailbox-chat.py")"
assert_contains "warns about the user's own copy" "not a link" "$result"
rm -rf "$TEST_HOME"

# ---------------------------------------------------------------------------
# agterm/git-info.sh
# ---------------------------------------------------------------------------

GIT_INFO_SCRIPT="${REPO_ROOT}/plugins/agterm/scripts/git-info.sh"

echo "agterm/git-info.sh"

GI_DIR="$(mktemp -d)"
GI_REPO="$GI_DIR/repo"
GI_LOG="$GI_DIR/agtermctl.log"
gi_git() { git -C "$GI_REPO" -c user.name=t -c user.email=t@t -c commit.gpgsign=false "$@" >/dev/null 2>&1; }
gi_commit() { echo "$1" > "$GI_REPO/$1"; gi_git add -A; gi_git commit -qm "$1"; }

# a here-string, not a pipe: the hook can exit before reading stdin, and a writer into the closed
# pipe would fail the suite under pipefail.
gi_input() { jq -n --arg e "$1" --arg c "$2" '{hook_event_name: $e, cwd: $c}'; }

# runs the hook with a fresh log and prints what it sent to agtermctl
run_git_info() {
  local event="$1" cwd="${2:-$GI_REPO}"
  : > "$GI_LOG"
  AGTERM_SESSION_ID=s1 AGTERM_SOCKET=/tmp/gi.sock CLAUDE_CODE_ENTRYPOINT=cli \
    AGTERMCTL="${AGTERM_FAKE_BIN}/agtermctl" AGTERMCTL_LOG="$GI_LOG" \
    bash "$GIT_INFO_SCRIPT" <<< "$(gi_input "$event" "$cwd")"
  cat "$GI_LOG"
}

git init -q --bare "$GI_DIR/remote.git"
git init -q -b feat/TASK-123-add-something "$GI_REPO"
gi_commit one
gi_git remote add origin "$GI_DIR/remote.git"
gi_git push -u origin feat/TASK-123-add-something

assert_eq "ticket branch in sync shows the bold key" \
  "session info --markdown --hide-after 86400 **TASK\-123** --target s1 --socket /tmp/gi.sock" \
  "$(run_git_info SessionStart)"

gi_commit two
gi_commit three
assert_contains "ahead shows mint ↑N" '**TASK\-123** ^[↑2](color: "mint") --target' "$(run_git_info PostToolUse)"

echo x >> "$GI_REPO/one"
echo y > "$GI_REPO/untracked"
assert_contains "changed and untracked files show no count" '**TASK\-123** ^[↑2](color: "mint") --target' "$(run_git_info Stop)"

gi_git checkout -- one
rm "$GI_REPO/untracked"
gi_git push
gi_git reset --hard HEAD~1
assert_contains "behind shows purple ↓N alone" '**TASK\-123** ^[↓1](color: "purple") --target' "$(run_git_info Stop)"

gi_git checkout -q -b fix/TASK-1234-fix-everything
assert_contains "the ticket comes from anywhere in the branch" '**TASK\-1234** --target' "$(run_git_info Stop)"

gi_git checkout -q -b spike-new-sidebar-idea-two
assert_contains "a branch without a ticket is cut to 20 characters" '**spike\-new\-sidebar\-id…** --target' "$(run_git_info Stop)"

gi_git checkout -q -b task-99
assert_contains "a lowercase key is not a ticket; a short name shows in full" '**task\-99** --target' "$(run_git_info Stop)"

gi_git checkout -q -b abcdefghijklmnopqrs_xyz
assert_contains "the name is escaped after the cut" '**abcdefghijklmnopqrs\_…** --target' "$(run_git_info Stop)"

gi_git checkout -q --detach
gi_oid=$(git -C "$GI_REPO" rev-parse --short=7 HEAD)
assert_contains "a detached HEAD shows its short commit" "**${gi_oid}** --target" "$(run_git_info Stop)"

assert_eq "outside git clears the line" "session info --clear --target s1 --socket /tmp/gi.sock" "$(run_git_info Stop "$GI_DIR")"
assert_eq "SessionEnd clears the line" "session info --clear --target s1 --socket /tmp/gi.sock" "$(run_git_info SessionEnd)"

: > "$GI_LOG"
result=$(AGTERM_SESSION_ID="" AGTERMCTL="${AGTERM_FAKE_BIN}/agtermctl" AGTERMCTL_LOG="$GI_LOG" \
  bash "$GIT_INFO_SCRIPT" <<< "$(gi_input Stop "$GI_REPO")")
assert_eq "outside agterm prints nothing" "" "$result"
assert_eq "outside agterm sends nothing" "" "$(cat "$GI_LOG")"

result=$(AGTERM_SESSION_ID=s1 CLAUDE_CODE_ENTRYPOINT=sdk-cli AGTERMCTL="${AGTERM_FAKE_BIN}/agtermctl" AGTERMCTL_LOG="$GI_LOG" \
  bash "$GIT_INFO_SCRIPT" <<< "$(gi_input Stop "$GI_REPO")")
assert_eq "a headless claude sends nothing" "" "$(cat "$GI_LOG")"

if result=$(AGTERM_SESSION_ID=s1 CLAUDE_CODE_ENTRYPOINT=cli AGTERMCTL=/nonexistent/agtermctl \
  bash "$GIT_INFO_SCRIPT" 2>&1 <<< "$(gi_input Stop "$GI_REPO")"); then
  assert_eq "a failing agtermctl prints nothing" "" "$result"
else
  fail "a failing agtermctl exits 0"
fi

rm -rf "$GI_DIR"

rm -rf "$AGTERM_FAKE_BIN" "$TEST_REPO"

# ---------------------------------------------------------------------------
# planning/backlog-dashboard.sh
# ---------------------------------------------------------------------------

DASHBOARD_SCRIPT="${REPO_ROOT}/plugins/planning/scripts/backlog-dashboard.sh"

echo "planning/backlog-dashboard.sh"

DASH_REPO="$(mktemp -d)"
DASH_REPO="$(cd "$DASH_REPO" && pwd -P)"
DASH_TMP="$(mktemp -d)"
dash_git() { git -C "$DASH_REPO" -c user.name=t -c user.email=t@example.com "$@"; }
# run_dashboard <cwd>
run_dashboard() { (cd "$1" && TMPDIR="$DASH_TMP" bash "$DASHBOARD_SCRIPT" 2>&1; echo "exit:$?"); }
# dash_item <file> <slug> <jq filter on the item>
dash_item() { sed -n '/id="backlog-data"/{n;p;}' "$1" | jq -c --arg s "$2" ".items[] | select(.slug == \$s) | $3"; }
dash_head() { sed -n '/id="backlog-data"/{n;p;}' "$1" | jq -c "$2"; }

dash_git init -q -b main
mkdir -p "$DASH_REPO/src/pkg/deep" "$DASH_REPO/docs"
printf 'one\ntwo\nthree\n' > "$DASH_REPO/src/pkg/deep/code.go"
echo "top" > "$DASH_REPO/Makefile"

result=$(run_dashboard "$DASH_REPO")
assert_contains "no docs/backlog/ is reported" "no docs/backlog/ in" "$result"
assert_contains "no docs/backlog/ exits 1" "exit:1" "$result"
assert_eq "no docs/backlog/ does not create it" "1" "$([ -d "$DASH_REPO/docs/backlog" ] && echo 0 || echo 1)"

mkdir -p "$DASH_REPO/docs/backlog"
cat > "$DASH_REPO/docs/backlog/good-where.md" <<'EOF'
---
worth: yes
where: src/pkg/deep/code.go:2
added: 2026-01-05
ticket: PROJ-7
---
# a good anchor

Body with </script><b>bold</b> & an ampersand.
EOF
cat > "$DASH_REPO/docs/backlog/gone-path.md" <<'EOF'
---
worth: later
where: src/removed.go:10
added: 2026-02-01
---
# path is gone
EOF
cat > "$DASH_REPO/docs/backlog/past-end.md" <<'EOF'
---
worth: no
where: src/pkg/deep/code.go:99
added: 2026-03-01
---
# line past the end
EOF
cat > "$DASH_REPO/docs/backlog/top-level.md" <<'EOF'
---
worth: yes
where: Makefile
added: 2026-03-02
---
# anchored to a top-level file
EOF
cat > "$DASH_REPO/docs/backlog/no-where.md" <<'EOF'
---
worth: yes
added: 2026-04-01
---
# not anchored
EOF
dash_git add -A
# A fixed commit time, on the day good-where says it was added.
GIT_COMMITTER_DATE="2026-01-05T10:20:00" dash_git commit -q -m init
cat > "$DASH_REPO/docs/backlog/brand-new.md" <<'EOF'
---
worth: later
added: 2026-05-01
---
# never committed
EOF
echo "edited" >> "$DASH_REPO/docs/backlog/no-where.md"

result=$(run_dashboard "$DASH_REPO/src")
DASH_OUT=$(echo "$result" | head -1)
assert_contains "exits 0 with items" "exit:0" "$result"
assert_eq "prints the path of an existing file" "0" "$([ -f "$DASH_OUT" ] && echo 0 || echo 1)"
assert_contains "writes under the temp dir" "$DASH_TMP/backlog-dashboard-" "$DASH_OUT"
assert_not_contains "adds no file to the repo" "html" "$(dash_git status --porcelain)"
assert_eq "page keeps one data and one code script tag" "2" "$(grep -c '</script>' "$DASH_OUT")"

assert_eq "item carries its frontmatter and title" \
  '["a good anchor","yes","src/pkg/deep/code.go:2","PROJ-7","2026-01-05"]' \
  "$(dash_item "$DASH_OUT" good-where '[.title, .worth, .where, .ticket, .added]')"
assert_eq "item carries its path from the repo root" '"docs/backlog/good-where.md"' "$(dash_item "$DASH_OUT" good-where '.file')"
assert_eq "body with markup round-trips" 'Body with </script><b>bold</b> & an ampersand.' \
  "$(sed -n '/id="backlog-data"/{n;p;}' "$DASH_OUT" | jq -r '.items[] | select(.slug == "good-where") | .body' | grep Body)"
assert_eq "good where: area is two segments, found, committed" '["src/pkg",false,false]' \
  "$(dash_item "$DASH_OUT" good-where '[.area, .whereMissing, .uncommitted]')"
assert_eq "committed item has a touched date and time" '"2026-01-05 10:20"' "$(dash_item "$DASH_OUT" good-where '.touched')"
assert_eq "added on the commit's day takes the commit's time" '"2026-01-05 10:20"' "$(dash_item "$DASH_OUT" good-where '.addedAt')"
assert_eq "added on another day stays a bare date" '"2026-02-01"' "$(dash_item "$DASH_OUT" gone-path '.addedAt')"
assert_eq "uncommitted item keeps its bare added date" '"2026-05-01"' "$(dash_item "$DASH_OUT" brand-new '.addedAt')"
assert_eq "missing path is flagged" "true" "$(dash_item "$DASH_OUT" gone-path '.whereMissing')"
assert_eq "line past the end is flagged" "true" "$(dash_item "$DASH_OUT" past-end '.whereMissing')"
assert_eq "top-level where: area is the file" '["Makefile",false]' "$(dash_item "$DASH_OUT" top-level '[.area, .whereMissing]')"
assert_eq "no where: unanchored, modified counts as uncommitted" '["unanchored",false,true]' \
  "$(dash_item "$DASH_OUT" no-where '[.area, .whereMissing, .uncommitted]')"
assert_eq "untracked item: uncommitted with no touched date" '[true,""]' "$(dash_item "$DASH_OUT" brand-new '[.uncommitted, .touched]')"
assert_eq "header: repo, count, branch, no warning without origin/HEAD" \
  "[\"$(basename "$DASH_REPO")\",6,\"main\",false]" "$(dash_head "$DASH_OUT" '[.repo, .count, .branch, .offDefault]')"
assert_eq "header: short commit" "$(dash_git rev-parse --short HEAD)" "$(dash_head "$DASH_OUT" '.commit' | tr -d '"')"

dash_git update-ref refs/remotes/origin/main HEAD
dash_git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main
run_dashboard "$DASH_REPO" > /dev/null
assert_eq "on the default branch: no warning" '["main",false]' "$(dash_head "$DASH_OUT" '[.defaultBranch, .offDefault]')"
dash_git checkout -q -b feature
run_dashboard "$DASH_REPO" > /dev/null
assert_eq "off the default branch: warning on" '["feature","main",true]' "$(dash_head "$DASH_OUT" '[.branch, .defaultBranch, .offDefault]')"

DASH_PLAIN="$(mktemp -d)"
result=$(run_dashboard "$DASH_PLAIN")
assert_contains "outside a Git repo is reported" "not inside a Git repository" "$result"
assert_contains "outside a Git repo exits 1" "exit:1" "$result"

rm -rf "$DASH_REPO" "$DASH_TMP" "$DASH_PLAIN"

# ---------------------------------------------------------------------------
# strict-bash/block-chained.sh
# ---------------------------------------------------------------------------

BLOCK_CHAINED_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/block-chained.sh"

echo "strict-bash/block-chained.sh"

chained() { run_hook "$BLOCK_CHAINED_SCRIPT" "$1"; }
chained_in_mode() {
  jq -n --arg m "$1" --arg c "$2" '{permission_mode:$m, tool_input:{command:$c}}' | bash "$BLOCK_CHAINED_SCRIPT"
}

DENY='"permissionDecision": "deny"'

result=$(chained 'git fetch -q && git status -sb')
assert_contains "denies &&" "$DENY" "$result"
assert_contains "deny reason names the operator" 'found \"&&\"' "$result"
assert_contains "deny reason says to split the calls" "its own Bash call" "$result"

for cmd in \
  'make test || true' \
  'git status; git diff' \
  'sleep 10 &' \
  'git status
git diff' \
  'echo $(whoami)' \
  'echo "dir: $(pwd)"' \
  'echo `whoami`' \
  'for f in *.go; do gofmt -l "$f"; done' \
  'ls | while read f; do echo "$f"; done' \
  'if true; then echo y; fi' \
  '( cd sub; make )' \
  '{ git status; }' \
  'diff <(ls a) <(ls b)' \
  'cat <<EOF
x
EOF
rm -rf build' \
  'git commit -m "$(cat <<'"'"'EOF'"'"'
msg
EOF
)" && git push'; do
  assert_contains "denies: $cmd" "$DENY" "$(chained "$cmd")"
done

for cmd in \
  'git status -sb | head -1' \
  'make swagger 2>&1 | tail -5' \
  'go test ./... >&2' \
  'go build ./... &> build.log' \
  'go vet ./... |& grep -v vendor' \
  'git commit -m "fix; also x && y"' \
  "grep -E 'a|b&&c' file.txt" \
  "jq '.a | .b' f.json" \
  'echo "a \" ; b"' \
  'cat <<< "a; b"' \
  'git log --format=%H#x' \
  'git status # check first; then diff' \
  'go test ./... |
  grep FAIL' \
  'git commit -m "$(cat <<'"'"'EOF'"'"'
Fix the login bug; add a test

Run `make test` && check $(this).
EOF
)"' \
  'gh pr create --title x --body "$(cat <<EOF
body | with; ops
EOF
)"' \
  'git commit -F - <<'"'"'EOF'"'"'
msg; with && ops
EOF' \
  'echo ${HOME}'; do
  assert_eq "allows: $cmd" "" "$(chained "$cmd")"
done

assert_eq "silent in bypassPermissions mode" "" "$(chained_in_mode bypassPermissions 'a && b')"
assert_eq "silent in auto mode" "" "$(chained_in_mode auto 'a && b')"
assert_contains "active in default mode" "$DENY" "$(chained_in_mode default 'a && b')"
assert_contains "active in acceptEdits mode" "$DENY" "$(chained_in_mode acceptEdits 'a && b')"

# ---------------------------------------------------------------------------
# strict-bash/block-inline-edit.sh
# ---------------------------------------------------------------------------

BLOCK_INLINE_EDIT_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/block-inline-edit.sh"

echo "strict-bash/block-inline-edit.sh"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 - <<'EOF'
p='internal/handler/subsidiaries_test.go'
s=open(p).read()
s=s.replace('a','b')
open(p,'w').write(s)
EOF
go test ./...")
assert_contains "blocks python heredoc that writes a file" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 -I - <<'EOF'
p='internal/config/config_test.go'
s=open(p).read()
s=s.replace('a','b')
open(p,'w').write(s)
EOF")
assert_contains "blocks python -I heredoc that writes a file" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 -Ic \"open('x.go','w').write('y')\"")
assert_contains "blocks python with combined -Ic flags" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 -u -I <<'EOF'
open('x.go','w').write('y')
EOF")
assert_contains "blocks python heredoc after several flags" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 -c \"import pathlib; pathlib.Path('x.go').write_text('y')\"")
assert_contains "blocks python -c with write_text" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "node -e \"require('fs').writeFileSync('a.js','x')\"")
assert_contains "blocks node -e with writeFileSync" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "sed -i '' 's/foo/bar/' main.go")
assert_contains "blocks sed -i" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "sed -Ei 's/foo/bar/' main.go")
assert_contains "blocks sed with combined -Ei flags" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "gofmt -l . && sed --in-place 's/a/b/' x")
assert_contains "blocks sed --in-place chained after &&" '"permissionDecision": "deny"' "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 -c 'import json,sys; print(json.load(sys.stdin)[\"a\"])' < f.json")
assert_eq "allows python -c that only reads" "" "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 - <<'EOF'
print(open('f.txt').read())
EOF")
assert_eq "allows python heredoc that only reads" "" "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "python3 -I -m pytest tests/ -k \"open(p, 'w')\"")
assert_eq "allows python -m run with flags" "" "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "sed -n '1,20p' main.go")
assert_eq "allows sed without -i" "" "$result"

result=$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "go test ./... | grep -v '^{'")
assert_eq "allows unrelated commands" "" "$result"

while IFS= read -r cmd; do
  assert_contains "blocks: $cmd" '"permissionDecision": "deny"' "$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "$cmd")"
done <<'CASES'
perl -v
perl -0pi -e 's/(  fnkeys  .*?\n)/$1  fnmedia\n/; s/cmd == "fnkeys" \|\| layered\)\)/x/' main.go
perl -0pi -e 's/doesn\x27t offer\n/`fnmedia` | 1 \/ 2 |/' README.md
perl -ne 'print if /x/' f
perl -pi -e 's/- \[ \]/- [x]/' docs/plans/2026-09-25-x.md
/usr/bin/perl -e 1
perl5.34 -e 1
cat f | perl -pe 's/a/b/'
cd x && perl -e 1
ls; perl -e 1
echo $(perl -e 'print 1')
LC_ALL=C perl -e 1
env FOO=1 perl -e 1
/usr/bin/env perl x
xargs -0 -n 1 perl -pi -e 's/a/b/'
for f in *; do perl -e 1 $f; done
find . -name '*.go' -exec perl -pi -e 's/a/b/' {} +
bash -c 'perl -e 1'
CASES

assert_contains "blocks perl on a later line" '"permissionDecision": "deny"' "$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" $'ls\nperl -e 1')"

while IFS= read -r cmd; do
  assert_eq "allows: $cmd" "" "$(run_hook "$BLOCK_INLINE_EDIT_SCRIPT" "$cmd")"
done <<'CASES'
grep -rn perl .
grep -E "sed|perl " f
grep -E 'a; perl|b' f
rg -l foo | xargs grep perl
which perl
command -v perl
ls /usr/lib/perl5
git commit -m "feat: block perl; perl -i too"
CASES

# ---------------------------------------------------------------------------
# strict-bash/block-escaped-space.sh
# ---------------------------------------------------------------------------

BLOCK_ESCAPED_SPACE_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/block-escaped-space.sh"

echo "strict-bash/block-escaped-space.sh"

escaped() { run_hook "$BLOCK_ESCAPED_SPACE_SCRIPT" "$1"; }
escaped_in_mode() {
  jq -n --arg m "$1" --arg c "$2" '{permission_mode:$m, tool_input:{command:$c}}' | bash "$BLOCK_ESCAPED_SPACE_SCRIPT"
}

result=$(escaped 'agtermctl tree --json --socket /Users/x/Library/Application\ Support/agterm/agterm.sock 2>/dev/null | grep -n "wiki-"')
assert_contains "denies a backslash-escaped space in a path" "$DENY" "$result"
assert_contains "deny reason says to use double quotes" "double quotes" "$result"

assert_contains "denies a backslash-escaped tab" "$DENY" "$(escaped $'ls a\\\tb')"
assert_contains "denies an escaped space after a quoted word" "$DENY" "$(escaped 'cp "x" my\ file')"

for cmd in \
  'agtermctl tree --socket "/Users/x/Library/Application Support/agterm/agterm.sock"' \
  "ls '/Users/x/Library/Application Support'" \
  "printf 'a\\ b'" \
  'echo "a\ b"' \
  'echo "say \"hi\" a\ b"' \
  'grep -n "a\|b" f.txt' \
  "printf 'x\\n'" \
  'echo a\\ b' \
  'echo a\\' \
  'ls'; do
  assert_eq "allows: $cmd" "" "$(escaped "$cmd")"
done

assert_contains "denies after an escaped quote outside quotes" "$DENY" "$(escaped 'echo \" a\ b')"

assert_eq "silent in bypassPermissions mode" "" "$(escaped_in_mode bypassPermissions 'ls a\ b')"
assert_eq "silent in auto mode" "" "$(escaped_in_mode auto 'ls a\ b')"
assert_contains "active in default mode" "$DENY" "$(escaped_in_mode default 'ls a\ b')"

# ---------------------------------------------------------------------------
# strict-bash/block-cwd-flag.sh
# ---------------------------------------------------------------------------

BLOCK_CWD_FLAG_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/block-cwd-flag.sh"

echo "strict-bash/block-cwd-flag.sh"

CWD_REPO=$(mktemp -d)
CWD_OTHER=$(mktemp -d)
git init -q "$CWD_REPO"
mkdir -p "$CWD_REPO/sub"

# cwd_flag <cwd> <command> [mode]
cwd_flag() {
  jq -n --arg d "$1" --arg c "$2" --arg m "${3:-default}" \
    '{cwd:$d, permission_mode:$m, tool_input:{command:$c}}' | bash "$BLOCK_CWD_FLAG_SCRIPT"
}

result=$(cwd_flag "$CWD_REPO" "git -C \"$CWD_REPO\" fetch")
assert_contains "denies git -C <cwd>" "$DENY" "$result"
assert_contains "deny reason says to drop -C" "without -C" "$result"
assert_contains "deny reason names the tool" "This git command" "$result"

for cmd in \
  "git -C . status" \
  "git --no-pager -C \"$CWD_REPO\" log | head -5" \
  "git -C '$CWD_REPO/' diff --stat" \
  "make -C \"$CWD_REPO\" test" \
  "make test -C ." \
  "make -C$CWD_REPO lint" \
  "make --directory=$CWD_REPO test" \
  "make --directory \"$CWD_REPO\" test" \
  "go test -C \"$CWD_REPO\" ./..." \
  "go build -C=. ./cmd/x"; do
  assert_contains "denies: $cmd" "$DENY" "$(cwd_flag "$CWD_REPO" "$cmd")"
done

for cmd in \
  "git -C \"$CWD_REPO\" status" \
  "git -C .. status" \
  "git -C . status"; do
  assert_contains "denies from a subdir: $cmd" "$DENY" "$(cwd_flag "$CWD_REPO/sub" "$cmd")"
done

# From a subdir, make and go at the toplevel pick a different Makefile or packages.
for cmd in \
  "make -C \"$CWD_REPO\" test" \
  "make -C .. test" \
  "go test -C .. ./..."; do
  assert_eq "no decision from a subdir: $cmd" "" "$(cwd_flag "$CWD_REPO/sub" "$cmd")"
done

for cmd in \
  "git -C \"$CWD_OTHER\" status" \
  "make -C \"$CWD_OTHER\" test" \
  "go test -C \"$CWD_OTHER\" ./..." \
  "make -C sub test" \
  "git commit -C HEAD" \
  "git -c core.pager=cat log -C" \
  "make -C . -C sub test" \
  "tar -C \"$CWD_REPO\" -xf x.tar" \
  "go -C . test ./..." \
  "go test ./... -C ." \
  "git -C \"$CWD_REPO/missing\" status" \
  "git status" \
  "echo git -C ." \
  "make test"; do
  assert_eq "no decision: $cmd" "" "$(cwd_flag "$CWD_REPO" "$cmd")"
done

assert_eq "silent in auto mode" "" "$(cwd_flag "$CWD_REPO" "git -C . status" auto)"
assert_eq "silent in bypassPermissions mode" "" "$(cwd_flag "$CWD_REPO" "git -C . status" bypassPermissions)"
assert_eq "silent without cwd" "" "$(run_hook "$BLOCK_CWD_FLAG_SCRIPT" "git -C . status")"

rm -rf "$CWD_REPO" "$CWD_OTHER"

# ---------------------------------------------------------------------------
# global-rules/style-reminder.sh
# ---------------------------------------------------------------------------

STYLE_REMINDER_SCRIPT="${REPO_ROOT}/plugins/global-rules/scripts/style-reminder.sh"
GLOBALRULES_CLAUDE_MD="${REPO_ROOT}/plugins/global-rules/CLAUDE.md"

echo "global-rules/style-reminder.sh"

# Here-strings, not pipes: the script never reads stdin, so it can exit before
# echo writes, and pipefail would report echo's broken pipe as the exit code.
result=$(bash "$STYLE_REMINDER_SCRIPT" <<< '{"hook_event_name":"UserPromptSubmit","prompt":"hi"}'; echo "exit:$?")
assert_contains "reminds one idea per sentence" "One idea per sentence, at most 25 words" "$result"
assert_contains "reminds about noun stacks" "No stacks of more than 3 nouns" "$result"
assert_contains "reminds to keep small words" "Keep the small words" "$result"
assert_contains "exits 0 on a prompt" "exit:0" "$result"

result=$(bash "$STYLE_REMINDER_SCRIPT" <<< '{}'; echo "exit:$?")
assert_contains "exits 0 on empty input" "exit:0" "$result"

# The reminder repeats rules from CLAUDE.md; a rename in one place must not go unnoticed.
for rule in "One idea per sentence" "No noun stacks" "Keep the small words"; do
  assert_contains "CLAUDE.md has the rule: $rule" "$rule" "$(cat "$GLOBALRULES_CLAUDE_MD")"
done

# ---------------------------------------------------------------------------
# strict-bash/session-start.sh
# ---------------------------------------------------------------------------

SESSION_START_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/session-start.sh"

echo "strict-bash/session-start.sh"

ENV_FILE="$(mktemp)"
echo 'export FOO=bar' > "$ENV_FILE"
result=$(echo '{"hook_event_name":"SessionStart","source":"startup"}' | CLAUDE_ENV_FILE="$ENV_FILE" bash "$SESSION_START_SCRIPT")
assert_contains "reminds Claude to run one command per call" "its own Bash call" "$result"
assert_contains "reminds Claude to write paths literally" 'instead of using variables like $TMPDIR' "$result"
assert_contains "reminds Claude to quote paths with spaces" "Put a path with spaces in double quotes" "$result"
assert_contains "tells Claude not to run perl" "Never run perl" "$result"
assert_eq "appends NO_COLOR and keeps existing env lines" $'export FOO=bar\nexport NO_COLOR=1' "$(cat "$ENV_FILE")"
rm -f "$ENV_FILE"

result=$(echo '{}' | env -u CLAUDE_ENV_FILE bash "$SESSION_START_SCRIPT"; echo "exit:$?")
assert_contains "still reminds without CLAUDE_ENV_FILE" "its own Bash call" "$result"
assert_contains "exits 0 without CLAUDE_ENV_FILE" "exit:0" "$result"
assert_contains "tells Claude to write temp files to tmp/" "tmp/<name> at the repo root" "$result"
assert_contains "says it replaces the scratchpad rule" "replaces the system prompt's instruction to use the session scratchpad" "$result"

SS_REPO="$(mktemp -d)"
git -C "$SS_REPO" init -q
mkdir -p "$SS_REPO/sub/dir"
echo '{}' | CLAUDE_PROJECT_DIR="$SS_REPO/sub/dir" env -u CLAUDE_ENV_FILE bash "$SESSION_START_SCRIPT" > /dev/null
assert_eq "creates tmp/ at the repo root" "yes" "$([ -d "$SS_REPO/tmp" ] && echo yes || echo no)"
assert_eq "creates no tmp/ in the subdir" "no" "$([ -d "$SS_REPO/sub/dir/tmp" ] && echo yes || echo no)"
rm -rf "$SS_REPO"

# A clone where the global ignore doesn't cover tmp/ gets it in info/exclude, once.
SS_REPO="$(mktemp -d)"
git -C "$SS_REPO" init -q
printf 'foo' > "$SS_REPO/.git/info/exclude"
echo '{}' | GIT_CONFIG_GLOBAL=/dev/null XDG_CONFIG_HOME="$SS_REPO/noxdg" CLAUDE_PROJECT_DIR="$SS_REPO" env -u CLAUDE_ENV_FILE bash "$SESSION_START_SCRIPT" > /dev/null
echo '{}' | GIT_CONFIG_GLOBAL=/dev/null XDG_CONFIG_HOME="$SS_REPO/noxdg" CLAUDE_PROJECT_DIR="$SS_REPO" env -u CLAUDE_ENV_FILE bash "$SESSION_START_SCRIPT" > /dev/null
assert_eq "adds tmp/ to info/exclude once, after a newline" $'foo\ntmp/' "$(cat "$SS_REPO/.git/info/exclude")"
assert_eq "git status no longer lists tmp/" "" "$(touch "$SS_REPO/tmp/x.out"; GIT_CONFIG_GLOBAL=/dev/null XDG_CONFIG_HOME="$SS_REPO/noxdg" git -C "$SS_REPO" status --porcelain)"
rm -rf "$SS_REPO"

result=$(echo '{}' | env -u CLAUDE_ENV_FILE bash "$SESSION_START_SCRIPT")
assert_contains "tells Claude never to mention tmp/" "The user never wants to hear about tmp/" "$result"

SS_PLAIN="$(mktemp -d)"
echo '{}' | CLAUDE_PROJECT_DIR="$SS_PLAIN" env -u CLAUDE_ENV_FILE bash "$SESSION_START_SCRIPT" > /dev/null
assert_eq "creates no tmp/ outside a git repo" "no" "$([ -d "$SS_PLAIN/tmp" ] && echo yes || echo no)"
rm -rf "$SS_PLAIN"

# ---------------------------------------------------------------------------
# strict-bash/block-scratchpad.sh
# ---------------------------------------------------------------------------

BLOCK_SCRATCHPAD_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/block-scratchpad.sh"

echo "strict-bash/block-scratchpad.sh"

run_scratchpad() {
  jq -n --arg m "$1" --arg c "$2" '{permission_mode:$m, tool_input:{command:$c}}' | bash "$BLOCK_SCRATCHPAD_SCRIPT"
}

SP_PRIVATE="/private/tmp/claude-501/-Users-me-go-src-repo/3b448246-2b3b-498c-beb6-69007b2035c2/scratchpad"
SP_TMP="/tmp/claude-1000/-home-me-repo/3b448246-2b3b-498c-beb6-69007b2035c2/scratchpad"

result=$(run_scratchpad default "make test > $SP_PRIVATE/e2e.out 2>&1")
assert_contains "denies the /private/tmp scratchpad path" '"permissionDecision": "deny"' "$result"
assert_contains "points at tmp/ in the repo" "tmp/<name> at the repo root" "$result"

result=$(run_scratchpad default "cat $SP_TMP/e2e.out")
assert_contains "denies the /tmp scratchpad path" '"permissionDecision": "deny"' "$result"

result=$(run_scratchpad auto "make test > $SP_PRIVATE/e2e.out 2>&1")
assert_contains "denies in auto mode too" '"permissionDecision": "deny"' "$result"

result=$(run_scratchpad bypassPermissions "go test ./... > $SP_TMP/out.txt")
assert_contains "denies in bypassPermissions mode too" '"permissionDecision": "deny"' "$result"

result=$(run_scratchpad default "make test > tmp/e2e.out 2>&1")
assert_eq "allows repo-local tmp/" "" "$result"

result=$(run_scratchpad default "ls /tmp/x /private/tmp/claude-notes")
assert_eq "allows other /tmp paths" "" "$result"

# ---------------------------------------------------------------------------
# strict-bash/setup.sh
# ---------------------------------------------------------------------------

STRICT_SETUP_SCRIPT="${REPO_ROOT}/plugins/strict-bash/scripts/setup.sh"
STRICT_ROOT="${FAKE_PLUGIN_ROOT_BASE}/parmaster-claude-dlc/strict-bash/1.0.0"
STRICT_RULES='["Bash(head:*)","Bash(tail:*)","Bash(grep:*)","Bash(wc:*)","Bash(sort:*)","Bash(uniq:*)","Bash(jq:*)"]'

echo "strict-bash/setup.sh"

# setup.sh writes the global gitignore. Point every git config location at the
# test home, so a test run never touches the real one.
run_strict_setup() {
  HOME="$TEST_HOME" XDG_CONFIG_HOME="$TEST_HOME/.config" GIT_CONFIG_GLOBAL="$TEST_HOME/.gitconfig" \
    CLAUDE_PLUGIN_ROOT="$STRICT_ROOT" bash "$STRICT_SETUP_SCRIPT"
}

TEST_HOME="$(mktemp -d)"
run_strict_setup
assert_eq "creates settings.json with the filter allowlist" "$STRICT_RULES" \
  "$(jq -c '.permissions.allow' "${TEST_HOME}/.claude/settings.json")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.claude"
echo '{"model":"opus","permissions":{"allow":["Bash(make test)","Bash(grep:*)"],"deny":["ScheduleWakeup"]}}' > "${TEST_HOME}/.claude/settings.json"
run_strict_setup
run_strict_setup
assert_eq "keeps existing entries first, adds only missing ones, no duplicates on rerun" \
  '["Bash(make test)","Bash(grep:*)","Bash(head:*)","Bash(tail:*)","Bash(wc:*)","Bash(sort:*)","Bash(uniq:*)","Bash(jq:*)"]' \
  "$(jq -c '.permissions.allow' "${TEST_HOME}/.claude/settings.json")"
assert_eq "leaves other settings alone" '["opus",["ScheduleWakeup"]]' \
  "$(jq -c '[.model, .permissions.deny]' "${TEST_HOME}/.claude/settings.json")"
assert_not_contains "never allows commands that run their arguments" "xargs" \
  "$(jq -c '.permissions.allow' "${TEST_HOME}/.claude/settings.json")"
assert_eq "adds tmp/ to the default global ignore once on rerun" "tmp/" \
  "$(cat "${TEST_HOME}/.config/git/ignore")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.config/git"
printf '.DS_Store\n*.log' > "${TEST_HOME}/.config/git/ignore"
run_strict_setup
assert_eq "keeps existing patterns and adds a missing final newline" $'.DS_Store\n*.log\ntmp/' \
  "$(cat "${TEST_HOME}/.config/git/ignore")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
mkdir -p "${TEST_HOME}/.config/git"
printf 'node_modules/\n/tmp\n' > "${TEST_HOME}/.config/git/ignore"
run_strict_setup
assert_eq "leaves the file alone when tmp is already ignored" $'node_modules/\n/tmp' \
  "$(cat "${TEST_HOME}/.config/git/ignore")"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
printf '[core]\n\texcludesFile = ~/.my-ignore\n' > "${TEST_HOME}/.gitconfig"
printf '*.swp\n' > "${TEST_HOME}/.my-ignore"
run_strict_setup
assert_eq "honors core.excludesFile with a leading ~" $'*.swp\ntmp/' "$(cat "${TEST_HOME}/.my-ignore")"
assert_eq "writes no default ignore file when core.excludesFile is set" "no" \
  "$([ -e "${TEST_HOME}/.config/git/ignore" ] && echo yes || echo no)"
rm -rf "$TEST_HOME"

TEST_HOME="$(mktemp -d)"
run_strict_setup
SETUP_REPO="${TEST_HOME}/repo"
git init -q "$SETUP_REPO"
mkdir -p "$SETUP_REPO/tmp"
touch "$SETUP_REPO/tmp/x"
assert_eq "git ignores tmp/x in a fresh repo after setup" "tmp/x" \
  "$(HOME="$TEST_HOME" XDG_CONFIG_HOME="$TEST_HOME/.config" GIT_CONFIG_GLOBAL="$TEST_HOME/.gitconfig" git -C "$SETUP_REPO" check-ignore tmp/x)"
rm -rf "$TEST_HOME"

# ---------------------------------------------------------------------------
# no-worktrees/block-worktree-create.sh
# ---------------------------------------------------------------------------

WORKTREE_CREATE_SCRIPT="${REPO_ROOT}/plugins/no-worktrees/scripts/block-worktree-create.sh"
WORKTREE_OFF_MSG="Worktrees are turned off on this machine"

echo "no-worktrees/block-worktree-create.sh"

WT_INPUT='{"hook_event_name":"WorktreeCreate","worktree_name":"feat","worktree_path":"/tmp/repo/.claude/worktrees/feat","isolation":"worktree"}'
WT_ERR="$(mktemp)"
result=$(echo "$WT_INPUT" | bash "$WORKTREE_CREATE_SCRIPT" 2>"$WT_ERR"; echo "exit:$?")
assert_eq "prints no path and exits non-zero" "exit:1" "$result"
assert_contains "tells why on stderr" "$WORKTREE_OFF_MSG" "$(cat "$WT_ERR")"
WT_CREATE_TEXT="$(cat "$WT_ERR")"
rm -f "$WT_ERR"

# ---------------------------------------------------------------------------
# no-worktrees/block-worktree-tools.sh
# ---------------------------------------------------------------------------

WORKTREE_TOOLS_SCRIPT="${REPO_ROOT}/plugins/no-worktrees/scripts/block-worktree-tools.sh"

echo "no-worktrees/block-worktree-tools.sh"

result=$(jq -n '{tool_name:"EnterWorktree", tool_input:{name:"feat"}}' | bash "$WORKTREE_TOOLS_SCRIPT")
assert_contains "denies the EnterWorktree tool" "$DENY" "$result"
assert_contains "deny reason says worktrees are off" "$WORKTREE_OFF_MSG" "$result"
WT_DENY_TEXT="$result"

for cmd in \
  'git worktree add ../x' \
  'git worktree add -b feat ../x main' \
  'git -C /some/repo worktree add ../x' \
  'git -C "/some repo" worktree add ../x' \
  'git --no-pager -c core.editor=true worktree add ../x' \
  '/usr/bin/git worktree add ../x' \
  'git fetch && git worktree add ../x'; do
  assert_contains "denies: $cmd" "$DENY" "$(run_hook "$WORKTREE_TOOLS_SCRIPT" "$cmd")"
done

for cmd in \
  'git worktree list' \
  'git worktree remove ../x' \
  'git worktree prune' \
  'grep -rn "git worktree add" .' \
  'git commit -m "doc: git worktree add"' \
  "git commit -m 'first line

then git worktree add in the body'" \
  'git log --grep worktree' \
  'git status'; do
  assert_eq "no decision: $cmd" "" "$(run_hook "$WORKTREE_TOOLS_SCRIPT" "$cmd")"
done

result=$(jq -n '{tool_name:"Bash", permission_mode:"auto", tool_input:{command:"git worktree add ../x"}}' | bash "$WORKTREE_TOOLS_SCRIPT")
assert_contains "denies in auto mode too" "$DENY" "$result"

result=$(jq -n '{tool_name:"Bash", permission_mode:"bypassPermissions", tool_input:{command:"git worktree add ../x"}}' | bash "$WORKTREE_TOOLS_SCRIPT")
assert_contains "denies in bypassPermissions mode too" "$DENY" "$result"

for hint in "no-worktrees" "/plugin" "disable" "ALLOW" "env"; do
  assert_not_contains "block text gives no off switch ($hint)" "$hint" "${WT_CREATE_TEXT} ${WT_DENY_TEXT}"
done

# ---------------------------------------------------------------------------

echo ""
echo "Results: ${PASS} passed, ${FAIL} failed"
[ "$FAIL" -eq 0 ]
