// Taskhub keeps a list of everything the user has to do, as a page in a sidebar row of agterm.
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

	// Only the user can read the store.
	privateUmask = 0o077
	privateFile  = 0o600
	privateDir   = 0o700
)

const usage = `Tasks: a list of everything you have to do, as a page in a sidebar row of agterm.

  taskhub setup      create the store folder, add the hook and keymap lines, open the list
  taskhub open       agterm's "Tasks" command: show the list, or go back when it already has the focus
  taskhub launched   agterm's app.launched hook: start the server, replace the row agterm restored
  taskhub serve      the server itself, started by the commands above

  <data>/tasks.db      the store: tasks, notes and half-written text
  <data>/server.json   port and secret of the running server
  <data>/server.lock   held by the running server; the system frees it when the process dies
  <data>/server.log    why the last server did not start

Version: %s
Update:  %s
`

// userError is something to tell the user in one line.
type userError string

func (e userError) Error() string { return string(e) }

// hub is what the commands work with; tests replace parts of it.
type hub struct {
	out io.Writer
	// binary is the path of this program
	binary func() (string, error)
	// codeVersion is a fingerprint of a binary, which holds the server's code and its page
	codeVersion func(binary string) (string, error)
	// codeLife is how long a page can swap its code for the secret
	codeLife time.Duration
	// lockWait gives a replaced server a moment to let go of the lock
	lockWait time.Duration
}

func newHub(out io.Writer) *hub {
	const codeLife, lockWait = 30 * time.Second, 5 * time.Second
	return &hub{out: out, binary: os.Executable, codeVersion: fingerprint, codeLife: codeLife, lockWait: lockWait}
}

// say tells the user something on standard output.
func (h *hub) say(parts ...any) { _, _ = fmt.Fprintln(h.out, parts...) }

// command returns what a name stands for, or nil.
// The plugin and agterm call commands by name and update separately, so a name never goes away.
func (h *hub) command(name string) func(context.Context) error {
	switch name {
	case "setup":
		return h.setup
	case "open":
		return h.open
	case "launched":
		return h.launched
	case "serve":
		return h.serve
	}
	return nil
}

func (h *hub) run(ctx context.Context, args []string, stderr io.Writer) int {
	if len(args) != 1 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		version := "unknown"
		if info, ok := debug.ReadBuildInfo(); ok {
			version = info.Main.Version
		}
		_, _ = fmt.Fprintf(stderr, usage, version, installLine)
		return exitUsage
	}
	command := h.command(args[0])
	if command == nil {
		_, _ = fmt.Fprintf(stderr, "This taskhub has no command %q. Update it: %s\n", args[0], installLine)
		return exitUsage
	}
	err := command(ctx)
	if err == nil {
		return 0
	}
	if told := userError(""); errors.As(err, &told) {
		_, _ = fmt.Fprintln(stderr, told)
	} else {
		_, _ = fmt.Fprintln(stderr, "The task list failed:", err)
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
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(os.Getenv("HOME"), ".local", "state")
	}
	return filepath.Join(state, "claude-dlc", "tasks")
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func main() {
	// the SQLite driver creates its side files with the umask, not with the mode of the store
	syscall.Umask(privateUmask)
	os.Exit(newHub(os.Stdout).run(context.Background(), os.Args[1:], os.Stderr))
}
