package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func (b *sandbox) store(steps [][]string) *store {
	b.Helper()
	st, err := openStore(b.Context(), b.db, steps)
	b.ok(err)
	b.Cleanup(func() { _ = st.db.Close() })
	return st
}

func (b *sandbox) add(st *store, key string) int64 {
	b.Helper()
	id, err := st.addTask(b.Context(), key, "t", "web", "")
	b.ok(err)
	return id
}

// addOld makes a store of an older version with one task in it.
func (b *sandbox) addOld(version int) {
	b.Helper()
	st := b.store(migrations()[:version])
	// addTask also writes to the drafts, whose table had another form
	b.ok(st.write(b.Context(), func(tx *sql.Tx) error {
		_, err := insertTask(b.Context(), tx, "a", "t", "web")
		return err
	}))
}

func (b *sandbox) snapshot(st *store) *snapshot {
	b.Helper()
	snap, err := st.snapshot(b.Context())
	b.ok(err)
	return snap
}

// sql runs statements on the store past the code under test.
func (b *sandbox) sql(statements ...string) {
	b.Helper()
	db, err := sql.Open("sqlite3", "file:"+b.db)
	b.ok(err)
	defer func() { _ = db.Close() }()
	for _, statement := range statements {
		_, err := db.ExecContext(b.Context(), statement) //nolint:gosec // statements of the test
		b.ok(err)
	}
}

func (b *sandbox) wantNewer(err error) {
	b.Helper()
	if told := userError(""); !errors.As(err, &told) || !strings.Contains(err.Error(), "newer taskhub") {
		b.Errorf("got %v, want a refusal of a newer store", err)
	}
}

func TestNumbersAreNeverReused(t *testing.T) {
	b := newSandbox(t)
	st := b.store(migrations())
	for i, key := range []string{"a", "b", "c"} {
		equal(t, "number", b.add(st, key), int64(i+1))
	}
	b.sql("DELETE FROM tasks WHERE id = 3")
	equal(t, "number after a delete", b.add(st, "d"), 4)
}

func TestARepeatedSaveMakesOneTaskAndOneNote(t *testing.T) {
	b := newSandbox(t)
	st := b.store(migrations())
	first := b.add(st, "a")
	equal(t, "number", b.add(st, "a"), first)
	b.ok(st.addNote(t.Context(), "n", 1, "hi"))
	b.ok(st.addNote(t.Context(), "n", 1, "hi"))
	snap := b.snapshot(st)
	if len(snap.Tasks) != 1 || len(snap.Tasks[0].Notes) != 1 || snap.Tasks[0].Notes[0].Text != "hi" {
		t.Errorf("got %s", toJSON(t, snap))
	}
}

const writes = 25

// parallelWriter is one of the processes of TestParallelWritersLoseNothing.
func parallelWriter(path, name string) error {
	ctx := context.Background()
	st, err := openStore(ctx, path, migrations())
	if err != nil {
		return err
	}
	for i := range writes {
		id, err := st.addTask(ctx, fmt.Sprintf("%s-%d", name, i), "t", "web", "")
		if err != nil {
			return err
		}
		if err := st.addNote(ctx, fmt.Sprintf("%s-%d", name, i), id, "x"); err != nil {
			return err
		}
		if _, err := st.addTask(ctx, fmt.Sprintf("shared-%d", i), "t", "web", ""); err != nil {
			return err
		}
	}
	return nil
}

func TestParallelWritersLoseNothing(t *testing.T) {
	b := newSandbox(t)
	st := b.store(migrations())
	t.Setenv("TASKHUB_TEST_AS", "writer")
	var writers []*exec.Cmd
	for i := range 4 {
		w := b.process(b.db, fmt.Sprint(i))
		b.ok(w.Start())
		writers = append(writers, w)
	}
	for _, w := range writers {
		if err := w.Wait(); err != nil {
			t.Error(err)
		}
	}
	notes, snap := 0, b.snapshot(st)
	for _, task := range snap.Tasks {
		notes += len(task.Notes)
	}
	equal(t, "tasks and notes", []int{len(snap.Tasks), notes}, []int{len(writers)*writes + writes, len(writers) * writes})
}

func TestAnOlderStoreMovesUp(t *testing.T) {
	b := newSandbox(t)
	older := b.store(migrations())
	b.add(older, "a")
	newer := b.store(append(migrations(), []string{"ALTER TABLE tasks ADD COLUMN agent TEXT"}))
	b.sql("UPDATE tasks SET agent = 'x'")
	equal(t, "tasks", len(b.snapshot(newer).Tasks), 1)
	b.add(newer, "b")
	before := b.read(b.db)
	// the server that still runs the older code must not write either
	_, err := older.addTask(t.Context(), "c", "t", "web", "")
	b.wantNewer(err)
	if b.read(b.db) != before {
		t.Error("the refused write changed the store")
	}
}

