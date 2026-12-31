package main

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

const (
	// The place of the tasks without a project. It never has a folder.
	firstProject = "general"
	busyTimeout  = 10 * time.Second

	// The key of a task that came from a command starts with this. The page's own keys are hex numbers.
	commandKey = "command-"

	// A start that opened no session in this time is lost.
	claimLife = 30 * time.Second

	errNoTask = userError("This session has no task. Only a session that TaskHub started can report.")
)

var (
	draftName = regexp.MustCompile(`^(?:new|(?:note|reply|prompt|review):\d{1,15})$`)
	// The page doesn't take these as a part of @name.
	notInName = regexp.MustCompile(`[^\p{L}\p{N}_.-]+`)
)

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
		{
			// pid and born name the agent's process; pid is 0 when they are not known
			`ALTER TABLE starts ADD COLUMN pid INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE starts ADD COLUMN born REAL NOT NULL DEFAULT 0`,
			// steps is a JSON list; step counts from 1 and is 0 without a plan
			`ALTER TABLE starts ADD COLUMN steps TEXT NOT NULL DEFAULT '[]'`,
			`ALTER TABLE starts ADD COLUMN step INTEGER NOT NULL DEFAULT 0`,
			// how the last turn ended without a report; marked says that this changed the state of the task
			`ALTER TABLE starts ADD COLUMN ending TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE starts ADD COLUMN ending_text TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE starts ADD COLUMN ending_at REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE starts ADD COLUMN marked INTEGER NOT NULL DEFAULT 0`,
		},
		{
			// known is the conversation that knows the task, and conversation the one that runs; both are empty
			// while the agent can't take texts
			`ALTER TABLE starts ADD COLUMN known TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE starts ADD COLUMN conversation TEXT NOT NULL DEFAULT ''`,
			// question is the report with the open question, or 0
			`ALTER TABLE starts ADD COLUMN question INTEGER NOT NULL DEFAULT 0`,
			// halted is when the user or an error stopped the turn, and 0 after any other end and in a turn
			`ALTER TABLE starts ADD COLUMN halted REAL NOT NULL DEFAULT 0`,
			`UPDATE starts SET question = (SELECT max(id) FROM reports WHERE start = starts.id)
				WHERE (SELECT kind FROM reports WHERE start = starts.id ORDER BY id DESC LIMIT 1) = 'need'
				AND EXISTS (SELECT 1 FROM tasks WHERE id = starts.task AND state = 'needs')`,
			// question is the newest one that the user saw, or 0; answer says that the text answers it
			`CREATE TABLE messages (
             id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, task INTEGER NOT NULL REFERENCES tasks(id),
             start INTEGER NOT NULL REFERENCES starts(id), conversation TEXT NOT NULL, question INTEGER NOT NULL,
             answer INTEGER NOT NULL, text TEXT NOT NULL, state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', created REAL NOT NULL)`,
			`CREATE INDEX messages_task ON messages(task)`,
		},
		{
			// agent is the number of the subagent that asks, or empty; digest names the input after the input itself is
			// deleted. rules is a JSON list. pid and born name the command that waits, and pid is 0 when none does.
			`CREATE TABLE prompts (
             id INTEGER PRIMARY KEY AUTOINCREMENT, start INTEGER NOT NULL REFERENCES starts(id), agent TEXT NOT NULL,
             agent_type TEXT NOT NULL, tool TEXT NOT NULL, input TEXT NOT NULL, digest TEXT NOT NULL, folder TEXT NOT NULL,
             rules TEXT NOT NULL, pid INTEGER NOT NULL, born REAL NOT NULL, state TEXT NOT NULL,
             decision TEXT NOT NULL DEFAULT '', created REAL NOT NULL)`,
			`CREATE INDEX prompts_start ON prompts(start)`,
			// since when the session asks something that no hook announced, or 0, and which subagent asks it
			`ALTER TABLE starts ADD COLUMN elsewhere REAL NOT NULL DEFAULT 0`,
			`ALTER TABLE starts ADD COLUMN elsewhere_agent TEXT NOT NULL DEFAULT ''`,
			// page is agterm's id of the page in the session, and file what it shows. The copy beside TaskHub has a row
			// of its own; both of its columns are empty while it is closed.
			`CREATE TABLE reviews (
             id INTEGER PRIMARY KEY AUTOINCREMENT, start INTEGER NOT NULL REFERENCES starts(id), page TEXT NOT NULL UNIQUE,
             session TEXT NOT NULL, file TEXT NOT NULL, name TEXT NOT NULL, copy_row TEXT NOT NULL DEFAULT '',
             copy_page TEXT NOT NULL DEFAULT '', created REAL NOT NULL)`,
		},
		{
			// a device keeps the key, and the store only its SHA-256 hash
			`CREATE TABLE devices (
             id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, key_hash TEXT NOT NULL UNIQUE,
             created REAL NOT NULL, seen REAL NOT NULL)`,
			// one row: where TaskHub opens for devices; port is 0 until it was opened once
			`CREATE TABLE access (
             id INTEGER PRIMARY KEY CHECK (id = 1), address TEXT NOT NULL, port INTEGER NOT NULL, enabled INTEGER NOT NULL)`,
			// device 0 is TaskHub in agterm
			`ALTER TABLE drafts RENAME TO old_drafts`,
			`CREATE TABLE drafts (device INTEGER NOT NULL, name TEXT NOT NULL, text TEXT NOT NULL, PRIMARY KEY (device, name))`,
			`INSERT INTO drafts (device, name, text) SELECT 0, name, text FROM old_drafts`,
			`DROP TABLE old_drafts`,
		},
		{
			// what the user chose for this start; empty means the agent's own settings
			`ALTER TABLE starts ADD COLUMN model TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE starts ADD COLUMN effort TEXT NOT NULL DEFAULT ''`,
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
	kindPlan     = "plan"
	stageWaiting = "waiting"
)

