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
node_modules: package.json | client
	npm install
	@touch node_modules

# npm links this package without compiling it. Build dist/ even if
# node_modules already exists.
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

# Mirror the Dockerfile COPY list outside the source tree. Background Node so
# Bash can handle signals during wait and stop the server before cleanup.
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
