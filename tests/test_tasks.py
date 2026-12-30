#!/usr/bin/env python3
"""Checks for tasks.py: the store, a real server on a temporary store, and agterm played by a fake agtermctl."""

from __future__ import annotations

import contextlib
import http.client
import io
import json
import os
import re
import shutil
import signal
import sqlite3
import subprocess
import sys
import tempfile
import threading
import time
import unittest
from pathlib import Path
from unittest import mock

SCRIPT = Path(__file__).resolve().parent.parent / "plugins" / "agterm" / "scripts" / "tasks.py"
sys.path.insert(0, str(SCRIPT.parent))
import tasks  # noqa: E402

# Plays agterm: keeps its windows in a JSON file and logs each call.
FAKE = '''#!{python} -ES
import fcntl, json, sys
base, args = "{base}", sys.argv[1:]
lock = open(base + "/fake.lock", "a"); fcntl.flock(lock, fcntl.LOCK_EX)
with open(base + "/calls.log", "a") as f: f.write(" ".join(args) + "\\n")
app = json.load(open(base + "/app.json"))
def opt(name): return args[args.index(name) + 1] if name in args else None
def save(): json.dump(app, open(base + "/app.json", "w"))
def reply(result): print(json.dumps({{"ok": True, "result": result}}))
every = [(w, s) for w in app["windows"] for s in w["sessions"]]
find = lambda i: next((ws for ws in every if ws[1]["id"] == i), None)
verb = args[:3] if args[:2] == ["session", "overlay"] else args[:2]
if verb == ["window", "list"]: reply({{"windows": [{{"id": w["id"], "open": w["open"]}} for w in app["windows"]]}})
elif args[0] == "tree":
    w = next(w for w in app["windows"] if w["id"] == opt("--window"))
    reply({{"tree": {{"workspaces": [{{"sessions": w["sessions"]}}]}}}})
elif verb == ["session", "overlay", "open"]:
    found = find(opt("--target"))
    if not found: sys.exit("error: no such session")
    w, target = found
    app["next"] = app.get("next", 0) + 1
    new = {{"id": "row-%d" % app["next"], "content": "page",
           "htmlOverlays": [{{"page": opt("--url"), "title": "Tasks", "state": "loaded"}}]}}
    w["sessions"].insert(w["sessions"].index(target) + 1, new)
    if "--follow" in args:
        for s in w["sessions"]: s["active"] = s is new
    save(); reply({{"id": new["id"]}})
elif verb == ["session", "select"]:
    w, chosen = find(opt("--target"))
    for s in w["sessions"]: s["active"] = s is chosen
    save()
elif verb == ["session", "close"]:
    w, gone = find(opt("--target")); w["sessions"].remove(gone); save()
elif verb == ["keymap", "check"]:
    text = open(args[2]).read()
    if "nonsense" in text: print("line 1: nonsense"); sys.exit(1)
    if app.get("taken") and "Tasks\\" cmd+shift+k" in text:
        print("line 1: nonsense" if "nonsense" in text else "custom command 'Tasks' shortcut 'cmd+shift+k' conflicts with a built-in; keybind dropped")
        sys.exit(1)
'''


