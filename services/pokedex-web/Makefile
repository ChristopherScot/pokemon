# pokedex-web
#
# Include Makefile.local for service-specific setup; it survives regenerate.

SHELL := /bin/bash
.DEFAULT_GOAL := help

PORT ?= 3000
export PORT

.PHONY: help
help:
	@echo "pokedex-web"
	@echo
	@echo "  make deps       install dependencies"
	@echo "  make build      the production bundle"
	@echo "  make test       typecheck and tests (what CI runs)"
	@echo "  make run        start it on :$(PORT)"
	@echo "  make regen      regenerate code derived from the spec"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

.PHONY: deps
deps: client node_modules
# Order-only: under `make -j` an unordered prerequisite list lets the
# service install while the client is mid-build, resolving `main` into
# a half-written dist/.
node_modules: package.json | client
	npm install
	@touch node_modules

# A generated client ships TypeScript and compiles to dist/, which npm
# resolves `main` into. A `file:` dependency's devDependencies are not
# installed by the consumer, so its own prepare/prepack never runs -
# nothing builds it and tsc reports the package as missing entirely.
#
# A prerequisite of deps rather than of node_modules, because CI runs
# `npm ci` itself before `make test`. node_modules then already exists,
# that target is satisfied, and anything hanging off it never runs.
#
# Both layouts: clients/ts beside the service in a single-service repo,
# and a sibling service's in a monorepo. A service that consumes no
# client matches neither and does nothing. The glob stays literal and
# the -f guard rejects it, which holds because SHELL is bash above.
#
# `|| exit 1` because a for loop exits with the LAST iteration's
# status: without it a client that fails to build in a monorepo with
# two of them is silently skipped, and surfaces later as the same
# confusing tsc error this target exists to prevent.
#
# npm ci, matching the Dockerfile: the client ships a committed
# package-lock.json, and npm install is free to rewrite it.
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

# What the image runs, laid out the way the Dockerfile's COPY lines lay
# it out: server.js, and the browser bundle beside it in assets/. Nothing
# else from the repo is there, so a file the server reads at runtime that
# the lines below do not copy fails here. They mirror the Dockerfile's
# COPY lines but do not check them: change the two together.
#
# The directory is removed when the server exits or is stopped. `kill`
# on make's PID reaches this shell but not the server, so the server
# runs in the background, and on INT, TERM or HUP the shell stops it
# with TERM and waits: bash runs a trap during `wait`, not while a
# foreground command runs. The EXIT trap then removes the directory.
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
