#!/usr/bin/env python3
"""The agterm sidebar panel: an inbox of pushed branches above the usage of every Claude account and Codex.

  limits-panel.py collect   merge the usage sources into limits.js (agterm runs it on every status event)
  limits-panel.py setup     create the data folder, add the hook and keymap lines, collect once, open the panel

inbox.py fills the inbox. This file owns the limits and the setup of both.

Sources:
  <data>/claude-<label>.json   written by the statusline plugin, one file per Claude config dir
  <codex home>/sessions/       the newest rollout's last token_count record
"""

# agterm hooks may run macOS's system Python 3.9, which needs this for `dict | None` hints
from __future__ import annotations

import json
import os
import re
import shutil
import sys
import time
from datetime import datetime
from pathlib import Path

import inbox
from inbox import agtermctl, data_dir, write_atomic

WEEK_MINUTES = 7 * 24 * 60
FIVE_HOUR_MINUTES = 5 * 60
# A Codex log can hold thousands of records; only the tail matters.
TAIL_BYTES = 256 * 1024
# The newest log with a record wins; give up after this many logs so a hook run stays fast.
MAX_CODEX_LOGS = 40
PAGE_NAME = "limits.html"
DATA_NAME = "limits.js"


def conf_path(name: str) -> Path:
    config = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    return Path(config) / "agterm" / name


def codex_home() -> Path:
    return Path(os.environ.get("CODEX_HOME") or str(Path.home() / ".codex"))


def window(raw) -> dict | None:
    """A {pct, resets_at} pair, or None when the window is missing or malformed."""
    if not isinstance(raw, dict):
        return None
    pct = raw.get("used_percentage", raw.get("used_percent"))
    resets = raw.get("resets_at")
    if not isinstance(pct, (int, float)) or not isinstance(resets, (int, float)):
        return None
    return {"pct": float(pct), "resets_at": int(resets)}


def claude_rows(folder: Path) -> list[dict]:
    rows = []
    for path in sorted(folder.glob("claude-*.json")):
        try:
            raw = json.loads(path.read_text())
        except (OSError, ValueError):
            continue
        if not isinstance(raw, dict):
            continue
        week, five = window(raw.get("seven_day")), window(raw.get("five_hour"))
        if not week and not five:
            continue
        label = raw.get("label") if isinstance(raw.get("label"), str) else path.stem.removeprefix("claude-")
        updated = raw.get("updated_at") if isinstance(raw.get("updated_at"), (int, float)) else int(path.stat().st_mtime)
        rows.append({"label": label, "week": week, "five": five, "updated_at": int(updated)})
    return rows


def codex_logs(sessions: Path):
    """Rollout logs, newest day folder first, newest file first within a day."""
    def subdirs(path: Path) -> list[Path]:
        try:
            return sorted((p for p in path.iterdir() if p.is_dir() and p.name.isdigit()), reverse=True)
        except OSError:
            return []

    for year in subdirs(sessions):
        for month in subdirs(year):
            for day in subdirs(month):
                try:
                    logs = [p for p in day.glob("rollout-*.jsonl") if p.is_file()]
                except OSError:
                    continue
                yield from sorted(logs, key=lambda p: p.stat().st_mtime, reverse=True)


def last_rate_limits(log: Path) -> tuple[dict, int] | None:
    """The last rate_limits object in a log and when it was written, or None."""
    try:
        with log.open("rb") as f:
            f.seek(0, os.SEEK_END)
            f.seek(max(0, f.tell() - TAIL_BYTES))
            lines = f.read().decode("utf-8", "replace").splitlines()
    except OSError:
        return None
    for line in reversed(lines):
        if '"rate_limits"' not in line:
            continue
        try:
            record = json.loads(line)
        except ValueError:
            continue
        limits = (record.get("payload") or {}).get("rate_limits") if isinstance(record, dict) else None
        if not isinstance(limits, dict):
            continue
        try:
            stamp = int(datetime.fromisoformat(record["timestamp"].replace("Z", "+00:00")).timestamp())
        except (KeyError, TypeError, ValueError, AttributeError):
            stamp = int(log.stat().st_mtime)
        return limits, stamp
    return None


