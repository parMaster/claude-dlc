#!/usr/bin/env python3
"""Checks for explorer.py: what it reads from Git, what it refuses, how it keeps and submits notes, and when it stops."""

import hashlib
import http.client
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import unittest
import urllib.request
from pathlib import Path
from unittest import mock
from urllib.parse import urlencode

SCRIPTS = Path(__file__).resolve().parent.parent / "plugins" / "agterm" / "scripts"
sys.path.insert(0, str(SCRIPTS))
import explorer  # noqa: E402

POLL = 0.2

# state lives in files next to the fake: "page" holds what tree reports, "busy" refuses an open, "log" keeps the calls
FAKE_AGTERMCTL = """#!/bin/bash
D="$(dirname "$0")"
echo "$*" >> "$D/log"
case "$*" in
  "session overlay open"*)
    if [ -e "$D/busy" ]; then echo '{"ok":false,"error":"overlay already open"}'; exit 1; fi
    echo '{"htmlOverlays":[{"id":"PAGE-1"}]}' > "$D/page"
    echo '{"ok":true,"result":{"pageID":"PAGE-1"}}';;
  "session overlay close"*) echo '{}' > "$D/page";;
  "session hud"*) [ ! -e "$D/busy" ];;
  "window list"*) echo '{"result":{"windows":[{"id":"W1","open":true},{"id":"W2","open":true},{"id":"W3","open":false}]}}';;
  *"--window W2"*) cat "$D/page";;
  "tree"*) if [ -e "$D/other-window" ]; then echo '{}'; else cat "$D/page"; fi;;
esac
"""


# "window" exists while the window is open, "closed" makes Ghostty lose the terminal, "denied" is macOS refusing, "broken" is a window that fails
FAKE_OSASCRIPT = """#!/bin/bash
D="$(dirname "$0")"
echo "$*" >> "$D/log"
[ -e "$D/denied" ] && { echo 'execution error: Not authorized to send Apple events to Ghostty. (-1743)' >&2; exit 1; }
case "$*" in
  *"-l JavaScript"*)
    [ -e "$D/broken" ] && { echo 'no window server' >&2; exit 1; }
    echo "$4" > "$D/window"; echo 'some noise'; echo ready
    while [ -e "$D/window" ]; do sleep 0.05; done;;
  *"get id of focused"*) echo "T-1";;
  *"input text"*) [ -e "$D/closed" ] && { echo "Can't get terminal id. (-1728)" >&2; exit 1; }; exit 0;;
esac
"""
FAKE_GHOSTTY = """#!/bin/bash
if [ "$2" = --default ]; then
  printf '%s\\n' 'background = #000000' 'foreground = #ffffff' 'palette = 0=#1d1f21' 'palette = 4=#81a2be' 'palette = 16=#000000' 'cursor-color = #123456'
else
  printf '%s\\n' 'background = #15191E' 'palette = 4=#aabbcc' 'foreground = cell-foreground'
fi
"""


class RepoCase(unittest.TestCase):
    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(os.path.realpath(tmp.name))
        self.repo = self.tmp / "repo"
        self.repo.mkdir()
        self.git("init", "-q", "-b", "main")
        self.root = str(self.repo)

    def git(self, *args: str) -> None:
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", *args],
                       cwd=self.repo, check=True, capture_output=True)

    def write(self, name: str, body: object) -> None:
        path = self.repo / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(body if isinstance(body, bytes) else str(body).encode())

    def commit(self, **files: str) -> None:
        for name, body in files.items():
            self.write(name, body)
        self.git("add", "-A")
        self.git("commit", "-qm", "x")

    def rows(self, path: str, group: str, old: str = "") -> list:
        return [r for h in explorer.diff(self.root, path, old, group)["hunks"] for r in h["rows"]]


