# pokedex-tui
#
# Copied from homelabctl's go-tui template and kept by hand since. A fix
# to the template reaches it only if someone copies the fix across:
# `homelabctl init --overwrite Makefile` would replace the whole file
# with the template's and lose what differs here. The API client it
# uses is generated in ../pokedex; regenerate it with `make regen` from
# the repository root.

SHELL := /bin/bash
.DEFAULT_GOAL := help

.PHONY: help
help:
	@echo "pokedex-tui"
	@echo
	@echo "  make build      compile"
	@echo "  make test       vet and tests (what CI runs)"
	@echo "  make run        run it (make run ARGS='--help')"
	@echo "  make regen      tidy go.mod and go.sum"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

# `go build ./...` compiles every package and throws the binary away, so
# -o and the package are load-bearing.
.PHONY: build
build:
	go build -o pokedex-tui .

# -race matches CI.
.PHONY: test
test:
	go vet ./...
	go test -race ./...

.PHONY: run
run:
	go run . $(ARGS)

.PHONY: regen
regen:
	go mod tidy

.PHONY: clean
clean:
	go clean
	rm -f pokedex-tui

# Optional: a Makefile.local beside this file adds targets of your own;
# define help-local there to list them in `make help`.
-include Makefile.local
