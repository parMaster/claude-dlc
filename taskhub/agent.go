package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"
)

const (
	// The only agent so far, by the name of its program.
	claude = "claude"

	maxReport      = 64 << 10
	maxSuggestions = 6
)

func stages() []string {
	return []string{"analyzing", "planning", "implementing", "reviewing", "finalizing", stageWaiting}
}

// --- the server starts an agent

// shellWord quotes text for a shell where it needs that.
func shellWord(text string) string {
	if plainPath.MatchString(text) {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}

// agentCommand is the command of a new session. It holds no text of the task, because agterm saves and shows it.
func agentCommand(binary string, start int64) string {
	call := shellWord(binary) + " agent " + strconv.FormatInt(start, 10)
	if data := os.Getenv(dataVariable); data != "" {
		call = "env " + dataVariable + "=" + shellWord(data) + " " + call
	}
	// agterm may have a bare PATH, while the login shell knows where the user's programs are
	return shellWord(cmp.Or(os.Getenv("SHELL"), "/bin/sh")) + " -lc " + shellWord("exec "+call)
}

// startTask opens a session whose agent works on the task. A task with a live session gets no second one.
func (s *server) startTask(ctx context.Context, id int64) error {
	s.starting.Lock()
	defer s.starting.Unlock()
	w, err := s.store.work(ctx, id)
	if err != nil {
		return err
	}
	if w.folder == "" {
		return userError("The project " + w.project + " has no folder yet.")
	}
	if !isDir(w.folder) {
		return userError("The folder " + fromHome(w.folder) + " doesn't exist. Change it on the task.")
	}
	if w.session != "" {
		everything, err := sessions(ctx)
		if err != nil {
			return err
		}
		live := find(everything, w.session) != nil
		if err := s.store.markSession(ctx, w.start, live); err != nil || live {
			return err
		}
	}
	start, err := s.store.claimStart(ctx, id, claude)
	if err != nil {
		return err
	}
	session, err := newSession(ctx, w, id, agentCommand(s.binary, start))
	if err != nil {
		// agterm may have opened the session and only answered too late
		dropped, dropErr := s.store.dropStart(ctx, start)
		if dropErr == nil && !dropped {
			return nil
		}
		return errors.Join(err, dropErr)
	}
	return s.store.saveSession(ctx, start, session)
}

// newSession opens a background session in the project's workspace and returns its id.
func newSession(ctx context.Context, w work, id int64, command string) (string, error) {
	var opened struct{ ID string }
	err := agtermJSON(ctx, &opened, "session", "new", "--no-select", "--workspace-name", w.project, "--create-workspace",
		"--cwd", w.folder, "--name", fmt.Sprintf("Task #%d", id), "--command", command, "--wait", "--json")
	if err == nil && opened.ID == "" {
		err = userError("agterm did not say which session it opened.")
	}
	return opened.ID, err
}

// openTask shows the session of a task.
func (s *server) openTask(ctx context.Context, id int64) error {
	w, err := s.store.work(ctx, id)
	if err != nil {
		return err
	}
	if w.session == "" {
		return userError(fmt.Sprintf("#%d has no session yet.", id))
	}
	everything, err := sessions(ctx)
	if err != nil {
		return err
	}
	found := find(everything, w.session)
	if err := s.store.markSession(ctx, w.start, found != nil); err != nil {
		return err
	}
	if found == nil {
		return userError(fmt.Sprintf("The session of #%d is closed. Start the task again.", id))
	}
	return show(ctx, found)
}

// --- the folder of a project

// fromHome shortens a path in the home folder to one that starts with ~.
func fromHome(path string) string {
	if rest, under := strings.CutPrefix(path, os.Getenv("HOME")+"/"); under {
		return "~/" + rest
	}
	return path
}

// setFolder remembers the folder of a project as the user typed it, if there is one.
func (s *server) setFolder(ctx context.Context, project, folder string) error {
	folder = strings.TrimSpace(folder)
	if rest, short := strings.CutPrefix(folder, "~/"); short {
		folder = filepath.Join(os.Getenv("HOME"), rest)
	}
	if !filepath.IsAbs(folder) {
		return userError("Give the full path of the folder. It starts with / or ~/.")
	}
	folder = filepath.Clean(folder)
	if !isDir(folder) {
		return userError("There is no folder " + fromHome(folder) + ".")
	}
	return s.store.setFolder(ctx, project, folder)
}

// suggestions are folders of open sessions, those that are named like the project first.
func suggestions(ctx context.Context, project string) ([]string, error) {
	everything, err := sessions(ctx)
	if err != nil {
		return nil, err
	}
	var named, others []string
	for _, s := range everything {
		short := fromHome(s.Cwd)
		switch {
		case s.RemoteHost != nil || s.Cwd == os.Getenv("HOME") || !filepath.IsAbs(s.Cwd) || !isDir(s.Cwd) ||
			slices.Contains(named, short) || slices.Contains(others, short):
		case strings.EqualFold(filepath.Base(s.Cwd), project):
			named = append(named, short)
		default:
			others = append(others, short)
		}
	}
	found := slices.Concat([]string{}, named, others)
	return found[:min(len(found), maxSuggestions)], nil
}

// --- the commands inside the agent's session

// openOwnStore opens the store that is there; a report must not create one.
func openOwnStore(ctx context.Context) (*store, error) {
	path := filepath.Join(dataDir(), "tasks.db")
	if _, err := os.Stat(path); err != nil {
		return nil, errNoTask
	}
	return openStore(ctx, path, migrations())
}

// ownPane returns the session and the pane that this runs in.
func ownPane() (session, pane string, err error) {
	session, pane = os.Getenv("AGTERM_SESSION_ID"), os.Getenv("AGTERM_PANE_ID")
	if session == "" || pane == "" {
		return "", "", errNoTask
	}
	return session, pane, nil
}

// agent turns this process into the agent that works on the task of a start.
func (h *hub) agent(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return userError("Use: taskhub agent <start number>")
	}
	start, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return userError("Use: taskhub agent <start number>")
	}
	session, pane, err := ownPane()
	if err != nil {
		return err
	}
	binary, err := h.binary()
	if err != nil {
		return err
	}
	if err := reachable(binary); err != nil {
		return err
	}
	st, err := openOwnStore(ctx)
	if err != nil {
		return err
	}
	t, err := st.takeStart(ctx, start, session, pane)
	if err := errors.Join(err, st.db.Close()); err != nil {
		return err
	}
	program, err := exec.LookPath(claude)
	if err != nil {
		return userError("There is no program " + claude + " on the PATH. Install it, close this session, and press Start again.")
	}
	// the files that the agent creates are the user's own, not part of the private store
	syscall.Umask(h.umask)
	return syscall.Exec(program, []string{claude, prompt(t)}, os.Environ()) //nolint:gosec // the user's own agent
}

