package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const pageFile = "/tmp/webrev/0123.html"

// reviewBox is a box whose agent waits for a review of a page in the right pane of its session.
type reviewBox struct {
	*agentBox
	session, page string
}

// ctl does one call on the fake agterm and returns the page that it opened, if it did.
func (b *agentBox) ctl(args ...string) string {
	b.Helper()
	out, err := exec.CommandContext(b.Context(), os.Getenv("AGTERMCTL"), args...).Output() //nolint:gosec // the fake
	if err != nil {
		b.Fatal(args, err)
	}
	var got struct{ Result struct{ PageID string } }
	if len(out) > 0 {
		b.ok(json.Unmarshal(out, &got))
	}
	return got.Result.PageID
}

func newReview(t *testing.T) *reviewBox {
	t.Helper()
	b := &reviewBox{agentBox: newWriter(t), session: os.Getenv("AGTERM_SESSION_ID")}
	if code, _, err := b.run("open"); code != 0 {
		t.Fatal("the list did not open:", err)
	}
	b.page = b.ctl("session", "overlay", "open", "--html", pageFile, "--pane", "right", "--target", b.session)
	b.tell(b.page)
	return b
}

// tell reports a review as webrev.py does.
func (b *reviewBox) tell(page string) {
	b.Helper()
	code, out, err := b.report(toJSON(b.T, object{"page": page, "file": pageFile, "name": "docs/plan.md"}), "review")
	if code != 0 || out != "" || err != "" {
		b.Fatal(code, out, err)
	}
}

func (b *reviewBox) state() fakeApp {
	b.Helper()
	var app fakeApp
	// the fake may be in the middle of a write
	b.wait("agterm's state", func() bool { return json.Unmarshal([]byte(b.read(filepath.Join(b.dir, "app.json"))), &app) == nil })
	return app
}

// row returns the id of the copy beside the list, or "".
func (b *reviewBox) row() string {
	b.Helper()
	for _, s := range b.state().Windows[0].Sessions {
		all, err := overlays(s)
		b.ok(err)
		if s["content"] == "page" && len(all) > 0 && all[0].File != "" {
			return s["id"].(string) //nolint:errcheck,forcetypeassert // the fake's own rows
		}
	}
	return ""
}

func (b *reviewBox) review() {
	b.Helper()
	b.post(b.info, "/api/review", object{"review": b.task().Agent.Reviews[0].ID})
	if b.row() == "" {
		b.Fatal("no copy was opened")
	}
}

// wantOver waits until the review is off the task and its copy is closed.
func (b *reviewBox) wantOver() {
	b.Helper()
	b.wait("the end of the review", func() bool { return !b.task().Calls })
	equal(b.T, "the copy", b.row(), "")
}

func TestAReviewFromTheListReachesTheSession(t *testing.T) {
	cards := toJSON(t, object{"notes": "## docs/plan.md:3 ( )\n" + nasty, "answers": []string{"A1: \"yes\""}})
	for i, value := range []string{"## docs/plan.md:1-2 (+)\n" + nasty + "\n\n", cards, ""} {
		b := newReview(t)
		b.sql("UPDATE tasks SET state = 'waiting'")
		got := b.task()
		equal(t, "the task", []any{got.State, got.Calls, got.Agent.Reviews[0].Name}, []any{"waiting", true, "docs/plan.md"})
		b.review()
		b.calls("")
		b.ctl("session", "overlay", "submit", "--value", value, "--target", b.row())
		b.wantOver()
		equal(t, "what webrev.py reads", b.state().Pages[b.page], outcome{State: pageSubmitted, Value: value})
		got = b.task()
		equal(t, "the task afterwards", []any{got.State, len(got.Notes)}, []any{"waiting", 0})
		if i > 0 {
			continue
		}
		toList := func(call string) bool { return strings.HasPrefix(call, "session select --target row-") }
		b.wait("the way back to the list", func() bool { return slices.ContainsFunc(b.selects(), toList) })
	}
}

