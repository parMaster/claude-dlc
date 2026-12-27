#!/usr/bin/env python3
"""Regression checks for inbox.py, with real git remotes and a fake gh that plays back responses."""

from __future__ import annotations

import contextlib
import importlib.util
import io
import json
import os
import shutil
import signal
import subprocess
import tempfile
import time
import unittest
from pathlib import Path
from unittest import mock

SCRIPT = Path(__file__).resolve().parent.parent / "plugins" / "agterm" / "scripts" / "inbox.py"
SPEC = importlib.util.spec_from_file_location("inbox", SCRIPT)
ib = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(ib)

REPO = "acme/web"
SHA = "a" * 40
SHA2 = "b" * 40


def run(name: str, conclusion: str | None = "SUCCESS", started: str = "2026-12-27T10:00:00Z", event: str = "push") -> dict:
    """A check run; no conclusion means it still runs."""
    return {"__typename": "CheckRun", "name": name, "status": "COMPLETED" if conclusion else "IN_PROGRESS",
            "conclusion": conclusion, "startedAt": started, "detailsUrl": f"https://github.com/acme/web/runs/{name}",
            "checkSuite": {"workflowRun": {"event": event, "workflow": {"name": "ci"}}}}


def pr(number: int = 7, state: str = "OPEN", title: str = "Add a button", fork: bool = False, head: str = SHA) -> dict:
    return {"number": number, "title": title, "url": f"https://github.com/acme/web/pull/{number}", "state": state,
            "isCrossRepository": fork, "headRefOid": head}


def answer(*jobs: dict, prs: tuple = (), head: str = SHA, after: str | None = None) -> dict:
    page = {"hasNextPage": bool(after), "endCursor": after}
    rollup = {"contexts": {"pageInfo": page, "nodes": list(jobs)}} if jobs else None
    return {"data": {"repository": {"object": {"statusCheckRollup": rollup}, "ref": {"target": {"oid": head}},
                                    "pullRequests": {"nodes": list(prs)}}}}


class Sandbox(unittest.TestCase):
    """A set-up panel in a temp HOME, inside an agterm session, with gh and agtermctl replaced."""

    def setUp(self) -> None:
        self.tmp = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        self.bin = self.tmp / "bin"
        self.bin.mkdir()
        env = {"XDG_STATE_HOME": str(self.tmp / "state"), "HOME": str(self.tmp), "AGTERM_SESSION_ID": "S1",
               "CLAUDE_CODE_ENTRYPOINT": "cli", "PATH": f"{self.bin}:{os.environ['PATH']}",
               "GIT_CONFIG_GLOBAL": str(self.tmp / "gitconfig"), "GIT_CONFIG_NOSYSTEM": "1"}
        patcher = mock.patch.dict(os.environ, env)
        patcher.start()
        self.addCleanup(patcher.stop)
        for name in ("AGTERM_SOCKET", "AGT_SOCKET", "AGT_WINDOW_ID", "AGTERMCTL"):
            os.environ.pop(name, None)
        self.data = self.tmp / "state" / "claude-dlc" / "limits-panel"
        (self.data / "inbox").mkdir(parents=True)

        self.spawned: list[tuple] = []
        for name, value in (("spawn", lambda *args: self.spawned.append(args)), ("POLL_SECONDS", 0),
                            ("RECORD_WAIT_SECONDS", 0.3)):
            patch = mock.patch.object(ib, name, value)
            patch.start()
            self.addCleanup(patch.stop)
        self.gh()

    def program(self, name: str, text: str) -> None:
        path = self.bin / name
        path.write_text(text)
        path.chmod(0o755)

    def gh(self, *responses) -> None:
        """Play these back, one per call; the last one repeats. None is a failing call, a string is printed raw."""
        folder = self.tmp / "responses"
        shutil.rmtree(folder, ignore_errors=True)
        folder.mkdir()
        for i, response in enumerate(responses or (None,)):
            text = "FAIL" if response is None else response if isinstance(response, str) else json.dumps(response)
            (folder / str(i)).write_text(text)
        self.program("gh", f"""#!/bin/sh
cd "{folder}"
printf '%s\\n' "$*" | tr '\\n' ' ' >> calls; echo >> calls
n=$(cat next 2>/dev/null || echo 0)
[ -f "$((n + 1))" ] && echo $((n + 1)) > next
[ "$(cat $n)" = FAIL ] && {{ echo "HTTP 502" >&2; exit 1; }}
cat $n
""")

    def gh_calls(self) -> list[str]:
        path = self.tmp / "responses" / "calls"
        return path.read_text().splitlines() if path.exists() else []

    def push(self, branch: str = "fix/x", sha: str = SHA, age: float = 0, session: str = "S1", opened: bool = False) -> str:
        ib.record({"repo": REPO, "branch": branch, "sha": sha, "pr_created": opened}, session, time.time() - age)
        return ib.item_id(REPO, branch)

    def main(self, *args: str, stdin: str = "") -> tuple[int, str, str]:
        out, err = io.StringIO(), io.StringIO()
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err), \
                mock.patch.object(ib.sys, "stdin", io.StringIO(stdin)):
            code = ib.main(["inbox.py", *args])
        self.assertFalse((self.data / "inbox" / "last-error.txt").exists(),
                         (self.data / "inbox" / "last-error.txt").exists()
                         and (self.data / "inbox" / "last-error.txt").read_text())
        return code, out.getvalue(), err.getvalue()

    def bash(self, hook: str, command: str, cwd: Path | None = None) -> tuple[int, str, str]:
        return self.main(hook, stdin=json.dumps({"tool_input": {"command": command}, "cwd": str(cwd or self.tmp)}))

    def page(self) -> list[dict]:
        text = (self.data / "inbox.js").read_text()
        return json.loads(text.removeprefix("window.INBOX = ").rstrip().rstrip(";"))


