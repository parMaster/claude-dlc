package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The made-up VPN address. It is this computer's own, so that a test can listen on it.
const vpn = "127.0.0.1"

// tablet is a server whose list is open for devices, and one paired device.
type tablet struct {
	*sandbox
	server *server
	// there are the addresses in the VPN right now
	there []string
	// local is TaskHub in agterm, and device the paired one; its secret is the key
	local, device serverInfo
}

// newTablet serves the store of the sandbox a second time, in this process.
func newTablet(b *sandbox) *tablet {
	b.Helper()
	d := &tablet{sandbox: b, there: []string{vpn}}
	d.serve()
	b.ok(d.server.setAccess(b.Context(), true, vpn))
	d.device = d.remote("")
	d.device.Secret = d.pair("iPad")
	return d
}

func (d *tablet) serve() {
	d.Helper()
	s, err := newServer(d.Context(), d.store(migrations()), "test", time.Minute)
	d.ok(err)
	s.remote.tunnels = func() ([]string, error) { return d.there, nil }
	done := make(chan error, 1)
	go func() { done <- s.serve() }()
	d.server, d.local = s, s.info
	d.Cleanup(func() {
		s.closeAccess("")
		s.stop(d.Context())
		d.ok(<-done)
	})
}

// remote is the address for devices, with this key.
func (d *tablet) remote(key string) serverInfo {
	d.Helper()
	a, err := d.server.store.access(d.Context())
	d.ok(err)
	return serverInfo{Port: a.Port, Secret: key}
}

func (d *tablet) pair(name string) string {
	d.Helper()
	code := d.server.newPairing().code
	status, text := d.request(d.remote(""), http.MethodPost, "/api/pair", toJSON(d.T, object{"code": code, "name": name}), nil)
	var got struct{ Key string }
	if status != http.StatusOK || json.Unmarshal([]byte(text), &got) != nil || got.Key == "" {
		d.Fatal("not paired:", status, text)
	}
	return got.Key
}

func (d *tablet) status(info serverInfo, method, path string) int {
	d.Helper()
	status, text := d.request(info, method, path, "{}", nil)
	if strings.Contains(text, "customer text") {
		d.Errorf("%s %s gave away a task", method, path)
	}
	return status
}

// open reports whether anything listens at the address for devices.
func (d *tablet) open() bool {
	d.Helper()
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(d.Context(), "tcp4", net.JoinHostPort(vpn, strconv.Itoa(d.device.Port)))
	if err != nil {
		return false
	}
	return conn.Close() == nil
}

// onlyInAgterm are the writes that no device may send.
func onlyInAgterm() []string {
	return []string{"/api/open", "/api/review", "/api/code", "/api/stop", "/api/access", "/api/pairing", "/api/unpair", "/api/theme"}
}

func TestOnlyAPairedDeviceGetsAnything(t *testing.T) {
	d := newTablet(newSandbox(t))
	d.post(d.local, "/api/task", object{"key": "a", "title": "customer text", "project": "web"})
	for _, key := range []string{"", "x", d.local.Secret, hashed(d.device.Secret)} {
		stranger := d.remote(key)
		for _, path := range slices.Concat(onDevices(), onlyInAgterm(), []string{"/api/nothing"}) {
			equal(t, "a write to "+path, d.status(stranger, http.MethodPost, path), http.StatusUnauthorized)
		}
		for _, path := range []string{"/api/tasks", "/api/suggestions", "/api/models", "/api/server", "/api/devices", "/review/x"} {
			equal(t, "a read of "+path, d.status(stranger, http.MethodGet, path), http.StatusUnauthorized)
		}
		// there is nothing to swap for the secret here
		equal(t, "a code", d.status(stranger, http.MethodPost, "/api/session"), http.StatusUnauthorized)
		equal(t, "the page", d.status(stranger, http.MethodGet, pagePath), http.StatusOK)
	}
	for _, path := range onlyInAgterm() {
		equal(t, "a paired write to "+path, d.status(d.device, http.MethodPost, path), http.StatusForbidden)
	}
	equal(t, "a paired read", d.status(d.device, http.MethodGet, "/api/devices"), http.StatusForbidden)
	if got := d.status(d.device, http.MethodGet, "/api/models"); got == http.StatusForbidden || got == http.StatusUnauthorized {
		t.Error("a device can't read the models of Codex:", got)
	}
	equal(t, "tasks on the device", len(d.tasks(d.device).Tasks), 1)

	inAgterm := d.local
	inAgterm.Secret = d.device.Secret
	equal(t, "a device key in agterm", d.status(inAgterm, http.MethodGet, "/api/tasks"), http.StatusUnauthorized)
}