class TestGit(RepoCase):
    def test_tree_marks_changes_and_hides_ignored(self) -> None:
        self.write(".gitignore", "*.log\nbuild/\n")
        for name in ("a b.txt", "naïve.md", "src/x.go", "gone.txt"):
            self.write(name, "one\n")
        self.commit()
        self.write("a b.txt", "two\n")
        self.write("naïve.md", "two\n")
        self.git("add", "naïve.md")
        self.write("new ü.txt", "n\n")
        self.write("debug.log", "x")
        self.write("build/out.bin", "x")
        (self.repo / "gone.txt").unlink()
        got = explorer.tree(self.root)
        self.assertEqual(got["files"], sorted([".gitignore", "a b.txt", "gone.txt", "naïve.md", "new ü.txt", "src/x.go"]))
        self.assertEqual(got["unstaged"], [{"path": "a b.txt", "mark": "M"}, {"path": "gone.txt", "mark": "D"}])
        self.assertEqual(got["staged"], [{"path": "naïve.md", "mark": "M"}])
        self.assertEqual(got["untracked"], [{"path": "new ü.txt", "mark": "?"}])
        self.assertEqual((got["branch"], got["root"]), ("main", "repo"))
        # ignored files come only from the per-folder listing, and .git never does
        listed = explorer.folder(self.root, "")["entries"]
        self.assertIn({"name": "debug.log", "dir": False}, listed)
        self.assertIn({"name": "build", "dir": True}, listed)
        self.assertNotIn(".git", [e["name"] for e in listed])
        self.assertEqual(explorer.folder(self.root, "build")["entries"], [{"name": "out.bin", "dir": False}])

    def test_ignored_files_are_listed_on_demand(self) -> None:
        self.commit(**{".gitignore": "tmp/\n*.log\n", "a.txt": "one\n"})
        for name in ("tmp/x/é y.md", "b.log", "new.txt"):
            self.write(name, "x")
        self.assertEqual(explorer.ignored_files(self.root), {"files": ["b.log", "tmp/x/é y.md"], "more": False})
        with mock.patch.object(explorer, "IGNORED_BYTES", 10):
            self.assertEqual(explorer.ignored_files(self.root), {"files": ["b.log"], "more": True})

    def test_partly_staged_file_has_two_diffs(self) -> None:
        self.commit(**{"a.txt": "one\n"})
        self.write("a.txt", "one\ntwo\n")
        self.git("add", "a.txt")
        self.write("a.txt", "one\ntwo\nthree\n")
        got = explorer.tree(self.root)
        self.assertEqual((got["staged"], got["unstaged"]), ([{"path": "a.txt", "mark": "M"}],) * 2)
        self.assertEqual(self.rows("a.txt", "staged"), [[" ", 1, 1, "one"], ["+", 0, 2, "two"]])
        self.assertEqual(self.rows("a.txt", "unstaged"), [[" ", 1, 1, "one"], [" ", 2, 2, "two"], ["+", 0, 3, "three"]])

    def open_all(self) -> dict:
        """Open every entry of the change lists and return what each showed."""
        got = explorer.tree(self.root)
        shown = {}
        for group in ("staged", "unstaged", "untracked"):
            for e in got[group]:
                explorer.file_text(self.root, e["path"])
                shown[group, e["path"], e["mark"]] = explorer.diff(self.root, e["path"], e.get("old", ""), group)
        return shown

    def test_every_kind_of_change_opens(self) -> None:
        self.commit(**{"del.txt": "bye\n", "old.txt": "1\n2\n3\n4\n5\n", "bin": "x"})
        self.git("mv", "old.txt", "moved.txt")
        self.git("rm", "-q", "del.txt")
        self.write("new.txt", "hi\n")
        self.git("add", "new.txt")
        self.write("bin", b"\0\1\2")
        self.write("loose.txt", "a\nb\n")
        self.write("*.txt", "a name that is also a pattern\n")
        self.write("empty", "")
        got = self.open_all()
        self.assertEqual(got["staged", "del.txt", "D"]["hunks"][0]["rows"], [["-", 1, 0, "bye"]])
        self.assertEqual(got["staged", "new.txt", "A"]["hunks"][0]["rows"], [["+", 0, 1, "hi"]])
        self.assertEqual(got["staged", "moved.txt", "R"], {"notes": ["rename from old.txt", "rename to moved.txt"], "hunks": []})
        self.assertEqual(got["unstaged", "bin", "M"]["notes"], ["Binary file, no text to compare."])
        self.assertEqual(got["untracked", "loose.txt", "?"]["hunks"][0]["rows"], [["+", 0, 1, "a"], ["+", 0, 2, "b"]])
        self.assertEqual(len(got["untracked", "*.txt", "?"]["hunks"][0]["rows"]), 1)
        self.assertEqual(got["untracked", "empty", "?"]["hunks"], [])
        self.assertIn("not in the working tree", explorer.file_text(self.root, "del.txt")["message"])

    def test_repo_without_commits(self) -> None:
        self.assertEqual(explorer.tree(self.root)["files"], [])
        self.write("a.txt", "one\n")
        self.git("add", "a.txt")
        self.write("a.txt", "two\n")
        self.write("b.txt", "b\n")
        got = self.open_all()
        self.assertEqual(got["staged", "a.txt", "A"]["hunks"][0]["rows"], [["+", 0, 1, "one"]])
        self.assertEqual(got["unstaged", "a.txt", "M"]["hunks"][0]["rows"], [["-", 1, 0, "one"], ["+", 0, 1, "two"]])
        self.assertEqual(got["untracked", "b.txt", "?"]["hunks"][0]["rows"], [["+", 0, 1, "b"]])
        self.assertEqual(explorer.tree(self.root)["branch"], "main")

    def test_conflict_opens(self) -> None:
        self.commit(**{"a.txt": "base\n"})
        self.git("checkout", "-qb", "side")
        self.commit(**{"a.txt": "side\n"})
        self.git("checkout", "-q", "main")
        self.commit(**{"a.txt": "main\n"})
        with self.assertRaises(subprocess.CalledProcessError):
            self.git("merge", "side")
        self.assertEqual(explorer.tree(self.root)["files"], ["a.txt"])
        self.assertIn(["+", 0, 1, "<<<<<<< HEAD"], self.open_all()["unstaged", "a.txt", "U"]["hunks"][0]["rows"])

    def test_diff_ignores_user_config(self) -> None:
        self.commit(**{"a.txt": "one\n"})
        self.write("a.txt", "two\n")
        self.git("config", "diff.external", "/usr/bin/false")
        self.git("config", "color.diff", "always")
        self.git("config", "diff.noprefix", "true")
        self.assertEqual(self.rows("a.txt", "unstaged"), [["-", 1, 0, "one"], ["+", 0, 1, "two"]])

    def test_diff_lines_that_look_like_headers(self) -> None:
        self.commit(**{"a.sql": "-- x\n@@ -1 +1 @@\nend"})
        self.write("a.sql", "++ y\nend\n")
        self.assertEqual(self.rows("a.sql", "unstaged"), [
            ["-", 1, 0, "-- x"], ["-", 2, 0, "@@ -1 +1 @@"], ["-", 3, 0, "end"], ["\\", 0, 0, "No newline at end of file"],
            ["+", 0, 1, "++ y"], ["+", 0, 2, "end"]])

    def test_huge_and_binary_files_give_a_message(self) -> None:
        self.commit(**{"a.txt": "x\n"})
        self.write("a.txt", "line\n" * 300_000)
        self.write("big.txt", "line\n" * 300_000)
        self.write("pic.png", b"\x89PNG\0\0")
        self.assertIn("Too large", explorer.file_text(self.root, "a.txt")["message"])
        self.assertIn("too large", explorer.diff(self.root, "a.txt", "", "unstaged")["message"])
        self.assertIn("Too large", explorer.diff(self.root, "big.txt", "", "untracked")["message"])
        self.assertIn("Binary", explorer.file_text(self.root, "pic.png")["message"])
        self.assertIn("folder", explorer.file_text(self.root, ".")["message"])

    def test_browsing_leaves_the_index_alone(self) -> None:
        self.commit(**{"a.txt": "one\n", "b.txt": "two\n"})
        # a changed mtime with the same content is what makes a plain "git status" rewrite the index
        os.utime(self.repo / "a.txt", (1, 1))
        self.write("b.txt", "three\n")
        index = self.repo / ".git" / "index"
        before = (hashlib.sha256(index.read_bytes()).hexdigest(), index.stat().st_mtime_ns)
        self.open_all()
        explorer.folder(self.root, "")
        self.assertEqual((hashlib.sha256(index.read_bytes()).hexdigest(), index.stat().st_mtime_ns), before)


