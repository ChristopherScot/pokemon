SHELL := /bin/bash
.DEFAULT_GOAL := help

SERVICES := $(notdir $(wildcard services/*))
GO_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/go.mod),$(s)))
NODE_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/package.json),$(s)))

MANAGED_SERVICES := $(foreach s,$(SERVICES),$(if $(wildcard services/$(s)/config.yaml),$(s)))

UNMANAGED_GO := $(filter-out $(MANAGED_SERVICES),$(GO_SERVICES))

# PGPORT changes the DSN. Compose still binds 127.0.0.1:15432.
PGPORT ?= 15432
DATABASE_URL ?= postgres://postgres:test@127.0.0.1:$(PGPORT)/pokedex?sslmode=disable
export DATABASE_URL

PORT_API  ?= 3000
PORT_WEB  ?= 3001
PORT_HTMX ?= 3002

POKEDEX_URL ?= http://127.0.0.1:$(PORT_API)
export POKEDEX_URL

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

# Keep installs serial even under -j. Both front ends run npm ci in the shared
# client, which deletes its node_modules.
.PHONY: deps
deps:
	@for s in $(NODE_SERVICES); do $(MAKE) --no-print-directory deps-$$s || exit 1; done

deps-%:
	@echo "==> deps $*"
	@$(MAKE) --no-print-directory -C services/$* deps

.PHONY: db
db:
	@echo "==> postgres"
	@$(PG_UP)

.PHONY: seed
seed: db
	@echo "==> seeding"
	@cd services/pokedex && go run . seed

# Use an absolute path. The recipe changes into the service directory.
HOMELABCTL ?= $(or $(shell command -v homelabctl 2>/dev/null),$(CURDIR)/.bin/homelabctl)

$(CURDIR)/.bin/homelabctl:
	@mkdir -p $(CURDIR)/.bin
	@echo "==> fetching homelabctl"
	@curl -fsSL https://github.com/ChristopherScot/homelabctl/releases/latest/download/homelabctl_$(shell uname -s | tr A-Z a-z)_$(shell uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/').tar.gz \
		| tar -xz -C $(CURDIR)/.bin homelabctl

.PHONY: regen
regen: $(addprefix regen-,$(MANAGED_SERVICES)) $(addprefix tidy-,$(UNMANAGED_GO))
	@echo "regenerated: $(MANAGED_SERVICES)$(if $(UNMANAGED_GO), (tidied:$(UNMANAGED_GO)))"

regen-%: $(HOMELABCTL)
	@echo "==> regen $*"
	@cd services/$* && $(HOMELABCTL) regen

.PHONY: tidy
tidy: $(addprefix tidy-,$(GO_SERVICES))
	@echo "tidied: $(GO_SERVICES)"

tidy-%:
	@echo "==> tidy $*"
	@cd services/$* && go mod tidy

.PHONY: build
build: $(addprefix build-,$(SERVICES))
	@echo "built: $(SERVICES)"

build-%:
	@echo "==> build $*"
	@$(MAKE) -C services/$* build

.PHONY: test
test: db $(addprefix test-,$(SERVICES))
	@echo "tested: $(SERVICES)"

test-%: db
	@echo "==> test $*"
	@cd services/$* && POKEDEX_TEST_DSN="$(DATABASE_URL)" $(MAKE) test

LOCAL_FRONT_END_ENV := INSECURE_COOKIES=1

# Run make deps after a client change. Starting both apps with their own make
# run would rebuild the shared client twice in parallel.
.PHONY: run
run: db ports
	@echo "API :$(PORT_API) · react :$(PORT_WEB) · htmx :$(PORT_HTMX) — ctrl-c stops all three"
	@trap 'kill 0' EXIT INT TERM; \
	( cd services/pokedex && PORT=$(PORT_API) go run . ) & \
	sleep 6; \
	( cd services/pokedex-web  && PORT=$(PORT_WEB) $(LOCAL_FRONT_END_ENV) npm start ) & \
	( cd services/pokedex-htmx && PORT=$(PORT_HTMX) $(LOCAL_FRONT_END_ENV) npm start ) & \
	wait

.PHONY: run-api run-web run-htmx
run-api: db
	cd services/pokedex && PORT=$(PORT_API) go run .

run-web:
	@PORT=$(PORT_WEB) $(LOCAL_FRONT_END_ENV) $(MAKE) -C services/pokedex-web run

run-htmx:
	@PORT=$(PORT_HTMX) $(LOCAL_FRONT_END_ENV) $(MAKE) -C services/pokedex-htmx run

run-%:
	@$(MAKE) -C services/pokedex-$* run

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

.PHONY: quickstart-check
quickstart-check:
	@scripts/quickstart-check.sh

.PHONY: clean
clean:
	@docker compose -f services/pokedex/compose.yaml down -v 2>/dev/null || true
	@rm -rf $(foreach s,$(NODE_SERVICES),services/$(s)/dist)
	@echo "stopped postgres, removed dist/"

