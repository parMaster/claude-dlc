# taskhub: take the project from the folder

**Goal:** give a task a folder, and the hub puts the task into the project of that folder.

**Kind of change:** feature

**Execution:** this session, because the change is small and the code it touches has just been read. If you were handed this plan, implement your part yourself; don't hand it off again.

## Intent

Today a project's name leads to its folder, and never the other way. A folder typed on a task becomes the folder of the task's whole project. The first real tasks had no project, so they landed in "general", and "general" now points at a repo.

After this change, a folder leads to its project. The task's group in the list and the agterm workspace of its next session then match the folder.

```
before:  folder typed on a task ──▶ saved as the folder of the task's project
after:   folder typed on a task ──▶ find or create its project ──▶ the task moves there
         "@~/path" in a new task ──▶ find or create its project ──▶ the task is created there
```

## Decisions

**Chosen by the user**

- **A folder can be given in two places:** in the folder field on the task, and as `@~/path` in the new task line, as in `@~/go/src/api Fix the export`.

**From a folder to a project**

- **The folder of a project is the root of its repo.** The hub walks up from the given folder to the nearest one that holds `.git`. So `~/src/api/internal` means `~/src/api`, and the session opens in the root. A folder outside any repo stands for itself.
- **The first rule that fits decides:**

| # | Situation | Result |
|---|---|---|
| 1 | The given folder, or else its repo root, is already a project's folder | the task goes to that project, whatever its name is |
| 2 | The task's project was named by the user and has no folder, or its folder is gone | the task stays, and its project takes the folder |
| 3 | Anything else | the task goes to the project named after the folder, which is created if needed |

- **Rule 2 keeps `@api` working:** the first Start in a new project asks for its folder, and the name the user chose stays. It also covers a repo that moved. It never applies to "general" or to `@~/path`.
- **In rule 3, a name can be taken by a project that lives in another folder.** Then the parent folder's name goes in front: `~/work/api` becomes `work-api`. If that is taken too, the next parent is added. A project with that name and no folder, or whose folder is gone, is not "taken": it takes the new folder.
- **A new name can always be typed after `@`.** Characters that `@name` doesn't accept become `-`, and none stay at the ends. `my web` becomes `my-web`.
- **If several projects already share a folder,** the task's own project wins, then the one with the newest task. The hub creates no new pairs like this.

**"general"**

- **"general" never has a folder.** It is the place for tasks without a project. Start on such a task asks for a folder and moves the task.
- **The server corrects an existing store when it starts.** If "general" has a folder, the tasks that had a session there move to that folder's project, and "general" loses the folder. Tasks that never had a session stay, because nothing says that they belong to the repo. If the folder is gone, "general" only loses it.
- **This is not a migration.** Migrations are plain SQL and can't look for a repo root. The correction runs in one transaction and does nothing the second time. The version of the store doesn't change.

**Page and server**

- **`/api/folder` takes the task and the folder, and returns the project.** `/api/task` takes a folder in place of a project. The page and the server ship in one binary, so the old form is dropped.
- **A short message names the new project when a task moves,** because its row jumps to another group.
- **Only `@~/` starts a path in the new task line.** `@/` was dropped, because `@/components/Button` is a common import path in JavaScript. A path with a space, or one outside the home folder, goes into the field on the task.
- **`@~/path` wins over `@name`** when a line has both. The other word stays in the title.
- **"change" on a task moves that task only.** Other tasks of the project stay where they are.
- **A running session stays where it is.** Moving a task changes its group at once, and the workspace with its next start.

## Constraints / out of scope

- New code and tests go into the existing file for the area. A new file is for a new unit (a type, a handler, a package), not for one more function or test case.
- No new dependency, and no call to `git`: looking for `.git` is enough.
- `@name` and the default project of a new task work as today.
- Not included: renaming or merging projects, moving live sessions between workspaces, and linking a git worktree to its main repo. A worktree counts as a repo of its own.
- The repo is public: no personal paths, and only made-up tasks in tests.
- Try it with `make try`, never on the real store.

## Traps

**Folders**