// The states of a task. One more is "waiting", which is named like its stage.
const (
	stateLeft  = "left"
	stateNeeds = "needs"
	stateDone  = "done"
)

// How a turn ended without a report. Only the first of them is no silence.
const (
	endBackground  = "background"
	endSilent      = "silent"
	endError       = "error"
	endInterrupted = "interrupted"
	endGone        = "gone"
	endCleared     = "cleared"
	// The agent has not even begun.
	endUnstarted = "unstarted"
)

// ending is what TaskHub noticed since the agent's last report.
type ending struct {
	Kind string  `json:"kind"`
	Text string  `json:"text"`
	At   float64 `json:"at"`
}

// plan is the steps of a task. The ones before the current one, which counts from 1, are done.
type plan struct {
	Steps   []string `json:"steps"`
	Current int      `json:"current"`
}

// report is what an agent said about its task.
type report struct {
	// plan is set for a plan only, which is kept with the start and not among the reports
	plan *plan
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
		return stateNeeds
	case r.Kind == kindFinish:
		return stateDone
	case r.Stage == stageWaiting:
		return stageWaiting
	}
	return stateLeft
}

// agent is what the page shows of the newest session of a task.
type agent struct {
	// Last is the last report, unless the session is newer
	Last   *report `json:"last"`
	Result *report `json:"result"`
	Plan   *plan   `json:"plan"`
	Ending *ending `json:"ending"`
	Name   string  `json:"name"`
	// model and effort are what the user chose for the start; only the agent that begins needs them
	model, effort string
	// Prompts and Reviews wait for the user
	Prompts []*permission `json:"prompts"`
	Reviews []*review     `json:"reviews"`
	// Question is the open one, and Asked the newest one; 0 when there is none
	Question int64 `json:"question"`
	Asked    int64 `json:"asked"`
	// Elsewhere is since when the session asks something that no hook announced, or 0
	Elsewhere float64 `json:"elsewhere"`
	started   float64
	// Reachable says that a text from the page can get to the agent
	Reachable bool `json:"reachable"`
	// Open says that there is a session to show, as far as the store knows
	Open bool `json:"open"`
}

