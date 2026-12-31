// TaskHub keeps a list of everything the user has to do, as a page in a sidebar row of agterm.
//
// One binary holds the store, the server and the page. The shortcut and agterm start the server when it is needed.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"syscall"
	"time"
)

const (
	installLine = "go install github.com/parMaster/claude-dlc/taskhub@latest"
	exitUsage   = 2

	// This variable names another store folder, which gets a server and a row of its own.
	dataVariable = "TASKHUB_DATA"

	// Only the user can read the store.
	privateUmask = 0o077
	privateFile  = 0o600
	privateDir   = 0o700
)

const usage = `TaskHub: a list of everything you have to do, as a page in a sidebar row of agterm.

  taskhub setup      create the store folder, add the hook and keymap lines, open TaskHub
  taskhub open       agterm's "TaskHub" command: show TaskHub, or go back when it already has the focus
  taskhub launched   agterm's app.launched hook: start the server, replace the row agterm restored
  taskhub serve      the server itself, started by the commands above

Any session can add a task to TaskHub. It is only added, never started:

  taskhub add "<folder>" <<'TASK'
  The title, in one line
  Notes below it, if there are any
  TASK

An agent that TaskHub started reports on its task with these. The text comes in through a quoted heredoc:

  taskhub stage <name>   what it is doing: analyzing, planning, implementing, reviewing, finalizing or waiting
  taskhub need           a question to the user, with an answer per line at the end: "- " or, if recommended, "* "
  taskhub plan <number>  the steps of the task, one per line, and the number of the one it is at
  taskhub finish         the task is done, with this result; refused while later steps are open

  taskhub agent <start number>   the command of a session that TaskHub opens; it becomes the agent
  taskhub turn                   for the agterm plugin's hooks in that session: a turn began or ended, as JSON
  taskhub deliver <how>          for the same hooks: print what the user wrote to the agent on the page, once
  taskhub prompt                 for the same hooks: show a permission prompt on the task, wait, print the user's answer
  taskhub review                 for the plugin's webrev.py in that session: show on the task that a page waits for the user

  <data> is $TASKHUB_DATA if that is set, for a test build with tasks of its own.
  <data>/tasks.db     the store: tasks, notes and half-written text
  <data>/server.json   port and secret of the running server
  <data>/server.lock   held by the running server; the system frees it when the process dies
  <data>/theme.json    agterm's colors, for the page on a tablet
  <data>/server.log    why the last server did not start

Version: %s
Update:  %s
`

// userError is something to tell the user in one line.
type userError string

func (e userError) Error() string { return string(e) }

// hub is what the commands work with; tests replace parts of it.
type hub struct {
	in  io.Reader
	out io.Writer
	// binary is the path of this program
	binary func() (string, error)
	// codeVersion is a fingerprint of a binary, which holds the server's code and its page
	codeVersion func(binary string) (string, error)
	// codeLife is how long a page can swap its code for the secret
	codeLife time.Duration
	// lockWait gives a replaced server a moment to let go of the lock
	lockWait time.Duration
	// umask is the user's own, for the agent
	umask int
}

func newHub(in io.Reader, out io.Writer) *hub {
	const codeLife, lockWait = 30 * time.Second, 5 * time.Second
	return &hub{in: in, out: out, binary: os.Executable, codeVersion: fingerprint, codeLife: codeLife, lockWait: lockWait}
}

// say tells the user something on standard output.
func (h *hub) say(parts ...any) { _, _ = fmt.Fprintln(h.out, parts...) }

// command returns what a name stands for, or nil.
// The plugin and agterm call commands by name and update separately, so a name never goes away.
func (h *hub) command(name string) func(context.Context) error {
	switch name { // those with arguments are in withArguments
	case "setup":
		return h.setup
	case "open":
		return h.open
	case "launched":
		return h.launched
	case "serve":
		return h.serve
	case "turn":
		return h.turn
	case "prompt":
		return h.prompt
	case "review":
		return h.review
	}
	return nil
}

// withArguments returns what a command that checks its own arguments stands for, or nil.
func (h *hub) withArguments(name string, args []string) func(context.Context) error {
	switch name {
	case kindStage, kindNeed, kindFinish, kindPlan:
		return func(ctx context.Context) error { return h.report(ctx, name, args) }
	case "deliver":
		return func(ctx context.Context) error { return h.deliver(ctx, args) }
	case "add":
		return func(ctx context.Context) error { return h.add(ctx, args) }
	case "agent":
		return func(ctx context.Context) error { return h.agent(ctx, args) }
	}
	return nil
}

func showUsage(stderr io.Writer) int {
	version := "unknown"
	if info, ok := debug.ReadBuildInfo(); ok {
		version = info.Main.Version
	}
	_, _ = fmt.Fprintf(stderr, usage, version, installLine)
	return exitUsage
}

func (h *hub) run(ctx context.Context, args []string, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		return showUsage(stderr)
	}
	command := h.withArguments(args[0], args[1:])
	if command == nil {
		command = h.command(args[0])
		if command == nil {
			_, _ = fmt.Fprintf(stderr, "This taskhub has no command %q. Update it: %s\n", args[0], installLine)
			return exitUsage
		}
		if len(args) > 1 {
			return showUsage(stderr)
		}
	}
	err := command(ctx)
	if err == nil {
		return 0
	}
	if told := userError(""); errors.As(err, &told) {
		_, _ = fmt.Fprintln(stderr, told)
	} else {
		_, _ = fmt.Fprintln(stderr, "TaskHub failed:", err)
	}
	if args[0] == "launched" {
		// agterm shows a banner for a failing hook, and the next press of the shortcut says what is wrong
		return 0
	}
	return 1
}

func fingerprint(binary string) (string, error) {
	f, err := os.Open(binary) //nolint:gosec // the path of this program
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	digest := sha256.New()
	if _, err := io.Copy(digest, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func dataDir() string {
	if data := os.Getenv(dataVariable); data != "" {
		return data
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(os.Getenv("HOME"), ".local", "state")
	}
	return filepath.Join(state, "claude-dlc", "tasks")
}

func isDir(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // the user's own folders
	return err == nil && info.IsDir()
}

func main() {
	// the SQLite driver creates its side files with the umask, not with the mode of the store
	old := syscall.Umask(privateUmask)
	h := newHub(os.Stdin, os.Stdout)
	h.umask = old
	os.Exit(h.run(context.Background(), os.Args[1:], os.Stderr))
}