def codex_row(home: Path) -> dict | None:
    for count, log in enumerate(codex_logs(home / "sessions")):
        if count >= MAX_CODEX_LOGS:
            return None
        found = last_rate_limits(log)
        if not found:
            continue
        limits, stamp = found
        # primary/secondary differ by plan; the window length says which is which
        by_length = {}
        for key in ("primary", "secondary"):
            raw = limits.get(key)
            if isinstance(raw, dict) and raw.get("window_minutes") in (WEEK_MINUTES, FIVE_HOUR_MINUTES):
                by_length[raw["window_minutes"]] = window(raw)
        week, five = by_length.get(WEEK_MINUTES), by_length.get(FIVE_HOUR_MINUTES)
        if not week and not five:
            return None
        return {"label": "codex", "week": week, "five": five, "updated_at": stamp}
    return None


def collect() -> list[dict]:
    """Write limits.js from every source found; returns the rows. Never raises on a missing source."""
    folder = data_dir()
    if not folder.is_dir():
        return []
    rows = claude_rows(folder)
    codex = codex_row(codex_home())
    if codex:
        rows.append(codex)
    data = {"updated_at": int(time.time()), "rows": rows}
    write_atomic(folder / DATA_NAME, f"window.LIMITS = {json.dumps(data)};\n")
    return rows


def hook_script(name: str = "limits-panel.py") -> Path:
    """The path the hook and keymap lines run: the marketplace copy when one exists, else the one beside this file.

    Claude Code keeps a marketplace checkout whose path survives version bumps. Codex has only the
    versioned cache, so there the lines name this version and rerunning setup moves them to the new one.
    """
    here = Path(__file__).resolve()
    parts = here.parts
    if "cache" in parts:
        i = len(parts) - 1 - parts[::-1].index("cache")
        # .../plugins/cache/<marketplace>/<plugin>/<version>/scripts/limits-panel.py
        if len(parts) - i == 6:
            marketplace, plugin = parts[i + 1], parts[i + 2]
            stable = Path(*parts[:i], "marketplaces", marketplace, "plugins", plugin, "scripts", name)
            if stable.is_file():
                return stable
    return here.with_name(name)


def shell_path(script: Path) -> str:
    """The script as a word of a conf line, from `~` where possible: people share these files between machines."""
    home = Path.home().resolve()
    if home in script.parents:
        short = script.relative_to(home).as_posix()
        # the shell expands ~ only outside quotes, so a path that needs them stays absolute
        if re.fullmatch(r"[\w./@+-]+", short, re.ASCII):
            return f"~/{short}"
    return f'"{script}"'


HOOK_COMMENT ="# Refresh the limits sidebar panel after each agent turn."
# event, script, arguments, comment
HOOKS = (
    ("status", "limits-panel.py", "collect", HOOK_COMMENT),
    ("status", "inbox.py", "refresh", "# Update the branches in the sidebar inbox after each agent turn."),
    ("app.launched", "inbox.py", "refresh --now", "# Pick up the sidebar inbox where it was before agterm quit."),
)
DONE_COMMAND = 'command "Inbox Done"'
DONE_COMMENT = "# The check mark in the sidebar inbox runs this."


def with_line(text: str, wanted: str, comment: str, stale) -> str:
    """The conf text holding `wanted` once under its comment. Lines for which `stale` is true are replaced."""
    lines = text.splitlines()
    if wanted in lines:
        return text
    kept = [line for line in lines if line != comment and not stale(line)]
    while kept and not kept[-1].strip():
        kept.pop()
    head = "\n".join(kept) + "\n\n" if kept else ""
    return f"{head}{comment}\n{wanted}\n"