- `.git` is a file, not a folder, in a worktree and in a submodule. Both count as a root.
- The home folder can be a repo itself, for dotfiles. The walk must stop below it, or every folder outside a repo belongs to one project.
- macOS usually ignores case in paths, and a path can go through a symlink. Compare folders with `os.SameFile`, not as text. Don't resolve symlinks before saving: `fromHome` (`taskhub/agent.go`) compares text, so a resolved path may no longer start with `~`.
- A saved folder may not exist any more. That is "no match", not an error.

**Store and server**

- A task without `@project` doesn't always fall into "general". `snapshot` (`taskhub/store.go`) offers the project of the newest task, and "general" only when there is no task. So Start often won't ask for a folder, and "change" must be able to move the task.
- Find the project, create it and move the task in one `write` transaction. Two requests could otherwise create the same project twice.
- `addTask` returns the first task for a repeated key. A retry must not move that task or create another project.
- Reports find their task by session and pane, not by project, so moving a task with a running agent is safe.

**Page** (`taskhub/assets/tasks.html`)

- When a new task is refused, `submit` puts the text back, but `failed` shows the reason in the "not connected" line. The next poll clears it within 2 seconds. A wrong path needs a message that stays readable, as in `act`.
- `parse` replaces the first `@name` it finds and also feeds the chip. `PROJECT` doesn't match `@~/`, so today a path stays in the title.
- `folderForm` asks "Where is the project …?" and says "Asked once". Neither is true for a task in "general".
- `said` shows "starting, in" with the folder of the task's current project. After a move, that is not where the running session is.

**Tests that pin today's behavior** (`taskhub/agent_test.go`)

- `newAgent` posts a project and a folder without a task.
- `TestTheFirstStartAsksForTheFolder` gives one folder to the two projects `web` and `api`. By rule 1, the second task now moves to `web`.

## Definition of Done

- [x] A new task with only `@~/path` of a repo shows up under that repo's project, and its session opens in the workspace with that name and in that folder. Proof: a test with the fake `agtermctl`, and a live run in the test build
- [x] A folder given on a task in "general" moves the task, and Start goes on in the new project. Proof: a test; not tried live
- [x] Each row of the rules table holds, also for a subfolder of a repo, another spelling of the same folder, and a repo that moved. Proof: a table test
- [x] Two repos with the same folder name get two projects, and a name with a space can be typed after `@`. Proof: tests
- [x] A repo in the home folder doesn't take in the other folders. Proof: a test
- [x] "change" moves only that task. The other tasks, the old project and its folder stay. Proof: a test
- [x] A store where "general" has a folder is corrected at the server's start: tasks with a session move, the others stay, and a second start changes nothing. Proof: tests, also with a folder that is gone
- [x] No request can give "general" a folder. Proof: a test
- [x] A new task with a wrong path is not saved. Its text comes back, and the reason stays readable. Proof: a server test, and the user looks at it live
- [x] A new task sent twice with the same key makes one task and one project. Proof: a test
- [x] `@name`, `@/components/Button` and a line without `@` work as today. Proof: a script that ran the page's own parser on these lines
- [x] ➕ An opened task without a folder shows "no folder" with a "set" button, so a task in "general" can move without a start. Proof: read in the code; not tried live
- [x] ➕ The "starting" line names only the agent, because the folder would be wrong after a move. Proof: read in the code

## Wrap-up

- [x] full test suite passes: `bash tests/run.sh`, and `make test` in `taskhub/`
- [x] linter passes: `golangci-lint run ./...`, which `make test` also runs
- [x] no unnecessary new files: if a new file's code or tests fit an existing file, move them there
- [x] README.md updated: `@~/path`, how the project is found, and what "general" is
- [x] taskhub 0.4.0 with a `CHANGELOG.md` entry; the agterm plugin gets a bump only if one of its files changes
- [x] iteration 2c is marked done in `docs/plans/wbs-task-hub.md`, with a line in its Progress Log
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv <plan> docs/plans/completed/`)
- [x] single commit: all changes + plan move, including the edit of `wbs-task-hub.md` that added iteration 2c and is not committed yet

## Post-Completion

- After the user pushes and CI is green, tag `taskhub/v0.4.0` with the user's approval.
- Back up the user's store, run `make install`, and press the shortcut. Then check that the tasks that ran in this repo have left "general".
