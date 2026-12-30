#!/usr/bin/env python3
"""Tasks: a list of everything the user has to do, as a page in a sidebar row of agterm.

  tasks.py setup      create the store folder, add the hook and keymap lines, open the list
  tasks.py open       agterm's "Tasks" command: show the list, or go back when it already has the focus
  tasks.py launched   agterm's `app.launched` hook: start the server, replace the row agterm restored
  tasks.py serve      the server itself, started by the commands above

  <data>/tasks.db      the store: tasks, notes and half-written text
  <data>/server.json   port and secret of the running server
  <data>/server.lock   held by the running server; the system frees it when the process dies
  <data>/server.log    why the last server did not start
"""

# agterm may run macOS's system Python 3.9, which needs this for `dict | None` hints
from __future__ import annotations

import base64
import contextlib
import fcntl
import hashlib
import hmac
import http.client
import json
import os
import re
import secrets
import socketserver
import sqlite3
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

from agterm_conf import (add_hooks, conf_path, keymap_errors, read_conf, shell_path, stable_script, with_line,
                         write_keymap)
from inbox import agtermctl, read_json, write_atomic

STATES = ("left", "needs", "waiting", "done")
FIRST_PROJECT = "general"
CODE_SECONDS = 30
BUSY_SECONDS = 10
# a replaced server needs a moment to let go of the lock
LOCK_WAIT_SECONDS = 5
START_SECONDS = 10
MAX_BODY = 8 * 1024 * 1024
# the path marks the rows of this list in agterm's tree, whatever port they were opened with
PAGE_PATH = "/agterm-tasks"
SECRET_HEADER = "X-Tasks-Secret"

# The page sets its title, the only thing it can tell `open`.
TITLE_UNSAVED = "Tasks (unsaved)"
TITLE_OFFLINE = "Tasks (not connected)"

COMMAND = 'command "Tasks"'
SHORTCUT = "cmd+shift+k"
COMMAND_COMMENT = "# Show the task list, or go back from it."
HOOK_COMMENT = "# Reconnect the task list after agterm starts."


class Failure(Exception):
    """Something to tell the user in one line."""


# --- the store ---------------------------------------------------------------------------------


# Each entry moves the store up by one version. Never change one that was released; add the next.
MIGRATIONS = [
    (
        # AUTOINCREMENT never hands out a number twice
        """CREATE TABLE tasks (
             id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, title TEXT NOT NULL,
             project TEXT NOT NULL, state TEXT NOT NULL, created REAL NOT NULL, changed REAL NOT NULL)""",
        """CREATE TABLE notes (
             id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE,
             task INTEGER NOT NULL REFERENCES tasks(id), text TEXT NOT NULL, created REAL NOT NULL)""",
        "CREATE INDEX notes_task ON notes(task)",
        "CREATE TABLE drafts (name TEXT PRIMARY KEY, text TEXT NOT NULL)",
    ),
]


class BadRequest(Exception):
    pass


def text_field(value, what: str) -> str:
    if not isinstance(value, str) or not value.strip():
        raise BadRequest(f"{what} is missing")
    return value.strip()


