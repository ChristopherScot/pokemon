# Put service-specific targets in Makefile.local. The include at the end
# keeps them separate from the homelabctl template.

SHELL := /bin/bash
.DEFAULT_GOAL := help

PORT ?= 3000
export PORT

.PHONY: help
help:
	@echo "pokedex"
	@echo
	@echo "  make build      compile"
	@echo "  make test       vet and tests (what CI runs)"
	@echo "  make run        run it on :$(PORT)"
	@echo "  make regen      regenerate the API, clients and database package"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

# Build the command in this directory and keep the binary.
.PHONY: build
build:
	go build -o pokedex .

.PHONY: test
test:
	go vet ./...
	go test -race ./...

.PHONY: run
run:
	go run .

.PHONY: regen
regen:
	@command -v homelabctl >/dev/null || { \
		echo "homelabctl not found - https://github.com/ChristopherScot/homelabctl"; exit 1; }
	@homelabctl regen

.PHONY: clean
clean:
	go clean
	rm -f pokedex

-include Makefile.local
