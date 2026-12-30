#!/usr/bin/env python3
"""Regression checks for webrev.py."""

import argparse
import importlib.util
import json
import os
import signal
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SCRIPT = Path(__file__).resolve().parent.parent / "plugins" / "agterm" / "scripts" / "webrev.py"
SPEC = importlib.util.spec_from_file_location("webrev", SCRIPT)
webrev = importlib.util.module_from_spec(SPEC)
sys.modules["webrev"] = webrev
SPEC.loader.exec_module(webrev)
PageData = webrev.PageData
ReviewOptions = webrev.ReviewOptions


def done(rc: int = 0, out: str = "", err: str = "") -> subprocess.CompletedProcess[str]:
    return subprocess.CompletedProcess([], rc, out, err)


def doc_data(page: str) -> dict:
    return json.loads(page.split('id="doc-data">', 1)[1].split("</script>", 1)[0])


class TestPage(unittest.TestCase):
    def test_build_page_keeps_script_close_inert(self) -> None:
        page = webrev.build_page(PageData("doc.md", "markdown", "a </script><script>alert(1)</script>\n", "n1"))
        data = page.split('id="doc-data">', 1)[1].split("</script>", 1)[0]
        self.assertNotIn("<", data)
        self.assertEqual(json.loads(data)["source"], "a </script><script>alert(1)</script>\n")

    def test_build_page_keeps_placeholder_text_in_document(self) -> None:
        # regression: a document holding a library placeholder had library code spliced into its json
        src = "a /*__WEBREV_HIGHLIGHT__*/ b /*__WEBREV_MARKDOWN_IT__*/ c __WEBREV_TITLE__"
        self.assertEqual(doc_data(webrev.build_page(PageData("page.html", "text", src, "n1")))["source"], src)

    def test_build_page_uses_given_title(self) -> None:
        page = webrev.build_page(PageData("/tmp/x/pr.md", "markdown", "x", "n1", title="PR #12 <draft>"))
        self.assertIn("<title>PR #12 &lt;draft&gt;</title>", page)
        self.assertEqual(doc_data(page)["path"], "/tmp/x/pr.md")

    def test_build_page_escapes_title(self) -> None:
        self.assertIn("<title>&lt;b&gt;.md</title>", webrev.build_page(PageData("dir/<b>.md", "text", "x", "n1")))

    def test_build_page_inlines_library(self) -> None:
        page = webrev.build_page(PageData("a.md", "markdown", "x", "n1"))
        self.assertNotIn("__WEBREV_", page)
        self.assertIn("markdown-it 14.1.0", page)
        self.assertIn("Highlight.js v11.11.1", page)

    def test_build_page_sets_style(self) -> None:
        page = webrev.build_page(PageData("a.md", "markdown", "x", "n1", style="terminal"))
        self.assertIn('<html data-style="terminal">', page)
        self.assertIn('<html data-style="">', webrev.build_page(PageData("a.md", "markdown", "x", "n1")))

    def test_page_style(self) -> None:
        for env, want in (({}, ""), ({"WEBREV_STYLE": ""}, ""), ({"WEBREV_STYLE": "terminal"}, "terminal")):
            with mock.patch.dict(os.environ, env, clear=True):
                self.assertEqual(webrev.page_style(), want)
        with mock.patch.dict(os.environ, {"WEBREV_STYLE": "Terminal"}), self.assertRaises(ValueError):
            webrev.page_style()

    def test_page_color(self) -> None:
        for value in ("", "#292827", "#DBDBDB"):
            with mock.patch.dict(os.environ, {"WEBREV_BACKGROUND": value}):
                self.assertEqual(webrev.page_color("WEBREV_BACKGROUND"), value)
        with mock.patch.dict(os.environ, {}, clear=True):
            self.assertEqual(webrev.page_color("WEBREV_BACKGROUND"), "")
        # the value lands in page JSON and then a CSS property, so only a plain hex color gets through
        for bad in ("292827", "#2928", "#29282g", "red", "#292827;x", "#29282711"):
            with mock.patch.dict(os.environ, {"WEBREV_FOREGROUND": bad}), self.assertRaises(ValueError):
                webrev.page_color("WEBREV_FOREGROUND")

    def test_render_passes_colors(self) -> None:
        with tempfile.TemporaryDirectory() as d:
            doc, out = Path(d) / "a.md", Path(d) / "a.html"
            doc.write_text("x\n", encoding="utf-8")
            env = {"WEBREV_BACKGROUND": "#292827", "WEBREV_FOREGROUND": "#dbdbdb"}
            with mock.patch.dict(os.environ, env, clear=True):
                webrev.render(doc, out)
            data = doc_data(out.read_text(encoding="utf-8"))
            self.assertEqual((data["background"], data["foreground"]), ("#292827", "#dbdbdb"))

    def test_display_path(self) -> None:
        self.assertEqual(webrev.display_path(Path.cwd() / "docs" / "a.md"), "docs/a.md")
        self.assertEqual(webrev.display_path(Path("/nonexistent-webrev/a.md")), "/nonexistent-webrev/a.md")