class TestPush(Sandbox):
    """The hook, against a real clone whose origin URL says GitHub and whose pushes go to a local folder."""

    def setUp(self) -> None:
        super().setUp()
        self.remote, self.repo = self.tmp / "remote.git", self.tmp / "web"
        (self.tmp / "gitconfig").write_text(
            f'[user]\nname = t\nemail = t@t\n[init]\ndefaultBranch = main\n'
            f'[url "{self.remote}"]\ninsteadOf = git@github.com:acme/web.git\n')
        subprocess.run(["git", "init", "-q", "--bare", str(self.remote)], check=True)
        subprocess.run(["git", "init", "-q", str(self.repo)], check=True)
        self.git("remote", "add", "origin", "git@github.com:acme/web.git")
        self.git("checkout", "-q", "-b", "feature/TASK-1-add")
        self.commit()

    def git(self, *args: str) -> str:
        return subprocess.run(["git", "-C", str(self.repo), *args], check=True, capture_output=True, text=True).stdout

    def commit(self) -> str:
        self.git("commit", "-q", "--allow-empty", "-m", "x")
        return self.git("rev-parse", "HEAD").strip()

    def shell(self, *args: str, cwd: Path | None = None) -> str:
        """Run `git <args>` and then the hook for it, as Claude Code does; returns what the hook printed."""
        self.git(*args)
        code, out, err = self.bash("hook", "git " + " ".join(args), cwd or self.repo)
        self.assertEqual((code, err), (0, ""))
        return out

    def test_a_push_adds_one_item_and_the_next_push_updates_it(self) -> None:
        out = json.loads(self.shell("push", "-u", "origin", "HEAD"))["hookSpecificOutput"]
        self.assertEqual(out["hookEventName"], "PostToolUse")
        self.assertIn("acme/web feature/TASK-1-add", out["additionalContext"])
        [item] = ib.items()
        self.assertEqual((item["repo"], item["branch"], item["session"], item["ci"]),
                         (REPO, "feature/TASK-1-add", "S1", "waiting"))
        self.assertEqual(self.page()[0]["url"], "https://github.com/acme/web/tree/feature/TASK-1-add")

        os.environ["AGTERM_SESSION_ID"] = "S2"
        sha = self.commit()
        self.assertIn("watches CI", self.shell("push"))
        [again] = ib.items()
        self.assertEqual((again["id"], again["sha"], again["session"]), (item["id"], sha, "S2"))
        self.assertGreater(again["changed"], item["changed"])

    def test_two_branches_are_two_items(self) -> None:
        self.shell("push", "-u", "origin", "HEAD")
        self.git("checkout", "-q", "-b", "other")
        self.shell("push", "origin", "HEAD")
        self.assertEqual(len(ib.items()), 2)

    def test_a_push_that_moves_no_branch_changes_nothing(self) -> None:
        self.git("tag", "v1")
        self.assertEqual(self.shell("push", "--dry-run", "origin", "HEAD"), "")
        self.assertEqual(self.shell("push", "origin", "v1"), "")
        self.assertEqual(ib.items(), [])

        self.shell("push", "-u", "origin", "HEAD")
        before = ib.items()
        self.assertEqual(self.shell("push"), "")
        self.git("push", "-q", "origin", "HEAD:refs/heads/old")
        self.assertEqual(self.shell("push", "origin", "--delete", "old"), "")
        self.assertEqual(ib.items(), before)

    def test_a_push_of_nothing_does_not_bring_a_done_item_back(self) -> None:
        self.shell("push", "-u", "origin", "HEAD")
        ib.delete(ib.items()[0]["id"])
        self.assertEqual(self.shell("push"), "")
        self.assertEqual(ib.items(), [])
        self.commit()
        self.shell("push")
        self.assertEqual(len(ib.items()), 1)

    def test_an_old_push_is_not_this_commands_push(self) -> None:
        self.git("push", "-q", "-u", "origin", "HEAD")
        with mock.patch.object(ib.time, "time", return_value=time.time() + ib.PUSH_WINDOW_SECONDS + 5):
            self.bash("hook", "git push", self.repo)
        self.assertEqual(ib.items(), [])
        # a push from a terminal some seconds before a command that took 100 ms
        event = {"tool_input": {"command": "git push"}, "cwd": str(self.repo), "duration_ms": 100}
        with mock.patch.object(ib.time, "time", return_value=time.time() + 10):
            self.main("hook", stdin=json.dumps(event))
            self.assertEqual(ib.items(), [])
            self.main("hook", stdin=json.dumps({**event, "duration_ms": 20000}))
        self.assertEqual(len(ib.items()), 1)

    def test_finds_the_repo_the_command_names(self) -> None:
        for command in (f"git -C {self.repo} push", f'cd "{self.repo}" && git push', "cd web; git push",
                        "git -C web push -q origin HEAD"):
            with self.subTest(command):
                self.commit()
                self.git("push", "-q", "-u", "origin", "HEAD")
                self.assertIn("watches CI", self.bash("hook", command, self.tmp)[1])

    def test_opening_a_pr_brings_the_branch_back_and_watches_again(self) -> None:
        self.shell("push", "-u", "origin", "HEAD")
        iid = ib.items()[0]["id"]
        ib.delete(iid)
        self.assertEqual(self.bash("hook", 'git commit -m "document gh pr create"', self.repo)[1], "")
        self.assertEqual(self.bash("hook", "gh pr create --fill --dry-run", self.repo)[1], "")
        self.assertEqual(ib.items(), [])
        body = "gh pr create --title x --body \"$(cat <<'EOF'\ndon't stop\nEOF\n)\""
        self.assertIn("watches CI", self.bash("hook", body, self.repo)[1])
        ib.update(iid, ib.items()[0]["sha"], lambda it: it.update(ci="passed", total=1, passed=1))
        self.bash("hook", "gh pr create --fill", self.repo)
        self.assertEqual(ib.items()[0]["ci"], "waiting")

    def test_other_hosts_and_other_commands_are_ignored(self) -> None:
        self.git("push", "-q", "-u", "origin", "HEAD")
        self.assertEqual(self.bash("hook", "ls", self.repo)[1], "")
        self.git("remote", "set-url", "origin", "git@gitlab.com:acme/web.git")
        self.assertEqual(self.bash("hook", "git push", self.repo)[1], "")
        self.assertEqual(self.bash("hook", "git push", self.tmp)[1], "")
        self.assertEqual(ib.items(), [])

    def test_the_watcher_follows_what_the_hook_recorded(self) -> None:
        self.gh(answer(run("lint", "FAILURE")))
        self.git("push", "-q", "-u", "origin", "HEAD")
        self.assertEqual(self.bash("watch-hook", "git push", self.repo), (0, "", ""))
        self.assertEqual(ib.items(), [])

        self.bash("hook", "git push", self.repo)
        self.gh(answer(run("lint", "FAILURE"), head=ib.items()[0]["sha"]))
        code, out, err = self.bash("watch-hook", "git push", self.repo)
        self.assertEqual((code, out), (2, ""))
        self.assertIn("- lint: https://github.com/acme/web/runs/lint", err)

    def test_remote_urls(self) -> None:
        for url in ("git@github.com:acme/web.git", "https://github.com/acme/web", "https://x@github.com/acme/web.git",
                    "ssh://git@github.com/acme/web.git", "ssh://git@ssh.github.com:443/acme/web.git"):
            self.assertEqual(ib.GITHUB_RE.match(url).groups(), ("acme", "web"), url)
        for url in ("git@gitlab.com:acme/web.git", "/tmp/github.com/acme/web", "https://evil.com/github.com/acme/web"):
            self.assertIsNone(ib.GITHUB_RE.match(url), url)