class Sandbox(unittest.TestCase):
    def setUp(self) -> None:
        self.tmp = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        env = {"XDG_STATE_HOME": str(self.tmp / "state"), "XDG_CONFIG_HOME": str(self.tmp / "config"),
               "HOME": str(self.tmp), "AGTERMCTL": str(self.tmp / "agtermctl")}
        patcher = mock.patch.dict(os.environ, env)
        patcher.start()
        self.addCleanup(patcher.stop)
        for name in [n for n in os.environ if n.startswith(("AGTERM_", "AGT_"))]:
            del os.environ[name]
        self.data = tasks.data_dir()
        self.data.mkdir(parents=True, mode=0o700)
        self.db = self.data / "tasks.db"

    def request(self, info: dict, method: str, path: str, body: dict | None = None, **headers) -> tuple[int, str]:
        """One request as the page sends it; a header given as None is left out."""
        host = f"127.0.0.1:{info['port']}"
        full = {"Host": host, "X-Tasks-Secret": info["secret"]}
        if method == "POST":
            full["Origin"] = f"http://{host}"
        full.update({k.replace("_", "-"): v for k, v in headers.items()})
        connection = http.client.HTTPConnection("127.0.0.1", info["port"], timeout=10)
        try:
            connection.putrequest(method, path, skip_host=True)
            data = json.dumps(body or {}).encode() if method == "POST" else b""
            for name, value in {**full, "Content-Length": str(len(data))}.items():
                if value is not None:
                    connection.putheader(name, value)
            connection.endheaders(data)
            response = connection.getresponse()
            return response.status, response.read().decode()
        finally:
            connection.close()

    def post(self, info: dict, path: str, **body) -> dict:
        status, text = self.request(info, "POST", path, body)
        self.assertEqual(status, 200, text)
        return json.loads(text)

    def tasks(self, info: dict) -> dict:
        status, text = self.request(info, "GET", "/api/tasks")
        self.assertEqual(status, 200, text)
        return json.loads(text)


class TestStore(Sandbox):
    def dump(self) -> list[str]:
        with contextlib.closing(sqlite3.connect(self.db)) as db:
            return list(db.iterdump()) + [str(db.execute("PRAGMA user_version").fetchone())]

    def test_numbers_are_never_reused(self) -> None:
        store = tasks.Store(self.db)
        self.assertEqual([store.add_task(k, "t", "web") for k in "abc"], [1, 2, 3])
        with contextlib.closing(sqlite3.connect(self.db)) as db:
            db.execute("DELETE FROM tasks WHERE id = 3")
            db.commit()
        self.assertEqual(store.add_task("d", "t", "web"), 4)

    def test_a_repeated_save_makes_one_task_and_one_note(self) -> None:
        store = tasks.Store(self.db)
        self.assertEqual(store.add_task("a", "t", "web"), store.add_task("a", "t", "web"))
        store.add_note("n", 1, "hi")
        store.add_note("n", 1, "hi")
        [task] = store.snapshot()["tasks"]
        self.assertEqual([n["text"] for n in task["notes"]], ["hi"])

    def test_parallel_writers_lose_nothing(self) -> None:
        tasks.Store(self.db)
        code = ("import sys; sys.path.insert(0, sys.argv[1]); import tasks, pathlib\n"
                "s = tasks.Store(pathlib.Path(sys.argv[2]))\n"
                "for i in range(25):\n"
                "    n = s.add_task('%s-%d' % (sys.argv[3], i), 't', 'web'); s.add_note('%s-%d' % (sys.argv[3], i), n, 'x')\n"
                "    s.add_task('shared-%d' % i, 't', 'web')")
        writers = [subprocess.Popen([sys.executable, "-c", code, str(SCRIPT.parent), str(self.db), str(n)])
                   for n in range(4)]
        self.assertEqual([w.wait(60) for w in writers], [0] * 4)
        rows = tasks.Store(self.db).snapshot()["tasks"]
        self.assertEqual(len(rows), 4 * 25 + 25)
        self.assertEqual(sum(len(r["notes"]) for r in rows), 4 * 25)

    def test_an_older_store_moves_up(self) -> None:
        store = tasks.Store(self.db)
        store.add_task("a", "kept", "web")
        with mock.patch.object(tasks, "MIGRATIONS", tasks.MIGRATIONS + [("ALTER TABLE tasks ADD COLUMN agent TEXT",)]):
            newer = tasks.Store(self.db)
            self.assertEqual(newer.snapshot()["tasks"][0]["title"], "kept")
            newer.add_task("b", "new", "web")
        self.assertIn("agent", "".join(self.dump()))
        before = self.dump()
        # the server that still runs the older code must not write either
        with self.assertRaisesRegex(tasks.Failure, "newer version"):
            store.add_task("c", "t", "web")
        self.assertEqual(self.dump(), before)

    def test_a_failed_step_changes_nothing(self) -> None:
        tasks.Store(self.db).add_task("a", "t", "web")
        before = self.dump()
        with mock.patch.object(tasks, "MIGRATIONS", tasks.MIGRATIONS + [("CREATE TABLE x (a)", "nonsense")]):
            with self.assertRaises(sqlite3.Error):
                tasks.Store(self.db)
        self.assertEqual(self.dump(), before)

    def test_a_newer_store_is_refused_unchanged(self) -> None:
        with contextlib.closing(sqlite3.connect(self.db)) as db:
            db.execute("CREATE TABLE future (x)")
            db.execute("PRAGMA user_version = 99")
            db.commit()
        before = self.db.read_bytes()
        with self.assertRaisesRegex(tasks.Failure, "newer version"):
            tasks.Store(self.db)
        self.assertEqual(self.db.read_bytes(), before)


