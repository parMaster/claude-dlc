package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	// While a copy is open, its answer is looked for this often, because the user waits for the list.
	copyPause = 500 * time.Millisecond

	errReviewOver = userError("This review is over already.")
)

// The outcomes of a page. The last one stands for a page that agterm doesn't know, for example after a relaunch.
const (
	pagePending   = "pending"
	pageSubmitted = "submitted"
	pageDismissed = "dismissed"
	pageUnknown   = "unknown"
)

// review is a page in the agent's session that waits for the user.
type review struct {
	Name string `json:"name"`
	// page is the page in the session, and file what it shows
	page, session, file string
	// copyRow and copyPage are the copy beside the list, or empty
	copyRow, copyPage string
	ID                int64   `json:"id"`
	Created           float64 `json:"created"`
	task              int64
}

// draft is the name under which a device keeps its unfinished notes.
func (r *review) draft() string { return fmt.Sprintf("review:%d", r.ID) }

// outcome is what became of a page.
type outcome struct {
	State string `json:"outcome"`
	Value string `json:"value"`
}

// --- the store

func (s *store) addReview(ctx context.Context, session, pane string, r *review) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO reviews (start, page, session, file, name, created) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (page) DO NOTHING`, own.id, r.page, session, r.file, r.Name, now())
		return err
	})
}

// addReviews gives the agent of each task the reviews that wait.
func addReviews(ctx context.Context, tx *sql.Tx, byID map[int64]*task) error {
	return each(ctx, tx, `SELECT s.task, r.id, r.name, r.created FROM reviews r JOIN starts s ON s.id = r.start
		WHERE s.id = (SELECT max(id) FROM starts newer WHERE newer.task = s.task AND newer.session != '') ORDER BY r.id`,
		func(rows *sql.Rows) error {
			var owner int64
			r := &review{}
			if err := rows.Scan(&owner, &r.ID, &r.Name, &r.Created); err != nil {
				return err
			}
			r.Name = visible(r.Name)
			if t := byID[owner]; t != nil && t.Agent != nil {
				t.Agent.Reviews = append(t.Agent.Reviews, r)
			}
			return nil
		})
}

func (s *store) reviews(ctx context.Context) ([]*review, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, s.task, r.page, r.session, r.file, r.name, r.copy_row, r.copy_page
		FROM reviews r JOIN starts s ON s.id = r.start ORDER BY r.id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var all []*review
	for rows.Next() {
		r := &review{}
		if err := rows.Scan(&r.ID, &r.task, &r.page, &r.session, &r.file, &r.Name, &r.copyRow, &r.copyPage); err != nil {
			return nil, err
		}
		all = append(all, r)
	}
	return all, rows.Err()
}

func (s *store) saveCopy(ctx context.Context, r *review, row, page string) error {
	r.copyRow, r.copyPage = row, page
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE reviews SET copy_row = ?, copy_page = ? WHERE id = ?", row, page, r.ID)
		return err
	})
}

// dropReview takes a review off its task. Text of the user that reached nobody becomes a note.
func (s *store) dropReview(ctx context.Context, r *review, lost string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM reviews WHERE id = ?", r.ID); err != nil {
			return err
		}
		err := each(ctx, tx, fmt.Sprintf("DELETE FROM drafts WHERE name = 'review:%d' RETURNING text", r.ID), func(rows *sql.Rows) error {
			var saved string
			err := rows.Scan(&saved)
			lost = strings.TrimSpace(lost + "\n" + unfinished(saved))
			return err
		})
		if err != nil || lost == "" {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO notes (key, task, text, created) VALUES (?, ?, ?, ?) ON CONFLICT (key) DO NOTHING",
			"review-"+r.page, r.task, "Your review of "+r.Name+" came too late and did not reach the agent:\n\n"+lost, now())
		return err
	})
}

// --- the command in the agent's session

// review notes on the task that a page of this session waits for the user. It reads which one as JSON.
func (h *hub) review(ctx context.Context) error {
	var e struct{ Page, File, Name string }
	if err := json.NewDecoder(h.in).Decode(&e); err != nil {
		return err
	}
	if e.Page == "" || !filepath.IsAbs(e.File) || e.Name == "" {
		return userError(`Use: taskhub review, with {"page": the page's id, "file": its full path, "name": what it shows} as input`)
	}
	session, pane, err := ownPane()
	if err != nil {
		return err
	}
	st, err := openOwnStore(ctx)
	if err != nil {
		return err
	}
	return errors.Join(st.addReview(ctx, session, pane, &review{page: e.Page, file: e.File, Name: e.Name}), st.db.Close())
}

