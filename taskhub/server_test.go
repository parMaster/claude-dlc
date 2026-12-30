package main

import (
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestATaskGoesThroughItsLife(t *testing.T) {
	b := newSandbox(t)
	info, _ := b.start()
	equal(t, "first project", b.tasks(info).Project, "general")
	equal(t, "number", b.post(info, "/api/task", object{"key": "a", "title": " Write it ", "project": "web"}).ID, 1)
	b.post(info, "/api/note", object{"key": "n", "task": 1, "text": "line\nhttps://example.com"})
	for _, state := range []string{"needs", "waiting", "done", "left"} {
		b.post(info, "/api/state", object{"task": 1, "state": state})
		got := b.tasks(info).Tasks
		equal(t, "task", []string{got[0].Title, got[0].Project, got[0].State}, []string{"Write it", "web", state})
		equal(t, "note", got[0].Notes[0].Text, "line\nhttps://example.com")
	}
	equal(t, "number", b.post(info, "/api/task", object{"key": "b", "title": "Next", "project": "api"}).ID, 2)
	equal(t, "last project", b.tasks(info).Project, "api")
}

func TestEmptyListsAreNotNull(t *testing.T) {
	b := newSandbox(t)
	info, _ := b.start()
	_, text := b.request(info, http.MethodGet, "/api/tasks", "", nil)
	if !strings.Contains(text, `"tasks":[]`) || !strings.Contains(text, `"drafts":{}`) {
		t.Errorf("an empty store: %s", text)
	}
	b.post(info, "/api/task", object{"key": "a", "title": "t", "project": "web"})
	if _, text := b.request(info, http.MethodGet, "/api/tasks", "", nil); !strings.Contains(text, `"notes":[]`) {
		t.Errorf("a task without notes: %s", text)
	}
}

func TestBadDataIsRefused(t *testing.T) {
	b := newSandbox(t)
	info, _ := b.start()
	b.post(info, "/api/task", object{"key": "a", "title": "t", "project": "web"})
	b.post(info, "/api/draft", object{"name": "new", "text": "kept"})
	for _, c := range []struct{ path, body string }{
		{"/api/task", `{"key": "a", "title": " ", "project": "web"}`},
		{"/api/task", `{"title": "x", "project": "web"}`},
		{"/api/task", `{"key": "a", "title": 5, "project": "web"}`},
		{"/api/note", `{"key": "a", "task": 9, "text": "x"}`},
		{"/api/note", `{"key": "a", "task": true, "text": "x"}`},
		{"/api/note", `{"key": "a", "task": 1.0, "text": "x"}`},
		{"/api/state", `{"task": 9, "state": "done"}`},
		{"/api/state", `{"task": 1, "state": "gone"}`},
		{"/api/draft", `{"name": "other", "text": "x"}`},
		{"/api/draft", `{"name": "new"}`},
		{"/api/draft", `[]`},
		{"/api/draft", `null`},
		{"/api/draft", `{`},
		{"/api/draft", "{\"name\": \"new\", \"text\": \"\xff\"}"},
	} {
		if status, text := b.request(info, http.MethodPost, c.path, c.body, nil); status != http.StatusBadRequest {
			t.Errorf("%s %s: %d %s", c.path, c.body, status, text)
		}
	}
	status, _ := b.request(info, http.MethodPost, "/api/nothing", "", nil)
	equal(t, "an unknown address", status, http.StatusNotFound)
	equal(t, "drafts", b.tasks(info).Drafts, map[string]string{"new": "kept"})
	equal(t, "tasks", len(b.tasks(info).Tasks), 1)

	// a body that is announced as too long is refused before it arrives
	conn := b.dial(info)
	_, err := fmt.Fprintf(conn, "POST /api/task HTTP/1.1\r\nHost: 127.0.0.1:%d\r\nOrigin: %s\r\n%s: %s\r\n"+
		"Content-Length: 999999999\r\n\r\n", info.Port, info.url(""), secretHeader, info.Secret)
	b.ok(err)
	answer := make([]byte, 12)
	_, err = io.ReadFull(conn, answer)
	b.ok(err)
	equal(t, "too long a body", string(answer), "HTTP/1.1 400")
}

func (b *sandbox) dial(info serverInfo) net.Conn {
	b.Helper()
	conn, err := new(net.Dialer).DialContext(b.Context(), "tcp", strings.TrimPrefix(info.url(""), "http://"))
	b.ok(err)
	b.Cleanup(func() { _ = conn.Close() })
	b.ok(conn.SetDeadline(time.Now().Add(5 * time.Second)))
	return conn
}

func TestEverythingSurvivesAKilledServer(t *testing.T) {
	b := newSandbox(t)
	info, kill := b.start()
	b.post(info, "/api/task", object{"key": "a", "title": "Kept", "project": "web"})
	b.post(info, "/api/note", object{"key": "n", "task": 1, "text": "a note"})
	b.post(info, "/api/draft", object{"name": "new", "text": "half a ta"})
	b.post(info, "/api/draft", object{"name": "note:1", "text": "half a no"})
	kill()
	again, _ := b.start()
	got := b.tasks(again)
	equal(t, "task and note", []string{got.Tasks[0].Title, got.Tasks[0].Notes[0].Text}, []string{"Kept", "a note"})
	equal(t, "drafts", got.Drafts, map[string]string{"new": "half a ta", "note:1": "half a no"})
	// saving the text ends its draft
	b.post(again, "/api/task", object{"key": "b", "title": "half a task", "project": "web"})
	b.post(again, "/api/note", object{"key": "m", "task": 1, "text": "half a note"})
	equal(t, "drafts", b.tasks(again).Drafts, map[string]string{})
	status, _ := b.request(again, http.MethodGet, "/api/tasks", "", map[string]string{secretHeader: info.Secret})
	equal(t, "the old secret", status, http.StatusUnauthorized)
}

func TestUnchangedTasksAreNotSentAgain(t *testing.T) {
	b := newSandbox(t)
	info, _ := b.start()
	b.post(info, "/api/task", object{"key": "a", "title": "t", "project": "web"})
	mark := b.tasks(info).Mark
	_, text := b.request(info, http.MethodGet, "/api/tasks?have="+mark, "", nil)
	equal(t, "the same tasks", text, `{"mark":"`+mark+`"}`)
	b.post(info, "/api/state", object{"task": 1, "state": "done"})
	if _, text := b.request(info, http.MethodGet, "/api/tasks?have="+mark, "", nil); !strings.Contains(text, `"tasks"`) {
		t.Errorf("a change was not sent: %s", text)
	}
}

func TestRequestsThatMustGetNothing(t *testing.T) {
	b := newSandbox(t)
	info, _ := b.start()
	b.post(info, "/api/task", object{"key": "a", "title": "customer text", "project": "web"})
	const get, post, body = http.MethodGet, http.MethodPost, `{"key": "b", "title": "x", "project": "web"}`
	code := b.post(info, "/api/code", nil).Code
	codeBody := `{"code": "` + code + `"}`
	for _, c := range []struct {
		what, method, path, body, header, value string
		status                                  int
	}{
		{"a foreign host on a read", get, "/api/tasks", "", "Host", "evil.example", 403},
		{"localhost instead of the address", get, "/api/tasks", "", "Host", fmt.Sprintf("localhost:%d", info.Port), 403},
		{"a foreign host on a write", post, "/api/task", body, "Host", fmt.Sprintf("evil.example:%d", info.Port), 403},
		{"a foreign host on the page", get, pagePath, "", "Host", "evil.example", 403},
		{"no origin on a write", post, "/api/task", body, "Origin", "", 403},
		{"a foreign origin on a write", post, "/api/task", body, "Origin", "https://evil.example", 403},
		{"another port's origin", post, "/api/task", body, "Origin", "http://127.0.0.1:1", 403},
		{"a foreign origin with a good code", post, "/api/session", codeBody, "Origin", "https://evil.example", 403},
		{"no secret on a read", get, "/api/tasks", "", secretHeader, "", 401},
		{"no secret on a write", post, "/api/task", body, secretHeader, "", 401},
		{"a wrong secret", get, "/api/tasks", "", secretHeader, strings.Repeat("x", 43), 401},
		{"no secret for a code", post, "/api/code", "", secretHeader, "", 401},
		{"no secret for a stop", post, "/api/stop", "", secretHeader, "", 401},
		{"a made-up code", post, "/api/session", `{"code": "nope"}`, "Accept", "*/*", 401},
		{"no code", post, "/api/session", "{}", "Accept", "*/*", 401},
		{"another method", http.MethodPut, "/api/task", body, "Accept", "*/*", 405},
	} {
		status, text := b.request(info, c.method, c.path, c.body, map[string]string{c.header: c.value})
		if status != c.status || strings.Contains(text, "customer text") || strings.Contains(text, info.Secret) {
			t.Errorf("%s: got %d %s, want %d", c.what, status, text, c.status)
		}
	}
	equal(t, "tasks", len(b.tasks(info).Tasks), 1)

	// the code itself was never spent by the refused request, and it works once
	equal(t, "the secret", b.post(info, "/api/session", object{"code": code}).Secret, info.Secret)
	status, _ := b.request(info, post, "/api/session", codeBody, nil)
	equal(t, "a used code", status, http.StatusUnauthorized)
	// the page holds no data
	status, text := b.request(info, get, pagePath, "", map[string]string{secretHeader: ""})
	if status != http.StatusOK || text != string(page) {
		t.Errorf("the page: %d, %d bytes", status, len(text))
	}
}

func TestAnExpiredCodeIsRefused(t *testing.T) {
	b := newSandbox(t)
	s, err := newServer(t.Context(), b.store(migrations()), "test", 0)
	b.ok(err)
	done := make(chan error)
	go func() { done <- s.serve() }()
	code := b.post(s.info, "/api/code", nil).Code
	status, _ := b.request(s.info, http.MethodPost, "/api/session", `{"code": "`+code+`"}`, nil)
	equal(t, "an expired code", status, http.StatusUnauthorized)
	b.post(s.info, "/api/stop", nil)
	b.ok(<-done)
}

func TestThePagesPolicyLetsOnlyItsScriptRun(t *testing.T) {
	policy := pagePolicy()
	for _, part := range []string{"default-src 'none'", "script-src 'sha256-", "style-src 'unsafe-inline'", "frame-ancestors 'none'"} {
		if !strings.Contains(policy, part) {
			t.Errorf("%s is missing in %s", part, policy)
		}
	}
	if strings.Count(string(page), "<script") != 1 {
		t.Error("the policy covers one script")
	}
}

func TestOnlyTheUserCanReadTheFiles(t *testing.T) {
	b := newSandbox(t)
	old := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(old) })
	info, _ := b.start()
	b.post(info, "/api/task", object{"key": "a", "title": "t", "project": "web"})

	// a reader holds up the server's commit, so its side file can be looked at
	db, err := sql.Open("sqlite3", "file:"+b.db)
	b.ok(err)
	defer func() { _ = db.Close() }()
	reader, err := db.BeginTx(t.Context(), &sql.TxOptions{ReadOnly: true})
	b.ok(err)
	var count int
	b.ok(reader.QueryRowContext(t.Context(), "SELECT count(*) FROM tasks").Scan(&count))
	saved := make(chan int)
	go func() {
		status, _ := b.request(info, http.MethodPost, "/api/state", `{"task": 1, "state": "done"}`, nil)
		saved <- status
	}()
	b.wait("the side file", func() bool {
		_, err := os.Stat(b.db + "-journal")
		return err == nil
	})
	b.wantPrivate()
	b.ok(reader.Rollback())
	equal(t, "the held up write", <-saved, http.StatusOK)
}