type task struct {
	// Agent is nil when no session was ever opened for the task
	Agent   *agent `json:"agent"`
	Title   string `json:"title"`
	Project string `json:"project"`
	State   string `json:"state"`
	Notes   []note `json:"notes"`
	// Messages are the texts for its agents that the page shows
	Messages []*message `json:"messages"`
	ID       int64      `json:"id"`
	Changed  float64    `json:"changed"`
	// Calls says that a prompt or a review waits for the user, whatever the state is
	Calls bool `json:"calls"`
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
		"mode": {"rw"},
		// a prompt can hold the content of a file, which must not stay in the free pages of the store
		"_pragma": {fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()), "foreign_keys(1)", "secure_delete(1)"},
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

// addTask returns the task's number. A folder decides on the project, if one is given.
// A repeated key returns the task it made the first time.
func (s *store) addTask(ctx context.Context, key, title, project, folder string) (int64, error) {
	needed := map[string]*string{"key": &key, "title": &title}
	if folder == "" {
		needed["project"] = &project
	}
	if err := trimmed(needed); err != nil {
		return 0, err
	}
	var id int64
	err := s.write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT id FROM tasks WHERE key = ?", key).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			if folder != "" {
				if project, err = projectOf(ctx, tx, folder, ""); err != nil {
					return err
				}
			}
			id, err = insertTask(ctx, tx, key, title, project)
		}
		if err != nil {
			return err
		}
		return forgetDraft(ctx, tx, "new")
	})
	return id, err
}

func insertTask(ctx context.Context, tx *sql.Tx, key, title, project string) (int64, error) {
	var id int64
	at := now()
	err := tx.QueryRowContext(ctx, `INSERT INTO tasks (key, title, project, state, created, changed)
		VALUES (?, ?, ?, 'left', ?, ?) RETURNING id`, key, title, project, at, at).Scan(&id)
	return id, err
}

// addFromCommand saves a task that was added with a command, with its notes if there are any. It returns the number and the project.
// Unlike addTask it leaves the text alone that the user is writing on the page.
func (s *store) addFromCommand(ctx context.Context, title, notes, folder string) (id int64, project string, err error) {
	key := commandKey + token(codeBytes)
	err = s.write(ctx, func(tx *sql.Tx) error {
		var err error
		if project, err = projectOf(ctx, tx, folder, ""); err != nil {
			return err
		}
		if id, err = insertTask(ctx, tx, key, title, project); err != nil || notes == "" {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO notes (key, task, text, created) VALUES (?, ?, ?, ?)", key, id, notes, now())
		return err
	})
	return id, project, err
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
		return forgetDraft(ctx, tx, fmt.Sprintf("note:%d", id))
	})
}

func (s *store) setState(ctx context.Context, id int64, state string) error {
	switch state {
	case stateLeft, stateNeeds, stageWaiting, stateDone:
	default:
		return badRequestError("unknown state")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if err := needTask(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE tasks SET state = ?, changed = ? WHERE id = ? AND state != ?", state, now(), id, state)
		if err != nil {
			return err
		}
		// what the user chose is not undone when the agent goes on
		_, err = tx.ExecContext(ctx, "UPDATE starts SET marked = 0 WHERE task = ?", id)
		return err
	})
}

// saveDraft keeps half-written text under "new" or a name like "note:<number>"; an empty one is forgotten.
func (s *store) saveDraft(ctx context.Context, name string, text *string) error {
	if !draftName.MatchString(name) || text == nil {
		return badRequestError("not a draft")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		if *text == "" {
			return forgetDraft(ctx, tx, name)
		}
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO drafts (device, name, text) VALUES (?, ?, ?)", deviceOf(ctx), name, *text)
		return err
	})
}

