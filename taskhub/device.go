package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pairingLetters = 8
	pairingLife    = 5 * time.Minute
	pairingTries   = 5
	maxDeviceName  = 40

	// The VPN comes and goes, so the addresses are looked at this often.
	accessPause = 3 * time.Second
	// A device that is in use is noted as seen this often.
	seenPause = time.Minute

	// The page has an empty style here, for the colors of agterm.
	themeTag = `<style id="theme">`

	framePath = "/review/"
	frameLife = 30 * time.Second

	// The document in a review is untrusted: its page runs without an origin, so it reaches neither the key nor the server.
	framePolicy = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; " +
		"img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

	errWrongCode = userError("This code is wrong or no longer valid. Get a new one on the Mac.")
)

// standIn plays the part of agterm for a review in a frame. It hands every call and every saved note to TaskHub around it.
// The page of the review finds the notes in its storage, which a frame without an origin doesn't have.
const standIn = `<script>
(() => {
  const kept = new Map(Object.entries(__SAVED__)), waiting = new Map();
  const tell = (data) => parent.postMessage(data, '*');
  const save = () => tell({saved: kept.size ? JSON.stringify(Object.fromEntries(kept)) : ''});
  Object.defineProperty(window, 'localStorage', {value: {
    getItem: (k) => kept.has(k) ? kept.get(k) : null,
    setItem: (k, v) => { kept.set(k, String(v)); save(); },
    removeItem: (k) => { if (kept.delete(k)) save(); },
  }});
  let last = 0;
  window.agterm = {request: (call, body) => new Promise((done, failed) => {
    waiting.set(++last, {done, failed});
    tell({id: last, call, value: body && body.args ? body.args.value : undefined});
  })};
  addEventListener('message', (e) => {
    const was = e.source === parent && e.data ? waiting.get(e.data.id) : null;
    if (!was) return;
    waiting.delete(e.data.id);
    if (e.data.error) was.failed(new Error(e.data.error)); else was.done();
  });
})();
</script>`

// device is a tablet that was paired with this TaskHub.
type device struct {
	Name    string  `json:"name"`
	ID      int64   `json:"id"`
	Created float64 `json:"created"`
	Seen    float64 `json:"seen"`
}

// access says where TaskHub opens for devices. The port is 0 until TaskHub was opened there once.
type access struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	On      bool   `json:"on"`
}

// pairing is the one code that a new device can use.
type pairing struct {
	ends  time.Time
	code  string
	wrong int
}

// frame is a review page that a device may load once.
type frame struct {
	ends   time.Time
	review *review
	device int64
}

// remote is the part of the server that devices reach.
type remote struct {
	http *http.Server
	// tunnels returns the addresses of this computer in a VPN
	tunnels func() ([]string, error)
	frames  map[string]frame
	// at is the address that is open, and status says why none is
	at, status string
	pairing    pairing
	// mu guards the fields above, and opening is held while the address changes
	mu, opening sync.Mutex
}

type deviceKey struct{}

// withDevice notes which device a request came from. TaskHub in agterm is number 0.
func withDevice(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, deviceKey{}, id)
}

func deviceOf(ctx context.Context) int64 {
	if id, ok := ctx.Value(deviceKey{}).(int64); ok {
		return id
	}
	return 0
}

func hashed(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

// --- the store

func (s *store) access(ctx context.Context) (access, error) {
	var a access
	err := s.db.QueryRowContext(ctx, "SELECT address, port, enabled FROM access").Scan(&a.Address, &a.Port, &a.On)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return a, err
}

func (s *store) saveAccess(ctx context.Context, a access) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO access (id, address, port, enabled) VALUES (1, ?, ?, ?)",
			a.Address, a.Port, a.On)
		return err
	})
}

func (s *store) devices(ctx context.Context) ([]device, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, created, seen FROM devices ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	all := []device{}
	for rows.Next() {
		var d device
		if err := rows.Scan(&d.ID, &d.Name, &d.Created, &d.Seen); err != nil {
			return nil, err
		}
		all = append(all, d)
	}
	return all, rows.Err()
}

// addDevice returns the key of a new device. Only its hash is kept.
func (s *store) addDevice(ctx context.Context, name string) (string, error) {
	key := token(secretBytes)
	return key, s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO devices (name, key_hash, created, seen) VALUES (?, ?, ?, ?)",
			name, hashed(key), now(), now())
		return err
	})
}

