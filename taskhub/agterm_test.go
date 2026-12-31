package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const stalePage = "http://127.0.0.1:9/agterm-tasks"

type rows map[string][]string

// newAgterm is a sandbox whose agterm has one window with two sessions, and whose commands are run by agterm.
func newAgterm(t *testing.T) *sandbox {
	t.Helper()
	b := newSandbox(t)
	b.app(&fakeApp{Windows: []fakeWindow{window("w1", map[string]any{"id": "s1", "active": true}, plain("s2"))}})
	t.Setenv("AGT_SOCKET", "/tmp/agterm.sock")
	t.Setenv("AGT_SESSION_ID", "s1")
	t.Setenv("AGT_WINDOW_ID", "w1")
	t.Setenv("AGTERM_SOCKET", "")
	t.Cleanup(func() {
		if !isDir(b.data) {
			return
		}
		info, runs, err := runningServer()
		b.ok(err)
		if runs {
			askServer(context.Background(), info, http.MethodPost, "/api/stop")
			b.wantFree(b.hub.lockWait)
		}
	})
	return b
}

func plain(id string) map[string]any { return map[string]any{"id": id} }

func window(id string, sessions ...map[string]any) fakeWindow {
	return fakeWindow{ID: id, Open: true, Sessions: sessions}
}

func (b *sandbox) app(app *fakeApp) {
	b.Helper()
	b.write(filepath.Join(b.dir, "app.json"), toJSON(b.T, app))
}

func (b *sandbox) windows(windows ...fakeWindow) {
	b.Helper()
	b.app(&fakeApp{Windows: windows})
}

// rows returns the ids of each window's sessions.
func (b *sandbox) rows() rows {
	b.Helper()
	var app struct {
		Windows []struct {
			ID       string
			Sessions []struct{ ID string }
		}
	}
	b.ok(json.Unmarshal([]byte(b.read(filepath.Join(b.dir, "app.json"))), &app))
	found := rows{}
	for _, w := range app.Windows {
		for _, s := range w.Sessions {
			found[w.ID] = append(found[w.ID], s.ID)
		}
	}
	return found
}

// calls returns the calls of agtermctl since the last look that hold the given text.
func (b *sandbox) calls(part string) []string {
	b.Helper()
	path := filepath.Join(b.dir, "calls.log")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(b.read(path)), "\n")
	b.write(path, "")
	return slices.DeleteFunc(lines, func(line string) bool { return line == "" || !strings.Contains(line, part) })
}

// quiet runs a command that must succeed and say nothing.
func (b *sandbox) quiet(command string) {
	b.Helper()
	if code, out, err := b.run(command); code != 0 || out != "" || err != "" {
		b.Fatalf("%s: %d %q %q", command, code, out, err)
	}
}

func (b *sandbox) press() {
	b.Helper()
	b.quiet("open")
}

func (b *sandbox) info() serverInfo {
	b.Helper()
	var info serverInfo
	if !readJSON(serverFile, &info) {
		b.Fatal("no server.json")
	}
	return info
}

// processes returns the command line of every process.
func (b *sandbox) processes() string {
	b.Helper()
	shown, err := exec.CommandContext(b.Context(), "ps", "-axww", "-o", "command").Output()
	b.ok(err)
	return string(shown)
}

func TestOpenStartsTheServerAndReusesIt(t *testing.T) {
	b := newAgterm(t)
	b.press()
	first := b.info()
	want := rows{"w1": {"s1", "row-1", "s2"}}
	equal(t, "rows", b.rows(), want)
	calls := b.calls("")
	opened := regexp.MustCompile(`(?m)^session overlay open --url ` + regexp.QuoteMeta(first.url(pagePath)) + `#[\w-]+ --page --js ` +
		`--chromeless --json --target s1 --window w1 --follow --socket /tmp/agterm\.sock$`)
	all := strings.Join(calls, "\n")
	if !opened.MatchString(all) || strings.Contains(all, first.Secret) ||
		!slices.Contains(calls, "window select w1 --socket /tmp/agterm.sock") {
		t.Errorf("calls:\n%s", all)
	}

	b.press()
	equal(t, "the server", b.info(), first)
	equal(t, "new rows", len(b.calls("session overlay open")), 0)
	equal(t, "rows", b.rows(), want)
}

func TestTheSecretIsInNoCommandLineOrLog(t *testing.T) {
	b := newAgterm(t)
	b.press()
	secret, shown := b.info().Secret, b.processes()
	if !strings.Contains(shown, b.binary+" serve") || strings.Contains(shown, secret) {
		t.Error("the command line of the server")
	}
	if strings.Contains(b.read(filepath.Join(b.dir, "app.json")), secret) {
		t.Error("agterm got the secret")
	}
	files, err := os.ReadDir(b.data)
	b.ok(err)
	var holds []string
	for _, file := range files {
		if strings.Contains(b.read(filepath.Join(b.data, file.Name())), secret) {
			holds = append(holds, file.Name())
		}
	}
	equal(t, "files with the secret", holds, []string{serverFile})
}