def note(path: str, first: int, quote: str, **more: object) -> dict:
    """Return a note as the page sends it."""
    return {"id": f"{path}:{first}", "path": path, "open": path, "version": "disk", "sign": " ", "first": first,
            "last": first + quote.count("\n") if first else 0, "text": "fix", "quote": quote, "before": None, "after": None, "stale": False, **more}


class TestNotes(RepoCase):
    def settled(self, *items: dict) -> list:
        notes = [explorer.parse_note(n) for n in items]
        explorer.settle(self.root, notes)
        return [(n.first, n.last, n.stale) for n in notes]

    def test_note_follows_its_lines(self) -> None:
        self.write("a.txt", "new\nnew\none\ntwo\nthree\n")
        self.assertEqual(self.settled(note("a.txt", 1, "one"), note("a.txt", 2, "two\nthree"), note("a.txt", 4, "gone"), note("a.txt", 0, ""),
                                      note("missing", 1, "x"), note("../secret", 1, "x")),
                         [(3, 3, False), (4, 5, False), (4, 4, True), (0, 0, False), (1, 1, True), (1, 1, True)])

    def test_neighbors_tell_equal_lines_apart(self) -> None:
        self.write("a.go", "f1\n}\nf2\n}\nf3\n}\nend\n")
        self.assertEqual(self.settled(note("a.go", 2, "}", before="f3", after="end"), note("a.go", 5, "}")), [(6, 6, False), (4, 4, False)])

    def test_each_version_has_its_own_lines(self) -> None:
        self.commit(**{"a.txt": "one\ntwo\n"})
        self.write("a.txt", "staged\ntwo\n")
        self.git("add", "a.txt")
        self.write("a.txt", "top\ntop\ndisk\ntwo\n")
        self.assertEqual(self.settled(*[note("a.txt", 1, q, version=v) for q, v in (
            ("disk", "disk"), ("staged", "staged"), ("staged", "old-unstaged"), ("one", "old-staged"), ("staged", "disk"), ("one", "staged"))]),
            [(3, 3, False), (1, 1, False), (1, 1, False), (1, 1, False), (1, 1, True), (1, 1, True)])

    def test_review_text(self) -> None:
        notes = [note("b.go", 10, "\treturn nil", sign="+", version="staged", text="swallows the error\n## b.go:1 ( )\nend\n"),
                 note("b.go", 9, "old()", sign="-", version="old-unstaged", stale=True), note("b.go", 0, "", text="split it"),
                 note("a.md", 3, "one\n\ntwo", text="why ??")]
        text = explorer.review_text("/r", [explorer.parse_note(n) for n in notes])
        self.assertIn("Answer a note that asks a question in chat", text)
        self.assertEqual(text[text.index("## "):], """## a.md:3-5 ( )
> one
>
> two
why ??

## b.go (file-level)
split it

## b.go:9 (-) outdated
> old()
fix

## b.go:10 (+) staged
> \treturn nil
swallows the error
 ## b.go:1 ( )
end
""")
        # a line break of any kind in a name or a note cannot start a record
        for n in (note("x\n## y:1 ( )", 1, "q"), note("x", 1, "q", text="a\r## y:1 ( )"), note("x", 1, "q", text="a\u2028## y:1 ( )")):
            self.assertEqual(sum(line.startswith("## ") for line in explorer.review_text("/r", [explorer.parse_note(n)]).splitlines()), 1)

    def test_draft_is_kept_per_session_and_repo(self) -> None:
        with mock.patch.object(explorer.webrev, "workdir", return_value=self.tmp):
            path = explorer.draft_path("S", "/r")
            self.assertEqual(len({path, explorer.draft_path("S2", "/r"), explorer.draft_path("S", "/r2")}), 3)
            draft = explorer.parse_draft(json.dumps({"notes": [note("a", 1, "x")], "editing": note("b", 2, "y", text="half")}))
            explorer.save_draft(path, draft)
            self.assertEqual(explorer.load_draft(path), draft)
            path.write_text("not json")
            self.assertEqual(explorer.load_draft(path), explorer.Draft())
            explorer.save_draft(path, explorer.Draft())
            self.assertEqual(list(path.parent.iterdir()), [])


