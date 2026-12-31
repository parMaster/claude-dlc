package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for the programs that a test starts.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "agtermctl" {
		if err := fakeAgtermctl(os.Getenv("TASKHUB_TEST_DIR"), os.Args[1:]); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if name := filepath.Base(os.Args[0]); name == claude || name == codex {
		if err := fakeAgent(os.Getenv("TASKHUB_TEST_DIR"), os.Args); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	switch os.Getenv("TASKHUB_TEST_AS") {
	case "taskhub":
		main()
	case "writer":
		if err := parallelWriter(os.Args[1], os.Args[2]); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type fakeWindow struct {
	ID       string           `json:"id"`
	Sessions []map[string]any `json:"sessions"`
	Open     bool             `json:"open"`
}

// fakeApp is an agterm that keeps its windows in a JSON file.
type fakeApp struct {
	// Pages are the outcomes of the local pages by their ids
	Pages   map[string]outcome `json:"pages"`
	path    string
	args    []string
	Windows []fakeWindow `json:"windows"`
	Next    int          `json:"next"`
	// Taken says that another command has the default shortcut
	Taken bool `json:"taken"`
	// Full says that no new session can be opened
	Full bool `json:"full"`
}

// fakeAgtermctl does one call on the fake agterm and logs it.
func fakeAgtermctl(dir string, args []string) error {
	lock, err := os.OpenFile(filepath.Join(dir, "fake.lock"), os.O_CREATE|os.O_WRONLY, privateFile) //nolint:gosec // a file of the test
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := flock(lock, syscall.LOCK_EX); err != nil {
		return err
	}
	calls := filepath.Join(dir, "calls.log")
	log, err := os.OpenFile(calls, os.O_CREATE|os.O_APPEND|os.O_WRONLY, privateFile) //nolint:gosec // a file of the test
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(log, strings.Join(args, " "))
	_ = log.Close()

	app := &fakeApp{path: filepath.Join(dir, "app.json"), args: args}
	data, err := os.ReadFile(app.path) //nolint:gosec // a file of the test
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, app); err != nil {
		return err
	}
	verbs := map[string]func() error{"window list": app.list, "tree --json": app.tree, "session overlay": app.overlay,
		"session new": app.newSession, "session select": app.selectSession, "session close": app.closeSession,
		"keymap check": app.checkKeymap}
	if call := verbs[strings.Join(args[:2], " ")]; call != nil {
		return call()
	}
	return nil
}

func (a *fakeApp) opt(name string) string {
	if i := slices.Index(a.args, name); i >= 0 {
		return a.args[i+1]
	}
	return ""
}

// target returns the window and the place in it of the session that --target names.
func (a *fakeApp) target() (window *fakeWindow, place int, err error) {
	for w := range a.Windows {
		for i, s := range a.Windows[w].Sessions {
			if s["id"] == a.opt("--target") {
				return &a.Windows[w], i, nil
			}
		}
	}
	return nil, 0, fmt.Errorf("no such session %q", a.opt("--target"))
}

func (a *fakeApp) save() error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return os.WriteFile(a.path, data, privateFile)
}

func answerWith(result any) error {
	return json.NewEncoder(os.Stdout).Encode(object{"ok": true, "result": result})
}

func (a *fakeApp) list() error { return answerWith(object{"windows": a.Windows}) }

func (a *fakeApp) tree() error {
	for _, w := range a.Windows {
		if w.ID == a.opt("--window") {
			return answerWith(object{"tree": object{"workspaces": []object{{"sessions": w.Sessions}}}})
		}
	}
	return fmt.Errorf("no window %q", a.opt("--window"))
}

// follow makes one session of a window the active one.
func (w *fakeWindow) follow(place int) {
	for i, s := range w.Sessions {
		s["active"] = i == place
	}
}

func (a *fakeApp) overlay() error {
	switch {
	case a.args[2] == "result":
		got, there := a.Pages[a.opt("--page")]
		if !there {
			return errors.New("no such page")
		}
		if err := json.NewEncoder(os.Stdout).Encode(got); err != nil {
			return err
		}
		if got.State != pageSubmitted {
			os.Exit(exitUsage)
		}
		return nil
	case a.args[2] == "submit":
		return a.endPage(outcome{State: pageSubmitted, Value: a.opt("--value")})
	case a.args[2] == "close":
		return a.endPage(outcome{State: pageDismissed})
	case a.opt("--html") != "" && !slices.Contains(a.args, "--page"):
		return a.openPage()
	}
	return a.openRow()
}

// overlays returns the pages of a session.
func overlays(s map[string]any) ([]overlay, error) {
	data, err := json.Marshal(s["htmlOverlays"])
	if err != nil {
		return nil, err
	}
	var all []overlay
	err = json.Unmarshal(data, &all)
	return all, err
}

// newPage returns a local page that waits for its answer.
func (a *fakeApp) newPage() overlay {
	a.Next++
	file := a.opt("--html")
	page := overlay{ID: fmt.Sprintf("page-%d", a.Next), File: file, Page: file, Pane: a.opt("--pane"), State: "loaded"}
	if a.Pages == nil {
		a.Pages = map[string]outcome{}
	}
	a.Pages[page.ID] = outcome{State: pagePending}
	return page
}

// openPage shows a page over a session, or over one of its panes.
func (a *fakeApp) openPage() error {
	w, place, err := a.target()
	if err != nil {
		return err
	}
	all, err := overlays(w.Sessions[place])
	if err != nil {
		return err
	}
	page := a.newPage()
	w.Sessions[place]["htmlOverlays"] = append(all, page)
	if err := a.save(); err != nil {
		return err
	}
	return answerWith(object{"id": w.Sessions[place]["id"], "pageID": page.ID})
}

// endPage ends the page in the place that the call names. A page row goes away with its page.
func (a *fakeApp) endPage(how outcome) error {
	w, place, err := a.target()
	if err != nil {
		return err
	}
	s := w.Sessions[place]
	all, err := overlays(s)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(all, func(o overlay) bool { return o.Pane == a.opt("--pane") })
	if i < 0 {
		return errors.New("no overlay there")
	}
	a.Pages[all[i].ID] = how
	s["htmlOverlays"] = slices.Delete(all, i, i+1)
	if s["content"] == "page" {
		w.Sessions = slices.Delete(w.Sessions, place, place+1)
	}
	return a.save()
}

func (a *fakeApp) openRow() error {
	w, place, err := a.target()
	if err != nil {
		return err
	}
	a.Next++
	row := listRow(fmt.Sprintf("row-%d", a.Next), a.opt("--url"), "TaskHub", "loaded")
	var page overlay
	if a.opt("--html") != "" {
		page = a.newPage()
		row["htmlOverlays"] = []overlay{page}
	}
	w.Sessions = slices.Insert(w.Sessions, place+1, row)
	if slices.Contains(a.args, "--follow") {
		w.follow(place + 1)
	}
	if err := a.save(); err != nil {
		return err
	}
	return answerWith(object{"id": row["id"], "pageID": page.ID})
}

// newSession only remembers the command; a test runs it when it wants to.
func (a *fakeApp) newSession() error {
	if a.Full {
		return errors.New("no room for a session")
	}
	a.Next++
	id := fmt.Sprintf("session-%d", a.Next)
	a.Windows[0].Sessions = append(a.Windows[0].Sessions, map[string]any{"id": id, "cwd": a.opt("--cwd"), "command": a.opt("--command")})
	if err := a.save(); err != nil {
		return err
	}
	return answerWith(object{"id": id})
}

func (a *fakeApp) selectSession() error {
	w, place, err := a.target()
	if err != nil {
		return err
	}
	w.follow(place)
	return a.save()
}

func (a *fakeApp) closeSession() error {
	w, place, err := a.target()
	if err != nil {
		return err
	}
	all, err := overlays(w.Sessions[place])
	if err != nil {
		return err
	}
	for _, o := range all {
		if a.Pages[o.ID].State == pagePending {
			a.Pages[o.ID] = outcome{State: pageDismissed}
		}
	}
	w.Sessions = slices.Delete(w.Sessions, place, place+1)
	return a.save()
}

func (a *fakeApp) checkKeymap() error {
	text, err := os.ReadFile(a.args[2])
	if err != nil {
		return err
	}
	var found []string
	if strings.Contains(string(text), "nonsense") {
		found = append(found, "line 1: nonsense")
	}
	if a.Taken && strings.Contains(string(text), `TaskHub" cmd+shift+k`) {
		found = append(found, "custom command 'TaskHub' shortcut 'cmd+shift+k' conflicts with a built-in; keybind dropped")
	}
	if len(found) > 0 {
		_, _ = fmt.Fprintln(os.Stdout, strings.Join(found, "\n"))
		os.Exit(1)
	}
	return nil
}

func listRow(id, page, title, state string) map[string]any {
	return map[string]any{"id": id, "content": "page", "htmlOverlays": []overlay{{Page: page, Title: title, State: state}}}
}

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	g, w := toJSON(t, got), toJSON(t, want)
	if g != w {
		t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// sandbox is a home folder of its own, with a store folder and an agterm played by fakeAgtermctl.
type sandbox struct {
	*testing.T
	hub           *hub
	out           *bytes.Buffer
	dir, data, db string
	// binary is the test binary under the name that an installed taskhub has
	binary string
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &sandbox{T: t, dir: dir, binary: filepath.Join(dir, "bin", "taskhub"), out: &bytes.Buffer{}}
	b.hub = newHub(strings.NewReader(""), b.out)
	b.hub.binary = func() (string, error) { return b.binary, nil }
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "AGTERM") || strings.HasPrefix(name, "AGT_") {
			b.unset(name)
		}
	}
	for name, value := range map[string]string{"HOME": filepath.Join(dir, "home"), "XDG_STATE_HOME": filepath.Join(dir, "state"),
		"XDG_CONFIG_HOME": filepath.Join(dir, "config"), "AGTERMCTL": filepath.Join(dir, "bin", "agtermctl"),
		"TASKHUB_TEST_DIR": dir, "TASKHUB_TEST_AS": "taskhub"} {
		t.Setenv(name, value)
	}
	b.unset(dataVariable)
	b.data = dataDir()
	b.db = filepath.Join(b.data, "tasks.db")
	self, err := os.Executable()
	b.ok(err)
	for _, folder := range []string{filepath.Join(dir, "bin"), filepath.Join(dir, "home"), b.data} {
		b.ok(os.MkdirAll(folder, privateDir))
	}
	b.ok(os.Symlink(self, b.binary))
	b.ok(os.Symlink(self, os.Getenv("AGTERMCTL")))
	return b
}