class ServerCase(Sandbox):
    def start(self) -> tuple[subprocess.Popen, dict]:
        """The real server in its own process."""
        old = tasks.read_json(self.data / "server.json")
        child = subprocess.Popen([sys.executable, str(SCRIPT), "serve"], stderr=subprocess.PIPE, text=True)
        self.addCleanup(child.stderr.close)
        self.addCleanup(child.wait)
        self.addCleanup(child.kill)
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            info = tasks.read_json(self.data / "server.json")
            if info and info != old:
                return child, info
            time.sleep(0.02)
        self.fail("the server did not start")


class TestServer(ServerCase):
    def test_a_task_goes_through_its_life(self) -> None:
        _, info = self.start()
        self.assertEqual(self.tasks(info)["project"], "general")
        self.assertEqual(self.post(info, "/api/task", key="a", title=" Write it ", project="web")["id"], 1)
        self.post(info, "/api/note", key="n", task=1, text="line\nhttps://example.com")
        for state in ("needs", "waiting", "done", "left"):
            self.post(info, "/api/state", task=1, state=state)
            [task] = self.tasks(info)["tasks"]
            self.assertEqual((task["title"], task["project"], task["state"]), ("Write it", "web", state))
        self.assertEqual([n["text"] for n in task["notes"]], ["line\nhttps://example.com"])
        self.assertEqual(self.post(info, "/api/task", key="b", title="Next", project="api")["id"], 2)
        self.assertEqual(self.tasks(info)["project"], "api")

    def test_bad_data_is_refused(self) -> None:
        _, info = self.start()
        for path, body in (("/api/task", {"key": "a", "title": " ", "project": "web"}),
                           ("/api/task", {"title": "x", "project": "web"}),
                           ("/api/note", {"key": "a", "task": 9, "text": "x"}),
                           ("/api/state", {"task": 9, "state": "done"}),
                           ("/api/state", {"task": 9, "state": "gone"}),
                           ("/api/draft", {"name": "other", "text": "x"})):
            self.assertEqual(self.request(info, "POST", path, body)[0], 400, (path, body))
        self.assertEqual(self.request(info, "POST", "/api/nothing")[0], 404)
        self.assertEqual(self.request(info, "POST", "/api/task", Content_Length="999999999")[0], 400)

    def test_everything_survives_a_killed_server(self) -> None:
        child, info = self.start()
        self.post(info, "/api/task", key="a", title="Kept", project="web")
        self.post(info, "/api/note", key="n", task=1, text="a note")
        self.post(info, "/api/draft", name="new", text="half a ta")
        self.post(info, "/api/draft", name="note:1", text="half a no")
        child.send_signal(signal.SIGKILL)
        child.wait()
        _, again = self.start()
        data = self.tasks(again)
        self.assertEqual((data["tasks"][0]["title"], data["tasks"][0]["notes"][0]["text"]), ("Kept", "a note"))
        self.assertEqual(data["drafts"], {"new": "half a ta", "note:1": "half a no"})
        # saving the text ends its draft
        self.post(again, "/api/task", key="b", title="half a task", project="web")
        self.post(again, "/api/note", key="m", task=1, text="half a note")
        self.assertEqual(self.tasks(again)["drafts"], {})
        self.assertEqual(self.request(again, "GET", "/api/tasks", X_Tasks_Secret=info["secret"])[0], 401)

    def test_unchanged_tasks_are_not_sent_again(self) -> None:
        _, info = self.start()
        self.post(info, "/api/task", key="a", title="t", project="web")
        mark = self.tasks(info)["mark"]
        self.assertEqual(json.loads(self.request(info, "GET", f"/api/tasks?have={mark}")[1]), {"mark": mark})
        self.post(info, "/api/state", task=1, state="done")
        self.assertIn("tasks", json.loads(self.request(info, "GET", f"/api/tasks?have={mark}")[1]))

    def test_requests_that_must_get_nothing(self) -> None:
        _, info = self.start()
        self.post(info, "/api/task", key="a", title="customer text", project="web")
        port, body = info["port"], {"key": "b", "title": "x", "project": "web"}
        code = self.post(info, "/api/code")["code"]
        cases = [
            ("a foreign host on a read", "GET", "/api/tasks", None, {"Host": "evil.example"}, 403),
            ("localhost instead of the address", "GET", "/api/tasks", None, {"Host": f"localhost:{port}"}, 403),
            ("a foreign host on a write", "POST", "/api/task", body, {"Host": f"evil.example:{port}"}, 403),
            ("a foreign host on the page", "GET", tasks.PAGE_PATH, None, {"Host": "evil.example"}, 403),
            ("no origin on a write", "POST", "/api/task", body, {"Origin": None}, 403),
            ("a foreign origin on a write", "POST", "/api/task", body, {"Origin": "https://evil.example"}, 403),
            ("another port's origin", "POST", "/api/task", body, {"Origin": "http://127.0.0.1:1"}, 403),
            ("a foreign origin with a good code", "POST", "/api/session", {"code": code},
             {"Origin": "https://evil.example"}, 403),
            ("no secret on a read", "GET", "/api/tasks", None, {"X-Tasks-Secret": None}, 401),
            ("no secret on a write", "POST", "/api/task", body, {"X-Tasks-Secret": None}, 401),
            ("a wrong secret", "GET", "/api/tasks", None, {"X-Tasks-Secret": "x" * 43}, 401),
            ("no secret for a code", "POST", "/api/code", None, {"X-Tasks-Secret": None}, 401),
            ("no secret for a stop", "POST", "/api/stop", None, {"X-Tasks-Secret": None}, 401),
            ("a made-up code", "POST", "/api/session", {"code": "nope"}, {}, 401),
            ("no code", "POST", "/api/session", {}, {}, 401),
        ]
        for what, method, path, data, headers, status in cases:
            with self.subTest(what):
                got, text = self.request(info, method, path, data, **headers)
                self.assertEqual(got, status)
                self.assertNotIn("customer text", text)
                self.assertNotIn(info["secret"], text)
        self.assertEqual(len(self.tasks(info)["tasks"]), 1)

        # the code itself was never spent by the refused request, and it works once
        self.assertEqual(self.post(info, "/api/session", code=code), {"secret": info["secret"]})
        self.assertEqual(self.request(info, "POST", "/api/session", {"code": code})[0], 401)
        # the page holds no data, and only its own script may run
        status, page = self.request(info, "GET", tasks.PAGE_PATH, X_Tasks_Secret=None)
        self.assertEqual(status, 200)
        self.assertNotIn("customer text", page)
        self.assertNotIn(info["secret"], page)

    def test_an_expired_code_is_refused(self) -> None:
        with mock.patch.object(tasks, "CODE_SECONDS", 0):
            server = tasks.Server(tasks.Store(self.db), SCRIPT)
            self.addCleanup(server.server_close)
            threading.Thread(target=server.serve_forever, daemon=True).start()
            self.addCleanup(server.shutdown)
            info = {"port": server.port, "secret": server.secret}
            code = self.post(info, "/api/code")["code"]
            self.assertEqual(self.request(info, "POST", "/api/session", {"code": code})[0], 401)

    def test_only_the_user_can_read_the_files(self) -> None:
        _, info = self.start()
        self.post(info, "/api/task", key="a", title="t", project="web")
        # a write that is still open shows the side file's mode
        with contextlib.closing(sqlite3.connect(self.db)) as db:
            db.execute("UPDATE tasks SET title = 'u'")
            modes = {p.name: p.stat().st_mode & 0o777 for p in self.data.iterdir()}
        self.assertIn("tasks.db-journal", modes)
        self.assertEqual(set(modes.values()), {0o600}, modes)

    def test_a_second_server_gives_up(self) -> None:
        self.start()
        with mock.patch.object(tasks, "LOCK_WAIT_SECONDS", 0), self.assertRaises(tasks.Failure):
            tasks.serve()