class TestSilence(Sandbox):
    def test_hooks_do_nothing_where_the_inbox_is_not_used(self) -> None:
        commands = {"hook": "git push", "watch-hook": "git push", "guard": "gh run watch 1"}
        cases = {"no panel": {}, "outside agterm": {"AGTERM_SESSION_ID": ""}, "codex": {"CLAUDE_CODE_ENTRYPOINT": ""},
                 "claude -p": {"CLAUDE_CODE_ENTRYPOINT": "sdk-cli"}}
        for name, env in cases.items():
            if name == "no panel":
                (self.data / "inbox").rename(self.data / "off")
            with mock.patch.dict(os.environ, env), mock.patch.object(ib, "pushes", side_effect=AssertionError):
                for hook, command in commands.items():
                    with self.subTest(f"{name}: {hook}"):
                        self.assertEqual(self.bash(hook, command), (0, "", ""))
                if name == "no panel":
                    for args in (("refresh",), ("refresh", "--now"), ("done",), ("watch", "0" * 16)):
                        self.assertEqual(self.main(*args), (0, "", ""))
            if name == "no panel":
                (self.data / "off").rename(self.data / "inbox")
        self.assertEqual(self.spawned, [])

    def test_a_broken_event_is_silent(self) -> None:
        for hook in ("hook", "watch-hook", "guard"):
            with contextlib.redirect_stdout(io.StringIO()) as out, mock.patch.object(ib.sys, "stdin", io.StringIO("{")):
                self.assertEqual(ib.main(["inbox.py", hook]), 0)
            self.assertEqual(out.getvalue(), "")


