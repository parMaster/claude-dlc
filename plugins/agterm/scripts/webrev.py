#!/usr/bin/env python3
"""Review a markdown or text file in an agterm HTML overlay and print the annotations.

Usage:
    webrev.py review [FILE] [--pane left|right] [--output PATH] [--title T] [--size N | --fit] [--notes CARDS]
                                                                open the page, wait, print annotations;
                                                                no FILE opens the newest plan
    webrev.py wait PAGE_ID [--pane left|right] [--output PATH]  wait again on a page a killed waiter left open
    webrev.py result PAGE_ID                                    read the outcome of an earlier page
    webrev.py reply OUT                                         write Claude's replies from the exchange before
                                                                the latest prompt, for /agterm:annotate
    webrev.py record-transcript                                 UserPromptSubmit hook: save the transcript path
    webrev.py render FILE OUT [--previous OLD] [--notes CARDS]  write the page without opening it

A review marks what changed since the last review of the same file. Exit codes: 0 submitted (stdout holds
annotations, empty when none, or a JSON object with --notes), 2 dismissed, 1 error or pending.
"""

# lets macOS's own python3 (3.9) import this file: it cannot evaluate "str | None"
from __future__ import annotations

import argparse
import difflib
import hashlib
import html
import json
import math
import os
import re
import signal
import subprocess
import sys
import tempfile
import time
import uuid
from dataclasses import asdict, dataclass, field
from datetime import datetime
from pathlib import Path
from typing import NoReturn

ASSETS = Path(__file__).resolve().parent.parent / "assets"
MARKDOWN_IT = ASSETS / "markdown-it-14.1.0.min.js"
HIGHLIGHT = ASSETS / "highlight-11.11.1.min.js"
SHARED_CSS = ASSETS / "shared.css"
SHARED_JS = ASSETS / "shared.js"
TEMPLATE = ASSETS / "page.html"
MARKDOWN_EXT = {".md", ".markdown", ".mdx"}
STYLES = ("", "terminal")
POLL_SECONDS = 1.0
# short-draft geometry in points (--fit), measured at agterm's default HTML zoom of 1.0 and rounded up to fit both
# looks: plain text is hard-wrapped at 80 columns, markdown wraps to the window, so its width follows its longest line
FIT_TEXT_COLUMNS = 80
FIT_MIN_COLUMNS = 60
FIT_MAX_COLUMNS = 100
FIT_BASE_WIDTH = 170
FIT_COLUMN_WIDTH = 8.4
FIT_BASE_HEIGHT = 113
FIT_ROW_HEIGHT = 18.9
# cards the agent pins to lines with --notes; the schema and result follow upstream webrev's annotate-document recipe
NOTE_KINDS = ("question", "remark", "change")
NOTE_KEYS = {"kind", "text", "lines", "options", "multi"}
NOTE_LINES = re.compile(r"(\d+)(?:-(\d+))?")


@dataclass
class AgentNote:
    id: str
    kind: str
    text: str
    # [first, last] source line, [] for a file-level card
    lines: list[int]
    options: list[dict] = field(default_factory=list)
    multi: bool = False


@dataclass
class PageData:
    path: str
    kind: str
    source: str
    nonce: str
    title: str = ""
    style: str = ""
    background: str = ""
    foreground: str = ""
    # lines changed since the last review of this file, numbered in the new file: [first, last] ranges, and
    # the line that follows each deletion (one past the end for a deletion at the end)
    changed: list[list[int]] = field(default_factory=list)
    deleted: list[int] = field(default_factory=list)
    agent_notes: list[AgentNote] = field(default_factory=list)


@dataclass
class ReviewOptions:
    pane: str | None = None
    output: Path | None = None
    title: str = ""
    # percent of the session for a floating panel, None to fill the session
    size: int | None = None
    fit: bool = False
    notes: Path | None = None


def display_path(path: Path) -> str:
    """Return the path as annotations name it: relative to cwd when inside it, absolute otherwise."""
    absolute = path.resolve()
    try:
        return str(absolute.relative_to(Path.cwd().resolve()))
    except ValueError:
        return str(absolute)


