package main

import (
	"context"
	"database/sql"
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

type task struct {
	Title   string  `json:"title"`
	Project string  `json:"project"`
	State   string  `json:"state"`
	Notes   []note  `json:"notes"`
	ID      int64   `json:"id"`
	Changed float64 `json:"changed"`
}

// snapshot is everything the page shows, the newest task first. The page needs [] for an empty list, not null.
type snapshot struct {
	Drafts  map[string]string `json:"drafts"`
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

	snap := &snapshot{Tasks: []*task{}, Drafts: map[string]string{}, Project: firstProject}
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
	err = each(ctx, tx, "SELECT name, text FROM drafts", func(rows *sql.Rows) error {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			return err
		}
		snap.Drafts[name] = text
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(snap.Tasks) > 0 {
		snap.Project = snap.Tasks[0].Project
	}
	return snap, nil
}
