#!/usr/bin/env python3
"""Browse the Git repo of an agterm session, read only, in an overlay: files, rendered markdown and diffs.

Usage: explorer.py      started from an agterm key, it opens over the session the key was pressed in

The page is a local file that asks a server on 127.0.0.1 for the repo; the server stops once the overlay is closed. Runs on macOS's own python3 (3.9).
"""

from __future__ import annotations

import json
import os
import re
import secrets
import stat
import subprocess
import sys
import threading
import time
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from socketserver import TCPServer
from urllib.parse import parse_qs, urlsplit

import webrev

TEMPLATE = webrev.ASSETS / "explorer.html"
MAX_BYTES = 1024 * 1024
SNIFF_BYTES = 8000
POLL_SECONDS = 1.5
# agterm not answering is not proof that the page closed, so only a run of failures stops the server
MAX_FAILED_POLLS = 5
HUNK = re.compile(r"@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@ ?(.*)")
DIFF_NOTES = ("old mode ", "new mode ", "new file mode ", "deleted file mode ", "rename from ", "rename to ", "* Unmerged")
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
class Overlay:
    """The agterm overlay that shows the page."""
    session: str
    page_id: str = ""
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
            return reply.get("error") or "agterm refused the overlay"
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

    def close(self) -> None:
        # the page may already be gone, and then the slot can hold someone else's overlay
        with self.lock:
            if self.page_id and self.state() == "open":
                webrev.agtermctl("session", "overlay", "close", "--target", self.session)


class Server(ThreadingHTTPServer):
    def __init__(self, root: str, overlay: Overlay) -> None:
        super().__init__(("127.0.0.1", 0), Handler)
        self.root = root
        self.overlay = overlay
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

    def do_POST(self) -> None:
        name = self.route()
        if name == "close":
            self.reply(200, "{}")
            self.server.overlay.close()
        elif name is not None:
            self.reply(404, '{"error": "no such page"}')


def page(root: str, server: Server) -> str:
    # the page looks like webrev, so it follows webrev's color settings
    data = {"background": webrev.page_color("WEBREV_BACKGROUND"), "foreground": webrev.page_color("WEBREV_FOREGROUND"),
            "server": server.url}
    html = webrev.fill_template(TEMPLATE, os.path.basename(root), "", data)
    # the first match is the meta tag, which comes before the title and the page data
    return html.replace("__EXPLORER_CSP__", PAGE_CSP.format(server=server.origin), 1)


def say(session: str, text: str) -> None:
    """Show a short message over the session. A HUD needs the overlay slot, so a taken slot gets a dialog instead."""
    print(f"explorer: {text}", file=sys.stderr)
    if webrev.agtermctl("session", "hud", "open", text, "--hide-after", "4", "--target", session).returncode != 0:
        webrev.agtermctl("ask", text, "--button", "ok=OK", "--no-block", "--target", session)


def explore(session: str, start: str) -> int:
    root = repo_root(start)
    if not root:
        say(session, "Code explorer: not a Git repo")
        return 1
    overlay = Overlay(session)
    # the file holds the server's token, and the user's own temp folder keeps it private
    page_file = webrev.workdir() / f"explorer-{secrets.token_hex(8)}.html"
    try:
        server = Server(root, overlay)
        page_file.write_text(page(root, server), encoding="utf-8")
    except (OSError, ValueError) as e:
        say(session, f"Code explorer: {e}"[:200])
        return 1
    try:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        if error := overlay.open(page_file):
            if "already open" in error:
                error = "close the open overlay first (Shift-Cmd-J shows a hidden one)"
            say(session, f"Code explorer: {error}"[:200])
            return 1
        overlay.wait_closed()
        return 0
    finally:
        page_file.unlink(missing_ok=True)


def main() -> int:
    # an agterm key passes AGT_* names, while a session's shell and webrev's agtermctl() use AGTERM_*
    for key, shell in (("AGT_SESSION_ID", "AGTERM_SESSION_ID"), ("AGT_SOCKET", "AGTERM_SOCKET")):
        if os.environ.get(key):
            os.environ[shell] = os.environ[key]
    session = os.environ.get("AGTERM_SESSION_ID")
    if not session:
        print("explorer: AGTERM_SESSION_ID is not set; it names the agterm session to open over", file=sys.stderr)
        return 1
    try:
        return explore(session, os.environ.get("AGT_SESSION_PWD") or os.getcwd())
    except KeyboardInterrupt:
        return 130


if __name__ == "__main__":
    sys.exit(main())