class TestOutcome(unittest.TestCase):
    def test_write_backup(self) -> None:
        cases = [("pending", "ABC-1", "pending ABC-1\n"), ("dismissed", "", "dismissed\n"),
                 ("submitted", "## a.md:1 ( )\nfix\n", "## a.md:1 ( )\nfix\n"), ("submitted", "", "")]
        with tempfile.TemporaryDirectory() as d:
            f = Path(d) / "out.md"
            for state, text, want in cases:
                webrev.write_backup(f, state, text)
                self.assertEqual(f.read_text(), want)
            self.assertEqual(sorted(x.name for x in Path(d).iterdir()), ["out.md"])

    def test_read_outcome(self) -> None:
        cases = [
            (0, '{"outcome":"submitted","value":"## a.md:1 ( )\\nx\\n"}', "", ("submitted", "## a.md:1 ( )\nx\n")),
            (0, '{"outcome":"submitted","value":""}', "", ("submitted", "")),
            (2, '{"outcome":"dismissed"}', "", ("dismissed", "")),
            (1, '{"outcome":"pending"}', "", ("pending", "")),
            (1, "", "error: no such page", ("error", "error: no such page")),
            (0, '{"outcome":"weird"}', "", ("error", 'unexpected outcome: {"outcome":"weird"}')),
        ]
        for rc, out, err, want in cases:
            with mock.patch.object(webrev, "agtermctl", return_value=done(rc, out, err)):
                self.assertEqual(webrev.read_outcome("id"), want)

    def test_wait_outcome_blinks_then_restores(self) -> None:
        pending = done(1, '{"outcome":"pending"}')
        submitted = done(0, '{"outcome":"submitted","value":""}')
        cases = (("right", {}, ["--pane", "right"]), ("", {}, []), ("bogus", {}, []),
                 ("right", {"AGTERM_PANE_ID": "P1"}, ["--pane", "right", "--pane-id", "P1"]),
                 ("", {"AGTERM_PANE_ID": "P1"}, ["--pane-id", "P1"]), ("", {"AGTERM_PANE_ID": ""}, []))
        for pane, env, want in cases:
            with mock.patch.dict(os.environ, env, clear=True), \
                    mock.patch.object(webrev, "agtermctl", side_effect=[done(), pending, submitted, done()]) as m, \
                    mock.patch("time.sleep"):
                self.assertEqual(webrev.wait_outcome("id", "S", pane), ("submitted", ""))
            calls = [c.args for c in m.call_args_list]
            self.assertEqual(calls[0], ("session", "status", "blocked", "--blink", "--target", "S", *want))
            self.assertEqual(calls[-1], ("session", "status", "idle", "--target", "S", *want))

    def test_wait_outcome_restores_on_interrupt(self) -> None:
        with mock.patch.dict(os.environ, {}, clear=True), \
                mock.patch.object(webrev, "agtermctl", side_effect=[done(), KeyboardInterrupt, done()]) as m, \
                self.assertRaises(KeyboardInterrupt):
            webrev.wait_outcome("id", "S", "")
        self.assertEqual(m.call_args_list[-1].args, ("session", "status", "idle", "--target", "S"))

    def test_wait_outcome_restores_on_sigterm(self) -> None:
        before = signal.getsignal(signal.SIGTERM)

        def ctl(*args: str) -> subprocess.CompletedProcess[str]:
            if args[1] == "overlay":
                os.kill(os.getpid(), signal.SIGTERM)
                return done(1, '{"outcome":"pending"}')
            return done()

        with mock.patch.dict(os.environ, {}, clear=True), mock.patch.object(webrev, "agtermctl", side_effect=ctl) as m, \
                mock.patch("time.sleep"), self.assertRaises(SystemExit) as e:
            webrev.wait_outcome("id", "S", "left")
        self.assertEqual(e.exception.code, 143)
        self.assertEqual(m.call_args_list[-1].args, ("session", "status", "idle", "--target", "S", "--pane", "left"))
        self.assertIs(signal.getsignal(signal.SIGTERM), before)


