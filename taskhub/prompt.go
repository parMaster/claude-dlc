package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	// The waiting command looks for an answer this often.
	promptPoll = 300 * time.Millisecond
	// Nobody reads more than this, in characters, so a longer input can't be allowed from TaskHub.
	maxInput = 200_000

	askTool  = "AskUserQuestion"
	planTool = "ExitPlanMode"
	bashTool = "Bash"
	// The tool of Codex that changes files. Its command is the whole patch.
	patchTool = "apply_patch"

	// The waiting command of a Codex looks for the server this often, and gives up after so many looks without one.
	serverPoll   = 2 * time.Second
	serverMisses = 3

	refusedInList = messageLabel + " The user refused this in TaskHub."

	errAnswered = userError("This was answered already.")
)

// The states of a prompt. The input is kept in the first three only.
const (
	// A command waits for the answer.
	promptOpen = "open"
	// The user clicked, and the command has not taken the answer yet.
	promptAnswered = "answered"
	// Only the session can answer.
	promptInSession = "session"
	// It was allowed in TaskHub, and its tool still runs. Its end must not settle an equal prompt.
	promptAllowed = "allowed"
	promptSettled = "settled"
)

// The answers that the page sends.
const (
	answerOnce   = "once"
	answerAlways = "always"
	answerRefuse = "refuse"
)

const (
	behaviorAllow = "allow"
	behaviorDeny  = "deny"
)

// The events of a hook that settle prompts, besides the ends of a turn.
const (
	eventToolDone   = "PostToolUse"
	eventToolFailed = "PostToolUseFailure"
	eventNotice     = "Notification"
	noticePrompt    = "permission_prompt"
)

// shown is one part of a prompt's input, ready to be read. The most important one has no name.
type shown struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// permission is a prompt of the agent: something that it may do only when the user says so.
type permission struct {
	Title string `json:"title"`
	State string `json:"state"`
	// Folder is the working folder when that is not the one of the project
	Folder string `json:"folder"`
	// Subagent is the kind of the subagent that asks, or ""
	Subagent            string `json:"subagent"`
	tool, input, digest string
	// agent is the number of the subagent, or ""
	agent string
	// rules is a JSON list of the suggestions, as Claude Code sent them
	rules string
	Shows []shown `json:"shows"`
	// Always names what "Always allow" would allow; it is empty when Claude Code suggests no rule
	Always []string `json:"always"`
	// Saved says where those rules are saved
	Saved   []string `json:"saved"`
	ID      int64    `json:"id"`
	Created float64  `json:"created"`
	// waiter is the command that waits for the answer
	waiter process
	// Dialog says that this is a question or a plan, which only the session can answer
	Dialog bool `json:"dialog"`
	// Long says that the input is cut, so it can't be allowed here
	Long bool `json:"long"`
}

// ruleSet is a suggestion of Claude Code to change its permissions.
type ruleSet struct {
	Type, Behavior, Destination string
	Rules                       []struct{ ToolName, RuleContent string }
}