class TestGuard(Sandbox):
    def test_denies_ci_watchers(self) -> None:
        for command in ("gh run watch", "gh run watch 123 --exit-status", "gh pr checks --watch", "gh pr checks 12 --watch",
                        "gh -R acme/web run watch 1", "timeout 600 gh pr checks 5 --watch --fail-fast",
                        "git push && gh run watch", "sleep 5; GH_TOKEN=x gh run watch 1", "git push\ngh run watch",
                        "if true; then gh run watch 1; fi", "/usr/local/bin/gh run watch 1 | tail -3",
                        "gh pr checks \\\n  --watch"):
            with self.subTest(command):
                out = json.loads(self.bash("guard", command)[1])["hookSpecificOutput"]
                self.assertEqual((out["hookEventName"], out["permissionDecision"]), ("PreToolUse", "deny"))
                self.assertIn("already watches CI", out["permissionDecisionReason"])

    def test_allows_the_rest(self) -> None:
        for command in ("gh pr checks", "gh pr checks 12 --json name,state", "gh run list", "gh run view 1 --log-failed",
                        "git push", "grep -rn 'gh run watch' .", 'git commit -m "deny gh run watch; and more"',
                        "cat > x.md <<'EOF'\ngh run watch\nEOF", "echo \"don't", "gh pr checks --web"):
            with self.subTest(command):
                self.assertEqual(self.bash("guard", command), (0, "", ""))


