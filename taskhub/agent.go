package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	// The agents, each by the name of its program.
	claude = "claude"
	codex  = "codex"

	maxReport      = 64 << 10
	maxSuggestions = 6
	maxSteps       = 20
	// This much of an agent's last message is kept, in characters.
	maxLastWords = 2000

	// The hooks of the plugin do something only in a session that has this variable.
	startVariable = "TASKHUB_START"
	// It names the agent of the session, because a hook of Codex can't tell from anything else that it runs in one.
	agentVariable = "TASKHUB_AGENT"

	// The server looks for agents that ended this often.
	watchPause = 3 * time.Second
	// A Codex whose hooks said nothing for this long asks the user something, or its plugin is missing.
	signWait = 20 * time.Second
	// The page gives up a little later than this.
	modelsTimeout = 10 * time.Second
	// The birth of a process is only known to the second, and Linux works it out anew each time.
	bornSlack = 2
)

var (
	// A list marker that an agent may put in front of a step.
	stepMark = regexp.MustCompile(`^(?:[-*]|\d{1,2}[.)])\s+`)
	// A model or an effort becomes an argument of Codex, so neither can look like a flag or hold a quote.
	modelName    = regexp.MustCompile(`^\w[\w.:/-]{0,99}$`)
	effortName   = regexp.MustCompile(`^[a-z]{1,20}$`)
	codexSetting = regexp.MustCompile(`^\s*(model|model_reasoning_effort)\s*=\s*["']([^"']+)["']`)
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

// choice is what the user wants to work on a task. An empty model or effort is up to the agent's own settings.
type choice struct{ agent, model, effort string }

func (c choice) check() error {
	switch {
	case c.agent != claude && c.agent != codex:
		return badRequestError("no such agent")
	case c.agent != codex && c.model+c.effort != "":
		return badRequestError("only Codex takes a model")
	case c.model != "" && !modelName.MatchString(c.model), c.effort != "" && !effortName.MatchString(c.effort):
		return badRequestError("no such model")
	}
	return nil
}

// model is one that Codex offers, with the efforts that it knows.
type model struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Efforts []string `json:"efforts"`
}

// codexModels returns the models that Codex offers, as Codex lists them.
func codexModels(ctx context.Context) ([]model, error) {
	ctx, cancel := context.WithTimeout(ctx, modelsTimeout)
	defer cancel()
	out, err := loginShell(ctx, "exec codex debug models").Output()
	if err != nil {
		return nil, userError("Codex did not list its models.")
	}
	var got struct {
		Models []struct {
			Slug, Visibility string
			Name             string                    `json:"display_name"`
			Levels           []struct{ Effort string } `json:"supported_reasoning_levels"`
		}
	}
	// the user's profile may print something first
	if begin := bytes.IndexByte(out, '{'); begin < 0 || json.Unmarshal(out[begin:], &got) != nil {
		return nil, userError("Codex listed its models in a form that TaskHub doesn't know.")
	}
	all := []model{}
	for _, m := range got.Models {
		if m.Visibility != "list" || !modelName.MatchString(m.Slug) {
			continue
		}
		one := model{ID: m.Slug, Name: cmp.Or(m.Name, m.Slug), Efforts: []string{}}
		for _, level := range m.Levels {
			if effortName.MatchString(level.Effort) {
				one.Efforts = append(one.Efforts, level.Effort)
			}
		}
		all = append(all, one)
	}
	return all, nil
}

// codexSettings returns the model and the effort in the user's settings of Codex, or "" for what they don't name.
func codexSettings() (name, effort string) {
	home := cmp.Or(os.Getenv("CODEX_HOME"), filepath.Join(os.Getenv("HOME"), ".codex"))
	data, err := os.ReadFile(filepath.Join(home, "config.toml")) //nolint:gosec // the user's own settings
	if err != nil {
		return "", ""
	}
	for line := range strings.Lines(string(data)) {
		// the settings for everything come before the first table
		if strings.HasPrefix(strings.TrimSpace(line), "[") {
			break
		}
		if found := codexSetting.FindStringSubmatch(line); found != nil {
			if found[1] == "model" {
				name = found[2]
			} else {
				effort = found[2]
			}
		}
	}
	return name, effort
}

// loginShell prepares a command in the user's login shell, which knows where their programs are. This server may have a bare PATH.
func loginShell(ctx context.Context, line string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, cmp.Or(os.Getenv("SHELL"), "/bin/sh"), "-lc", line) //nolint:gosec // the user's own shell
	cmd.WaitDelay = time.Second
	return cmd
}

