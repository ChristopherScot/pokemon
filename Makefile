# One way to build, test and run every service, whatever it is written
# in and wherever it runs.
#
#   make            what you can do
#   make setup      check your tools, install deps, start postgres
#   make build      build everything
#   make test       test everything
#   make run        the API and both front ends, together
#
# Each target works on one service too: `make test-pokedex`,
# `make run-web`. `make test-<service>` runs that service's own
# `make test`, which is what CI runs, so "it passes locally" means
# something.
#
# Go services and node services need different commands; this knows
# which is which by looking for go.mod or package.json, so adding a
# service does not mean editing this file.

SHELL := /bin/bash
.DEFAULT_GOAL := help

SERVICES := $(notdir $(wildcard services/*))
GO_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/go.mod),$(s)))
NODE_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/package.json),$(s)))

# The services homelabctl manages, which is not the same as the Go ones:
# it scaffolds both node front ends, and the CLI, TUI and mobile client
# were written by hand and have no config.yaml. Keyed on that file
# rather than a list, so this does not need editing when one gains or
# loses it.
MANAGED_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/config.yaml),$(s)))

# The Go services homelabctl does NOT manage: the CLI, TUI and mobile
# client were written by hand and have no config.yaml, so regen skips
# them. They are still modules, and nothing else runs tidy for them -
# an untidied go.mod is how a dependency someone deleted stays in
# go.sum. Defined here rather than beside the rules that use it,
# because a rule's prerequisites expand when the Makefile is read.
UNMANAGED_GO := $(filter-out $(MANAGED_SERVICES),$(GO_SERVICES))

# Where postgres is: services/pokedex/compose.yaml's, on 15432 so it
# cannot collide with a postgres you already run. Overridable, to use a
# different one.
PGPORT ?= 15432
DATABASE_URL ?= postgres://postgres:test@127.0.0.1:$(PGPORT)/pokedex?sslmode=disable
export DATABASE_URL

# Ports. Overridable in one place, because 3000 is a popular port and
# whatever else you run probably wants it too:
#   make run PORT_API=19000 PORT_WEB=19001 PORT_HTMX=19002
PORT_API  ?= 3000
PORT_WEB  ?= 3001
PORT_HTMX ?= 3002

# The API the front ends and the CLI talk to.
POKEDEX_URL ?= http://127.0.0.1:$(PORT_API)
export POKEDEX_URL

# The same compose file `make test` in services/pokedex starts on its
# own. Starting it twice is harmless: the second time finds it running.
PG_UP := docker compose -f services/pokedex/compose.yaml up -d --wait

.PHONY: help
help:
	@echo "pokemon — one repo, six services"
	@echo
	@echo "  make setup        check tools, install deps, start postgres"
	@echo "  make build        build every service"
	@echo "  make test         test every service"
	@echo "  make run          API + both front ends together"
	@echo "  make db           just start postgres"
	@echo "  make seed         load the 100 pokemon"
	@echo "  make regen        homelabctl regen in each service it manages (what CI checks)"
	@echo "  make tidy         go mod tidy every Go service"
	@echo "  make clean        stop postgres, remove build output"
	@echo "  make quickstart-check   clone HEAD, check setup + run work (minutes)"
	@echo
	@echo "  per service:  make test-pokedex   make build-pokedex-htmx   make run-web"
	@echo
	@echo "services: $(SERVICES)"

# --- setup ------------------------------------------------------------

.PHONY: setup
setup: tools deps db seed
	@echo
	@echo "Ready. Now: make run"

.PHONY: tools
tools:
	@fail=0; \
	command -v go      >/dev/null || { echo "MISSING go      https://go.dev/dl/"; fail=1; }; \
	command -v node    >/dev/null || { echo "MISSING node    https://nodejs.org/"; fail=1; }; \
	command -v docker  >/dev/null || { echo "MISSING docker  https://docs.docker.com/get-started/get-docker/"; fail=1; }; \
	docker info >/dev/null 2>&1   || { echo "docker is installed but not running — start Docker Desktop"; fail=1; }; \
	[ $$fail = 0 ] || exit 1; \
	echo "go     $$(go version | cut -d' ' -f3)"; \
	echo "node   $$(node --version)"; \
	echo "docker $$(docker --version | cut -d' ' -f3 | tr -d ,)"

# Each service's own `make deps`, not `npm install`: the front ends
# depend on the generated API client by path, npm does not build it,
# and the service Makefile is what knows how to.
#
# One service at a time, even under -j: both front ends build the same
# client, and `npm ci` empties its node_modules before installing.
.PHONY: deps
deps:
	@for s in $(NODE_SERVICES); do $(MAKE) --no-print-directory deps-$$s || exit 1; done

deps-%:
	@echo "==> deps $*"
	@$(MAKE) --no-print-directory -C services/$* deps

# --- database ---------------------------------------------------------

.PHONY: db
db:
	@echo "==> postgres"
	@$(PG_UP)

.PHONY: seed
seed: db
	@echo "==> seeding"
	@cd services/pokedex && go run . seed

# --- generated code ---------------------------------------------------

# Where homelabctl is. Defined before the rules that use it, because a
# pattern rule's prerequisites are expanded when the Makefile is read.
#
# An absolute path: each recipe cds into the service directory first, so
# a relative one would resolve against services/<name>/ and miss.
# Override to test a local build:
#   make regen HOMELABCTL=$(CURDIR)/../homelabctl/homelabctl
HOMELABCTL ?= $(or $(shell command -v homelabctl 2>/dev/null),$(CURDIR)/.bin/homelabctl)

# Fetched on demand rather than assumed installed, the same binary CI
# downloads. Only fetched when HOMELABCTL points into .bin - an installed
# or overridden one is not a file make knows how to build.
$(CURDIR)/.bin/homelabctl:
	@mkdir -p $(CURDIR)/.bin
	@echo "==> fetching homelabctl"
	@curl -fsSL https://github.com/ChristopherScot/homelabctl/releases/latest/download/homelabctl_$(shell uname -s | tr A-Z a-z)_$(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz \
		| tar -xz -C $(CURDIR)/.bin homelabctl

# Run this after editing a service's openapi.yml.
#
# CI runs `homelabctl regen` and fails if the result differs from what is
# committed. Without this target that command lived only in the workflow,
# so the first thing to notice stale generated code was a red build on a
# branch - and the fix was a command you had to read the workflow to find.
#
# regen runs `homelabctl regen` in every service homelabctl manages -
# the same command CI runs, so the two cannot drift - and `go mod tidy`
# in the Go services it does not manage. What a service generates, and
# from what, is that service's to say: for the API and its database
# layer, see services/pokedex.
.PHONY: regen
regen: $(addprefix regen-,$(MANAGED_SERVICES)) $(addprefix tidy-,$(UNMANAGED_GO))
	@echo "regenerated: $(MANAGED_SERVICES)$(if $(UNMANAGED_GO), (tidied:$(UNMANAGED_GO)))"

# A service with no openapi.yml is not an error: regen says so and exits
# 0, because CI runs it across every service.
regen-%: $(HOMELABCTL)
	@echo "==> regen $*"
	@cd services/$* && $(HOMELABCTL) regen

.PHONY: tidy
tidy: $(addprefix tidy-,$(GO_SERVICES))
	@echo "tidied: $(GO_SERVICES)"

tidy-%:
	@echo "==> tidy $*"
	@cd services/$* && go mod tidy

# --- build ------------------------------------------------------------

.PHONY: build
build: $(addprefix build-,$(SERVICES))
	@echo "built: $(SERVICES)"

# Delegates. Each service has its own Makefile, generated by homelabctl
# from its runtime's template, so the commands live with the service
# rather than being restated here per toolchain.
build-%:
	@echo "==> build $*"
	@$(MAKE) -C services/$* build

# --- test -------------------------------------------------------------

.PHONY: test
test: db $(addprefix test-,$(SERVICES))
	@echo "tested: $(SERVICES)"

# POKEDEX_TEST_DSN is what makes the database tests RUN rather than
# skip, and a skip reads as a pass - so it is set here rather than left
# to whoever remembers.
#
# DATABASE_URL is emptied for the run, as it is in CI. Exported, it
# switches the server the tests build onto postgres, and those tests
# then pass or fail on whether the dev database happens to be seeded.
# Set on the sub-make's command line rather than unset in its
# environment, so it also overrides a DATABASE_URL given to this make.
test-%: db
	@echo "==> test $*"
	@cd services/$* && POKEDEX_TEST_DSN="$(DATABASE_URL)" $(MAKE) test DATABASE_URL=

# --- run --------------------------------------------------------------

# What a front end needs to run here rather than in the cluster. Here it
# is served over plain http, so its cookies must not be marked Secure.
LOCAL_FRONT_END_ENV := INSECURE_COOKIES=1

# The front ends start with npm, not through their own `make run`, which
# rebuilds the API client first. So after a pull that changes the
# client, run `make deps` before this - and do not swap these lines for
# `make run-web & make run-htmx`, which would build the one client
# twice at once.
.PHONY: run
run: db ports
	@echo "API :$(PORT_API) · react :$(PORT_WEB) · htmx :$(PORT_HTMX) — ctrl-c stops all three"
	@trap 'kill 0' EXIT INT TERM; \
	( cd services/pokedex && PORT=$(PORT_API) go run . ) & \
	sleep 6; \
	( cd services/pokedex-web  && PORT=$(PORT_WEB) $(LOCAL_FRONT_END_ENV) npm start ) & \
	( cd services/pokedex-htmx && PORT=$(PORT_HTMX) $(LOCAL_FRONT_END_ENV) npm start ) & \
	wait

# One piece at a time, on the same ports as `make run`, so the pieces
# find each other: run alone, every server defaults to 3000.
.PHONY: run-api run-web run-htmx
run-api: db
	cd services/pokedex && PORT=$(PORT_API) go run .

run-web:
	@PORT=$(PORT_WEB) $(LOCAL_FRONT_END_ENV) $(MAKE) -C services/pokedex-web run

run-htmx:
	@PORT=$(PORT_HTMX) $(LOCAL_FRONT_END_ENV) $(MAKE) -C services/pokedex-htmx run

# Any other service with a `run` target, by the name after pokedex-:
# run-tui, run-cli, run-mobile.
run-%:
	@$(MAKE) -C services/pokedex-$* run

# A port already in use fails deep inside one of three processes racing
# to start, and the error scrolls past. Say it up front instead.
.PHONY: ports
ports:
	@busy=""; \
	for p in $(PORT_API) $(PORT_WEB) $(PORT_HTMX); do \
		lsof -ti:$$p >/dev/null 2>&1 && busy="$$busy $$p"; \
	done; \
	if [ -n "$$busy" ]; then \
		echo "in use:$$busy"; \
		for p in $$busy; do \
			echo "  $$p  $$(lsof -ti:$$p | head -1 | xargs -I{} ps -o command= -p {} | cut -c1-60)"; \
		done; \
		echo "stop them, or pick others:"; \
		echo "  make run PORT_API=19000 PORT_WEB=19001 PORT_HTMX=19002"; \
		exit 1; \
	fi

# --- the quick start --------------------------------------------------

# Whether `make setup` then `make run` works from a fresh clone of this
# checkout's HEAD. The script says what it needs and when to run it;
# CI does not.
.PHONY: quickstart-check
quickstart-check:
	@scripts/quickstart-check.sh

# --- housekeeping -----------------------------------------------------

.PHONY: clean
clean:
	@docker compose -f services/pokedex/compose.yaml down -v 2>/dev/null || true
	@rm -rf $(foreach s,$(NODE_SERVICES),services/$(s)/dist)
	@echo "stopped postgres, removed dist/"