class AgtermCase(ServerCase):
    def setUp(self) -> None:
        super().setUp()
        fake = Path(os.environ["AGTERMCTL"])
        fake.write_text(FAKE.format(python=sys.executable, base=self.tmp))
        fake.chmod(0o755)
        self.app(self.window("w1", {"id": "s1", "active": True}, {"id": "s2"}))
        os.environ.update(AGT_SOCKET="/tmp/agterm.sock", AGT_SESSION_ID="s1", AGT_WINDOW_ID="w1")
        self.addCleanup(self.stop)

    def stop(self) -> None:
        info = tasks.running_server()
        if info:
            tasks.ask_server(info, "POST", "/api/stop")
            lock = tasks.take_server_lock(5)
            self.assertIsNotNone(lock, "the server did not stop")
            lock.close()

    @staticmethod
    def window(name: str, *sessions: dict, is_open: bool = True) -> dict:
        return {"id": name, "open": is_open, "sessions": list(sessions)}

    @staticmethod
    def page(name: str, url: str, title: str = "Tasks", state: str = "loaded", **more) -> dict:
        return {"id": name, "content": "page", "htmlOverlays": [{"page": url, "title": title, "state": state}], **more}

    def app(self, *windows: dict, **more) -> None:
        (self.tmp / "app.json").write_text(json.dumps({"windows": list(windows), **more}))

    def rows(self) -> dict[str, list[str]]:
        app = json.loads((self.tmp / "app.json").read_text())
        return {w["id"]: [s["id"] for s in w["sessions"]] for w in app["windows"]}

    def calls(self, start: str = "") -> list[str]:
        """The calls since the last look."""
        log = self.tmp / "calls.log"
        lines = log.read_text().splitlines() if log.exists() else []
        log.write_text("")
        return [line for line in lines if line.startswith(start)]

    def run_main(self, command: str) -> tuple[int, str, str]:
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = tasks.main(["tasks.py", command])
        return code, out.getvalue(), err.getvalue()

    def press(self) -> None:
        self.assertEqual(self.run_main("open"), (0, "", ""))

    def info(self) -> dict:
        return tasks.read_json(self.data / "server.json")