class TestServer(RepoCase):
    def setUp(self) -> None:
        super().setUp()
        work = self.tmp / "work"
        work.mkdir()
        patch = mock.patch.object(explorer.webrev, "workdir", return_value=work)
        patch.start()
        self.addCleanup(patch.stop)
        self.work = work
        self.commit(**{"a.txt": "one\n"})
        (self.tmp / "secret").write_text("secret")
        (self.repo / "out").symlink_to(self.tmp / "secret")
        (self.repo / "outdir").symlink_to(self.tmp)
        (self.repo / "in").symlink_to("a.txt")
        self.server = explorer.Server(self.root, explorer.Overlay("S", "PAGE-1"))
        self.addCleanup(self.server.server_close)
        threading.Thread(target=self.server.serve_forever, args=(0.02,), daemon=True).start()
        self.addCleanup(self.server.shutdown)

    def ask(self, name: str, query: object = None, token: object = None, host: str = "", method: str = "GET",
            origin: str = "", body: object = None, headers: object = None) -> tuple:
        conn = http.client.HTTPConnection("127.0.0.1", self.server.server_address[1], timeout=5)
        self.addCleanup(conn.close)
        path = f"/{self.server.token if token is None else token}/{name}" + (f"?{urlencode(query)}" if query else "")
        conn.request(method, path, body if body is None or isinstance(body, str) else json.dumps(body),
                     {"Host": host or self.server.host, **({"Origin": origin} if origin else {}), **(headers or {})})
        res = conn.getresponse()
        self.allowed = res.getheader("Access-Control-Allow-Origin")
        return res.status, res.read().decode()

    def test_page_calls_only_its_server(self) -> None:
        page = explorer.page(self.root, self.server)
        self.assertNotIn("__WEBREV_", page)
        self.assertNotIn("__EXPLORER_", page)
        self.assertIn(f"connect-src {self.server.origin};", page)
        self.assertIn(json.dumps(self.server.url), page)

    def test_every_icon_exists(self) -> None:
        data = json.loads(explorer.ICONS.read_text(encoding="utf-8"))
        for name, icon in {**data["names"], **data["extensions"], "": data["default"]}.items():
            self.assertIn(icon, data["icons"], name)
            self.assertEqual(name, name.lower())
        # these go into the page's html as they are
        for glyph, *colors in data["icons"].values():
            self.assertEqual(len(glyph), 1)
            self.assertTrue(0xE000 <= ord(glyph) <= 0xF8FF)
            for color in colors:
                self.assertRegex(color, r"^(#[0-9a-f]{6})?$")
        self.assertEqual([data["names"].get(n) for n in ("makefile", "readme.md", "go.mod")], ["_makefile", "_info", "_go2"])
        self.assertEqual([data["extensions"].get(n) for n in ("go", "md", "dockerfile", "sh")], ["_go2", "_markdown", "_docker", "_shell"])
        self.assertEqual(explorer.ICON_FONT.read_bytes()[:4], b"wOFF")

    def test_answers_the_local_page_only(self) -> None:
        # the page is a local file, whose fetch() calls carry Origin: null
        for origin, allowed in (("null", "null"), ("", None), ("https://evil.example", None)):
            self.assertEqual(self.ask("tree", origin=origin)[0], 200)
            self.assertEqual(self.allowed, allowed)

    def test_serves_data(self) -> None:
        # the page is no longer served: it opens from a file
        self.assertEqual(self.ask("")[0], 404)
        self.assertEqual(json.loads(self.ask("tree")[1])["untracked"][0], {"path": "in", "mark": "?"})
        for path in ("a.txt", "in"):
            self.assertEqual(self.ask("file", {"path": path}), (200, '{"text": "one\\n"}'))
        self.assertEqual(self.ask("nope")[0], 404)
        self.assertEqual(self.ask("diff", {"path": "a.txt", "group": "x"})[0], 404)

    def test_listens_on_loopback_only(self) -> None:
        self.assertEqual(self.server.server_address[0], "127.0.0.1")

    def test_refuses_strangers(self) -> None:
        for name in ("", "tree", "file"):
            for token in ("", "wrong", self.server.token[:-1], "é"):
                self.assertEqual(self.ask(name, token=token.encode("utf-8").decode("latin-1") if token != "é" else "%C3%A9")[0], 403)
            for host in ("evil.example", "localhost", f"evil.example:{self.server.server_address[1]}"):
                self.assertEqual(self.ask(name, host=host)[0], 403)
        for name in ("close", "notes", "settle", "submit"):
            self.assertEqual(self.ask(name, token="wrong", method="POST", body={"notes": []})[0], 403)
            self.assertEqual(self.ask(name, host="evil.example", method="POST", body={"notes": []})[0], 403)

    def test_refuses_paths_outside_the_repo(self) -> None:
        for path in ("../secret", "x/../../secret", str(self.tmp / "secret"), "out", "outdir/secret", "outdir", ".git/config",
                     ".GIT/config", "a\0b", ""):
            for name, extra in (("file", {}), ("diff", {"group": "untracked"}), ("diff", {"group": "staged"}), ("folder", {})):
                if name == "folder" and not path:
                    continue  # the repo's own top folder
                code, body = self.ask(name, {"path": path, **extra})
                self.assertEqual(code, 403, (name, path))
                self.assertNotIn("secret", body)
        self.assertEqual(self.ask("diff", {"path": "a.txt", "old": "../secret", "group": "staged"})[0], 403)

    def test_notes_survive_closing(self) -> None:
        half = note("a.txt", 1, "one", id="h", text="half")
        self.assertEqual(self.ask("notes", method="POST", body={"notes": [note("a.txt", 1, "one")], "editing": half})[0], 200)
        # another run of the explorer finds them, at the line's new place
        self.write("a.txt", "top\none\n")
        again = explorer.Server(self.root, explorer.Overlay("S"))
        self.addCleanup(again.server_close)
        self.server.draft = again.draft
        got = json.loads(self.ask("notes")[1])
        self.assertEqual([(n["first"], n["text"]) for n in (got["notes"][0], got["editing"])], [(2, "fix"), (2, "half")])
        self.assertEqual(json.loads(self.ask("settle", method="POST", body={"notes": [half]})[1])["notes"][0]["first"], 2)

    def test_refuses_bad_notes(self) -> None:
        good = note("a.txt", 1, "one")
        for body in ("", "x", "[]", {"notes": 1}, {"notes": [1]}, {"notes": [{"id": "x"}]}, {"notes": [{**good, "extra": 1}]}, {"notes": [{**good, "first": "1"}]},
                     {"notes": [{**good, "last": 0}]}, {"notes": [{**good, "version": "x"}]}, {"notes": [{**good, "text": None}]}, {"notes": [{**good, "before": 5}]}):
            self.assertEqual(self.ask("notes", method="POST", body=body)[0], 400, body)
        self.assertEqual(self.ask("notes", method="POST", headers={"Content-Length": str(explorer.MAX_BYTES + 1)})[0], 413)
        self.assertEqual(self.ask("notes", method="POST", headers={"Content-Length": "-1"})[0], 411)
        self.assertEqual(self.ask("submit", method="POST", body={"notes": []})[0], 400)
        self.assertFalse(self.server.draft.exists())

    def test_submit_types_one_line_into_the_pane(self) -> None:
        body = {"notes": [note("a.txt", 1, "one")]}
        for pane in ("", "right", "scratch"):
            self.server.overlay.pane = pane
            self.ask("notes", method="POST", body=body)
            with mock.patch.object(explorer.webrev, "agtermctl", return_value=subprocess.CompletedProcess([], 1, "", "no such pane")):
                code, reply = self.ask("submit", method="POST", body=body)
            self.assertEqual(code, 500)
            self.assertIn("no such pane", json.loads(reply)["error"])
            self.assertTrue(self.server.draft.exists())
            for f in self.work.glob("review-*.md"):
                f.unlink()
            with mock.patch.object(explorer.webrev, "agtermctl", return_value=subprocess.CompletedProcess([], 0, '{"result":{"windows":[]}}', "")) as m:
                self.assertEqual(self.ask("submit", method="POST", body=body)[0], 200)
                review, = self.work.glob("review-*.md")
                # typed before anything else, since the process ends once the overlay is closed
                self.assertEqual(m.call_args_list[0].args, ("session", "type", f"Address my code review notes in {review}", "--target", "S",
                                                            *(["--pane", pane] if pane else [])))
                self.assertNotIn("\n", m.call_args_list[0].args[2])
            self.assertIn("## a.txt:1 ( )\n> one\nfix\n", review.read_text())
            self.assertFalse(self.server.draft.exists())
            review.unlink()

    def test_close_closes_only_its_own_page(self) -> None:
        for tree, want in (('{"htmlOverlays":[{"id":"PAGE-1"}]}', 1), ('{"htmlOverlays":[{"id":"OTHER"}]}', 0)):
            with mock.patch.object(explorer.webrev, "agtermctl") as m:
                m.side_effect = lambda *a, tree=tree: subprocess.CompletedProcess(a, 0, tree if a[0] == "tree" else '{"result":{"windows":[]}}', "")
                self.assertEqual(self.ask("close", method="POST")[0], 200)
                deadline = time.time() + 3
                closes: list = []
                while time.time() < deadline and len(closes) < max(want, 1):
                    closes = [c for c in m.call_args_list if c.args[:3] == ("session", "overlay", "close")]
                    if not want and m.call_count >= 2:
                        break
                    time.sleep(0.02)
                self.assertEqual(len(closes), want)


