package main

import (
	"encoding/json"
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

// claudeRun is what the fake claude saw.
type claudeRun struct {
	Dir, Data string
	Args      []string
	Umask     int
}

func fakeClaude(dir string, args []string) error {
	folder, err := os.Getwd()
	if err != nil {
		return err
	}
	data, err := json.Marshal(claudeRun{Dir: folder, Data: os.Getenv(dataVariable), Args: args, Umask: syscall.Umask(0)})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "claude.json"), data, privateFile) //nolint:gosec // a file of the test
}

// agentBox is a running server with task 1 in the project web, whose folder is known.
type agentBox struct {
	*sandbox
	folder string
	info   serverInfo
}

func newAgent(t *testing.T) *agentBox {
	t.Helper()
	b := &agentBox{sandbox: newAgterm(t)}
	bin := filepath.Join(b.dir, "bin")
	self, err := os.Executable()
	b.ok(err)
	b.ok(os.Symlink(self, filepath.Join(bin, claude)))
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

func (b *agentBox) claude() claudeRun {
	b.Helper()
	var got claudeRun
	b.ok(json.Unmarshal([]byte(b.read(filepath.Join(b.dir, "claude.json"))), &got))
	return got
}

// begin starts task 1 and its agent, and makes the test act inside its session.
func (b *agentBox) begin() {
	b.Helper()
	b.post(b.info, "/api/start", object{"task": 1})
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
	got := b.claude()
	equal(t, "the folder", got.Dir, b.folder)
	equal(t, "the umask", got.Umask, 0o027)
	equal(t, "arguments", len(got.Args), 2)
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
	equal(t, "the store of the agent", b.claude().Data, b.data)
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
	b.ok(os.Remove(filepath.Join(b.dir, "claude.json")))
	out, err := b.launch(first)
	if err == nil || strings.Count(out, "\n") != 1 || !strings.Contains(out, "Press Start") {
		t.Errorf("the used number: %q %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "claude.json")); err == nil {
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
	old, err := st.claimStart(t.Context(), 1, claude)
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
	start, err := st.claimStart(t.Context(), 1, claude)
	b.ok(err)
	_, err = st.takeStart(t.Context(), start, "s9", pane, process{})
	b.ok(err)
	dropped, err := st.dropStart(t.Context(), start)
	b.ok(err)
	equal(t, "dropped", dropped, false)
	equal(t, "open", b.task().Agent.Open, true)
}

func TestAMissingClaudeIsNamed(t *testing.T) {
	b := newAgent(t)
	b.post(b.info, "/api/start", object{"task": 1})
	b.ok(os.Remove(filepath.Join(b.dir, "bin", claude)))
	if out, err := b.launch(b.opened()[0]); err == nil || !strings.Contains(out, "no program claude") {
		t.Errorf("got %q %v", out, err)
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
