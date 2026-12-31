package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const addForm = `Use: taskhub add "<folder>" <<'TASK', then the title in one line, then notes below it if any, then a line with TASK`

// add puts a task into the user's TaskHub, in the project of a folder. It never starts the task.
func (h *hub) add(ctx context.Context, args []string) error {
	wrong := func(why string) error { return userError(why + " " + addForm) }
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return wrong("Give one folder, and the text through standard input.")
	}
	text, why, err := readText(h.in)
	if err != nil {
		return err
	}
	if why != "" {
		return wrong(why)
	}
	folder := args[0]
	if !strings.HasPrefix(folder, "~/") {
		if folder, err = filepath.Abs(folder); err != nil {
			return err
		}
	}
	if folder, err = typedFolder(folder); err != nil {
		return err
	}
	st, err := openOwnStore(ctx)
	if errors.Is(err, errNoTask) {
		return userError("TaskHub is not set up yet. The user can do that with: taskhub setup")
	}
	if err != nil {
		return err
	}
	title, notes, _ := strings.Cut(text, "\n")
	id, project, err := st.addFromCommand(ctx, strings.TrimSpace(title), strings.Trim(notes, "\r\n"), folder)
	if err := errors.Join(err, st.db.Close()); err != nil {
		return err
	}
	h.say(fmt.Sprintf("Added task #%d to the project %s. It is not started.", id, project))
	return nil
}
