package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
)

const pane = "pane-1"

// nasty is text that a shell would act on if it ever got there.
const nasty = `it's "quoted" $(touch owned) ` + "`touch owned`\n" + `$HOME \ ; & | <tag>`

// agentRun is what the fake agent saw.
type agentRun struct {
	Dir, Data, Agent, Conversation string
	Args                           []string
	Umask                          int
}

// fakeAgent notes how it was called. It also takes a ring for Codex, and as `nested` it runs taskhub like an agent's hook.
func fakeAgent(dir string, args []string) error {
	if len(args) > 1 && args[1] == "queue" {
		path := filepath.Join(dir, "queue.log")
		log, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, privateFile) //nolint:gosec // a file of the test
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(log, strings.Join(args[1:], "|"))
		return errors.Join(err, log.Close())
	}
	if len(args) > 1 && args[1] == "debug" {
		_, err := fmt.Fprintln(os.Stdout, os.Getenv("TASKHUB_TEST_MODELS"))
		return err
	}
	if len(args) > 1 && args[1] == "nested" {
		cmd := exec.Command(filepath.Join(dir, "bin", "taskhub"), args[2:]...) //nolint:gosec,noctx // the test binary itself
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	}
	folder, err := os.Getwd()
	if err != nil {
		return err
	}
	data, err := json.Marshal(agentRun{Dir: folder, Data: os.Getenv(dataVariable), Agent: os.Getenv(agentVariable),
		Conversation: os.Getenv("CODEX_SESSION_ID"), Args: args, Umask: syscall.Umask(0)})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "agent.json"), data, privateFile) //nolint:gosec // a file of the test
}

// agentBox is a running server with task 1 in the project web, whose folder is known.
type agentBox struct {
	*sandbox
	folder string
	// agent is the one that begin starts, and "" stands for a page that names none
	agent string
	info  serverInfo
}

func newAgent(t *testing.T) *agentBox {
	t.Helper()
	b := &agentBox{sandbox: newAgterm(t)}
	bin := filepath.Join(b.dir, "bin")
	self, err := os.Executable()
	b.ok(err)
	b.ok(os.Symlink(self, filepath.Join(bin, claude)))
	b.ok(os.Symlink(self, filepath.Join(bin, codex)))
	// this test may run in an agent itself
	b.unset("CODEX_SESSION_ID")
	// a login shell that reads no profile, so the PATH holds only the fakes
	shell := filepath.Join(bin, "shell")
	b.script(shell, "[ \"$1\" = -lc ] || exit 9\nexec /bin/sh -c \"$2\"\n")
	t.Setenv("SHELL", shell)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	b.folder = filepath.Join(b.dir, "home", "my web")
	b.ok(os.Mkdir(b.folder, privateDir))
	b.info, _ = b.start()
	b.post(b.info, "/api/task", object{"key": "a", "title": "Fix it", "project": "web"})
	b.post(b.info, "/api/folder", object{"task": 1, "folder": "~/my web"})
	return b
}

// script writes a program for /bin/sh.
func (b *sandbox) script(path, text string) {
	b.Helper()
	b.write(path, "#!/bin/sh\n"+text)
	b.ok(os.Chmod(path, privateDir)) //nolint:gosec // a program needs the x bit
}

// refuse sends a write that must fail with a message that holds the given part.
func (b *agentBox) refuse(path string, body object, part string) {
	b.Helper()
	status, text := b.request(b.info, http.MethodPost, path, toJSON(b.T, body), nil)
	if status != http.StatusConflict || !strings.Contains(text, part) {
		b.Errorf("%s: got %d %s, want %q", path, status, text, part)
	}
}

func (b *agentBox) task() *task {
	b.Helper()
	return b.tasks(b.info).Tasks[0]
}

// opened returns the sessions that were opened for tasks.
func (b *agentBox) opened() []map[string]any {
	b.Helper()
	var app fakeApp
	b.ok(json.Unmarshal([]byte(b.read(filepath.Join(b.dir, "app.json"))), &app))
	return slices.DeleteFunc(app.Windows[0].Sessions, func(s map[string]any) bool { return s["command"] == nil })
}

// launch runs the command of a session as agterm does, and returns its output.
func (b *agentBox) launch(s map[string]any) (string, error) {
	b.Helper()
	line := "umask 027; exec " + fmt.Sprint(s["command"])
	run := exec.CommandContext(b.Context(), "/bin/sh", "-c", line) //nolint:gosec // the command under test
	run.Dir = fmt.Sprint(s["cwd"])
	run.Env = append(os.Environ(), fmt.Sprint("AGTERM_SESSION_ID=", s["id"]), "AGTERM_PANE_ID="+pane)
	out, err := run.CombinedOutput()
	return string(out), err
}

// ran returns what the agent that was started last saw.
func (b *agentBox) ran() agentRun {
	b.Helper()
	var got agentRun
	b.ok(json.Unmarshal([]byte(b.read(filepath.Join(b.dir, "agent.json"))), &got))
	return got
}

// nested runs a command as a hook of another agent does, which runs inside the agent of this test.
func (b *agentBox) nested(name, input string, args ...string) string {
	b.Helper()
	// an agent runs its commands through a shell
	args = append([]string{"-c", `"$0" "$@"; exit 0`, filepath.Join(b.dir, "bin", name), "nested"}, args...)
	run := exec.CommandContext(b.Context(), "/bin/sh", args...) //nolint:gosec // the test binary itself
	run.Stdin = strings.NewReader(input)
	out, _ := run.CombinedOutput() //nolint:errcheck // the output says it all
	return string(out)
}

