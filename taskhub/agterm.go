package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// The page sets its title, the only thing it can tell `open`.
	titleUnsaved = "TaskHub (unsaved)"
	titleOffline = "TaskHub (not connected)"
	// A row that was opened before an update may still show a page that calls itself by an older name.
	endUnsaved = " (unsaved)"
	endOffline = " (not connected)"

	originFile     = "origin.json"
	agtermTimeout  = 15 * time.Second
	selectionSlack = 2 * time.Second
)

// rowPage matches the address of this TaskHub's page on any port.
func rowPage() *regexp.Regexp {
	return regexp.MustCompile(`^http://127\.0\.0\.1:\d+` + listPath() + `(#|$)`)
}

// result is what a finished agtermctl left behind.
type result struct {
	stdout, stderr string
	code           int
}

// said is what the command told the user, if anything.
func (r result) said() string { return strings.TrimSpace(cmp.Or(r.stderr, r.stdout)) }

// runAgtermctl runs the agterm CLI on the given socket; it never reads AGTERM_SOCKET by itself.
// It returns false when there is no such program or it did not finish.
func runAgtermctl(ctx context.Context, socket string, args ...string) (result, bool) {
	if socket != "" {
		args = append(args, "--socket", socket)
	}
	ctx, cancel := context.WithTimeout(ctx, agtermTimeout)
	defer cancel()
	var stdout, stderr strings.Builder
	cmd := exec.CommandContext(ctx, cmp.Or(os.Getenv("AGTERMCTL"), "agtermctl"), args...) //nolint:gosec // the user's own agterm
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &stdout, &stderr, time.Second
	err := cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || (err != nil && !errors.As(err, &exit)) {
		return result{}, false
	}
	return result{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}, true
}

// agterm runs one agtermctl command and returns its output.
func agterm(ctx context.Context, args ...string) (string, error) {
	res, ok := runAgtermctl(ctx, os.Getenv("AGTERM_SOCKET"), args...)
	if !ok {
		return "", userError("agtermctl was not found or did not answer.")
	}
	if res.code != 0 {
		return "", userError(cmp.Or(res.said(), "agtermctl "+args[0]+" failed"))
	}
	return res.stdout, nil
}

// agtermJSON runs one agtermctl command and fills value from the result it prints.
func agtermJSON(ctx context.Context, value any, args ...string) error {
	out, err := agterm(ctx, args...)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(out), &struct{ Result any }{value})
}

type overlay struct {
	Page  string `json:"page"`
	Title string `json:"title"`
	State string `json:"state"`
	ID    string `json:"id"`
	// File is set when the page shows one
	File string `json:"file"`
	// Pane is empty for a page over the whole session
	Pane string `json:"pane"`
}

type session struct {
	RemoteHost any `json:"remoteHost"`
	window     string
	ID         string `json:"id"`
	Content    string `json:"content"`
	Parent     string `json:"parent"`
	Cwd        string `json:"cwd"`
	// HTMLOverlays starts with the page of a page row
	HTMLOverlays   []overlay `json:"htmlOverlays"`
	LastSelectedAt float64   `json:"lastSelectedAt"`
	Active         bool      `json:"active"`
}

// sessions returns every session of every open window.
func sessions(ctx context.Context) ([]*session, error) {
	var list struct {
		Windows []struct {
			ID   string
			Open bool
		}
	}
	if err := agtermJSON(ctx, &list, "window", "list", "--json"); err != nil {
		return nil, err
	}
	var found []*session
	for _, window := range list.Windows {
		if !window.Open {
			continue
		}
		var got struct {
			Tree struct {
				Workspaces []struct{ Sessions []*session }
			}
		}
		// without --window, tree covers only the frontmost one
		if err := agtermJSON(ctx, &got, "tree", "--json", "--window", window.ID); err != nil {
			return nil, err
		}
		for _, workspace := range got.Tree.Workspaces {
			for _, s := range workspace.Sessions {
				s.window = window.ID
				found = append(found, s)
			}
		}
	}
	return found, nil
}

// listRows returns the rows that show this TaskHub.
func listRows(everything []*session) []*session {
	var rows []*session
	own := rowPage()
	for _, s := range everything {
		if s.Content == "page" && s.RemoteHost == nil && len(s.HTMLOverlays) > 0 && own.MatchString(s.HTMLOverlays[0].Page) {
			rows = append(rows, s)
		}
	}
	return rows
}

// connected reports whether the page of a row talks to that server.
func (s *session) connected(info serverInfo) bool {
	shown := s.HTMLOverlays[0]
	return strings.HasPrefix(shown.Page, info.url("/")) && shown.State != "failed" && !strings.HasSuffix(shown.Title, endOffline)
}

// find returns the session with that id, or nil.
func find(among []*session, id string) *session {
	if i := slices.IndexFunc(among, func(s *session) bool { return s.ID == id }); i >= 0 {
		return among[i]
	}
	return nil
}

// at adds the flags that name a session and its window; what is empty is left out.
func at(target, window string, args ...string) []string {
	if target != "" {
		args = append(args, "--target", target)
	}
	if window != "" {
		args = append(args, "--window", window)
	}
	return args
}

