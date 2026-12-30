package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

const (
	firstProject = "general"
	busyTimeout  = 10 * time.Second

	// A start that opened no session in this time is lost.
	claimLife = 30 * time.Second

	errNoTask = userError("This session has no task. Only a session that the task list started can report.")
)

var draftName = regexp.MustCompile(`^(?:new|note:\d{1,15})$`)

// migrations each move the store up by one version. Never change one that was released; add the next.
func migrations() [][]string {
	return [][]string{
		{
			// AUTOINCREMENT never hands out a number twice
			`CREATE TABLE tasks (
             id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, title TEXT NOT NULL,
             project TEXT NOT NULL, state TEXT NOT NULL, created REAL NOT NULL, changed REAL NOT NULL)`,
			`CREATE TABLE notes (
             id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE,
             task INTEGER NOT NULL REFERENCES tasks(id), text TEXT NOT NULL, created REAL NOT NULL)`,
			`CREATE INDEX notes_task ON notes(task)`,
			`CREATE TABLE drafts (name TEXT PRIMARY KEY, text TEXT NOT NULL)`,
		},
		{
			`CREATE TABLE projects (name TEXT PRIMARY KEY, folder TEXT NOT NULL)`,
			// session is empty until agterm opened one, pane until the agent runs in it
			`CREATE TABLE starts (
             id INTEGER PRIMARY KEY AUTOINCREMENT, task INTEGER NOT NULL REFERENCES tasks(id), agent TEXT NOT NULL,
             session TEXT NOT NULL DEFAULT '', pane TEXT NOT NULL DEFAULT '', created REAL NOT NULL, used REAL, ended REAL)`,
			`CREATE INDEX starts_task ON starts(task)`,
			// answers is a JSON list; recommended is the place in it, or -1
			`CREATE TABLE reports (
             id INTEGER PRIMARY KEY AUTOINCREMENT, task INTEGER NOT NULL REFERENCES tasks(id),
             start INTEGER NOT NULL REFERENCES starts(id), kind TEXT NOT NULL, stage TEXT NOT NULL, text TEXT NOT NULL,
             answers TEXT NOT NULL, recommended INTEGER NOT NULL, created REAL NOT NULL)`,
			`CREATE INDEX reports_task ON reports(task)`,
		},
	}
}

// badRequestError is a write that can never succeed as it was sent.
type badRequestError string

func (e badRequestError) Error() string { return string(e) }

type note struct {
	Text    string  `json:"text"`
	ID      int64   `json:"id"`
	Created float64 `json:"created"`
}

// The kinds of report, each named like its command, and the one stage that changes the state.
const (
	kindStage    = "stage"
	kindNeed     = "need"
	kindFinish   = "finish"
	stageWaiting = "waiting"
)

// report is what an agent said about its task.
type report struct {
	Kind string `json:"kind"`
	// Stage is the name of the stage, for a stage only
	Stage   string   `json:"stage"`
	Text    string   `json:"text"`
	Answers []string `json:"answers"`
	// Recommended is the place of the recommended answer, or -1
	Recommended int     `json:"recommended"`
	Created     float64 `json:"created"`
}

// state is the state that a report gives its task.
func (r *report) state() string {
	switch {
	case r.Kind == kindNeed:
		return "needs"
	case r.Kind == kindFinish:
		return "done"
	case r.Stage == stageWaiting:
		return stageWaiting
	}
	return "left"
}

// agent is what the page shows of the newest session of a task.
type agent struct {
	// Last is the last report, unless the session is newer
	Last   *report `json:"last"`
	Result *report `json:"result"`
	Name   string  `json:"name"`
	// Open says that there is a session to show, as far as the store knows
	Open    bool `json:"open"`
	started float64
}

type task struct {
	// Agent is nil when no session was ever opened for the task
	Agent   *agent  `json:"agent"`
	Title   string  `json:"title"`
	Project string  `json:"project"`
	State   string  `json:"state"`
	Notes   []note  `json:"notes"`
	ID      int64   `json:"id"`
	Changed float64 `json:"changed"`
}

// snapshot is everything the page shows, the newest task first. The page needs [] for an empty list, not null.
type snapshot struct {
	Drafts map[string]string `json:"drafts"`
	// Folders holds the folder of each project that has one
	Folders map[string]string `json:"folders"`
	Project string            `json:"project"`
	Tasks   []*task           `json:"tasks"`
}

type store struct {
	db    *sql.DB
	steps [][]string
}