// begin starts task 1 and its agent, and makes the test act inside its session.
func (b *agentBox) begin() {
	b.Helper()
	b.post(b.info, "/api/start", object{"task": 1, "agent": b.agent})
	all := b.opened()
	newest := all[len(all)-1]
	if out, err := b.launch(newest); err != nil {
		b.Fatal(out, err)
	}
	b.Setenv("AGTERM_SESSION_ID", fmt.Sprint(newest["id"]))
	b.Setenv("AGTERM_PANE_ID", pane)
	// the fake claude has ended already, so this test stands in for it
	b.agentIs(os.Getpid())
}

// agentIs makes a process the agent of the newest start, as if nobody had looked for it yet.
func (b *agentBox) agentIs(pid int) {
	b.Helper()
	found, err := births(b.Context(), pid)
	b.ok(err)
	if found[pid] == 0 {
		b.Fatal("no process", pid)
	}
	b.sql(fmt.Sprintf(`UPDATE starts SET pid = %d, born = %f, ending = '', marked = 0, ended = NULL
		WHERE id = (SELECT max(id) FROM starts)`, pid, found[pid]))
	b.sql("UPDATE tasks SET state = 'left' WHERE id = 1")
}

// event sends what a hook of the agent says.
func (b *agentBox) event(text string) {
	b.Helper()
	if code, out, err := b.report(text, "turn"); code != 0 || out != "" || err != "" {
		b.Fatalf("%s: %d %q %q", text, code, out, err)
	}
}

func (b *agentBox) report(text string, args ...string) (code int, stdout, stderr string) {
	b.Helper()
	b.hub.in = strings.NewReader(text)
	return b.run(args...)
}

func (b *agentBox) mustReport(text string, args ...string) {
	b.Helper()
	if code, _, err := b.report(text, args...); code != 0 {
		b.Fatalf("%v: %d %s", args, code, err)
	}
}

func TestStartRunsClaudeOnTheTask(t *testing.T) {
	b := newAgent(t)
	b.post(b.info, "/api/task", object{"key": "b", "title": nasty, "project": "web"})
	b.post(b.info, "/api/note", object{"key": "n1", "task": 2, "text": "first note"})
	b.post(b.info, "/api/note", object{"key": "n2", "task": 2, "text": nasty})
	b.calls("")
	b.post(b.info, "/api/start", object{"task": 2})

	calls := strings.Join(b.calls(""), "\n")
	for _, part := range []string{"session new --no-select --workspace-name web --create-workspace --cwd " + b.folder + " ", " --wait "} {
		if !strings.Contains(calls, part) {
			t.Errorf("%q is missing in:\n%s", part, calls)
		}
	}
	for _, part := range []string{"quoted", "owned", "note", "--parent"} {
		if strings.Contains(calls, part) {
			t.Errorf("agtermctl got %q:\n%s", part, calls)
		}
	}
	if out, err := b.launch(b.opened()[0]); err != nil || out != "" {
		t.Fatal(out, err)
	}
	got := b.ran()
	equal(t, "the folder", got.Dir, b.folder)
	equal(t, "the umask", got.Umask, 0o027)
	equal(t, "arguments", []any{len(got.Args), got.Args[0], got.Agent}, []any{2, claude, claude})
	for _, part := range []string{"task #2", nasty, "first note", "taskhub stage implementing <<'REPORT'", "taskhub need <<'REPORT'",
		"taskhub plan 2 <<'REPORT'", "taskhub finish <<'REPORT'"} {
		if !strings.Contains(got.Args[1], part) {
			t.Errorf("the prompt lacks %q:\n%s", part, got.Args[1])
		}
	}
	equal(t, "uses of the nasty text", strings.Count(got.Args[1], nasty), 2)
	if _, err := os.Stat(filepath.Join(b.folder, "owned")); err == nil {
		t.Error("a shell ran the text of the task")
	}
	if strings.Contains(b.read(filepath.Join(b.dir, "calls.log")), "quoted") {
		t.Error("agtermctl got the text of the task")
	}
}

func TestStartRunsCodexOnTheTask(t *testing.T) {
	b := newAgent(t)
	status, _ := b.request(b.info, http.MethodPost, "/api/start", `{"task": 1, "agent": "rm"}`, nil)
	equal(t, "an agent that is none", status, http.StatusBadRequest)
	equal(t, "sessions", len(b.opened()), 0)
	b.agent = codex
	// agterm may have been started from another agent
	t.Setenv("CODEX_SESSION_ID", "another")
	b.begin()
	got := b.ran()
	equal(t, "the call", got.Args[:5],
		[]string{codex, "--no-daemon", "--dangerously-bypass-hook-trust", "--ask-for-approval", "on-request"})
	equal(t, "the variables", []string{got.Agent, got.Conversation}, []string{codex, ""})
	equal(t, "the name on the page", b.task().Agent.Name, codex)

	text := got.Args[5]
	for _, part := range []string{"task #1", "escalated permissions at once", "doesn't wake you", "taskhub need <<'REPORT'"} {
		if !strings.Contains(text, part) {
			t.Errorf("the prompt lacks %q:\n%s", part, text)
		}
	}
	for _, part := range []string{"ExitPlanMode", "still runs in the background is fine"} {
		if strings.Contains(text, part) {
			t.Errorf("the prompt has %q", part)
		}
	}
	for _, name := range []string{claude, codex} {
		for _, part := range []string{partPermission, partBackground, partDialogs} {
			if strings.Contains(instructionsFor(name), part) {
				t.Errorf("the prompt of %s has %q", name, part)
			}
		}
	}
	equal(t, "escalation for Claude", strings.Contains(instructionsFor(claude), "escalated"), false)
}