// canonical writes JSON in one way, so that equal inputs are equal texts.
func canonical(input json.RawMessage) (string, error) {
	if len(input) == 0 {
		return "{}", nil
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	data, err := json.Marshal(value)
	return string(data), err
}

func digestOf(tool, input string) string {
	digest := sha256.Sum256([]byte(tool + "\n" + input))
	return hex.EncodeToString(digest[:])
}

func isDialog(tool string) bool { return tool == askTool || tool == planTool }

// digest names what the event is about, so that the end of a tool finds the prompt for it.
func (e *turnEvent) digest(input string) string {
	var of struct{ Command *string }
	// Codex says why it asks in the prompt only, so the rest of the input is not the same at the end
	if e.agent == codex && json.Unmarshal([]byte(input), &of) == nil && of.Command != nil {
		input = *of.Command
	}
	return digestOf(e.Tool, input)
}

// newPrompt reads what the hook says about a prompt.
func newPrompt(e *turnEvent, waiter process) (*permission, error) {
	input, err := canonical(e.Input)
	if err != nil {
		return nil, err
	}
	// a mode or a folder stays the choice of the session
	rules := []json.RawMessage{}
	if e.agent == codex {
		// it refuses an answer that changes its rules
		e.Suggestions = nil
	}
	for _, suggestion := range e.Suggestions {
		var r ruleSet
		if json.Unmarshal(suggestion, &r) == nil && r.Type == "addRules" && r.Behavior == behaviorAllow && len(r.Rules) > 0 {
			rules = append(rules, suggestion)
		}
	}
	kept, err := json.Marshal(rules)
	if err != nil {
		return nil, err
	}
	p := &permission{State: promptOpen, Folder: e.Cwd, Subagent: e.SubagentType, tool: e.Tool, input: input,
		digest: e.digest(input), agent: e.Subagent, rules: string(kept), waiter: waiter}
	if p.agent == "" {
		p.Subagent = ""
	}
	// the session shows no dialog of a background subagent while a command waits, and this one can't be answered in TaskHub
	if isDialog(p.tool) && p.agent != "" {
		p.State, p.waiter = promptInSession, process{}
	}
	// what the page can't show must not get into the store
	if err := p.describe(); err != nil {
		return nil, err
	}
	return p, nil
}

// --- how a prompt is shown

// visible replaces the characters that can't be seen, or that change the order of others, by their numbers.
func visible(text string) string {
	var out strings.Builder
	for _, r := range text {
		if isHidden(r) {
			_, _ = fmt.Fprintf(&out, "⟨U+%04X⟩", r)
		} else {
			_, _ = out.WriteRune(r)
		}
	}
	return out.String()
}

func isHidden(r rune) bool {
	switch r {
	case '\n', '\t', ' ':
		return false
	// these are letters or marks for Unicode, but they show nothing
	case '\u034F', '\u115F', '\u1160', '\u17B4', '\u17B5', '\u2800', '\u3164', '\uFFA0':
		return true
	}
	return !unicode.IsPrint(r) || unicode.Is(unicode.Variation_Selector, r)
}

// title says what the agent wants to do.
func (p *permission) title(description string) string {
	titles := map[string]string{bashTool: "Run a command", patchTool: "Change files", "Write": "Write a file", "Edit": "Change a file",
		"NotebookEdit": "Change a notebook", "Read": "Read a file", "WebFetch": "Open a web page", "WebSearch": "Search the web",
		askTool: "A question", planTool: "A plan to approve"}
	title := cmp.Or(titles[p.tool], "Use "+visible(p.tool))
	if description != "" {
		title += ": " + visible(description)
	}
	return title
}

// describe fills in what the page shows of the input and the rules.
func (p *permission) describe() error {
	fields := map[string]any{}
	decoder := json.NewDecoder(strings.NewReader(p.input))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		return err
	}
	var description string
	if text, ok := fields["description"].(string); ok && p.tool == bashTool {
		description = text
		delete(fields, "description")
	}
	// every prompt of Codex is about leaving its sandbox, so only another wish is worth a line
	if fields["sandbox_permissions"] == "require_escalated" {
		delete(fields, "sandbox_permissions")
	}
	p.Title, p.Dialog, p.Long = p.title(description), isDialog(p.tool), length(p.input) > maxInput
	p.Shows = []shown{}
	left := maxInput
	add := func(name string, value any) error {
		text, isText := value.(string)
		if !isText {
			var out bytes.Buffer
			encoder := json.NewEncoder(&out)
			encoder.SetEscapeHTML(false)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(value); err != nil {
				return err
			}
			text = strings.TrimSuffix(out.String(), "\n")
		}
		letters := []rune(text)
		if len(letters) > left {
			// indented JSON is longer than the input itself
			letters, p.Long = letters[:left], true
		}
		left -= len(letters)
		p.Shows = append(p.Shows, shown{visible(name), visible(string(letters))})
		return nil
	}
	first := map[string]string{bashTool: "command", patchTool: "command", planTool: "plan"}[p.tool]
	if first == "" {
		first = "file_path"
	}
	if value, ok := fields[first]; ok {
		if err := add("", value); err != nil {
			return err
		}
		delete(fields, first)
	}
	names := slices.Sorted(maps.Keys(fields))
	// the old text comes before the new one
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(fieldRank(a), fieldRank(b)) })
	for _, name := range names {
		if err := add(name, fields[name]); err != nil {
			return err
		}
	}
	return p.describeRules()
}

func fieldRank(name string) int {
	if i := slices.Index([]string{"old_string", "new_string", "content"}, name); i >= 0 {
		return i
	}
	const last = 3
	return last
}

func (p *permission) describeRules() error {
	p.Always, p.Saved = []string{}, []string{}
	var sets []ruleSet
	if err := json.Unmarshal([]byte(p.rules), &sets); err != nil {
		return err
	}
	places := map[string]string{"session": "for this session only", "localSettings": "in .claude/settings.local.json of the project",
		"projectSettings": "in .claude/settings.json of the project", "userSettings": "in ~/.claude/settings.json"}
	for _, set := range sets {
		for _, r := range set.Rules {
			name := cmp.Or(r.RuleContent, "every use of "+r.ToolName)
			if r.RuleContent != "" && r.ToolName != p.tool {
				name = r.ToolName + "(" + r.RuleContent + ")"
			}
			p.Always = append(p.Always, visible(name))
		}
		if place := cmp.Or(places[set.Destination], visible(set.Destination)); !slices.Contains(p.Saved, place) {
			p.Saved = append(p.Saved, place)
		}
	}
	return nil
}

