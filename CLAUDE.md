# CLAUDE.md

This file provides guidance to Claude Code when working with this repository.

## Repository Purpose

Personal Claude Code plugins and skills — hooks, skills, and commands organized as a marketplace of independent plugins.

Inspired by [cc-thingz](https://github.com/umputun/cc-thingz) (MIT licensed, Umputun). The philosophy here is intentionally lighter: skills are right-sized for actual daily use rather than maximum capability. When adapting from cc-thingz, strip out phases or complexity that aren't needed.

## Installing on a New Machine

Add the marketplace and install individual plugins:

```
/plugin marketplace add parmaster/claude-dlc
/plugin install <plugin-name>@parmaster-claude-dlc
```

## Key Rules

- **README.md must be kept up to date** — whenever a plugin or skill is added or changed, update README.md with what it does and how to use it.
- This is a personal project. Content is MIT-licensed.
- **No personal configuration** — no hardcoded paths, editor preferences, or machine-specific settings. Use environment variables (e.g., `$EDITOR`) for user-specific values.
- **Self-contained documentation** — all docs must refer only to what exists in this repository.

## Structure

- `.claude-plugin/marketplace.json` — marketplace catalog listing all available plugins
- `plugins/` — each subdirectory is an independent plugin:
  - Each plugin has `.claude-plugin/plugin.json` with name, description, version, author
  - Standard subdirs (use only what's needed): `skills/`, `commands/`, `hooks/`, `scripts/`, `references/`, `agents/`
  - `agents/<name>.md` defines a custom subagent (frontmatter: `name`, `description`, `tools`). Use this — not a prompt-only "don't touch files" instruction inside a skill — whenever a spawned agent must actually be prevented from writing/editing/deleting: the `tools:` list is enforced at the tool-permission layer, so Write/Edit/NotebookEdit simply aren't callable if omitted from it.
- `taskhub/` — a Go program with its own `go.mod`: TaskHub, the task list that `/agterm:tasks` opens. Nothing outside the folder imports from it, and it reads no plugin files at run time. The plugin calls its commands by name and updates separately, so a command name never goes away. Its release tags hold the folder's name, like `taskhub/v0.1.0`.
- `CHANGELOG.md` — version history, one section per plugin or `taskhub` version bump

## Enforcement: Harness Before Prose

Before writing a behavioral rule into `plugins/global-rules/CLAUDE.md`, check
whether the harness can enforce it instead: `permissions.deny`/`ask` for a tool
or command, a `disable*` key in settings.json, a PreToolUse hook, or an
`agents/<name>.md` `tools:` list. Prose in that file is loaded into every
context of every session on every machine and still depends on the model
choosing to follow it; a settings-level block costs nothing per turn and can't
be reasoned around. Prose is the fallback for what no mechanism covers —
judgment, style, workflow order — not the default.

This applies to rules the user proposes, too. Reviewing the wording of a
proposed rule is not the same as checking whether it should be a rule at all;
do the second one first, and say so if a mechanism exists.

When a mechanism turns up for something already written as prose, replace the
prose — don't keep both. A settings default that should reach new machines goes
in `plugins/global-rules/scripts/setup.sh`, which edits `~/.claude/settings.json`
idempotently and never clobbers a value the user already set.

## Conventions

- Hook scripts use `${CLAUDE_PLUGIN_ROOT}` for path resolution — plugin files are copied to a cache on install, so absolute/relative paths fail.
- **Versioning** — each plugin has its own `version` in `plugins/<name>/.claude-plugin/plugin.json`. Use semver: patch for fixes, minor for new components, major for breaking changes. Bump on *any* change to bundled content (skills, scripts, references, hooks) — not just plugin.json.
- **Changelog** — when bumping a version, update `CHANGELOG.md` in the same commit. Heading format: `## plugin-name X.Y.Z - YYYY-MM-DD`.
- **Version bump is part of the change** — NEVER make a content change to a plugin without bumping its version and updating `CHANGELOG.md` in the same commit. Do not leave version bumps for a follow-up commit.
- **Cross-references** — within the same plugin: `/skill-name`. Across plugins: `/plugin-name:skill-name`.
- **Skill files** — `plugins/<plugin>/skills/<skill-name>/SKILL.md` with YAML frontmatter (`name`, `description`, `allowed-tools`).

## Adapting from cc-thingz

The sibling repo `../cc-thingz` (MIT, Umputun) is the upstream reference. When pulling something from there:
1. Read the original skill/hook fully first
2. Strip phases or sub-flows that won't be used
3. Remove custom-rules injection unless actually needed
4. Keep `description:` in SKILL.md frontmatter accurate — Claude uses it for intent matching

## Local Development

- Test a plugin locally: `claude --plugin-dir plugins/<name>`
- Run `bash tests/run.sh` before committing — CI runs the same script. Hook and script changes need cases there.
- After a change in `taskhub/`, run `make test` in that folder. It runs the Go tests and the linter; CI runs the tests.
- Try a change to TaskHub with `make try` there, never with `make install`: the test build has its own store, so it can't upgrade or break the TaskHub in daily use.
- Reload without restarting: `/reload-plugins`
- Installed plugins come from GitHub, not this checkout: a change reaches `/plugin marketplace update` only after it is pushed. Push before telling the user to update or reload.
- Skills appear in `/` autocomplete the same as `commands/*.md` files — `commands/` is legacy-only now; use `skills/<name>/SKILL.md` for anything new. Both share one frontmatter schema (`description`, `argument-hint`, `disable-model-invocation`, `user-invocable`, `allowed-tools`, ...) and the same `$ARGUMENTS`/`$0`/`$name` argument substitution.

## Known Claude Code Limitations

- PreToolUse hook denials render as "blocking error" in TUI — cosmetic issue, not fixable from the plugin side.