func TestTheUserPicksTheModelOfCodex(t *testing.T) {
	const list = `{"models": [
		{"slug": "big-1", "display_name": "Big 1", "visibility": "list",
			"supported_reasoning_levels": [{"effort": "low"}, {"effort": "x y"}]},
		{"slug": "secret", "visibility": "hide"}, {"slug": "--yolo", "visibility": "list"},
		{"slug": "small-1", "visibility": "list"}]}`
	const known = `[{"id":"big-1","name":"Big 1","efforts":["low"]},{"id":"small-1","name":"small-1","efforts":[]}]`
	t.Setenv("CODEX_HOME", "")
	t.Setenv("TASKHUB_TEST_MODELS", "Welcome!\n"+list)
	b := newAgent(t)
	models := func() (int, string) { return b.request(b.info, http.MethodGet, "/api/models", "", nil) }
	_, text := models()
	equal(t, "without settings", text, `{"effort":"","model":"","models":`+known+`}`)
	b.dirs(".codex")
	b.write(filepath.Join(b.dir, "home", ".codex", "config.toml"),
		"# model = \"no\"\nmodel = \"small-1\" # mine\nmodel_reasoning_effort='high'\nmodel_provider = \"x\"\n"+
			"[profiles.a]\nmodel = \"other\"\n")
	_, text = models()
	equal(t, "with settings", text, `{"effort":"high","model":"small-1","models":`+known+`}`)

	for _, body := range []string{`{"task": 1, "agent": "codex", "model": "--yolo"}`, `{"task": 1, "agent": "codex", "model": "a b"}`,
		`{"task": 1, "agent": "codex", "effort": "\"low\""}`, `{"task": 1, "agent": "claude", "model": "big-1"}`} {
		status, _ := b.request(b.info, http.MethodPost, "/api/start", body, nil)
		equal(t, body, status, http.StatusBadRequest)
	}
	b.post(b.info, "/api/start", object{"task": 1, "agent": codex, "model": "big-1", "effort": "low"})
	if out, err := b.launch(b.opened()[0]); err != nil {
		t.Fatal(out, err)
	}
	equal(t, "the call", b.ran().Args[5:9], []string{"--model", "big-1", "-c", "model_reasoning_effort=low"})

	// the page then shows no pickers, and Codex can still be started
	b.ok(os.Remove(filepath.Join(b.dir, "bin", codex)))
	status, _ := models()
	equal(t, "without Codex", status, http.StatusConflict)
}

func TestARunInsideTheAgentIsNotTheAgent(t *testing.T) {
	for _, name := range []string{claude, codex} {
		t.Run(name, func(t *testing.T) {
			b := newWriterOf(t, name)
			b.mustReport("Reading", "stage", "analyzing")
			b.say("k", "go on")
			for _, inner := range []string{codex, claude} {
				equal(t, "its stop", b.nested(inner, `{"hook_event_name": "Stop", "session_id": "n"}`, "turn"), "")
				equal(t, "its beginning", b.nested(inner, began("startup", "n"), "turn"), "")
				used := `{"hook_event_name": "PostToolUse", "session_id": "n"}`
				equal(t, "its tool", b.nested(inner, used, "deliver", deliverWorking), "")
				equal(t, "its prompt", b.nested(inner, toJSON(t, asked("ls", "")), "prompt"), "")
			}
			t.Setenv("CODEX_SESSION_ID", "n")
			code, _, err := b.report("All done", "finish")
			equal(t, "its report", []any{code, strings.Contains(err, "this run is not that agent")}, []any{1, true})
			got := b.task()
			equal(t, "the task", []any{got.State, got.Agent.Ending, got.Agent.Last.Text, got.Agent.Reachable, len(got.Agent.Prompts)},
				[]any{"left", nil, "Reading", true, 0})
			equal(t, "the text", b.fates(), []string{"waiting"})
		})
	}
}

func TestWhoCalledAHook(t *testing.T) {
	// 1 runs the shell 2 of the agent 3
	const agentPid, hookPid = 3, 9
	for name, c := range map[string]struct {
		all  map[int]relative
		want bool
	}{
		"the agent":            {map[int]relative{3: {codex, 2}, 9: {"bash", 3}}, true},
		"through a shell":      {map[int]relative{3: {codex, 2}, 8: {"sh", 3}, 9: {"bash", 8}}, true},
		"an agent from npm":    {map[int]relative{3: {"node", 2}, 4: {codex, 3}, 9: {"bash", 4}}, true},
		"a run inside it":      {map[int]relative{3: {codex, 2}, 4: {"zsh", 3}, 5: {codex, 4}, 9: {"bash", 5}}, false},
		"another agent inside": {map[int]relative{3: {"2.1.0", 2}, 5: {claude, 3}, 9: {"bash", 5}}, false},
		"a run inside npm's": {map[int]relative{3: {"node", 2}, 4: {codex, 3}, 5: {"zsh", 4}, 6: {"node", 5}, 7: {codex, 6},
			9: {"bash", 7}}, false},
		"another session": {map[int]relative{3: {codex, 2}, 4: {codex, 2}, 9: {"bash", 4}}, false},
		"a lost parent":   {map[int]relative{3: {codex, 2}, 9: {"bash", 7}}, false},
		"a circle":        {map[int]relative{3: {codex, 2}, 8: {"sh", 9}, 9: {"bash", 8}}, false},
	} {
		all := c.all
		all[2] = relative{"zsh", 1}
		equal(t, name, runsIn(all, hookPid, running{pid: agentPid, agent: codex}), c.want)
	}
}

