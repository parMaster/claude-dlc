package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	shortcut       = "cmd+shift+k"
	commandComment = "# Show TaskHub, or go back from it."
	hookComment    = "# Reconnect TaskHub after agterm starts."

	// A new conf file holds nothing private.
	sharedFile = 0o644

	// This matches how a conf line runs this binary, or the Python script that it replaced.
	ownCall = `(?:python3 (?:"[^"]*/tasks\.py"|\S*/tasks\.py)|"[^"]*/taskhub"|\S*/taskhub)`
)

var (
	ownHook    = regexp.MustCompile(`^\s*on\s+app\.launched\s+` + ownCall + ` launched\s*$`)
	ownOpen    = regexp.MustCompile(ownCall + ` open$`)
	hubCommand = regexp.MustCompile(`^command\s+"TaskHub"(\s|$)`)
	// Older versions gave the command this name.
	oldCommand = regexp.MustCompile(`^command\s+"Tasks"`)
	// Older versions wrote these comments above their lines.
	oldComment = regexp.MustCompile(`^# (?:Show the task list, or go back from it|Reconnect the task list after agterm starts)\.$`)
	plainPath  = regexp.MustCompile(`^[\w./@+-]+$`)
)

func confPath(name string) string {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(config, "agterm", name)
}

// shellPath is the binary as a word of a conf line, from ~ where possible: people share these files between machines.
func shellPath(binary string) string {
	homes := []string{os.Getenv("HOME")}
	if resolved, err := filepath.EvalSymlinks(homes[0]); err == nil {
		homes = append(homes, resolved)
	}
	for _, home := range homes {
		short, under := strings.CutPrefix(binary, home+"/")
		// the shell expands ~ only outside quotes, so a path that needs them stays absolute
		if home != "" && under && plainPath.MatchString(short) {
			return "~/" + short
		}
	}
	return `"` + binary + `"`
}

func readConf(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the user's own agterm config
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

func writeConf(path, text string) error {
	// a conf that is a link into a shared folder stays one, and keeps its mode
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	mode := fs.FileMode(sharedFile)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), privateDir); err != nil {
		return err
	}
	if err := writeAtomic(path, []byte(text)); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// withLine returns the conf text holding wanted once under its comment. Lines for which stale is true are replaced.
func withLine(text, wanted, comment string, stale func(line string) bool) string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	outdated := func(line string) bool { return line != wanted && stale(line) }
	if slices.Contains(lines, wanted) && !slices.ContainsFunc(lines, outdated) {
		return text
	}
	lines = slices.DeleteFunc(lines, func(line string) bool {
		return line == comment || line == wanted || oldComment.MatchString(line) || stale(line)
	})
	head := strings.TrimRight(strings.Join(lines, "\n"), " \t\r\n")
	if head != "" {
		head += "\n\n"
	}
	return head + comment + "\n" + wanted + "\n"
}

// reload makes agterm read a conf again; without it the change only arrives later, so a failure doesn't matter.
func reload(ctx context.Context, what string) {
	runAgtermctl(ctx, os.Getenv("AGTERM_SOCKET"), what, "reload")
}

// addHook makes hooks.conf hold the app.launched line once; it returns what to tell the user, if anything.
func addHook(ctx context.Context, path, binary string) (string, error) {
	old, err := readConf(path)
	if err != nil {
		return "", err
	}
	changed := withLine(old, "on app.launched "+shellPath(binary)+" launched", hookComment, ownHook.MatchString)
	if changed == old {
		return "", nil
	}
	if err := writeConf(path, changed); err != nil {
		return "", err
	}
	reload(ctx, "hooks")
	return "added the hook line to " + path, nil
}

// keymapErrors is what `agtermctl keymap check` says against a keymap file with this text, line by line.
func keymapErrors(ctx context.Context, text string) ([]string, error) {
	folder, err := os.MkdirTemp("", "taskhub")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(folder) }()
	trial := filepath.Join(folder, "keymap-check.conf")
	if err := os.WriteFile(trial, []byte(text), privateFile); err != nil {
		return nil, err
	}
	// the check reads only the file, so it takes no socket
	res, ok := runAgtermctl(ctx, "", "keymap", "check", trial)
	if !ok || res.code == 0 {
		return nil, nil
	}
	if said := res.said(); said != "" {
		return strings.Split(said, "\n"), nil
	}
	return []string{"keymap check failed"}, nil
}

