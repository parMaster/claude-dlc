#!/usr/bin/env python3
"""Regression checks for limits-panel.py."""

from __future__ import annotations

import contextlib
import importlib.util
import io
import json
import os
import stat
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

SCRIPT = Path(__file__).resolve().parent.parent / "plugins" / "agterm" / "scripts" / "limits-panel.py"
# it imports inbox.py from its own folder
sys.path.insert(0, str(SCRIPT.parent))
SPEC = importlib.util.spec_from_file_location("limits_panel", SCRIPT)
lp = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(lp)

WEEK, FIVE = 10080, 300


def codex_record(primary: dict | None, secondary: dict | None, ts: str = "2026-12-21T17:32:00.820Z") -> str:
    limits = {"limit_id": "codex", "primary": primary, "secondary": secondary}
    return json.dumps({"timestamp": ts, "type": "event_msg",
                       "payload": {"type": "token_count", "info": None, "rate_limits": limits}})


def win(pct: float, minutes: int, resets: int) -> dict:
    return {"used_percent": pct, "window_minutes": minutes, "resets_at": resets}


class Sandbox(unittest.TestCase):
    """A temp HOME with XDG_STATE_HOME, XDG_CONFIG_HOME and CODEX_HOME inside it."""

    def setUp(self) -> None:
        self.tmp = Path(tempfile.mkdtemp())
        self.state = self.tmp / "state"
        self.codex = self.tmp / "codex"
        env = {"XDG_STATE_HOME": str(self.state), "XDG_CONFIG_HOME": str(self.tmp / "config"),
               "CODEX_HOME": str(self.codex), "HOME": str(self.tmp)}
        patcher = mock.patch.dict(os.environ, env)
        patcher.start()
        self.addCleanup(patcher.stop)
        os.environ.pop("AGTERM_SOCKET", None)
        self.data = self.state / "claude-dlc" / "limits-panel"

    def tearDown(self) -> None:
        import shutil
        shutil.rmtree(self.tmp, ignore_errors=True)

    def claude_file(self, label: str, **windows) -> None:
        self.data.mkdir(parents=True, exist_ok=True)
        body = {"label": label, "updated_at": 1700000000, **windows}
        (self.data / f"claude-{label}.json").write_text(json.dumps(body))

    def codex_log(self, day: str, name: str, *lines: str) -> Path:
        folder = self.codex / "sessions" / Path(day)
        folder.mkdir(parents=True, exist_ok=True)
        path = folder / f"rollout-{name}.jsonl"
        path.write_text("\n".join(lines) + "\n")
        return path

    def limits_js(self) -> dict:
        text = (self.data / "limits.js").read_text()
        self.assertTrue(text.startswith("window.LIMITS = "))
        return json.loads(text.removeprefix("window.LIMITS = ").rstrip().rstrip(";"))

    def run_main(self, *args: str) -> tuple[int, str, str]:
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = lp.main(["limits-panel.py", *args])
        return code, out.getvalue(), err.getvalue()