// dropDevice removes a device with its half-written text.
func (s *store) dropDevice(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM drafts WHERE device = ? AND device != 0", id)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM devices WHERE id = ?", id)
		return err
	})
}

// deviceWith returns the number of the device that has this key, or 0.
func (s *store) deviceWith(ctx context.Context, key string) (int64, error) {
	var id int64
	var seen float64
	err := s.db.QueryRowContext(ctx, "SELECT id, seen FROM devices WHERE key_hash = ?", hashed(key)).Scan(&id, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil || now()-seen < seenPause.Seconds() {
		return id, err
	}
	return id, s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE devices SET seen = ? WHERE id = ?", now(), id)
		return err
	})
}

// forgetDraft deletes half-written text of the device that sent it. Another device may be writing under the same name.
func forgetDraft(ctx context.Context, tx *sql.Tx, name string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM drafts WHERE name = ? AND device = ?", name, deviceOf(ctx))
	return err
}

// --- the address for devices

// tunnels returns the IPv4 addresses of this computer in a VPN. An address of the local network is none of them.
func tunnels() ([]string, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	found := []string{}
	for _, i := range all {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagPointToPoint == 0 {
			continue
		}
		// an interface that just went away has no addresses
		addresses, _ := i.Addrs() //nolint:errcheck // see above
		for _, a := range addresses {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
				found = append(found, n.IP.String())
			}
		}
	}
	return found, nil
}

// watchAccess opens and closes the address for devices as the VPN comes and goes, until ctx is done.
func (s *server) watchAccess(ctx context.Context) {
	defer s.closeAccess("")
	for {
		if err := s.updateAccess(ctx); err != nil && ctx.Err() == nil {
			s.closeAccess("TaskHub could not be opened for devices: " + err.Error())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(accessPause):
		}
	}
}

func (s *server) closeAccess(status string) {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	if s.remote.http != nil {
		_ = s.remote.http.Close()
	}
	s.remote.http, s.remote.at, s.remote.status = nil, "", status
}

// updateAccess listens where the store says, and only while that address belongs to a VPN tunnel.
func (s *server) updateAccess(ctx context.Context) error {
	s.remote.opening.Lock()
	defer s.remote.opening.Unlock()
	a, err := s.store.access(ctx)
	if err != nil {
		return err
	}
	if !a.On {
		s.closeAccess("")
		return nil
	}
	there, err := s.remote.tunnels()
	if err != nil {
		return err
	}
	if !slices.Contains(there, a.Address) {
		s.closeAccess("The VPN is not connected.")
		return nil
	}
	s.remote.mu.Lock()
	same := a.Port != 0 && s.remote.at == net.JoinHostPort(a.Address, strconv.Itoa(a.Port))
	s.remote.mu.Unlock()
	if same {
		return nil
	}
	s.closeAccess("")
	listen, err := new(net.ListenConfig).Listen(ctx, "tcp4", net.JoinHostPort(a.Address, strconv.Itoa(a.Port)))
	if err != nil {
		// a server that was just replaced may still hold the port, and the next look tries again
		s.closeAccess("The port " + strconv.Itoa(a.Port) + " can't be used. Another program may have it.")
		return nil
	}
	if a.Port == 0 {
		// the port is kept, so a bookmark on the device goes on working
		address, ok := listen.Addr().(*net.TCPAddr)
		if !ok {
			return errors.Join(errors.New("the server got no port"), listen.Close())
		}
		a.Port = address.Port
		if err := s.store.saveAccess(ctx, a); err != nil {
			return errors.Join(err, listen.Close())
		}
	}
	at := net.JoinHostPort(a.Address, strconv.Itoa(a.Port))
	opened := &http.Server{Handler: s.forDevices("http://" + at), ReadTimeout: readTimeout, ErrorLog: log.New(io.Discard, "", 0)}
	opened.SetKeepAlivesEnabled(false)
	s.remote.mu.Lock()
	s.remote.http, s.remote.at, s.remote.status = opened, at, ""
	s.remote.mu.Unlock()
	go func() { _ = opened.Serve(listen) }() //nolint:errcheck // it ends when the address is closed
	return nil
}

// --- what a device can do

// onDevices are the writes that a device may send. Everything else belongs to TaskHub in agterm.
func onDevices() []string {
	return []string{"/api/task", "/api/note", "/api/state", "/api/draft", "/api/folder", "/api/start", "/api/close", "/api/message",
		"/api/put-away", "/api/prompt", "/api/cancel-review", "/api/review-page", "/api/submit-review"}
}