class TestControl(unittest.TestCase):
    def test_agtermctl_command(self) -> None:
        cases = [
            ({}, ["agtermctl", "tree", "--json"]),
            ({"AGTERMCTL": "", "AGTERM_SOCKET": ""}, ["agtermctl", "tree", "--json"]),
            ({"AGTERMCTL": "/opt/bin/agtermctl"}, ["/opt/bin/agtermctl", "tree", "--json"]),
            ({"AGTERM_SOCKET": "/tmp/a.sock"}, ["agtermctl", "tree", "--json", "--socket", "/tmp/a.sock"]),
        ]
        for env, want in cases:
            with mock.patch.dict(os.environ, env, clear=True), \
                    mock.patch("subprocess.run", return_value=done()) as run:
                webrev.agtermctl("tree", "--json")
            self.assertEqual(run.call_args.args[0], want, env)

    def test_page_zoom(self) -> None:
        tree = {"windows": [{"sessions": [{"htmlOverlays": [{"id": "other", "zoom": 2}, {"id": "P", "zoom": 1.25}]}]}]}
        cases = ((json.dumps(tree), 1.25), (json.dumps({"windows": []}), 1.0), ("not json", 1.0),
                 (json.dumps({"htmlOverlays": [{"id": "P"}]}), 1.0), (json.dumps({"htmlOverlays": [{"id": "P", "zoom": "2"}]}), 1.0))
        for out, want in cases:
            with mock.patch.object(webrev, "agtermctl", return_value=done(0, out)):
                self.assertEqual(webrev.page_zoom("P"), want, out)

    def test_page_zoom_scopes_tree_to_window(self) -> None:
        for env, want in (({"AGTERM_WINDOW_ID": "W1"}, ("tree", "--json", "--window", "W1")),
                          ({"AGTERM_WINDOW_ID": ""}, ("tree", "--json")), ({}, ("tree", "--json"))):
            with mock.patch.dict(os.environ, env, clear=True), \
                    mock.patch.object(webrev, "agtermctl", return_value=done(0, "{}")) as m:
                webrev.page_zoom("P")
            self.assertEqual(m.call_args.args, want, env)

    def test_zoom_fit(self) -> None:
        cases = ((1.0, None), (0.0, None), (1.5, ["--width", "1263", "--height", "255"]), (0.8, ["--width", "674", "--height", "136"]))
        for zoom, want in cases:
            with mock.patch.object(webrev, "page_zoom", return_value=zoom), \
                    mock.patch.object(webrev, "agtermctl", return_value=done()) as m:
                webrev.zoom_fit("P", "S", 842, 170)
            if want is None:
                m.assert_not_called()
                continue
            args = list(m.call_args.args)
            self.assertEqual(args[:5], ["session", "overlay", "resize", "--size-percent", "95"])
            self.assertEqual(args[5:9], want)
            self.assertEqual(args[9:], ["--target", "S"])