// reachable makes sure that `taskhub` on the PATH is this binary, because the agent reports with it.
func reachable(binary string) error {
	if found, err := exec.LookPath("taskhub"); err == nil {
		first, firstErr := os.Stat(found)
		own, ownErr := os.Stat(binary)
		if firstErr == nil && ownErr == nil && os.SameFile(first, own) {
			return nil
		}
	}
	return os.Setenv("PATH", filepath.Dir(binary)+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const instructions = `Do this task. The user follows it in a task list and sees only what you report there.
Report with these commands. Run each one as a single plain command in exactly this form.
Write the text between the REPORT lines, and put nothing after the last one.

When you begin, and each time you reach a new stage, say in one sentence what you are doing:

taskhub stage implementing <<'REPORT'
Changing the three callers of the old parser
REPORT

The stages are analyzing, planning, implementing, reviewing, finalizing, and waiting.
Use waiting when something outside holds you up, such as CI.

Before you end a turn with a question to the user, report the question:

taskhub need <<'REPORT'
Should old clients keep the old body?
* Keep it and add the new field
- Switch everyone to the new body
REPORT

The lines at the end that start with "- " or "* " are the possible answers, and "* " marks the one you recommend.
A question without answers is fine. Then ask the same question here, because the user answers in this session.
Once you have the answer, report a stage again.
"need" approves nothing. Ask for permission as you always do before a push, a merge or a public comment.

When everything the task asks for is done, report the result in a few sentences:

taskhub finish <<'REPORT'
The parser is updated and all tests pass.
REPORT

If the user asks for more after that, report stages again and finish again.
Describe shell commands in words in a report, because a safety hook may block a report that quotes one.
If a report fails, read its message and correct the form. Don't look for another way to report.
`

// prompt is what the agent is started with.
func prompt(t *task) string {
	var text strings.Builder
	_, _ = fmt.Fprintf(&text, "You work on task #%d of the project %s.\n\nThe task:\n%s\n", t.ID, t.Project, t.Title)
	for _, n := range t.Notes {
		_, _ = fmt.Fprintf(&text, "\nA note of the user on it:\n%s\n", n.Text)
	}
	text.WriteString("\n---\n\n" + instructions)
	// an argument of a program can't hold this character
	return strings.ReplaceAll(text.String(), "\x00", "")
}

// reportForm is the right form of a report command, in one line.
func reportForm(kind string) string {
	switch kind {
	case kindStage:
		return "Use: taskhub stage <" + strings.Join(stages(), "|") + "> <<'REPORT', then one sentence, then a line with REPORT"
	case kindNeed:
		return "Use: taskhub need <<'REPORT', then the question, then an answer per line with \"- \" (\"* \" for the one you recommend), " +
			"then a line with REPORT"
	}
	return "Use: taskhub finish <<'REPORT', then the result, then a line with REPORT"
}

// readReport returns the report that a command was given.
func readReport(in io.Reader, kind string, args []string) (*report, error) {
	wrong := func(why string) (*report, error) { return nil, userError(why + " " + reportForm(kind)) }
	r := &report{Kind: kind, Recommended: -1}
	switch {
	case kind == kindStage && len(args) == 1:
		if r.Stage = args[0]; !slices.Contains(stages(), r.Stage) {
			return wrong(fmt.Sprintf("There is no stage %q.", r.Stage))
		}
	case kind == kindStage || len(args) > 0:
		return wrong("The text goes in through standard input.")
	}
	if isTerminal(in) {
		return wrong("The text is missing.")
	}
	data, err := io.ReadAll(io.LimitReader(in, maxReport+1))
	if err != nil {
		return nil, err
	}
	r.Text = strings.TrimSpace(string(data))
	switch {
	case len(data) > maxReport:
		return wrong("The text is too long.")
	case !utf8.ValidString(r.Text):
		return wrong("The text is not UTF-8.")
	case r.Text == "":
		return wrong("The text is missing.")
	}
	if kind == kindNeed {
		if why := r.splitAnswers(); why != "" {
			return wrong(why)
		}
	}
	return r, nil
}

// report saves what the agent says about its task.
func (h *hub) report(ctx context.Context, kind string, args []string) error {
	r, err := readReport(h.in, kind, args)
	if err != nil {
		return err
	}
	session, pane, err := ownPane()
	if err != nil {
		return err
	}
	st, err := openOwnStore(ctx)
	if err != nil {
		return err
	}
	id, err := st.addReport(ctx, session, pane, r)
	if err := errors.Join(err, st.db.Close()); err != nil {
		return err
	}
	h.say(fmt.Sprintf("Reported on task #%d.", id))
	return nil
}

// isTerminal reports whether reading would wait for the user's keys. It is also true for /dev/null, which holds no text.
func isTerminal(in io.Reader) bool {
	f, ok := in.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// splitAnswers moves the answers at the end of a question out of its text. It returns what is wrong with them, if anything.
func (r *report) splitAnswers() string {
	lines := strings.Split(r.Text, "\n")
	for len(lines) > 0 {
		line := strings.TrimSpace(lines[len(lines)-1])
		if line != "" {
			answer, recommended := strings.CutPrefix(line, "* ")
			if !recommended {
				var plain bool
				if answer, plain = strings.CutPrefix(line, "- "); !plain {
					break
				}
			}
			if recommended && r.Recommended >= 0 {
				return "Only one answer can be recommended."
			}
			r.Answers = slices.Insert(r.Answers, 0, strings.TrimSpace(answer))
			switch {
			case recommended:
				r.Recommended = 0
			case r.Recommended >= 0:
				r.Recommended++
			}
		}
		lines = lines[:len(lines)-1]
	}
	if r.Text = strings.TrimSpace(strings.Join(lines, "\n")); r.Text == "" {
		return "The question is missing."
	}
	return ""
}