def write_conf(conf: Path, text: str) -> None:
    # a conf that is a link into a shared folder stays one, and keeps its mode
    conf = conf.resolve()
    conf.parent.mkdir(parents=True, exist_ok=True)
    mode = conf.stat().st_mode & 0o777 if conf.exists() else 0o644
    write_atomic(conf, text)
    conf.chmod(mode)


def add_hook_lines(conf: Path) -> bool:
    """Make hooks.conf hold each of the panel's lines once; returns True when the file changed.

    A line naming another path (an older version, a moved checkout) is replaced.
    """
    old = conf.read_text() if conf.exists() else ""
    new = old
    for event, name, args, comment in HOOKS:
        def stale(line: str, event: str = event, name: str = name) -> bool:
            return line.split()[:2] == ["on", event] and f"/{name}" in line
        new = with_line(new, f"on {event} python3 {shell_path(hook_script(name))} {args}", comment, stale)
    if new == old:
        return False
    write_conf(conf, new)
    return True


def keymap_errors(text: str) -> str:
    """What `agtermctl keymap check` says against a keymap file with this text; empty when it is fine."""
    trial = data_dir() / "keymap-check.conf"
    trial.write_text(text)
    # the check reads only the file, so it takes no socket
    res = agtermctl("keymap", "check", str(trial), socket=False)
    trial.unlink()
    return (res.stderr or res.stdout).strip() or "keymap check failed" if res and res.returncode != 0 else ""


def add_done_command(conf: Path) -> str:
    """Make keymap.conf hold the command the page runs; returns what to tell the user, if anything."""
    old = conf.read_text() if conf.exists() else ""
    new = with_line(old, f"{DONE_COMMAND} python3 {shell_path(hook_script('inbox.py'))} done", DONE_COMMENT,
                    lambda line: line.startswith(DONE_COMMAND))
    if new == old:
        return ""
    errors = keymap_errors(new)
    # an error the user's own lines already had must not block this one
    if errors and not keymap_errors(old):
        return f"left {conf} alone, so the inbox's check mark won't work: {errors}"
    write_conf(conf, new)
    agtermctl("keymap", "reload")
    return f"added the Inbox Done command to {conf}"


def panel_height(rows: int) -> int:
    # five inbox rows of 22pt, the header, the limits heading and padding take 180pt; each limit row 20pt
    return 180 + 20 * rows


def setup() -> int:
    folder = data_dir()
    inbox.inbox_dir().mkdir(parents=True, exist_ok=True)
    page = Path(__file__).resolve().parent.parent / "assets" / "limits-panel.html"
    shutil.copyfile(page, folder / PAGE_NAME)

    if add_hook_lines(conf_path("hooks.conf")):
        print(f"added the hook lines to {conf_path('hooks.conf')}")
        agtermctl("hooks", "reload")
    said = add_done_command(conf_path("keymap.conf"))
    if said:
        print(said)

    with inbox.store_lock():
        inbox.write_page_data()
    rows = collect()
    labels = ", ".join(r["label"] for r in rows) or "none yet"
    print(f"rows: {labels}")
    if not shutil.which("gh"):
        print("gh not found: the inbox can't read CI states without it")

    done = agtermctl("sidebar", "panel", "open", "--html", str(folder / PAGE_NAME), "--cwd", str(folder),
                     "--js", "--height", str(panel_height(len(rows))), "--all-windows")
    if done is None:
        print("agtermctl not found: the panel was not opened")
        return 1
    if done.returncode != 0:
        print(f"agtermctl: {(done.stderr or done.stdout).strip()}")
        return 1
    print("opened the panel in every open window")
    return 0


def main(argv: list[str]) -> int:
    if argv[1:] == ["collect"]:
        try:
            collect()
        except Exception as exc:  # a failing hook banners in agterm; a missing number is not worth that
            print(f"limits-panel collect: {exc}", file=sys.stderr)
        return 0
    if argv[1:] == ["setup"]:
        return setup()
    print(__doc__.strip(), file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