class TestCollect(Sandbox):
    def test_claude_only(self) -> None:
        self.claude_file("claude", seven_day={"used_percentage": 53, "resets_at": 1800000000},
                         five_hour={"used_percentage": 33.5, "resets_at": 1790000000})
        self.assertEqual(self.run_main("collect"), (0, "", ""))
        rows = self.limits_js()["rows"]
        self.assertEqual(rows, [{"label": "claude", "week": {"pct": 53.0, "resets_at": 1800000000},
                                 "five": {"pct": 33.5, "resets_at": 1790000000}, "updated_at": 1700000000}])

    def test_codex_only(self) -> None:
        self.data.mkdir(parents=True)
        self.codex_log("2026/12/21", "a", codex_record(win(3, FIVE, 100), win(20, WEEK, 200)))
        self.assertEqual(self.run_main("collect"), (0, "", ""))
        [row] = self.limits_js()["rows"]
        self.assertEqual(row["label"], "codex")
        self.assertEqual(row["week"], {"pct": 20.0, "resets_at": 200})
        self.assertEqual(row["five"], {"pct": 3.0, "resets_at": 100})
        self.assertEqual(row["updated_at"], 1797874320)

    def test_both_sorted_claude_first(self) -> None:
        self.claude_file("work", seven_day={"used_percentage": 1, "resets_at": 1})
        self.claude_file("claude", seven_day={"used_percentage": 2, "resets_at": 2})
        self.codex_log("2026/12/21", "a", codex_record(None, win(5, WEEK, 3)))
        lp.collect()
        self.assertEqual([r["label"] for r in self.limits_js()["rows"]], ["claude", "work", "codex"])

    def test_neither_writes_empty_rows(self) -> None:
        self.data.mkdir(parents=True)
        self.assertEqual(self.run_main("collect"), (0, "", ""))
        self.assertEqual(self.limits_js()["rows"], [])

    def test_no_data_folder_writes_nothing(self) -> None:
        self.assertEqual(self.run_main("collect"), (0, "", ""))
        self.assertFalse(self.data.exists())

    def test_windows_picked_by_length_not_name(self) -> None:
        self.data.mkdir(parents=True)
        self.codex_log("2026/12/21", "a", codex_record(win(40, WEEK, 9), win(7, FIVE, 8)))
        [row] = lp.collect()
        self.assertEqual(row["week"]["pct"], 40.0)
        self.assertEqual(row["five"]["pct"], 7.0)

    def test_newest_codex_record_wins(self) -> None:
        self.data.mkdir(parents=True)
        self.codex_log("2026/12/20", "old", codex_record(None, win(90, WEEK, 1)))
        newest = self.codex_log("2026/12/21", "new", codex_record(None, win(10, WEEK, 1)),
                                codex_record(None, win(11, WEEK, 1)), '{"type":"event_msg","payload":{}}')
        os.utime(newest, (2000000000, 2000000000))
        [row] = lp.collect()
        self.assertEqual(row["week"]["pct"], 11.0)

    def test_log_without_limits_falls_back_to_older_one(self) -> None:
        self.data.mkdir(parents=True)
        self.codex_log("2026/12/20", "old", codex_record(None, win(12, WEEK, 1)))
        self.codex_log("2026/12/21", "new", '{"type":"session_meta"}')
        [row] = lp.collect()
        self.assertEqual(row["week"]["pct"], 12.0)

    def test_broken_claude_file_is_skipped(self) -> None:
        self.data.mkdir(parents=True)
        (self.data / "claude-bad.json").write_text("{not json")
        self.claude_file("claude", seven_day={"used_percentage": 2, "resets_at": 2})
        lp.collect()
        self.assertEqual([r["label"] for r in self.limits_js()["rows"]], ["claude"])

    def test_collect_swallows_errors(self) -> None:
        with mock.patch.object(lp, "collect", side_effect=RuntimeError("boom")):
            code, out, err = self.run_main("collect")
        self.assertEqual((code, out), (0, ""))
        self.assertIn("boom", err)