class TestWatch(Sandbox):
    def watch(self, *responses, age: float = 0, wake: bool = True) -> tuple[int, dict | None, str]:
        """Push, then watch while gh plays back the responses; returns the exit code, the item and stderr."""
        iid = self.push(age=age)
        self.gh(*responses)
        with contextlib.redirect_stderr(io.StringIO()) as err:
            code = ib.watch([iid], wake=wake)
        return code, ib.read_item(iid), err.getvalue()

    def test_green_ends_quietly_after_two_equal_polls(self) -> None:
        code, item, err = self.watch(answer(), answer(run("a", None), run("b")), answer(run("a"), run("b", "SKIPPED")))
        self.assertEqual((code, err, item["ci"], item["passed"], item["total"]), (0, "", "passed", 2, 2))
        self.assertEqual(len(self.gh_calls()), 4)
        self.assertEqual(self.spawned, [])
        self.assertIn(f"oid={SHA}", self.gh_calls()[0])

    def test_late_jobs_keep_it_running(self) -> None:
        code, item, _ = self.watch(answer(run("a")), answer(run("a"), run("deploy", None)),
                                   answer(run("a"), run("deploy")))
        self.assertEqual((code, item["ci"], item["total"]), (0, "passed", 2))
        self.assertEqual(len(self.gh_calls()), 4)

    def test_the_first_failed_job_wakes_and_hands_the_rest_over(self) -> None:
        code, item, err = self.watch(answer(run("a", None), run("lint", "FAILURE"), prs=(pr(title="Fix\nit"),)))
        self.assertEqual((code, item["ci"], item["failed"]), (2, "running", 1))
        self.assertIn('PR #7 "Fix it", branch fix/x', err)
        self.assertIn("- lint: https://github.com/acme/web/runs/lint", err)
        self.assertIn("gh api repos/acme/web/actions/jobs/", err)
        self.assertIn("don't commit or push", err)
        self.assertEqual(self.spawned, [("watch", item["id"])])

        # the detached one finishes the item without another message
        self.gh(answer(run("a"), run("lint", "FAILURE")))
        self.assertEqual(self.main("watch", item["id"]), (0, "", ""))
        self.assertEqual(ib.read_item(item["id"])["ci"], "failed")
        # and the same red commit never wakes twice
        self.assertEqual(ib.watch([item["id"]], wake=True), 0)

    def test_no_jobs_means_no_ci_only_after_two_minutes(self) -> None:
        code, item, _ = self.watch(answer(), answer(), answer(run("a")))
        self.assertEqual((code, item["ci"]), (0, "passed"))
        iid = self.push("quiet", age=121)
        self.gh(answer())
        self.assertEqual(ib.watch([iid], wake=True), 0)
        self.assertEqual(ib.read_item(iid)["ci"], "none")

    def test_gives_up_after_an_hour(self) -> None:
        code, item, err = self.watch(answer(run("a", None)), age=3601)
        self.assertEqual((code, item["ci"], err), (0, "timeout", ""))
        self.assertEqual(self.spawned, [])
        iid = self.push("offline", age=3601)
        self.gh(None)
        self.assertEqual(ib.watch([iid], wake=True), 0)
        self.assertEqual(ib.read_item(iid)["ci"], "timeout")

    def test_github_errors_keep_the_last_state(self) -> None:
        seen = []
        real = ib.follow

        def follow(item, wake):
            state = real(item, wake)
            seen.append(ib.read_item(item["id"])["passed"])
            return state

        with mock.patch.object(ib, "follow", follow):
            code, item, _ = self.watch(answer(run("a"), run("b", None)), None, "not json", {"data": {"repository": None}},
                                       {"errors": []}, answer(run("a"), run("b")))
        self.assertEqual(seen, [1, 1, 1, 1, 1, 2, 2])
        self.assertEqual((code, item["ci"]), (0, "passed"))

    def test_a_newer_push_ends_the_old_watcher(self) -> None:
        iid = self.push()
        self.gh(answer(run("a", "CANCELLED")))
        real = ib.fetch

        def fetch(item):
            snap = real(item)
            self.push(sha=SHA2)
            return snap

        with mock.patch.object(ib, "fetch", fetch):
            self.assertEqual(ib.watch([iid], wake=True), 0)
        item = ib.read_item(iid)
        self.assertEqual((item["sha"], item["ci"], item["failed"]), (SHA2, "waiting", 0))

    def test_a_commit_replaced_elsewhere_does_not_wake(self) -> None:
        code, item, err = self.watch(answer(run("a", "CANCELLED"), head=SHA2))
        self.assertEqual((code, item["ci"], err), (0, "failed", ""))

    def test_a_done_item_stays_gone_while_its_watcher_runs(self) -> None:
        iid = self.push()
        self.gh(answer(run("a", "FAILURE")))
        real = ib.fetch

        def fetch(item):
            snap = real(item)
            ib.delete(iid)
            return snap

        with mock.patch.object(ib, "fetch", fetch):
            self.assertEqual(ib.watch([iid], wake=True), 0)
        self.assertEqual((ib.items(), self.page(), self.spawned), ([], [], []))

    def test_one_watcher_per_commit(self) -> None:
        iid = self.push()
        lock = ib.take_watch(iid, SHA)
        self.addCleanup(lock.close)
        self.assertEqual(ib.watch([iid], wake=True), 0)
        self.assertEqual(self.gh_calls(), [])
        lock.close()
        self.gh(answer(run("a")))
        ib.watch([iid])
        self.assertEqual(ib.read_item(iid)["ci"], "passed")

    def test_claude_exiting_hands_over_to_a_detached_watcher(self) -> None:
        iid = self.push()
        for number in (signal.SIGTERM, signal.SIGHUP):
            self.addCleanup(signal.signal, number, signal.getsignal(number))

        def fetch(_):
            os.kill(os.getpid(), signal.SIGTERM)

        with mock.patch.object(ib, "fetch", fetch), mock.patch.object(ib.os, "_exit", side_effect=SystemExit) as gone:
            with self.assertRaises(SystemExit):
                ib.watch([iid], wake=True)
        gone.assert_called_once_with(0)
        self.assertEqual(self.spawned, [("watch", iid)])

    def test_job_kinds(self) -> None:
        def status(name: str, state: str) -> dict:
            return {"__typename": "StatusContext", "context": name, "state": state, "targetUrl": "https://ci/x",
                    "createdAt": "2026-12-27T10:00:00Z"}

        self.push()
        item = ib.items()[0]
        self.gh(answer(run("rerun", "FAILURE", "2026-12-27T10:00:00Z"), run("rerun", "SUCCESS", "2026-12-27T11:00:00Z"),
                       run("again", "FAILURE"), run("again", None, None), run("lint", event="pull_request"), run("lint"),
                       run("n", "NEUTRAL"), run("t", "TIMED_OUT"), status("old", "PENDING"), status("bad", "ERROR"),
                       after="C1"), answer(status("ok", "SUCCESS")))
        found = {(j["name"], j["state"]) for j in ib.fetch(item)["jobs"]}
        self.assertEqual(found, {("rerun", "passed"), ("again", "pending"), ("lint", "passed"), ("n", "passed"),
                                 ("t", "failed"), ("old", "pending"), ("bad", "failed"), ("ok", "passed")})
        self.assertIn("after=C1", self.gh_calls()[1])

    def test_picks_the_branchs_own_pr(self) -> None:
        self.push()
        item = ib.items()[0]
        for prs, number in ((((pr(9, fork=True)), pr(8, "MERGED", head=SHA2)), None), ((pr(5, "MERGED"),), 5),
                            ((pr(9, "CLOSED"), pr(4)), 4)):
            self.gh(answer(prs=prs))
            found = ib.fetch(item)["pr"]
            self.assertEqual(found and found["number"], number)