func TestACodexThatShowsNoSignNeedsTheUser(t *testing.T) {
	const late = "UPDATE starts SET used = used - 60"
	b := newAgent(t)
	b.agent = codex
	b.begin()
	b.sql(late)
	b.wait("the mark", func() bool { return b.task().State == "needs" })
	got := b.task().Agent.Ending
	equal(t, "ending", []any{got.Kind, strings.Contains(got.Text, "Open its session")}, []any{endUnstarted, true})
	// the user answered what it asked
	b.event(began("startup", "c1"))
	after := b.task()
	equal(t, "after the first event", []any{after.State, after.Agent.Ending, after.Agent.Reachable}, []any{"left", nil, true})

	s := &server{store: b.store(migrations())}
	for _, c := range []struct {
		name    string
		prepare []string
		marked  bool
	}{
		{"it spoke up", []string{late}, false},
		{"a start a moment ago", []string{fmt.Sprintf("UPDATE starts SET known = '', conversation = '', used = %f", now())}, false},
		{"Claude", []string{late, "UPDATE starts SET agent = 'claude'"}, false},
		{"a state that the user set", []string{"UPDATE starts SET agent = 'codex'", "UPDATE tasks SET state = 'waiting'"}, false},
		{"no sign", []string{"UPDATE tasks SET state = 'left'"}, true},
	} {
		b.sql(c.prepare...)
		b.ok(s.store.markUnstarted(t.Context(), now()-signWait.Seconds()))
		equal(t, c.name, b.task().Agent.Ending != nil, c.marked)
	}
	// its hooks are missing, but it works
	b.mustReport("x", "stage", "planning")
	b.ok(s.store.markUnstarted(t.Context(), now()-signWait.Seconds()))
	equal(t, "after a report", b.task().State, "left")
}

func TestTheAgentOfATestBuildReportsToItsStore(t *testing.T) {
	t.Setenv("PATH", "/usr/bin:/bin")
	command := agentCommand("/try it/taskhub", 7)
	if strings.Contains(command, dataVariable) {
		t.Error("the variable is passed without a test build")
	}
	b := newAgent(t)
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.data = filepath.Join(b.dir, "it's a try")
	b.db = filepath.Join(b.data, "tasks.db")
	b.ok(os.Mkdir(b.data, privateDir))
	t.Setenv(dataVariable, b.data)
	b.info, _ = b.start()
	b.post(b.info, "/api/task", object{"key": "a", "title": "Try it", "project": "web"})
	b.post(b.info, "/api/folder", object{"task": 1, "folder": b.folder})
	b.post(b.info, "/api/start", object{"task": 1})
	// the session gets nothing of this environment
	b.unset(dataVariable)
	if out, err := b.launch(b.opened()[0]); err != nil {
		t.Fatal(out, err)
	}
	equal(t, "the store of the agent", b.ran().Data, b.data)
}

func TestTheOwnBinaryComesFirstOnThePath(t *testing.T) {
	b := newSandbox(t)
	bin := filepath.Dir(b.binary)
	t.Setenv("PATH", "/usr/bin:/bin")
	b.ok(reachable(b.binary))
	equal(t, "PATH", os.Getenv("PATH"), bin+":/usr/bin:/bin")
	// one that is found already changes nothing
	b.ok(reachable(b.binary))
	equal(t, "PATH", os.Getenv("PATH"), bin+":/usr/bin:/bin")
	other := filepath.Join(b.dir, "other")
	b.ok(os.Mkdir(other, privateDir))
	b.script(filepath.Join(other, "taskhub"), "")
	t.Setenv("PATH", other)
	b.ok(reachable(b.binary))
	equal(t, "PATH", os.Getenv("PATH"), bin+":"+other)
}

func TestTheFirstStartAsksForTheFolder(t *testing.T) {
	b := newAgent(t)
	b.post(b.info, "/api/task", object{"key": "b", "title": "t", "project": "api"})
	b.refuse("/api/start", object{"task": 2}, "no folder")
	for folder, why := range map[string]string{"~/nowhere": "no folder ~/nowhere", "relative": "full path", "": "full path",
		filepath.Join(b.dir, "app.json"): "no folder"} {
		b.refuse("/api/folder", object{"task": 2, "folder": folder}, why)
	}
	equal(t, "sessions", len(b.opened()), 0)
	b.dirs("my api")
	equal(t, "project", b.post(b.info, "/api/folder", object{"task": 2, "folder": " ~/my api/ "}).Project, "api")
	equal(t, "folders", b.tasks(b.info).Folders, map[string]string{"web": "~/my web", "api": "~/my api"})
	b.post(b.info, "/api/start", object{"task": 2})
	equal(t, "sessions", len(b.opened()), 1)

	// a folder that went away since is named
	b.ok(os.Remove(b.folder))
	b.refuse("/api/start", object{"task": 1}, "~/my web doesn't exist")
}

func TestANewTaskGoesToTheProjectOfItsFolder(t *testing.T) {
	b := newAgent(t)
	b.dirs("src/shop/.git", "src/shop/api")
	b.calls("")
	b.post(b.info, "/api/draft", object{"name": "new", "text": "half"})
	b.refuse("/api/task", object{"key": "b", "title": "t", "folder": "~/src/shpo"}, "no folder ~/src/shpo")
	equal(t, "tasks and drafts after a refusal", []int{len(b.tasks(b.info).Tasks), len(b.tasks(b.info).Drafts)}, []int{1, 1})
	for range 2 {
		equal(t, "number", b.post(b.info, "/api/task", object{"key": "b", "title": "t", "folder": "~/src/shop/api"}).ID, 2)
	}
	got := b.tasks(b.info)
	equal(t, "project", got.Tasks[0].Project, "shop")
	equal(t, "folders", got.Folders, map[string]string{"web": "~/my web", "shop": "~/src/shop"})

	b.post(b.info, "/api/start", object{"task": 2})
	want := "--workspace-name shop --create-workspace --cwd " + filepath.Join(b.dir, "home", "src", "shop") + " "
	if calls := strings.Join(b.calls(""), "\n"); !strings.Contains(calls, want) {
		t.Errorf("%q is missing in:\n%s", want, calls)
	}
}

