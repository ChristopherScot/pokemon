# Run `make` for the list of targets. Service Makefiles own the build
# and test commands so CI and local runs use the same recipes.
# Use the full service name for `make test-pokedex` or
# `make build-pokedex-web`, and the short name for `make run-web`.

SHELL := /bin/bash
.DEFAULT_GOAL := help

SERVICES := $(notdir $(wildcard services/*))
GO_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/go.mod),$(s)))
NODE_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/package.json),$(s)))

# config.yaml marks the services that homelabctl manages. They span
# both Go and Node, so go.mod alone can't identify them.
MANAGED_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/config.yaml),$(s)))

# The CLI, TUI and mobile app need a separate tidy step to prune stale
# Go dependencies. Define this before make expands regen's prerequisites.
UNMANAGED_GO := $(filter-out $(MANAGED_SERVICES),$(GO_SERVICES))

# Match services/pokedex/compose.yaml. PGPORT changes the default
# connection string only. Compose still binds 127.0.0.1:15432.
PGPORT ?= 15432
DATABASE_URL ?= postgres://postgres:test@127.0.0.1:$(PGPORT)/pokedex?sslmode=disable
export DATABASE_URL

# To move all three servers off their usual ports, run
#   make run PORT_API=19000 PORT_WEB=19001 PORT_HTMX=19002
PORT_API  ?= 3000
PORT_WEB  ?= 3001
PORT_HTMX ?= 3002

# Point clients at the local API even when PORT_API changes.
POKEDEX_URL ?= http://127.0.0.1:$(PORT_API)
export POKEDEX_URL

# Wait for the same Postgres health check as the API's Makefile.local.
PG_UP := docker compose -f services/pokedex/compose.yaml up -d --wait

.PHONY: help
help:
	@echo "Pokédex API and five clients"
	@echo
	@echo "  make setup        check tools, install dependencies and seed Postgres"
	@echo "  make build        build every service"
	@echo "  make test         test all services (see README to protect your saved trainer)"
	@echo "  make run          start the API and both front ends"
	@echo "  make db           start Postgres"
	@echo "  make seed         load 100 Pokémon and their moves"
	@echo "  make regen        regenerate the API and clients and tidy the other Go modules"
	@echo "  make tidy         run go mod tidy in every Go module"
	@echo "  make clean        discard the local Postgres data and remove both web builds"
	@echo "  make quickstart-check   try make setup and make run in a fresh clone of HEAD"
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

# Each front end's deps target builds the client that npm links by
# path. Run them in sequence even under -j because `npm ci` clears
# the shared client's node_modules before each install.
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

# Make expands regen-% prerequisites when it reads the rule. Use an
# absolute path because the recipe changes directories before running
# homelabctl. To try a local build, run
#   make regen HOMELABCTL="$PWD/../homelabctl/homelabctl"
HOMELABCTL ?= $(or $(shell command -v homelabctl 2>/dev/null),$(CURDIR)/.bin/homelabctl)

# Only download a release if make needs the fallback path.
$(CURDIR)/.bin/homelabctl:
	@mkdir -p $(CURDIR)/.bin
	@echo "==> fetching homelabctl"
	@curl -fsSL https://github.com/ChristopherScot/homelabctl/releases/latest/download/homelabctl_$(shell uname -s | tr A-Z a-z)_$(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz \
		| tar -xz -C $(CURDIR)/.bin homelabctl

# Run after editing services/pokedex/openapi.yml. The API workflow
# regenerates the code and checks the diff against the commit.
# Also tidy the Go modules outside homelabctl's scope.
.PHONY: regen
regen: $(addprefix regen-,$(MANAGED_SERVICES)) $(addprefix tidy-,$(UNMANAGED_GO))
	@echo "regenerated: $(MANAGED_SERVICES)$(if $(UNMANAGED_GO), (tidied:$(UNMANAGED_GO)))"

# Both front ends set spec: false, so regen can run there without
# an openapi.yml.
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

# Keep toolchain details in each service. When homelabctl updates a
# Makefile template, review the changes and apply them to the
# affected service Makefile.
build-%:
	@echo "==> build $*"
	@$(MAKE) -C services/$* build

# --- test -------------------------------------------------------------

.PHONY: test
test: db $(addprefix test-,$(SERVICES))
	@echo "tested: $(SERVICES)"

# Pass the root database to the API tests. They drop and recreate
# tables inside a schema they create for each run.
test-%: db
	@echo "==> test $*"
	@cd services/$* && POKEDEX_TEST_DSN="$(DATABASE_URL)" $(MAKE) test

# --- run --------------------------------------------------------------

# Allow cookies over plain HTTP for local development.
LOCAL_FRONT_END_ENV := INSECURE_COOKIES=1

# Run `make deps` after pulling a client change. Starting both front
# ends with their own `make run` would rebuild the shared client twice
# in parallel. npm start uses the existing build.
.PHONY: run
run: db ports
	@echo "API :$(PORT_API) · react :$(PORT_WEB) · htmx :$(PORT_HTMX) — ctrl-c stops all three"
	@trap 'kill 0' EXIT INT TERM; \
	( cd services/pokedex && PORT=$(PORT_API) go run . ) & \
	sleep 6; \
	( cd services/pokedex-web  && PORT=$(PORT_WEB) $(LOCAL_FRONT_END_ENV) npm start ) & \
	( cd services/pokedex-htmx && PORT=$(PORT_HTMX) $(LOCAL_FRONT_END_ENV) npm start ) & \
	wait

# Keep the same ports when starting one server at a time. Each server
# defaults to 3000 when run from its own directory.
.PHONY: run-api run-web run-htmx
run-api: db
	cd services/pokedex && PORT=$(PORT_API) go run .

run-web:
	@PORT=$(PORT_WEB) $(LOCAL_FRONT_END_ENV) $(MAKE) -C services/pokedex-web run

run-htmx:
	@PORT=$(PORT_HTMX) $(LOCAL_FRONT_END_ENV) $(MAKE) -C services/pokedex-htmx run

# Use the suffix after pokedex- for run-tui, run-cli and run-mobile.
run-%:
	@$(MAKE) -C services/pokedex-$* run

# Report port conflicts before concurrent startup logs bury the error.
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

# Check setup and run against committed HEAD. CI skips this check.
# See the script for prerequisites and when to run it.
.PHONY: quickstart-check
quickstart-check:
	@scripts/quickstart-check.sh

# --- housekeeping -----------------------------------------------------

.PHONY: clean
clean:
	@docker compose -f services/pokedex/compose.yaml down -v 2>/dev/null || true
	@rm -rf $(foreach s,$(NODE_SERVICES),services/$(s)/dist)
	@echo "stopped postgres, removed dist/"