class Store:
    def __init__(self, path: Path):
        self.path = path
        # SQLite gives its side files the mode of the store itself
        os.close(os.open(path, os.O_CREAT | os.O_RDWR, 0o600))
        path.chmod(0o600)
        with self.connection() as db, self.transaction(db):
            version = self.version(db)
            for number, step in enumerate(MIGRATIONS[version:], version + 1):
                for statement in step:
                    db.execute(statement)
                db.execute(f"PRAGMA user_version = {number}")

    @contextlib.contextmanager
    def connection(self):
        db = sqlite3.connect(str(self.path), timeout=BUSY_SECONDS, isolation_level=None)
        try:
            db.row_factory = sqlite3.Row
            db.execute("PRAGMA foreign_keys = ON")
            yield db
        finally:
            db.close()

    @staticmethod
    def version(db) -> int:
        version = db.execute("PRAGMA user_version").fetchone()[0]
        if version > len(MIGRATIONS):
            raise Failure("The task store was written by a newer version of the plugin. Update the agterm plugin.")
        return version

    @contextlib.contextmanager
    def transaction(self, db):
        db.execute("BEGIN IMMEDIATE")
        try:
            yield
        except BaseException:
            db.execute("ROLLBACK")
            raise
        db.execute("COMMIT")

    @contextlib.contextmanager
    def write(self):
        with self.connection() as db, self.transaction(db):
            # newer code may have moved the store up while this server ran
            self.version(db)
            yield db

    def add_task(self, key: str, title: str, project: str) -> int:
        """The task's number. A repeated key returns the task it made the first time."""
        key, title, project = text_field(key, "key"), text_field(title, "title"), text_field(project, "project")
        now = time.time()
        with self.write() as db:
            found = db.execute("SELECT id FROM tasks WHERE key = ?", (key,)).fetchone()
            number = found["id"] if found else db.execute(
                "INSERT INTO tasks (key, title, project, state, created, changed) VALUES (?, ?, ?, 'left', ?, ?)",
                (key, title, project, now, now)).lastrowid
            db.execute("DELETE FROM drafts WHERE name = 'new'")
        return number

    def add_note(self, key: str, task: int, text: str) -> None:
        key, text = text_field(key, "key"), text_field(text, "text")
        with self.write() as db:
            self.need_task(db, task)
            db.execute("INSERT INTO notes (key, task, text, created) VALUES (?, ?, ?, ?) ON CONFLICT (key) DO NOTHING",
                       (key, task, text, time.time()))
            db.execute("DELETE FROM drafts WHERE name = ?", (f"note:{task}",))

    def set_state(self, task: int, state: str) -> None:
        if state not in STATES:
            raise BadRequest("unknown state")
        with self.write() as db:
            self.need_task(db, task)
            db.execute("UPDATE tasks SET state = ?, changed = ? WHERE id = ? AND state != ?",
                       (state, time.time(), task, state))

    def save_draft(self, name: str, text: str) -> None:
        """Keep half-written text under "new" or "note:<number>"; an empty one is forgotten."""
        if not isinstance(name, str) or not re.fullmatch(r"new|note:\d{1,15}", name) or not isinstance(text, str):
            raise BadRequest("not a draft")
        with self.write() as db:
            if text:
                db.execute("INSERT OR REPLACE INTO drafts (name, text) VALUES (?, ?)", (name, text))
            else:
                db.execute("DELETE FROM drafts WHERE name = ?", (name,))

    @staticmethod
    def need_task(db, task) -> None:
        if type(task) is not int or not db.execute("SELECT 1 FROM tasks WHERE id = ?", (task,)).fetchone():
            raise BadRequest("no such task")

    def snapshot(self) -> dict:
        """Everything the page shows, the newest task first."""
        with self.connection() as db:
            # one read transaction, so a note never arrives without its task
            db.execute("BEGIN")
            tasks = {row["id"]: {**{k: row[k] for k in ("id", "title", "project", "state", "changed")}, "notes": []}
                     for row in db.execute("SELECT * FROM tasks ORDER BY id DESC")}
            for row in db.execute("SELECT id, task, text, created FROM notes ORDER BY id"):
                tasks[row["task"]]["notes"].append({k: row[k] for k in ("id", "text", "created")})
            drafts = {row["name"]: row["text"] for row in db.execute("SELECT name, text FROM drafts")}
            db.execute("COMMIT")
        rows = list(tasks.values())
        return {"tasks": rows, "drafts": drafts, "project": rows[0]["project"] if rows else FIRST_PROJECT}


# --- files -------------------------------------------------------------------------------------


def data_dir() -> Path:
    state = os.environ.get("XDG_STATE_HOME") or str(Path.home() / ".local" / "state")
    return Path(state) / "claude-dlc" / "tasks"


def server_script() -> Path:
    # the shortcut runs the marketplace copy and the skill the versioned one; both must start the same
    # file, or each would take the other's server for an outdated one
    return stable_script(Path(__file__).resolve(), "tasks.py")


def page_file(script: Path) -> Path:
    return script.parent.parent / "assets" / "tasks.html"


def code_version(script: Path) -> str:
    """A fingerprint of the server's code and page."""
    return hashlib.sha256(script.read_bytes() + page_file(script).read_bytes()).hexdigest()


def open_private(name: str, flags: int = os.O_APPEND):
    """A file of the store folder, open for writing, that only the user can read."""
    return open(os.open(data_dir() / name, os.O_CREAT | os.O_WRONLY | flags, 0o600), "w")