// forDevices answers at the address for devices. The secret of the server is worth nothing there.
func (s *server) forDevices(origin string) http.Handler {
	policy := s.policy + "; frame-src 'self'"
	own := bytes.Replace(page, []byte("<html "), []byte("<html data-device "), 1)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setHeaders(w, policy)
		if err := check(r, origin); err != nil {
			fail(w, err)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/" {
			http.Redirect(w, r, listPath(), http.StatusFound)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == listPath() {
			send(w, http.StatusOK, "text/html; charset=utf-8", bytes.Replace(own, []byte(themeTag), []byte(themeTag+themeCSS()), 1))
			return
		}
		if code, isFrame := strings.CutPrefix(r.URL.Path, framePath); isFrame && r.Method == http.MethodGet {
			s.sendFrame(w, r, code)
			return
		}
		result, err := s.answerDevice(r)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, http.StatusOK, result)
	})
}

func (s *server) answerDevice(r *http.Request) (any, error) {
	if r.Method == http.MethodPost && r.URL.Path == "/api/pair" {
		var body struct{ Code, Name string }
		if err := readBody(r, &body); err != nil {
			return nil, err
		}
		if !s.usePairing(body.Code) {
			return nil, errWrongCode
		}
		name := []rune(strings.TrimSpace(visible(body.Name)))
		if len(name) == 0 {
			name = []rune("Device")
		}
		key, err := s.store.addDevice(context.WithoutCancel(r.Context()), string(name[:min(len(name), maxDeviceName)]))
		return struct {
			Key string `json:"key"`
		}{key}, err
	}
	id, err := s.store.deviceWith(r.Context(), r.Header.Get(secretHeader))
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, refusal{"this device is not paired", http.StatusUnauthorized}
	}
	r = r.WithContext(withDevice(r.Context(), id))
	if r.Method == http.MethodPost {
		if !slices.Contains(onDevices(), r.URL.Path) {
			return nil, refusal{"not from a device", http.StatusForbidden}
		}
		return s.write(r)
	}
	if !slices.Contains([]string{"/api/tasks", "/api/suggestions", "/api/models"}, r.URL.Path) {
		return nil, refusal{"not from a device", http.StatusForbidden}
	}
	return s.read(r)
}

// --- pairing, and the panel in agterm

// newPairing returns a code for one new device. It replaces the one before.
func (s *server) newPairing() pairing {
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	s.remote.pairing = pairing{code: rand.Text()[:pairingLetters], ends: time.Now().Add(pairingLife)}
	return s.remote.pairing
}

// usePairing reports whether the code is the one that is valid now, and spends it.
func (s *server) usePairing(typed string) bool {
	typed = strings.Map(func(r rune) rune {
		switch {
		case r == '0':
			return 'O'
		case r == '1':
			return 'I'
		case (r >= 'A' && r <= 'Z') || (r >= '2' && r <= '9'):
			return r
		}
		return -1
	}, strings.ToUpper(typed))
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	p := &s.remote.pairing
	if p.code == "" || !time.Now().Before(p.ends) {
		return false
	}
	good := subtle.ConstantTimeCompare([]byte(typed), []byte(p.code)) == 1
	p.wrong++
	if good || p.wrong >= pairingTries {
		*p = pairing{}
	}
	return good
}

// panel is what TaskHub in agterm shows about devices.
type panel struct {
	// URL is empty while TaskHub is closed for devices, and Status says why if it should be open
	URL    string `json:"url"`
	Status string `json:"status"`
	// Code is the one that can be typed now, or empty
	Code    string   `json:"code"`
	Devices []device `json:"devices"`
	// Addresses are the ones in a VPN right now
	Addresses []string `json:"addresses"`
	access
	Ends int64 `json:"ends"`
}