def page_style() -> str:
    """Return the page look from WEBREV_STYLE: empty for the default, "terminal" for the flat revdiff-like one."""
    style = os.environ.get("WEBREV_STYLE", "")
    if style not in STYLES:
        raise ValueError(f"WEBREV_STYLE={style!r} is not supported, use terminal or leave it unset")
    return style


def page_color(name: str) -> str:
    """Return a #rrggbb color from the environment, or "" to keep the theme's."""
    value = os.environ.get(name, "")
    if value and not (len(value) == 7 and value[0] == "#" and all(c in "0123456789abcdefABCDEF" for c in value[1:])):
        raise ValueError(f"{name}={value!r} is not a #rrggbb color")
    return value


def build_page(data: PageData) -> str:
    """Return the self-contained review page for one document."""
    return fill_template(TEMPLATE, data.title or Path(data.path).name, data.style, asdict(data))


def fill_template(template: Path, title: str, style: str, data: dict) -> str:
    """Return template with the libraries, the shared assets and data inlined."""
    libs = {}
    for name, path in (("MARKDOWN_IT", MARKDOWN_IT), ("HIGHLIGHT", HIGHLIGHT), ("SHARED_CSS", SHARED_CSS), ("SHARED_JS", SHARED_JS)):
        libs[name] = path.read_text(encoding="utf-8")
        for closing in ("</script", "</style"):
            if closing in libs[name].lower():
                raise ValueError(f"{path} contains {closing} and cannot be inlined")
    payload = json.dumps(data)
    # json escapes nothing that ends a script element, so "<" is encoded to keep "</script>" in a document inert
    payload = payload.replace("<", "\\u003c")
    page = template.read_text(encoding="utf-8")
    page = page.replace("__WEBREV_TITLE__", html.escape(title))
    page = page.replace("__WEBREV_STYLE__", html.escape(style))
    for name, lib in libs.items():
        page = page.replace(f"/*__WEBREV_{name}__*/", lib)
    # the document goes in last, so placeholder text inside it is never substituted
    return page.replace("__WEBREV_DATA__", payload)


def doc_kind(file: Path) -> str:
    return "markdown" if file.suffix.lower() in MARKDOWN_EXT else "text"


def changes(old: str, new: str) -> tuple[list[list[int]], list[int]]:
    """Return the lines of new that differ from old: changed [first, last] ranges, and deletion points."""
    a, b = old.split("\n"), new.split("\n")
    changed: list[list[int]] = []
    deleted: list[int] = []
    for tag, _, _, j1, j2 in difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes():
        if tag in ("replace", "insert"):
            changed.append([j1 + 1, j2])
        elif tag == "delete":
            deleted.append(j1 + 1)
    return changed, deleted


def snapshot_path(file: Path) -> Path:
    """Return where the last reviewed copy of file is kept, keyed by its absolute path."""
    folder = workdir() / "snapshots"
    folder.mkdir(exist_ok=True)
    return folder / (hashlib.sha256(str(file.resolve()).encode()).hexdigest()[:16] + ".txt")


