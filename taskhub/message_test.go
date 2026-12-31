package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// began returns the event of a conversation that begins or goes on.
func began(source, conversation string) string {
	return fmt.Sprintf(`{"hook_event_name": "SessionStart", "source": %q, "session_id": %q}`, source, conversation)
}

const batch = `{"hook_event_name": "PostToolBatch", "session_id": "c1", "tool_calls": []}`

// newWriter is a box whose agent runs in the conversation c1 and can take texts.
func newWriter(t *testing.T) *agentBox {
	t.Helper()
	return newWriterOf(t, claude)
}

func newWriterOf(t *testing.T, name string) *agentBox {
	t.Helper()
	b := newAgent(t)
	b.agent = name
	b.converse("c1")
	b.begin()
	b.event(began("startup", "c1"))
	return b
}

// converse makes the commands of this test run in that conversation of the agent.
func (b *agentBox) converse(id string) {
	b.Helper()
	if b.agent == codex {
		b.Setenv("CODEX_SESSION_ID", id)
		return
	}
	b.Setenv("CLAUDE_CODE_ENTRYPOINT", "cli")
	b.Setenv("CLAUDE_CODE_SESSION_ID", id)
}

// rung returns the rings that a Codex got.
func (b *agentBox) rung() []string {
	b.Helper()
	data, err := os.ReadFile(filepath.Join(b.dir, "queue.log"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// send writes a text and waits until it was rung for, so no ring is under way when the test ends.
func (b *agentBox) send(body object) {
	b.Helper()
	rings := func() int {
		return strings.Count(b.read(filepath.Join(b.dir, "calls.log")), "msg send") + len(b.rung())
	}
	before := rings()
	b.post(b.info, "/api/message", body)
	if all := b.task().Messages; all[len(all)-1].State == messageWaiting {
		b.wait("the ring", func() bool { return rings() > before })
	}
}

// say writes a text on the page, about what the page shows now.
func (b *agentBox) say(key, text string) {
	b.Helper()
	a := b.task().Agent
	about := object{"task": 1, "key": key, "text": text, "question": a.Asked}
	if a.Question != 0 {
		about["question"], about["answer"] = a.Question, true
	}
	b.send(about)
}

// take asks for texts as a receiver does.
func (b *agentBox) take(how string) string {
	b.Helper()
	input := ""
	if how == deliverWorking {
		input = batch
	}
	code, out, err := b.report(input, "deliver", how)
	if code != 0 {
		b.Fatalf("deliver %s: %d %s", how, code, err)
	}
	return out
}

// fates returns the state and the reason of each text.
func (b *agentBox) fates() []string {
	b.Helper()
	var all []string
	for _, m := range b.task().Messages {
		all = append(all, strings.TrimSpace(m.State+" "+m.Reason))
	}
	return all
}

func TestAnAnswerReachesTheAgentOnce(t *testing.T) {
	b := newWriter(t)
	b.mustReport("Keep\nthe old body?\n* Yes\n- No", "need")
	b.event(`{"hook_event_name": "Stop", "session_id": "c1"}`)
	b.calls("")
	b.say("k", nasty)
	b.say("k", nasty)
	equal(t, "before the delivery", append(b.fates(), b.task().State), []string{"waiting", "needs"})
	second := object{"task": 1, "key": "k2", "text": "No", "question": b.task().Agent.Question, "answer": true}
	b.refuse("/api/message", second, "answer already")
	if calls := b.read(filepath.Join(b.dir, "calls.log")); strings.Contains(calls, "quoted") || !strings.Contains(calls, ":"+pane) {
		t.Errorf("agtermctl got:\n%s", calls)
	}

	got := b.take(deliverIdle)
	for _, part := range []string{messageLabel, "task #1", "your question: Keep the old body?", "\n\n" + nasty} {
		if !strings.Contains(got, part) {
			t.Errorf("%q is missing in %q", part, got)
		}
	}
	equal(t, "the second time", b.take(deliverIdle), "")
	after := b.task()
	equal(t, "after the delivery", append(b.fates(), after.State), []string{"delivered", "left"})
	equal(t, "open question", after.Agent.Question, 0)
	// an agent that then stops in silence needs the user again
	b.event(prompted)
	b.event(`{"hook_event_name": "Stop", "session_id": "c1"}`)
	equal(t, "state", b.task().State, "needs")
}

func TestReceiversAtTheSameMomentDeliverOnce(t *testing.T) {
	b := newWriter(t)
	b.say("k", "go on")
	st := b.store(migrations())
	var all sync.WaitGroup
	got := make([]string, 6)
	for i := range got {
		all.Go(func() {
			var err error
			if got[i], err = st.takeMessages(t.Context(), os.Getenv("AGTERM_SESSION_ID"), pane, "", deliverIdle); err != nil {
				t.Error(err)
			}
		})
	}
	all.Wait()
	equal(t, "deliveries", len(slices.DeleteFunc(got, func(s string) bool { return s == "" })), 1)
}

func TestAStaleTextComesBack(t *testing.T) {
	const cleared, wentOn, newer = "returned the conversation was cleared", "returned the agent went on without this answer",
		"returned the agent asked something new in the meantime"
	for name, c := range map[string]struct {
		change        func(b *agentBox)
		answer, other string
	}{
		"nothing": {func(*agentBox) {}, "delivered", "delivered"},
		"compact": {func(b *agentBox) { b.event(began("compact", "c1")) }, "delivered", "delivered"},
		"stage":   {func(b *agentBox) { b.mustReport("x", "stage", "planning") }, wentOn, "delivered"},
		"plan":    {func(b *agentBox) { b.mustReport("x", "plan", "1") }, wentOn, "delivered"},
		"finish":  {func(b *agentBox) { b.mustReport("x", "finish") }, wentOn, "delivered"},
		"need":    {func(b *agentBox) { b.mustReport("Sure?", "need") }, newer, newer},
		"clear":   {func(b *agentBox) { b.event(began("clear", "c2")) }, cleared, cleared},
		"clear and report": {func(b *agentBox) {
			b.event(began("clear", "c2"))
			b.converse("c2")
			b.mustReport("x", "stage", "planning")
		}, cleared, cleared},
		"gone": {func(b *agentBox) {
			b.sql("UPDATE starts SET born = born - 60")
			b.wait("the end", func() bool { return b.task().Agent.Ending != nil })
		}, "returned the agent is gone", "returned the agent is gone"},
	} {
		for _, agent := range []string{claude, codex} {
			t.Run(name+" "+agent, func(t *testing.T) {
				b := newWriterOf(t, agent)
				b.mustReport("Go?", "need")
				b.say("a", "yes")
				b.send(object{"task": 1, "key": "b", "text": "and tidy up", "question": b.task().Agent.Asked})
				c.change(b)
				if agent == claude {
					b.take(deliverIdle)
				} else {
					// a ring for texts that all came back costs no turn
					_, out, _ := b.report(rang, "deliver", deliverWorking)
					equal(t, "blocked", strings.HasPrefix(out, `{"decision":"block"`), c.other != "delivered")
				}
				equal(t, name, b.fates(), []string{c.answer, c.other})
			})
		}
	}
}

// rang is the event of a ring that reaches Codex.
const rang = `{"hook_event_name": "UserPromptSubmit", "session_id": "c1", "turn_id": "t", "prompt": "[task list ring] The user wrote"}`

func TestARingBringsTheTextToCodex(t *testing.T) {
	b := newWriterOf(t, codex)
	b.mustReport("Which color?\n- red", "need")
	b.event(stop)
	b.calls("")
	b.say("k", nasty)
	equal(t, "the ring", b.rung(), []string{"queue|--thread|c1|--message|" + ring})
	equal(t, "agterm's mailbox", strings.Contains(b.read(filepath.Join(b.dir, "calls.log")), "msg send"), false)

	var got struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	_, out, _ := b.report(rang, "deliver", deliverWorking)
	b.ok(json.Unmarshal([]byte(out), &got))
	equal(t, "event", got.HookSpecificOutput.HookEventName, "UserPromptSubmit")
	text := got.HookSpecificOutput.AdditionalContext
	if !strings.Contains(text, "your question: Which color?\n\n"+nasty) || !strings.HasSuffix(text, reminder(codex)) ||
		length(text) > maxDelivery {
		t.Errorf("got %q", text)
	}
	equal(t, "state and fate", append(b.fates(), b.task().State), []string{"delivered", "left"})

	// a second ring for the same text changes nothing, not even the mark of a turn that ended in silence
	b.event(stop)
	for range 2 {
		_, out, _ = b.report(rang, "deliver", deliverWorking)
		equal(t, "blocked", strings.HasPrefix(out, `{"decision":"block"`), true)
		after := b.task()
		equal(t, "the mark", []string{after.State, after.Agent.Ending.Kind}, []string{"needs", endSilent})
	}
	// a prompt of the user begins a turn, and brings what waits along
	b.say("k2", "and blue")
	_, out, _ = b.report(`{"hook_event_name": "UserPromptSubmit", "session_id": "c1", "prompt": "go on"}`, "deliver", deliverWorking)
	equal(t, "with the user's prompt", strings.Contains(out, "and blue"), true)
	equal(t, "ending", b.task().Agent.Ending, nil)
	_, out, _ = b.report(`{"hook_event_name": "UserPromptSubmit", "session_id": "c1", "prompt": "go on"}`, "deliver", deliverWorking)
	equal(t, "nothing left", out, "")

	// without the store, the ring still costs no turn
	b.ok(os.Rename(b.db, b.db+".away"))
	code, out, _ := b.report(rang, "deliver", deliverWorking)
	equal(t, "without the store", []any{code, strings.HasPrefix(out, `{"decision":"block"`)}, []any{0, true})
}

func TestAWorkingCodexGetsTheTextOnce(t *testing.T) {
	b := newWriterOf(t, codex)
	b.say("k", "paint it blue")
	inputs := []string{rang, `{"hook_event_name": "PostToolUse", "session_id": "c1", "tool_name": "Bash", "tool_input": {"command": "ls"}}`}
	got := make([]string, 6)
	var all sync.WaitGroup
	for i := range got {
		hook := b.process("deliver", deliverWorking)
		hook.Stdin = strings.NewReader(inputs[i%len(inputs)])
		all.Go(func() {
			out, err := hook.Output()
			if err != nil {
				t.Error(err)
			}
			got[i] = string(out)
		})
	}
	all.Wait()
	equal(t, "deliveries", strings.Count(strings.Join(got, ""), "paint it blue"), 1)
}

func TestATextForCodexWaitsWhenTheRingIsLost(t *testing.T) {
	for name, event := range map[string]string{"interrupted": interrupt, "error": failure} {
		b := newWriterOf(t, codex)
		b.ok(os.Remove(filepath.Join(b.dir, "bin", codex)))
		b.event(event)
		b.post(b.info, "/api/message", object{"task": 1, "key": "k", "text": "go on"})
		equal(t, name, b.fates(), []string{"waiting"})
	}
	// after a clear, the page says that the agent forgot the task, and the text is not lost
	b := newWriterOf(t, codex)
	b.say("k", "go on")
	b.event(began("clear", "c2"))
	equal(t, "after a clear", b.fates(), []string{"returned the conversation was cleared"})
}

func TestHowATurnOfCodexEnds(t *testing.T) {
	b := newWriterOf(t, codex)
	for _, c := range []struct{ event, state, kind string }{
		{`{"hook_event_name": "Stop", "session_id": "c1", "turn_id": "t", "last_assistant_message": "x"}`, "needs", endSilent},
		{`{"hook_event_name": "Interrupt", "session_id": "c1", "turn_id": "t"}`, "needs", endInterrupted},
		{began("clear", "c2"), "needs", endCleared},
		{began("resume", "c1"), "left", ""},
		{`{"hook_event_name": "SubagentStop", "session_id": "c1", "agent_id": "a1"}`, "left", ""},
	} {
		b.sql("UPDATE starts SET ending = '', marked = 0", "UPDATE tasks SET state = 'left'")
		b.event(c.event)
		got, kind := b.task(), ""
		if got.Agent.Ending != nil {
			kind = got.Agent.Ending.Kind
		}
		equal(t, c.event, []string{got.State, kind}, []string{c.state, c.kind})
	}
	b.sql("UPDATE starts SET born = born - 60")
	b.wait("the end", func() bool { got := b.task(); return got.State == "needs" && got.Agent.Ending.Kind == endGone })
}

func TestANewerStartSendsTextsBack(t *testing.T) {
	b := newWriter(t)
	b.say("k", "go on")
	b.windows(window("w1", plain("s1")))
	b.sql("UPDATE starts SET pid = 0")
	b.begin()
	equal(t, "fate", b.fates(), []string{"returned a newer session took the task over"})
	// the new one has not said yet that it can take texts
	equal(t, "reachable", b.task().Agent.Reachable, false)
}

func TestAnAnswerToAnOldPageComesBackAtOnce(t *testing.T) {
	b := newWriter(t)
	b.mustReport("Go?", "need")
	old := b.task().Agent.Question
	b.mustReport("Really go?", "need")
	b.post(b.info, "/api/message", object{"task": 1, "key": "k", "text": "yes", "question": old, "answer": true})
	equal(t, "fate", b.fates(), []string{"returned the agent asked something new in the meantime"})

	// sent again, it answers what the page shows now
	b.send(object{"task": 1, "key": "k2", "text": "yes", "question": b.task().Agent.Question, "answer": true, "message": 1})
	equal(t, "fate", b.fates(), []string{"waiting"})
}

func TestAClearedConversationNeedsTheUser(t *testing.T) {
	b := newWriter(t)
	b.mustReport("Go?", "need")
	b.event(began("clear", "c2"))
	got := b.task()
	equal(t, "ending", []string{got.State, got.Agent.Ending.Kind}, []string{"needs", endCleared})
	if got.Agent.Reachable || got.Agent.Question != 0 {
		t.Errorf("got %s", toJSON(t, got.Agent))
	}
	// what happens there says nothing about the task
	b.event(`{"hook_event_name": "UserPromptSubmit", "session_id": "c2"}`)
	b.event(`{"hook_event_name": "Stop", "session_id": "c2"}`)
	equal(t, "ending", b.task().Agent.Ending.Kind, endCleared)

	// back in the old conversation, its question is open again
	b.event(began("resume", "c1"))
	got = b.task()
	if got.State != "needs" || got.Agent.Ending != nil || got.Agent.Question == 0 || !got.Agent.Reachable {
		t.Errorf("got %s", toJSON(t, got))
	}
}

func TestOnlyALaterTextWakesAStoppedAgent(t *testing.T) {
	for _, event := range []string{interrupt, failure} {
		b := newWriter(t)
		// an open question must not hide the stop
		b.mustReport("Go?", "need")
		b.say("a", "before")
		equal(t, "in a turn", b.take(deliverStopped), "")
		b.event(event)
		equal(t, "a text from before", b.take(deliverStopped), "")
		b.send(object{"task": 1, "key": "b", "text": "after", "question": b.task().Agent.Asked})
		got := b.take(deliverStopped)
		if !strings.Contains(got, "after") || strings.Contains(got, "before") {
			t.Errorf("got %q", got)
		}
		equal(t, "the next turn", strings.Contains(b.take(deliverWorking), "before"), true)
	}
}

func TestAWorkingAgentGetsTheTextAsJSON(t *testing.T) {
	b := newWriter(t)
	b.say("k", nasty)
	_, out, _ := b.report(`{"hook_event_name": "PostToolBatch", "session_id": "c1", "agent_id": "a1"}`, "deliver", deliverWorking)
	equal(t, "for a subagent", out, "")
	var got struct {
		HookSpecificOutput struct{ HookEventName, AdditionalContext string }
	}
	b.ok(json.Unmarshal([]byte(b.take(deliverWorking)), &got))
	equal(t, "event", got.HookSpecificOutput.HookEventName, "PostToolBatch")
	if !strings.HasSuffix(got.HookSpecificOutput.AdditionalContext, "\n\n"+nasty+"\n\n"+reminder(claude)) {
		t.Errorf("got %q", got.HookSpecificOutput.AdditionalContext)
	}
	equal(t, "nothing left", b.take(deliverWorking), "")
}

func TestLongTextsGoOutInOrder(t *testing.T) {
	b := newWriter(t)
	b.refuse("/api/message", object{"task": 1, "key": "x", "text": strings.Repeat("😀", maxMessage/2+1)}, "the most is 8000")
	for i := range 3 {
		b.say(fmt.Sprint(i), strings.Repeat(fmt.Sprint(i), maxMessage/2))
	}
	first, second := b.take(deliverIdle), b.take(deliverIdle)
	if length(first) > maxDelivery || !strings.Contains(first, "00") || !strings.Contains(first, "11") || !strings.Contains(second, "22") {
		t.Errorf("got %d and %d characters", length(first), length(second))
	}
}

func TestATextThatCameBackCanBePutAway(t *testing.T) {
	b := newWriter(t)
	for _, key := range []string{"a", "b"} {
		b.say(key, "text "+key)
	}
	b.mustReport("Go?", "need")
	b.post(b.info, "/api/draft", object{"name": "note:1", "text": "half"})
	for range 2 {
		b.post(b.info, "/api/put-away", object{"message": 1, "as": messageNoted})
		b.post(b.info, "/api/put-away", object{"message": 2, "as": messageDropped})
	}
	got := b.tasks(b.info)
	equal(t, "texts and notes", []int{len(got.Tasks[0].Messages), len(got.Tasks[0].Notes)}, []int{0, 1})
	equal(t, "note", got.Tasks[0].Notes[0].Text, "text a")
	equal(t, "the half-written note", got.Drafts["note:1"], "half")
	status, _ := b.request(b.info, http.MethodPost, "/api/put-away", `{"message": 1, "as": "delivered"}`, nil)
	equal(t, "a wrong way", status, http.StatusBadRequest)
}

func TestATextSurvivesTheServerAndAMissingAgterm(t *testing.T) {
	b := newWriter(t)
	b.ok(os.Remove(filepath.Join(b.dir, "bin", "agtermctl")))
	b.post(b.info, "/api/draft", object{"name": "reply:1", "text": "go on"})
	b.post(b.info, "/api/message", object{"task": 1, "key": "a", "text": "a click"})
	equal(t, "the draft after a click", b.tasks(b.info).Drafts["reply:1"], "go on")
	b.post(b.info, "/api/message", object{"task": 1, "key": "k", "text": "go on", "typed": true})
	b.post(b.info, "/api/stop", nil)
	b.wantFree(b.hub.lockWait)
	b.info, _ = b.start()
	equal(t, "drafts", len(b.tasks(b.info).Drafts), 0)
	equal(t, "fates", b.fates(), []string{"waiting", "waiting"})
	equal(t, "delivered", strings.Contains(b.take(deliverIdle), "go on"), true)
}

func TestASessionOfAnOlderPluginTakesNoTexts(t *testing.T) {
	b := newAgent(t)
	b.refuse("/api/message", object{"task": 1, "key": "k", "text": "x"}, "no session yet")
	b.begin()
	// it sends no beginning, only its turns
	b.event(`{"hook_event_name": "UserPromptSubmit", "session_id": "c1"}`)
	b.mustReport("Go?", "need")
	got := b.task().Agent
	if got.Reachable || got.Question == 0 {
		t.Errorf("got %s", toJSON(t, got))
	}
	b.say("k", "yes")
	equal(t, "fate", strings.HasPrefix(b.fates()[0], "returned this session can't"), true)
	if code, out, _ := b.run("deliver", "now"); code != 1 || out != "" {
		t.Errorf("a wrong form: %d %q", code, out)
	}
}

func TestTheReportOfANestedRunKeepsTheConversation(t *testing.T) {
	b := newWriter(t)
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "sdk-cli")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "nested")
	b.mustReport("x", "stage", "planning")
	equal(t, "reachable", b.task().Agent.Reachable, true)
}

func TestAnOpenQuestionOfVersion3StaysOpen(t *testing.T) {
	b := newSandbox(t)
	b.addOld(3)
	b.sql("UPDATE tasks SET state = 'needs'",
		"INSERT INTO starts (task, agent, session, pane, created, used) VALUES (1, 'claude', 's', 'p', 1, 2)",
		`INSERT INTO reports (task, start, kind, stage, text, answers, recommended, created) VALUES (1, 1, 'need', '', 'Go?', '[]', -1, 3)`)
	st := b.store(migrations())
	equal(t, "question", b.snapshot(st).Tasks[0].Agent.Question, 1)
	_, err := st.addReport(t.Context(), "s", "p", speaker{claude, "c1"}, &report{Kind: kindFinish, Text: "After"})
	b.ok(err)
	got := b.snapshot(st).Tasks[0]
	equal(t, "state", got.State, "done")
	equal(t, "question", got.Agent.Question, 0)
}
