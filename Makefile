# The commands AGENTS.md names.

GO ?= go
export GOWORK := off
export PROJECT_CONFIG IMAGE_PINS PROJECT_DIR

.PHONY: test build init

test:
	$(GO) test -count=1 ./...

build:
	$(GO) build -o /dev/null ./instance

init:
	@$(GO) run ./instance init