class TestOpen(AgtermCase):
    def test_starts_the_server_and_reuses_it(self) -> None:
        self.press()
        first = self.info()
        self.assertEqual(self.rows(), {"w1": ["s1", "row-1", "s2"]})
        calls = self.calls()
        [opened] = [c for c in calls if c.startswith("session overlay open")]
        self.assertRegex(opened, rf"--url http://127\.0\.0\.1:{first['port']}/agterm-tasks#[\w-]+ --page --js "
                                 r"--chromeless --json --target s1 --window w1 --follow --socket /tmp/agterm.sock$")
        self.assertNotIn(first["secret"], "\n".join(calls))
        self.assertIn("window select w1 --socket /tmp/agterm.sock", calls)

        self.press()
        self.assertEqual(self.info(), first)
        self.assertEqual(self.calls("session overlay open"), [])
        self.assertEqual(self.rows(), {"w1": ["s1", "row-1", "s2"]})

    def test_the_secret_is_in_no_command_line_or_log(self) -> None:
        self.press()
        secret = self.info()["secret"]
        shown = subprocess.run(["ps", "-axww", "-o", "command"], capture_output=True, text=True).stdout
        self.assertIn(f"{SCRIPT} serve", shown)
        self.assertNotIn(secret, shown)
        self.assertNotIn(secret, (self.tmp / "app.json").read_text())
        holds = [p.name for p in self.data.iterdir() if secret.encode() in p.read_bytes()]
        self.assertEqual(holds, ["server.json"])

    def test_the_server_forgets_the_session_that_started_it(self) -> None:
        with mock.patch.object(tasks.subprocess, "Popen", wraps=subprocess.Popen) as popen:
            os.environ["AGTERM_PANE_ID"] = "p"
            self.press()
        [env] = [c.kwargs["env"] for c in popen.call_args_list if "serve" in c.args[0]]
        self.assertEqual([k for k in env if k.startswith(("AGTERM", "AGT_"))], [])
        self.assertIn("XDG_STATE_HOME", env)

    def test_replaces_an_outdated_server(self) -> None:
        self.press()
        old = self.info()
        with mock.patch.object(tasks, "code_version", return_value="newer code"):
            self.press()
        new = self.info()
        self.assertNotEqual(old["secret"], new["secret"])
        self.assertIsNone(tasks.ask_server(old, "GET", "/api/server"))
        self.assertIsNotNone(tasks.ask_server(new, "GET", "/api/server"))
        # its row moved to the new server
        self.assertEqual(self.rows(), {"w1": ["s1", "row-2", "s2"]})

    def test_starts_a_new_server_after_a_crash(self) -> None:
        child, old = self.start()
        child.kill()
        child.wait()
        self.press()
        self.assertNotEqual(self.info(), old)

    def test_two_calls_at_once_leave_one_server_and_one_row(self) -> None:
        both = [subprocess.Popen([sys.executable, str(SCRIPT), "open"]) for _ in range(2)]
        self.assertEqual([p.wait(30) for p in both], [0, 0])
        self.assertEqual(self.rows(), {"w1": ["s1", "row-1", "s2"]})
        shown = subprocess.run(["ps", "-axEww", "-o", "command"], capture_output=True, text=True).stdout
        if str(self.tmp) in shown:  # macOS shows the environment, which tells this test's servers from others
            self.assertEqual(len(re.findall(rf"tasks\.py serve .*{re.escape(str(self.tmp))}", shown)), 1)

    def test_finds_the_row_in_another_window(self) -> None:
        self.press()
        url = f"http://127.0.0.1:{self.info()['port']}/agterm-tasks"
        self.app(self.window("w1", {"id": "s1"}), self.window("w2", {"id": "s3"}, self.page("row", url)),
                 self.window("w3", self.page("closed", url), is_open=False))
        self.calls()
        self.press()
        self.assertEqual([c.split(" --socket")[0] for c in self.calls() if " select " in c],
                         ["session select --target row --window w2", "window select w2"])

        # pressed on the row, it goes back to the session in the first window
        os.environ.update(AGT_SESSION_ID="row", AGT_WINDOW_ID="w2")
        self.press()
        self.assertEqual([c.split(" --socket")[0] for c in self.calls() if " select " in c],
                         ["session select --target s1 --window w1", "window select w1"])

    def test_goes_back_to_the_last_session_when_the_row_was_clicked(self) -> None:
        self.press()
        url, now = f"http://127.0.0.1:{self.info()['port']}/agterm-tasks", time.time()
        self.app(self.window("w1", {"id": "s1", "lastSelectedAt": now + 50}, {"id": "s2", "lastSelectedAt": now + 100},
                             self.page("row", url, lastSelectedAt=now + 100)))
        os.environ["AGT_SESSION_ID"] = "row"
        self.calls()
        self.press()
        self.assertIn("--target s2", self.calls("session select")[0])

    def test_replaces_a_stale_row_in_its_place(self) -> None:
        self.app(self.window("w1", {"id": "s1"}, {"id": "s2"}),
                 self.window("w2", {"id": "s3"}, self.page("old", "http://127.0.0.1:9/agterm-tasks#x", state="failed"),
                             {"id": "s4"}, self.page("other", "http://127.0.0.1:9/docs")))
        self.press()
        self.assertEqual(self.rows(), {"w1": ["s1", "s2"], "w2": ["s3", "row-1", "s4", "other"]})
        self.assertIn("window select w2 --socket /tmp/agterm.sock", self.calls())

    def test_a_row_that_lost_its_connection_is_stale(self) -> None:
        self.press()
        url = f"http://127.0.0.1:{self.info()['port']}/agterm-tasks"
        self.app(self.window("w1", {"id": "s1"}, self.page("old", url, title=tasks.TITLE_OFFLINE)))
        self.press()
        self.assertEqual(self.rows(), {"w1": ["s1", "row-1"]})

    def test_keeps_a_stale_row_with_unsaved_text_or_companions(self) -> None:
        stale = "http://127.0.0.1:9/agterm-tasks"
        self.app(self.window("w1", {"id": "s1"}, self.page("unsaved", stale, title=tasks.TITLE_UNSAVED),
                             self.page("parent", stale), {"id": "s2", "parent": "parent"}, self.page("gone", stale)))
        self.press()
        self.assertEqual(self.rows(), {"w1": ["s1", "unsaved", "row-1", "parent", "s2"]})

    def test_the_page_uses_the_titles_that_open_looks_for(self) -> None:
        page = tasks.page_file(SCRIPT).read_text()
        self.assertIn(f"'{tasks.TITLE_UNSAVED}'", page)
        self.assertIn(f"'{tasks.TITLE_OFFLINE}'", page)
        self.assertNotIn("innerHTML", page)

    def test_says_why_the_server_did_not_start(self) -> None:
        with contextlib.closing(sqlite3.connect(self.db)) as db:
            db.execute("PRAGMA user_version = 99")
        code, _, err = self.run_main("open")
        self.assertEqual(code, 1)
        self.assertIn("newer version of the plugin", err)
        self.assertEqual(self.calls("session overlay"), [])

    def test_does_nothing_outside_agterm_or_without_setup(self) -> None:
        shutil.rmtree(self.data)
        self.assertIn("/agterm:tasks", self.run_main("open")[2])
        self.assertEqual(self.run_main("launched"), (0, "", ""))
        for name in ("AGT_SOCKET", "AGT_SESSION_ID", "AGT_WINDOW_ID"):
            del os.environ[name]
        for command in ("open", "setup"):
            code, _, err = self.run_main(command)
            self.assertEqual(code, 1)
            self.assertIn("only inside agterm", err)
        self.assertFalse(self.data.exists())
        self.assertEqual(self.calls(), [])
        self.data.mkdir()  # for the cleanup