// addPrompts gives the agent of each task its open prompts.
func addPrompts(ctx context.Context, tx *sql.Tx, byID map[int64]*task) error {
	return each(ctx, tx, `SELECT s.task, p.id, p.state, p.agent_type, p.tool, p.input, p.rules, p.folder, p.created
		FROM prompts p JOIN starts s ON s.id = p.start WHERE p.state IN ('open', 'answered', 'session')
		AND s.id = (SELECT max(id) FROM starts newer WHERE newer.task = s.task AND newer.session != '') ORDER BY p.id`,
		func(rows *sql.Rows) error {
			var owner int64
			p := &permission{}
			err := rows.Scan(&owner, &p.ID, &p.State, &p.Subagent, &p.tool, &p.input, &p.rules, &p.Folder, &p.Created)
			if err != nil {
				return err
			}
			if err := p.describe(); err != nil {
				return err
			}
			p.Subagent, p.Folder = visible(p.Subagent), visible(fromHome(p.Folder))
			if t := byID[owner]; t != nil && t.Agent != nil {
				t.Agent.Prompts = append(t.Agent.Prompts, p)
			}
			return nil
		})
}

// --- a prompt opens and is settled

// addPrompt saves a prompt of the agent in that pane and returns its number.
func (s *store) addPrompt(ctx context.Context, session, pane string, p *permission) (int64, error) {
	var id int64
	err := s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		if !own.newest {
			// the page shows the session that took the task over
			return errNoTask
		}
		var project string
		err = tx.QueryRowContext(ctx, `SELECT coalesce((SELECT folder FROM projects WHERE name = project), '') FROM tasks WHERE id = ?`,
			own.task).Scan(&project)
		if err != nil {
			return err
		}
		if sameFolder(p.Folder, project) {
			p.Folder = ""
		}
		return tx.QueryRowContext(ctx, `INSERT INTO prompts
			(start, agent, agent_type, tool, input, digest, folder, rules, pid, born, state, created)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`, own.id, p.agent, p.Subagent, p.tool, p.input, p.digest, p.Folder,
			p.rules, p.waiter.pid, p.waiter.born, p.State, now()).Scan(&id)
	})
	return id, err
}

// closePrompt moves one prompt on to a state in which nobody reads its input any more.
func closePrompt(ctx context.Context, tx *sql.Tx, id int64, state string) error {
	_, err := tx.ExecContext(ctx, `UPDATE prompts SET state = ?, input = '', rules = '[]', folder = '', decision = '', pid = 0,
		digest = CASE WHEN ? = 'allowed' THEN digest ELSE '' END WHERE id = ?`, state, state, id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM drafts WHERE name = ?", fmt.Sprintf("prompt:%d", id))
	return err
}

// settlePrompts settles the prompts of an agent or a subagent: the oldest one with that digest, or all of them when it is "".
// Any sign of that agent also means that nothing unknown holds it up.
func settlePrompts(ctx context.Context, tx *sql.Tx, start int64, agent, digest string) error {
	_, err := tx.ExecContext(ctx, "UPDATE starts SET elsewhere = 0 WHERE id = ? AND elsewhere_agent = ?", start, agent)
	if err != nil {
		return err
	}
	for {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM prompts WHERE start = ? AND agent = ? AND state != 'settled'
			AND (? = '' OR digest = ?) ORDER BY id LIMIT 1`, start, agent, digest, digest).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := closePrompt(ctx, tx, id, promptSettled); err != nil || digest != "" {
			return err
		}
	}
}

// settleAll settles every prompt of a start whose agent is gone.
func settleAll(ctx context.Context, tx *sql.Tx, start int64) error {
	var agents []string
	query := fmt.Sprintf("SELECT DISTINCT agent FROM prompts WHERE start = %d AND state != 'settled'", start)
	err := each(ctx, tx, query, func(rows *sql.Rows) error {
		var agent string
		err := rows.Scan(&agent)
		agents = append(agents, agent)
		return err
	})
	if err != nil {
		return err
	}
	for _, agent := range agents {
		if err := settlePrompts(ctx, tx, start, agent, ""); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, "UPDATE starts SET elsewhere = 0 WHERE id = ?", start)
	return err
}

// aboutPrompts reports whether the event says something about prompts.
func (e *turnEvent) aboutPrompts() bool {
	switch e.Name {
	case eventToolDone, eventToolFailed, "PostToolBatch", "SubagentStop", "UserPromptSubmit":
		return true
	case eventNotice:
		return e.Notice == noticePrompt
	}
	kind, _ := e.ending()
	return kind != ""
}

// notePrompts settles what an event of the agent in that pane settles, or notes a prompt that no hook announced.
func (s *store) notePrompts(ctx context.Context, session, pane string, e *turnEvent) error {
	var digest string
	if e.Name == eventToolDone || e.Name == eventToolFailed {
		input, err := canonical(e.Input)
		if err != nil {
			return err
		}
		digest = e.digest(input)
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		if e.Name != eventNotice {
			return settlePrompts(ctx, tx, own.id, e.Subagent, digest)
		}
		_, err = tx.ExecContext(ctx, `UPDATE starts SET elsewhere = ?, elsewhere_agent = ? WHERE id = ? AND elsewhere = 0
			AND NOT EXISTS (SELECT 1 FROM prompts WHERE start = starts.id AND state IN ('open', 'answered', 'session'))`,
			now(), e.Subagent, own.id)
		return err
	})
}

// releasePrompts gives the prompts back to the session that it shows no dialogs for while a command waits.
// In Claude Code those are the prompts of subagents, and in Codex all of them.
func (s *store) releasePrompts(ctx context.Context, start int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE prompts SET state = 'session', pid = 0 WHERE start = ? AND state = 'open'
			AND (agent != '' OR 'codex' = (SELECT agent FROM starts WHERE id = prompts.start))`, start)
		return err
	})
}