class TestReview(unittest.TestCase):
    def setUp(self) -> None:
        # review and wait keep page files and default backups under the temp dir; keep them out of the real one
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        patcher = mock.patch("tempfile.gettempdir", return_value=tmp.name)
        patcher.start()
        self.addCleanup(patcher.stop)
        # these tests may run in a session of the task list, which must not get their pages
        env = mock.patch.dict(os.environ)
        env.start()
        self.addCleanup(env.stop)
        os.environ.pop("TASKHUB_START", None)

    def review_in_hub(self, name: str, script: str | None, **env: str) -> str:
        """Review a file with script as the taskhub on the PATH; return what it was given."""
        folder = self.tmp / name
        folder.mkdir()
        got = folder / "got"
        if script is not None:
            (folder / "taskhub").write_text(f"#!/bin/sh\n{script}\n".replace("GOT", f'"{got}"'), encoding="utf-8")
            (folder / "taskhub").chmod(0o755)
        doc = folder / "a.md"
        doc.write_text("x\n", encoding="utf-8")
        opened = done(0, json.dumps({"result": {"pageID": "P"}}))
        with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S", "PATH": f"{folder}:/usr/bin:/bin", **env}), \
                mock.patch.object(webrev, "agtermctl", return_value=opened), \
                mock.patch.object(webrev, "wait_outcome", return_value=("submitted", "## a.md:1 ( )\nx\n")), \
                mock.patch("sys.stdout") as out, mock.patch("sys.stderr"):
            self.assertEqual(webrev.review(doc, ReviewOptions(title="it's \"the\" plan")), 0)
        out.write.assert_called_with("## a.md:1 ( )\nx\n")
        return got.read_text(encoding="utf-8") if got.exists() else ""

    def test_review_tells_the_task_list(self) -> None:
        command, _, about = self.review_in_hub("hub", 'echo "$*" > GOT; cat >> GOT', TASKHUB_START="1").partition("\n")
        self.assertEqual(command, "review")
        data = json.loads(about)
        self.assertEqual((data["page"], data["name"]), ("P", "it's \"the\" plan"))
        self.assertEqual(Path(data["file"]).parent, self.tmp / "webrev")

    def test_review_works_without_the_task_list(self) -> None:
        self.assertEqual(self.review_in_hub("no-hub", "echo called > GOT"), "")
        self.review_in_hub("old", 'echo "no command" >&2; exit 2', TASKHUB_START="1")
        self.review_in_hub("missing", None, TASKHUB_START="1")
        with mock.patch.object(webrev.subprocess, "run", side_effect=subprocess.TimeoutExpired("taskhub", 5)):
            self.review_in_hub("slow", None, TASKHUB_START="1")

    def test_size_percent(self) -> None:
        self.assertEqual(webrev.size_percent("60"), 60)
        self.assertEqual(webrev.size_percent("1"), 1)
        for bad in ("0", "101"):
            with self.assertRaises(argparse.ArgumentTypeError):
                webrev.size_percent(bad)
        with self.assertRaises(ValueError):
            webrev.size_percent("big")

    def test_review_open_args(self) -> None:
        with tempfile.TemporaryDirectory() as d:
            doc = Path(d) / "a.md"
            doc.write_text("x\n", encoding="utf-8")
            cases = (("right", 60, ["--pane", "right"], ["--size-percent"]), (None, 60, ["--size-percent", "60"], ["--pane"]),
                     (None, None, ["--target", "S"], ["--size-percent", "--pane"]))
            for pane, size, has, lacks in cases:
                with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                        mock.patch.object(webrev, "agtermctl", return_value=done(1, "", "boom")) as m:
                    self.assertEqual(webrev.review(doc, ReviewOptions(pane, None, "", size)), 1)
                args = list(m.call_args.args)
                i = args.index(has[0])
                self.assertEqual(args[i:i + 2], has)
                for flag in lacks:
                    self.assertNotIn(flag, args)

    def test_review_open_args_fit(self) -> None:
        cases = (("draft.txt", "fix(x): subject\n\nbody line\n", ["--width", "842", "--height", "170"]),
                 ("comment.md", "short note\n", ["--width", "674", "--height", "132"]))
        with tempfile.TemporaryDirectory() as d:
            for name, body, want in cases:
                doc = Path(d) / name
                doc.write_text(body, encoding="utf-8")
                with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                        mock.patch.object(webrev, "agtermctl", return_value=done(1, "", "boom")) as m:
                    self.assertEqual(webrev.review(doc, ReviewOptions(fit=True)), 1)
                args = list(m.call_args.args)
                i = args.index("--size-percent")
                self.assertEqual(args[i:i + 6], ["--size-percent", "95", *want])
                self.assertNotIn("--pane", args)

    def test_fit_rows(self) -> None:
        cases = [("", 80, 1), ("a", 80, 1), ("a\n", 80, 1), ("a\n\n", 80, 2), ("a\n\nb\n", 80, 3),
                 ("x" * 80 + "\n", 80, 1), ("x" * 81 + "\n", 80, 2), ("x" * 161, 80, 3), ("a\r\nb\r\n", 80, 2),
                 ("x" * 150, 100, 2), ("x" * 150, 60, 3)]
        for src, cols, want in cases:
            self.assertEqual(webrev.fit_rows(src, cols), want, repr((src, cols)))

    def test_fit_columns(self) -> None:
        cases = [("text", "x" * 200, 80), ("text", "short\n", 80), ("markdown", "short\n", 60),
                 ("markdown", "x" * 72 + "\nshort\n", 72), ("markdown", "x" * 400 + "\n", 100), ("markdown", "", 60)]
        for kind, src, want in cases:
            self.assertEqual(webrev.fit_columns(src, kind), want, repr((kind, src[:10])))

    def test_fit_size(self) -> None:
        self.assertEqual(webrev.fit_size("a\n", "text"), (842, 132))
        self.assertEqual(webrev.fit_size("a\n\nb\n", "text"), (842, 170))
        self.assertEqual(webrev.fit_size("short\n", "markdown"), (674, 132))
        self.assertEqual(webrev.fit_size("x" * 250 + "\n\nend\n", "markdown"), (1010, 208))

    def test_review_fit_rescales_after_open(self) -> None:
        opened = done(0, json.dumps({"result": {"pageID": "P"}}))
        with tempfile.TemporaryDirectory() as d:
            doc = Path(d) / "draft.txt"
            doc.write_text("fix(x): subject\n\nbody line\n", encoding="utf-8")
            for fit, calls in ((True, [mock.call("P", "S", 842, 170)]), (False, [])):
                with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                        mock.patch.object(webrev, "agtermctl", return_value=opened), \
                        mock.patch.object(webrev, "wait_outcome", return_value=("dismissed", "")), \
                        mock.patch.object(webrev, "zoom_fit") as z, mock.patch("sys.stderr"):
                    self.assertEqual(webrev.review(doc, ReviewOptions(fit=fit)), 2)
                self.assertEqual(z.call_args_list, calls)

    def test_review_writes_backup(self) -> None:
        opened = done(0, json.dumps({"result": {"pageID": "P"}}))
        cases = ((("submitted", "## a.md:1 ( )\nx\n"), "## a.md:1 ( )\nx\n"), (("submitted", ""), ""),
                 (("dismissed", ""), "dismissed\n"), (("error", "boom"), "pending P\n"))
        with tempfile.TemporaryDirectory() as d:
            doc = Path(d) / "a.md"
            doc.write_text("x\n", encoding="utf-8")
            for outcome, want in cases:
                out = Path(d) / "result"
                out.unlink(missing_ok=True)
                seen = []

                def wait(*_: str, out: Path = out, seen: list = seen, outcome: tuple = outcome) -> tuple[str, str]:
                    seen.append(out.read_text())
                    return outcome

                with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                        mock.patch.object(webrev, "agtermctl", return_value=opened), \
                        mock.patch.object(webrev, "wait_outcome", side_effect=wait), mock.patch("sys.stdout"), mock.patch("sys.stderr"):
                    webrev.review(doc, ReviewOptions(output=out))
                self.assertEqual(seen, ["pending P\n"], outcome)
                self.assertEqual(out.read_text(), want, outcome)

    def test_review_default_backup(self) -> None:
        opened = done(0, json.dumps({"result": {"pageID": "P"}}))
        doc = self.tmp / "a.md"
        doc.write_text("x\n", encoding="utf-8")
        with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                mock.patch.object(webrev, "agtermctl", return_value=opened), \
                mock.patch.object(webrev, "wait_outcome", return_value=("submitted", "## a.md:1 ( )\nx\n")), \
                mock.patch("sys.stdout"), mock.patch("sys.stderr") as err:
            self.assertEqual(webrev.review(doc, ReviewOptions()), 0)
        backup = self.tmp / "webrev" / "P.result"
        self.assertEqual(backup.read_text(), "## a.md:1 ( )\nx\n")
        self.assertIn(f"webrev: backup {backup}", "".join(c.args[0] for c in err.write.call_args_list))

    def test_wait_returns_submit_of_open_page(self) -> None:
        pending = done(1, '{"outcome":"pending"}')
        submitted = done(0, '{"outcome":"submitted","value":"## a.md:1 ( )\\nx\\n"}')
        with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}, clear=True), \
                mock.patch.object(webrev, "agtermctl", side_effect=[done(), pending, submitted, done()]) as m, \
                mock.patch("time.sleep"), mock.patch("sys.stdout") as out, mock.patch("sys.stderr"):
            self.assertEqual(webrev.wait("P", None, None), 0)
        calls = [c.args for c in m.call_args_list]
        # the killed waiter set the status to idle, so wait must block it again
        self.assertEqual(calls[0], ("session", "status", "blocked", "--blink", "--target", "S"))
        self.assertEqual(calls[-1], ("session", "status", "idle", "--target", "S"))
        out.write.assert_called_with("## a.md:1 ( )\nx\n")
        self.assertEqual((self.tmp / "webrev" / "P.result").read_text(), "## a.md:1 ( )\nx\n")

    def test_wait_exit_codes(self) -> None:
        for outcome, rc, backup in ((("dismissed", ""), 2, "dismissed\n"), (("error", "boom"), 1, "pending P\n")):
            with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                    mock.patch.object(webrev, "wait_outcome", return_value=outcome), mock.patch("sys.stderr"):
                self.assertEqual(webrev.wait("P", "left", self.tmp / "out"), rc)
            self.assertEqual((self.tmp / "out").read_text(), backup)
        with mock.patch.dict(os.environ, {}, clear=True), mock.patch("sys.stderr"):
            self.assertEqual(webrev.wait("P", None, None), 1)

    def test_latest_plan(self) -> None:
        cwd = os.getcwd()
        self.addCleanup(os.chdir, cwd)
        os.chdir(self.tmp)
        with self.assertRaises(ValueError):
            webrev.latest_plan()
        done_dir = self.tmp / "docs" / "plans" / "completed"
        done_dir.mkdir(parents=True)
        (done_dir / "old.md").write_text("x")
        self.assertEqual(webrev.latest_plan(), Path("docs/plans/completed/old.md"))
        # an open plan wins over a newer completed one
        (self.tmp / "docs" / "plans" / "a.md").write_text("x")
        (self.tmp / "docs" / "plans" / "b.md").write_text("x")
        os.utime(self.tmp / "docs" / "plans" / "a.md", (1, 1))
        os.utime(done_dir / "old.md", (2**31, 2**31))
        self.assertEqual(webrev.latest_plan(), Path("docs/plans/b.md"))

    def test_main_review_without_file_opens_latest_plan(self) -> None:
        with mock.patch.object(sys, "argv", ["webrev.py", "review"]), \
                mock.patch.object(webrev, "latest_plan", return_value=Path("docs/plans/p.md")), \
                mock.patch.object(webrev, "review", return_value=0) as m:
            self.assertEqual(webrev.main(), 0)
        self.assertEqual(m.call_args.args[0], Path("docs/plans/p.md"))

    def test_main_usage_errors_exit_1(self) -> None:
        for argv in (["review", "a.md", "--size", "0"], ["review", "a.md", "--size", "abc"], ["review", "a.md", "--bogus"],
                     ["review", "a.md", "--pane", "top"], ["wait"], ["wait", "P", "--fit"], []):
            with mock.patch.object(sys, "argv", ["webrev.py", *argv]), mock.patch("sys.stderr"), \
                    mock.patch.object(webrev, "review") as m, mock.patch.object(webrev, "wait") as w, \
                    self.assertRaises(SystemExit) as e:
                webrev.main()
            self.assertEqual(e.exception.code, 1, argv)
            m.assert_not_called()
            w.assert_not_called()

    def test_main_refuses_fit_with_size_or_pane(self) -> None:
        for extra in (["--size", "60"], ["--size", "95"], ["--pane", "right"]):
            with mock.patch.object(sys, "argv", ["webrev.py", "review", "draft.txt", "--fit", *extra]), \
                    mock.patch("sys.stderr"), mock.patch.object(webrev, "review") as m:
                self.assertEqual(webrev.main(), 1)
            m.assert_not_called()
        for argv, want in ((["--fit"], ReviewOptions(fit=True)), (["--size", "60"], ReviewOptions(size=60)),
                           ([], ReviewOptions())):
            with mock.patch.object(sys, "argv", ["webrev.py", "review", "draft.txt", *argv]), \
                    mock.patch.object(webrev, "review", return_value=0) as m:
                self.assertEqual(webrev.main(), 0)
            self.assertEqual(m.call_args.args[1], want)

    def test_review_marks_changes_since_last_review(self) -> None:
        opened = done(0, json.dumps({"result": {"pageID": "P"}}))
        doc = self.tmp / "a.md"
        pages = []

        def capture(file: Path, out: Path, *rest: object) -> str:
            shown = real_render(file, out, *rest)
            pages.append(doc_data(out.read_text(encoding="utf-8")))
            return shown

        real_render = webrev.render
        for body in ("one\ntwo\nthree\n", "one\n2\nthree\nfour\n"):
            doc.write_text(body, encoding="utf-8")
            with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                    mock.patch.object(webrev, "agtermctl", return_value=opened), \
                    mock.patch.object(webrev, "render", side_effect=capture), \
                    mock.patch.object(webrev, "wait_outcome", return_value=("dismissed", "")), mock.patch("sys.stderr"):
                webrev.review(doc, ReviewOptions())
        self.assertEqual((pages[0]["changed"], pages[0]["deleted"]), ([], []))
        self.assertEqual(pages[1]["changed"], [[2, 2], [4, 4]])

    def test_review_keeps_snapshot_when_open_fails(self) -> None:
        doc = self.tmp / "a.md"
        doc.write_text("x\n", encoding="utf-8")
        with mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S"}), \
                mock.patch.object(webrev, "agtermctl", return_value=done(1, "", "boom")), mock.patch("sys.stderr"):
            webrev.review(doc, ReviewOptions())
        # the user never saw this version, so the next review must not treat it as seen
        self.assertFalse(webrev.snapshot_path(doc).exists())