def parse_note(nid: str, item: object, count: int) -> AgentNote:
    """Validate one cards-file item against a document of count lines; errors are ValueError naming nid."""
    def bad(msg: str) -> ValueError:
        return ValueError(f"{nid}: {msg}")
    if not isinstance(item, dict):
        raise bad("must be an object")
    if extra := sorted(set(item) - NOTE_KEYS):
        raise bad(f"unknown key {extra[0]}")
    for key in ("kind", "text", "lines"):
        if key not in item:
            raise bad(f"missing {key}")
    kind, text, lines = item["kind"], item["text"], item["lines"]
    if kind not in NOTE_KINDS:
        raise bad("kind must be question, remark or change")
    if not isinstance(text, str) or not text.strip():
        raise bad("text must be a non-blank string")
    span: list[int] = []
    if lines is not None:
        m = NOTE_LINES.fullmatch(lines) if isinstance(lines, str) else None
        if not m:
            raise bad('lines must be "N", "N-M" or null')
        first, last = int(m.group(1)), int(m.group(2) or m.group(1))
        if not 1 <= first <= last <= count:
            raise bad(f"lines {lines} is outside 1..{count}")
        span = [first, last]
    options: list[dict] = []
    if "options" in item:
        if kind != "question":
            raise bad("options need kind question")
        if not isinstance(item["options"], list) or not item["options"]:
            raise bad("options must be a non-empty array")
        for opt in item["options"]:
            if not isinstance(opt, dict):
                raise bad("each option must be an object")
            if extra := sorted(set(opt) - {"label", "description", "recommended"}):
                raise bad(f"unknown option key {extra[0]}")
            label, desc = opt.get("label"), opt.get("description", "")
            if not isinstance(label, str) or not label.strip():
                raise bad("option label must be a non-blank string")
            if not isinstance(desc, str):
                raise bad("option description must be a string")
            if any(o["label"] == label for o in options):
                raise bad(f"duplicate option label {label}")
            rec = opt.get("recommended", False)
            if not isinstance(rec, bool):
                raise bad("option recommended must be true or false")
            if rec and any(o.get("recommended") for o in options):
                raise bad("only one option can be recommended")
            options.append({"label": label, "description": desc, **({"recommended": True} if rec else {})})
    multi = item.get("multi", False)
    if "multi" in item and not options:
        raise bad("multi needs options")
    if not isinstance(multi, bool):
        raise bad("multi must be true or false")
    return AgentNote(nid, kind, text, span, options, multi)


def load_notes(path: Path, source: str) -> list[AgentNote]:
    """Read and validate the agent's cards file for a document; ids follow the array order."""
    try:
        items = json.loads(path.read_text(encoding="utf-8"))
    except json.JSONDecodeError as e:
        raise ValueError(f"notes {path}: {e}") from e
    if not isinstance(items, list) or not items:
        raise ValueError(f"notes {path}: must be a non-empty JSON array")
    lines = fit_lines(source) if source else []
    try:
        cards = [parse_note(f"A{i + 1}", item, len(lines)) for i, item in enumerate(items)]
        # no block covers a blank line, so a card there floats to the top; that is a miscounted line far more
        # often than a choice, and moving it to the next block could pin it to the wrong paragraph
        for card in cards:
            if card.lines and not any(line.strip() for line in lines[card.lines[0] - 1:card.lines[1]]):
                raise ValueError(f"{card.id}: lines {span_label(card.lines)} are blank; pin the card to the text it is about")
        return cards
    except ValueError as e:
        raise ValueError(f"notes {path}: {e}") from e


def span_label(span: list[int]) -> str:
    return str(span[0]) if span[0] == span[1] else f"{span[0]}-{span[1]}"


def render(file: Path, out: Path, title: str = "", previous: str | None = None, notes: Path | None = None) -> str:
    """Write the review page for file to out, marking what changed since previous; return the source shown."""
    source = file.read_text(encoding="utf-8")
    kind = doc_kind(file)
    data = PageData(display_path(file), kind, source, uuid.uuid4().hex, title, page_style(),
                    page_color("WEBREV_BACKGROUND"), page_color("WEBREV_FOREGROUND"))
    if notes:
        data.agent_notes = load_notes(notes, source)
    if previous is not None and previous != source:
        data.changed, data.deleted = changes(previous, source)
    out.write_text(build_page(data), encoding="utf-8")
    return source


def fit_lines(source: str) -> list[str]:
    text = source.replace("\r\n", "\n")
    return text.removesuffix("\n").split("\n")


def fit_columns(source: str, kind: str) -> int:
    """Return the text columns a short draft gets: 80 for plain text, its longest line within 60..100 for markdown."""
    if kind != "markdown":
        return FIT_TEXT_COLUMNS
    longest = max(len(line) for line in fit_lines(source))
    return min(FIT_MAX_COLUMNS, max(FIT_MIN_COLUMNS, longest))


