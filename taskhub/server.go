package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed" // for the page
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// The path marks the rows of this TaskHub in agterm's tree, whatever port they were opened with.
	pagePath     = "/agterm-tasks"
	secretHeader = "X-Tasks-Secret"
	serverFile   = "server.json"
	maxBody      = 8 << 20

	startTimeout = 10 * time.Second
	readTimeout  = 10 * time.Second
	askTimeout   = 3 * time.Second
	stopGrace    = time.Second
	startPoll    = 30 * time.Millisecond
	lockPoll     = 50 * time.Millisecond

	secretBytes = 32
	codeBytes   = 18
)

// listPath is the page's path. Another store has one of its own, so two TaskHubs never take each other's row for a stale one.
func listPath() string {
	data := os.Getenv(dataVariable)
	if data == "" {
		return pagePath
	}
	const enough = 4
	digest := sha256.Sum256([]byte(data))
	return pagePath + "-" + hex.EncodeToString(digest[:enough])
}

//go:embed assets/tasks.html
var page []byte

var inlineScript = regexp.MustCompile(`(?s)<script>(.*?)</script>`)

// pagePolicy lets only the page's own script run, by its hash, so text that became markup could not run one.
func pagePolicy() string {
	digest := sha256.Sum256(inlineScript.FindSubmatch(page)[1])
	// agterm sets its theme colors with an inline style
	return "default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'; " +
		"style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

// --- files

// openPrivate opens a file of the store folder for writing; only the user can read it.
func openPrivate(name string, flags int) (*os.File, error) {
	return os.OpenFile(filepath.Join(dataDir(), name), os.O_CREATE|os.O_WRONLY|flags, privateFile) //nolint:gosec // our own names
}

// writeAtomic replaces a file in one step; the new one is readable by the user only.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func writeJSON(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dataDir(), name), data)
}

// readJSON fills value from a file of the store folder; it returns false when there is no good one.
func readJSON(name string, value any) bool {
	data, err := os.ReadFile(filepath.Join(dataDir(), name)) //nolint:gosec // our own names
	return err == nil && json.Unmarshal(data, value) == nil
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// locked runs do while no other process opens or replaces the row.
func locked(do func() error) error {
	f, err := openPrivate("open.lock", os.O_APPEND)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if err := flock(f, syscall.LOCK_EX); err != nil {
		return err
	}
	return do()
}

// takeServerLock returns the open lock file of the only server; it returns false when another one runs.
// The lock is free again as soon as the file is closed, also by the garbage collector.
func takeServerLock(wait time.Duration) (*os.File, bool, error) {
	f, err := openPrivate("server.lock", os.O_APPEND)
	if err != nil {
		return nil, false, err
	}
	deadline := time.Now().Add(wait)
	for {
		if flock(f, syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			return f, true, nil
		}
		if !time.Now().Before(deadline) {
			return nil, false, f.Close()
		}
		time.Sleep(lockPoll)
	}
}

// --- the server

// serverInfo is how to reach a running server.
type serverInfo struct {
	Secret string `json:"secret"`
	Port   int    `json:"port"`
}

func (i serverInfo) url(path string) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", i.Port, path)
}

type server struct {
	listen  net.Listener
	store   *store
	remote  *remote
	http    *http.Server
	stopped chan struct{}
	codes   map[string]time.Time
	version string
	policy  string
	// binary is the program that a new session runs
	binary   string
	info     serverInfo
	codeLife time.Duration
	stopOnce sync.Once
	mu       sync.Mutex
	// starting is held while a session opens, so the next start sees it
	starting sync.Mutex
	// reviewing is held while a review is looked at or changed
	reviewing sync.Mutex
}

func token(size int) string {
	data := make([]byte, size)
	_, _ = rand.Read(data) // it never returns an error
	return base64.RawURLEncoding.EncodeToString(data)
}

func newServer(ctx context.Context, st *store, version string, codeLife time.Duration) (*server, error) {
	listen, err := new(net.ListenConfig).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	address, ok := listen.Addr().(*net.TCPAddr)
	if !ok {
		return nil, errors.Join(errors.New("the server got no port"), listen.Close())
	}
	s := &server{listen: listen, store: st, version: version, policy: pagePolicy(), codeLife: codeLife,
		info: serverInfo{Port: address.Port, Secret: token(secretBytes)}, stopped: make(chan struct{}), codes: map[string]time.Time{},
		remote: &remote{tunnels: tunnels, frames: map[string]frame{}}}
	// a client that sends half a request must not hold its connection forever.
	// Nothing is logged, because requests carry customer text.
	s.http = &http.Server{Handler: s, ReadTimeout: readTimeout, ErrorLog: log.New(io.Discard, "", 0)}
	// each request comes on its own connection, so a page never waits on one that a replaced server left behind
	s.http.SetKeepAlivesEnabled(false)
	return s, nil
}