class TestSetup(Sandbox):
    def setUp(self) -> None:
        super().setUp()
        self.log = self.tmp / "agtermctl.log"
        fake = self.tmp / "agtermctl"
        fake.write_text(f'#!/bin/sh\necho "$@" >> "{self.log}"\n')
        fake.chmod(fake.stat().st_mode | stat.S_IEXEC)
        os.environ["AGTERMCTL"] = str(fake)
        self.conf = self.tmp / "config" / "agterm" / "hooks.conf"
        self.keymap = self.conf.with_name("keymap.conf")

    def test_adds_the_lines_once_and_opens_the_panel(self) -> None:
        self.conf.parent.mkdir(parents=True)
        self.conf.write_text("# mine\non message x\n")
        self.keymap.write_text('map cmd+d toggle_split\ncommand "Mine" cmd+1 ./x.sh\n')
        self.claude_file("claude", seven_day={"used_percentage": 2, "resets_at": 2})
        code, out, _ = self.run_main("setup")
        self.assertEqual(code, 0, out)
        self.assertIn("rows: claude", out)
        conf = self.conf.read_text()
        self.assertTrue(conf.startswith("# mine\non message x\n\n"))
        inbox = SCRIPT.with_name("inbox.py")
        self.assertEqual([line for line in conf.splitlines() if line.startswith("on ")], [
            "on message x",
            f'on status python3 "{SCRIPT}" collect',
            f'on status python3 "{inbox}" refresh',
            f'on app.launched python3 "{inbox}" refresh --now'])
        keymap = self.keymap.read_text()
        self.assertTrue(keymap.startswith('map cmd+d toggle_split\ncommand "Mine" cmd+1 ./x.sh\n\n'))
        self.assertTrue(keymap.endswith(f'\ncommand "Inbox Done" python3 "{inbox}" done\n'))
        self.assertTrue((self.data / "limits.html").is_file())
        self.assertTrue((self.data / "inbox").is_dir())
        self.assertEqual((self.data / "inbox.js").read_text(), "window.INBOX = [];\n")

        self.run_main("setup")
        self.assertEqual(self.conf.read_text(), conf)
        self.assertEqual(self.keymap.read_text(), keymap)

        calls = self.log.read_text().splitlines()
        self.assertEqual(calls.count("hooks reload"), 1)
        self.assertEqual(calls.count("keymap reload"), 1)
        opens = [c for c in calls if c.startswith("sidebar panel open")]
        self.assertEqual(len(opens), 2)
        self.assertIn(f"--html {self.data}/limits.html --cwd {self.data} --js --height 200 --all-windows", opens[0])

    def test_keeps_the_keymap_when_the_new_line_breaks_it(self) -> None:
        self.conf.parent.mkdir(parents=True)
        self.keymap.write_text("# mine\n")
        fake = Path(os.environ["AGTERMCTL"])
        fake.write_text('#!/bin/sh\n[ "$1 $2" = "keymap check" ] || exit 0\n'
                        'grep -q "Inbox Done" "$3" || exit 0\necho "line 4: bad" >&2\nexit 1\n')
        _, out, _ = self.run_main("setup")
        self.assertIn("won't work: line 4: bad", out)
        self.assertEqual(self.keymap.read_text(), "# mine\n")

    def test_an_old_keymap_error_does_not_block_the_line(self) -> None:
        self.conf.parent.mkdir(parents=True)
        self.keymap.write_text("nonsense\n")
        fake = Path(os.environ["AGTERMCTL"])
        fake.write_text('#!/bin/sh\n[ "$1 $2" = "keymap check" ] || exit 0\necho "line 1: bad" >&2\nexit 1\n')
        self.run_main("setup")
        self.assertIn("Inbox Done", self.keymap.read_text())

    def test_a_linked_conf_stays_a_link(self) -> None:
        self.conf.parent.mkdir(parents=True)
        real = self.tmp / "dotfiles-hooks.conf"
        real.write_text("# mine\n")
        real.chmod(0o644)
        self.conf.symlink_to(real)
        self.run_main("setup")
        self.assertTrue(self.conf.is_symlink())
        self.assertIn("limits-panel.py", real.read_text())
        self.assertEqual(real.stat().st_mode & 0o777, 0o644)

    def test_creates_hooks_conf_when_missing(self) -> None:
        self.run_main("setup")
        self.assertIn("limits-panel.py\" collect", self.conf.read_text())

    def test_passes_the_socket(self) -> None:
        os.environ["AGTERM_SOCKET"] = "/tmp/agterm.sock"
        self.run_main("setup")
        calls = [c for c in self.log.read_text().splitlines() if not c.startswith("keymap check")]
        self.assertEqual(len(calls), 3)
        self.assertTrue(all(c.endswith("--socket /tmp/agterm.sock") for c in calls))

    def test_reports_a_failed_open(self) -> None:
        fake = Path(os.environ["AGTERMCTL"])
        fake.write_text('#!/bin/sh\necho "panel unavailable" >&2\nexit 1\n')
        code, out, _ = self.run_main("setup")
        self.assertEqual(code, 1)
        self.assertIn("agtermctl: panel unavailable", out)

    def test_hook_points_to_the_marketplace_copy_from_the_cache(self) -> None:
        plugins = self.tmp.resolve() / "plugins"
        cached = plugins / "cache/parmaster-claude-dlc/agterm/2.7.0/scripts/limits-panel.py"
        stable = plugins / "marketplaces/parmaster-claude-dlc/plugins/agterm/scripts/limits-panel.py"
        stable.parent.mkdir(parents=True)
        stable.touch()
        with mock.patch.object(lp, "__file__", str(cached)):
            self.assertEqual(lp.hook_script(), stable)
            # a marketplace copy from before the inbox has no such script yet
            self.assertEqual(lp.hook_script("inbox.py"), cached.with_name("inbox.py"))
            stable.with_name("inbox.py").touch()
            self.assertEqual(lp.hook_script("inbox.py"), stable.with_name("inbox.py"))

    def test_hook_points_to_the_cache_without_a_marketplace_copy(self) -> None:
        # Codex installs plugins only into a versioned cache
        cached = self.tmp.resolve() / "codex/plugins/cache/parmaster-claude-dlc/agterm/2.7.0/scripts/limits-panel.py"
        with mock.patch.object(lp, "__file__", str(cached)):
            self.assertEqual(lp.hook_script(), cached)

    def test_replaces_lines_for_another_path(self) -> None:
        self.conf.parent.mkdir(parents=True)
        self.conf.write_text('# mine\n\n# Refresh the limits sidebar panel after each agent turn.\n'
                             'on status python3 "/old/2.6.0/scripts/limits-panel.py" collect\non message x\n')
        self.keymap.write_text('command "Inbox Done" cmd+9 python3 "/old/inbox.py" done\nmap cmd+d toggle_split\n')
        self.assertTrue(lp.add_hook_lines(self.conf))
        hooks = self.conf.read_text()
        self.assertTrue(hooks.startswith(
            '# mine\n\non message x\n\n# Refresh the limits sidebar panel after each agent turn.\n'
            f'on status python3 "{SCRIPT}" collect\n\n'), hooks)
        self.assertNotIn("/old/", hooks)
        self.assertFalse(lp.add_hook_lines(self.conf))

        with mock.patch.object(lp, "hook_script", lambda name="limits-panel.py": Path("/newer") / name):
            self.assertTrue(lp.add_hook_lines(self.conf))
        moved = self.conf.read_text()
        self.assertNotIn(str(SCRIPT.parent), moved)
        self.assertEqual(moved.count("/newer/"), 3)
        self.assertEqual(moved.count("#"), hooks.count("#"))

        self.run_main("setup")
        self.assertEqual(self.keymap.read_text().count("Inbox Done"), 1)
        self.assertTrue(self.keymap.read_text().startswith("map cmd+d toggle_split\n"))

    def test_paths_start_from_the_home_folder_when_the_shell_can_expand_it(self) -> None:
        home = self.tmp.resolve()
        self.assertEqual(lp.shell_path(home / ".claude/x-1/inbox.py"), "~/.claude/x-1/inbox.py")
        self.assertEqual(lp.shell_path(home / "my dir/inbox.py"), f'"{home}/my dir/inbox.py"')
        self.assertEqual(lp.shell_path(Path("/opt/inbox.py")), '"/opt/inbox.py"')

    def test_hook_points_to_itself_from_a_checkout(self) -> None:
        self.assertEqual(lp.hook_script(), SCRIPT)


if __name__ == "__main__":
    unittest.main()