func TestTheServerForgetsTheSessionThatStartedIt(t *testing.T) {
	newAgterm(t)
	t.Setenv("AGTERM_PANE_ID", "p")
	t.Setenv("AGTERM_SESSION_ID", "s1")
	t.Setenv("ZMX_SESSION", "z")
	t.Setenv("AGTERM_SOCKET", "/tmp/agterm.sock")
	t.Setenv(dataVariable, "/tmp/try")
	var kept []string
	for _, entry := range serverEnv() {
		name, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(name, "AGT") || strings.HasPrefix(name, "ZMX_") || name == "XDG_STATE_HOME" || name == dataVariable {
			kept = append(kept, name)
		}
	}
	slices.Sort(kept)
	// it needs the way to agterm to open sessions there, and the way to its store
	equal(t, "variables of the server", kept, []string{"AGTERMCTL", "AGTERM_SOCKET", dataVariable, "XDG_STATE_HOME"})
}

func TestAnotherStoreHasItsOwnServerAndRow(t *testing.T) {
	b := newAgterm(t)
	b.press()
	first, before := b.info(), b.read(b.db)
	installed := b.data
	b.data = filepath.Join(b.dir, "try data")
	b.ok(os.Mkdir(b.data, privateDir))
	t.Setenv(dataVariable, b.data)
	b.press()
	want := rows{"w1": {"s1", "row-2", "row-1", "s2"}}
	equal(t, "rows", b.rows(), want)
	if b.info() == first {
		t.Error("both TaskHubs use one server")
	}
	if len(b.calls("TaskHub (test build)")) != 1 {
		t.Error("the row of the test build is not named as one")
	}
	info := b.info()
	b.post(info, "/api/task", object{"key": "a", "title": "t", "project": "web"})
	b.press()
	equal(t, "the test server", b.info(), info)
	b.post(info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)

	b.unset(dataVariable)
	b.data = installed
	b.press()
	equal(t, "rows", b.rows(), want)
	equal(t, "the first server", b.info(), first)
	if b.read(b.db) != before {
		t.Error("the test build changed the other store")
	}
}

func TestOpenReplacesAnOutdatedServer(t *testing.T) {
	b := newAgterm(t)
	b.press()
	old := b.info()
	b.hub.codeVersion = func(string) (string, error) { return "newer code", nil }
	b.press()
	_, oldAnswers := askServer(t.Context(), old, http.MethodGet, "/api/server")
	_, newAnswers := askServer(t.Context(), b.info(), http.MethodGet, "/api/server")
	if b.info().Secret == old.Secret || oldAnswers || !newAnswers {
		t.Error("the old server was not replaced")
	}
	// its row moved to the new server
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "row-2", "s2"}})
}

func TestOpenStartsANewServerAfterACrash(t *testing.T) {
	b := newAgterm(t)
	old, kill := b.start()
	kill()
	b.press()
	if b.info() == old {
		t.Error("no new server")
	}
}

func TestTwoCallsAtOnceLeaveOneServerAndOneRow(t *testing.T) {
	b := newAgterm(t)
	both := []*exec.Cmd{b.process("open"), b.process("open")}
	for _, c := range both {
		b.ok(c.Start())
	}
	for _, c := range both {
		if err := c.Wait(); err != nil {
			t.Error(err)
		}
	}
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "row-1", "s2"}})
	// elsewhere a program doesn't see the link it was started by, so this server looks like any other
	if runtime.GOOS == "darwin" {
		equal(t, "servers", strings.Count(b.processes(), b.binary+" serve"), 1)
	}
}

// selects returns the calls that select something, without the socket.
func (b *sandbox) selects() []string {
	b.Helper()
	calls := b.calls(" select ")
	for i, call := range calls {
		calls[i], _, _ = strings.Cut(call, " --socket")
	}
	return calls
}

func TestOpenFindsTheRowInAnotherWindow(t *testing.T) {
	b := newAgterm(t)
	b.press()
	url := b.info().url(pagePath)
	closed := window("w3", listRow("closed", url, "TaskHub", "loaded"))
	closed.Open = false
	b.windows(window("w1", plain("s1")), window("w2", plain("s3"), listRow("row", url, "TaskHub", "loaded")), closed)
	b.calls("")
	b.press()
	equal(t, "calls", b.selects(), []string{"session select --target row --window w2", "window select w2"})

	// pressed on the row, it goes back to the session in the first window
	t.Setenv("AGT_SESSION_ID", "row")
	t.Setenv("AGT_WINDOW_ID", "w2")
	b.press()
	equal(t, "calls", b.selects(), []string{"session select --target s1 --window w1", "window select w1"})
}