// serve answers requests until stop is called and the last answer is out.
func (s *server) serve() error {
	if err := s.http.Serve(s.listen); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-s.stopped
	return nil
}

func (s *server) stop(ctx context.Context) {
	s.stopOnce.Do(func() {
		// a connection that sent nothing yet would hold a plain shutdown for five seconds
		ctx, cancel := context.WithTimeout(ctx, stopGrace)
		defer cancel()
		if s.http.Shutdown(ctx) != nil {
			_ = s.http.Close()
		}
		close(s.stopped)
	})
}

func codeAnswer(code string) any {
	return struct {
		Code string `json:"code"`
	}{code}
}

// newCode returns a code that a page can swap for the secret once.
func (s *server) newCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for code, end := range s.codes {
		if !time.Now().Before(end) {
			delete(s.codes, code)
		}
	}
	code := token(codeBytes)
	s.codes[code] = time.Now().Add(s.codeLife)
	return code
}

func (s *server) useCode(code string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	end, ok := s.codes[code]
	delete(s.codes, code)
	return ok && time.Now().Before(end)
}

// refusal is an answer that gives no data.
type refusal struct {
	text   string
	status int
}

func (r refusal) Error() string { return r.text }

type object map[string]any

// ServeHTTP answers the page, and the commands of this program.
func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	setHeaders(w, s.policy)
	if err := check(r, s.info.url("")); err != nil {
		fail(w, err)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == listPath() {
		send(w, http.StatusOK, "text/html; charset=utf-8", page)
		return
	}
	result, err := s.answer(r)
	if err != nil {
		fail(w, err)
		return
	}
	reply(w, http.StatusOK, result)
}

func setHeaders(w http.ResponseWriter, policy string) {
	head := w.Header()
	head.Set("Cache-Control", "no-store")
	head.Set("Content-Security-Policy", policy)
	head.Set("Referrer-Policy", "no-referrer")
	head.Set("X-Content-Type-Options", "nosniff")
}

// check refuses requests that a foreign web page could have sent. The origin is the address that took the request.
func check(r *http.Request, origin string) error {
	switch {
	// another name for this address means a web page that pointed its own domain here
	case "http://"+r.Host != origin:
		return refusal{"wrong host", http.StatusForbidden}
	case r.Method != http.MethodGet && r.Method != http.MethodPost:
		return refusal{"wrong method", http.StatusMethodNotAllowed}
	// browsers send no Origin on a page's own reads
	case r.Method == http.MethodPost && r.Header.Get("Origin") != origin:
		return refusal{"wrong origin", http.StatusForbidden}
	}
	return nil
}

func (s *server) answer(r *http.Request) (any, error) {
	if r.Method == http.MethodPost && r.URL.Path == "/api/session" {
		var body struct{ Code string }
		if err := readBody(r, &body); err != nil {
			return nil, err
		}
		if !s.useCode(body.Code) {
			return nil, refusal{"the code is used up or expired", http.StatusUnauthorized}
		}
		return object{"secret": s.info.Secret}, nil
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get(secretHeader)), []byte(s.info.Secret)) != 1 {
		return nil, refusal{"wrong secret", http.StatusUnauthorized}
	}
	if r.Method == http.MethodPost {
		return s.write(r)
	}
	return s.read(r)
}

func fail(w http.ResponseWriter, err error) {
	var refused refusal
	var bad badRequestError
	var told userError
	text, status := "The task store can't be used: "+err.Error(), http.StatusInternalServerError
	switch {
	case errors.As(err, &refused):
		text, status = refused.text, refused.status
	case errors.As(err, &bad):
		text, status = bad.Error(), http.StatusBadRequest
	case errors.As(err, &told):
		text, status = told.Error(), http.StatusConflict
	}
	reply(w, status, object{"error": text})
}

func reply(w http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		status, data = http.StatusInternalServerError, []byte(`{"error":"the answer could not be written"}`)
	}
	send(w, status, "application/json", data)
}

func send(w http.ResponseWriter, status int, kind string, data []byte) {
	w.Header().Set("Content-Type", kind)
	w.WriteHeader(status)
	_, _ = w.Write(data) //nolint:errcheck // the page may be gone by now
}

// readBody fills value from the JSON object that a request carries; no body counts as an empty one.
func readBody(r *http.Request, value any) error {
	if r.ContentLength > maxBody {
		return badRequestError("the text is too long")
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return badRequestError("the text did not arrive")
	}
	if len(data) > maxBody {
		return badRequestError("the text is too long")
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return nil
	}
	if data[0] != '{' || !utf8.Valid(data) || json.Unmarshal(data, value) != nil {
		return badRequestError("not a JSON object of the expected form")
	}
	return nil
}