// openStore opens the store at path and moves it up to the last of the steps.
func openStore(ctx context.Context, path string, steps [][]string) (*store, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, privateFile) //nolint:gosec // a path in the store folder
	if err != nil {
		return nil, err
	}
	if err := errors.Join(f.Chmod(privateFile), f.Close()); err != nil {
		return nil, err
	}
	// settings count per connection, so they are part of the address
	address := url.URL{Scheme: "file", Path: path, RawQuery: url.Values{
		"mode":    {"rw"},
		"_pragma": {fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()), "foreign_keys(1)"},
	}.Encode()}
	db, err := sql.Open("sqlite3", address.String())
	if err != nil {
		return nil, err
	}
	// a connection kept open would go on writing to a store that was deleted or replaced, and the text would be lost
	db.SetMaxIdleConns(-1)
	s := &store{db: db, steps: steps}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

func (s *store) migrate(ctx context.Context) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		version, err := s.version(ctx, tx)
		if err != nil {
			return err
		}
		for i, step := range s.steps[version:] {
			for _, statement := range append(step[:len(step):len(step)], fmt.Sprintf("PRAGMA user_version = %d", version+i+1)) {
				if _, err := tx.ExecContext(ctx, statement); err != nil { //nolint:gosec // our own steps
					return err
				}
			}
		}
		return nil
	})
}

func (s *store) version(ctx context.Context, tx *sql.Tx) (int, error) {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return 0, err
	}
	if version > len(s.steps) {
		return 0, userError("The task store was written by a newer taskhub. Update it: " + installLine)
	}
	return version, nil
}

// rollback ends a transaction that was not committed.
func rollback(tx *sql.Tx) {
	_ = tx.Rollback() //nolint:errcheck // after a commit there is nothing to roll back
}

// write runs do in one transaction that holds the write lock from its start.
func (s *store) write(ctx context.Context, do func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	// newer code may have moved the store up while this process ran
	if _, err := s.version(ctx, tx); err != nil {
		return err
	}
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// now is the time as the store keeps it, in seconds since 1970.
func now() float64 { return time.Duration(time.Now().UnixNano()).Seconds() }

// trimmed removes the space around each value; it returns an error when nothing is left of one.
func trimmed(values map[string]*string) error {
	for what, value := range values {
		*value = strings.TrimSpace(*value)
		if *value == "" {
			return badRequestError(what + " is missing")
		}
	}
	return nil
}

func needTask(ctx context.Context, tx *sql.Tx, id int64) error {
	var found int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM tasks WHERE id = ?", id).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return badRequestError("no such task")
	}
	return err
}

// addTask returns the task's number. A repeated key returns the task it made the first time.
func (s *store) addTask(ctx context.Context, key, title, project string) (int64, error) {
	if err := trimmed(map[string]*string{"key": &key, "title": &title, "project": &project}); err != nil {
		return 0, err
	}
	var id int64
	err := s.write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT id FROM tasks WHERE key = ?", key).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			at := now()
			err = tx.QueryRowContext(ctx, `INSERT INTO tasks (key, title, project, state, created, changed)
				VALUES (?, ?, ?, 'left', ?, ?) RETURNING id`, key, title, project, at, at).Scan(&id)
		}
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM drafts WHERE name = 'new'")
		return err
	})
	return id, err
}

