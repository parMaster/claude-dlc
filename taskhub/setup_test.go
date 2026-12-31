package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	ownHooks  = "# mine\non message x\non app.launched python3 ~/x/inbox.py refresh --now\n"
	ownKeymap = "map cmd+d toggle_split\ncommand \"Mine\" cmd+1 ./x.sh\n"
)

type setupBox struct {
	*sandbox
	hooks, keymap string
	// wantHooks is hooks.conf after a setup
	wantHooks string
}

// newSetup is an agterm whose user runs setup from a session's shell.
func newSetup(t *testing.T) *setupBox {
	t.Helper()
	b := &setupBox{sandbox: newAgterm(t)}
	for _, name := range []string{"AGT_SOCKET", "AGT_SESSION_ID", "AGT_WINDOW_ID"} {
		b.unset(name)
	}
	t.Setenv("AGTERM_SESSION_ID", "s1")
	b.ok(os.Remove(b.data))
	b.hooks, b.keymap = confPath("hooks.conf"), confPath("keymap.conf")
	b.wantHooks = ownHooks + "\n" + hookComment + "\non app.launched \"" + b.binary + "\" launched\n"
	b.ok(os.MkdirAll(filepath.Dir(b.hooks), privateDir))
	b.write(b.hooks, ownHooks)
	b.write(b.keymap, ownKeymap)
	return b
}

func (b *setupBox) setup() string {
	b.Helper()
	code, out, err := b.run("setup")
	if code != 0 || err != "" {
		b.Fatalf("setup: %d %q", code, err)
	}
	return out
}

func TestSetupAddsItsLinesOnce(t *testing.T) {
	b := newSetup(t)
	if out := b.setup(); !strings.Contains(out, "shortcut cmd+shift+k") || !strings.Contains(out, "added the hook line") {
		t.Errorf("got %q", out)
	}
	equal(t, "hooks.conf", b.read(b.hooks), b.wantHooks)
	keymap := ownKeymap + "\n" + commandComment + "\ncommand \"TaskHub\" cmd+shift+k --error-hud \"" + b.binary + "\" open\n"
	equal(t, "keymap.conf", b.read(b.keymap), keymap)
	info, err := os.Stat(b.data)
	b.ok(err)
	equal(t, "the folder's mode", info.Mode().Perm(), privateDir)
	b.wantPrivate()
	equal(t, "rows", b.rows(), rows{"w1": {"s1", "row-1", "s2"}})
	equal(t, "reloads", b.calls("reload"), []string{"hooks reload", "keymap reload"})

	equal(t, "the second run", b.setup(), "opened TaskHub\n")
	equal(t, "conf files", []string{b.read(b.hooks), b.read(b.keymap)}, []string{b.wantHooks, keymap})
	equal(t, "reloads", len(b.calls("reload")), 0)
}

func TestSetupReplacesOlderLines(t *testing.T) {
	b := newSetup(t)
	for _, call := range []string{`python3 "/old/4.2.0/scripts/tasks.py"`, "python3 ~/x/scripts/tasks.py",
		`"/old path/taskhub"`, "~/old/taskhub"} {
		b.write(b.hooks, ownHooks+"# Reconnect the task list after agterm starts.\non app.launched "+call+" launched\n")
		// a shortcut that the user changed or removed stays that way
		for _, keys := range []string{"ctrl+a>t ", "--error-hud ", ""} {
			want := commandComment + "\ncommand \"TaskHub\" " + keys + `"` + b.binary + "\" open\nmap cmd+d toggle_split\n"
			b.write(b.keymap, "# Show the task list, or go back from it.\ncommand \"Tasks\" "+keys+call+" open\nmap cmd+d toggle_split\n")
			b.setup()
			equal(t, "keymap.conf with the older name", b.read(b.keymap), want)
			b.write(b.keymap, commandComment+"\ncommand \"TaskHub\" "+keys+call+" open\nmap cmd+d toggle_split\n")
			b.setup()
			equal(t, "keymap.conf", b.read(b.keymap), want)
		}
		equal(t, "hooks.conf", b.read(b.hooks), b.wantHooks)
		equal(t, "the second run", b.setup(), "opened TaskHub\n")
	}
}

func TestSetupDropsAnOlderHookBesideItsOwn(t *testing.T) {
	b := newSetup(t)
	b.write(b.hooks, "on app.launched python3 ~/x/tasks.py launched\n"+b.wantHooks)
	b.setup()
	equal(t, "hooks.conf", b.read(b.hooks), b.wantHooks)
}