func TestClosingTheCopyPutsTheReviewOff(t *testing.T) {
	b := newReview(t)
	b.review()
	first := b.row()
	b.review()
	equal(t, "a second click shows the same copy", b.row(), first)
	b.ctl("session", "close", "--target", first)
	b.wait("the look of the server", func() bool {
		all, err := b.store(migrations()).reviews(t.Context())
		b.ok(err)
		return len(all) == 1 && all[0].copyPage == ""
	})
	equal(t, "the page in the session", b.state().Pages[b.page].State, pagePending)
	equal(t, "the task calls", b.task().Calls, true)
	b.review()
	if b.row() == first {
		t.Error("the closed copy was not opened again")
	}
}

func TestAnAnswerInTheSessionClosesTheCopy(t *testing.T) {
	b := newReview(t)
	b.review()
	b.ctl("session", "overlay", "submit", "--value", "## x", "--target", b.session, "--pane", "right")
	b.wantOver()
	equal(t, "notes", len(b.task().Notes), 0)

	// a page that nobody opened from the list
	page := b.ctl("session", "overlay", "open", "--html", pageFile, "--target", b.session)
	b.tell(page)
	b.ctl("session", "overlay", "close", "--target", b.session)
	b.wantOver()
}

func TestAReviewCanBeCancelled(t *testing.T) {
	b := newReview(t)
	b.review()
	b.post(b.info, "/api/cancel-review", object{"review": 1})
	b.wantOver()
	equal(t, "what webrev.py reads", b.state().Pages[b.page].State, pageDismissed)
	b.refuse("/api/review", object{"review": 1}, "over already")
	b.refuse("/api/cancel-review", object{"review": 1}, "over already")
}

func TestAnotherPageInThePlaceGetsNoAnswer(t *testing.T) {
	b := newReview(t)
	b.review()
	app := b.state()
	for _, s := range app.Windows[0].Sessions {
		if s["id"] == b.session {
			s["htmlOverlays"] = []overlay{{ID: "other", File: "/other.html", Pane: "right"}}
		}
	}
	app.Pages["other"] = outcome{State: pagePending}
	b.app(&app)
	b.refuse("/api/cancel-review", object{"review": 1}, "over already")
	b.ctl("session", "overlay", "submit", "--value", "late", "--target", b.row())
	s := &server{store: b.store(migrations()), info: b.info}
	if _, err := s.lookForReviews(t.Context()); err == nil {
		t.Error("the answer had no place to go, and nobody said so")
	}
	equal(t, "the other page", b.state().Pages["other"].State, pagePending)

	// the page itself is gone, so its text is kept
	app = b.state()
	delete(app.Pages, b.page)
	b.app(&app)
	b.wantOver()
	notes := b.task().Notes
	if len(notes) != 1 || !strings.HasSuffix(notes[0].Text, "\n\nlate") {
		t.Errorf("notes: %s", toJSON(t, notes))
	}
}

func TestACopyThatAgtermBroughtBackIsClosed(t *testing.T) {
	b := newReview(t)
	b.review()
	app := b.state()
	// after a relaunch no page is known, and the row has another number
	app.Pages = nil
	for _, s := range app.Windows[0].Sessions {
		if s["id"] == b.row() {
			s["id"], s["htmlOverlays"] = "restored", []overlay{{ID: "new", File: "/private" + pageFile}}
		}
	}
	b.app(&app)
	b.wantOver()
}

func TestAReviewNeedsATaskAndAPage(t *testing.T) {
	b := newWriter(t)
	for _, input := range []string{"", "{}", `{"page": "p", "file": "relative.html", "name": "x"}`, `{"page": "p", "file": "/x.html"}`} {
		if code, out, _ := b.report(input, "review"); code != 1 || out != "" {
			t.Errorf("%q: %d %q", input, code, out)
		}
	}
	t.Setenv("AGTERM_PANE_ID", "elsewhere")
	code, _, err := b.report(`{"page": "p", "file": "/x.html", "name": "x"}`, "review")
	equal(t, "without a task", []any{code, strings.Contains(err, "no task")}, []any{1, true})
	equal(t, "reviews", len(b.task().Agent.Reviews), 0)
}