func (s *store) addNote(ctx context.Context, key string, id int64, text string) error {
	if err := trimmed(map[string]*string{"key": &key, "text": &text}); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := needTask(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO notes (key, task, text, created) VALUES (?, ?, ?, ?)
			ON CONFLICT (key) DO NOTHING`, key, id, text, now())
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM drafts WHERE name = ?", fmt.Sprintf("note:%d", id))
		return err
	})
}

func (s *store) setState(ctx context.Context, id int64, state string) error {
	switch state {
	case "left", "needs", "waiting", "done":
	default:
		return badRequestError("unknown state")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := needTask(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE tasks SET state = ?, changed = ? WHERE id = ? AND state != ?", state, now(), id, state)
		return err
	})
}

// saveDraft keeps half-written text under "new" or "note:<number>"; an empty one is forgotten.
func (s *store) saveDraft(ctx context.Context, name string, text *string) error {
	if !draftName.MatchString(name) || text == nil {
		return badRequestError("not a draft")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if *text == "" {
			_, err := tx.ExecContext(ctx, "DELETE FROM drafts WHERE name = ?", name)
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO drafts (name, text) VALUES (?, ?)", name, *text)
		return err
	})
}

// each calls scan for every row of a query.
func each(ctx context.Context, tx *sql.Tx, query string, scan func(rows *sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *store) snapshot(ctx context.Context) (*snapshot, error) {
	// one read transaction, so a note never arrives without its task
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer rollback(tx)

	snap := &snapshot{Tasks: []*task{}, Drafts: map[string]string{}, Folders: map[string]string{}, Project: firstProject}
	byID := map[int64]*task{}
	err = each(ctx, tx, "SELECT id, title, project, state, changed FROM tasks ORDER BY id DESC", func(rows *sql.Rows) error {
		t := &task{Notes: []note{}}
		if err := rows.Scan(&t.ID, &t.Title, &t.Project, &t.State, &t.Changed); err != nil {
			return err
		}
		snap.Tasks, byID[t.ID] = append(snap.Tasks, t), t
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = each(ctx, tx, "SELECT id, task, text, created FROM notes ORDER BY id", func(rows *sql.Rows) error {
		var n note
		var owner int64
		if err := rows.Scan(&n.ID, &owner, &n.Text, &n.Created); err != nil {
			return err
		}
		if t := byID[owner]; t != nil {
			t.Notes = append(t.Notes, n)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := addAgents(ctx, tx, byID); err != nil {
		return nil, err
	}
	for query, into := range map[string]map[string]string{
		"SELECT name, text FROM drafts":     snap.Drafts,
		"SELECT name, folder FROM projects": snap.Folders,
	} {
		err = each(ctx, tx, query, func(rows *sql.Rows) error {
			var name, text string
			if err := rows.Scan(&name, &text); err != nil {
				return err
			}
			into[name] = text
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if len(snap.Tasks) > 0 {
		snap.Project = snap.Tasks[0].Project
	}
	return snap, nil
}

// addAgents gives each task its newest session, the last report and the last result.
func addAgents(ctx context.Context, tx *sql.Tx, byID map[int64]*task) error {
	const starts = "SELECT task, agent, created, ended IS NULL FROM starts WHERE session != '' ORDER BY id"
	err := each(ctx, tx, starts, func(rows *sql.Rows) error {
		var owner int64
		a := &agent{}
		if err := rows.Scan(&owner, &a.Name, &a.started, &a.Open); err != nil {
			return err
		}
		if t := byID[owner]; t != nil {
			t.Agent = a
		}
		return nil
	})
	if err != nil {
		return err
	}
	// the page needs no more than two reports of a task, so the older ones stay in the store
	return each(ctx, tx, `SELECT task, kind, stage, text, answers, recommended, created FROM reports
		WHERE id IN (SELECT max(id) FROM reports GROUP BY task, kind = 'finish') ORDER BY id`, func(rows *sql.Rows) error {
		var owner int64
		var answers string
		r := &report{}
		if err := rows.Scan(&owner, &r.Kind, &r.Stage, &r.Text, &answers, &r.Recommended, &r.Created); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(answers), &r.Answers); err != nil {
			return err
		}
		t := byID[owner]
		if t == nil || t.Agent == nil {
			return nil
		}
		if r.Kind == kindFinish {
			t.Agent.Result = r
		}
		if r.Created >= t.Agent.started {
			t.Agent.Last = r
		}
		return nil
	})
}

// setFolder remembers where a project lives.
func (s *store) setFolder(ctx context.Context, project, folder string) error {
	if err := trimmed(map[string]*string{"the project's name": &project, "folder": &folder}); err != nil {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO projects (name, folder) VALUES (?, ?)", project, folder)
		return err
	})
}

// work is what a start needs to know about a task.
type work struct {
	project, folder string
	// session is the newest one that was opened for the task, by the start with that number; "" when there is none
	session string
	start   int64
}

func (s *store) work(ctx context.Context, id int64) (work, error) {
	var w work
	err := s.db.QueryRowContext(ctx, `SELECT t.project, coalesce(p.folder, ''), coalesce(s.session, ''), coalesce(s.id, 0) FROM tasks t
		LEFT JOIN projects p ON p.name = t.project LEFT JOIN starts s ON s.task = t.id AND s.session != ''
		WHERE t.id = ? ORDER BY s.id DESC LIMIT 1`, id).Scan(&w.project, &w.folder, &w.session, &w.start)
	if errors.Is(err, sql.ErrNoRows) {
		return w, badRequestError("no such task")
	}
	return w, err
}

// claimStart returns the number of a new start. One that is still under way, maybe by a server that was replaced, keeps its claim.
func (s *store) claimStart(ctx context.Context, id int64, name string) (int64, error) {
	var start int64
	err := s.write(ctx, func(tx *sql.Tx) error {
		var pending int
		err := tx.QueryRowContext(ctx, "SELECT count(*) FROM starts WHERE task = ? AND session = '' AND ended IS NULL AND created > ?",
			id, now()-claimLife.Seconds()).Scan(&pending)
		if err != nil {
			return err
		}
		if pending > 0 {
			return userError(fmt.Sprintf("#%d is being started already.", id))
		}
		return tx.QueryRowContext(ctx, "INSERT INTO starts (task, agent, created) VALUES (?, ?, ?) RETURNING id",
			id, name, now()).Scan(&start)
	})
	return start, err
}

// saveSession records the session that agterm opened for a start; what the agent saved itself stays.
func (s *store) saveSession(ctx context.Context, start int64, session string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE starts SET session = ? WHERE id = ? AND session = ''", session, start)
		return err
	})
}

// dropStart ends a start that opened no session. It returns false when its agent runs after all.
func (s *store) dropStart(ctx context.Context, start int64) (bool, error) {
	var dropped int64
	err := s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE starts SET ended = ? WHERE id = ? AND used IS NULL", now(), start)
		if err != nil {
			return err
		}
		dropped, err = res.RowsAffected()
		return err
	})
	return dropped > 0, err
}

// markSession records whether the session of a start is there to be shown.
func (s *store) markSession(ctx context.Context, start int64, there bool) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		return markSession(ctx, tx, start, there)
	})
}

func markSession(ctx context.Context, tx *sql.Tx, start int64, there bool) error {
	_, err := tx.ExecContext(ctx, "UPDATE starts SET ended = CASE WHEN ? THEN NULL ELSE ? END WHERE id = ?", there, now(), start)
	return err
}

// takeStart uses a start number up for the agent in that pane, and returns its task.
func (s *store) takeStart(ctx context.Context, start int64, session, pane string) (*task, error) {
	t := &task{}
	err := s.write(ctx, func(tx *sql.Tx) error {
		// a newer start of the same task has taken over
		err := tx.QueryRowContext(ctx, `UPDATE starts SET used = ?, session = ?, pane = ? WHERE id = ? AND used IS NULL AND ended IS NULL
			AND NOT EXISTS (SELECT 1 FROM starts newer WHERE newer.task = starts.task AND newer.id > starts.id) RETURNING task`,
			now(), session, pane, start).Scan(&t.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return userError("This start was used already. Press Start on the task again.")
		}
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "UPDATE tasks SET state = 'left', changed = ? WHERE id = ? RETURNING title, project", now(), t.ID).
			Scan(&t.Title, &t.Project)
		if err != nil {
			return err
		}
		notes := fmt.Sprintf("SELECT id, text, created FROM notes WHERE task = %d ORDER BY id", t.ID)
		return each(ctx, tx, notes, func(rows *sql.Rows) error {
			var n note
			if err := rows.Scan(&n.ID, &n.Text, &n.Created); err != nil {
				return err
			}
			t.Notes = append(t.Notes, n)
			return nil
		})
	})
	return t, err
}

// addReport saves a report of the agent in that pane, and returns the number of its task.
func (s *store) addReport(ctx context.Context, session, pane string, r *report) (int64, error) {
	answers, err := json.Marshal(append([]string{}, r.Answers...))
	if err != nil {
		return 0, err
	}
	var id, start int64
	err = s.write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT id, task FROM starts WHERE session = ? AND pane = ? AND used IS NOT NULL
			ORDER BY id DESC LIMIT 1`, session, pane).Scan(&start, &id)
		if errors.Is(err, sql.ErrNoRows) {
			return errNoTask
		}
		if err != nil {
			return err
		}
		at := now()
		if _, err := tx.ExecContext(ctx, `INSERT INTO reports (task, start, kind, stage, text, answers, recommended, created)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, start, r.Kind, r.Stage, r.Text, string(answers), r.Recommended, at); err != nil {
			return err
		}
		// a session that was closed and brought back is there again
		if err := markSession(ctx, tx, start, true); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE tasks SET state = ?, changed = ? WHERE id = ?", r.state(), at, id)
		return err
	})
	return id, err
}