class TestChanged(Sandbox):
    """Which events move an item to the top."""

    def step(self, item: dict, now: float, *jobs: dict, prs: tuple = ()) -> bool:
        self.gh(answer(*jobs, prs=prs))
        ib.apply(item, ib.fetch(item), now)
        return item["changed"] == now

    def test_only_the_listed_events_count(self) -> None:
        self.push(age=100)
        item = ib.items()[0]
        now = time.time()
        a, b, c = run("a"), run("b"), run("c")
        steps = [
            ("nothing yet", False, (), ()),
            ("jobs start", False, (run("a", None), run("b", None)), ()),
            ("the PR opens", True, (run("a", None), run("b", None)), (pr(),)),
            ("a job passes", False, (a, run("b", None)), (pr(),)),
            ("a new title", False, (a, run("b", None)), (pr(title="Other"),)),
            ("the first job fails", True, (a, run("b", "FAILURE"), run("c", None)), (pr(),)),
            ("a second one fails", False, (run("a", "FAILURE"), run("b", "FAILURE"), run("c", None)), (pr(),)),
            ("all complete", False, (a, run("b", "FAILURE"), c), (pr(),)),
            ("CI is over", True, (a, run("b", "FAILURE"), c), (pr(),)),
            ("nothing new", False, (a, run("b", "FAILURE"), c), (pr(),)),
            ("a re-run starts", False, (a, run("b", None), c), (pr(),)),
            ("it completes", False, (a, b, c), (pr(),)),
            ("CI is over again", True, (a, b, c), (pr(),)),
            ("the PR is merged", True, (a, b, c), (pr(state="MERGED"),)),
            ("nothing new after the merge", False, (a, b, c), (pr(state="MERGED"),)),
        ]
        for i, (name, moves, jobs, prs) in enumerate(steps):
            with self.subTest(name):
                self.assertEqual(self.step(item, now + i, *jobs, prs=prs), moves)
        self.assertEqual((item["ci"], item["pr"]["state"]), ("passed", "MERGED"))

    def test_newest_change_is_first_on_the_page(self) -> None:
        self.push("one", age=50)
        self.push("two", age=100)
        self.push("three", age=10)
        self.assertEqual([i["branch"] for i in self.page()], ["three", "one", "two"])

    def test_a_push_after_the_merge_starts_without_the_old_pr(self) -> None:
        iid = self.push()
        for state, kept in (("OPEN", 7), ("MERGED", None)):
            it = ib.read_item(iid)
            ib.update(iid, it["sha"], lambda i, state=state: i.update(pr={"number": 7, "title": "t", "url": "", "state": state}))
            self.push(sha=SHA2 if it["sha"] == SHA else SHA)
            now = ib.read_item(iid)["pr"]
            self.assertEqual(now and now["number"], kept)


