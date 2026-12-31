# Move TaskHub to its own repository

**Goal:** TaskHub lives in `parMaster/taskhub` with everything it needs, and this repository holds only the plugins.

**Kind of change:** migration

**Execution:** this session, because the context is loaded and the two repositories have to change together. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

TaskHub grows fast and is no longer part of a personal skill set. Someone who installs plugins from this marketplace may use plain Ghostty and never hear of TaskHub. Today they still get its hooks, two skills, a third of the README and a Go program.

```
before                              after
claude-dlc                          claude-dlc
├── taskhub/  (Go)                  └── agterm plugin
└── agterm plugin                         webrev, mailbox ──calls, only if──┐
      skills tasks, add-task                                TASKHUB_START   │
      taskhub-turn.sh               taskhub                                 ▼
      report approvals              ├── Go program  ◀───────────────────────┘
      webrev, mailbox               └── taskhub plugin
                                          skills tasks, add-task
                                          taskhub-turn.sh, report approvals
```

## Decisions

- **The hooks and skills that exist only for TaskHub move too.** The new repository is also a small marketplace with one plugin, `taskhub`. The alternative is to move only the Go code and leave the hooks in the agterm plugin. That is less work, and nobody has to install a second plugin. But every agterm user keeps hooks that do nothing for them, and each new report command needs a release here.
- **`webrev.py` and `mailbox-chat.py` keep their TaskHub calls.** They do nothing without `TASKHUB_START`. This is the "aware, but doesn't rely on it" part. A second mailbox reader in the other plugin would compete for the same messages.
- **TaskHub needs the agterm plugin, not the other way round.** The agterm plugin wakes Claude for a text and shows reviews. The new README says so.
- **The Go history moves.** `git subtree split` keeps the 12 commits of `taskhub/`. The program stays at the root of the new repository, so the module is `github.com/parMaster/taskhub`.
- **Old release tags stay here and are not copied.** They hold the old module path, so `go install` would refuse them in the new repository. The first release there is `v0.11.0`.
- **The data stays where it is,** in `claude-dlc/tasks` under the state folder. Moving it risks the user's tasks and gains only a nicer name.
- **Documents move, with no copy left here:** `wbs-task-hub.md`, the nine finished plans about TaskHub, and the `taskhub` changelog sections. Git history here still has them. The other plans stay, because they are about the plugins.
- **Versions:** agterm goes to 5.0.0, because two skills leave it. The `taskhub` plugin starts at 1.0.0.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No change in what TaskHub does.
- The uncommitted edit of `tasks.html` is the user's. It moves to the new checkout and stays uncommitted there.
- `.envrc` holds a live token. It moves to the new checkout, is never committed, and both repositories ignore it.
- Nothing is pushed or tagged without the user's word.

## Traps

- The new repository uses SHA-256 on GitHub, this one SHA-1, so git can't fetch between them. The history crosses with `git fast-export` and `git fast-import`.
- With an old agterm plugin and the new `taskhub` plugin together, each event reaches TaskHub twice. With a new agterm plugin alone, TaskHub hears nothing. Both must change in one go (`plugins/agterm/hooks/hooks.json`).
- In Codex, `taskhub-turn.sh` calls `approve-overlay.sh report` from its own folder. The approval of reports has to move with it, or each Codex report becomes a permission prompt.
- The `PermissionRequest` hook waits with a very long timeout. A default timeout would drop prompts that wait overnight (`plugins/agterm/hooks/hooks.json`).
- The words `[task list ring]` have to stay equal in `mailbox-chat.py` (`RING`) and in `message.go`.
- `make try` loads `../plugins/agterm`, a path that no longer exists after the move. It has to load the new plugin of the checkout.
- The install command is also in `main.go` (`installLine`) and in both skills, not only in the README.
- `.gitignore` ignores `/taskhub/taskhub`, the built program. At the new root that becomes `/taskhub`, and a plugin folder must not match it.

## Definition of Done

- [x] The new repository builds and passes on its own — proof: `make test` there, and a CI workflow with vet, tests and the hook tests
- [x] Its history holds the `taskhub/` commits — proof: `git log --oneline` there
- [x] The new plugin does what the agterm plugin did for TaskHub — proof: the moved cases of `tests/run.sh` pass there with the same expectations
- [x] The new plugin and marketplace are valid — proof: `claude plugin validate`
- [ ] ⚠️ (built, opened and loads the new plugin; no agent was started on a task yet) A test build works with the new plugin — proof: `make try`, then a task that starts Claude and shows its report
- [x] The agterm plugin has no TaskHub hook, skill or approval, and is silent without TaskHub — proof: `bash tests/run.sh`; a grep for "taskhub" finds only the calls in `webrev.py` and `mailbox-chat.py`, their tests, short pointers in the docs, and the changelog
- [x] No TaskHub document is left here — proof: `git ls-files docs` has no TaskHub plan or WBS
- [x] The new README covers install, use, tablet and the switch from the old setup

## Work order

1. Split the history into `../taskhub`; change the module path, Makefile and CI.
2. Add the plugin and its tests there; move the documents.
3. Remove all of that here; shorten README and CLAUDE.md to a pointer.
4. Run both test suites, commit in both repositories, then ask before pushing.

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh` here, `make test` in `../taskhub`
- [x] linter passes: `golangci-lint run ./...` in `../taskhub`
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md / CLAUDE.md updated if behavior or patterns changed
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit here: all changes + plan move

## Post-Completion

After the user approves it: push the new repository first and tag `v0.11.0`, then push this one. The user then runs `go install github.com/parMaster/taskhub@latest`, updates agterm and installs the `taskhub` plugin, in Claude and in Codex. This is best done while no TaskHub task is running.