class TestLaunched(AgtermCase):
    def test_replaces_the_restored_row_and_keeps_the_selection(self) -> None:
        stale = "http://127.0.0.1:9/agterm-tasks#used"
        for active in (True, False):
            self.app(self.window("w1", {"id": "s1", "active": not active},
                                 self.page("old", stale, state="failed", active=active), {"id": "s2"}))
            self.calls()
            self.assertEqual(self.run_main("launched"), (0, "", ""))
            [[_, row, _]] = self.rows().values()
            self.assertTrue(row.startswith("row-"), row)
            calls = self.calls()
            self.assertEqual("--follow" in [c for c in calls if "overlay open" in c][0], active)
            self.assertEqual([c for c in calls if c.startswith("window select")], [])

    def test_only_starts_the_server_without_a_row(self) -> None:
        self.assertEqual(self.run_main("launched"), (0, "", ""))
        self.assertIsNotNone(tasks.running_server())
        self.assertEqual(self.rows(), {"w1": ["s1", "s2"]})

    def test_a_failure_is_no_banner(self) -> None:
        (self.tmp / "app.json").write_text("broken")
        self.assertEqual(self.run_main("launched")[0], 0)


class TestSetup(AgtermCase):
    def setUp(self) -> None:
        super().setUp()
        for name in ("AGT_SOCKET", "AGT_SESSION_ID", "AGT_WINDOW_ID"):
            del os.environ[name]
        os.environ["AGTERM_SESSION_ID"] = "s1"
        self.data.rmdir()
        self.hooks = self.tmp / "config" / "agterm" / "hooks.conf"
        self.keymap = self.hooks.with_name("keymap.conf")
        self.hooks.parent.mkdir(parents=True)
        self.hooks.write_text("# mine\non message x\n")
        self.keymap.write_text('map cmd+d toggle_split\ncommand "Mine" cmd+1 ./x.sh\n')

    def setup_list(self) -> str:
        code, out, err = self.run_main("setup")
        self.assertEqual((code, err), (0, ""))
        return out

    def test_adds_its_lines_once(self) -> None:
        out = self.setup_list()
        self.assertIn("shortcut cmd+shift+k", out)
        hooks, keymap = self.hooks.read_text(), self.keymap.read_text()
        self.assertTrue(hooks.startswith("# mine\non message x\n\n"))
        self.assertTrue(hooks.endswith(f'\non app.launched python3 "{SCRIPT}" launched\n'), hooks)
        self.assertTrue(keymap.startswith('map cmd+d toggle_split\ncommand "Mine" cmd+1 ./x.sh\n\n'))
        self.assertTrue(keymap.endswith(f'\ncommand "Tasks" cmd+shift+k --error-hud python3 "{SCRIPT}" open\n'), keymap)
        self.assertEqual(self.data.stat().st_mode & 0o777, 0o700)
        self.assertEqual({p.stat().st_mode & 0o777 for p in self.data.iterdir()}, {0o600})
        self.assertEqual(self.rows(), {"w1": ["s1", "row-1", "s2"]})
        calls = self.calls()
        self.assertEqual([calls.count("hooks reload"), calls.count("keymap reload")], [1, 1])

        self.assertEqual(self.setup_list(), "opened the task list\n")
        self.assertEqual((self.hooks.read_text(), self.keymap.read_text()), (hooks, keymap))
        self.assertEqual([c for c in self.calls() if c.endswith("reload")], [])

    def test_a_changed_or_removed_shortcut_stays(self) -> None:
        for prefix in ('command "Tasks" ctrl+a>t', 'command "Tasks" --error-hud', 'command "Tasks"'):
            self.keymap.write_text(f'{prefix} python3 "/old/4.2.0/scripts/tasks.py" open\nmap cmd+d toggle_split\n')
            self.setup_list()
            self.assertEqual(self.keymap.read_text(),
                             f'{prefix} python3 "{SCRIPT}" open\nmap cmd+d toggle_split\n')

    def test_a_taken_shortcut_is_left_out(self) -> None:
        app = json.loads((self.tmp / "app.json").read_text())
        self.app(*app["windows"], taken=True)
        self.assertIn("without a shortcut, because cmd+shift+k is taken", self.setup_list())
        self.assertIn(f'\ncommand "Tasks" --error-hud python3 "{SCRIPT}" open\n', self.keymap.read_text())

    def test_an_old_keymap_error_does_not_block_the_command(self) -> None:
        self.keymap.write_text("nonsense\n")
        self.assertIn("shortcut cmd+shift+k", self.setup_list())

    def test_another_command_with_the_name_is_left_alone(self) -> None:
        self.keymap.write_text('command "Tasks" cmd+9 ./mine.sh\n')
        self.assertIn("already has another command", self.setup_list())
        self.assertEqual(self.keymap.read_text(), 'command "Tasks" cmd+9 ./mine.sh\n')

    @unittest.skipUnless(shutil.which("agtermctl"), "needs agterm")
    def test_agterm_accepts_the_line(self) -> None:
        self.setup_list()
        res = subprocess.run([shutil.which("agtermctl"), "keymap", "check", str(self.keymap)],
                             capture_output=True, text=True)
        self.assertEqual((res.returncode, res.stderr), (0, ""), res.stdout)


if __name__ == "__main__":
    # Python warns about the server that outlives its Popen object, which is the point of it
    unittest.main(warnings="ignore")