def fit_rows(source: str, columns: int) -> int:
    """Count the rows a short draft renders at columns: one per line, a longer line wrapping onto more."""
    return sum(max(1, math.ceil(len(line) / columns)) for line in fit_lines(source))


def fit_size(source: str, kind: str) -> tuple[int, int]:
    """Return the overlay (width, height) in points for a short draft; agterm clamps each to 80% of the session."""
    cols = fit_columns(source, kind)
    width = math.ceil(FIT_BASE_WIDTH + FIT_COLUMN_WIDTH * cols)
    return width, math.ceil(FIT_BASE_HEIGHT + FIT_ROW_HEIGHT * fit_rows(source, cols))


def page_zoom(page_id: str) -> float:
    try:
        win = os.environ.get("AGTERM_WINDOW_ID")
        tree = json.loads(agtermctl("tree", "--json", *(["--window", win] if win else [])).stdout)
    except json.JSONDecodeError:
        return 1.0
    nodes = [tree]
    while nodes:
        node = nodes.pop()
        if isinstance(node, list):
            nodes.extend(node)
            continue
        if not isinstance(node, dict):
            continue
        for page in node.get("htmlOverlays") or []:
            if isinstance(page, dict) and page.get("id") == page_id and isinstance(page.get("zoom"), (int, float)):
                return float(page["zoom"])
        nodes.extend(node.values())
    return 1.0


def zoom_fit(page_id: str, session: str, width: int, height: int) -> None:
    """agterm exposes page zoom only after the page opens."""
    zoom = page_zoom(page_id)
    if zoom <= 0 or zoom == 1:
        return
    res = agtermctl("session", "overlay", "resize", "--size-percent", "95", "--width", str(math.ceil(width * zoom)),
                    "--height", str(math.ceil(height * zoom)), "--target", session)
    if res.returncode != 0:
        print(f"webrev: zoom resize failed: {(res.stderr or res.stdout).strip()}", file=sys.stderr)


def agtermctl(*args: str) -> subprocess.CompletedProcess[str]:
    """Run the agterm CLI; it never reads AGTERM_SOCKET, so a session on a custom socket is passed one."""
    cmd = [os.environ.get("AGTERMCTL") or "agtermctl", *args]
    if sock := os.environ.get("AGTERM_SOCKET"):
        cmd += ["--socket", sock]
    return subprocess.run(cmd, capture_output=True, text=True, check=False)


def read_outcome(page_id: str) -> tuple[str, str]:
    """Return (state, text): submitted with the annotations, dismissed, pending, or error with its message."""
    res = agtermctl("session", "overlay", "result", "--page", page_id)
    try:
        outcome = json.loads(res.stdout)
    except json.JSONDecodeError:
        return "error", (res.stderr or res.stdout).strip() or f"agtermctl exited {res.returncode}"
    state = outcome.get("outcome", "")
    if state not in ("submitted", "dismissed", "pending"):
        return "error", f"unexpected outcome: {res.stdout.strip()}"
    return state, outcome.get("value", "")


def exit_for(state: str, text: str) -> int:
    """Print an outcome the way the skill reads it and return its exit code."""
    if state == "submitted":
        sys.stdout.write(text)
        return 0
    print(f"webrev: {text or state}", file=sys.stderr)
    return 2 if state == "dismissed" else 1


def write_backup(path: Path, state: str, text: str) -> None:
    """Write an outcome to the backup file: annotations as-is, otherwise a "pending <id>" or "dismissed" line.

    Annotations always start with "## " or are empty, so the three forms cannot be mistaken for each other.
    """
    body = text if state == "submitted" else f"{state} {text}".strip() + "\n"
    tmp = path.with_name(path.name + ".tmp")
    tmp.write_text(body, encoding="utf-8")
    tmp.replace(path)