@contextlib.contextmanager
def locked(name: str):
    with open_private(name) as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        yield


def take_server_lock(wait: float):
    """The open lock file of the only server, or None when another one runs."""
    deadline = time.monotonic() + wait
    f = open_private("server.lock")
    while True:
        try:
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return f
        except OSError:
            if time.monotonic() >= deadline:
                f.close()
                return None
            time.sleep(0.05)


# --- the server --------------------------------------------------------------------------------


class Server(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self, store: Store, script: Path):
        super().__init__(("127.0.0.1", 0), Handler)
        self.store = store
        self.version = code_version(script)
        self.page = page_file(script).read_bytes()
        # the hash lets only the page's own script run, so text that became markup could not run one
        inline = re.search(rb"<script>(.*?)</script>", self.page, re.DOTALL).group(1)
        digest = base64.b64encode(hashlib.sha256(inline).digest()).decode()
        # agterm sets its theme colors with an inline style
        self.policy = (f"default-src 'none'; script-src 'sha256-{digest}'; style-src 'unsafe-inline'; "
                       "connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
        self.port = self.server_address[1]
        self.host = f"127.0.0.1:{self.port}"
        self.origin = f"http://{self.host}"
        self.secret = secrets.token_urlsafe(32)
        self.codes: dict[str, float] = {}
        self.codes_lock = threading.Lock()

    def server_bind(self) -> None:
        # HTTPServer also looks up the host's full name, which can hang on a slow DNS server
        socketserver.TCPServer.server_bind(self)

    def new_code(self) -> str:
        """A code that a page can swap for the secret once."""
        code = secrets.token_urlsafe(18)
        with self.codes_lock:
            self.codes = {c: end for c, end in self.codes.items() if end > time.time()}
            self.codes[code] = time.time() + CODE_SECONDS
        return code

    def use_code(self, code) -> bool:
        with self.codes_lock:
            end = self.codes.pop(code, 0) if isinstance(code, str) else 0
        return time.time() < end


class Handler(BaseHTTPRequestHandler):
    # a client that sends half a request must not hold its thread forever
    timeout = 10
    server: Server

    def do_GET(self) -> None:
        self.answer(write=False)

    def do_POST(self) -> None:
        self.answer(write=True)

    def answer(self, write: bool) -> None:
        url = urlsplit(self.path)
        # another name for this address means a web page that pointed its own domain here
        if self.headers.get("Host") != self.server.host:
            return self.reply(403, {"error": "wrong host"})
        if not write and url.path == PAGE_PATH:
            return self.send(200, "text/html; charset=utf-8", self.server.page)
        # browsers send no Origin on a page's own reads
        if write and self.headers.get("Origin") != self.server.origin:
            return self.reply(403, {"error": "wrong origin"})
        try:
            if write and url.path == "/api/session":
                if not self.server.use_code(self.body().get("code")):
                    return self.reply(401, {"error": "the code is used up or expired"})
                return self.reply(200, {"secret": self.server.secret})
            given = self.headers.get(SECRET_HEADER) or ""
            if not hmac.compare_digest(given.encode("utf-8", "replace"), self.server.secret.encode()):
                return self.reply(401, {"error": "wrong secret"})
            result = self.write(url.path, self.body()) if write else self.read(url.path, parse_qs(url.query))
        except BadRequest as exc:
            return self.reply(400, {"error": str(exc)})
        except Failure as exc:
            return self.reply(409, {"error": str(exc)})
        except (sqlite3.Error, OSError) as exc:
            return self.reply(500, {"error": f"The task store can't be used: {exc}"})
        self.reply(404 if result is None else 200, {"error": "no such address"} if result is None else result)

    def body(self) -> dict:
        try:
            length = int(self.headers.get("Content-Length") or 0)
        except ValueError:
            length = -1
        if not 0 <= length <= MAX_BODY:
            raise BadRequest("the text is too long")
        try:
            value = json.loads(self.rfile.read(length) or b"{}")
        except ValueError:
            value = None
        if not isinstance(value, dict):
            raise BadRequest("not a JSON object")
        return value

    def read(self, path: str, query: dict) -> dict | None:
        if path == "/api/server":
            return {"version": self.server.version}
        if path == "/api/tasks":
            data = self.server.store.snapshot()
            mark = hashlib.sha256(json.dumps(data).encode()).hexdigest()
            return {"mark": mark} if query.get("have") == [mark] else {"mark": mark, **data}
        return None

    def write(self, path: str, body: dict) -> dict | None:
        store = self.server.store
        if path == "/api/task":
            return {"id": store.add_task(body.get("key"), body.get("title"), body.get("project"))}
        if path == "/api/note":
            store.add_note(body.get("key"), body.get("task"), body.get("text"))
        elif path == "/api/state":
            store.set_state(body.get("task"), body.get("state"))
        elif path == "/api/draft":
            store.save_draft(body.get("name"), body.get("text"))
        elif path == "/api/code":
            return {"code": self.server.new_code()}
        elif path == "/api/stop":
            # shutdown waits for the loop that this request came from
            threading.Thread(target=self.server.shutdown).start()
        else:
            return None
        return {}

    def reply(self, status: int, value: dict) -> None:
        self.send(status, "application/json", json.dumps(value).encode())

    def send(self, status: int, kind: str, body: bytes) -> None:
        self.send_response(status)
        for name, value in (("Content-Type", kind), ("Content-Length", str(len(body))), ("Cache-Control", "no-store"),
                            ("Content-Security-Policy", self.server.policy), ("Referrer-Policy", "no-referrer"),
                            ("X-Content-Type-Options", "nosniff")):
            self.send_header(name, value)
        self.end_headers()
        # the page may be gone by now
        with contextlib.suppress(ConnectionError):
            self.wfile.write(body)

    def log_message(self, *args) -> None:
        """Nothing is logged: requests carry customer text."""


def serve() -> int:
    os.umask(0o077)
    lock = take_server_lock(LOCK_WAIT_SECONDS)
    if lock is None:
        raise Failure("The task server is busy and does not answer.")
    with lock:
        server = Server(Store(data_dir() / "tasks.db"), Path(__file__).resolve())
        write_atomic(data_dir() / "server.json", json.dumps({"port": server.port, "secret": server.secret}))
        server.serve_forever()
        server.server_close()
    return 0


# --- talking to the server ---------------------------------------------------------------------


def ask_server(info: dict, method: str, path: str) -> dict | None:
    """The server's answer, or None when it gives no good one."""
    host = f"127.0.0.1:{info['port']}"
    connection = http.client.HTTPConnection("127.0.0.1", info["port"], timeout=3)
    try:
        connection.request(method, path, headers={SECRET_HEADER: info["secret"], "Origin": f"http://{host}"})
        response = connection.getresponse()
        value = json.loads(response.read())
    except (OSError, http.client.HTTPException, ValueError):
        return None
    finally:
        connection.close()
    return value if response.status == 200 and isinstance(value, dict) else None


def running_server() -> dict | None:
    lock = take_server_lock(0)
    if lock:
        # nobody holds it, so server.json is from a dead one and its port may be somebody else's
        lock.close()
        return None
    return read_json(data_dir() / "server.json")


def ensure_server() -> dict:
    """Port and secret of a server that runs the code on disk. The caller holds the open lock."""
    script = server_script()
    old = running_server()
    if old:
        answer = ask_server(old, "GET", "/api/server")
        if answer and answer.get("version") == code_version(script):
            return old
        ask_server(old, "POST", "/api/stop")
    # a daemon that keeps a session's variables would act as that session later
    env = {k: v for k, v in os.environ.items() if not k.startswith(("AGTERM", "AGT_", "ZMX_"))}
    with open_private("server.log", os.O_TRUNC) as err:
        child = subprocess.Popen([sys.executable, str(script), "serve"], stdin=subprocess.DEVNULL,
                                 stdout=subprocess.DEVNULL, stderr=err, env=env, cwd="/", start_new_session=True)
    deadline = time.monotonic() + START_SECONDS
    while time.monotonic() < deadline:
        info = read_json(data_dir() / "server.json")
        if info and info != old and ask_server(info, "GET", "/api/server"):
            return info
        if child.poll() is not None:
            break
        time.sleep(0.03)
    lines = (data_dir() / "server.log").read_text().strip().splitlines()
    raise Failure(lines[-1] if lines else "The task server did not start.")


# --- the row in agterm -------------------------------------------------------------------------


def agterm(*args: str) -> str:
    res = agtermctl(*args)
    if res is None:
        raise Failure("agtermctl was not found or did not answer.")
    if res.returncode != 0:
        raise Failure((res.stderr or res.stdout).strip() or f"agtermctl {args[0]} failed")
    return res.stdout


def sessions() -> list[dict]:
    """Every session of every open window, with its window's id."""
    found = []
    for window in json.loads(agterm("window", "list", "--json"))["result"]["windows"]:
        if not window.get("open"):
            continue
        # without --window, tree covers only the frontmost one
        tree = json.loads(agterm("tree", "--json", "--window", window["id"]))["result"]["tree"]
        found += [{**s, "window": window["id"]} for w in tree["workspaces"] for s in w["sessions"]]
    return found


def list_rows(everything: list[dict]) -> list[dict]:
    """The rows that show this list, with the address and title of their page."""
    rows = []
    for session in everything:
        pages = session.get("htmlOverlays") or [{}]
        page = pages[0].get("page") or ""
        if session.get("content") == "page" and not session.get("remoteHost") \
                and re.match(rf"http://127\.0\.0\.1:\d+{PAGE_PATH}(#|$)", page):
            rows.append({**session, "page": page, "page_title": pages[0].get("title") or "",
                         "page_state": pages[0].get("state")})
    return rows


def connected(row: dict, server: dict) -> bool:
    return (row["page"].startswith(f"http://127.0.0.1:{server['port']}/") and row["page_state"] != "failed"
            and row["page_title"] != TITLE_OFFLINE)


def new_row(server: dict, target: str, window: str, follow: bool) -> str:
    """Open the list in a new row right after `target`; returns the row's id."""
    answer = ask_server(server, "POST", "/api/code")
    if not answer:
        raise Failure("The task server does not answer.")
    # agterm saves this address, so it holds a code that is used up a moment later, never the secret
    url = f"http://127.0.0.1:{server['port']}{PAGE_PATH}#{answer['code']}"
    done = json.loads(agterm("session", "overlay", "open", "--url", url, "--page", "--js", "--chromeless", "--json",
                             *(["--target", target] if target else []), *(["--window", window] if window else []),
                             *(["--follow"] if follow else [])))
    row = done["result"]["id"]
    agterm("session", "rename", "Tasks", "--target", row, *(["--window", window] if window else []))
    return row


def close_stale(rows: list[dict], everything: list[dict]) -> None:
    for row in rows:
        # closing a row closes its companions too
        if row["page_title"] == TITLE_UNSAVED or any(s.get("parent") == row["id"] for s in everything):
            continue
        agterm("session", "close", "--target", row["id"], "--window", row["window"])


def show(session: dict) -> None:
    agterm("session", "select", "--target", session["id"], "--window", session["window"])
    # selecting a session does not raise its window
    agterm("window", "select", session["window"])


def way_back(row: dict, everything: list[dict]) -> dict | None:
    """The session the user came from."""
    origin = read_json(data_dir() / "origin.json") or {}
    others = [s for s in everything if s["id"] != row["id"]]
    # the saved one counts while the row was not left and selected again since; it may be in another window
    if origin.get("at", 0) + 2 >= row.get("lastSelectedAt", 0):
        for session in others:
            if session["id"] == origin.get("session"):
                return session
    here = [s for s in others if s["window"] == row["window"] and s.get("lastSelectedAt")]
    return max(here, key=lambda s: s["lastSelectedAt"], default=None)


def open_list(caller: str, window: str, go_back: bool) -> None:
    """Show the list. `caller` is the session it is opened from; from the list itself, `go_back` leaves it."""
    with locked("open.lock"):
        server = ensure_server()
        everything = sessions()
        rows = list_rows(everything)
        good = [r for r in rows if connected(r, server)]
        stale = [r for r in rows if r not in good]
        here = next((r for r in good if r["id"] == caller), None)
        if here and go_back:
            back = way_back(here, everything)
            if back:
                show(back)
            return
        if caller and caller not in [r["id"] for r in rows]:
            write_atomic(data_dir() / "origin.json", json.dumps({"session": caller, "at": time.time()}))
        if good:
            show(good[0])
        else:
            # after the stale row, so the new one takes its place in the sidebar
            place = {"id": stale[0]["id"], "window": stale[0]["window"]} if stale else {"id": caller, "window": window}
            new_row(server, place["id"], place["window"], follow=True)
            if place["window"]:
                agterm("window", "select", place["window"])
        close_stale(stale, everything)


# --- commands ----------------------------------------------------------------------------------


def in_agterm() -> bool:
    """Whether agterm or one of its sessions runs this; also points agtermctl at that agterm."""
    if os.environ.get("AGT_SOCKET"):
        os.environ["AGTERM_SOCKET"] = os.environ["AGT_SOCKET"]
        return True
    return bool(os.environ.get("AGTERM_SESSION_ID"))


def need_agterm() -> None:
    if not in_agterm():
        raise Failure("The task list opens only inside agterm.")


def open_command() -> int:
    need_agterm()
    if not data_dir().is_dir():
        raise Failure("The task list is not set up. Run /agterm:tasks first.")
    env = os.environ.get
    if env("AGT_SOCKET"):
        open_list(env("AGT_SESSION_ID", ""), env("AGT_WINDOW_ID", ""), go_back=True)
    else:
        open_list(env("AGTERM_SESSION_ID", ""), "", go_back=False)
    return 0


def launched() -> int:
    """Replace the row agterm restored: its port and code are from before."""
    if not data_dir().is_dir() or not in_agterm():
        return 0
    with locked("open.lock"):
        server = ensure_server()
        everything = sessions()
        rows = list_rows(everything)
        if rows:
            first = next((r for r in rows if r.get("active")), rows[0])
            new_row(server, first["id"], first["window"], follow=bool(first.get("active")))
            close_stale(rows, everything)
    return 0


def add_command(conf: Path) -> str:
    """Make keymap.conf hold the Tasks command; returns what to tell the user, if anything."""
    old = read_conf(conf)
    run = f"python3 {shell_path(server_script())} open"
    ours = re.compile(r'python3 (?:"[^"]*/tasks\.py"|\S*/tasks\.py) open$')
    present = [line for line in old.splitlines() if re.match(r'command\s+"Tasks"(\s|$)', line)]
    if present:
        if not any(ours.search(line) for line in present):
            return f'{conf} already has another command named "Tasks", so the list got no command'
        # only the path is replaced, so a shortcut the user changed or removed stays that way
        new = "\n".join(ours.sub(lambda _: run, line) if line in present else line for line in old.split("\n"))
        if new != old:
            write_keymap(conf, new)
            return f"updated the Tasks command in {conf}"
        return ""

    # the user's own lines may have errors already; only new ones count
    before = set(keymap_errors(old).splitlines())
    errors: set[str] = set()
    for shortcut in (f"{SHORTCUT} ", ""):
        new = with_line(old, f"{COMMAND} {shortcut}--error-hud {run}", COMMAND_COMMENT, lambda line: False)
        errors = set(keymap_errors(new).splitlines()) - before
        if not errors:
            write_keymap(conf, new)
            if shortcut:
                return f"added the Tasks command to {conf}, shortcut {SHORTCUT}"
            return f"added the Tasks command to {conf} without a shortcut, because {SHORTCUT} is taken"
    return f"left {conf} alone, so the list has no command: {'; '.join(sorted(errors))}"


def setup() -> int:
    need_agterm()
    folder = data_dir()
    folder.mkdir(parents=True, exist_ok=True)
    folder.chmod(0o700)
    hooks = conf_path("hooks.conf")
    if add_hooks(hooks, [("app.launched", server_script(), "launched", HOOK_COMMENT)]):
        print(f"added the hook line to {hooks}")
        agtermctl("hooks", "reload")
    said = add_command(conf_path("keymap.conf"))
    if said:
        print(said)
    open_list(os.environ.get("AGTERM_SESSION_ID", ""), "", go_back=False)
    print("opened the task list")
    return 0


def main(argv: list[str]) -> int:
    commands = {"setup": setup, "open": open_command, "launched": launched, "serve": serve}
    if len(argv) != 2 or argv[1] not in commands:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    try:
        return commands[argv[1]]()
    except Failure as exc:
        print(exc, file=sys.stderr)
    except (OSError, sqlite3.Error, ValueError, KeyError) as exc:
        print(f"The task list failed: {exc!r}", file=sys.stderr)
    # agterm shows a banner for a failing hook, and the next press of the shortcut says what is wrong
    return 0 if argv[1] == "launched" else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv))
