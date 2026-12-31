package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	// Claude Code puts what a hook says into a file when it is longer than 10,000 characters.
	maxMessage  = 8000
	maxDelivery = 9500
	// This much of a question is repeated above its answer.
	maxQuoted = 300
	// Codex may have to start its shared server before it takes a ring.
	queueTimeout = 30 * time.Second

	// The first words of every text that the agent gets from TaskHub.
	messageLabel = "[TaskHub]"
	// The mailbox only rings. The plugin knows a ring by its first words; an older one shows it to the agent.
	// The words in brackets stay as they are, because the plugin updates separately and looks for exactly these.
	ringMark = "[task list ring]"
	ring     = ringMark + " The user wrote a text for this session in TaskHub. " +
		"If you can read this, the agterm plugin is too old to deliver it. Ask the user to update the plugin."

	errNoSession = userError("This task has no session yet.")
)

// The states of a text. One that was dropped or became a note is not shown any more.
const (
	messageWaiting   = "waiting"
	messageDelivered = "delivered"
	messageReturned  = "returned"
	messageDropped   = "dropped"
	messageNoted     = "noted"
)

// How a receiver asks for texts.
const (
	// The agent waits for its user.
	deliverIdle = "idle"
	// A turn was stopped by the user or by an error; only a later text may wake the agent.
	deliverStopped = "stopped"
	// A hook asks in the middle of a turn, with its JSON as input. For Codex it also asks when a prompt comes in.
	deliverWorking = "working"

	eventBegin  = "SessionStart"
	eventPrompt = "UserPromptSubmit"
)

// message is a text of the user for the agent of a task.
type message struct {
	Text  string `json:"text"`
	State string `json:"state"`
	// Reason says why a text came back
	Reason       string `json:"reason"`
	conversation string
	ID           int64 `json:"id"`
	// Question is the newest question that the user saw when they wrote this
	Question int64   `json:"question"`
	Created  float64 `json:"created"`
	start    int64
	// Answer says that this answers the question
	Answer bool `json:"answer"`
}

// draftedMessage is a text as the page sends it.
type draftedMessage struct {
	key, text      string
	task, question int64
	// resend is the text that came back and is sent again with this one
	resend int64
	answer bool
	// typed says that the text comes from the field, whose draft is then used up
	typed bool
}

// receiver is what decides whether a text may still go to the agent of a start, and where to ring for it.
type receiver struct {
	agent, session, pane string
	// known is the conversation that knows the task, and conversation the one that runs now
	known, conversation string
	// question is the open one, and asked the newest one
	question, asked int64
	newest, gone    bool
}

func receiverOf(ctx context.Context, tx *sql.Tx, start int64) (receiver, error) {
	var r receiver
	err := tx.QueryRowContext(ctx, `SELECT agent, session, pane, known, conversation, question, ending = 'gone',
		coalesce((SELECT max(id) FROM reports WHERE start = starts.id AND kind = 'need'), 0),
		id = (SELECT max(id) FROM starts newer WHERE newer.task = starts.task AND newer.session != '')
		FROM starts WHERE id = ?`, start).
		Scan(&r.agent, &r.session, &r.pane, &r.known, &r.conversation, &r.question, &r.gone, &r.asked, &r.newest)
	return r, err
}

// refuses returns why the text must not go to the agent any more, or "".
func (r *receiver) refuses(m *message) string {
	switch {
	case !r.newest:
		return "a newer session took the task over"
	case r.gone:
		return "the agent is gone"
	case r.known == "":
		return "this session can't take texts from TaskHub, so answer in the session"
	case r.known != r.conversation || r.known != m.conversation:
		return "the conversation was cleared"
	case r.asked > m.Question:
		return "the agent asked something new in the meantime"
	case m.Answer && r.question != m.Question:
		return "the agent went on without this answer"
	}
	return ""
}

// length counts like Claude Code and the page do.
func length(text string) int { return len(utf16.Encode([]rune(text))) }