def wait_outcome(page_id: str, session: str, pane: str) -> tuple[str, str]:
    """keep both status writes on the same pane; agterm rejects another pane's reset."""
    target = ["--target", session]
    if pane in ("left", "right", "scratch"):
        target += ["--pane", pane]
    if pane_id := os.environ.get("AGTERM_PANE_ID"):
        target += ["--pane-id", pane_id]
    agtermctl("session", "status", "blocked", "--blink", *target)
    prev = signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    try:
        state, text = read_outcome(page_id)
        while state == "pending":
            time.sleep(POLL_SECONDS)
            state, text = read_outcome(page_id)
        return state, text
    finally:
        signal.signal(signal.SIGTERM, prev)
        # idle, not a saved snapshot: replaying one could claim another pane's block,
        # and an agent's own status hooks set its next state
        agtermctl("session", "status", "idle", *target)


def latest_plan() -> Path:
    """Return the newest plan by mtime, from docs/plans/ first, then docs/plans/completed/."""
    for folder in (Path("docs/plans"), Path("docs/plans/completed")):
        plans = [p for p in folder.glob("*.md") if p.is_file()]
        if plans:
            return max(plans, key=lambda p: p.stat().st_mtime)
    raise ValueError("no plans found in docs/plans/ or docs/plans/completed/")


def workdir() -> Path:
    path = Path(tempfile.gettempdir()) / "webrev"
    path.mkdir(exist_ok=True)
    return path


def await_page(page_id: str, session: str, pane: str, output: Path) -> tuple[str, str]:
    """Wait on an open page, keeping output current: "pending <id>" while waiting, the outcome once it is final."""
    write_backup(output, "pending", page_id)
    state, text = wait_outcome(page_id, session, pane)
    if state in ("submitted", "dismissed"):
        write_backup(output, state, "" if state == "dismissed" else text)
    return state, text


def tell_task_list(page_id: str, page_file: Path, name: str) -> None:
    """Show the review on its task, in a session that the task list started; nothing here may disturb the review."""
    if not os.environ.get("TASKHUB_START"):
        return
    about = json.dumps({"page": page_id, "file": str(page_file), "name": name})
    try:
        subprocess.run(["taskhub", "review"], input=about, capture_output=True, text=True, check=False, timeout=5)
    except (OSError, subprocess.SubprocessError):
        pass


def review(file: Path, opts: ReviewOptions) -> int:
    session = os.environ.get("AGTERM_SESSION_ID")
    if not session:
        print("webrev: AGTERM_SESSION_ID is not set; it names the agterm session to open the page in", file=sys.stderr)
        return 1
    page_file = workdir() / f"{uuid.uuid4().hex}.html"
    snapshot = snapshot_path(file)
    previous = snapshot.read_text(encoding="utf-8") if snapshot.is_file() else None
    shown = render(file, page_file, opts.title, previous, opts.notes)
    cmd = ["session", "overlay", "open", "--html", str(page_file), "--chromeless", "--js", "--target", session, "--json"]
    # agterm refuses --size-percent with --pane, a pane overlay is always full; it takes points only with a percent
    if opts.pane:
        cmd += ["--pane", opts.pane]
    elif opts.fit:
        width, height = fit_size(file.read_text(encoding="utf-8"), doc_kind(file))
        cmd += ["--size-percent", "95", "--width", str(width), "--height", str(height)]
    elif opts.size is not None:
        cmd += ["--size-percent", str(opts.size)]
    res = agtermctl(*cmd)
    if res.returncode != 0:
        print(f"webrev: overlay open failed: {(res.stderr or res.stdout).strip()}", file=sys.stderr)
        page_file.unlink(missing_ok=True)
        return 1
    page_id = json.loads(res.stdout)["result"]["pageID"]
    # the next review of this file marks what changed against the version the user sees now
    snapshot.write_text(shown, encoding="utf-8")
    # without --output the backup still exists, so a caller needs no separate call to make a directory for it
    output = opts.output or workdir() / f"{page_id}.result"
    print(f"webrev: page {page_id}\nwebrev: backup {output}", file=sys.stderr, flush=True)
    if opts.fit:
        zoom_fit(page_id, session, width, height)
    tell_task_list(page_id, page_file, opts.title or display_path(file))
    state, text = await_page(page_id, session, opts.pane or os.environ.get("AGTERM_PANE", ""), output)
    # the file backs theme reloads while the page is up, so a killed waiter or a failed read leaves it
    if state in ("submitted", "dismissed"):
        page_file.unlink(missing_ok=True)
    return exit_for(state, text)