func TestEachAddressTakesOnlyItself(t *testing.T) {
	d := newTablet(newSandbox(t))
	for _, c := range []struct{ to, other serverInfo }{{d.local, d.device}, {d.device, d.local}} {
		for name, value := range map[string]string{"Host": strings.TrimPrefix(c.other.url(""), "http://"), "Origin": c.other.url("")} {
			status, _ := d.request(c.to, http.MethodPost, "/api/draft", `{"name": "new", "text": "x"}`, map[string]string{name: value})
			equal(t, name, status, http.StatusForbidden)
		}
		status, _ := d.request(c.to, http.MethodPost, "/api/draft", `{"name": "new", "text": "x"}`, map[string]string{"Origin": ""})
		equal(t, "no origin", status, http.StatusForbidden)
	}
}

func TestAPairingCodeWorksOnce(t *testing.T) {
	d := newTablet(newSandbox(t))
	s := d.server
	code := s.newPairing().code
	equal(t, "typed by hand", s.usePairing(" "+strings.ToLower(code[:4])+"-"+code[4:]), true)
	equal(t, "used", s.usePairing(code), false)
	equal(t, "none", s.usePairing(""), false)

	old := s.newPairing().code
	code = s.newPairing().code
	equal(t, "replaced", s.usePairing(old), false)
	for range pairingTries - 2 {
		s.usePairing("nope")
	}
	equal(t, "the last try", s.usePairing(code), true)

	code = s.newPairing().code
	for range pairingTries {
		s.usePairing("nope")
	}
	equal(t, "after too many tries", s.usePairing(code), false)

	code = s.newPairing().code
	s.remote.pairing.ends = time.Now()
	equal(t, "expired", s.usePairing(code), false)
}

func TestADeviceStaysPairedUntilItIsRemoved(t *testing.T) {
	d := newTablet(newSandbox(t))
	if data := d.read(d.db); strings.Contains(data, d.device.Secret) || !strings.Contains(data, hashed(d.device.Secret)) {
		t.Error("the store must hold the hash of the key, and not the key")
	}
	other := d.remote(d.pair("Other"))

	d.server.closeAccess("")
	d.serve()
	d.ok(d.server.updateAccess(t.Context()))
	equal(t, "the address after a restart", d.remote("").Port, d.device.Port)
	equal(t, "the device after a restart", d.status(d.device, http.MethodGet, "/api/tasks"), http.StatusOK)

	d.post(d.device, "/api/draft", object{"name": "new", "text": "half"})
	d.post(d.local, "/api/unpair", object{"device": 1})
	equal(t, "the removed one", d.status(d.device, http.MethodGet, "/api/tasks"), http.StatusUnauthorized)
	equal(t, "the other one", d.status(other, http.MethodGet, "/api/tasks"), http.StatusOK)
	_, text := d.request(d.local, http.MethodGet, "/api/devices", "", nil)
	if strings.Contains(text, "iPad") || !strings.Contains(text, "Other") || strings.Contains(text, other.Secret) {
		t.Error("the panel shows", text)
	}
}

func TestTheListIsOpenOnlyInAConnectedVPN(t *testing.T) {
	b := newSandbox(t)
	d := &tablet{sandbox: b}
	d.serve()
	look := func() { d.ok(d.server.updateAccess(t.Context())) }
	look()
	equal(t, "off by default", d.server.remote.at, "")
	if err := d.server.setAccess(t.Context(), true, vpn); !errors.As(err, new(userError)) {
		t.Error("an address outside of a VPN was taken:", err)
	}

	d.there = []string{vpn}
	d.ok(d.server.setAccess(t.Context(), true, vpn))
	d.device = d.remote("")
	equal(t, "switched on", d.open(), true)
	d.there = nil
	look()
	equal(t, "without the VPN", []any{d.open(), d.server.remote.status}, []any{false, "The VPN is not connected."})
	d.there = []string{"192.0.2.7", vpn}
	look()
	equal(t, "with the VPN again", []any{d.open(), d.remote("").Port}, []any{true, d.device.Port})
	d.ok(d.server.setAccess(t.Context(), false, ""))
	equal(t, "switched off", d.open(), false)

	taken, err := new(net.ListenConfig).Listen(t.Context(), "tcp4", net.JoinHostPort(vpn, strconv.Itoa(d.device.Port)))
	b.ok(err)
	d.ok(d.server.setAccess(t.Context(), true, vpn))
	equal(t, "a taken port", []any{d.server.remote.at, strings.Contains(d.server.remote.status, "can't be used")}, []any{"", true})
	b.ok(taken.Close())
	look()
	equal(t, "a free port again", d.server.remote.at != "", true)
}