class TestRefresh(Sandbox):
    def test_a_dead_watcher_is_replaced(self) -> None:
        iid = self.push(session="S9")
        self.gh(answer(run("a", None)))
        self.assertEqual(self.main("refresh", "--inline"), (0, "", ""))
        self.assertEqual(self.spawned, [("watch", iid)])
        # the detached watcher brings it to its final state, and the row still knows its session
        self.gh(answer(run("a", "FAILURE")))
        self.assertEqual(self.main("watch", iid), (0, "", ""))
        [row] = self.page()
        self.assertEqual((row["ci"], row["session"], row["failing"]), ("failed", "S9", ["a"]))

    def test_a_live_watcher_is_left_alone(self) -> None:
        iid = self.push()
        lock = ib.take_watch(iid, SHA)
        self.addCleanup(lock.close)
        self.main("refresh", "--inline")
        self.assertEqual((self.spawned, self.gh_calls()), ([], []))

    def test_a_killed_process_leaves_no_live_watcher(self) -> None:
        iid = self.push()
        holder = subprocess.Popen(
            ["python3", "-c", "import fcntl,sys,time; f=open(sys.argv[1],'a'); fcntl.flock(f,2); print(1,flush=True); "
             "time.sleep(60)", str(self.data / "inbox" / f"{iid}.{SHA}.lock")], stdout=subprocess.PIPE)
        self.addCleanup(holder.stdout.close)
        holder.stdout.readline()
        self.assertIsNone(ib.take_watch(iid, SHA))
        holder.kill()
        holder.wait()
        lock = ib.take_watch(iid, SHA)
        self.assertIsNotNone(lock)
        lock.close()

    def test_sees_merges_and_re_runs_and_then_stops_asking(self) -> None:
        iid = self.push()
        self.gh(answer(run("a"), prs=(pr(),)))
        ib.watch([iid])
        self.gh(answer(run("a", None), prs=(pr(),)))
        self.main("refresh", "--inline")
        self.assertEqual((ib.read_item(iid)["ci"], self.spawned), ("running", [("watch", iid)]))
        self.gh(answer(run("a"), prs=(pr(state="MERGED"),)))
        ib.watch([iid])
        self.assertEqual(self.page()[0]["pr"]["state"], "MERGED")
        self.gh(answer())
        self.main("refresh", "--inline")
        self.assertEqual(self.gh_calls(), [])

    def test_a_timed_out_item_still_gets_its_result_but_no_new_watcher(self) -> None:
        iid = self.push(age=3601)
        self.gh(answer(run("a", None)))
        ib.watch([iid])
        self.main("refresh", "--inline")
        self.assertEqual((ib.read_item(iid)["ci"], self.spawned), ("timeout", []))
        self.gh(answer(run("a")))
        self.main("refresh", "--inline")
        ib.watch([iid])
        self.assertEqual(ib.read_item(iid)["ci"], "passed")

    def test_runs_at_most_once_a_minute_and_detached(self) -> None:
        for _ in range(3):
            self.assertEqual(self.main("refresh"), (0, "", ""))
        self.assertEqual(self.spawned, [("refresh", "--inline")])
        self.main("refresh", "--now")
        self.assertEqual(len(self.spawned), 2)

    def test_cleans_up_old_locks_only(self) -> None:
        iid = self.push()
        ib.take_watch(iid, SHA).close()
        self.push(sha=SHA2)
        ib.take_watch(iid, SHA2).close()
        ib.clean_up()
        self.assertEqual([p.name for p in (self.data / "inbox").glob("[0-9a-f]*.lock")], [f"{iid}.{SHA2}.lock"])