class TestChanges(unittest.TestCase):
    def test_changes(self) -> None:
        cases = [
            ("a\nb\nc", "a\nb\nc", [], []),
            ("a\nb\nc", "a\nB\nc", [[2, 2]], []),
            ("a\nc", "a\nb1\nb2\nc", [[2, 3]], []),
            ("a\nb\nc", "a\nc", [], [2]),
            ("a\nb", "a", [], [2]),
            ("a\nb\nc\nd", "x\nb\nd\ne", [[1, 1], [4, 4]], [3]),
        ]
        for old, new, changed, deleted in cases:
            self.assertEqual(webrev.changes(old, new), (changed, deleted), repr((old, new)))

    def test_render_marks_only_with_previous(self) -> None:
        with tempfile.TemporaryDirectory() as d:
            doc, out = Path(d) / "a.md", Path(d) / "a.html"
            doc.write_text("a\nb\n", encoding="utf-8")
            for previous, want in ((None, []), ("a\nb\n", []), ("a\nx\n", [[2, 2]])):
                webrev.render(doc, out, previous=previous)
                self.assertEqual(doc_data(out.read_text(encoding="utf-8"))["changed"], want, previous)


class TestCards(unittest.TestCase):
    SOURCE = "# Title\n\nfirst paragraph\n\nsecond paragraph\n"

    def load(self, cards: object) -> list:
        with tempfile.TemporaryDirectory() as d:
            path = Path(d) / "cards.json"
            path.write_text(json.dumps(cards), encoding="utf-8")
            return webrev.load_notes(path, self.SOURCE)

    def test_valid_cards(self) -> None:
        notes = self.load([
            {"kind": "question", "lines": "3", "text": "why?", "options": [
                {"label": "a", "description": "first", "recommended": True}, {"label": "b"}]},
            {"kind": "question", "lines": "5", "text": "which?", "multi": True, "options": [{"label": "x"}]},
            {"kind": "remark", "lines": "1-3", "text": "hm"},
            {"kind": "change", "lines": None, "text": "done"},
        ])
        self.assertEqual([n.id for n in notes], ["A1", "A2", "A3", "A4"])
        self.assertEqual(notes[0].options, [{"label": "a", "description": "first", "recommended": True},
                                            {"label": "b", "description": ""}])
        self.assertEqual((notes[1].multi, notes[2].lines, notes[3].lines), (True, [1, 3], []))

    def test_bad_cards_name_the_card(self) -> None:
        ok = {"kind": "remark", "lines": "3", "text": "x"}
        cases = [
            ([], "non-empty JSON array"),
            ({"kind": "remark"}, "non-empty JSON array"),
            ([ok, {"kind": "note", "lines": "3", "text": "x"}], "A2: kind must be"),
            ([{"kind": "remark", "lines": "3"}], "A1: missing text"),
            ([{"kind": "remark", "lines": "3", "text": " "}], "A1: text must be"),
            ([{"kind": "remark", "lines": "3", "text": "x", "extra": 1}], "A1: unknown key extra"),
            ([{"kind": "remark", "lines": "9", "text": "x"}], "A1: lines 9 is outside 1..5"),
            ([{"kind": "remark", "lines": "3-2", "text": "x"}], "outside"),
            ([{"kind": "remark", "lines": 3, "text": "x"}], 'A1: lines must be "N"'),
            ([{"kind": "remark", "lines": "2", "text": "x"}], "A1: lines 2 are blank"),
            ([{"kind": "remark", "lines": "3", "text": "x", "options": [{"label": "a"}]}], "options need kind question"),
            ([{"kind": "question", "lines": "3", "text": "x", "options": []}], "options must be a non-empty"),
            ([{"kind": "question", "lines": "3", "text": "x", "options": [{"label": "a"}, {"label": "a"}]}], "duplicate"),
            ([{"kind": "question", "lines": "3", "text": "x", "options": [
                {"label": "a", "recommended": True}, {"label": "b", "recommended": True}]}], "only one option"),
            ([{"kind": "question", "lines": "3", "text": "x", "options": [{"label": "a", "checked": True}]}], "unknown option key"),
            ([{"kind": "question", "lines": "3", "text": "x", "multi": True}], "multi needs options"),
        ]
        for cards, want in cases:
            with self.assertRaises(ValueError) as e:
                self.load(cards)
            self.assertIn(want, str(e.exception), cards)

    def test_render_carries_cards(self) -> None:
        with tempfile.TemporaryDirectory() as d:
            doc, out, cards = Path(d) / "a.md", Path(d) / "a.html", Path(d) / "c.json"
            doc.write_text(self.SOURCE, encoding="utf-8")
            cards.write_text(json.dumps([{"kind": "change", "lines": "3", "text": "</script>"}]), encoding="utf-8")
            webrev.render(doc, out, notes=cards)
            data = doc_data(out.read_text(encoding="utf-8"))
            self.assertEqual(data["agent_notes"], [{"id": "A1", "kind": "change", "text": "</script>",
                                                    "lines": [3, 3], "options": [], "multi": False}])

    def test_main_passes_notes(self) -> None:
        with mock.patch.object(sys, "argv", ["webrev.py", "review", "a.md", "--notes", "c.json"]), \
                mock.patch.object(webrev, "review", return_value=0) as m:
            self.assertEqual(webrev.main(), 0)
        self.assertEqual(m.call_args.args[1], ReviewOptions(notes=Path("c.json")))