func (b *sandbox) ok(err error) {
	b.Helper()
	if err != nil {
		b.Fatal(err)
	}
}

// unset removes a variable for the length of the test.
func (b *sandbox) unset(name string) {
	b.Setenv(name, "")
	b.ok(os.Unsetenv(name))
}

func (b *sandbox) read(path string) string {
	b.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a file of the test
	b.ok(err)
	return string(data)
}

func (b *sandbox) write(path, text string) {
	b.Helper()
	b.ok(os.WriteFile(path, []byte(text), privateFile)) //nolint:gosec // a file of the test
}

// process prepares a run of the binary in a process of its own, which ends with the test.
func (b *sandbox) process(args ...string) *exec.Cmd {
	cmd := exec.CommandContext(b.Context(), b.binary, args...) //nolint:gosec // the test binary itself
	cmd.Stderr = os.Stderr
	return cmd
}

// start runs the real server; the returned function kills it.
func (b *sandbox) start() (serverInfo, func()) {
	b.Helper()
	var old, info serverInfo
	readJSON(serverFile, &old)
	child := b.process("serve")
	// a program that the server runs must not outlive it, or it would write into a folder that is being removed
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	b.ok(child.Start())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = child.Wait() //nolint:errcheck // most tests end by killing it
	}()
	kill := func() {
		select {
		case <-done:
			return
		default:
		}
		if err := syscall.Kill(-child.Process.Pid, syscall.SIGKILL); err == nil {
			<-done
		}
	}
	b.Cleanup(kill)
	b.wait("the server's address", func() bool { return readJSON(serverFile, &info) && info != old })
	return info, kill
}

