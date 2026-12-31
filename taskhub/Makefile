.PHONY: install update test try

# a test build with a store, a server and a row of its own, outside the repo because tasks are private
TRY := $(or $(XDG_STATE_HOME),$(HOME)/.local/state)/claude-dlc/tasks-try

# build this checkout and install it
install:
	go install .

# install the newest release; this checkout stays as it is
update:
	go install github.com/parMaster/claude-dlc/taskhub@latest

test:
	go test ./...
	golangci-lint run ./...

# build this checkout and open it beside the real TaskHub; delete the folder to start over
# The claude beside it loads this checkout's plugin, whose hook approves the report commands.
try:
	mkdir -p "$(TRY)/bin" "$(TRY)/data"
	chmod 700 "$(TRY)" "$(TRY)/data"
	go build -o "$(TRY)/bin/taskhub" .
	@claude=$$(PATH=$$(printf '%s' "$$PATH" | tr ':' '\n' | grep -vxF "$(TRY)/bin" | paste -sd: -) command -v claude) || \
		{ echo "claude is not on the PATH" >&2; exit 1; }; \
		printf '#!/bin/sh\nexec "%s" --plugin-dir "%s" "$$@"\n' "$$claude" "$(abspath ../plugins/agterm)" > "$(TRY)/bin/claude"
	chmod 755 "$(TRY)/bin/claude"
	TASKHUB_DATA="$(TRY)/data" "$(TRY)/bin/taskhub" open