// draft returns half-written text of the device that asks, or "".
func (s *store) draft(ctx context.Context, name string) (string, error) {
	var text string
	err := s.db.QueryRowContext(ctx, "SELECT text FROM drafts WHERE name = ? AND device = ?", name, deviceOf(ctx)).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return text, err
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
		t := &task{Notes: []note{}, Messages: []*message{}}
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
	if err := errors.Join(addMessages(ctx, tx, byID), addAgents(ctx, tx, byID), addCalls(ctx, tx, byID)); err != nil {
		return nil, err
	}
	for query, into := range map[string]map[string]string{
		fmt.Sprintf("SELECT name, text FROM drafts WHERE device = %d", deviceOf(ctx)): snap.Drafts,
		"SELECT name, folder FROM projects":                                           snap.Folders,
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
	// a task from a command must not change where the line that the user is typing goes
	err = tx.QueryRowContext(ctx, "SELECT project FROM tasks WHERE key NOT LIKE ? ORDER BY id DESC LIMIT 1", commandKey+"%").
		Scan(&snap.Project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return snap, nil
}

// addAgents gives each task its newest session, the last report and the last result.
func addAgents(ctx context.Context, tx *sql.Tx, byID map[int64]*task) error {
	const starts = `SELECT task, agent, created, ended IS NULL, steps, step, ending, ending_text, ending_at,
		CASE WHEN known = conversation THEN question ELSE 0 END,
		coalesce((SELECT max(id) FROM reports WHERE start = starts.id AND kind = 'need'), 0),
		known != '' AND known = conversation AND ending != 'gone', elsewhere
		FROM starts WHERE session != '' ORDER BY id`
	err := each(ctx, tx, starts, func(rows *sql.Rows) error {
		var owner int64
		var steps string
		a, p, e := &agent{Prompts: []*permission{}, Reviews: []*review{}}, &plan{}, &ending{}
		err := rows.Scan(&owner, &a.Name, &a.started, &a.Open, &steps, &p.Current, &e.Kind, &e.Text, &e.At,
			&a.Question, &a.Asked, &a.Reachable, &a.Elsewhere)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(steps), &p.Steps); err != nil {
			return err
		}
		if p.Current > 0 {
			a.Plan = p
		}
		if e.Kind != "" {
			a.Ending = e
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

// addCalls gives the agent of each task what waits for the user, besides its reports.
func addCalls(ctx context.Context, tx *sql.Tx, byID map[int64]*task) error {
	if err := errors.Join(addPrompts(ctx, tx, byID), addReviews(ctx, tx, byID)); err != nil {
		return err
	}
	for _, t := range byID {
		t.Calls = t.Agent != nil && (len(t.Agent.Prompts) > 0 || len(t.Agent.Reviews) > 0 || t.Agent.Elsewhere > 0)
	}
	return nil
}

// --- the project of a folder

// moveTask puts a task into the project of a folder, and returns that project.
func (s *store) moveTask(ctx context.Context, id int64, folder string) (string, error) {
	var project string
	err := s.write(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, "SELECT project FROM tasks WHERE id = ?", id).Scan(&project)
		if errors.Is(err, sql.ErrNoRows) {
			return badRequestError("no such task")
		}
		if err != nil {
			return err
		}
		if project, err = projectOf(ctx, tx, folder, project); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE tasks SET project = ? WHERE id = ?", project, id)
		return err
	})
	return project, err
}

// freeFirstProject takes away a folder that an older version gave to the first project.
// The tasks that had a session there go to the project of that folder.
func (s *store) freeFirstProject(ctx context.Context) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var folder string
		err := tx.QueryRowContext(ctx, "SELECT folder FROM projects WHERE name = ?", firstProject).Scan(&folder)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if isDir(folder) {
			project, err := projectOf(ctx, tx, folder, "")
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE tasks SET project = ? WHERE project = ?
				AND EXISTS (SELECT 1 FROM starts WHERE task = tasks.id AND session != '')`, project, firstProject)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM projects WHERE name = ?", firstProject)
		return err
	})
}

// projectOf returns the project that lives in a folder or in the root of its repo. When there is none, one gets that root:
// own, the project of the task that the folder was given for, if it needs a folder, or else one named after the root.
func projectOf(ctx context.Context, tx *sql.Tx, folder, own string) (string, error) {
	var names []string
	folders := map[string]string{}
	err := each(ctx, tx, `SELECT name, folder FROM projects
		ORDER BY (SELECT max(id) FROM tasks WHERE project = projects.name) DESC, name`, func(rows *sql.Rows) error {
		var name, at string
		if err := rows.Scan(&name, &at); err != nil {
			return err
		}
		if name != firstProject {
			names, folders[name] = append(names, name), at
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	root := repoRoot(folder)
	for _, wanted := range []string{folder, root} {
		// several projects may share a folder in a store of an older version
		for _, name := range append([]string{own}, names...) {
			if sameFolder(folders[name], wanted) {
				return name, nil
			}
		}
	}
	// a project whose folder is gone has moved
	free := func(name string) bool { return name != "" && name != firstProject && !isDir(folders[name]) }
	if !free(own) {
		own = newName(root, free)
	}
	_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO projects (name, folder) VALUES (?, ?)", own, root)
	return own, err
}

// newName names a project after its folder, with as many of the folders above it as it takes to be free.
func newName(folder string, free func(string) bool) string {
	var name string
	for {
		if part := strings.Trim(notInName.ReplaceAllString(filepath.Base(folder), "-"), "-."); part != "" {
			name = strings.TrimSuffix(part+"-"+name, "-")
			if free(name) {
				return name
			}
		}
		above := filepath.Dir(folder)
		if above == folder {
			break
		}
		folder = above
	}
	for i := 2; ; i++ {
		if numbered := fmt.Sprintf("%s-%d", cmp.Or(name, "project"), i); free(numbered) {
			return numbered
		}
	}
}

// repoRoot returns the root of the repo that a folder is in, or the folder itself.
func repoRoot(folder string) string {
	home := os.Getenv("HOME")
	for at := folder; at != filepath.Dir(at); at = filepath.Dir(at) {
		// a home folder may be a repo of settings, and the projects in it are no part of that
		if sameFolder(at, home) {
			break
		}
		// it is a file in a worktree and in a submodule
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil { //nolint:gosec // the user may name any folder
			return at
		}
	}
	return folder
}

// sameFolder also knows a folder by another spelling. One that doesn't exist is never the same.
func sameFolder(a, b string) bool {
	first, firstErr := os.Stat(a)   //nolint:gosec // the user may name any folder
	second, secondErr := os.Stat(b) //nolint:gosec // the user may name any folder
	return firstErr == nil && secondErr == nil && os.SameFile(first, second)
}

// --- the sessions of a task

// work is what a start needs to know about a task.
type work struct {
	project, folder, state string
	// session is the newest one that was opened for the task, by the start with that number; "" when there is none
	session string
	process process
	start   int64
}

func (s *store) work(ctx context.Context, id int64) (work, error) {
	var w work
	err := s.db.QueryRowContext(ctx, `SELECT t.project, t.state, coalesce(p.folder, ''), coalesce(s.session, ''), coalesce(s.id, 0),
		coalesce(s.pid, 0), coalesce(s.born, 0) FROM tasks t
		LEFT JOIN projects p ON p.name = t.project LEFT JOIN starts s ON s.task = t.id AND s.session != ''
		WHERE t.id = ? ORDER BY s.id DESC LIMIT 1`, id).
		Scan(&w.project, &w.state, &w.folder, &w.session, &w.start, &w.process.pid, &w.process.born)
	if errors.Is(err, sql.ErrNoRows) {
		return w, badRequestError("no such task")
	}
	return w, err
}

// claimStart returns the number of a new start. One that is still under way, maybe by a server that was replaced, keeps its claim.
func (s *store) claimStart(ctx context.Context, id int64, c choice) (int64, error) {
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
		return tx.QueryRowContext(ctx, "INSERT INTO starts (task, agent, model, effort, created) VALUES (?, ?, ?, ?, ?) RETURNING id",
			id, c.agent, c.model, c.effort, now()).Scan(&start)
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
func (s *store) takeStart(ctx context.Context, start int64, session, pane string, own process) (*task, error) {
	t := &task{Agent: &agent{}}
	err := s.write(ctx, func(tx *sql.Tx) error {
		// a newer start of the same task has taken over
		err := tx.QueryRowContext(ctx, `UPDATE starts SET used = ?, session = ?, pane = ?, pid = ?, born = ?
			WHERE id = ? AND used IS NULL AND ended IS NULL
			AND NOT EXISTS (SELECT 1 FROM starts newer WHERE newer.task = starts.task AND newer.id > starts.id)
			RETURNING task, agent, model, effort`,
			now(), session, pane, own.pid, own.born, start).Scan(&t.ID, &t.Agent.Name, &t.Agent.model, &t.Agent.effort)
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
		if _, err := settle(ctx, tx, t.ID); err != nil {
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

// running is a start whose agent runs, or ran.
type running struct {
	// agent is the name of its program, and conversation the one that its hooks noted last
	agent, conversation string
	id, task            int64
	// pid is 0 when the process is not known
	pid int
	// newest is false when a later start has taken the task over
	newest bool
}

const selectRunning = `SELECT id, task, agent, conversation, pid,
	id = (SELECT max(id) FROM starts newer WHERE newer.task = starts.task AND newer.session != '') FROM starts `

func (r *running) scan(row *sql.Row) error {
	return row.Scan(&r.id, &r.task, &r.agent, &r.conversation, &r.pid, &r.newest)
}

// inPane returns the start whose agent runs in that pane.
func inPane(ctx context.Context, tx *sql.Tx, session, pane string) (running, error) {
	var own running
	err := own.scan(tx.QueryRowContext(ctx, selectRunning+"WHERE session = ? AND pane = ? AND used IS NOT NULL ORDER BY id DESC LIMIT 1",
		session, pane))
	if errors.Is(err, sql.ErrNoRows) {
		err = errNoTask
	}
	return own, err
}

// fromAgent reports whether a hook was called by the agent in that pane itself. A run that the agent starts, like
// `codex exec`, calls the same hooks with the same variables. It also fills in which agent the event comes from.
func (s *store) fromAgent(ctx context.Context, session, pane string, e *turnEvent) (bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	own, err := inPane(ctx, tx, session, pane)
	rollback(tx)
	if err != nil {
		return false, err
	}
	e.agent = own.agent
	if own.pid == 0 {
		return true, nil
	}
	all, err := relatives(ctx)
	if err != nil {
		return false, err
	}
	return runsIn(all, os.Getpid(), own), nil
}

// mayReport refuses a report of another run inside the agent's session.
func (r *running) mayReport(by speaker) error {
	nested := by.agent == codex && r.agent != codex
	// a subagent of Codex has the id of its parent, and a run of its own has another one
	if r.agent == codex && by.agent == codex && r.conversation != "" && by.conversation != r.conversation {
		nested = true
	}
	if nested {
		return userError("Only the agent of this session can report on its task, and this run is not that agent.")
	}
	return nil
}

// addReport saves a report of the agent in that pane, and returns the number of its task.
// The conversation that reports is the one that knows the task from now on.
func (s *store) addReport(ctx context.Context, session, pane string, by speaker, r *report) (int64, error) {
	var own running
	err := s.write(ctx, func(tx *sql.Tx) error {
		var err error
		if own, err = inPane(ctx, tx, session, pane); err != nil {
			return err
		}
		if err := own.mayReport(by); err != nil {
			return err
		}
		if by.conversation != "" && by.agent == own.agent {
			_, err := tx.ExecContext(ctx, "UPDATE starts SET known = ?, conversation = ? WHERE id = ? AND known != ''",
				by.conversation, by.conversation, own.id)
			if err != nil {
				return err
			}
		}
		at := now()
		if err := saveReport(ctx, tx, own, r, at); err != nil {
			return err
		}
		if _, err := settle(ctx, tx, own.task); err != nil {
			return err
		}
		// a session that was closed and brought back is there again
		if err := markSession(ctx, tx, own.id, true); err != nil {
			return err
		}
		if err := clearEnding(ctx, tx, own.id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE tasks SET state = ?, changed = ? WHERE id = ?", r.state(), at, own.task)
		return err
	})
	return own.task, err
}

// saveReport adds a report, or replaces the plan of the start. It refuses a finish while steps are open.
func saveReport(ctx context.Context, tx *sql.Tx, own running, r *report, at float64) error {
	if r.Kind == kindPlan {
		steps, err := json.Marshal(r.plan.Steps)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE starts SET steps = ?, step = ?, question = 0 WHERE id = ?",
			string(steps), r.plan.Current, own.id)
		return err
	}
	if r.Kind == kindFinish {
		if err := needNoOpenSteps(ctx, tx, own.id); err != nil {
			return err
		}
	}
	answers, err := json.Marshal(append([]string{}, r.Answers...))
	if err != nil {
		return err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO reports (task, start, kind, stage, text, answers, recommended, created)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		own.task, own.id, r.Kind, r.Stage, r.Text, string(answers), r.Recommended, at).Scan(&id)
	if err != nil {
		return err
	}
	if r.Kind != kindNeed {
		id = 0
	}
	_, err = tx.ExecContext(ctx, "UPDATE starts SET question = ? WHERE id = ?", id, own.id)
	return err
}

func needNoOpenSteps(ctx context.Context, tx *sql.Tx, start int64) error {
	var p plan
	var steps string
	if err := tx.QueryRowContext(ctx, "SELECT steps, step FROM starts WHERE id = ?", start).Scan(&steps, &p.Current); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(steps), &p.Steps); err != nil {
		return err
	}
	// a finish completes the current step
	open := p.Steps[p.Current:]
	if len(open) == 0 {
		return nil
	}
	return userError("These steps are still open: " + strings.Join(open, "; ") +
		". Do them, or send the plan again without them. " + reportForm(kindPlan))
}

// --- a turn that ended without a report

func clearEnding(ctx context.Context, tx *sql.Tx, start int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE starts SET ending = '', ending_text = '', ending_at = 0, marked = 0, halted = 0
		WHERE id = ?`, start)
	return err
}

// beginTurn forgets how the last turn of the agent in that pane ended.
func (s *store) beginTurn(ctx context.Context, session, pane, conversation string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		// a conversation that doesn't know the task says nothing about it
		if knows, err := noteConversation(ctx, tx, own, conversation, false); err != nil || !knows {
			return err
		}
		return forgetEnding(ctx, tx, own, stateLeft)
	})
}