// --- the server

// pageOutcome asks agterm what became of a page.
func pageOutcome(ctx context.Context, page string) (outcome, error) {
	var got outcome
	// the exit code says no more than the output, and a page that was closed is no failure
	res, ok := runAgtermctl(ctx, os.Getenv("AGTERM_SOCKET"), "session", "overlay", "result", "--page", page)
	switch {
	case !ok:
		return got, userError("agtermctl was not found or did not answer.")
	case json.Unmarshal([]byte(res.stdout), &got) == nil && slices.Contains([]string{pagePending, pageSubmitted, pageDismissed}, got.State):
		return got, nil
	case strings.Contains(res.stderr, "no such page"):
		return outcome{State: pageUnknown}, nil
	}
	return got, userError("agterm did not say what became of the page: " + res.said())
}

// watchReviews keeps the reviews on the tasks up to date, until ctx is done.
func (s *server) watchReviews(ctx context.Context) {
	for {
		pause := watchPause
		// a look that fails says nothing about the reviews, and the next one comes soon
		if copies, err := s.lookForReviews(ctx); err == nil && copies {
			pause = copyPause
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// lookForReviews reports whether a copy is open.
func (s *server) lookForReviews(ctx context.Context) (bool, error) {
	s.reviewing.Lock()
	defer s.reviewing.Unlock()
	all, err := s.store.reviews(ctx)
	if err != nil {
		return false, err
	}
	var copies bool
	var errs []error
	for _, r := range all {
		errs = append(errs, s.checkReview(ctx, r))
		copies = copies || r.copyPage != ""
	}
	return copies, errors.Join(errs...)
}

// checkReview follows what became of the page in the session and of its copy.
func (s *server) checkReview(ctx context.Context, r *review) error {
	original, err := pageOutcome(ctx, r.page)
	if err != nil {
		return err
	}
	var beside outcome
	if r.copyPage != "" {
		if beside, err = pageOutcome(ctx, r.copyPage); err != nil {
			return err
		}
	}
	if original.State != pagePending {
		// the session was faster, or a server that stopped had handed the answer over already
		var lost string
		if beside.State == pageSubmitted && beside.Value != original.Value {
			lost = beside.Value
		}
		return s.endReview(ctx, r, lost)
	}
	switch beside.State {
	case pageSubmitted:
		if err := onPage(ctx, r, "submit", "--value", beside.Value); err != nil {
			return err
		}
		return errors.Join(s.endReview(ctx, r, ""), showList(ctx, s.info))
	case pageDismissed:
		return errors.Join(s.store.saveCopy(ctx, r, "", ""), showList(ctx, s.info))
	case pageUnknown:
		return s.store.saveCopy(ctx, r, "", "")
	}
	return nil
}

// pageInSession returns the page of a review as agterm shows it, and its session.
func pageInSession(ctx context.Context, r *review) (overlay, *session, error) {
	everything, err := sessions(ctx)
	if err != nil {
		return overlay{}, nil, err
	}
	in := find(everything, r.session)
	if in == nil {
		return overlay{}, nil, errReviewOver
	}
	i := slices.IndexFunc(in.HTMLOverlays, func(o overlay) bool { return o.ID == r.page })
	if i < 0 {
		return overlay{}, nil, errReviewOver
	}
	return in.HTMLOverlays[i], in, nil
}

// onPage submits or closes the page of a review in its session.
func onPage(ctx context.Context, r *review, verb string, args ...string) error {
	// agterm takes a place and not a page, so another page in that place must not get the answer
	shown, in, err := pageInSession(ctx, r)
	if err != nil {
		return err
	}
	call := at(in.ID, in.window, append([]string{"session", "overlay", verb}, args...)...)
	if shown.Pane != "" {
		call = append(call, "--pane", shown.Pane)
	}
	_, err = agterm(ctx, call...)
	return err
}

// samePath compares two paths without looking at the files, which may be deleted by now.
func samePath(a, b string) bool {
	// macOS has two names for its folder of temporary files
	const longer = "/private"
	return strings.TrimPrefix(a, longer) == strings.TrimPrefix(b, longer)
}

// endReview closes the copy, also one that agterm brought back after a relaunch, and takes the review off the task.
func (s *server) endReview(ctx context.Context, r *review, lost string) error {
	everything, err := sessions(ctx)
	if err != nil {
		return err
	}
	for _, row := range everything {
		isCopy := row.ID == r.copyRow || (len(row.HTMLOverlays) > 0 && samePath(row.HTMLOverlays[0].File, r.file))
		if row.Content != "page" || !isCopy {
			continue
		}
		if _, err := agterm(ctx, at(row.ID, row.window, "session", "close")...); err != nil {
			return err
		}
	}
	return s.store.dropReview(ctx, r, lost)
}

// pendingReview returns a review whose page still waits. Any other one is taken off its task.
func (s *server) pendingReview(ctx context.Context, id int64) (*review, error) {
	all, err := s.store.reviews(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(r *review) bool { return r.ID == id })
	if i < 0 {
		return nil, errReviewOver
	}
	if err := s.checkReview(ctx, all[i]); err != nil {
		return nil, err
	}
	// the check may have ended it
	if all, err = s.store.reviews(ctx); err != nil {
		return nil, err
	}
	if i = slices.IndexFunc(all, func(r *review) bool { return r.ID == id }); i < 0 {
		return nil, errReviewOver
	}
	return all[i], nil
}

// openReview shows a copy of the page in a row of its own beside the list, which can hold no page over it.
func (s *server) openReview(ctx context.Context, id int64) error {
	s.reviewing.Lock()
	defer s.reviewing.Unlock()
	r, err := s.pendingReview(ctx, id)
	if err != nil {
		return err
	}
	everything, err := sessions(ctx)
	if err != nil {
		return err
	}
	if row := find(everything, r.copyRow); row != nil {
		return show(ctx, row)
	}
	beside := ownRow(everything, s.info)
	if beside == nil {
		return userError("The row of the task list was not found.")
	}
	var opened struct{ ID, PageID string }
	err = agtermJSON(ctx, &opened, at(beside.ID, beside.window, "session", "overlay", "open", "--html", r.file,
		"--page", "--js", "--chromeless", "--follow", "--json")...)
	if err != nil {
		return err
	}
	if opened.ID == "" || opened.PageID == "" {
		return userError("agterm did not say which page it opened.")
	}
	if err := s.store.saveCopy(ctx, r, opened.ID, opened.PageID); err != nil {
		return err
	}
	name := fmt.Sprintf("Review for #%d", r.task)
	_, _ = agterm(ctx, at(opened.ID, beside.window, "session", "rename", name)...) //nolint:errcheck // it works under any name
	return nil
}

// cancelReview closes the page in the session, which tells the agent that the user doesn't want to review it.
func (s *server) cancelReview(ctx context.Context, id int64) error {
	s.reviewing.Lock()
	defer s.reviewing.Unlock()
	r, err := s.pendingReview(ctx, id)
	if err != nil {
		return err
	}
	if err := onPage(ctx, r, "close"); err != nil {
		return err
	}
	return errors.Join(s.store.saveDraft(ctx, r.draft(), new(string)), s.endReview(ctx, r, ""))
}

// ownRow returns the row of the list that talks to this server, the active one first, or nil.
func ownRow(everything []*session, info serverInfo) *session {
	rows := slices.DeleteFunc(listRows(everything), func(row *session) bool { return !row.connected(info) })
	if len(rows) == 0 {
		return nil
	}
	return rows[max(0, slices.IndexFunc(rows, func(row *session) bool { return row.Active }))]
}

// showList brings the user back to the list after a page beside it has closed.
func showList(ctx context.Context, info serverInfo) error {
	everything, err := sessions(ctx)
	if err != nil {
		return err
	}
	row := ownRow(everything, info)
	if row == nil {
		return nil
	}
	return show(ctx, row)
}