func TestAnAgentOfVersion2CanStillReport(t *testing.T) {
	b := newSandbox(t)
	b.addOld(2)
	b.sql("INSERT INTO starts (task, agent, session, pane, created, used) VALUES (1, 'claude', 's', 'p', 1, 2)",
		`INSERT INTO reports (task, start, kind, stage, text, answers, recommended, created)
			VALUES (1, 1, 'stage', 'planning', 'Before', '[]', -1, 3)`)
	st := b.store(migrations())
	got := b.snapshot(st).Tasks[0].Agent
	if got.Last.Text != "Before" || got.Plan != nil || got.Ending != nil || !got.Open {
		t.Errorf("got %s", toJSON(t, got))
	}
	all, err := st.watched(t.Context())
	b.ok(err)
	equal(t, "watched agents", len(all), 0)
	_, err = st.addReport(t.Context(), "s", "p", speaker{}, &report{Kind: kindFinish, Text: "After"})
	b.ok(err)
	equal(t, "state", b.snapshot(st).Tasks[0].State, "done")
}

func TestAFailedStepChangesNothing(t *testing.T) {
	b := newSandbox(t)
	b.add(b.store(migrations()), "a")
	before := b.read(b.db)
	if _, err := openStore(t.Context(), b.db, append(migrations(), []string{"CREATE TABLE x (a)", "nonsense"})); err == nil {
		t.Error("the broken step passed")
	}
	if b.read(b.db) != before {
		t.Error("the failed step changed the store")
	}
}

func TestANewerStoreIsRefusedUnchanged(t *testing.T) {
	b := newSandbox(t)
	b.sql("CREATE TABLE future (x)", "PRAGMA user_version = 99")
	before := b.read(b.db)
	_, err := openStore(t.Context(), b.db, migrations())
	b.wantNewer(err)
	if b.read(b.db) != before {
		t.Error("the store was changed")
	}
}

func TestAStoreOfThePrototypeOpens(t *testing.T) {
	b := newSandbox(t)
	b.write(b.db, b.read(filepath.Join("testdata", "prototype.db")))
	st := b.store(migrations())
	snap := b.snapshot(st)
	var got []string
	for _, task := range snap.Tasks {
		if task.Changed < 1.7e9 {
			t.Errorf("#%d changed at %v", task.ID, task.Changed)
		}
		got = append(got, fmt.Sprintf("%d|%s|%s|%s|%d", task.ID, task.Title, task.Project, task.State, len(task.Notes)))
	}
	equal(t, "tasks", got, []string{"3|Button überlaps the footer <b>|web|left|0",
		"2|Answer the customer about the export|support|needs|0", "1|Write the release notes|web|done|2"})
	equal(t, "note", snap.Tasks[2].Notes[1].Text, "second line\nof a note")
	equal(t, "drafts", snap.Drafts, map[string]string{"new": "half a ta", "note:2": "half a no"})
	equal(t, "the next number", b.add(st, "k4"), 4)
	equal(t, "a key of the prototype", b.add(st, "k1"), 1)
	equal(t, "the version", b.version(), len(migrations()))
}

func (b *sandbox) version() int {
	b.Helper()
	db, err := sql.Open("sqlite3", "file:"+b.db)
	b.ok(err)
	defer func() { _ = db.Close() }()
	var version int
	b.ok(db.QueryRowContext(b.Context(), "PRAGMA user_version").Scan(&version))
	return version
}

// schema returns how the tables of the store were made, without the layout of the statements.
func (b *sandbox) schema() []string {
	b.Helper()
	db, err := sql.Open("sqlite3", "file:"+b.db)
	b.ok(err)
	defer func() { _ = db.Close() }()
	found, err := db.QueryContext(b.Context(), "SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY name")
	b.ok(err)
	defer func() { _ = found.Close() }()
	var made []string
	for found.Next() {
		var statement string
		b.ok(found.Scan(&statement))
		made = append(made, strings.Join(strings.Fields(statement), " "))
	}
	b.ok(found.Err())
	return made
}

func TestTheFirstMigrationIsAsReleased(t *testing.T) {
	b := newSandbox(t)
	b.write(b.db, b.read(filepath.Join("testdata", "prototype.db")))
	equal(t, "the version of the fixture", b.version(), 1)
	released := b.schema()
	b.ok(os.Remove(b.db))
	b.store(migrations()[:1])
	equal(t, "schema", b.schema(), released)
}

func TestADeletedStoreIsNotWrittenTo(t *testing.T) {
	b := newSandbox(t)
	st := b.store(migrations())
	b.add(st, "a")
	b.ok(os.Remove(b.db))
	if _, err := st.addTask(t.Context(), "b", "t", "web", ""); err == nil {
		t.Error("the task went into a deleted file")
	}
}

func TestAStorePathWithSpecialCharacters(t *testing.T) {
	b := newSandbox(t)
	b.db = filepath.Join(b.data, "a b?c#d%20.db")
	b.add(b.store(migrations()), "a")
	if _, err := os.Stat(b.db); err != nil {
		t.Error(err)
	}
	equal(t, "tasks after a reopen", len(b.snapshot(b.store(migrations())).Tasks), 1)
}

