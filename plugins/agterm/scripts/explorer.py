#!/usr/bin/env python3
"""Browse a Git repo beside the terminal, and leave review notes on its files and diffs.

Usage: explorer.py      in agterm it opens over the session, from a key or a shell; in Ghostty on macOS it opens a window of its own

The page is a local file that asks a server on 127.0.0.1 for the repo; the server stops once the page is closed.
The repo is never changed: notes are kept in webrev's temp folder, and a submit types their path into the pane. Runs on macOS's own python3 (3.9).
"""

from __future__ import annotations

import base64
import fcntl
import hashlib
import json
import os
import re
import secrets
import stat
import subprocess
import sys
import threading
import time
from dataclasses import asdict, dataclass, field, fields
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from socketserver import TCPServer
from typing import Callable
from urllib.parse import parse_qs, urlsplit

import webrev

TEMPLATE = webrev.ASSETS / "explorer.html"
ICONS = webrev.ASSETS / "seti-icons-vscode-1.151.1.json"
ICON_FONT = webrev.ASSETS / "seti-icons-vscode-1.151.1.woff"
WINDOW = Path(__file__).resolve().parent / "explorer-window.js"
MAX_BYTES = 1024 * 1024
SNIFF_BYTES = 8000
# a folder like node_modules can hold any number of files, and the page searches the whole list on every key
IGNORED_BYTES = 4 * 1024 * 1024
POLL_SECONDS = 1.5
# agterm not answering is not proof that the page closed, so only a run of failures stops the server
MAX_FAILED_POLLS = 5
HUNK = re.compile(r"@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)")
DIFF_NOTES = ("old mode ", "new mode ", "new file mode ", "deleted file mode ", "rename from ", "rename to ", "* Unmerged")
# what a note is about: the file on disk, the staged file, or a line that the unstaged or the staged diff removes
VERSIONS = ("disk", "staged", "old-unstaged", "old-staged")
REVIEW_HEAD = """Review notes on the repo {root}

Answer a note that asks a question in chat and change nothing for it. Treat every other note as a change to make.
Each note names a file and a line, and quotes the line. (+) is an added line, (-) a removed line under its old number, \
and "staged" means the staged version of the file. "outdated" means the line is gone since the note was written.
"""
# the page's own policy, sent in a meta tag because it is a local file; {server} is the one place it may call
PAGE_CSP = ("default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src https: data:; "
            "connect-src {server}; base-uri 'none'; form-action 'none'")
# the replies are data, never a page to run
CSP = "default-src 'none'; frame-ancestors 'none'"


class Refused(Exception):
    """A request for something outside the repo."""