class TestLifecycle(RepoCase):
    def setUp(self) -> None:
        super().setUp()
        self.bin = self.tmp / "bin"
        self.bin.mkdir()
        ctl = self.bin / "agtermctl"
        ctl.write_text(FAKE_AGTERMCTL)
        ctl.chmod(0o755)

    def start(self, folder: Path) -> subprocess.Popen:
        env = {k: v for k, v in os.environ.items() if not k.startswith(("AGTERM", "AGT_", "WEBREV_"))}
        env.update(AGTERMCTL=str(self.bin / "agtermctl"), AGT_SESSION_ID="S", AGT_SESSION_PWD=str(folder), AGT_PANE="scratch", AGT_SOCKET="/tmp/a b.sock",
                   TMPDIR=str(self.tmp))
        run = f"import sys; sys.path.insert(0, sys.argv[1]); import explorer; explorer.POLL_SECONDS = {POLL}; sys.exit(explorer.main())"
        proc = subprocess.Popen([sys.executable, "-c", run, str(SCRIPTS)], env=env, cwd="/", stderr=subprocess.DEVNULL)
        self.addCleanup(proc.wait)
        self.addCleanup(proc.kill)
        return proc

    def log(self) -> str:
        path = self.bin / "log"
        return path.read_text() if path.exists() else ""

    def wait_for(self, text: str) -> None:
        deadline = time.time() + 10
        while text not in self.log():
            self.assertLess(time.time(), deadline, f"no {text!r} in {self.log()!r}")
            time.sleep(0.05)

    def test_stops_after_the_overlay_closes(self) -> None:
        sub = self.repo / "sub"
        sub.mkdir()
        proc = self.start(sub)
        self.wait_for("tree --json")
        self.assertRegex(self.log(), r"session overlay open --html \S+/webrev/explorer-[0-9a-f]{16}\.html --js --chromeless "
                                     r"--size-percent 95 --target S --json --socket /tmp/a b\.sock")
        page_files = list((self.tmp / "webrev").glob("explorer-*.html"))
        self.assertEqual(len(page_files), 1)
        # hidden, then moved out of the frontmost window: the page still exists, so the server must stay
        (self.bin / "page").write_text('{"htmlOverlays":[{"id":"PAGE-1","hidden":true}]}')
        (self.bin / "other-window").touch()
        self.wait_for("tree --json --window W2")
        with self.assertRaises(subprocess.TimeoutExpired):
            proc.wait(POLL * 5)
        self.assertNotIn("--window W3", self.log())
        (self.bin / "page").write_text("{}")
        self.assertEqual(proc.wait(6), 0)
        self.assertFalse(page_files[0].exists())

    def test_stops_when_agterm_is_gone(self) -> None:
        overlay = explorer.Overlay("S", "PAGE-1")
        down = subprocess.CompletedProcess([], 1, "", "cannot connect")
        with mock.patch.object(explorer.webrev, "agtermctl", return_value=down) as m, mock.patch("time.sleep"):
            overlay.wait_closed()
        self.assertEqual(m.call_count, 2 * explorer.MAX_FAILED_POLLS)

    def test_outside_a_repo_shows_a_message(self) -> None:
        for folder in (self.tmp, self.tmp / "missing"):
            self.assertEqual(self.start(folder).wait(10), 1)
        self.assertEqual(self.log().count("session hud open Code explorer: not a Git repo --hide-after 4 --target S"), 2)
        self.assertNotIn("overlay open", self.log())

    def test_open_overlay_shows_a_message(self) -> None:
        (self.bin / "busy").touch()
        self.assertEqual(self.start(self.repo).wait(10), 1)
        # the HUD is refused while an overlay holds its slot, so the message falls back to a dialog
        self.assertRegex(self.log(), r"ask Code explorer: close the open overlay first .* --button ok=OK --no-block --target S")