func (s *server) read(r *http.Request) (any, error) {
	switch r.URL.Path {
	case "/api/server":
		return object{"version": s.version}, nil
	case "/api/tasks":
		snap, err := s.store.snapshot(r.Context())
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(snap)
		if err != nil {
			return nil, err
		}
		for project, folder := range snap.Folders {
			snap.Folders[project] = fromHome(folder)
		}
		digest := sha256.Sum256(data)
		mark := hex.EncodeToString(digest[:])
		result := object{"mark": mark}
		if deviceOf(r.Context()) != 0 {
			// agterm gets a new page with a new server, but a device keeps the one that it has
			result["version"], result["theme"] = s.version, themeCSS()
		}
		if !slices.Equal(r.URL.Query()["have"], []string{mark}) {
			result["tasks"], result["drafts"], result["folders"], result["project"] = snap.Tasks, snap.Drafts, snap.Folders, snap.Project
		}
		return result, nil
	case "/api/models":
		found, err := codexModels(r.Context())
		name, effort := codexSettings()
		return object{"models": found, "model": name, "effort": effort}, err
	case "/api/devices":
		return s.panel(r.Context())
	case "/api/suggestions":
		found, err := suggestions(r.Context(), r.URL.Query().Get("project"))
		return object{"folders": found}, err
	}
	return nil, refusal{"no such address", http.StatusNotFound}
}

// change is the body of a write; each address uses some of it.
type change struct {
	Colors                                                theme
	Text                                                  *string
	Key, Title, Project, State, Name, Folder, As, Address string
	Agent, Model, Effort                                  string
	Task, Question, Message, Prompt, Review, Device       int64
	Answer, Typed, On                                     bool
}

// text is "" when none was sent.
func (c *change) text() string {
	if c.Text == nil {
		return ""
	}
	return *c.Text
}

func (s *server) write(r *http.Request) (any, error) {
	var body change
	if err := readBody(r, &body); err != nil {
		return nil, err
	}
	// a page that closes right after its last keystroke must not take the text with it
	ctx := context.WithoutCancel(r.Context())
	switch r.URL.Path {
	case "/api/task":
		var folder string
		if body.Folder != "" {
			var err error
			if folder, err = typedFolder(body.Folder); err != nil {
				return nil, err
			}
		}
		id, err := s.store.addTask(ctx, body.Key, body.Title, body.Project, folder)
		return object{"id": id}, err
	case "/api/note":
		return object{}, s.store.addNote(ctx, body.Key, body.Task, body.text())
	case "/api/state":
		return object{}, s.store.setState(ctx, body.Task, body.State)
	case "/api/draft":
		return object{}, s.store.saveDraft(ctx, body.Name, body.Text)
	case "/api/folder":
		folder, err := typedFolder(body.Folder)
		if err != nil {
			return nil, err
		}
		project, err := s.store.moveTask(ctx, body.Task, folder)
		return object{"project": project}, err
	case "/api/theme":
		return object{}, saveTheme(body.Colors)
	case "/api/code":
		return codeAnswer(s.newCode()), nil
	case "/api/stop":
		// a stop waits for the answers that are under way, and this is one of them
		go s.stop(ctx)
		return object{}, nil
	}
	if r.URL.Path == "/api/review-page" {
		code, err := s.reviewPage(ctx, body.Review)
		return codeAnswer(code), err
	}
	return object{}, s.writeAgent(ctx, r.URL.Path, &body)
}

// writeAgent does what is about the agent of a task.
func (s *server) writeAgent(ctx context.Context, path string, body *change) error {
	switch path {
	case "/api/start":
		return s.startTask(ctx, body.Task, choice{body.Agent, body.Model, body.Effort})
	case "/api/open":
		return s.openTask(ctx, body.Task)
	case "/api/close":
		return s.closeTask(ctx, body.Task)
	case "/api/message":
		return s.writeTo(ctx, draftedMessage{key: body.Key, text: body.text(), task: body.Task, question: body.Question,
			resend: body.Message, answer: body.Answer, typed: body.Typed})
	case "/api/put-away":
		return s.store.putAway(ctx, body.Message, body.As)
	case "/api/prompt":
		return s.store.answerPrompt(ctx, body.Prompt, body.As, body.text())
	case "/api/review":
		return s.openReview(ctx, body.Review)
	case "/api/cancel-review":
		return s.cancelReview(ctx, body.Review)
	case "/api/submit-review":
		return s.submitReview(ctx, body.Review, body.text())
	case "/api/access":
		return s.setAccess(ctx, body.On, body.Address)
	case "/api/pairing":
		s.newPairing()
		return nil
	case "/api/unpair":
		return s.store.dropDevice(ctx, body.Device)
	}
	return refusal{"no such address", http.StatusNotFound}
}