func TestOpenGoesBackToTheLastSessionWhenTheRowWasClicked(t *testing.T) {
	b := newAgterm(t)
	b.press()
	row, first, second, when := listRow("row", b.info().url(pagePath), "TaskHub", "loaded"), plain("s1"), plain("s2"), now()
	first["lastSelectedAt"], second["lastSelectedAt"], row["lastSelectedAt"] = when+50, when+100, when+100
	b.windows(window("w1", first, second, row))
	t.Setenv("AGT_SESSION_ID", "row")
	b.calls("")
	b.press()
	equal(t, "calls", b.selects(), []string{"session select --target s2 --window w1", "window select w1"})
}

func TestOpenReplacesAStaleRowInItsPlace(t *testing.T) {
	b := newAgterm(t)
	b.windows(window("w1", plain("s1"), plain("s2")),
		window("w2", plain("s3"), listRow("old", stalePage+"#x", "TaskHub", "failed"),
			plain("s4"), listRow("other", "http://127.0.0.1:9/docs", "Docs", "loaded")))
	b.press()
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "s2"}, "w2": {"s3", "row-1", "s4", "other"}})
	if !slices.Contains(b.calls(""), "window select w2 --socket /tmp/agterm.sock") {
		t.Error("the window was not raised")
	}
}

func TestARowThatLostItsConnectionIsStale(t *testing.T) {
	b := newAgterm(t)
	b.press()
	b.windows(window("w1", plain("s1"), listRow("old", b.info().url(pagePath), titleOffline, "loaded")))
	b.press()
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "row-1"}})
}

func TestOpenKeepsAStaleRowWithUnsavedTextOrCompanions(t *testing.T) {
	b := newAgterm(t)
	// a page from before an update still has the older name in its title
	b.windows(window("w1", plain("s1"), listRow("unsaved", stalePage, titleUnsaved, "loaded"),
		listRow("older", stalePage, "Tasks (unsaved)", "loaded"),
		listRow("parent", stalePage, "TaskHub", "loaded"), map[string]any{"id": "s2", "parent": "parent"},
		listRow("gone", stalePage, "TaskHub", "loaded")))
	b.press()
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "unsaved", "row-1", "older", "parent", "s2"}})
}

func TestThePageUsesTheTitlesThatOpenLooksFor(t *testing.T) {
	for text, want := range map[string]bool{"'" + titleUnsaved + "'": true, "'" + titleOffline + "'": true, "innerHTML": false} {
		if strings.Contains(string(page), text) != want {
			t.Errorf("%s in the page: want %v", text, want)
		}
	}
}

func TestOpenSaysWhyTheServerDidNotStart(t *testing.T) {
	b := newAgterm(t)
	b.sql("PRAGMA user_version = 99")
	if code, _, err := b.run("open"); code != 1 || !strings.Contains(err, "newer taskhub") {
		t.Errorf("got %d %q", code, err)
	}
	equal(t, "new rows", len(b.calls("session overlay")), 0)
}

func TestNothingHappensOutsideAgtermOrWithoutSetup(t *testing.T) {
	b := newAgterm(t)
	b.ok(os.RemoveAll(b.data))
	if code, _, err := b.run("open"); code != 1 || !strings.Contains(err, "/agterm:tasks") {
		t.Errorf("got %d %q", code, err)
	}
	b.quiet("launched")
	for _, name := range []string{"AGT_SOCKET", "AGT_SESSION_ID", "AGT_WINDOW_ID"} {
		b.unset(name)
	}
	for _, command := range []string{"open", "setup"} {
		if code, _, err := b.run(command); code != 1 || !strings.Contains(err, "only inside agterm") {
			t.Errorf("%s: got %d %q", command, code, err)
		}
	}
	if isDir(b.data) {
		t.Error("the store folder was created")
	}
	equal(t, "calls", len(b.calls("")), 0)
}

func TestLaunchedReplacesTheRestoredRowAndKeepsTheSelection(t *testing.T) {
	b := newAgterm(t)
	for _, active := range []bool{true, false} {
		row, other := listRow("old", stalePage+"#used", "TaskHub", "failed"), plain("s1")
		row["active"], other["active"] = active, !active
		b.windows(window("w1", other, row, plain("s2")))
		b.calls("")
		b.quiet("launched")
		if got := b.rows()["w1"]; len(got) != 3 || !strings.HasPrefix(got[1], "row-") {
			t.Errorf("rows: %v", got)
		}
		calls := strings.Join(b.calls(""), "\n")
		if strings.Contains(calls, "--follow") != active || strings.Contains(calls, "window select") {
			t.Errorf("active %v, calls:\n%s", active, calls)
		}
	}
}

func TestLaunchedOnlyStartsTheServerWithoutARow(t *testing.T) {
	b := newAgterm(t)
	b.quiet("launched")
	if _, runs, err := runningServer(); !runs || err != nil {
		t.Error("no server runs", err)
	}
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "s2"}})
}

func TestAFailureOfLaunchedIsNoBanner(t *testing.T) {
	b := newAgterm(t)
	b.write(filepath.Join(b.dir, "app.json"), "broken")
	if code, _, err := b.run("launched"); code != 0 || err == "" {
		t.Errorf("got %d %q", code, err)
	}
}