func TestATaskWithoutAProjectMovesToItsFolder(t *testing.T) {
	b := newAgent(t)
	b.dirs("shop/.git")
	b.post(b.info, "/api/task", object{"key": "b", "title": "t", "project": firstProject})
	b.refuse("/api/start", object{"task": 2}, "no folder")
	equal(t, "project", b.post(b.info, "/api/folder", object{"task": 2, "folder": "~/shop"}).Project, "shop")
	b.post(b.info, "/api/start", object{"task": 2})
	equal(t, "sessions", len(b.opened()), 1)
	equal(t, "folders", b.tasks(b.info).Folders, map[string]string{"web": "~/my web", "shop": "~/shop"})
	status, _ := b.request(b.info, http.MethodPost, "/api/folder", `{"task": 9, "folder": "~/shop"}`, nil)
	equal(t, "a task that is not there", status, http.StatusBadRequest)
}

func TestTheServerTakesTheFolderFromTheFirstProject(t *testing.T) {
	b := newSandbox(t)
	b.dirs("shop/.git")
	b.store(migrations())
	b.sql(`INSERT INTO tasks (key, title, project, state, created, changed) VALUES
			('a', 't', 'general', 'left', 1, 1), ('b', 't', 'general', 'left', 1, 1), ('c', 't', 'web', 'left', 1, 1)`,
		"INSERT INTO starts (task, agent, session, created) VALUES (1, 'claude', 's', 1), (2, 'claude', '', 1), (3, 'claude', 's', 1)")
	for _, folder := range []string{"shop", "gone"} {
		b.sql("INSERT INTO projects (name, folder) VALUES ('general', '" + filepath.Join(os.Getenv("HOME"), folder) + "')")
		// the second start finds nothing to do
		for range 2 {
			info, kill := b.start()
			got := b.tasks(info)
			equal(t, "projects", []string{got.Tasks[2].Project, got.Tasks[1].Project, got.Tasks[0].Project},
				[]string{"shop", "general", "web"})
			equal(t, "folders", got.Folders, map[string]string{"shop": "~/shop"})
			kill()
		}
	}
}

func TestFoldersOfOpenSessionsAreSuggested(t *testing.T) {
	b := newAgent(t)
	home := os.Getenv("HOME")
	for _, name := range []string{"api", "docs"} {
		b.ok(os.Mkdir(filepath.Join(home, name), privateDir)) //nolint:gosec // a folder of the test
	}
	in := func(id, folder string) map[string]any { return map[string]any{"id": id, "cwd": folder} }
	remote := in("6", b.folder)
	remote["remoteHost"] = "elsewhere"
	b.windows(window("w1", in("1", home+"/docs"), in("2", home), in("3", home+"/api"), in("4", home+"/docs"),
		in("5", home+"/gone"), remote, plain("7")))
	_, text := b.request(b.info, http.MethodGet, "/api/suggestions?project=api", "", nil)
	equal(t, "suggestions", text, `{"folders":["~/api","~/docs"]}`)
}