func TestOnlyTunnelsCount(t *testing.T) {
	found, err := tunnels()
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(found, vpn) {
		t.Error("the computer's own address is no VPN")
	}
}

func TestHalfWrittenTextStaysOnItsDevice(t *testing.T) {
	d := newTablet(newSandbox(t))
	other := d.remote(d.pair("Other"))
	for text, on := range map[string]serverInfo{"in agterm": d.local, "on the iPad": d.device} {
		d.post(on, "/api/draft", object{"name": "new", "text": text})
	}
	equal(t, "the other device", len(d.tasks(other).Drafts), 0)
	d.post(d.device, "/api/task", object{"key": "a", "title": "on the iPad", "project": "web"})
	equal(t, "the iPad", len(d.tasks(d.device).Drafts), 0)
	equal(t, "agterm", d.tasks(d.local).Drafts["new"], "in agterm")

	d.post(d.device, "/api/draft", object{"name": "note:1", "text": "half"})
	d.post(d.local, "/api/note", object{"key": "n", "task": 1, "text": "done"})
	equal(t, "a note in agterm", d.tasks(d.device).Drafts["note:1"], "half")
}

func TestAStoreOfVersion5KeepsItsDrafts(t *testing.T) {
	b := newSandbox(t)
	b.addOld(5)
	b.sql("INSERT INTO drafts (name, text) VALUES ('note:1', 'half')")
	equal(t, "drafts", b.snapshot(b.store(migrations())).Drafts, map[string]string{"note:1": "half"})
}

// frame loads the page of the first review as the device does.
func (d *tablet) frame() (page string, header http.Header) {
	d.Helper()
	code := d.post(d.device, "/api/review-page", object{"review": 1}).Code
	r, err := http.NewRequestWithContext(d.Context(), http.MethodGet, d.device.url(framePath+code), http.NoBody)
	d.ok(err)
	res, err := http.DefaultClient.Do(r)
	d.ok(err)
	defer func() { _ = res.Body.Close() }()
	data := make([]byte, maxBody)
	n, _ := res.Body.Read(data) //nolint:errcheck // the page is short
	if res.StatusCode != http.StatusOK {
		d.Fatal(res.StatusCode, string(data[:n]))
	}
	equal(d.T, "the same code again", d.status(d.device, http.MethodGet, framePath+code), http.StatusUnauthorized)
	return string(data[:n]), res.Header
}

// newTabletReview is a paired device, and an agent that waits for a review of a real file.
func newTabletReview(t *testing.T) (*reviewBox, *tablet) {
	t.Helper()
	b := newReview(t)
	file := filepath.Join(b.dir, "page.html")
	b.write(file, "<!doctype html>\n<html><head><title>x</title></head><body>the plan</body></html>")
	app := b.state()
	for _, s := range app.Windows[0].Sessions {
		if s["id"] == b.session {
			s["htmlOverlays"] = []overlay{{ID: b.page, File: file, Pane: "right"}}
		}
	}
	b.app(&app)
	b.sql("UPDATE reviews SET file = '" + file + "'")
	return b, newTablet(b.sandbox)
}