func (b *sandbox) wantPrivate() {
	b.Helper()
	files, err := os.ReadDir(b.data)
	b.ok(err)
	for _, file := range files {
		info, err := os.Stat(filepath.Join(b.data, file.Name()))
		b.ok(err)
		if info.Mode().Perm() != privateFile {
			b.Errorf("%s has mode %o", file.Name(), info.Mode().Perm())
		}
	}
}

func TestASecondServerGivesUp(t *testing.T) {
	b := newSandbox(t)
	b.start()
	b.hub.lockWait = 0
	if code, _, err := b.run("serve"); code != 1 || !strings.Contains(err, "busy") {
		t.Errorf("got %d %q", code, err)
	}
}

func TestTheLockSurvivesGarbageCollection(t *testing.T) {
	b := newSandbox(t)
	done := make(chan error)
	go func() { done <- b.hub.serve(t.Context()) }()
	var info serverInfo
	b.wait("the server", func() bool { return readJSON(serverFile, &info) })
	for range 5 {
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	if _, free, err := takeServerLock(0); err != nil || free {
		t.Error("the running server lost its lock", err)
	}
	b.post(info, "/api/stop", nil)
	b.ok(<-done)
	b.wantFree(0)
}

// wantFree fails the test when a server still runs after the wait.
func (b *sandbox) wantFree(wait time.Duration) {
	b.Helper()
	lock, free, err := takeServerLock(wait)
	b.ok(err)
	if !free {
		b.Fatal("the server did not stop")
	}
	b.ok(lock.Close())
}

func TestASilentConnectionDoesNotHoldUpAStop(t *testing.T) {
	b := newSandbox(t)
	info, _ := b.start()
	// browsers open connections ahead of time
	b.dial(info)
	b.post(info, "/api/stop", nil)
	b.wantFree(3 * time.Second)
}
