#!/usr/bin/env python3
"""Weekly and 5-hour usage for every Claude account and Codex, shown in an agterm sidebar panel.

  limits-panel.py collect   merge the sources into limits.js (agterm runs it on every status event)
  limits-panel.py setup     create the data folder, add the hook line, collect once, open the panel

Sources:
  <data>/claude-<label>.json   written by the statusline plugin, one file per Claude config dir
  <codex home>/sessions/       the newest rollout's last token_count record
"""

# agterm hooks may run macOS's system Python 3.9, which needs this for `dict | None` hints
from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
from datetime import datetime
from pathlib import Path

WEEK_MINUTES = 7 * 24 * 60
FIVE_HOUR_MINUTES = 5 * 60
# A Codex log can hold thousands of records; only the tail matters.
TAIL_BYTES = 256 * 1024
# The newest log with a record wins; give up after this many logs so a hook run stays fast.
MAX_CODEX_LOGS = 40
PAGE_NAME = "limits.html"
DATA_NAME = "limits.js"


def data_dir() -> Path:
    state = os.environ.get("XDG_STATE_HOME") or str(Path.home() / ".local" / "state")
    return Path(state) / "claude-dlc" / "limits-panel"


def hooks_conf() -> Path:
    config = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    return Path(config) / "agterm" / "hooks.conf"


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


def write_atomic(path: Path, text: str) -> None:
    fd, tmp = tempfile.mkstemp(dir=path.parent, prefix=f".{path.name}.")
    try:
        with os.fdopen(fd, "w") as f:
            f.write(text)
        os.replace(tmp, path)
    except BaseException:
        Path(tmp).unlink(missing_ok=True)
        raise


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


def hook_script() -> Path:
    """The path the hook line runs: the marketplace copy when one exists, else this file.

    Claude Code keeps a marketplace checkout whose path survives version bumps. Codex has only the
    versioned cache, so there the line names this file and rerunning setup moves it to the new version.
    """
    here = Path(__file__).resolve()
    parts = here.parts
    if "cache" in parts:
        i = len(parts) - 1 - parts[::-1].index("cache")
        # .../plugins/cache/<marketplace>/<plugin>/<version>/scripts/limits-panel.py
        if len(parts) - i == 6:
            marketplace, plugin = parts[i + 1], parts[i + 2]
            stable = Path(*parts[:i], "marketplaces", marketplace, "plugins", plugin, "scripts", here.name)
            if stable.is_file():
                return stable
    return here


def agtermctl(*args: str) -> subprocess.CompletedProcess | None:
    binary = os.environ.get("AGTERMCTL") or shutil.which("agtermctl")
    if not binary:
        return None
    cmd = [binary, *args]
    if os.environ.get("AGTERM_SOCKET"):
        cmd += ["--socket", os.environ["AGTERM_SOCKET"]]
    try:
        return subprocess.run(cmd, capture_output=True, text=True, timeout=15)
    except (OSError, subprocess.TimeoutExpired):
        return None


HOOK_COMMENT = "# Refresh the limits sidebar panel after each agent turn."


def add_hook_line(conf: Path, script: Path) -> bool:
    """Make hooks.conf hold one status line for this script; returns True when the file changed.

    A limits line naming another path (an older version, a moved checkout) is replaced.
    """
    wanted = f'on status python3 "{script}" collect'
    lines = conf.read_text().splitlines() if conf.exists() else []
    if wanted in lines:
        return False
    kept = [line for line in lines
            if line != HOOK_COMMENT and not (line.split()[:2] == ["on", "status"] and "limits-panel.py" in line)]
    while kept and not kept[-1].strip():
        kept.pop()
    conf.parent.mkdir(parents=True, exist_ok=True)
    head = "\n".join(kept) + "\n\n" if kept else ""
    write_atomic(conf, f"{head}{HOOK_COMMENT}\n{wanted}\n")
    return True


def panel_height(rows: int) -> int:
    # the header, the "Needs you" block and padding take 94pt; each limit row 20pt
    return 94 + 20 * rows


def setup() -> int:
    folder = data_dir()
    folder.mkdir(parents=True, exist_ok=True)
    page = Path(__file__).resolve().parent.parent / "assets" / "limits-panel.html"
    shutil.copyfile(page, folder / PAGE_NAME)

    if add_hook_line(hooks_conf(), hook_script()):
        print(f"added the status hook to {hooks_conf()}")
        agtermctl("hooks", "reload")

    rows = collect()
    labels = ", ".join(r["label"] for r in rows) or "none yet"
    print(f"rows: {labels}")

    done = agtermctl("sidebar", "panel", "open", "--html", str(folder / PAGE_NAME), "--cwd", str(folder),
                     "--js", "--height", str(panel_height(len(rows))), "--all-windows")
    if done is None:
        print("agtermctl not found: the panel was not opened")
        return 1
    if done.returncode != 0:
        print(f"agtermctl: {(done.stderr or done.stdout).strip()}")
        return 1
    print("opened the limits panel in every open window")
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