func (h *hub) serve(ctx context.Context) error {
	lock, taken, err := takeServerLock(h.lockWait)
	if err != nil {
		return err
	}
	if !taken {
		return userError("The TaskHub server is busy and does not answer.")
	}
	// this also keeps the file in use, so the garbage collector can't close it and free the lock
	defer func() { _ = lock.Close() }()

	binary, err := h.binary()
	if err != nil {
		return err
	}
	version, err := h.codeVersion(binary)
	if err != nil {
		return err
	}
	st, err := openStore(ctx, filepath.Join(dataDir(), "tasks.db"), migrations())
	if err != nil {
		return err
	}
	defer func() { _ = st.db.Close() }()
	if err := st.freeFirstProject(ctx); err != nil {
		return err
	}
	s, err := newServer(ctx, st, version, h.codeLife)
	if err != nil {
		return err
	}
	s.binary = binary
	if err := writeJSON(serverFile, s.info); err != nil {
		return err
	}
	watching, cancel := context.WithCancel(ctx)
	var watch sync.WaitGroup
	watch.Go(func() { s.watch(watching) })
	watch.Go(func() { s.watchReviews(watching) })
	watch.Go(func() { s.watchAccess(watching) })
	defer watch.Wait()
	defer cancel()
	return s.serve()
}

// --- talking to the server

type answer struct{ Version, Code string }

// askServer returns the server's answer; it returns false when it gives no good one.
func askServer(ctx context.Context, info serverInfo, method, path string) (answer, bool) {
	var got answer
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, info.url(path), http.NoBody)
	if err != nil {
		return got, false
	}
	r.Header.Set(secretHeader, info.Secret)
	r.Header.Set("Origin", info.url(""))
	// the address is always local, so no proxy and no redirect may lead the secret elsewhere
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(r)
	if err != nil {
		return got, false
	}
	defer func() { _ = res.Body.Close() }()
	err = json.NewDecoder(res.Body).Decode(&got)
	return got, err == nil && res.StatusCode == http.StatusOK
}

// runningServer returns how to reach the server that holds the lock; it returns false when none runs.
func runningServer() (serverInfo, bool, error) {
	var info serverInfo
	lock, free, err := takeServerLock(0)
	if err != nil {
		return info, false, err
	}
	if free {
		// nobody holds it, so server.json is from a dead one and its port may be somebody else's
		return info, false, lock.Close()
	}
	known := readJSON(serverFile, &info)
	return info, known, nil
}

// ensureServer returns a server that runs the code of this binary. The caller holds the open lock.
func (h *hub) ensureServer(ctx context.Context) (serverInfo, error) {
	binary, err := h.binary()
	if err != nil {
		return serverInfo{}, err
	}
	old, runs, err := runningServer()
	if err != nil {
		return serverInfo{}, err
	}
	if runs {
		version, err := h.codeVersion(binary)
		if err != nil {
			return serverInfo{}, err
		}
		if got, ok := askServer(ctx, old, http.MethodGet, "/api/server"); ok && got.Version == version {
			return old, nil
		}
		askServer(ctx, old, http.MethodPost, "/api/stop")
	}
	return startServer(ctx, binary, old)
}

// startServer starts the binary as a server that outlives this command; old is the server that it replaces.
func startServer(ctx context.Context, binary string, old serverInfo) (serverInfo, error) {
	var info serverInfo
	logFile, err := openPrivate("server.log", os.O_TRUNC)
	if err != nil {
		return info, err
	}
	defer func() { _ = logFile.Close() }()
	child := exec.CommandContext(context.WithoutCancel(ctx), binary, "serve")
	child.Dir, child.Stderr, child.Env = "/", logFile, serverEnv()
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := child.Start(); err != nil {
		return info, err
	}
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		_ = child.Wait() //nolint:errcheck // server.log says why it ended
	}()

	for deadline := time.Now().Add(startTimeout); time.Now().Before(deadline); {
		if readJSON(serverFile, &info) && info != old {
			if _, ok := askServer(ctx, info, http.MethodGet, "/api/server"); ok {
				return info, nil
			}
		}
		select {
		case <-exited:
			return info, startError()
		case <-time.After(startPoll):
		}
	}
	return info, startError()
}

// serverEnv leaves out the session's variables: a daemon that keeps them would act as that session later.
// Only what leads to the right agterm stays.
func serverEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		if name, _, _ := strings.Cut(entry, "="); name == "AGTERM_SOCKET" || name == "AGTERMCTL" {
			return false
		}
		return strings.HasPrefix(entry, "AGTERM") || strings.HasPrefix(entry, "AGT_") || strings.HasPrefix(entry, "ZMX_")
	})
}

// startError is the last thing the server said before it gave up.
func startError() error {
	const unknown = "The task server did not start."
	data, err := os.ReadFile(filepath.Join(dataDir(), "server.log"))
	if err != nil {
		return userError(unknown)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	return userError(cmp.Or(lines[len(lines)-1], unknown))
}