class TestDone(Sandbox):
    def title(self, title: str) -> None:
        tree = json.dumps({"result": {"tree": {"sidebarPanel": {"title": title}}}})
        self.program("agtermctl", f"#!/bin/sh\necho \"$@\" >> '{self.tmp}/ctl'\ncat <<'EOF'\n{tree}\nEOF\n")

    def test_deletes_the_item_in_the_title_of_its_window(self) -> None:
        keep, gone = self.push("keep"), self.push("gone")
        self.title(f"Inbox done {gone}")
        with mock.patch.dict(os.environ, {"AGT_WINDOW_ID": "W1", "AGT_SOCKET": "/tmp/a.sock"}):
            self.assertEqual(self.main("done"), (0, "", ""))
        self.assertEqual([r["id"] for r in self.page()], [keep])
        self.assertEqual((self.tmp / "ctl").read_text(), "tree --json --window W1 --socket /tmp/a.sock\n")

    def test_accepts_only_a_hex_id(self) -> None:
        self.push()
        for title in ("Inbox", "Inbox done ../../x", "Inbox done 1a2b", f"Inbox done {'a' * 16}/x"):
            self.title(title)
            with mock.patch.object(ib.time, "monotonic", side_effect=[0, 5]):
                self.assertEqual(self.main("done")[0], 1, title)
        self.assertEqual(len(ib.items()), 1)


if __name__ == "__main__":
    unittest.main()
