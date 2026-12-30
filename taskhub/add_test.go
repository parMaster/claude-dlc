package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddPutsATaskOnTheList(t *testing.T) {
	b := newAgent(t)
	b.dirs("src/shop/.git", "src/shop/my api")
	b.post(b.info, "/api/draft", object{"name": "new", "text": "half"})
	b.calls("")
	code, out, err := b.report("\n Fix the export \n\n  - "+nasty+"\n  - second\n", "add", "~/src/shop/my api")
	if code != 0 || out != "Added task #2 to the project shop. It is not started.\n" || err != "" {
		t.Fatalf("got %d %q %q", code, out, err)
	}
	got := b.tasks(b.info)
	equal(t, "title, project and state", []string{got.Tasks[0].Title, got.Tasks[0].Project, got.Tasks[0].State},
		[]string{"Fix the export", "shop", "left"})
	equal(t, "notes", len(got.Tasks[0].Notes), 1)
	equal(t, "the note", got.Tasks[0].Notes[0].Text, "  - "+nasty+"\n  - second")
	equal(t, "folder", got.Folders["shop"], "~/src/shop")

	// it only adds
	if got.Tasks[0].Agent != nil || len(b.opened()) != 0 || strings.Contains(strings.Join(b.calls(""), "\n"), "session new") {
		t.Error("the task was started")
	}
	// what the user is typing stays, and still goes where the page said
	equal(t, "drafts", got.Drafts, map[string]string{"new": "half"})
	equal(t, "the project of the next task", got.Project, "web")

	// the same text again is another task, and notes are optional
	b.mustReport("Fix the export", "add", "~/src/shop")
	equal(t, "tasks", len(b.tasks(b.info).Tasks), 3)
	equal(t, "notes", len(b.task().Notes), 0)
	b.post(b.info, "/api/start", object{"task": 3})
	equal(t, "sessions after a start by the user", len(b.opened()), 1)
}

func TestAddTakesTheFolderItRunsIn(t *testing.T) {
	b := newSandbox(t)
	b.dirs("src/shop/.git", "src/shop/api")
	st := b.store(migrations())
	t.Chdir(filepath.Join(os.Getenv("HOME"), "src", "shop"))
	for _, folder := range []string{".", "api", filepath.Join(os.Getenv("HOME"), "src", "shop")} {
		b.hub.in = strings.NewReader("t")
		if code, _, err := b.run("add", folder); code != 0 {
			t.Fatal(folder, err)
		}
		equal(t, folder, b.snapshot(st).Tasks[0].Project, "shop")
	}
	// without a task of the user, the page keeps its first project
	equal(t, "the project of the next task", b.snapshot(st).Project, firstProject)
}

func TestAWrongAddChangesNothing(t *testing.T) {
	b := newAgent(t)
	before := b.read(b.db)
	for _, c := range []struct {
		text, part string
		args       []string
	}{
		{"t", "Use: taskhub add", []string{"add"}}, {"t", "Use: taskhub add", []string{"add", ""}},
		{"t", "Use: taskhub add", []string{"add", "~/my web", "Fix it"}}, {" \n", "Use: taskhub add", []string{"add", "~/my web"}},
		{"\xff", "Use: taskhub add", []string{"add", "~/my web"}},
		{strings.Repeat("x", maxReport+1), "too long", []string{"add", "~/my web"}},
		{"t", "no folder ~/nowhere", []string{"add", "~/nowhere"}},
	} {
		code, out, err := b.report(c.text, c.args...)
		if code != 1 || out != "" || !strings.Contains(err, c.part) || strings.Count(err, "\n") != 1 {
			t.Errorf("%v: got %d %q %q", c.args, code, out, err)
		}
	}
	if b.read(b.db) != before {
		t.Error("a refused task changed the store")
	}
}

func TestAddNeedsAList(t *testing.T) {
	b := newSandbox(t)
	b.hub.in = strings.NewReader("t")
	if code, _, err := b.run("add", b.dir); code != 1 || !strings.Contains(err, "taskhub setup") {
		t.Errorf("got %d %q", code, err)
	}
	if _, err := os.Stat(b.db); err == nil {
		t.Error("it created a store")
	}
}