// newRow opens TaskHub in a new row right after target.
func newRow(ctx context.Context, info serverInfo, target, window string, follow bool) error {
	got, ok := askServer(ctx, info, http.MethodPost, "/api/code")
	if !ok {
		return userError("The TaskHub server does not answer.")
	}
	// agterm saves this address, so it holds a code that is used up a moment later, never the secret
	args := at(target, window, "session", "overlay", "open", "--url", info.url(listPath())+"#"+got.Code,
		"--page", "--js", "--chromeless", "--json")
	if follow {
		args = append(args, "--follow")
	}
	var row struct{ ID string }
	if err := agtermJSON(ctx, &row, args...); err != nil {
		return err
	}
	if row.ID == "" {
		return userError("agterm did not say which row it opened.")
	}
	name := "TaskHub"
	if os.Getenv(dataVariable) != "" {
		name = "TaskHub (test build)"
	}
	_, err := agterm(ctx, at(row.ID, window, "session", "rename", name)...)
	return err
}

func closeStale(ctx context.Context, rows, everything []*session) error {
	for _, row := range rows {
		// closing a row closes its companions too
		hasCompanions := slices.ContainsFunc(everything, func(s *session) bool { return s.Parent == row.ID })
		if strings.HasSuffix(row.HTMLOverlays[0].Title, endUnsaved) || hasCompanions {
			continue
		}
		if _, err := agterm(ctx, at(row.ID, row.window, "session", "close")...); err != nil {
			return err
		}
	}
	return nil
}

func show(ctx context.Context, s *session) error {
	if _, err := agterm(ctx, at(s.ID, s.window, "session", "select")...); err != nil {
		return err
	}
	// selecting a session does not raise its window
	_, err := agterm(ctx, "window", "select", s.window)
	return err
}

// origin is the session TaskHub was opened from.
type origin struct {
	Session string  `json:"session"`
	At      float64 `json:"at"`
}

// wayBack returns the session the user came from, or nil.
func wayBack(row *session, everything []*session) *session {
	var from origin
	readJSON(originFile, &from)
	// the saved one counts while the row was not left and selected again since; it may be in another window
	if saved := find(everything, from.Session); saved != nil && saved != row &&
		from.At+selectionSlack.Seconds() >= row.LastSelectedAt {
		return saved
	}
	var last *session
	for _, s := range everything {
		if s != row && s.window == row.window && s.LastSelectedAt > 0 && (last == nil || s.LastSelectedAt > last.LastSelectedAt) {
			last = s
		}
	}
	return last
}

// openList shows TaskHub. The caller is the session it is opened from; from TaskHub itself, goBack leaves it.
func (h *hub) openList(ctx context.Context, caller, window string, goBack bool) error {
	return locked(func() error {
		info, err := h.ensureServer(ctx)
		if err != nil {
			return err
		}
		everything, err := sessions(ctx)
		if err != nil {
			return err
		}
		rows := listRows(everything)
		var good, stale []*session
		for _, row := range rows {
			if row.connected(info) {
				good = append(good, row)
			} else {
				stale = append(stale, row)
			}
		}
		if here := find(good, caller); here != nil && goBack {
			if back := wayBack(here, everything); back != nil {
				return show(ctx, back)
			}
			return nil
		}
		if caller != "" && find(rows, caller) == nil {
			if err := writeJSON(originFile, origin{caller, now()}); err != nil {
				return err
			}
		}
		if len(good) > 0 {
			err = show(ctx, good[0])
		} else {
			if len(stale) > 0 {
				// after the stale row, so the new one takes its place in the sidebar
				caller, window = stale[0].ID, stale[0].window
			}
			err = showNew(ctx, info, caller, window)
		}
		if err != nil {
			return err
		}
		return closeStale(ctx, stale, everything)
	})
}

// showNew opens TaskHub in a new row, selects it and raises its window.
func showNew(ctx context.Context, info serverInfo, target, window string) error {
	if err := newRow(ctx, info, target, window, true); err != nil {
		return err
	}
	if window == "" {
		return nil
	}
	_, err := agterm(ctx, "window", "select", window)
	return err
}

// inAgterm reports whether agterm or one of its sessions runs this; it also points agtermctl at that agterm.
func inAgterm() bool {
	if socket := os.Getenv("AGT_SOCKET"); socket != "" {
		_ = os.Setenv("AGTERM_SOCKET", socket)
		return true
	}
	return os.Getenv("AGTERM_SESSION_ID") != ""
}

func needAgterm() error {
	if !inAgterm() {
		return userError("TaskHub opens only inside agterm.")
	}
	return nil
}

func (h *hub) open(ctx context.Context) error {
	if err := needAgterm(); err != nil {
		return err
	}
	if !isDir(dataDir()) {
		return userError("TaskHub is not set up. Run /agterm:tasks first.")
	}
	if os.Getenv("AGT_SOCKET") != "" {
		return h.openList(ctx, os.Getenv("AGT_SESSION_ID"), os.Getenv("AGT_WINDOW_ID"), true)
	}
	return h.openList(ctx, os.Getenv("AGTERM_SESSION_ID"), "", false)
}

// launched replaces the row agterm restored: its port and code are from before.
func (h *hub) launched(ctx context.Context) error {
	if !isDir(dataDir()) || !inAgterm() {
		return nil
	}
	return locked(func() error {
		info, err := h.ensureServer(ctx)
		if err != nil {
			return err
		}
		everything, err := sessions(ctx)
		if err != nil {
			return err
		}
		rows := listRows(everything)
		if len(rows) == 0 {
			return nil
		}
		first := rows[max(0, slices.IndexFunc(rows, func(s *session) bool { return s.Active }))]
		if err := newRow(ctx, info, first.ID, first.window, first.Active); err != nil {
			return fmt.Errorf("replacing the restored row: %w", err)
		}
		return closeStale(ctx, rows, everything)
	})
}