class TestGhostty(RepoCase):
    def setUp(self) -> None:
        super().setUp()
        self.bin = self.tmp / "bin"
        self.bin.mkdir()
        for name, body in (("osascript", FAKE_OSASCRIPT), ("ghostty", FAKE_GHOSTTY)):
            (self.bin / name).write_text(body)
            (self.bin / name).chmod(0o755)
        self.env = {k: v for k, v in os.environ.items() if not k.startswith(("AGTERM", "AGT_", "WEBREV_"))}
        self.env.update(PATH=f"{self.bin}:{os.environ['PATH']}", GHOSTTY_BIN_DIR=str(self.bin), TERM_PROGRAM="ghostty", TMPDIR=str(self.tmp))
        self.addCleanup(self.close_window)

    def close_window(self) -> None:
        (self.bin / "window").unlink(missing_ok=True)
        deadline = time.time() + 10
        while self.pages():
            self.assertLess(time.time(), deadline, "the page file is still there")
            time.sleep(0.02)

    def pages(self) -> list:
        return list((self.tmp / "webrev").glob("explorer-*.html"))

    def start(self, folder: object = None, **env: str) -> tuple:
        # captured output is a pipe, so this also hangs if the window's process keeps the terminal
        res = subprocess.run([sys.executable, str(SCRIPTS / "explorer.py")], cwd=folder or self.repo, env={**self.env, **env},
                             capture_output=True, text=True, timeout=10, check=False)
        return res.returncode, res.stdout + res.stderr

    @unittest.skipUnless(sys.platform == "darwin", "the window is for macOS")
    def test_window_leaves_the_terminal_free(self) -> None:
        self.assertEqual(self.start(), (0, ""))
        page, = self.pages()
        self.assertEqual((self.bin / "window").read_text().strip(), str(page))
        # the server is up for as long as the window is
        url = json.loads(page.read_text().split('"server": ')[1].split(",")[0].split("}")[0])
        with urllib.request.urlopen(url + "tree", timeout=5) as res:
            self.assertEqual(res.status, 200)
        self.assertEqual(self.start(), (1, "explorer: Code explorer: already open for this terminal and repo\n"))
        self.assertEqual(self.pages(), [page])
        self.close_window()
        # the lock goes with the process, a moment after the page file
        deadline = time.time() + 5
        while (again := self.start())[0] and time.time() < deadline:
            time.sleep(0.05)
        self.assertEqual(again, (0, ""))

    @unittest.skipUnless(sys.platform == "darwin", "the window is for macOS")
    def test_errors_reach_the_terminal(self) -> None:
        self.assertEqual(self.start(self.tmp), (1, "explorer: Code explorer: not a Git repo\n"))
        self.assertEqual(self.start(WEBREV_BACKGROUND="red")[0], 1)
        (self.bin / "broken").touch()
        self.assertEqual(self.start(), (1, "explorer: Code explorer: no window server\n"))
        (self.bin / "denied").touch()
        code, out = self.start()
        self.assertEqual(code, 1)
        self.assertIn("Automation", out)

    def test_other_terminals_get_an_error(self) -> None:
        code, out = self.start(TERM_PROGRAM="Apple_Terminal")
        self.assertEqual(code, 1)
        self.assertIn("agterm", out)
        self.assertIn("Ghostty", out)
        self.assertFalse((self.bin / "log").exists())

    def test_types_into_the_terminal_it_came_from(self) -> None:
        window = explorer.Window("T-1")
        with mock.patch.dict(os.environ, self.env):
            window.type_line('a "quoted" line')
            log = (self.bin / "log").read_text()
            self.assertIn('to input text (item 1 of argv) to terminal id (item 2 of argv) -e end run a "quoted" line T-1\n', log)
            self.assertNotIn("focused", log)
            (self.bin / "closed").touch()
            with self.assertRaisesRegex(OSError, "is closed.*: the line$"):
                window.type_line("the line")

    def test_colors_are_the_defaults_with_the_changes_on_top(self) -> None:
        with mock.patch.dict(os.environ, self.env):
            self.assertEqual(explorer.ghostty_colors(), {"background": "#15191E", "foreground": "#ffffff", "color-0": "#1d1f21", "color-4": "#aabbcc"})
        with mock.patch.dict(os.environ, {"GHOSTTY_BIN_DIR": "/nowhere"}):
            self.assertEqual(explorer.ghostty_colors(), {})


if __name__ == "__main__":
    unittest.main()
