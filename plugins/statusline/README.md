# statusline

Custom Claude Code status line (robbyrussell-style). Install and setup are in the [root README](../../README.md#statusline).

## Limits panel data

When `${XDG_STATE_HOME:-~/.local/state}/claude-dlc/limits-panel/` exists, each render writes the 5h and 7d usage to `claude-<label>.json` there, for the agterm plugin's [limits panel](../../README.md#limits-panel). The label is the basename of `CLAUDE_CONFIG_DIR` (default `~/.claude`) without the leading dot. A window missing from a render keeps its last value. An idle session renders with the limits of its last response, so a window is replaced only by a later window, or by the same window with an equal or higher percent. Without that folder, the status line writes nothing.

## Colors

Set `NO_COLOR` to any non-empty value to turn all colors off. To change single colors, set `CLAUDE_STATUSLINE_COLORS` to `key=code` pairs joined by `:`. Keys you leave out keep their default.

Put either variable in the `env` block of `~/.claude/settings.json`. Don't prefix it to `statusLine.command`, because the setup hook rewrites that command on update.

```json
{
  "env": {
    "CLAUDE_STATUSLINE_COLORS": "arrow=32:git=34"
  }
}
```

| Key | Default | Covers |
|-----|---------|--------|
| `arrow` | `1;32` | `➜` |
| `dir` | `0;36` | directory name |
| `git` | `1;34` | `git:(` and `)` |
| `branch` | `0;31` | branch name |
| `dirty` | `0;33` | `✗` |
| `sep` | `2` | `│` between segments |
| `model` | `2` | model name |
| `ctx` | `2` | `ctx N%` below the warn line |
| `ctx_warn` | `0;35` | `ctx N%` above the warn line: 70% of the autocompact window, or 300k input tokens, whichever comes first |
| `cache` | `2` | `cache Nm` and `cache cold` |
| `cache_warn` | `0;33` | `cache Nm` at 5m or less |
| `limits` | `2` | usage pair and reset time |

### Codes

A code is a list of SGR numbers joined by `;`. So `1;32` is bold green.

| Code | Effect |
|------|--------|
| `0` | plain |
| `1` | bold; many terminals show it as the bright color |
| `2` | dim |
| `3` | italic |
| `4` | underline |
| `30`–`37` | black, red, green, yellow, blue, magenta, cyan, white |
| `90`–`97` | the bright versions of those colors |
| `38;5;N` | one of 256 colors, N from 0 to 255 |

- An empty code (`arrow=`) prints the segment plain.
- The branch sits inside the `git` color. Start its code with `0;` to drop the bold it would inherit.
- A pair with an unknown key, or a code with characters other than digits and `;`, is ignored.

### Examples

| Look | Value |
|------|-------|
| No bold | `"CLAUDE_STATUSLINE_COLORS": "arrow=32:git=34"` |
| All dim, warnings still in color | `"CLAUDE_STATUSLINE_COLORS": "arrow=2:dir=2:git=2:branch=2:dirty=2"` |
| No color | `"NO_COLOR": "1"` |