func TestATaskHasOneLiveSession(t *testing.T) {
	b := newAgent(t)
	var both sync.WaitGroup
	for range 2 {
		both.Go(func() {
			if status, text := b.request(b.info, http.MethodPost, "/api/start", `{"task": 1}`, nil); status != http.StatusOK {
				t.Error(status, text)
			}
		})
	}
	both.Wait()
	equal(t, "sessions", len(b.opened()), 1)
	first := b.opened()[0]
	if out, err := b.launch(first); err != nil {
		t.Fatal(out, err)
	}

	// agterm may run the command again after a relaunch
	b.ok(os.Remove(filepath.Join(b.dir, "agent.json")))
	out, err := b.launch(first)
	if err == nil || strings.Count(out, "\n") != 1 || !strings.Contains(out, "Press Start") {
		t.Errorf("the used number: %q %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "agent.json")); err == nil {
		t.Error("the task began a second time")
	}

	// a closed session shows on the page once it was looked for, and the task can be started again
	b.windows(window("w1", plain("s1")))
	b.refuse("/api/open", object{"task": 1}, "closed")
	if b.task().Agent.Open {
		t.Error("the page still offers the closed session")
	}
	b.post(b.info, "/api/start", object{"task": 1})
	equal(t, "sessions", len(b.opened()), 1)
	if !b.task().Agent.Open {
		t.Error("the page doesn't offer the new session")
	}
}

func TestTheSessionOfADoneTaskCloses(t *testing.T) {
	b := newAgent(t)
	b.refuse("/api/close", object{"task": 1}, "no session")
	b.begin()
	b.refuse("/api/close", object{"task": 1}, "not done")
	equal(t, "sessions of a task that isn't done", len(b.opened()), 1)

	b.mustReport("Done.", "finish")
	own := b.opened()[0]
	companion := plain("s2")
	companion["parent"] = own["id"]
	b.windows(window("w1", plain("s1"), own, companion))
	b.refuse("/api/close", object{"task": 1}, "companions")
	equal(t, "sessions with a companion", len(b.opened()), 1)

	b.windows(window("w1", plain("s1"), own))
	b.post(b.info, "/api/close", object{"task": 1})
	equal(t, "sessions after the close", len(b.opened()), 0)
	got := b.task()
	equal(t, "the task", []any{got.State, got.Agent.Open, got.Agent.Result.Text}, []any{"done", false, "Done."})

	// it may have been closed in agterm before
	b.post(b.info, "/api/close", object{"task": 1})
}

func TestAStartUnderWayKeepsItsClaim(t *testing.T) {
	b := newAgent(t)
	st := b.store(migrations())
	old, err := st.claimStart(t.Context(), 1, choice{agent: claude})
	b.ok(err)
	b.refuse("/api/start", object{"task": 1}, "being started")
	// one that never got anywhere doesn't block the task forever
	b.sql("UPDATE starts SET created = created - 60")
	b.post(b.info, "/api/start", object{"task": 1})
	if _, err := st.takeStart(t.Context(), old, "late", pane, process{}); err == nil {
		t.Error("a start ran after a newer one had taken over")
	}
}

func TestAFailedStartCanBeRepeated(t *testing.T) {
	b := newAgent(t)
	b.app(&fakeApp{Windows: []fakeWindow{window("w1", plain("s1"))}, Full: true})
	b.refuse("/api/start", object{"task": 1}, "no room for a session")
	if got := b.task(); got.Agent != nil || got.State != "left" {
		t.Errorf("got %s", toJSON(t, got))
	}
	b.windows(window("w1", plain("s1")))
	b.post(b.info, "/api/start", object{"task": 1})
	equal(t, "sessions", len(b.opened()), 1)
}

func TestAnAgentThatRunsWinsOverALateFailure(t *testing.T) {
	b := newAgent(t)
	st := b.store(migrations())
	start, err := st.claimStart(t.Context(), 1, choice{agent: claude})
	b.ok(err)
	_, err = st.takeStart(t.Context(), start, "s9", pane, process{})
	b.ok(err)
	dropped, err := st.dropStart(t.Context(), start)
	b.ok(err)
	equal(t, "dropped", dropped, false)
	equal(t, "open", b.task().Agent.Open, true)
}

func TestAMissingAgentIsNamed(t *testing.T) {
	b := newAgent(t)
	for i, name := range []string{claude, codex} {
		b.post(b.info, "/api/start", object{"task": 1, "agent": name})
		equal(t, "sessions", len(b.opened()), i+1)
		b.ok(os.Remove(filepath.Join(b.dir, "bin", name)))
		if out, err := b.launch(b.opened()[i]); err == nil || !strings.Contains(out, "no program "+name) {
			t.Errorf("got %q %v", out, err)
		}
		// the task can be started again
		b.wait("the end", func() bool { return b.task().Agent.Ending != nil })
	}
}

func TestOpenShowsTheSessionAndItsWindow(t *testing.T) {
	b := newAgent(t)
	b.refuse("/api/open", object{"task": 1}, "no session yet")
	b.post(b.info, "/api/start", object{"task": 1})
	b.windows(window("w1", plain("s1")), window("w2", b.opened()[0]))
	b.calls("")
	b.post(b.info, "/api/open", object{"task": 1})
	equal(t, "calls", b.selects(), []string{"session select --target session-1 --window w2", "window select w2"})
}

func TestReportsSetTheState(t *testing.T) {
	b := newAgent(t)
	b.begin()
	if got := b.task(); got.Agent.Last != nil || got.Agent.Name != claude || !got.Agent.Open {
		t.Errorf("before a report: %s", toJSON(t, got))
	}
	for _, c := range []struct {
		state string
		args  []string
	}{
		{"left", []string{"stage", "analyzing"}}, {"needs", []string{"need"}}, {"left", []string{"stage", "planning"}},
		{"waiting", []string{"stage", "waiting"}}, {"left", []string{"stage", "implementing"}}, {"left", []string{"stage", "reviewing"}},
		{"done", []string{"finish"}}, {"left", []string{"stage", "finalizing"}}, {"done", []string{"finish"}},
	} {
		b.sql("UPDATE tasks SET changed = 5")
		b.mustReport("\n"+nasty+"\n", c.args...)
		got := b.task()
		equal(t, strings.Join(c.args, " "), got.State, c.state)
		equal(t, "the text", got.Agent.Last.Text, nasty)
		if got.Changed < 1.7e9 {
			t.Errorf("%v did not move the age", c.args)
		}
	}
	b.mustReport("More to do", "stage", "implementing")
	got := b.task().Agent
	equal(t, "last report and result", []string{got.Last.Stage, got.Last.Text, got.Result.Text},
		[]string{"implementing", "More to do", nasty})

	// the user can still set a state by hand
	b.post(b.info, "/api/state", object{"task": 1, "state": "waiting"})
	equal(t, "state", b.task().State, "waiting")

	// a new session has said nothing yet, and the result stays
	b.windows(window("w1", plain("s1")))
	b.begin()
	got = b.task().Agent
	if got.Last != nil || got.Result == nil {
		t.Errorf("after a second start: %s", toJSON(t, got))
	}
}

func TestAnswersAreTheLinesAtTheEnd(t *testing.T) {
	for text, want := range map[string]report{
		"Which?":                       {Text: "Which?", Recommended: -1},
		"Which?\n- a\n* b\n- c":        {Text: "Which?", Answers: []string{"a", "b", "c"}, Recommended: 1},
		"Which?\n\n* a: x - y\n\n- b":  {Text: "Which?", Answers: []string{"a: x - y", "b"}, Recommended: 0},
		"Seen:\n- x\n- y\nWhich?\n- a": {Text: "Seen:\n- x\n- y\nWhich?", Answers: []string{"a"}, Recommended: -1},
		"Seen:\n- x\nWhich?":           {Text: "Seen:\n- x\nWhich?", Recommended: -1},
	} {
		got := report{Text: text, Recommended: -1}
		if why := got.splitAnswers(); why != "" {
			t.Errorf("%q: %s", text, why)
		}
		equal(t, text, got, want)
	}
	b := newAgent(t)
	b.begin()
	b.mustReport("Which?\n- a\n* b", "need")
	got := b.task().Agent.Last
	equal(t, "answers", got.Answers, []string{"a", "b"})
	equal(t, "recommended", got.Recommended, 1)
}

func TestAWrongReportShowsTheRightForm(t *testing.T) {
	b := newAgent(t)
	b.begin()
	before := b.read(b.db)
	for _, c := range []struct {
		text string
		args []string
	}{
		{"x", []string{"stage"}}, {"x", []string{"stage", "coding"}}, {"x", []string{"stage", "planning", "x"}},
		{" \n", []string{"stage", "planning"}}, {"", []string{"need"}}, {"", []string{"finish"}}, {"x", []string{"need", "Which?"}},
		{"x", []string{"finish", "all done"}}, {"- a\n- b", []string{"need"}}, {"Which?\n* a\n* b", []string{"need"}},
		{"a", []string{"plan"}}, {"a", []string{"plan", "two"}}, {"a", []string{"plan", "1", "2"}}, {"", []string{"plan", "1"}},
		{"a\nb", []string{"plan", "0"}}, {"a\nb", []string{"plan", "3"}}, {strings.Repeat("a\n", maxSteps+1), []string{"plan", "1"}},
		{"\xff", []string{"finish"}}, {strings.Repeat("x", maxReport+1), []string{"finish"}},
	} {
		code, out, err := b.report(c.text, c.args...)
		if code != 1 || out != "" || strings.Count(err, "\n") != 1 || !strings.Contains(err, "Use: taskhub "+c.args[0]) {
			t.Errorf("%v: got %d %q %q", c.args, code, out, err)
		}
	}
	// a character device stands in for a terminal, which would wait for keys
	null, err := os.Open(os.DevNull)
	b.ok(err)
	defer func() { _ = null.Close() }()
	b.hub.in = null
	if code, _, err := b.run("finish"); code != 1 || !strings.Contains(err, "Use: taskhub finish") {
		t.Errorf("a terminal: %d %q", code, err)
	}
	if b.read(b.db) != before {
		t.Error("a wrong report changed the store")
	}
}

func TestAReportFindsItsTaskByPaneOnly(t *testing.T) {
	b := newAgent(t)
	b.begin()
	own, before := os.Getenv("AGTERM_SESSION_ID"), b.read(b.db)
	for _, place := range [][2]string{{own, "pane-2"}, {"s1", pane}, {"", ""}, {own, ""}} {
		t.Setenv("AGTERM_SESSION_ID", place[0])
		t.Setenv("AGTERM_PANE_ID", place[1])
		if code, _, err := b.report("x", "finish"); code != 1 || !strings.Contains(err, "no task") || strings.Count(err, "\n") != 1 {
			t.Errorf("%v: got %d %q", place, code, err)
		}
	}
	if b.read(b.db) != before {
		t.Error("a report without a task changed the store")
	}
	b.ok(os.Remove(b.db))
	t.Setenv("AGTERM_SESSION_ID", own)
	t.Setenv("AGTERM_PANE_ID", pane)
	if code, _, _ := b.report("x", "finish"); code != 1 {
		t.Error("a report without a store passed")
	}
	if _, err := os.Stat(b.db); err == nil {
		t.Error("a report created a store")
	}
}

func TestAPlanShowsTheStepsAndHoldsBackTheFinish(t *testing.T) {
	b := newAgent(t)
	b.begin()
	b.mustReport("Reading", "stage", "analyzing")
	b.mustReport("- it's the first\n\n2. $(second)\n* third\n", "plan", "2")
	got := b.task()
	equal(t, "plan", got.Agent.Plan, &plan{Steps: []string{"it's the first", "$(second)", "third"}, Current: 2})
	equal(t, "the stage stays", got.Agent.Last.Text, "Reading")

	code, _, err := b.report("Done.", "finish")
	if code != 1 || !strings.Contains(err, "still open: third.") || strings.Contains(err, "second") || strings.Count(err, "\n") != 1 {
		t.Errorf("got %d %q", code, err)
	}
	equal(t, "state after the refusal", b.task().State, "left")
	// the finish completes the last step
	b.mustReport("first\nsecond\nthird", "plan", "3")
	b.mustReport("Done.", "finish")
	equal(t, "state", b.task().State, "done")

	// a new agent doesn't know the old plan
	b.mustReport("first\nsecond", "plan", "1")
	b.windows(window("w1", plain("s1")))
	b.begin()
	if got := b.task().Agent.Plan; got != nil {
		t.Errorf("the new start has a plan: %v", got)
	}
	b.mustReport("Done.", "finish")
}

const (
	stop       = `{"hook_event_name": "Stop", "last_assistant_message": "I changed it.", "background_tasks": [], "session_crons": []}`
	stopBusy   = `{"hook_event_name": "Stop", "background_tasks": [{"type": "shell", "status": "running", "description": "Run tests"}]}`
	stopWakeup = `{"hook_event_name": "Stop", "session_crons": [{"id": "1", "schedule": "* * * * *"}]}`
	failure    = `{"hook_event_name": "StopFailure", "error": "rate_limit"}`
	interrupt  = `{"hook_event_name": "Interrupt", "source": "user", "reason": "stop"}`
	prompted   = `{"hook_event_name": "UserPromptSubmit", "prompt": "go on"}`
	subagent   = `{"hook_event_name": "Stop", "agent_id": "a1", "last_assistant_message": "x"}`
)

func TestASilentEndOfATurnNeedsTheUser(t *testing.T) {
	b := newAgent(t)
	b.begin()
	reports := map[string][]string{"left": {"stage", "planning"}, "waiting": {"stage", "waiting"}, "needs": {"need"}, "done": {"finish"}}
	// the state after each event, and what the row shows when the event counts
	for _, c := range []struct {
		event, from, state, kind, text string
	}{
		{stop, "left", "needs", endSilent, "I changed it."}, {stop, "waiting", "waiting", "", ""},
		{stopBusy, "left", "left", endBackground, "Run tests"}, {stopBusy, "waiting", "waiting", "", ""},
		{stopWakeup, "left", "left", endBackground, "a scheduled wake-up"},
		{failure, "left", "needs", endError, "rate_limit"}, {failure, "waiting", "needs", endError, "rate_limit"},
		{interrupt, "left", "needs", endInterrupted, ""}, {interrupt, "waiting", "needs", endInterrupted, ""},
		{subagent, "left", "left", "", ""},
		{stop, "needs", "needs", "", ""}, {stopBusy, "needs", "needs", "", ""}, {failure, "needs", "needs", "", ""},
		{interrupt, "needs", "needs", "", ""}, {stop, "done", "done", "", ""}, {stopBusy, "done", "done", "", ""},
		{failure, "done", "done", "", ""}, {interrupt, "done", "done", "", ""},
	} {
		what := c.from + " " + c.event
		b.mustReport("x", reports[c.from]...)
		b.event(c.event)
		got, e := b.task(), ending{}
		if got.Agent.Ending != nil {
			e = *got.Agent.Ending
		}
		equal(t, what, []string{got.State, e.Kind, e.Text}, []string{c.state, c.kind, c.text})
		equal(t, "the report after "+what, got.Agent.Last.Text, "x")

		// the next prompt takes back only what the event did
		b.event(prompted)
		got = b.task()
		if c.kind != "" {
			c.state = "left"
		}
		if got.State != c.state || got.Agent.Ending != nil {
			t.Errorf("a prompt after %s: %s", what, toJSON(t, got))
		}
	}
}

func TestAMarkIsReplacedAndCleared(t *testing.T) {
	b := newAgent(t)
	b.begin()
	// a command ends in the background, and then the agent stops
	b.event(stopBusy)
	b.event(stop)
	equal(t, "ending", b.task().Agent.Ending.Kind, endSilent)
	// an agent that was woken without a prompt goes on
	b.event(stopBusy)
	equal(t, "state", b.task().State, "left")
	b.event(stop)
	b.mustReport("Going on", "stage", "implementing")
	if got := b.task(); got.State != "left" || got.Agent.Ending != nil {
		t.Errorf("after a report: %s", toJSON(t, got))
	}
	// what the user set by hand stays
	for _, state := range []string{"waiting", "needs"} {
		b.post(b.info, "/api/state", object{"task": 1, "state": "left"})
		b.event(stop)
		if state == "needs" {
			b.post(b.info, "/api/state", object{"task": 1, "state": "left"})
		}
		b.post(b.info, "/api/state", object{"task": 1, "state": state})
		b.event(prompted)
		equal(t, "state", b.task().State, state)
	}
	long := strings.Repeat("ü", maxLastWords+1)
	b.post(b.info, "/api/state", object{"task": 1, "state": "left"})
	b.event(toJSON(t, object{"hook_event_name": "Stop", "last_assistant_message": long}))
	equal(t, "last words", b.task().Agent.Ending.Text, strings.Repeat("ü", maxLastWords)+"…")
}

// child starts a process that can stand in for the agent; the returned function ends it.
func (b *agentBox) child() (pid int, kill func()) {
	b.Helper()
	child := exec.CommandContext(b.Context(), "/bin/sleep", "60")
	b.ok(child.Start())
	var once sync.Once
	kill = func() {
		once.Do(func() {
			b.ok(child.Process.Kill())
			_ = child.Wait() //nolint:errcheck // it was killed
		})
	}
	b.Cleanup(kill)
	return child.Process.Pid, kill
}

func TestAKilledAgentNeedsTheUser(t *testing.T) {
	b := newAgent(t)
	b.begin()
	pid, kill := b.child()
	b.agentIs(pid)
	kill()
	b.wait("the mark", func() bool { return b.task().State == "needs" })
	equal(t, "ending", b.task().Agent.Ending.Kind, endGone)

	// agterm still holds the old session open, and the task can be started again
	b.post(b.info, "/api/start", object{"task": 1})
	equal(t, "sessions", len(b.opened()), 2)
	if out, err := b.launch(b.opened()[1]); err != nil {
		t.Fatal(out, err)
	}
	b.agentIs(os.Getpid())
	equal(t, "state", b.task().State, "left")
	// a live agent gets no second session
	b.post(b.info, "/api/start", object{"task": 1})
	equal(t, "sessions", len(b.opened()), 2)
}

func TestAnAgentIsGoneOnlyWhenThatIsSure(t *testing.T) {
	b := newAgent(t)
	b.begin()
	s := &server{store: b.store(migrations())}
	pid, kill := b.child()
	b.agentIs(pid)
	b.ok(s.lookForAgents(t.Context()))
	equal(t, "a live agent", b.task().State, "left")

	// this ps stands in for one that fails, also for the server
	broken := filepath.Join(b.dir, "bin", "ps")
	b.script(broken, "echo broken >&2\nexit 1\n")
	kill()
	if s.lookForAgents(t.Context()) == nil {
		t.Error("the failure of ps was not noticed")
	}
	equal(t, "with a broken ps", b.task().State, "left")

	// a server that starts later finds out, and the button follows agterm
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.windows(window("w1", plain("s1")))
	b.ok(os.Remove(broken))
	b.info, _ = b.start()
	b.wait("the mark", func() bool { got := b.task(); return got.State == "needs" && !got.Agent.Open })
}

func TestAReusedProcessNumberIsNoAgent(t *testing.T) {
	b := newAgent(t)
	b.begin()
	b.mustReport("Which?", "need")
	b.sql("UPDATE starts SET born = born - 60")
	b.wait("the end", func() bool { return b.task().Agent.Ending != nil })
	got := b.task()
	equal(t, "state, question and ending", []string{got.State, got.Agent.Last.Text, got.Agent.Ending.Kind},
		[]string{"needs", "Which?", endGone})
}

func TestTheBirthDoesNotDependOnTheTimeZone(t *testing.T) {
	b := newSandbox(t)
	var found []process
	for _, zone := range []string{"UTC", "Asia/Tokyo"} {
		t.Setenv("TZ", zone)
		own, err := ownProcess(t.Context())
		b.ok(err)
		found = append(found, own)
	}
	if !found[0].among(map[int]float64{found[1].pid: found[1].born}) || now()-found[0].born > 3600 {
		t.Errorf("got %v", found)
	}
}

func TestAReportArrivesWithoutTheServer(t *testing.T) {
	b := newAgent(t)
	b.begin()
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.mustReport("Done.", "finish")
	b.info, _ = b.start()
	got := b.task()
	equal(t, "state and result", []string{got.State, got.Agent.Result.Text}, []string{"done", "Done."})
}