// updateCommand points the TaskHub commands of keymap lines at this binary, and gives an older one its new name.
// It returns how many there are, and how many of them are TaskHub's own.
func updateCommand(lines []string, call string) (present, ours int) {
	for i, line := range lines {
		if oldComment.MatchString(line) {
			lines[i] = commandComment
			continue
		}
		own := ownOpen.MatchString(line)
		if own {
			line = oldCommand.ReplaceAllLiteralString(line, `command "TaskHub"`)
		}
		if !hubCommand.MatchString(line) {
			continue
		}
		present++
		if own {
			ours++
			// only the name and the call are replaced, so a shortcut the user changed or removed stays that way
			lines[i] = ownOpen.ReplaceAllLiteralString(line, call)
		}
	}
	return present, ours
}

// addCommand makes keymap.conf hold the TaskHub command; it returns what to tell the user, if anything.
func addCommand(ctx context.Context, path, binary string) (string, error) {
	old, err := readConf(path)
	if err != nil {
		return "", err
	}
	call := shellPath(binary) + " open"
	lines := strings.Split(old, "\n")
	present, ours := updateCommand(lines, call)
	changed := strings.Join(lines, "\n")
	switch {
	case present == 0:
		return newCommand(ctx, path, old, call)
	case ours == 0:
		return path + ` already has another command named "TaskHub", so TaskHub got no command`, nil
	case changed == old:
		return "", nil
	}
	if err := writeConf(path, changed); err != nil {
		return "", err
	}
	reload(ctx, "keymap")
	return "updated the TaskHub command in " + path, nil
}

// newCommand adds the TaskHub command, without its shortcut if that is taken.
func newCommand(ctx context.Context, path, old, call string) (string, error) {
	// the user's own lines may have errors already; only new ones count
	before, err := keymapErrors(ctx, old)
	if err != nil {
		return "", err
	}
	var found []string
	for _, try := range []struct{ keys, said string }{
		{shortcut + " ", ", shortcut " + shortcut},
		{"", " without a shortcut, because " + shortcut + " is taken"},
	} {
		changed := withLine(old, `command "TaskHub" `+try.keys+"--error-hud "+call, commandComment, func(string) bool { return false })
		found, err = keymapErrors(ctx, changed)
		if err != nil {
			return "", err
		}
		found = slices.DeleteFunc(found, func(line string) bool { return slices.Contains(before, line) })
		if len(found) > 0 {
			continue
		}
		if err := writeConf(path, changed); err != nil {
			return "", err
		}
		reload(ctx, "keymap")
		return "added the TaskHub command to " + path + try.said, nil
	}
	return fmt.Sprintf("left %s alone, so TaskHub has no command: %s", path, strings.Join(found, "; ")), nil
}

// isTemporary reports whether the binary was built by `go run`, which keeps it only for a while.
func isTemporary(binary string) bool {
	return slices.ContainsFunc(strings.Split(binary, "/"), func(part string) bool { return strings.HasPrefix(part, "go-build") })
}

func (h *hub) setup(ctx context.Context) error {
	if os.Getenv(dataVariable) != "" {
		return userError("Setup does not run with " + dataVariable + " set, because the shortcut would then open this test build. " +
			"Use: taskhub open")
	}
	if err := needAgterm(); err != nil {
		return err
	}
	binary, err := h.binary()
	if err != nil {
		return err
	}
	if isTemporary(binary) {
		return userError("Setup needs an installed taskhub, because agterm runs it by its path. Install it: " + installLine)
	}
	if err := os.MkdirAll(dataDir(), privateDir); err != nil {
		return err
	}
	if err := os.Chmod(dataDir(), privateDir); err != nil { //nolint:gosec // a folder needs the x bit
		return err
	}
	for _, conf := range []struct {
		add  func(ctx context.Context, path, binary string) (string, error)
		name string
	}{{addHook, "hooks.conf"}, {addCommand, "keymap.conf"}} {
		said, err := conf.add(ctx, confPath(conf.name), binary)
		if err != nil {
			return err
		}
		if said != "" {
			h.say(said)
		}
	}
	if err := h.openList(ctx, os.Getenv("AGTERM_SESSION_ID"), "", false); err != nil {
		return err
	}
	h.say("opened TaskHub")
	return nil
}