def wait(page_id: str, pane: str | None, output: Path | None) -> int:
    """Wait on a page that is still open, after the waiter of its review was killed."""
    session = os.environ.get("AGTERM_SESSION_ID")
    if not session:
        print("webrev: AGTERM_SESSION_ID is not set; it names the agterm session the page is open in", file=sys.stderr)
        return 1
    output = output or workdir() / f"{page_id}.result"
    print(f"webrev: page {page_id}\nwebrev: backup {output}", file=sys.stderr, flush=True)
    return exit_for(*await_page(page_id, session, pane or os.environ.get("AGTERM_PANE", ""), output))


def result(page_id: str) -> int:
    return exit_for(*read_outcome(page_id))


# Claude's replies for /agterm:annotate, adapted from the annotate-claude-replies recipe in umputun/agterm
# (MIT, p4elkin). A UserPromptSubmit hook records the transcript path; `reply` reads the transcript.
MAX_REPLIES = 12
PROMPT_LIMIT = 4000
# records Claude Code puts on the user side that nobody typed: peer and task messages, local command output
INJECTED = re.compile(r"<(teammate-message|agent-message|task-notification|task-name"
                      r"|local-command-stdout|local-command-caveat)\b")
REMINDER = re.compile(r"<system-reminder>.*?</system-reminder>", re.DOTALL)


def transcript_record() -> Path:
    """Return the file holding this agterm pane's transcript path; a split session runs an agent per pane."""
    pane = os.environ.get("AGTERM_PANE_ID") or os.environ.get("AGTERM_PANE") or "left"
    folder = workdir() / "transcripts"
    folder.mkdir(exist_ok=True)
    return folder / f"{os.environ.get('AGTERM_SESSION_ID', '')}.{pane}.json".replace("/", "_")


def record_transcript(stdin: str) -> int:
    """UserPromptSubmit hook: save the transcript path. A failing hook shows an error in the session, so nothing fails."""
    if not os.environ.get("AGTERM_SESSION_ID"):
        return 0
    try:
        path = json.loads(stdin).get("transcript_path")
        if isinstance(path, str) and path:
            transcript_record().write_text(json.dumps({"transcript_path": path}), encoding="utf-8")
    except (ValueError, AttributeError, OSError):
        pass
    return 0


def prompt_text(record: dict) -> str:
    content = (record.get("message") or {}).get("content")
    if isinstance(content, str):
        raw = content
    elif isinstance(content, list):
        raw = "\n".join(b.get("text") or "" for b in content if isinstance(b, dict) and b.get("type") == "text")
    else:
        return ""
    return REMINDER.sub("", raw).strip()


def is_typed_prompt(record: dict) -> bool:
    """A turn the user typed, a slash command included; tool results and injected records are not.

    isMeta marks some injected records but not all, so the tags are checked too.
    """
    if record.get("type") != "user" or record.get("isSidechain") or record.get("isMeta"):
        return False
    content = (record.get("message") or {}).get("content")
    if isinstance(content, list) and any(isinstance(b, dict) and b.get("type") == "tool_result" for b in content):
        return False
    text = prompt_text(record)
    return bool(text) and not INJECTED.search(text[:PROMPT_LIMIT])


