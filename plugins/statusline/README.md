# statusline

Custom Claude Code status line (robbyrussell-style). Install and setup are in the [root README](../../README.md#statusline).

## Colors

Set `CLAUDE_STATUSLINE_NO_COLOR` to any non-empty value to turn all colors off. Plain `NO_COLOR` is ignored, because strict-bash sets it for every session. To change single colors, set `CLAUDE_STATUSLINE_COLORS` to `key=code` pairs joined by `:`. Keys you leave out keep their default.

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
| `ctx` | `2` | `ctx N%` at 30% or below |
| `ctx_warn` | `0;35` | `ctx N%` above 30% |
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
| No color | `"CLAUDE_STATUSLINE_NO_COLOR": "1"` |