def user(text: object, **extra: object) -> dict:
    return {"type": "user", "message": {"content": text}, "timestamp": "2026-12-20T10:00:00Z", **extra}


def assistant(mid: str, text: str, stamp: str = "2026-12-20T10:01:00Z") -> dict:
    return {"type": "assistant", "message": {"id": mid, "content": [{"type": "text", "text": text}]}, "timestamp": stamp}


class TestReply(unittest.TestCase):
    def setUp(self) -> None:
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        patcher = mock.patch("tempfile.gettempdir", return_value=tmp.name)
        patcher.start()
        self.addCleanup(patcher.stop)
        env = mock.patch.dict(os.environ, {"AGTERM_SESSION_ID": "S", "AGTERM_PANE": "left"}, clear=True)
        env.start()
        self.addCleanup(env.stop)

    def transcript(self, records: list) -> Path:
        path = self.tmp / "t.jsonl"
        path.write_text("\n".join(json.dumps(r) for r in records) + "\nnot json\n", encoding="utf-8")
        return path

    def test_previous_exchange_skips_what_nobody_typed(self) -> None:
        path = self.transcript([
            user("older question"),
            assistant("m0", "older answer"),
            user("the question<system-reminder>noise</system-reminder>"),
            assistant("m1", "part one, "),
            assistant("m1", "part two"),
            {"type": "assistant", "message": {"id": "m2", "content": [{"type": "tool_use", "name": "Bash"}]}},
            user([{"type": "tool_result", "content": "out"}]),
            user("<task-notification>done</task-notification>"),
            user("meta", isMeta=True),
            {**assistant("sub", "subagent text"), "isSidechain": True},
            assistant("m3", "second reply"),
            user("<command-message>agterm:annotate</command-message>\n<command-name>/agterm:annotate</command-name>"),
            assistant("m4", "reply to the annotate prompt"),
        ])
        opening, replies = webrev.previous_exchange(path)
        self.assertEqual(opening[0], "the question")
        self.assertEqual([t for t, _ in replies], ["part one, part two", "second reply"])

    def test_previous_exchange_skips_local_commands(self) -> None:
        # regression: /plugin and /reload-plugins before /agterm:annotate are typed but get no reply,
        # so the exchange was the empty one after the last of them
        path = self.transcript([
            user("the question"),
            assistant("m1", "the answer"),
            user("<command-name>/plugin</command-name>"),
            user("<local-command-stdout>updated</local-command-stdout>"),
            user("<command-name>/reload-plugins</command-name>"),
            user("<command-name>/agterm:annotate</command-name>"),
        ])
        opening, replies = webrev.previous_exchange(path)
        self.assertEqual(opening[0], "the question")
        self.assertEqual([t for t, _ in replies], ["the answer"])

    def test_previous_exchange_needs_two_prompts(self) -> None:
        self.assertEqual(webrev.previous_exchange(self.transcript([user("only"), assistant("m", "x")])), (("", ""), []))

    def test_previous_exchange_caps_replies(self) -> None:
        records = [user("q")] + [assistant(f"m{i}", f"r{i}") for i in range(20)] + [user("annotate")]
        _, replies = webrev.previous_exchange(self.transcript(records))
        self.assertEqual([t for t, _ in replies], [f"r{i}" for i in range(8, 20)])

    def test_reply_markdown(self) -> None:
        md = webrev.reply_markdown(("ask", "2026-12-20T10:00:00Z"), [
            ("# Heading\n\n```sh\n# comment\n```", "2026-12-20T10:01:00Z"), ("plain", "2026-12-20T10:02:00Z")])
        lines = md.splitlines()
        self.assertTrue(lines[0].endswith("· what you asked"))
        self.assertIn("## Heading", lines)
        self.assertIn("# comment", lines)
        self.assertEqual([line.split("· ")[1] for line in lines if line.startswith("# ") and "·" in line],
                         ["what you asked", "reply 1", "reply 2"])

    def test_record_then_reply(self) -> None:
        path = self.transcript([user("q"), assistant("m", "the answer"), user("annotate")])
        self.assertEqual(webrev.record_transcript(json.dumps({"transcript_path": str(path)})), 0)
        out = self.tmp / "reply.md"
        with mock.patch("sys.stdout"):
            self.assertEqual(webrev.reply(out), 0)
        self.assertIn("the answer", out.read_text(encoding="utf-8"))

    def test_record_is_per_pane_and_never_fails(self) -> None:
        for stdin in ("not json", "[]", "{}", '{"transcript_path": 3}'):
            self.assertEqual(webrev.record_transcript(stdin), 0)
        self.assertFalse(webrev.transcript_record().exists())
        webrev.record_transcript('{"transcript_path": "/a"}')
        with mock.patch.dict(os.environ, {"AGTERM_PANE": "right"}):
            self.assertFalse(webrev.transcript_record().exists())
        with mock.patch.dict(os.environ, {}, clear=True):
            self.assertEqual(webrev.record_transcript('{"transcript_path": "/a"}'), 0)

    def test_reply_errors(self) -> None:
        out = self.tmp / "reply.md"
        with mock.patch("sys.stderr") as err:
            self.assertEqual(webrev.reply(out), 1)
        self.assertIn("no transcript on record", "".join(c.args[0] for c in err.write.call_args_list))
        webrev.record_transcript(json.dumps({"transcript_path": str(self.tmp / "gone.jsonl")}))
        with mock.patch("sys.stderr"):
            self.assertEqual(webrev.reply(out), 1)
        webrev.record_transcript(json.dumps({"transcript_path": str(self.transcript([user("only")]))}))
        with mock.patch("sys.stderr"):
            self.assertEqual(webrev.reply(out), 1)
        self.assertFalse(out.exists())


if __name__ == "__main__":
    unittest.main()