// dirs makes folders in the home folder.
func (b *sandbox) dirs(names ...string) {
	b.Helper()
	for _, name := range names {
		b.ok(os.MkdirAll(filepath.Join(os.Getenv("HOME"), name), privateDir)) //nolint:gosec // a folder of the test
	}
}

func TestAFolderLeadsToItsProject(t *testing.T) {
	for _, c := range []struct {
		what, own, folder, project string
		// saved are the folders that projects have before, and want is the one that the project has after
		saved map[string]string
		want  string
	}{
		{what: "a repo", own: "general", folder: "src/api", project: "api", want: "src/api"},
		{what: "a folder in a repo", own: "general", folder: "src/api/in/side", project: "api", want: "src/api"},
		{what: "a worktree", own: "general", folder: "tree/in", project: "tree", want: "tree"},
		{what: "a folder outside a repo", own: "general", folder: "plain/in", project: "in", want: "plain/in"},
		{what: "a known repo with another name", own: "general", folder: "src/api/in", project: "backend",
			saved: map[string]string{"backend": "src/api"}, want: "src/api"},
		{what: "a known folder in a repo", own: "general", folder: "src/api/in", project: "part",
			saved: map[string]string{"part": "src/api/in", "api": "src/api"}, want: "src/api/in"},
		{what: "another spelling", own: "general", folder: "link", project: "backend",
			saved: map[string]string{"backend": "src/api"}, want: "src/api"},
		{what: "a named project without a folder", own: "mine", folder: "src/api/in", project: "mine", want: "src/api"},
		{what: "a named project whose folder is gone", own: "mine", folder: "src/api", project: "mine",
			saved: map[string]string{"mine": "gone"}, want: "src/api"},
		{what: "a named project, but the folder is known", own: "mine", folder: "src/api", project: "backend",
			saved: map[string]string{"backend": "src/api"}, want: "src/api"},
		{what: "a task that changes its project", own: "web", folder: "src/api", project: "api",
			saved: map[string]string{"web": "web"}, want: "src/api"},
		{what: "a repo that moved", own: "general", folder: "src/api", project: "api",
			saved: map[string]string{"api": "gone"}, want: "src/api"},
		{what: "a name that is taken", own: "general", folder: "src/api", project: "src-api",
			saved: map[string]string{"api": "work/api"}, want: "src/api"},
		{what: "a name that is taken twice", own: "general", folder: "src/api", project: "home-src-api",
			saved: map[string]string{"api": "work/api", "src-api": "web"}, want: "src/api"},
		{what: "a name that @ can't hold", own: "general", folder: ".my (new) web", project: "my-new-web", want: ".my (new) web"},
		{what: "the name of no project", own: "general", folder: "src/general", project: "src-general", want: "src/general"},
		{what: "a shared folder, own project first", own: "b", folder: "src/api", project: "b",
			saved: map[string]string{"a": "src/api", "b": "src/api", "c": "src/api"}, want: "src/api"},
		{what: "a shared folder, then the newest task", own: "general", folder: "src/api", project: "b",
			saved: map[string]string{"a": "src/api", "b": "src/api", "c": "src/api"}, want: "src/api"},
	} {
		t.Run(c.what, func(t *testing.T) {
			b := newSandbox(t)
			home := os.Getenv("HOME")
			// the home folder is a repo too
			b.dirs(".git", "src/api/.git", "src/api/in/side", "work/api/.git", "src/general/.git",
				"plain/in", "web", ".my (new) web", "tree/in")
			b.write(filepath.Join(home, "tree", ".git"), "gitdir: elsewhere")
			b.ok(os.Symlink(filepath.Join(home, "src", "api"), filepath.Join(home, "link")))
			st := b.store(migrations())
			for name, folder := range c.saved {
				b.sql("INSERT INTO projects (name, folder) VALUES ('" + name + "', '" + filepath.Join(home, folder) + "')")
			}
			for i, project := range []string{"b", c.own, c.own} {
				_, err := st.addTask(t.Context(), fmt.Sprint(i), "t", project, "")
				b.ok(err)
			}
			got, err := st.moveTask(t.Context(), 2, filepath.Join(home, c.folder))
			b.ok(err)
			snap := b.snapshot(st)
			equal(t, "project", got, c.project)
			equal(t, "folder", snap.Folders[c.project], filepath.Join(home, c.want))
			equal(t, "projects of the tasks", []string{snap.Tasks[2].Project, snap.Tasks[1].Project, snap.Tasks[0].Project},
				[]string{"b", c.project, c.own})
			for name, folder := range c.saved {
				if name != c.project {
					equal(t, "the folder of "+name, snap.Folders[name], filepath.Join(home, folder))
				}
			}
			if _, there := snap.Folders[firstProject]; there {
				t.Error("the tasks without a project got a folder")
			}
		})
	}
}
