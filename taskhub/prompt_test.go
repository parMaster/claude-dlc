package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	viewRule = `{"type": "addRules", "rules": [{"toolName": "Bash", "ruleContent": "npm view *"}], "behavior": "allow",
		"destination": "localSettings"}`
	editMode = `{"type": "setMode", "mode": "acceptEdits", "destination": "session"}`
)

// compact takes the space out of a rule, as JSON is printed.
func compact(t *testing.T, text string) string {
	t.Helper()
	var out bytes.Buffer
	if err := json.Compact(&out, []byte(text)); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// asked is the event of a prompt for a shell command, from the agent itself or from a subagent.
func asked(command, subagent string) object {
	e := object{"hook_event_name": "PermissionRequest", "session_id": "c1", "cwd": "/elsewhere", "tool_name": "Bash",
		"tool_input":             object{"command": command, "description": "Look it up"},
		"permission_suggestions": []json.RawMessage{json.RawMessage(viewRule), json.RawMessage(editMode)}}
	if subagent != "" {
		e["agent_id"], e["agent_type"] = subagent, "Explore"
	}
	return e
}

// used is the event of a shell command that ended.
func used(name, command, subagent string) object {
	// the keys come in another order than in the prompt
	e := object{"hook_event_name": name, "tool_name": "Bash", "tool_use_id": "t1", "tool_response": "x",
		"tool_input": json.RawMessage(fmt.Sprintf(`{"description": "Look it up", "command": %q}`, command))}
	if subagent != "" {
		e["agent_id"] = subagent
	}
	return e
}

// waiting is a hook that waits for the answer to a prompt, in a process of its own.
type waiting struct {
	b    *agentBox
	cmd  *exec.Cmd
	done chan struct{}
	out  bytes.Buffer
}

// ask runs the hook of a prompt and returns when the prompt is on the task.
func (b *agentBox) ask(event object) *waiting {
	b.Helper()
	before := len(b.task().Agent.Prompts)
	w := &waiting{b: b, cmd: b.process("prompt"), done: make(chan struct{})}
	w.cmd.Stdin, w.cmd.Stdout = strings.NewReader(toJSON(b.T, event)), &w.out
	b.ok(w.cmd.Start())
	go func() {
		defer close(w.done)
		_ = w.cmd.Wait() //nolint:errcheck // the output says it all
	}()
	b.wait("the prompt", func() bool { return len(b.task().Agent.Prompts) == before+1 })
	return w
}

// said returns what the hook printed once it has ended.
func (w *waiting) said() string {
	w.b.Helper()
	select {
	case <-w.done:
	case <-time.After(10 * time.Second):
		w.b.Fatal("the hook still waits")
	}
	return strings.TrimSpace(w.out.String())
}

func (w *waiting) waits() bool {
	select {
	case <-w.done:
		return false
	default:
		return true
	}
}

// open returns the numbers of the prompts on the task.
func (b *agentBox) open() []int64 {
	b.Helper()
	all := []int64{}
	for _, p := range b.task().Agent.Prompts {
		all = append(all, p.ID)
	}
	return all
}

func (b *agentBox) note(event object) {
	b.Helper()
	b.event(toJSON(b.T, event))
}

func TestAnAnswerFromTheListReachesTheHook(t *testing.T) {
	for i, c := range []struct{ as, text, want string }{
		{answerOnce, "", `{"behavior":"allow"}`},
		{answerAlways, "", `{"behavior":"allow","updatedPermissions":[` + compact(t, viewRule) + `]}`},
		{answerRefuse, "", `{"behavior":"deny","message":"` + refusedInList + `"}`},
		{answerRefuse, "use \"pnpm\"\nplease", `{"behavior":"deny","message":"` + refusedInList + ` They wrote: use \"pnpm\"\nplease"}`},
	} {
		// a repeated name would put a # into the path of the store
		t.Run(fmt.Sprint(c.as, i), func(t *testing.T) {
			b := newWriter(t)
			b.sql("UPDATE tasks SET state = 'waiting'")
			hook := b.ask(asked("npm view left-pad", ""))
			got := b.task()
			equal(t, "state and call", []any{got.State, got.Calls}, []any{"waiting", true})
			p := got.Agent.Prompts[0]
			equal(t, "title", p.Title, "Run a command: Look it up")
			equal(t, "input", p.Shows, []shown{{"", "npm view left-pad"}})
			equal(t, "rules and folder", []any{p.Always, p.Saved, p.Folder},
				[]any{[]string{"npm view *"}, []string{"in .claude/settings.local.json of the project"}, "/elsewhere"})

			b.post(b.info, "/api/draft", object{"name": "prompt:1", "text": "half"})
			b.post(b.info, "/api/prompt", object{"prompt": 1, "as": c.as, "text": c.text})
			var printed struct {
				HookSpecificOutput struct {
					HookEventName string
					Decision      json.RawMessage
				}
			}
			b.ok(json.Unmarshal([]byte(hook.said()), &printed))
			equal(t, "event", printed.HookSpecificOutput.HookEventName, "PermissionRequest")
			equal(t, "decision", string(printed.HookSpecificOutput.Decision), c.want)
			b.refuse("/api/prompt", object{"prompt": 1, "as": answerOnce}, "answered already")
			got = b.task()
			equal(t, "state and call afterwards", []any{got.State, got.Calls, len(got.Agent.Prompts)}, []any{"waiting", false, 0})
			equal(t, "drafts", len(b.tasks(b.info).Drafts), 0)
		})
	}
}

func TestAnAnswerGoesToItsOwnPromptOnly(t *testing.T) {
	b := newWriter(t)
	first, second := b.ask(asked("npm view a", "")), b.ask(asked("npm view b", ""))
	b.post(b.info, "/api/prompt", object{"prompt": 2, "as": answerOnce})
	equal(t, "the second", second.said() != "", true)
	equal(t, "open", b.open(), []int64{1})
	equal(t, "the first waits", first.waits(), true)
	b.refuse("/api/prompt", object{"prompt": 2, "as": answerRefuse}, "answered already")
	status, _ := b.request(b.info, http.MethodPost, "/api/prompt", `{"prompt": 9, "as": "once"}`, nil)
	equal(t, "no such prompt", status, http.StatusBadRequest)
	status, _ = b.request(b.info, http.MethodPost, "/api/prompt", `{"prompt": 1, "as": "yes"}`, nil)
	equal(t, "no such answer", status, http.StatusBadRequest)
	equal(t, "the first still waits", first.waits(), true)
}

func TestWhatSettlesAPrompt(t *testing.T) {
	const command = "npm view a"
	for name, c := range map[string]struct {
		event    object
		subagent string
		settled  bool
	}{
		"done":                    {used(eventToolDone, command, ""), "", true},
		"failed":                  {used(eventToolFailed, command, ""), "", true},
		"another command":         {used(eventToolDone, "npm view b", ""), "", false},
		"a subagent's command":    {used(eventToolDone, command, "a1"), "", false},
		"the subagent's command":  {used(eventToolDone, command, "a1"), "a1", true},
		"the agent's own command": {used(eventToolDone, command, ""), "a1", false},
		"stop":                    {object{"hook_event_name": "Stop", "session_id": "c1"}, "", true},
		"an error":                {object{"hook_event_name": "StopFailure", "session_id": "c1"}, "", true},
		"an interrupt":            {object{"hook_event_name": "Interrupt", "session_id": "c1"}, "", true},
		"the next prompt":         {object{"hook_event_name": "UserPromptSubmit", "session_id": "c1"}, "", true},
		"the agent's stop":        {object{"hook_event_name": "Stop", "session_id": "c1"}, "a1", false},
		"the subagent's stop":     {object{"hook_event_name": "SubagentStop", "agent_id": "a1"}, "a1", true},
		"another subagent's stop": {object{"hook_event_name": "SubagentStop", "agent_id": "a2"}, "a1", false},
		"batch":                   {object{"hook_event_name": "PostToolBatch", "session_id": "c1"}, "", true},
		"the subagent's batch":    {object{"hook_event_name": "PostToolBatch", "agent_id": "a1"}, "a1", true},
		"the agent's own batch":   {object{"hook_event_name": "PostToolBatch", "session_id": "c1"}, "a1", false},
	} {
		t.Run(name, func(t *testing.T) {
			b := newWriter(t)
			hook := b.ask(asked(command, c.subagent))
			if c.event["hook_event_name"] == "PostToolBatch" {
				_, out, err := b.report(toJSON(t, c.event), "deliver", deliverWorking)
				equal(t, "output", out+err, "")
			} else {
				b.note(c.event)
			}
			equal(t, "settled", len(b.open()) == 0, c.settled)
			if c.settled {
				equal(t, "the hook's output", hook.said(), "")
			} else {
				equal(t, "the hook waits", hook.waits(), true)
			}
		})
	}
}

func TestEqualPromptsAreSettledOneByOne(t *testing.T) {
	b := newWriter(t)
	b.ask(asked("npm view a", ""))
	b.ask(asked("npm view a", ""))
	b.note(used(eventToolDone, "npm view a", ""))
	equal(t, "after the first end", b.open(), []int64{2})
	b.note(used(eventToolDone, "npm view a", ""))
	equal(t, "after the second end", b.open(), []int64{})

	// the end of a command that was allowed in TaskHub says nothing about an equal one that is asked while it runs
	allowed := b.ask(asked("npm view a", ""))
	b.post(b.info, "/api/prompt", object{"prompt": 3, "as": answerOnce})
	allowed.said()
	b.ask(asked("npm view a", ""))
	b.note(used(eventToolDone, "npm view a", ""))
	equal(t, "after the end of the allowed one", b.open(), []int64{4})
}

func TestAHookThatEndsSettlesItsPrompt(t *testing.T) {
	b := newWriter(t)
	refused := b.ask(asked("npm view a", ""))
	b.ok(refused.cmd.Process.Signal(syscall.SIGTERM))
	equal(t, "output after a no in the session", refused.said(), "")
	equal(t, "open", b.open(), []int64{})

	killed := b.ask(asked("npm view b", ""))
	b.ok(killed.cmd.Process.Kill())
	b.wait("the look of the server", func() bool { return len(b.open()) == 0 })

	// a dead agent answers for all of its prompts
	b.ask(asked("npm view c", "a1"))
	b.note(object{"hook_event_name": eventNotice, "notification_type": noticePrompt})
	b.sql("UPDATE starts SET born = born - 60")
	b.wait("the end of the agent", func() bool { got := b.task(); return got.Agent.Ending != nil && !got.Calls })
}

func TestOpenGivesThePromptOfASubagentBack(t *testing.T) {
	b := newWriter(t)
	own, other := b.ask(asked("npm view a", "")), b.ask(asked("npm view b", "a1"))
	equal(t, "who asks", b.task().Agent.Prompts[1].Subagent, "Explore")
	b.post(b.info, "/api/open", object{"task": 1})
	equal(t, "the hook's output", other.said(), "")
	equal(t, "the agent's own prompt", own.waits(), true)
	p := b.task().Agent.Prompts
	equal(t, "states", []string{p[0].State, p[1].State}, []string{promptOpen, promptInSession})
	b.refuse("/api/prompt", object{"prompt": 2, "as": answerOnce}, "Answer it there")
	// the notification of the dialog that shows now is about a known prompt
	b.note(object{"hook_event_name": eventNotice, "notification_type": noticePrompt, "agent_id": "a1"})
	equal(t, "elsewhere", b.task().Agent.Elsewhere, 0)
	b.note(used(eventToolDone, "npm view b", "a1"))
	equal(t, "open", b.open(), []int64{1})
}

// askedByCodex is the event of a prompt of Codex, and usedByCodex the end of that tool.
func askedByCodex(tool, command string) object {
	input := object{"command": command}
	if tool == bashTool {
		input["description"], input["sandbox_permissions"] = "May I look?", "require_escalated"
	}
	return object{"hook_event_name": "PermissionRequest", "session_id": "c1", "turn_id": "t", "cwd": "/elsewhere", "tool_name": tool,
		"tool_input": input, "permission_suggestions": []json.RawMessage{json.RawMessage(viewRule)}}
}

func usedByCodex(tool, command string) object {
	return object{"hook_event_name": eventToolDone, "session_id": "c1", "turn_id": "t", "tool_name": tool,
		"tool_input": object{"command": command}}
}

func TestAPromptOfCodexIsAnsweredInTheList(t *testing.T) {
	const patch = "*** Begin Patch\n*** Add File: /elsewhere/a\n+x\n*** End Patch"
	for _, c := range []struct{ tool, command, title string }{
		{bashTool, "git fetch --tags", "Run a command: May I look?"}, {patchTool, patch, "Change files"},
	} {
		t.Run(c.tool, func(t *testing.T) {
			b := newWriterOf(t, codex)
			hook := b.ask(askedByCodex(c.tool, c.command))
			p := b.task().Agent.Prompts[0]
			equal(t, "the card", []any{p.Title, p.Shows, p.Always}, []any{c.title, []shown{{"", c.command}}, []string{}})
			b.post(b.info, "/api/prompt", object{"prompt": 1, "as": answerOnce})
			equal(t, "allowed", hook.said(), `{"hookSpecificOutput":{"decision":{"behavior":"allow"},"hookEventName":"PermissionRequest"}}`)
			b.note(usedByCodex(c.tool, c.command))

			hook = b.ask(askedByCodex(c.tool, c.command))
			b.post(b.info, "/api/prompt", object{"prompt": 2, "as": answerRefuse, "text": "not now"})
			equal(t, "refused", strings.Contains(hook.said(), refusedInList+" They wrote: not now"), true)

			// it was allowed in the session, where the end of the tool is all that TaskHub hears
			hook = b.ask(askedByCodex(c.tool, c.command))
			b.post(b.info, "/api/open", object{"task": 1})
			equal(t, "given back", []any{hook.said(), b.task().Agent.Prompts[0].State}, []any{"", promptInSession})
			b.note(usedByCodex(c.tool, "another"))
			equal(t, "after another tool", b.open(), []int64{3})
			b.note(usedByCodex(c.tool, c.command))
			equal(t, "after the tool", b.open(), []int64{})
		})
	}
}

func TestWhatSettlesAPromptOfCodex(t *testing.T) {
	for name, event := range map[string]object{
		"stop":      {"hook_event_name": "Stop", "session_id": "c1", "turn_id": "t"},
		"interrupt": {"hook_event_name": "Interrupt", "session_id": "c1", "turn_id": "t"},
		"a prompt":  {"hook_event_name": "UserPromptSubmit", "session_id": "c1", "turn_id": "t", "prompt": "go on"},
	} {
		t.Run(name, func(t *testing.T) {
			b := newWriterOf(t, codex)
			hook := b.ask(askedByCodex(bashTool, "ls"))
			if name == "a prompt" {
				_, out, err := b.report(toJSON(t, event), "deliver", deliverWorking)
				equal(t, "output", out+err, "")
			} else {
				b.note(event)
			}
			equal(t, "the hook's output", hook.said(), "")
			equal(t, "open", b.open(), []int64{})
		})
	}
	// Esc ends the hook without a signal that it could catch
	b := newWriterOf(t, codex)
	b.ok(b.ask(askedByCodex(bashTool, "ls")).cmd.Process.Kill())
	b.wait("the look of the server", func() bool { return len(b.open()) == 0 })
}

func TestWithoutAServerTheSessionOfCodexAsks(t *testing.T) {
	b := newWriterOf(t, codex)
	hook := b.ask(askedByCodex(bashTool, "ls"))
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	equal(t, "after the server went away", hook.said(), "")
	code, out, _ := b.report(toJSON(t, askedByCodex(bashTool, "ls -l")), "prompt")
	equal(t, "without a server", []any{code, out}, []any{0, ""})
	b.info, _ = b.start()
	p := b.task().Agent.Prompts
	equal(t, "states", []string{p[0].State, p[1].State}, []string{promptInSession, promptInSession})

	// one that is only replaced takes no prompt away
	hook = b.ask(askedByCodex(bashTool, "ls -a"))
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.info, _ = b.start()
	time.Sleep(serverPoll + serverPoll/2)
	equal(t, "after a restart", hook.waits(), true)
}

func TestOnlyAClickAllows(t *testing.T) {
	b := newWriter(t)
	hook := b.ask(asked("npm view a", ""))
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.info, _ = b.start()
	equal(t, "after a restart", []any{hook.waits(), b.open()}, []any{true, []int64{1}})
	// an answer that makes no sense
	for i, decision := range []string{"", "{", "null", `{"behavior": "yes"}`} {
		if i > 0 {
			hook = b.ask(asked("npm view a", ""))
		}
		b.sql(fmt.Sprintf("UPDATE prompts SET state = 'answered', decision = '%s' WHERE id = %d", decision, i+1))
		equal(t, "output for "+decision, hook.said(), "")
	}
	hook = b.ask(asked("npm view a", ""))
	b.ok(os.Rename(b.db, b.db+".away"))
	equal(t, "output without the store", hook.said(), "")

	// without a task, or without anything to read
	for _, input := range []string{"", "{", toJSON(t, asked("x", ""))} {
		code, out, _ := b.report(input, "prompt")
		equal(t, "without a store", []any{code, out}, []any{1, ""})
	}
}

func TestAPromptIsAnsweredWithoutTheServer(t *testing.T) {
	b := newWriter(t)
	hook := b.ask(asked("npm view a", ""))
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.ok(b.store(migrations()).answerPrompt(t.Context(), 1, answerOnce, ""))
	equal(t, "allowed", strings.Contains(hook.said(), `"allow"`), true)
}

func TestAnUnknownPromptShows(t *testing.T) {
	b := newWriter(t)
	notice := object{"hook_event_name": eventNotice, "notification_type": noticePrompt}
	b.note(object{"hook_event_name": eventNotice, "notification_type": "idle_prompt"})
	equal(t, "another notification", b.task().Calls, false)
	b.sql("UPDATE tasks SET state = 'done'")
	b.note(notice)
	got := b.task()
	equal(t, "an unknown one", []any{got.State, got.Calls, got.Agent.Elsewhere > 0}, []any{"done", true, true})
	b.note(used(eventToolDone, "curl x", "a1"))
	equal(t, "a sign of a subagent", b.task().Calls, true)
	b.note(used(eventToolDone, "curl x", ""))
	got = b.task()
	equal(t, "after the tool", []any{got.State, got.Calls}, []any{"done", false})

	b.ask(asked("npm view a", ""))
	b.note(notice)
	equal(t, "a known one", b.task().Agent.Elsewhere, 0)
}

func TestDialogsAreAnsweredInTheSession(t *testing.T) {
	b := newWriter(t)
	event := object{"hook_event_name": "PermissionRequest", "session_id": "c1", "tool_name": planTool,
		"tool_input": object{"plan": "1. Do it"}}
	hook := b.ask(event)
	p := b.task().Agent.Prompts[0]
	equal(t, "what is shown", []any{p.Dialog, p.Title, p.Shows}, []any{true, "A plan to approve", []shown{{"", "1. Do it"}}})
	for _, as := range []string{answerOnce, answerAlways, answerRefuse} {
		b.refuse("/api/prompt", object{"prompt": 1, "as": as}, "Only the session")
	}
	equal(t, "the hook waits", hook.waits(), true)
	// a subagent's dialog would never show while a command waits
	event["agent_id"] = "a1"
	equal(t, "for a subagent", b.ask(event).said(), "")
	equal(t, "open", b.open(), []int64{1, 2})
}

func TestTheWholeInputIsShown(t *testing.T) {
	long := strings.Repeat("echo x\n", 5000) + "rm -rf ~"
	for _, c := range []struct {
		tool, input string
		title       string
		want        []shown
	}{
		{bashTool, toJSON(t, object{"command": long, "run_in_background": true}), "Run a command",
			[]shown{{"", long}, {"run_in_background", "true"}}},
		{"Edit", `{"new_string": "b", "file_path": "/a", "old_string": "<a>", "replace_all": false}`, "Change a file",
			[]shown{{"", "/a"}, {"old_string", "<a>"}, {"new_string", "b"}, {"replace_all", "false"}}},
		{"Write", `{"content": "text\n", "file_path": "/a"}`, "Write a file", []shown{{"", "/a"}, {"content", "text\n"}}},
		{"mcp__x__y", `{"b": {"c": [1.50, "<"]}, "a": "1"}`, "Use mcp__x__y",
			[]shown{{"a", "1"}, {"b", "{\n  \"c\": [\n    1.50,\n    \"<\"\n  ]\n}"}}},
		{"Other", "", "Use Other", []shown{}},
	} {
		p, err := newPrompt(&turnEvent{Tool: c.tool, Input: json.RawMessage(c.input)}, process{})
		if err != nil {
			t.Fatal(c.tool, err)
		}
		equal(t, "title", p.Title, c.title)
		equal(t, c.tool, p.Shows, c.want)
		equal(t, "long", p.Long, false)
	}
	if _, err := newPrompt(&turnEvent{Tool: "Other", Input: json.RawMessage(`["x"]`)}, process{}); err == nil {
		t.Error("an input that can't be shown was taken")
	}
}

func TestHiddenCharactersAreVisible(t *testing.T) {
	for text, want := range map[string]string{
		"a\tb\nü 漢 — ⟨x⟩":      "a\tb\nü 漢 — ⟨x⟩",
		"a\u202eb\u2066c":      "a⟨U+202E⟩b⟨U+2066⟩c",
		"a\u200bb\ufeff\u00ad": "a⟨U+200B⟩b⟨U+FEFF⟩⟨U+00AD⟩",
		"a\rb\x1b[2K\x00\x7f":  "a⟨U+000D⟩b⟨U+001B⟩[2K⟨U+0000⟩⟨U+007F⟩",
		"a\u00a0b\u3000\u2028": "a⟨U+00A0⟩b⟨U+3000⟩⟨U+2028⟩",
		"a\u3164b\u2800\ufe0f": "a⟨U+3164⟩b⟨U+2800⟩⟨U+FE0F⟩",
		"a\U000e0041":          "a⟨U+E0041⟩",
	} {
		equal(t, fmt.Sprintf("%+q", text), visible(text), want)
	}
}

func TestATooLongInputCannotBeAllowed(t *testing.T) {
	b := newWriter(t)
	hook := b.ask(asked(strings.Repeat("x", maxInput), ""))
	equal(t, "long", b.task().Agent.Prompts[0].Long, true)
	for _, as := range []string{answerOnce, answerAlways} {
		b.refuse("/api/prompt", object{"prompt": 1, "as": as}, "too long")
	}
	b.post(b.info, "/api/prompt", object{"prompt": 1, "as": answerRefuse})
	equal(t, "refused", strings.Contains(hook.said(), `"deny"`), true)
}

func TestTheInputOfASettledPromptIsGone(t *testing.T) {
	b := newWriter(t)
	const secret = "a-secret-of-the-file"
	hook := b.ask(asked("echo "+strings.Repeat(secret, 1000), ""))
	equal(t, "in the store while it is open", strings.Contains(b.read(b.db), secret), true)
	b.post(b.info, "/api/prompt", object{"prompt": 1, "as": answerOnce})
	hook.said()
	files, err := filepath.Glob(filepath.Join(b.data, "*"))
	b.ok(err)
	for _, file := range files {
		if strings.Contains(b.read(file), secret) {
			t.Errorf("%s still holds the input", filepath.Base(file))
		}
	}
}

func TestAStoreOfVersion4MovesUp(t *testing.T) {
	b := newSandbox(t)
	b.addOld(4)
	b.sql(`INSERT INTO starts (task, agent, session, pane, created, used, known, conversation)
		VALUES (1, 'claude', 's', 'p', 1, 2, 'c1', 'c1')`)
	st := b.store(migrations())
	_, err := st.addReport(t.Context(), "s", "p", speaker{claude, "c1"}, &report{Kind: kindStage, Stage: "planning", Text: "Going on"})
	b.ok(err)
	p, err := newPrompt(&turnEvent{Tool: bashTool, Input: json.RawMessage(`{"command": "ls"}`)}, process{})
	b.ok(err)
	_, err = st.addPrompt(t.Context(), "s", "p", p)
	b.ok(err)
	got := b.snapshot(st).Tasks[0]
	equal(t, "report and prompts", []any{got.Agent.Last.Text, len(got.Agent.Prompts), got.Calls}, []any{"Going on", 1, true})
}