// addMessage saves a text for the agent. It returns the receiver to ring for, or nil when there is nothing to ring for.
func (s *store) addMessage(ctx context.Context, d draftedMessage) (*receiver, error) {
	d.text = strings.TrimSpace(d.text)
	if d.key == "" || d.text == "" {
		return nil, badRequestError("the text or its key is missing")
	}
	if n := length(d.text); n > maxMessage {
		return nil, userError(fmt.Sprintf("The text has %d characters, and the most is %d.", n, maxMessage))
	}
	var found *receiver
	err := s.write(ctx, func(tx *sql.Tx) error {
		if err := needTask(ctx, tx, d.task); err != nil {
			return err
		}
		id, err := insertMessage(ctx, tx, d)
		if err != nil {
			return err
		}
		if d.typed {
			if err := forgetDraft(ctx, tx, fmt.Sprintf("reply:%d", d.task)); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE messages SET state = ? WHERE id = ? AND task = ? AND state = ?",
			messageDropped, d.resend, d.task, messageReturned)
		if err != nil {
			return err
		}
		waiting, err := settle(ctx, tx, d.task)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(waiting, func(m *message) bool { return m.ID == id })
		if i < 0 {
			return nil
		}
		to, err := receiverOf(ctx, tx, waiting[i].start)
		found = &to
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// insertMessage returns the number of the new text. A repeated key returns the text it made the first time.
func insertMessage(ctx context.Context, tx *sql.Tx, d draftedMessage) (int64, error) {
	var id, start int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM messages WHERE key = ?", d.key).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id), 0) FROM starts WHERE task = ? AND session != ''", d.task).Scan(&start)
	if err != nil {
		return 0, err
	}
	if start == 0 {
		return 0, errNoSession
	}
	if d.answer {
		var answers int
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM messages WHERE start = ? AND question = ? AND answer AND state IN (?, ?)",
			start, d.question, messageWaiting, messageDelivered).Scan(&answers)
		if err != nil {
			return 0, err
		}
		if answers > 0 {
			return 0, userError("This question has an answer already.")
		}
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO messages (key, task, start, conversation, question, answer, text, state, created)
		SELECT ?, ?, id, known, ?, ?, ?, ?, ? FROM starts WHERE id = ? RETURNING id`,
		d.key, d.task, d.question, d.answer, d.text, messageWaiting, now(), start).Scan(&id)
	return id, err
}

// addMessages gives each task the texts for its agents.
func addMessages(ctx context.Context, tx *sql.Tx, byID map[int64]*task) error {
	return each(ctx, tx, `SELECT id, task, text, state, reason, question, answer, created FROM messages
		WHERE state IN ('waiting', 'delivered', 'returned') ORDER BY id`, func(rows *sql.Rows) error {
		m := &message{}
		var owner int64
		if err := rows.Scan(&m.ID, &owner, &m.Text, &m.State, &m.Reason, &m.Question, &m.Answer, &m.Created); err != nil {
			return err
		}
		if t := byID[owner]; t != nil {
			t.Messages = append(t.Messages, m)
		}
		return nil
	})
}

// settle sends the texts of a task back that must not be delivered any more, and returns those that still wait.
func settle(ctx context.Context, tx *sql.Tx, taskID int64) ([]*message, error) {
	var all, waiting []*message
	query := fmt.Sprintf(`SELECT id, start, conversation, question, answer, text, created FROM messages
		WHERE task = %d AND state = '%s' ORDER BY id`, taskID, messageWaiting)
	err := each(ctx, tx, query, func(rows *sql.Rows) error {
		m := &message{}
		all = append(all, m)
		return rows.Scan(&m.ID, &m.start, &m.conversation, &m.Question, &m.Answer, &m.Text, &m.Created)
	})
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		to, err := receiverOf(ctx, tx, m.start)
		if err != nil {
			return nil, err
		}
		why := to.refuses(m)
		if why == "" {
			waiting = append(waiting, m)
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE messages SET state = ?, reason = ? WHERE id = ?", messageReturned, why, m.ID); err != nil {
			return nil, err
		}
	}
	return waiting, nil
}

// putAway takes a text that came back off the task, or makes a note of it.
func (s *store) putAway(ctx context.Context, id int64, as string) error {
	if as != messageDropped && as != messageNoted {
		return badRequestError("not a way to put a text away")
	}
	return s.write(ctx, func(tx *sql.Tx) error {
		var owner int64
		var text string
		err := tx.QueryRowContext(ctx, "UPDATE messages SET state = ? WHERE id = ? AND state = ? RETURNING task, text",
			as, id, messageReturned).Scan(&owner, &text)
		if errors.Is(err, sql.ErrNoRows) {
			// a second click, or the page is behind
			return nil
		}
		if err != nil || as == messageDropped {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO notes (key, task, text, created) VALUES (?, ?, ?, ?)",
			"message-"+token(codeBytes), owner, text, now())
		return err
	})
}

// forAgent is a text as the agent reads it.
func (m *message) forAgent(ctx context.Context, tx *sql.Tx, taskID int64) (string, error) {
	head := fmt.Sprintf("%s The user wrote this for you in TaskHub, about task #%d.", messageLabel, taskID)
	if m.Answer {
		var question string
		if err := tx.QueryRowContext(ctx, "SELECT text FROM reports WHERE id = ?", m.Question).Scan(&question); err != nil {
			return "", err
		}
		question = strings.Join(strings.Fields(question), " ")
		if letters := []rune(question); len(letters) > maxQuoted {
			question = string(letters[:maxQuoted]) + "…"
		}
		head += " It answers your question: " + question
	}
	return head + "\n\n" + m.Text, nil
}

// takeMessages hands out the texts that wait for the agent in that pane, and marks them as delivered.
// It is one transaction, so two receivers never get the same text.
func (s *store) takeMessages(ctx context.Context, session, pane, conversation, how string) (string, error) {
	var texts []string
	var last string
	err := s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		last = reminder(own.agent)
		if _, err := noteConversation(ctx, tx, own, conversation, false); err != nil {
			return err
		}
		var halted float64
		if err := tx.QueryRowContext(ctx, "SELECT halted FROM starts WHERE id = ?", own.id).Scan(&halted); err != nil {
			return err
		}
		waiting, err := settle(ctx, tx, own.task)
		if err != nil {
			return err
		}
		left := maxDelivery - length(last)
		for _, m := range waiting {
			if how == deliverStopped && (halted == 0 || m.Created <= halted) {
				continue
			}
			text, err := m.forAgent(ctx, tx, own.task)
			if err != nil {
				return err
			}
			// the rest follows at the next chance, in order
			if left -= length(text); left < 0 {
				break
			}
			if err := markDelivered(ctx, tx, own, m); err != nil {
				return err
			}
			texts = append(texts, text)
		}
		return nil
	})
	if err != nil || len(texts) == 0 {
		return "", err
	}
	// an agent whose conversation was compacted may have lost the form, and any other one asks for permission
	return strings.Join(texts, "\n\n") + "\n\n" + last, nil
}

func reminder(name string) string {
	text := messageLabel + " Report a stage when you go on. " + reportForm(kindStage) +
		". The commands need and finish take their text the same way."
	if name == codex {
		text += " Ask for escalated permissions at once for each of them."
	}
	return text
}

func markDelivered(ctx context.Context, tx *sql.Tx, own running, m *message) error {
	if _, err := tx.ExecContext(ctx, "UPDATE messages SET state = ? WHERE id = ?", messageDelivered, m.ID); err != nil {
		return err
	}
	if m.Answer {
		if _, err := tx.ExecContext(ctx, "UPDATE starts SET question = 0 WHERE id = ?", own.id); err != nil {
			return err
		}
	}
	if err := clearEnding(ctx, tx, own.id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE tasks SET state = 'left', changed = ? WHERE id = ?", now(), own.task)
	return err
}

// --- the conversation of an agent

// noteConversation keeps which conversation runs in the pane of a start, and returns whether it is the one that knows the task.
// Only an agent whose plugin says when a conversation begins can take texts, so the first one counts at a beginning only.
func noteConversation(ctx context.Context, tx *sql.Tx, own running, conversation string, begins bool) (bool, error) {
	var known, last, ended string
	var question int64
	err := tx.QueryRowContext(ctx, "SELECT known, conversation, question, ending FROM starts WHERE id = ?", own.id).
		Scan(&known, &last, &question, &ended)
	if err != nil {
		return false, err
	}
	// every plugin that lets Codex speak here can also deliver to it
	if known == "" && conversation != "" && (begins || own.agent == codex) {
		_, err := tx.ExecContext(ctx, "UPDATE starts SET known = ?, conversation = ? WHERE id = ?", conversation, conversation, own.id)
		if err == nil && ended == endUnstarted {
			err = forgetEnding(ctx, tx, own, stateLeft)
		}
		return true, err
	}
	if known == "" || conversation == "" || conversation == last {
		return known == last, nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE starts SET conversation = ? WHERE id = ?", conversation, own.id); err != nil {
		return false, err
	}
	if conversation == known {
		// the user went back to it, and its question is open again
		state := stateLeft
		if question != 0 {
			state = stateNeeds
		}
		return true, forgetEnding(ctx, tx, own, state)
	}
	if err := end(ctx, tx, own, endCleared, ""); err != nil {
		return false, err
	}
	_, err = settle(ctx, tx, own.task)
	return false, err
}

// beginConversation notes that a conversation began in that pane, or was cleared, resumed or compacted.
func (s *store) beginConversation(ctx context.Context, session, pane, conversation string) error {
	return s.write(ctx, func(tx *sql.Tx) error {
		own, err := inPane(ctx, tx, session, pane)
		if err != nil {
			return err
		}
		_, err = noteConversation(ctx, tx, own, conversation, true)
		return err
	})
}

// --- the receivers

// deliver prints the texts that wait for the agent of this session. Without one it prints nothing.
func (h *hub) deliver(ctx context.Context, args []string) error {
	if len(args) != 1 || !slices.Contains([]string{deliverIdle, deliverStopped, deliverWorking}, args[0]) {
		return userError("Use: taskhub deliver <idle|stopped|working>")
	}
	var e turnEvent
	if args[0] == deliverWorking {
		if err := json.NewDecoder(h.in).Decode(&e); err != nil {
			return err
		}
	}
	text, err := takeOwn(ctx, args[0], &e)
	switch {
	case text == "" && e.isRing():
		// The text went back to the user or was taken before. If something failed, it stays on its way.
		// The ring itself must not cost a turn in any case, and the plugin drops the output of a command that fails.
		return json.NewEncoder(h.out).Encode(object{"decision": "block", "reason": "TaskHub has nothing new for this session."})
	case err != nil || text == "":
		return err
	case args[0] != deliverWorking:
		h.say(text)
		return nil
	}
	return json.NewEncoder(h.out).Encode(object{"hookSpecificOutput": object{"hookEventName": e.Name, "additionalContext": text}})
}

// takeOwn hands out the texts that wait for the agent of the session that this runs in.
func takeOwn(ctx context.Context, how string, e *turnEvent) (string, error) {
	session, pane, err := ownPane()
	if err != nil {
		return "", err
	}
	st, err := openOwnStore(ctx)
	if err != nil {
		return "", err
	}
	var text string
	if how == deliverWorking {
		text, err = st.takeForHook(ctx, session, pane, e)
	} else {
		text, err = st.takeMessages(ctx, session, pane, "", how)
	}
	// texts that were taken are marked as delivered, so they must get out
	if closed := st.db.Close(); text == "" {
		err = errors.Join(err, closed)
	}
	return text, err
}

// isRing reports whether a prompt came from TaskHub and not from the user.
func (e *turnEvent) isRing() bool {
	return e.Name == eventPrompt && strings.HasPrefix(e.Prompt, ringMark)
}

// takeForHook notes what the event of a hook says, and hands out the texts that wait for the agent that called it.
func (s *store) takeForHook(ctx context.Context, session, pane string, e *turnEvent) (string, error) {
	if own, err := s.fromAgent(ctx, session, pane, e); err != nil || !own {
		return "", err
	}
	if e.aboutPrompts() {
		// a prompt that stays open by mistake is no reason to hold the texts back
		_ = s.notePrompts(ctx, session, pane, e) //nolint:errcheck // see above
	}
	// what a subagent is told never reaches the agent itself
	if e.Subagent != "" {
		return "", nil
	}
	// a ring that is blocked begins no turn, so it says nothing about how the last one ended
	if e.Name == eventPrompt && !e.isRing() {
		if err := s.beginTurn(ctx, session, pane, e.Conversation); err != nil {
			return "", err
		}
	}
	return s.takeMessages(ctx, session, pane, e.Conversation, deliverWorking)
}

// ring wakes a receiver. The text itself stays in the store, where the receiver finds it even without a ring.
func (s *server) ring(ctx context.Context, to *receiver) {
	if to.agent != codex {
		_, _ = agterm(ctx, "msg", "send", ring, "--to", to.session+":"+to.pane) //nolint:errcheck // see above
		return
	}
	ctx, cancel := context.WithTimeout(ctx, queueTimeout)
	defer cancel()
	call := "exec codex queue --thread " + shellWord(to.conversation) + " --message " + shellWord(ring)
	_ = loginShell(ctx, call).Run() //nolint:errcheck // see above
}

// writeTo saves a text for the agent and answers the page before it rings, because agterm may take a while.
func (s *server) writeTo(ctx context.Context, d draftedMessage) error {
	to, err := s.store.addMessage(ctx, d)
	if to != nil {
		go s.ring(ctx, to)
	}
	return err
}
