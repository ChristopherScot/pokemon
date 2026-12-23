# Run make regen at the repository root to rebuild the API client. Here it
# only tidies this module.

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

-include Makefile.local