// forgetEnding takes a mark back, and gives the task that state if the mark had changed it.
func forgetEnding(ctx context.Context, tx *sql.Tx, own running, state string) error {
	_, err := tx.ExecContext(ctx, `UPDATE tasks SET state = ?, changed = ? WHERE id = ? AND state = 'needs'
		AND EXISTS (SELECT 1 FROM starts WHERE id = ? AND marked)`, state, now(), own.task, own.id)
	if err != nil {
		return err
	}
	return clearEnding(ctx, tx, own.id)
}

// endTurn notes how a turn of the agent in that pane ended.
func (s *store) endTurn(ctx context.Context, session, pane, conversation, kind, text string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		if knows, err := noteConversation(ctx, tx, own, conversation, false); err != nil || !knows {
			return err
		}
		var halted float64
		if kind == endInterrupted || kind == endError {
			halted = now()
		}
		if _, err := tx.ExecContext(ctx, "UPDATE starts SET halted = ? WHERE id = ?", halted, own.id); err != nil {
			return err
		}
		return end(ctx, tx, own, kind, text)
	})
}

// agentGone notes that the process of a start's agent is gone.
func (s *store) agentGone(ctx context.Context, start int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var own running
		if err := own.scan(tx.QueryRowContext(ctx, selectRunning+"WHERE id = ?", start)); err != nil {
			return err
		}
		if err := errors.Join(end(ctx, tx, own, endGone, ""), settleAll(ctx, tx, start)); err != nil {
			return err
		}
		_, err := settle(ctx, tx, own.task)
		return err
	})
}