// startTask opens a session whose agent works on the task. A task with a live session gets no second one.
func (s *server) startTask(ctx context.Context, id int64, c choice) error {
	// a page from before there was a choice names none
	c.agent = cmp.Or(c.agent, claude)
	if err := c.check(); err != nil {
		return err
	}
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
	// a dead agent doesn't block its task, even while agterm still holds the session open
	if w.session != "" && !w.process.isGone(ctx) {
		everything, err := sessions(ctx)
		if err != nil {
			return err
		}
		live := find(everything, w.session) != nil
		if err := s.store.markSession(ctx, w.start, live); err != nil || live {
			return err
		}
	}
	start, err := s.store.claimStart(ctx, id, c)
	if err != nil {
		return err
	}
	session, err := newSession(ctx, &w, id, agentCommand(s.binary, start))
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
func newSession(ctx context.Context, w *work, id int64, command string) (string, error) {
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
	if err := s.store.releasePrompts(ctx, w.start); err != nil {
		return err
	}
	return show(ctx, found)
}

// closeTask closes the session of a finished task. One that is closed already is fine.
func (s *server) closeTask(ctx context.Context, id int64) error {
	// a start must not take the session for a live one while it closes
	s.starting.Lock()
	defer s.starting.Unlock()
	w, err := s.store.work(ctx, id)
	if err != nil {
		return err
	}
	if w.session == "" {
		return userError(fmt.Sprintf("#%d has no session yet.", id))
	}
	// the page may not know yet that the agent works again
	if w.state != stateDone {
		return userError(fmt.Sprintf("#%d is not done, so its session stays open.", id))
	}
	everything, err := sessions(ctx)
	if err != nil {
		return err
	}
	if found := find(everything, w.session); found != nil {
		// closing a session closes its companions too, and those may hold other work
		if slices.ContainsFunc(everything, func(other *session) bool { return other.Parent == found.ID }) {
			return userError(fmt.Sprintf("The session of #%d has companions, which would close with it. Close it in agterm.", id))
		}
		if _, err := agterm(ctx, at(found.ID, found.window, "session", "close", "--undoable")...); err != nil {
			return err
		}
	}
	return s.store.markSession(ctx, w.start, false)
}

// --- the folder of a project

// fromHome shortens a path in the home folder to one that starts with ~.
func fromHome(path string) string {
	if rest, under := strings.CutPrefix(path, os.Getenv("HOME")+"/"); under {
		return "~/" + rest
	}
	return path
}

// typedFolder returns the full path of a folder that the user typed, if there is one.
func typedFolder(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if rest, short := strings.CutPrefix(folder, "~/"); short {
		folder = filepath.Join(os.Getenv("HOME"), rest)
	}
	if !filepath.IsAbs(folder) {
		return "", userError("Give the full path of the folder. It starts with / or ~/.")
	}
	folder = filepath.Clean(folder)
	if !isDir(folder) {
		return "", userError("There is no folder " + fromHome(folder) + ".")
	}
	return folder, nil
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

// speaker is the conversation that a command runs in, and the agent that holds it. Both are empty when they are not known.
type speaker struct{ agent, conversation string }

func ownSpeaker() speaker {
	// a Codex that Claude runs has the variables of both
	if id := os.Getenv("CODEX_SESSION_ID"); id != "" {
		return speaker{codex, id}
	}
	// a headless run inside the session has a conversation of its own
	if os.Getenv("CLAUDE_CODE_ENTRYPOINT") != "cli" {
		return speaker{}
	}
	return speaker{claude, os.Getenv("CLAUDE_CODE_SESSION_ID")}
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
	// this process becomes the agent and keeps its number; when it is not known, the agent works all the same
	own, _ := ownProcess(ctx) //nolint:errcheck // see above
	st, err := openOwnStore(ctx)
	if err != nil {
		return err
	}
	t, err := st.takeStart(ctx, start, session, pane, own)
	if err := errors.Join(err, st.db.Close()); err != nil {
		return err
	}
	name := t.Agent.Name
	program, err := exec.LookPath(name)
	if err != nil {
		return userError("There is no program " + name + " on the PATH. Install it, close this session, and press Start again.")
	}
	if err := errors.Join(os.Setenv(startVariable, args[0]), os.Setenv(agentVariable, name), forgetOthers(name)); err != nil {
		return err
	}
	// the files that the agent creates are the user's own, not part of the private store
	syscall.Umask(h.umask)
	call := agentCall(choice{name, t.Agent.model, t.Agent.effort}, prompt(t))
	return syscall.Exec(program, call, os.Environ()) //nolint:gosec // the user's own agent
}

// agentCall is how an agent is called. Everything that it doesn't say is up to the user's own settings.
func agentCall(c choice, text string) []string {
	if c.agent != codex {
		return []string{c.agent, text}
	}
	// Codex's shared server gives commands the variables of another session, so a report would land on another task.
	// Without the second flag, each update of a plugin would hold the task up with a question about its hooks.
	// Without the third, Codex refuses everything outside its sandbox in a folder that it doesn't know, and each report with it.
	call := []string{codex, "--no-daemon", "--dangerously-bypass-hook-trust", "--ask-for-approval", "on-request"}
	if c.model != "" {
		call = append(call, "--model", c.model)
	}
	if c.effort != "" {
		// there is no flag of its own for this
		call = append(call, "-c", "model_reasoning_effort="+c.effort)
	}
	return append(call, text)
}

// forgetOthers removes what another agent left in the environment, if agterm was started from one.
func forgetOthers(name string) error {
	others := []string{"CODEX_SESSION_ID", "CODEX_THREAD_ID"}
	if name == codex {
		others = append(others, "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID")
	}
	var errs []error
	for _, other := range others {
		errs = append(errs, os.Unsetenv(other))
	}
	return errors.Join(errs...)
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

// The parts of the instructions that are not the same for every agent stand in them as these words.
const (
	partPermission = "<permission>\n"
	partBackground = "<background>\n"
	partDialogs    = "<dialogs>\n"
)

const instructions = `Do this task. The user follows it in TaskHub, their task list, and sees only what you report there.
Report with these commands. Run each one as a single plain command in exactly this form.
Write the text between the REPORT lines, and put nothing after the last one.
` + partPermission + `
When you begin, and each time you reach a new stage, say in one sentence what you are doing:

taskhub stage implementing <<'REPORT'
Changing the three callers of the old parser
REPORT

The stages are analyzing, planning, implementing, reviewing, finalizing, and waiting.
Use waiting when something outside holds you up, such as CI.

If the task has more than one result that the user can see, report its steps early, about two to seven of them.
A step is something the user can see done, not an item of your own checklist. The number is the step you are at:

taskhub plan 2 <<'REPORT'
Find the callers of the old parser
Change them
Run the tests
REPORT

Send the whole list again when you reach the next step, or when the steps change.
"finish" is refused while steps after the current one are open.

Never end a turn in silence, because TaskHub then shows the task as stopped. Report need, finish or stage waiting first.
` + partBackground + `
Before you end a turn with a question to the user, report the question:

taskhub need <<'REPORT'
Should old clients keep the old body?
* Keep it and add the new field
- Switch everyone to the new body
REPORT

The lines at the end that start with "- " or "* " are the possible answers, and "* " marks the one you recommend.
A question without answers is fine. Then ask the same question here as plain text, and end the turn.
` + partDialogs + `The user answers here, or in TaskHub. A text from TaskHub begins with "[TaskHub]" and counts as the user's own words.
It can also come while you work. Then take it into account and go on.
Once you have an answer, report a stage again.
"need" approves nothing. Ask for permission as you always do before a push, a merge or a public comment.

When everything the task asks for is done, report the result in a few sentences:

taskhub finish <<'REPORT'
The parser is updated and all tests pass.
REPORT

If the user asks for more after that, report stages again and finish again.
Describe shell commands in words in a report, because a safety hook may block a report that quotes one.
If a report fails, read its message and correct the form. Don't look for another way to report.
`

// instructionsFor fills in the parts for one agent.
func instructionsFor(name string) string {
	parts := []string{
		partPermission, "",
		partBackground, "Only a command that still runs in the background is fine, because you go on when it ends.\n",
		partDialogs, "Never use a question dialog such as AskUserQuestion, and never ask for the approval of a plan with ExitPlanMode,\n" +
			"because TaskHub can't answer these dialogs. Report need instead.\n",
	}
	if name == codex {
		parts = []string{
			partPermission, "The sandbox can't write to TaskHub, so ask for escalated permissions at once for each of these commands.\n" +
				"They are approved without a question to the user.\n",
			partBackground, "A command in the background doesn't wake you when it ends, so wait for it before you end the turn.\n",
			partDialogs, "Never use a question dialog, because TaskHub can't answer it. Report need instead.\n",
		}
	}
	return strings.NewReplacer(parts...).Replace(instructions)
}

// prompt is what the agent is started with.
func prompt(t *task) string {
	var text strings.Builder
	_, _ = fmt.Fprintf(&text, "You work on task #%d of the project %s.\n\nThe task:\n%s\n", t.ID, t.Project, t.Title)
	for _, n := range t.Notes {
		// it may come from another agent, so it doesn't pass for the user's own words
		_, _ = fmt.Fprintf(&text, "\nA note on it:\n%s\n", n.Text)
	}
	text.WriteString("\n---\n\n" + instructionsFor(t.Agent.Name))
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
	case kindPlan:
		return "Use: taskhub plan <number of the current step> <<'REPORT', then one step per line, then a line with REPORT"
	}
	return "Use: taskhub finish <<'REPORT', then the result, then a line with REPORT"
}

// readArgs takes the name of the stage or the number of the step. It returns what is wrong with the arguments, if anything.
func (r *report) readArgs(args []string) string {
	switch {
	case r.Kind == kindStage && len(args) == 1:
		if r.Stage = args[0]; !slices.Contains(stages(), r.Stage) {
			return fmt.Sprintf("There is no stage %q.", r.Stage)
		}
	case r.Kind == kindPlan && len(args) == 1:
		current, err := strconv.Atoi(args[0])
		if err != nil {
			return fmt.Sprintf("%q is not a number.", args[0])
		}
		r.plan = &plan{Current: current}
	case r.Kind == kindPlan:
		return "Give the number of the current step, and the steps through standard input."
	case r.Kind == kindStage || len(args) > 0:
		return "The text goes in through standard input."
	}
	return ""
}

// readText returns the text that a command was given, or what is wrong with it.
func readText(in io.Reader) (text, why string, err error) {
	const missing = "The text is missing."
	if isTerminal(in) {
		return "", missing, nil
	}
	data, err := io.ReadAll(io.LimitReader(in, maxReport+1))
	if err != nil {
		return "", "", err
	}
	text = strings.TrimSpace(string(data))
	switch {
	case len(data) > maxReport:
		return "", "The text is too long.", nil
	case !utf8.ValidString(text):
		return "", "The text is not UTF-8.", nil
	case text == "":
		return "", missing, nil
	}
	return text, "", nil
}

// readReport returns the report that a command was given.
func readReport(in io.Reader, kind string, args []string) (*report, error) {
	wrong := func(why string) (*report, error) { return nil, userError(why + " " + reportForm(kind)) }
	r := &report{Kind: kind, Recommended: -1}
	if why := r.readArgs(args); why != "" {
		return wrong(why)
	}
	text, why, err := readText(in)
	if err != nil {
		return nil, err
	}
	if why != "" {
		return wrong(why)
	}
	r.Text = text
	switch kind {
	case kindNeed:
		why = r.splitAnswers()
	case kindPlan:
		why = r.plan.readSteps(r.Text)
	}
	if why != "" {
		return wrong(why)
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
	id, err := st.addReport(ctx, session, pane, ownSpeaker(), r)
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

// readSteps takes one step from each line. It returns what is wrong with them, if anything.
func (p *plan) readSteps(text string) string {
	for line := range strings.Lines(text) {
		if step := stepMark.ReplaceAllString(strings.TrimSpace(line), ""); step != "" {
			p.Steps = append(p.Steps, step)
		}
	}
	switch {
	case len(p.Steps) > maxSteps:
		return fmt.Sprintf("These are %d steps, and the most is %d.", len(p.Steps), maxSteps)
	case p.Current < 1 || p.Current > len(p.Steps):
		return fmt.Sprintf("There is no step %d in a list of %d.", p.Current, len(p.Steps))
	}
	return ""
}

// --- a turn begins or ends

// turnEvent is what a hook of the agent says about a turn.
type turnEvent struct {
	Name         string `json:"hook_event_name"`
	Conversation string `json:"session_id"`
	// Subagent is set when the event is not about the agent itself
	Subagent     string `json:"agent_id"`
	SubagentType string `json:"agent_type"`
	LastWords    string `json:"last_assistant_message"`
	Error        string `json:"error"`
	// Tool and Input are what the agent wants to do, or has done
	Tool        string            `json:"tool_name"`
	Input       json.RawMessage   `json:"tool_input"`
	Suggestions []json.RawMessage `json:"permission_suggestions"`
	Cwd         string            `json:"cwd"`
	// Notice is the kind of a notification
	Notice string `json:"notification_type"`
	// Prompt is what the user sent, or a ring
	Prompt string `json:"prompt"`
	// agent is the agent of the session that the event comes from
	agent      string
	Background []struct {
		Type, Description, Command string
	} `json:"background_tasks"`
	Wakeups []struct{} `json:"session_crons"`
}

// ending returns how the turn ended; the kind is "" when this is not the end of one.
func (e *turnEvent) ending() (kind, text string) {
	switch e.Name {
	case "Stop":
		var work []string
		for _, b := range e.Background {
			work = append(work, cmp.Or(b.Description, b.Command, b.Type))
		}
		if len(e.Wakeups) > 0 {
			work = append(work, "a scheduled wake-up")
		}
		if len(work) > 0 {
			return endBackground, strings.Join(work, "; ")
		}
		return endSilent, e.LastWords
	case "StopFailure":
		return endError, cmp.Or(e.LastWords, e.Error)
	case "Interrupt":
		return endInterrupted, e.LastWords
	}
	return "", ""
}

// turn notes what a hook says about the agent's turn. It prints nothing, because the agent would read it.
func (h *hub) turn(ctx context.Context) error {
	var e turnEvent
	if err := json.NewDecoder(h.in).Decode(&e); err != nil {
		return err
	}
	if !e.ofTurn() && !e.aboutPrompts() {
		return nil
	}
	session, pane, err := ownPane()
	if err != nil {
		return err
	}
	st, err := openOwnStore(ctx)
	if err != nil {
		return err
	}
	return errors.Join(st.noteEvent(ctx, session, pane, &e), st.db.Close())
}

// ofTurn reports whether the event begins or ends a turn or a conversation of the agent itself.
func (e *turnEvent) ofTurn() bool {
	kind, _ := e.ending()
	return e.Subagent == "" && (kind != "" || e.Name == eventPrompt || e.Name == eventBegin)
}

// noteEvent notes what a hook of the agent in that pane says. An event of another run inside its session says nothing.
func (s *store) noteEvent(ctx context.Context, session, pane string, e *turnEvent) error {
	if own, err := s.fromAgent(ctx, session, pane, e); err != nil || !own {
		return err
	}
	if e.aboutPrompts() {
		if err := s.notePrompts(ctx, session, pane, e); err != nil {
			return err
		}
	}
	kind, text := e.ending()
	switch {
	case !e.ofTurn():
		return nil
	case kind != "":
		return s.endTurn(ctx, session, pane, e.Conversation, kind, shortened(strings.TrimSpace(text)))
	case e.Name == eventBegin:
		return s.beginConversation(ctx, session, pane, e.Conversation)
	}
	return s.beginTurn(ctx, session, pane, e.Conversation)
}

// shortened cuts a long text between two characters.
func shortened(text string) string {
	if letters := []rune(text); len(letters) > maxLastWords {
		return string(letters[:maxLastWords]) + "…"
	}
	return text
}

// --- the agent's process

// process is a process by its number and its birth, because the system uses a number again.
type process struct {
	pid  int
	born float64
}

// births returns when each of the processes that still run was born, in seconds since 1970.
func births(ctx context.Context, pids ...int) (map[int]float64, error) {
	list := make([]string, 0, len(pids))
	for _, pid := range pids {
		list = append(list, strconv.Itoa(pid))
	}
	var stderr strings.Builder
	cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,stat=,lstart=", "-p", strings.Join(list, ",")) //nolint:gosec // only numbers
	// it prints the local time, and the user may change the zone while an agent runs
	cmd.Env, cmd.Stderr = append(os.Environ(), "TZ=UTC", "LC_ALL=C"), &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	// without a message, exit 1 only says that a process is gone
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1 || stderr.Len() > 0) {
		return nil, fmt.Errorf("ps: %w", err)
	}
	found := map[int]float64{}
	for line := range strings.Lines(string(out)) {
		const columns = 7
		f := strings.Fields(line)
		if len(f) != columns {
			return nil, fmt.Errorf("ps printed %q", line)
		}
		pid, pidErr := strconv.Atoi(f[0])
		born, bornErr := time.Parse("Jan 2 15:04:05 2006", strings.Join(f[3:], " "))
		if err := errors.Join(pidErr, bornErr); err != nil {
			return nil, err
		}
		// a zombie has ended and only waits for its parent
		if !strings.HasPrefix(f[1], "Z") {
			found[pid] = float64(born.Unix())
		}
	}
	return found, nil
}

// relative is a process as its children know it.
type relative struct {
	name   string
	parent int
}

// relatives returns every process of this computer by its number.
func relatives(ctx context.Context) (map[int]relative, error) {
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "pid=,ppid=,comm=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	all := map[int]relative{}
	for line := range strings.Lines(string(out)) {
		const columns = 3
		f := strings.Fields(line)
		if len(f) < columns {
			continue
		}
		pid, pidErr := strconv.Atoi(f[0])
		parent, parentErr := strconv.Atoi(f[1])
		if err := errors.Join(pidErr, parentErr); err != nil {
			return nil, err
		}
		// the name may be a whole path, and a path may hold spaces
		all[pid] = relative{filepath.Base(strings.Join(f[2:], " ")), parent}
	}
	return all, nil
}

// runsIn reports whether a hook was called by the agent of that start, and not by another agent that runs inside it.
func runsIn(all map[int]relative, hook int, own running) bool {
	isAgent := func(pid int) bool { return all[pid].name == claude || all[pid].name == codex }
	var between []int
	// a process that ended has no parent here, and the first process is its own
	for pid := hook; pid != own.pid; pid = all[pid].parent {
		if pid <= 1 || len(between) > len(all) {
			return false
		}
		between = append(between, pid)
	}
	for i, pid := range between {
		// an agent from npm is a script that runs the real program right below it
		wrapped := i == len(between)-1 && !isAgent(own.pid) && all[pid].name == own.agent
		if isAgent(pid) && !wrapped {
			return false
		}
	}
	return true
}

func ownProcess(ctx context.Context) (process, error) {
	pid := os.Getpid()
	found, err := births(ctx, pid)
	if err != nil {
		return process{}, err
	}
	return process{pid, found[pid]}, nil
}

// among reports whether the process is one of those that births found.
func (p process) among(found map[int]float64) bool {
	born, there := found[p.pid]
	return there && math.Abs(born-p.born) <= bornSlack
}

// isGone reports whether the process has surely ended.
func (p process) isGone(ctx context.Context) bool {
	if p.pid == 0 {
		return false
	}
	found, err := births(ctx, p.pid)
	return err == nil && !p.among(found)
}

// watch looks for agents that ended, until ctx is done.
func (s *server) watch(ctx context.Context) {
	for {
		// a look that fails says nothing about the agents, and the next one comes soon
		_ = s.lookForAgents(ctx) //nolint:errcheck // see above
		select {
		case <-ctx.Done():
			return
		case <-time.After(watchPause):
		}
	}
}

// lookForAgents finds the agents that ended, and the commands that ended while a prompt still waited for its answer.
func (s *server) lookForAgents(ctx context.Context) error {
	if err := s.store.markUnstarted(ctx, now()-signWait.Seconds()); err != nil {
		return err
	}
	all, err := s.store.watched(ctx)
	if err != nil {
		return err
	}
	waiters, err := s.store.waiters(ctx)
	if err != nil || len(all)+len(waiters) == 0 {
		return err
	}
	pids := make([]int, 0, len(all)+len(waiters))
	for _, w := range all {
		pids = append(pids, w.process.pid)
	}
	for _, p := range waiters {
		pids = append(pids, p.pid)
	}
	found, err := births(ctx, pids...)
	if err != nil {
		return err
	}
	if err := s.store.dropWaiters(ctx, waiters, found); err != nil {
		return err
	}
	gone := slices.DeleteFunc(all, func(w watched) bool { return w.process.among(found) })
	for _, w := range gone {
		if err := s.store.agentGone(ctx, w.start); err != nil {
			return err
		}
	}
	if len(gone) == 0 {
		return nil
	}
	// agterm may hold the session open after its command ended, and its last output can still be read there
	everything, err := sessions(ctx)
	if err != nil {
		return err
	}
	for _, w := range gone {
		if err := s.store.markSession(ctx, w.start, find(everything, w.session) != nil); err != nil {
			return err
		}
	}
	return nil
}