// --- the answer

// decide returns the answer in the form that Claude Code takes from the hook.
func (p *permission) decide(as, text string) (string, error) {
	decision := object{"behavior": behaviorAllow}
	switch {
	case p.Dialog:
		return "", userError("Only the session can answer this.")
	case as == answerRefuse:
		message := refusedInList
		if text != "" {
			message += " They wrote: " + text
		}
		decision = object{"behavior": behaviorDeny, "message": message}
	case as != answerOnce && as != answerAlways:
		return "", badRequestError("not an answer to a prompt")
	case p.Long:
		return "", userError("This is too long to be read here. Answer it in the session.")
	case as == answerAlways && len(p.Always) == 0:
		return "", badRequestError("there is no rule for this")
	case as == answerAlways:
		decision["updatedPermissions"] = json.RawMessage(p.rules)
	}
	data, err := json.Marshal(decision)
	return string(data), err
}

// answerPrompt saves the user's answer to a prompt that is still open. The waiting command picks it up.
func (s *store) answerPrompt(ctx context.Context, id int64, as, text string) error {
	text = strings.TrimSpace(text)
	if n := length(text); n > maxMessage {
		return userError(fmt.Sprintf("The text has %d characters, and the most is %d.", n, maxMessage))
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		p := &permission{}
		err := tx.QueryRowContext(ctx, "SELECT state, tool, input, rules FROM prompts WHERE id = ?", id).
			Scan(&p.State, &p.tool, &p.input, &p.rules)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return badRequestError("no such prompt")
		case err != nil:
			return err
		case p.State == promptInSession:
			return userError("The session asks this now. Answer it there.")
		case p.State != promptOpen:
			return errAnswered
		}
		if err := p.describe(); err != nil {
			return err
		}
		decision, err := p.decide(as, text)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE prompts SET state = 'answered', decision = ? WHERE id = ?", decision, id)
		return err
	})
}

// takeDecision hands the user's answer out once. It returns nil when there is none or when it makes no sense.
func (s *store) takeDecision(ctx context.Context, id int64) (json.RawMessage, error) {
	var taken json.RawMessage
	err := s.write(ctx, func(tx *sql.Tx) error {
		var state, decision string
		if err := tx.QueryRowContext(ctx, "SELECT state, decision FROM prompts WHERE id = ?", id).Scan(&state, &decision); err != nil {
			return err
		}
		if state != promptAnswered {
			return nil
		}
		var got struct{ Behavior string }
		next := promptSettled
		if json.Unmarshal([]byte(decision), &got) == nil {
			switch got.Behavior {
			case behaviorAllow:
				taken, next = json.RawMessage(decision), promptAllowed
			case behaviorDeny:
				taken = json.RawMessage(decision)
			}
		}
		return closePrompt(ctx, tx, id, next)
	})
	if err != nil {
		return nil, err
	}
	return taken, nil
}