def previous_exchange(transcript: Path) -> tuple[tuple[str, str], list[tuple[str, str]]]:
    """Return the prompt before the latest typed one and Claude's replies to it, oldest first.

    The latest typed prompt is the one that asked to annotate, so the exchange to show is the one before it.
    Blocks of one reply share message.id; each reply is (text, timestamp).
    """
    groups: dict[str, list[str]] = {}
    stamps: dict[str, str] = {}
    order: list[str] = []
    prompts: list[tuple[str, str, int]] = []
    with transcript.open(encoding="utf-8", errors="replace") as handle:
        for line in handle:
            try:
                record = json.loads(line)
            except ValueError:
                continue
            if not isinstance(record, dict):
                continue
            if is_typed_prompt(record):
                prompts.append((prompt_text(record), record.get("timestamp") or "", len(order)))
                continue
            if record.get("type") != "assistant" or record.get("isSidechain"):
                continue
            message = record.get("message") or {}
            key = message.get("id")
            if not key:
                continue
            for block in message.get("content") or []:
                text = block.get("text") or "" if isinstance(block, dict) and block.get("type") == "text" else ""
                if not text.strip():
                    continue
                if key not in groups:
                    groups[key] = []
                    order.append(key)
                groups[key].append(text)
                stamps[key] = record.get("timestamp") or stamps.get(key, "")
    if len(prompts) < 2:
        return ("", ""), []
    # a local slash command such as /plugin is typed but gets no reply, so the exchange opens at the latest
    # earlier prompt that Claude answered
    end = prompts[-1][2]
    for text, stamp, start in reversed(prompts[:-1]):
        if start < end:
            picked = order[start:end][-MAX_REPLIES:]
            return (text, stamp), [("".join(groups[k]).strip(), stamps[k]) for k in picked]
    return ("", ""), []


def demote_headings(body: str) -> list[str]:
    """Push headings down one level so only section titles are h1; a # inside fenced code is not a heading."""
    out, fenced = [], False
    for line in body.splitlines():
        stripped = line.lstrip()
        if stripped.startswith(("```", "~~~")):
            fenced = not fenced
        elif not fenced and stripped.startswith("#"):
            hashes = len(stripped) - len(stripped.lstrip("#"))
            if 1 <= hashes <= 5 and stripped[hashes:hashes + 1] in (" ", ""):
                line = line.replace("#" * hashes, "#" * (hashes + 1), 1)
        out.append(line)
    return out


def clock(raw: str, fmt: str) -> str:
    try:
        return datetime.fromisoformat(raw.replace("Z", "+00:00")).astimezone().strftime(fmt)
    except ValueError:
        return "--:--"


def reply_markdown(opening: tuple[str, str], replies: list[tuple[str, str]]) -> str:
    """One section per reply under the prompt that opened the exchange, so the Contents list names them."""
    stamps = [stamp for _, stamp in replies] + [opening[1]]
    fmt = "%m-%d %H:%M" if len({s[:10] for s in stamps if s}) > 1 else "%H:%M"
    lines: list[str] = []
    sections = [(f"{clock(opening[1], fmt)} · what you asked", opening[0][:PROMPT_LIMIT])] if opening[0] else []
    for i, (text, stamp) in enumerate(replies):
        name = "the reply" if len(replies) == 1 else f"reply {i + 1}"
        sections.append((f"{clock(stamp, fmt)} · {name}", text))
    for title, body in sections:
        lines += [f"# {title}", "", *demote_headings(body), ""]
    return "\n".join(lines).rstrip() + "\n"


def reply(out: Path) -> int:
    """Write Claude's replies from the exchange before the latest prompt to out, for review."""
    if not os.environ.get("AGTERM_SESSION_ID"):
        print("webrev: AGTERM_SESSION_ID is not set; the reply is found through the agterm session", file=sys.stderr)
        return 1
    record = transcript_record()
    try:
        transcript = Path(json.loads(record.read_text(encoding="utf-8"))["transcript_path"])
    except (OSError, ValueError, KeyError, TypeError):
        print(f"webrev: no transcript on record for this pane ({record}); the agterm plugin's prompt hook "
              "writes it, so check that the plugin is installed and run /reload-plugins", file=sys.stderr)
        return 1
    if not transcript.is_file():
        print(f"webrev: transcript {transcript} is gone", file=sys.stderr)
        return 1
    opening, replies = previous_exchange(transcript)
    if not replies:
        print("webrev: no reply to annotate before this prompt", file=sys.stderr)
        return 1
    out.write_text(reply_markdown(opening, replies), encoding="utf-8")
    print(f"webrev: wrote {len(replies)} {'reply' if len(replies) == 1 else 'replies'} to {out}")
    return 0