func (s *server) panel(ctx context.Context) (*panel, error) {
	a, err := s.store.access(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.store.devices(ctx)
	if err != nil {
		return nil, err
	}
	there, err := s.remote.tunnels()
	if err != nil {
		return nil, err
	}
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	got := &panel{access: a, Addresses: there, Devices: all, Status: s.remote.status}
	if s.remote.at != "" {
		got.URL = "http://" + s.remote.at + "/"
	}
	if p := s.remote.pairing; p.code != "" && time.Now().Before(p.ends) {
		const half = pairingLetters / 2
		got.Code, got.Ends = p.code[:half]+"-"+p.code[half:], p.ends.Unix()
	}
	return got, nil
}

// setAccess opens TaskHub for devices at an address of a VPN, or closes it.
func (s *server) setAccess(ctx context.Context, on bool, address string) error {
	a, err := s.store.access(ctx)
	if err != nil {
		return err
	}
	if on {
		there, err := s.remote.tunnels()
		if err != nil {
			return err
		}
		if !slices.Contains(there, address) {
			return userError("This is no address of a connected VPN.")
		}
		a.Address = address
	}
	a.On = on
	return errors.Join(s.store.saveAccess(ctx, a), s.updateAccess(ctx))
}

// --- a review on a device

// reviewPage returns a code with which a frame can load the page of a review once.
func (s *server) reviewPage(ctx context.Context, id int64) (string, error) {
	s.reviewing.Lock()
	defer s.reviewing.Unlock()
	r, err := s.pendingReview(ctx, id)
	if err != nil {
		return "", err
	}
	shown, _, err := pageInSession(ctx, r)
	if err != nil {
		return "", err
	}
	// the path came from a command in the agent's session, so agterm has to confirm it
	if !samePath(shown.File, r.file) {
		return "", errReviewOver
	}
	s.remote.mu.Lock()
	defer s.remote.mu.Unlock()
	for code, f := range s.remote.frames {
		if !time.Now().Before(f.ends) {
			delete(s.remote.frames, code)
		}
	}
	code := token(codeBytes)
	s.remote.frames[code] = frame{review: r, device: deviceOf(ctx), ends: time.Now().Add(frameLife)}
	return code, nil
}

func (s *server) sendFrame(w http.ResponseWriter, r *http.Request, code string) {
	s.remote.mu.Lock()
	f, ok := s.remote.frames[code]
	delete(s.remote.frames, code)
	s.remote.mu.Unlock()
	if !ok || !time.Now().Before(f.ends) {
		fail(w, refusal{"the code is used up or expired", http.StatusUnauthorized})
		return
	}
	text, err := os.ReadFile(f.review.file)
	if err != nil {
		fail(w, errReviewOver)
		return
	}
	saved, err := s.store.draft(withDevice(r.Context(), f.device), f.review.draft())
	if err != nil {
		fail(w, err)
		return
	}
	notes := map[string]string{}
	if saved != "" && json.Unmarshal([]byte(saved), &notes) != nil {
		notes = map[string]string{}
	}
	// Marshal escapes "<", so a note can't end the script
	data, err := json.Marshal(notes)
	if err != nil {
		fail(w, err)
		return
	}
	script := "<head>" + themeTag + themeCSS() + "</style>" + strings.Replace(standIn, "__SAVED__", string(data), 1)
	w.Header().Set("Content-Security-Policy", framePolicy)
	send(w, http.StatusOK, "text/html; charset=utf-8", bytes.Replace(text, []byte("<head>"), []byte(script), 1))
}

// submitReview hands an answer from a device to the page in the session, where webrev.py waits for it.
func (s *server) submitReview(ctx context.Context, id int64, value string) error {
	s.reviewing.Lock()
	defer s.reviewing.Unlock()
	r, err := s.pendingReview(ctx, id)
	if err != nil {
		return err
	}
	if err := onPage(ctx, r, "submit", "--value", value); err != nil {
		return err
	}
	return errors.Join(s.store.saveDraft(ctx, r.draft(), new(string)), s.endReview(ctx, r, ""))
}

// unfinished is what a user wrote in a review that ended without it. The saved form belongs to the page of webrev.py:
// lists of [line, text] and of [card, {picks, text}].
func unfinished(saved string) string {
	var parts map[string]string
	if json.Unmarshal([]byte(saved), &parts) != nil {
		return ""
	}
	var texts []string
	for _, part := range parts {
		var entries [][2]json.RawMessage
		if json.Unmarshal([]byte(part), &entries) != nil {
			continue
		}
		for _, entry := range entries {
			var where, text string
			var card struct {
				Text  string
				Picks []string
			}
			if json.Unmarshal(entry[1], &text) != nil && json.Unmarshal(entry[1], &card) == nil {
				text = strings.TrimSpace(strings.Join(card.Picks, ", ") + "\n" + card.Text)
			}
			if json.Unmarshal(entry[0], &where) == nil && text != "" {
				texts = append(texts, where+": "+text)
			}
		}
	}
	slices.Sort(texts)
	return strings.Join(texts, "\n")
}