// awaitDecision waits until the prompt is answered in TaskHub or settled in another way, which gives nil.
// It only reads while it waits, so any number of prompts can wait without holding up the store.
// With needsServer it gives the prompt back when no server runs, because then nobody can click.
func (s *store) awaitDecision(ctx context.Context, id int64, needsServer bool) (json.RawMessage, error) {
	parent, always := os.Getppid(), context.WithoutCancel(ctx)
	misses, looked := 0, time.Now()
	for {
		if needsServer && time.Since(looked) > serverPoll {
			looked = time.Now()
			// one that is being replaced comes back in a moment
			misses++
			if serverRuns() {
				misses = 0
			}
			if misses >= serverMisses {
				return nil, s.giveBack(always, id)
			}
		}
		var state string
		if err := s.db.QueryRowContext(always, "SELECT state FROM prompts WHERE id = ?", id).Scan(&state); err != nil {
			return nil, err
		}
		switch {
		case state == promptAnswered:
			return s.takeDecision(always, id)
		case state != promptOpen:
			return nil, nil
		// Claude Code ends the hook when the session answered; without its parent nobody reads the answer either
		case ctx.Err() != nil || os.Getppid() != parent:
			return nil, s.write(always, func(tx *sql.Tx) error { return closePrompt(always, tx, id, promptSettled) })
		}
		select {
		case <-ctx.Done():
		case <-time.After(promptPoll):
		}
	}
}

func serverRuns() bool {
	_, runs, err := runningServer()
	return err == nil && runs
}

// giveBack leaves an open prompt to the session.
func (s *store) giveBack(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE prompts SET state = 'session', pid = 0 WHERE id = ? AND state = 'open'", id)
		return err
	})
}

// prompt shows a permission prompt on the task and prints the user's answer to it.
// Whatever goes wrong, it prints nothing, and the dialog in the session decides.
func (h *hub) prompt(ctx context.Context) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer stop()
	var e turnEvent
	if err := json.NewDecoder(h.in).Decode(&e); err != nil {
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
	decision, err := st.askInList(ctx, session, pane, &e)
	if err := errors.Join(err, st.db.Close()); err != nil || decision == nil {
		return err
	}
	return printDecision(h.out, e.Name, decision)
}

func (s *store) askInList(ctx context.Context, session, pane string, e *turnEvent) (json.RawMessage, error) {
	if own, err := s.fromAgent(ctx, session, pane, e); err != nil || !own {
		return nil, err
	}
	waiter, _ := ownProcess(ctx) //nolint:errcheck // without it, only the other signs settle the prompt
	p, err := newPrompt(e, waiter)
	if err != nil {
		return nil, err
	}
	// Claude Code shows its dialog all the while, but Codex shows none before this command ends
	needsServer := e.agent == codex
	if needsServer && !serverRuns() {
		p.State, p.waiter = promptInSession, process{}
	}
	id, err := s.addPrompt(context.WithoutCancel(ctx), session, pane, p)
	if err != nil || p.State != promptOpen {
		return nil, err
	}
	return s.awaitDecision(ctx, id, needsServer)
}

func printDecision(out io.Writer, event string, decision json.RawMessage) error {
	return json.NewEncoder(out).Encode(object{"hookSpecificOutput": object{"hookEventName": event, "decision": decision}})
}

// --- the commands that wait

// waiters returns the commands that wait for an answer, by the number of their prompt.
func (s *store) waiters(ctx context.Context) (map[int64]process, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, pid, born FROM prompts WHERE state IN ('open', 'answered') AND pid > 0")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	all := map[int64]process{}
	for rows.Next() {
		var id int64
		var p process
		if err := rows.Scan(&id, &p.pid, &p.born); err != nil {
			return nil, err
		}
		all[id] = p
	}
	return all, rows.Err()
}

// dropWaiters settles the prompts whose commands are not among the processes that births found.
func (s *store) dropWaiters(ctx context.Context, waiters map[int64]process, found map[int]float64) error {
	for id, p := range waiters {
		if p.among(found) {
			continue
		}
		if err := s.waiterGone(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// waiterGone settles a prompt whose command ended without a word, unless that happened by itself in the meantime.
func (s *store) waiterGone(ctx context.Context, id int64) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		var waits bool
		err := tx.QueryRowContext(ctx, "SELECT state IN ('open', 'answered') FROM prompts WHERE id = ?", id).Scan(&waits)
		if err != nil || !waits {
			return err
		}
		return closePrompt(ctx, tx, id, promptSettled)
	})
}