def size_percent(value: str) -> int:
    """Parse --size within the 1..100 agterm accepts for --size-percent."""
    n = int(value)
    if not 1 <= n <= 100:
        raise argparse.ArgumentTypeError(f"{n} is outside 1..100")
    return n


class Parser(argparse.ArgumentParser):
    """Exit 1 on a usage error; callers read 2 as a review the user cancelled."""

    def error(self, message: str) -> NoReturn:
        self.print_usage(sys.stderr)
        print(f"webrev: {message}", file=sys.stderr)
        sys.exit(1)


def main() -> int:
    parser = Parser(description="review a file in an agterm overlay")
    sub = parser.add_subparsers(dest="cmd", required=True)
    p_review = sub.add_parser("review", help="open the page and wait for annotations")
    p_review.add_argument("file", type=Path, nargs="?", help="file to review (default: the newest plan)")
    p_review.add_argument("--pane", choices=["left", "right"])
    p_review.add_argument("--output", type=Path, help="backup file for the outcome, read when the waiter gave up")
    p_review.add_argument("--title", default="", help="header title instead of the file name, for generated content")
    p_review.add_argument("--size", type=size_percent, help="float the overlay at this percent of the session, 1..100 (default: fill the session)")
    p_review.add_argument("--fit", action="store_true", help="size the overlay for a short draft: 80 columns wide, as tall as its text")
    p_review.add_argument("--notes", type=Path, help="JSON array of cards to pin to lines; the result is then JSON")
    p_wait = sub.add_parser("wait", help="wait again on a page that is still open")
    p_wait.add_argument("page_id")
    p_wait.add_argument("--pane", choices=["left", "right"])
    p_wait.add_argument("--output", type=Path, help="backup file for the outcome, read when the waiter gave up")
    p_result = sub.add_parser("result", help="read the outcome of an earlier page")
    p_result.add_argument("page_id")
    p_reply = sub.add_parser("reply", help="write Claude's replies from the exchange before this prompt")
    p_reply.add_argument("out", type=Path)
    sub.add_parser("record-transcript", help="UserPromptSubmit hook: save this pane's transcript path")
    p_render = sub.add_parser("render", help="write the page without opening it")
    p_render.add_argument("file", type=Path)
    p_render.add_argument("out", type=Path)
    p_render.add_argument("--title", default="")
    p_render.add_argument("--previous", type=Path, help="mark what changed against this older copy of the file")
    p_render.add_argument("--notes", type=Path, help="JSON array of cards to pin to lines")
    args = parser.parse_args()
    if args.cmd == "review" and args.fit and (args.size is not None or args.pane):
        print("webrev: --fit sizes the overlay itself and cannot be combined with --size or --pane", file=sys.stderr)
        return 1
    try:
        if args.cmd == "review":
            return review(args.file or latest_plan(), ReviewOptions(args.pane, args.output, args.title, args.size, args.fit, args.notes))
        if args.cmd == "wait":
            return wait(args.page_id, args.pane, args.output)
        if args.cmd == "result":
            return result(args.page_id)
        if args.cmd == "reply":
            return reply(args.out)
        if args.cmd == "record-transcript":
            return record_transcript(sys.stdin.read())
        render(args.file, args.out, args.title,
               args.previous.read_text(encoding="utf-8") if args.previous else None, args.notes)
        return 0
    except (OSError, ValueError, KeyError) as e:
        print(f"webrev: {e}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 130


if __name__ == "__main__":
    sys.exit(main())
