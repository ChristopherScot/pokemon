# pokedex-cli
#
# We maintain this copy of homelabctl's go-cli template by hand.
# Review the diff if you use `homelabctl init` with `--overwrite Makefile`.
# Here `make regen` runs go mod tidy. Run it at the repository root to
# regenerate the shared API client in ../pokedex.

SHELL := /bin/bash
.DEFAULT_GOAL := help

.PHONY: help
help:
	@echo "pokedex-cli"
	@echo
	@echo "  make build      compile"
	@echo "  make test       run vet and race tests (see README to protect your saved trainer)"
	@echo "  make run        run it (make run ARGS='--help')"
	@echo "  make regen      tidy go.mod and go.sum"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

# Build the main package with -o so make clean knows which file to remove.
.PHONY: build
build:
	go build -o pokedex-cli .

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
	rm -f pokedex-cli

# Put local targets in Makefile.local. Define help-local to list them in make help.
-include Makefile.local
