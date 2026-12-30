.PHONY: install update test

# build this checkout and install it
install:
	go install .

# install the newest release; this checkout stays as it is
update:
	go install github.com/parMaster/claude-dlc/taskhub@latest

test:
	go test ./...
	golangci-lint run ./...