// markUnstarted marks the tasks whose Codex began before that time and has given no sign since.
// Its hooks speak up as soon as it works, so it asks something first, or it has no plugin that knows TaskHub.
func (s *store) markUnstarted(ctx context.Context, before float64) error {
	const silent = `FROM starts JOIN tasks ON tasks.id = starts.task WHERE agent = 'codex' AND used < ? AND known = '' AND ending = ''
		AND ended IS NULL AND state = 'left' AND NOT EXISTS (SELECT 1 FROM reports WHERE start = starts.id) `
	var found int
	// the server looks all the time, and a look that finds nothing must not lock the store
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) "+silent, before).Scan(&found); err != nil || found == 0 {
		return err
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		for range found {
			var own running
			err := tx.QueryRowContext(ctx, `SELECT starts.id, task, starts.id = (SELECT max(id) FROM starts newer
				WHERE newer.task = starts.task AND newer.session != '') AS newest `+silent+"AND newest ORDER BY starts.id LIMIT 1", before).
				Scan(&own.id, &own.task, &own.newest)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if err := end(ctx, tx, own, endUnstarted, "Open its session: it may ask you something there."); err != nil {
				return err
			}
		}
		return nil
	})
}

// end notes an ending, unless the state of the task already says what comes next.
func end(ctx context.Context, tx *sql.Tx, own running, kind, text string) error {
	var state string
	var marked bool
	err := tx.QueryRowContext(ctx, "SELECT t.state, s.marked FROM starts s JOIN tasks t ON t.id = s.task WHERE s.id = ?", own.id).
		Scan(&state, &marked)
	if err != nil {
		return err
	}
	var counts bool
	switch state {
	case stateLeft:
		counts = own.newest
	case stateNeeds:
		// a question of the agent stays, an earlier mark is replaced; nobody can answer a question that was cleared
		counts = own.newest && (marked || kind == endCleared)
	case stageWaiting:
		// a quiet end is what the agent announced with this stage
		counts = own.newest && kind != endSilent && kind != endBackground
	}
	if !counts && kind != endGone {
		return nil
	}
	at, next := now(), stateNeeds
	if kind == endBackground {
		next = stateLeft
	}
	_, err = tx.ExecContext(ctx, "UPDATE starts SET ending = ?, ending_text = ?, ending_at = ?, marked = ? WHERE id = ?",
		kind, text, at, counts && next == stateNeeds, own.id)
	if err != nil || !counts {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE tasks SET state = ?, changed = ? WHERE id = ?", next, at, own.task)
	return err
}

// watched is an agent whose process the server looks for.
type watched struct {
	session string
	process process
	start   int64
}

// watched returns the agents that were there at the last look.
func (s *store) watched(ctx context.Context) ([]watched, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, session, pid, born FROM starts WHERE pid > 0 AND ending != ?", endGone)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var all []watched
	for rows.Next() {
		var w watched
		if err := rows.Scan(&w.start, &w.session, &w.process.pid, &w.process.born); err != nil {
			return nil, err
		}
		all = append(all, w)
	}
	return all, rows.Err()
}