func TestSetupLeavesOutATakenShortcut(t *testing.T) {
	b := newSetup(t)
	b.app(&fakeApp{Windows: []fakeWindow{window("w1", plain("s1"))}, Taken: true})
	if out := b.setup(); !strings.Contains(out, "without a shortcut, because cmd+shift+k is taken") {
		t.Errorf("got %q", out)
	}
	if line := "\ncommand \"TaskHub\" --error-hud \"" + b.binary + "\" open\n"; !strings.Contains(b.read(b.keymap), line) {
		t.Errorf("got %s", b.read(b.keymap))
	}
}

func TestAnOldKeymapErrorDoesNotBlockTheCommand(t *testing.T) {
	b := newSetup(t)
	b.write(b.keymap, "nonsense\n")
	if out := b.setup(); !strings.Contains(out, "shortcut cmd+shift+k") {
		t.Errorf("got %q", out)
	}
}

func TestAnotherCommandWithTheNameIsLeftAlone(t *testing.T) {
	b := newSetup(t)
	const mine = "command \"TaskHub\" cmd+9 ./mine.sh\n"
	b.write(b.keymap, mine)
	if out := b.setup(); !strings.Contains(out, "already has another command") {
		t.Errorf("got %q", out)
	}
	equal(t, "keymap.conf", b.read(b.keymap), mine)
}

func TestSetupLeavesTheUsersOwnTasksCommandAlone(t *testing.T) {
	b := newSetup(t)
	const mine = "command \"Tasks\" cmd+9 ./mine.sh\n"
	b.write(b.keymap, mine)
	if out := b.setup(); !strings.Contains(out, "added the TaskHub command") {
		t.Errorf("got %q", out)
	}
	if got := b.read(b.keymap); !strings.HasPrefix(got, mine) {
		t.Errorf("got %s", got)
	}
}

func TestSetupKeepsALinkedConfAndItsMode(t *testing.T) {
	b := newSetup(t)
	const mode = 0o400
	shared := filepath.Join(b.dir, "shared.conf")
	b.write(shared, ownKeymap)
	b.ok(os.Chmod(shared, mode))
	b.ok(os.Remove(b.keymap))
	b.ok(os.Symlink(shared, b.keymap))
	b.setup()
	link, err := os.Lstat(b.keymap)
	b.ok(err)
	target, err := os.Stat(shared)
	b.ok(err)
	if link.Mode()&os.ModeSymlink == 0 || target.Mode().Perm() != mode || !strings.Contains(b.read(shared), "TaskHub") {
		t.Errorf("link %v, target %v", link.Mode(), target.Mode())
	}
}

func TestSetupRefusesABinaryOfGoRun(t *testing.T) {
	b := newSetup(t)
	for _, path := range []string{"/var/folders/x/T/go-build12/b001/exe/taskhub", "/home/x/.cache/go-build/ab/cd-d/taskhub"} {
		b.binary = path
		if code, out, err := b.run("setup"); code != 1 || out != "" || !strings.Contains(err, installLine) {
			t.Errorf("got %d %q %q", code, out, err)
		}
	}
	equal(t, "conf files", []string{b.read(b.hooks), b.read(b.keymap)}, []string{ownHooks, ownKeymap})
	if isDir(b.data) {
		t.Error("the store folder was created")
	}
}

func TestSetupRefusesATestBuild(t *testing.T) {
	b := newSetup(t)
	t.Setenv(dataVariable, filepath.Join(b.dir, "try"))
	if code, out, err := b.run("setup"); code != 1 || out != "" || !strings.Contains(err, dataVariable) {
		t.Errorf("got %d %q %q", code, out, err)
	}
	equal(t, "conf files", []string{b.read(b.hooks), b.read(b.keymap)}, []string{ownHooks, ownKeymap})
}

func TestConfLinesStartFromHomeWherePossible(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for binary, want := range map[string]string{
		home + "/go/bin/taskhub":   "~/go/bin/taskhub",
		home + "/my tools/taskhub": `"` + home + `/my tools/taskhub"`,
		"/opt/taskhub":             `"/opt/taskhub"`,
	} {
		equal(t, binary, shellPath(binary), want)
	}
}

func TestAgtermAcceptsTheLine(t *testing.T) {
	ctl, err := exec.LookPath("agtermctl")
	if err != nil {
		t.Skip("needs agterm")
	}
	b := newSetup(t)
	b.setup()
	check := exec.CommandContext(t.Context(), ctl, "keymap", "check", b.keymap) //nolint:gosec // the real agtermctl
	if out, err := check.CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}
