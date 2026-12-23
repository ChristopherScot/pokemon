# pokedex-web
#
# Put local targets in Makefile.local.

SHELL := /bin/bash
.DEFAULT_GOAL := help

PORT ?= 3000
export PORT

.PHONY: help
help:
	@echo "pokedex-web"
	@echo
	@echo "  make deps       build the linked API client and install dependencies"
	@echo "  make build      build the production bundle"
	@echo "  make test       typecheck and tests (what CI runs)"
	@echo "  make run        start it on :$(PORT)"
	@echo "  make regen      run homelabctl regen (skips this service with spec disabled)"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

.PHONY: deps
deps: client node_modules
# Even under make -j, finish building the client before npm install.
node_modules: package.json | client
	npm install
	@touch node_modules

# The local client package points to dist/. Build it even when CI has
# already installed this service's node_modules. Use the client's lockfile
# and stop on the first failure so a later build can't mask it.
.PHONY: client
client:
	@for c in ./clients/ts ../*/clients/ts; do \
	  [ -f "$$c/package.json" ] || continue; \
	  ( cd "$$c" && npm ci --no-audit --no-fund && npm run build ) || exit 1; \
	done

.PHONY: build
build: deps
	npm run build

.PHONY: test
test: deps
	npm run typecheck --if-present
	npm test

.PHONY: run
run: deps
	npm start

# Mirror the files the Dockerfile copies into the image (server.js and assets/).
# Run in a temporary directory to catch reads from the source tree.
# Bash handles signals during wait. Run Node in the background so the
# trap can stop it before the EXIT trap removes the directory.
.PHONY: run-dist
run-dist: build
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
	cp dist/server.js "$$tmp/" && cp -R dist/assets "$$tmp/assets" && \
	cd "$$tmp" && { PORT=$(PORT) node server.js & server=$$!; \
	trap 'kill $$server 2>/dev/null; wait $$server' INT TERM HUP; \
	wait $$server; }

.PHONY: regen
regen:
	@command -v homelabctl >/dev/null || { \
		echo "homelabctl not found - https://github.com/ChristopherScot/homelabctl"; exit 1; }
	@homelabctl regen

.PHONY: clean
clean:
	rm -rf dist

-include Makefile.local
