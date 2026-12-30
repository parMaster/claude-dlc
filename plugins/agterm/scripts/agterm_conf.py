"""Editing agterm's hooks.conf and keymap.conf, shared by the setups of the sidebar panel and the task list."""

# agterm may run macOS's system Python 3.9, which needs this for `list | None` hints
from __future__ import annotations

import os
import re
import tempfile
from pathlib import Path

from inbox import agtermctl, write_atomic


def conf_path(name: str) -> Path:
    config = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    return Path(config) / "agterm" / name


def stable_script(here: Path, name: str) -> Path:
    """The path the conf lines run: the marketplace copy when one exists, else the one beside `here`.

    Claude Code keeps a marketplace checkout whose path survives version bumps. Codex has only the
    versioned cache, so there the lines name this version and rerunning setup moves them to the new one.
    """
    parts = here.parts
    if "cache" in parts:
        i = len(parts) - 1 - parts[::-1].index("cache")
        # .../plugins/cache/<marketplace>/<plugin>/<version>/scripts/<script>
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


def read_conf(conf: Path) -> str:
    return conf.read_text() if conf.exists() else ""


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


def add_hooks(conf: Path, hooks) -> bool:
    """Make hooks.conf hold each hook once; returns True when the file changed.

    A hook is (event, script path, arguments, comment). A line naming another path of the same script
    (an older version, a moved checkout) is replaced.
    """
    old = read_conf(conf)
    new = old
    for event, script, args, comment in hooks:
        def stale(line: str, event: str = event, name: str = script.name) -> bool:
            return line.split()[:2] == ["on", event] and f"/{name}" in line
        new = with_line(new, f"on {event} python3 {shell_path(script)} {args}", comment, stale)
    if new == old:
        return False
    write_conf(conf, new)
    return True


def keymap_errors(text: str) -> str:
    """What `agtermctl keymap check` says against a keymap file with this text; empty when it is fine."""
    with tempfile.TemporaryDirectory() as folder:
        trial = Path(folder) / "keymap-check.conf"
        trial.write_text(text)
        # the check reads only the file, so it takes no socket
        res = agtermctl("keymap", "check", str(trial), socket=False)
    return (res.stderr or res.stdout).strip() or "keymap check failed" if res and res.returncode != 0 else ""


def write_keymap(conf: Path, text: str) -> None:
    write_conf(conf, text)
    agtermctl("keymap", "reload")