func TestAReviewFromADeviceReachesTheSession(t *testing.T) {
	b, d := newTabletReview(t)
	page, header := d.frame()
	policy := header.Get("Content-Security-Policy")
	reaches := func(what string) bool { return strings.Contains(policy, what) }
	if !strings.HasPrefix(policy, "sandbox allow-scripts;") || reaches("allow-same-origin") || reaches("connect-src") {
		t.Error("the frame could reach TaskHub:", policy)
	}
	if !strings.Contains(page, "the plan") || strings.Index(page, "window.agterm") > strings.Index(page, "<title>") {
		t.Error("the stand-in must come first:", page)
	}
	if strings.Contains(page, d.device.Secret) || strings.Contains(page, d.local.Secret) {
		t.Error("the page holds a key")
	}

	d.post(d.device, "/api/draft", object{"name": "review:1", "text": `{"webrev:1": "</script>"}`})
	if page, _ = d.frame(); !strings.Contains(page, `{"webrev:1":"\u003c/script\u003e"}`) {
		t.Error("the saved notes are missing or could end the script:", page)
	}

	// from here on only
	b.calls("")
	d.post(d.device, "/api/submit-review", object{"review": 1, "text": nasty + "\n\n"})
	b.wantOver()
	equal(t, "what webrev.py reads", b.state().Pages[b.page], outcome{State: pageSubmitted, Value: nasty + "\n\n"})
	equal(t, "what agterm selected", len(b.selects()), 0)
	equal(t, "notes and drafts", []int{len(b.task().Notes), len(d.tasks(d.device).Drafts)}, []int{0, 0})
	status, _ := d.request(d.device, http.MethodPost, "/api/review-page", `{"review": 1}`, nil)
	equal(t, "a review that is over", status, http.StatusConflict)
}

func TestUnfinishedNotesOfAReviewAreKept(t *testing.T) {
	b, d := newTabletReview(t)
	saved := toJSON(t, map[string]string{"webrev:1": `[["3-4", "too long"]]`,
		"webrev:1:answers": `[["A1", {"picks": ["yes"], "text": "but later"}]]`})
	d.post(d.device, "/api/draft", object{"name": "review:1", "text": saved})
	b.ctl("session", "overlay", "submit", "--value", "", "--target", b.session, "--pane", "right")
	b.wantOver()
	notes := b.task().Notes
	if len(notes) != 1 || !strings.HasSuffix(notes[0].Text, "3-4: too long\nA1: yes\nbut later") {
		t.Errorf("notes: %s", toJSON(t, notes))
	}
}

// colors is a whole theme with this background and foreground.
func colors(background, foreground string) theme {
	t := theme{}
	for _, name := range themeNames() {
		t[name] = "#777777"
	}
	t["background"], t["foreground"] = background, foreground
	return t
}

func TestADeviceGetsTheColorsOfAgterm(t *testing.T) {
	_, d := newTabletReview(t)
	const known = "--agterm-background: #"
	look := func() []string {
		_, list := d.request(d.remote(""), http.MethodGet, pagePath, "", nil)
		_, poll := d.request(d.device, http.MethodGet, "/api/tasks", "", nil)
		review, _ := d.frame()
		return []string{list, poll, review}
	}
	for i, text := range look() {
		if strings.Contains(text, known) {
			t.Error("colors from nowhere on page", i)
		}
	}
	for scheme, sent := range map[string]theme{"dark": colors("#25292E", "#DBDBDB"), "light": colors("#fafafa", "#333333")} {
		d.post(d.local, "/api/theme", object{"colors": sent})
		want := "html:root { color-scheme: " + scheme + "; --agterm-background: " + sent["background"] + "; --agterm-foreground: " +
			sent["foreground"] + "; --agterm-color-0: #777777;"
		for i, text := range look() {
			if !strings.Contains(text, want) {
				t.Errorf("no %s colors on page %d", scheme, i)
			}
		}
	}

	_, inAgterm := d.request(d.local, http.MethodGet, pagePath, "", nil)
	if strings.Contains(inAgterm, known) {
		t.Error("in agterm the page must take the colors from agterm")
	}
}

func TestOnlyAWholeThemeIsTaken(t *testing.T) {
	d := newTablet(newSandbox(t))
	missing := colors("#000000", "#ffffff")
	delete(missing, "color-15")
	for name, sent := range map[string]any{"none": nil, "not whole": missing, "no color": colors("red", "#ffffff"),
		"css": colors("#000000;} body { display: none", "#ffffff"), "markup": colors("</style><script>", "#ffffff")} {
		status, _ := d.request(d.local, http.MethodPost, "/api/theme", toJSON(t, object{"colors": sent}), nil)
		equal(t, name, status, http.StatusBadRequest)
	}
	d.write(filepath.Join(d.data, themeFile), `{"background": "</style>"}`)
	equal(t, "a broken file", themeCSS(), "")
}

func TestAnotherFileIsNotSentAsAReview(t *testing.T) {
	b, d := newTabletReview(t)
	b.sql("UPDATE reviews SET file = '/etc/hosts'")
	status, text := d.request(d.device, http.MethodPost, "/api/review-page", `{"review": 1}`, nil)
	equal(t, "status", status, http.StatusConflict)
	if strings.Contains(text, "code\":") {
		t.Error(text)
	}
}
