# pokedex-cli
#
# Copied from homelabctl's go-cli template and kept by hand: homelabctl does
# not manage this service (it has no config.yaml), so nothing regenerates
# this file and a fix to the template does not reach it. The API client
# it uses is generated in ../pokedex; regenerate it with `make regen`
# from the repository root.

SHELL := /bin/bash
.DEFAULT_GOAL := help

.PHONY: help
help:
	@echo "pokedex-cli"
	@echo
	@echo "  make build      compile"
	@echo "  make test       vet and tests (what CI runs)"
	@echo "  make run        run it (make run ARGS='--help')"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

# `go build ./...` compiles every package and throws the binary away, so
# -o and the package are load-bearing.
.PHONY: build
build:
	go build -o pokedex-cli .

# -race matches CI.
.PHONY: test
test:
	go vet ./...
	go test -race ./...

.PHONY: run
run:
	go run . $(ARGS)

.PHONY: clean
clean:
	go clean
	rm -f pokedex-cli

# Optional: a Makefile.local beside this file adds targets of your own;
# define help-local there to list them in `make help`.
-include Makefile.local