def git(root: str, *args: str, limit: int = 0) -> tuple[int, bytes]:
    """Run git without touching the index; with a limit, stop reading just past it."""
    env = {**os.environ, "GIT_OPTIONAL_LOCKS": "0"}
    with subprocess.Popen(["git", "--literal-pathspecs", *args], cwd=root, env=env,
                          stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as proc:
        out = proc.stdout.read(limit + 1) if limit else proc.stdout.read()
        if limit and len(out) > limit:
            proc.kill()
    return proc.returncode, out


def names(out: bytes) -> list[str]:
    return [n for n in out.decode("utf-8", "replace").split("\0") if n]


def repo_root(folder: str) -> str:
    """Return the top folder of the repo that holds folder, or "" outside one."""
    try:
        code, out = git(folder, "rev-parse", "--show-toplevel")
    except OSError:
        return ""
    return os.path.realpath(os.fsdecode(out).rstrip("\n")) if code == 0 and out.strip() else ""


def resolve(root: str, path: str) -> str:
    """Return the absolute path of a repo file; refuse what leads out of the repo or into .git."""
    parts = path.split("/")
    if not path or "\0" in path or os.path.isabs(path) or ".." in parts or ".git" in [p.lower() for p in parts]:
        raise Refused(path)
    full = os.path.join(root, path)
    if os.path.commonpath([root, os.path.realpath(full)]) != root:
        raise Refused(path)
    return full


def status(root: str) -> dict:
    """Return the branch and the staged, unstaged and untracked files; an entry is {path, mark} plus old for a rename."""
    _, out = git(root, "-c", "status.renames=true", "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
    found: dict = {"branch": "", "staged": [], "unstaged": [], "untracked": []}
    records = iter(names(out))
    oid = ""
    for rec in records:
        kind = rec[0]
        if rec.startswith("# branch.oid "):
            oid = rec[13:]
        elif rec.startswith("# branch.head "):
            found["branch"] = oid[:7] if rec[14:] == "(detached)" else rec[14:]
        elif kind == "?":
            found["untracked"].append({"path": rec[2:].rstrip("/"), "mark": "?"})
        elif kind == "u":
            found["unstaged"].append({"path": rec.split(" ", 10)[10], "mark": "U"})
        elif kind in "12":
            parts = rec.split(" ", 9 if kind == "2" else 8)
            old = next(records) if kind == "2" else ""
            for group, mark in (("staged", parts[1][0]), ("unstaged", parts[1][1])):
                if mark != ".":
                    entry = {"path": parts[-1], "mark": mark}
                    if old and mark in "RC":
                        entry["old"] = old
                    found[group].append(entry)
    return found


def tree(root: str) -> dict:
    """Return every tracked and untracked file with the change lists; ignored files are left out."""
    found = status(root)
    _, out = git(root, "ls-files", "-z")
    # an unmerged file has one index entry per side
    files = set(names(out)) | {e["path"] for e in found["untracked"]}
    return {"root": os.path.basename(root), **found, "files": sorted(files)}


def folder(root: str, path: str) -> dict:
    """List one folder as it is on disk, ignored files included; the page asks for it only on demand."""
    full = resolve(root, path) if path else root
    entries = []
    try:
        with os.scandir(full) as found:
            for e in found:
                if e.name.lower() != ".git":
                    entries.append({"name": e.name, "dir": e.is_dir(follow_symlinks=False)})
    except OSError:
        pass
    return {"entries": sorted(entries, key=lambda e: e["name"])}


def ignored_files(root: str) -> dict:
    """Return the ignored files, and whether there were too many to list them all."""
    _, out = git(root, "ls-files", "-z", "--others", "--ignored", "--exclude-standard", limit=IGNORED_BYTES)
    more = len(out) > IGNORED_BYTES
    # the last name may be cut in half
    return {"files": names(out[:out.rfind(b"\0") + 1] if more else out), "more": more}


def file_text(root: str, path: str) -> dict:
    """Return {text} for a file worth showing, else {message} saying why it is not shown."""
    full = resolve(root, path)
    try:
        info = os.stat(full)
        if not stat.S_ISREG(info.st_mode):
            return {"message": "This is a folder or a submodule, not a file." if stat.S_ISDIR(info.st_mode) else "Not a regular file."}
        with open(full, "rb") as f:
            data = f.read(MAX_BYTES + 1)
    except FileNotFoundError:
        return {"message": "This file is not in the working tree. Its diff may show what it held."}
    except OSError as e:
        return {"message": f"Cannot read this file: {e.strerror}."}
    if b"\0" in data[:SNIFF_BYTES]:
        return {"message": f"Binary file, {info.st_size:,} bytes."}
    if len(data) > MAX_BYTES:
        return {"message": f"Too large to show: {info.st_size:,} bytes, and the limit is {MAX_BYTES:,}."}
    return {"text": data.decode("utf-8", "replace")}


def parse_diff(text: str) -> tuple[list[str], list[dict]]:
    """Return the header notes and the hunks of a unified diff; a row is [sign, old line, new line, text]."""
    notes: list[str] = []
    hunks: list[dict] = []
    old = new = old_left = new_left = 0
    for line in text.split("\n"):
        # the counts of the hunk header, not the text, tell a removed "-- x" line from a file header
        if old_left or new_left:
            sign, body = line[:1] or " ", line[1:]
            if sign == "\\":
                hunks[-1]["rows"].append(["\\", 0, 0, line[2:]])
                continue
            hunks[-1]["rows"].append([sign, old if sign != "+" else 0, new if sign != "-" else 0, body])
            if sign != "+":
                old, old_left = old + 1, old_left - 1
            if sign != "-":
                new, new_left = new + 1, new_left - 1
        elif m := HUNK.match(line):
            old, new = int(m.group(1)), int(m.group(3))
            old_left, new_left = int(m.group(2) or 1), int(m.group(4) or 1)
            hunks.append({"header": line, "rows": []})
        elif line.startswith("\\") and hunks:
            hunks[-1]["rows"].append(["\\", 0, 0, line[2:]])
        elif line.startswith(DIFF_NOTES):
            notes.append(line.lstrip("* "))
        elif line.startswith("Binary files "):
            notes.append("Binary file, no text to compare.")
    return notes, hunks


def diff(root: str, path: str, old: str, group: str) -> dict:
    """Return {notes, hunks} for one entry of the change lists, else {message}."""
    resolve(root, path)
    if group == "untracked":
        shown = file_text(root, path)
        if "message" in shown:
            return shown
        lines = shown["text"].split("\n")
        if lines[-1] == "":
            lines.pop()
        rows = [["+", 0, i + 1, line] for i, line in enumerate(lines)]
        return {"notes": ["untracked file"], "hunks": [{"header": "", "rows": rows}] if rows else []}
    if old:
        resolve(root, old)
    # -M and -U3 win over the user's config; --ours turns the three-way diff of a conflict into a plain one
    side = ["--cached"] if group == "staged" else ["--ours"]
    code, out = git(root, "diff", *side, "--no-ext-diff", "--no-textconv", "--no-color", "--submodule=short", "-M", "-U3",
                    "--", *([old] if old else []), path, limit=MAX_BYTES)
    if len(out) > MAX_BYTES:
        return {"message": f"This diff is too large to show: over {MAX_BYTES:,} bytes."}
    if code != 0:
        return {"message": "git could not make this diff."}
    notes, hunks = parse_diff(out.decode("utf-8", "replace"))
    return {"notes": notes, "hunks": hunks} if notes or hunks else {"message": "No changes here any more."}


@dataclass
class Note:
    """A review note; path is the file it is about, and open is the file the page shows it in, which differs after a rename."""
    id: str
    path: str
    open: str
    version: str
    sign: str
    # source lines, both 0 for a note on the whole file
    first: int
    last: int
    text: str
    # the noted lines and their neighbors, None where the page did not show one
    quote: str = ""
    before: str | None = None
    after: str | None = None
    stale: bool = False


def parse_note(item: object) -> Note:
    if not isinstance(item, dict) or set(item) - {f.name for f in fields(Note)}:
        raise ValueError("not a note")
    try:
        note = Note(**item)
    except TypeError as e:
        raise ValueError("a note misses a field") from e
    texts = (note.id, note.path, note.open, note.text, note.quote, note.before or "", note.after or "")
    if not all(isinstance(t, str) for t in texts) or note.version not in VERSIONS or note.sign not in (" ", "+", "-"):
        raise ValueError("a note has a bad field")
    if type(note.first) is not int or type(note.last) is not int or not 0 <= note.first <= note.last or type(note.stale) is not bool:
        raise ValueError("a note has a bad line")
    return note


@dataclass
class Draft:
    """The notes not submitted yet, and the one whose editor is open."""
    notes: list[Note] = field(default_factory=list)
    editing: Note | None = None


def parse_draft(body: str) -> Draft:
    data = json.loads(body)
    if not isinstance(data, dict) or not isinstance(data.get("notes"), list):
        raise ValueError("notes must be a list")
    return Draft([parse_note(n) for n in data["notes"]], parse_note(data["editing"]) if data.get("editing") else None)


def draft_path(session: str, root: str) -> Path:
    folder = webrev.workdir() / "drafts"
    folder.mkdir(exist_ok=True)
    return folder / (hashlib.sha256(f"{session}\0{root}".encode()).hexdigest()[:16] + ".json")


def load_draft(path: Path) -> Draft:
    try:
        return parse_draft(path.read_text(encoding="utf-8"))
    except (FileNotFoundError, ValueError):
        return Draft()


def save_draft(path: Path, draft: Draft) -> None:
    if not draft.notes and not draft.editing:
        path.unlink(missing_ok=True)
        return
    tmp = path.with_name(f"{path.name}.{secrets.token_hex(4)}")
    tmp.write_text(json.dumps(asdict(draft)), encoding="utf-8")
    tmp.replace(path)


def version_lines(root: str, path: str, version: str) -> list[str]:
    """Return the lines of one version of a file, [] when it has none to show."""
    try:
        resolve(root, path)
        if version == "disk":
            text = file_text(root, path).get("text")
        else:
            # during a conflict the index holds "ours" as stage 2 and no stage 0
            text = None
            for name in ([f"HEAD:{path}"] if version == "old-staged" else [f":0:{path}", f":2:{path}"]):
                code, out = git(root, "cat-file", "blob", name, limit=MAX_BYTES)
                if code == 0 and len(out) <= MAX_BYTES:
                    text = out.decode("utf-8", "replace")
                    break
    except Refused:
        return []
    return [] if text is None else [line.rstrip("\r") for line in text.split("\n")]


def settle(root: str, notes: list[Note]) -> None:
    """Move each note to where its lines are now; mark it stale when they are gone."""
    known: dict[tuple[str, str], list[str]] = {}
    for note in notes:
        if note.first == 0:
            continue
        key = (note.path, note.version)
        if key not in known:
            known[key] = version_lines(root, *key)
        lines = known[key]
        quote = [q.rstrip("\r") for q in note.quote.split("\n")]
        size = len(quote)

        def around(at: int) -> tuple[str | None, str | None]:
            return (lines[at - 1] if at else None, lines[at + size] if at + size < len(lines) else None)

        def rank(at: int) -> tuple[int, int]:
            # a line such as "}" is found many times, so its neighbors tell the copies apart, then the distance
            before, after = around(at)
            same = (note.before is not None and before == note.before.rstrip("\r")) + (note.after is not None and after == note.after.rstrip("\r"))
            return same, -abs(at + 1 - note.first)

        found = [at for at in range(len(lines) - size + 1) if lines[at] == quote[0] and lines[at:at + size] == quote]
        note.stale = not found
        if found:
            at = max(found, key=rank)
            note.first, note.last = at + 1, at + size
            note.before, note.after = around(at)


def review_text(root: str, notes: list[Note]) -> str:
    """Return the notes as webrev's annotation records, sorted by file and line, under a word to the agent."""
    out = [REVIEW_HEAD.format(root=root)]
    for note in sorted(notes, key=lambda n: (n.path, n.first, n.last, VERSIONS.index(n.version))):
        # a line break in a file name must not start a line of its own
        path = note.path.replace("\n", "\\n")
        if note.first == 0:
            head = f"## {path} (file-level)"
        else:
            head = f"## {path}:{webrev.span_label([note.first, note.last])} ({note.sign})"
            head += " staged" if note.version in ("staged", "old-staged") else ""
            head += " outdated" if note.stale else ""
        quote = [f"> {q}".rstrip() for q in note.quote.split("\n")] if note.first else []
        body = [" " + line if line.lstrip().startswith("## ") else line for line in note.text.rstrip().splitlines()]
        out.append("\n".join([head, *quote, *body]) + "\n")
    return "\n".join(out)


@dataclass
class Overlay:
    """The agterm overlay that shows the page, and the pane its key was pressed in."""
    session: str
    page_id: str = ""
    pane: str = ""
    lock: threading.Lock = field(default_factory=threading.Lock)

    def open(self, page_file: Path) -> str:
        """Open the page and return "", or why it did not open."""
        # a local file paints at once; a URL showed the web view's white until the first response was drawn
        res = webrev.agtermctl("session", "overlay", "open", "--html", str(page_file), "--js", "--chromeless", "--size-percent", "95",
                               "--target", self.session, "--json")
        try:
            reply = json.loads(res.stdout)
            if reply.get("ok"):
                self.page_id = reply["result"]["pageID"]
                return ""
            error = reply.get("error") or "agterm refused the overlay"
            return "close the open overlay first (Shift-Cmd-J shows a hidden one)" if "already open" in error else error
        except (ValueError, KeyError, AttributeError):
            return (res.stderr or res.stdout).strip() or f"agtermctl exited {res.returncode}"

    def state(self) -> str:
        """Return open, closed or unknown. A page missing from one window's tree may sit in another window."""
        res = webrev.agtermctl("tree", "--json")
        if res.returncode == 0 and self.page_id in res.stdout:
            return "open"
        res = webrev.agtermctl("window", "list", "--json")
        try:
            windows = [w["id"] for w in json.loads(res.stdout)["result"]["windows"] if w.get("open")]
        except (ValueError, KeyError, TypeError):
            return "unknown"
        state = "closed"
        for window in windows:
            res = webrev.agtermctl("tree", "--json", "--window", window)
            if res.returncode != 0:
                state = "unknown"
            elif self.page_id in res.stdout:
                return "open"
        return state

    def wait_closed(self) -> None:
        failed = 0
        while failed < MAX_FAILED_POLLS:
            time.sleep(POLL_SECONDS)
            state = self.state()
            if state == "closed":
                return
            failed = failed + 1 if state == "unknown" else 0

    def type_line(self, line: str) -> None:
        """Type a line into the pane without Return; raise OSError when agterm refuses."""
        res = webrev.agtermctl("session", "type", line, "--target", self.session, *(["--pane", self.pane] if self.pane else []))
        if res.returncode != 0:
            raise OSError((res.stderr or res.stdout).strip() or f"agtermctl exited {res.returncode}")

    def close(self) -> None:
        # the page may already be gone, and then the slot can hold someone else's overlay
        with self.lock:
            if self.page_id and self.state() == "open":
                webrev.agtermctl("session", "overlay", "close", "--target", self.session)

    def say(self, text: str) -> None:
        """Show a short message over the session. A HUD needs the overlay slot, so a taken slot gets a dialog instead."""
        print(f"explorer: {text}", file=sys.stderr)
        if webrev.agtermctl("session", "hud", "open", text, "--hide-after", "4", "--target", self.session).returncode != 0:
            webrev.agtermctl("ask", text, "--button", "ok=OK", "--no-block", "--target", self.session)


def ghostty(script: str, *args: str) -> str:
    """Tell Ghostty to do something; raise OSError with a readable reason when it can't."""
    res = subprocess.run(["osascript", "-e", "on run argv", "-e", f'tell application "Ghostty" to {script}', "-e", "end run", *args],
                         stdin=subprocess.DEVNULL, capture_output=True, text=True, check=False)
    if res.returncode == 0:
        return res.stdout.strip()
    if "(-1743)" in res.stderr:
        raise OSError("macOS blocks scripting of Ghostty; allow it in System Settings, Privacy & Security, Automation")
    raise OSError(res.stderr.strip() or f"osascript exited {res.returncode}")


def ghostty_colors() -> dict[str, str]:
    """Return Ghostty's colors under the names of agterm's css variables; {} when Ghostty doesn't tell them."""
    program = os.path.join(os.environ.get("GHOSTTY_BIN_DIR") or "/Applications/Ghostty.app/Contents/MacOS", "ghostty")
    colors: dict[str, str] = {}
    # the second call lists only what differs from the defaults
    for more in (["--default"], []):
        try:
            out = subprocess.run([program, "+show-config", *more], stdin=subprocess.DEVNULL, capture_output=True, text=True, check=False).stdout
        except OSError:
            break
        for name, color in re.findall(r"^(background|foreground|palette) = (.+)$", out, re.M):
            number, _, value = color.rpartition("=")
            if re.fullmatch(r"#[0-9a-fA-F]{6}", value) and (not number or int(number) < 16):
                colors[f"color-{number}" if number else name] = value
    return colors


@dataclass
class Window:
    """A window of its own that shows the page, and the Ghostty terminal it was started from."""
    session: str = ""
    # called with "" once the window is up, or with the reason why it is not
    started: Callable[[str], None] = lambda _: None
    proc: subprocess.Popen[str] | None = None
    lock: object = None

    def open(self, page_file: Path) -> str:
        colors = ghostty_colors()
        background = webrev.page_color("WEBREV_BACKGROUND") or colors.get("background") or "#1e1e1e"
        self.proc = subprocess.Popen(["osascript", "-l", "JavaScript", str(WINDOW), str(page_file), json.dumps(colors), background],
                                     stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
        noise = []
        for line in self.proc.stdout:
            if line.strip() == "ready":
                self.started("")
                return ""
            noise.append(line.strip())
        return " ".join(noise) or "the window did not open"

    def wait_closed(self) -> None:
        # reads on, so a chatty web view never blocks on a full pipe
        self.proc.communicate()

    def type_line(self, line: str) -> None:
        """Paste a line into the terminal without Return; raise OSError when it can't."""
        try:
            ghostty("input text (item 1 of argv) to terminal id (item 2 of argv)", line, self.session)
        except OSError as e:
            if "(-1728)" in str(e):
                raise OSError(f"the terminal that opened this window is closed. You can paste this into another one: {line}") from e
            raise

    def close(self) -> None:
        self.proc.terminate()

    def say(self, text: str) -> None:
        self.started(text)

    def claim(self, root: str) -> bool:
        """Return whether this is the only window for the terminal and repo; two would overwrite each other's notes."""
        # held until the process ends
        self.lock = draft_path(self.session, root).with_suffix(".lock").open("w")
        try:
            fcntl.flock(self.lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return False
        return True


class Server(ThreadingHTTPServer):
    def __init__(self, root: str, overlay: Overlay | Window) -> None:
        super().__init__(("127.0.0.1", 0), Handler)
        self.root = root
        self.overlay = overlay
        self.draft = draft_path(overlay.session, root)
        self.token = secrets.token_urlsafe(24)
        self.host = f"127.0.0.1:{self.server_address[1]}"
        self.origin = f"http://{self.host}"
        self.url = f"{self.origin}/{self.token}/"

    def server_bind(self) -> None:
        # HTTPServer looks up the host name here, which can stall for seconds and is never used
        TCPServer.server_bind(self)
        self.server_name, self.server_port = self.server_address[:2]

    def handle_error(self, request: object, client_address: object) -> None:
        # a page that closes in the middle of a request is no error
        if not isinstance(sys.exc_info()[1], ConnectionError):
            super().handle_error(request, client_address)


class Handler(BaseHTTPRequestHandler):
    server: Server

    def log_message(self, *args: object) -> None:
        pass

    def reply(self, code: int, body: str, kind: str = "application/json") -> None:
        data = body.encode("utf-8", "replace")
        self.send_response(code)
        for name, value in (("Content-Type", f"{kind}; charset=utf-8"), ("Content-Length", str(len(data))),
                            ("Cache-Control", "no-store"), ("X-Content-Type-Options", "nosniff"),
                            ("Referrer-Policy", "no-referrer"), ("Content-Security-Policy", CSP)):
            self.send_header(name, value)
        # the page is a local file, whose origin is "null"; the token in the path still keeps other pages out
        if self.headers.get("Origin") == "null":
            self.send_header("Access-Control-Allow-Origin", "null")
        self.end_headers()
        self.wfile.write(data)

    def route(self) -> str | None:
        """Return the path after the token, or None once a stranger's request is refused."""
        _, _, rest = urlsplit(self.path).path.partition("/")
        token, _, name = rest.partition("/")
        # the Host check stops a web page that points its own domain at 127.0.0.1
        if self.headers.get("Host") != self.server.host or not secrets.compare_digest(token.encode(), self.server.token.encode()):
            self.reply(403, '{"error": "refused"}')
            return None
        return name

    def do_GET(self) -> None:
        name = self.route()
        if name is None:
            return
        query = {k: v[0] for k, v in parse_qs(urlsplit(self.path).query, keep_blank_values=True).items()}
        root, path = self.server.root, query.get("path", "")
        try:
            if name == "tree":
                self.reply(200, json.dumps(tree(root)))
            elif name == "notes":
                draft = load_draft(self.server.draft)
                settle(root, draft.notes + ([draft.editing] if draft.editing else []))
                self.reply(200, json.dumps(asdict(draft)))
            elif name == "ignored":
                self.reply(200, json.dumps(ignored_files(root)))
            elif name == "folder":
                self.reply(200, json.dumps(folder(root, path)))
            elif name == "file":
                self.reply(200, json.dumps(file_text(root, path)))
            elif name == "diff" and query.get("group") in ("staged", "unstaged", "untracked"):
                self.reply(200, json.dumps(diff(root, path, query.get("old", ""), query["group"])))
            else:
                self.reply(404, '{"error": "no such page"}')
        except Refused:
            self.reply(403, '{"error": "This path leads outside the repo."}')
        except (OSError, ValueError) as e:
            self.fail(500, str(e))

    def fail(self, code: int, why: str) -> None:
        self.reply(code, json.dumps({"error": why}))

    def body(self) -> str | None:
        """Return the request's text, or None once a request without a sane size is refused."""
        size = self.headers.get("Content-Length") or ""
        if not size.isdigit():
            self.fail(411, "no size given")
            return None
        if int(size) > MAX_BYTES:
            self.fail(413, f"The notes are too large: over {MAX_BYTES:,} bytes.")
            return None
        return self.rfile.read(int(size)).decode("utf-8", "replace")

    def notes(self, name: str) -> None:
        body = self.body()
        if body is None:
            return
        server = self.server
        try:
            draft = parse_draft(body)
        except ValueError as e:
            self.fail(400, str(e))
            return
        try:
            if name == "notes":
                save_draft(server.draft, draft)
                self.reply(200, "{}")
                return
            settle(server.root, draft.notes)
            if name == "settle":
                self.reply(200, json.dumps(asdict(draft)))
                return
            if not draft.notes:
                self.fail(400, "no notes to submit")
                return
            review = webrev.workdir() / f"review-{secrets.token_hex(4)}.md"
            review.write_text(review_text(server.root, draft.notes), encoding="utf-8")
            # typed while the page is open, so a refusal can still be shown there; the process ends soon after it closes
            server.overlay.type_line(f"Address my code review notes in {review}")
            server.draft.unlink(missing_ok=True)
        except OSError as e:
            self.fail(500, f"The notes are not submitted: {e}" if name == "submit" else f"The notes are not saved: {e}")
            return
        self.reply(200, "{}")
        server.overlay.close()

    def do_POST(self) -> None:
        name = self.route()
        if name == "close":
            self.reply(200, "{}")
            self.server.overlay.close()
        elif name in ("notes", "settle", "submit"):
            self.notes(name)
        elif name is not None:
            self.reply(404, '{"error": "no such page"}')


def page(root: str, server: Server) -> str:
    # the page looks like webrev, so it follows webrev's color settings
    data = {"background": webrev.page_color("WEBREV_BACKGROUND"), "foreground": webrev.page_color("WEBREV_FOREGROUND"),
            "server": server.url, "icons": json.loads(ICONS.read_text(encoding="utf-8")),
            "iconFont": base64.b64encode(ICON_FONT.read_bytes()).decode()}
    html = webrev.fill_template(TEMPLATE, os.path.basename(root), "", data)
    # the first match is the meta tag, which comes before the title and the page data
    return html.replace("__EXPLORER_CSP__", PAGE_CSP.format(server=server.origin), 1)


def explore(overlay: Overlay | Window, start: str) -> int:
    root = repo_root(start)
    if not root:
        overlay.say("Code explorer: not a Git repo")
        return 1
    if isinstance(overlay, Window) and not overlay.claim(root):
        overlay.say("Code explorer: already open for this terminal and repo")
        return 1
    # the file holds the server's token, and the user's own temp folder keeps it private
    page_file = webrev.workdir() / f"explorer-{secrets.token_hex(8)}.html"
    try:
        server = Server(root, overlay)
        page_file.write_text(page(root, server), encoding="utf-8")
    except (OSError, ValueError) as e:
        overlay.say(f"Code explorer: {e}"[:200])
        return 1
    try:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        if error := overlay.open(page_file):
            overlay.say(f"Code explorer: {error}"[:200])
            return 1
        overlay.wait_closed()
        return 0
    finally:
        page_file.unlink(missing_ok=True)


def explore_detached(start: str) -> int:
    """Open the window from a process of its own, so the terminal is free again once the window is up."""
    reader, writer = os.pipe()
    if os.fork():
        os.close(writer)
        with os.fdopen(reader, encoding="utf-8") as pipe:
            reply = pipe.read()
        if reply == "ok":
            return 0
        print(f"explorer: {reply or 'stopped before the window opened'}", file=sys.stderr)
        return 1
    code = 1
    try:
        # closing the terminal must not take the window and its notes along
        os.setsid()
        null = os.open(os.devnull, os.O_RDWR)
        for fd in (0, 1, 2):
            os.dup2(null, fd)

        def started(error: str) -> None:
            os.write(writer, (error or "ok").encode("utf-8", "replace"))
            os.close(writer)

        window = Window(started=started)
        try:
            # asked first, before the window takes the focus
            window.session = ghostty("get id of focused terminal of selected tab of front window")
            code = explore(window, start)
        except OSError as e:
            window.say(f"Code explorer: {e}")
    finally:
        # never return into the caller's copy of the program
        os._exit(code)


def main() -> int:
    # an agterm key passes AGT_* names, while a session's shell and webrev's agtermctl() use AGTERM_*
    for key, shell in (("AGT_SESSION_ID", "AGTERM_SESSION_ID"), ("AGT_SOCKET", "AGTERM_SOCKET")):
        if os.environ.get(key):
            os.environ[shell] = os.environ[key]
    session = os.environ.get("AGTERM_SESSION_ID")
    try:
        if session:
            return explore(Overlay(session, pane=os.environ.get("AGT_PANE", "")), os.environ.get("AGT_SESSION_PWD") or os.getcwd())
        if sys.platform == "darwin" and os.environ.get("TERM_PROGRAM") == "ghostty":
            return explore_detached(os.getcwd())
        print("explorer: this works in agterm (AGTERM_SESSION_ID is not set) and in Ghostty on macOS (TERM_PROGRAM is not ghostty)", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 130


if __name__ == "__main__":
    sys.exit(main())