// wait fails the test when done doesn't come true soon.
func (b *sandbox) wait(what string, done func() bool) {
	b.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if done() {
			return
		}
	}
	b.Fatal("waited in vain for", what)
}

// request sends one request as the page does; a header given as "" is left out.
func (b *sandbox) request(info serverInfo, method, path, body string, headers map[string]string) (status int, text string) {
	b.Helper()
	r, err := http.NewRequestWithContext(context.WithoutCancel(b.Context()), method, info.url(path), strings.NewReader(body))
	b.ok(err)
	r.Header.Set(secretHeader, info.Secret)
	if method == http.MethodPost {
		r.Header.Set("Origin", info.url(""))
	}
	for name, value := range headers {
		switch {
		case name == "Host":
			r.Host = value
		case value == "":
			r.Header.Del(name)
		default:
			r.Header.Set(name, value)
		}
	}
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(r)
	b.ok(err)
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	b.ok(err)
	return res.StatusCode, string(data)
}

// posted is what the server answers to a write.
type posted struct {
	Code, Secret, Project string
	ID                    int64
}

// post sends a write that must succeed and returns the answer.
func (b *sandbox) post(info serverInfo, path string, body object) posted {
	b.Helper()
	if body == nil {
		body = object{}
	}
	status, text := b.request(info, http.MethodPost, path, toJSON(b.T, body), nil)
	if status != http.StatusOK {
		b.Fatalf("%s: %d %s", path, status, text)
	}
	var got posted
	b.ok(json.Unmarshal([]byte(text), &got))
	return got
}

type listing struct {
	Mark string
	snapshot
}

func (b *sandbox) tasks(info serverInfo) listing {
	b.Helper()
	status, text := b.request(info, http.MethodGet, "/api/tasks", "", nil)
	if status != http.StatusOK {
		b.Fatal(status, text)
	}
	var got listing
	b.ok(json.Unmarshal([]byte(text), &got))
	return got
}

// run calls a command in this process.
func (b *sandbox) run(args ...string) (code int, stdout, stderr string) {
	var err bytes.Buffer
	b.out.Reset()
	code = b.hub.run(b.Context(), args, &err)
	return code, b.out.String(), err.String()
}

func TestUnknownCommandNamesTheUpdate(t *testing.T) {
	b := newSandbox(t)
	code, out, err := b.run("later", "extra")
	if code != exitUsage || out != "" || !strings.Contains(err, installLine) || strings.Count(err, "\n") != 1 {
		t.Errorf("got %d %q %q", code, out, err)
	}
	for _, args := range [][]string{nil, {"open", "extra"}, {"--help"}} {
		if code, _, err := b.run(args...); code != exitUsage || !strings.Contains(err, "taskhub setup") {
			t.Errorf("%v: got %d %q", args, code, err)
		}
	}
}
