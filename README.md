# pokemon

Five clients share a Go API so you can compare how they handle the
same battle. The API owns the game rules and the database. The clients
display the Pokédex, collect each player's moves and show the result.

## 1. Set up your machine

For the API and both web apps, start Docker and check these tools.

| Tool | Check | Used for |
| --- | --- | --- |
| [Go](https://go.dev/dl/) 1.27+ | `go version` | API and native clients |
| [Node.js](https://nodejs.org/) 24+ with npm | `node --version` and `npm --version` | Both front ends enforce the Node version with `engine-strict` |
| [Docker](https://docs.docker.com/get-started/get-docker/) with Compose | `docker info` and `docker compose version` | Local Postgres 16 |
| [Git](https://git-scm.com/downloads) | `git --version` | Cloning the repository and checking generated files |

Use GNU Make and Bash. The root Makefile checks ports with `lsof`.
`make quickstart-check` also uses `curl`. On macOS with Homebrew, install
the tools below and open Docker Desktop.

```sh
brew install go node git
brew install --cask docker-desktop
```

You can run the game locally without cluster access.

## 2. Run the game

Start each example in the repository root. Use a shell with
`DATABASE_URL`, `PGPORT` and `POKEDEX_URL` unset for the local defaults.

```sh
make setup
make run
```

`make setup` checks the tools, installs the web dependencies and builds
the shared TypeScript client. It starts Postgres and seeds the database
with 100 Pokémon and their moves. `make run` starts the API on port 3000,
React on 3001 and HTMX on 3002.

Open <http://localhost:3001>, pick up to three Pokémon and click
**Ready to battle**. Enter a trainer name when prompted. The server
fills empty slots at random.

To play both sides, open <http://localhost:3001/battle> in a private
window so the two trainers have separate cookies. Register a second name,
click **join** next to the first trainer, pick a team and click
**Join battle**. The trainer who opened the battle moves first.

Check the API or try the terminal clients in another shell.

```sh
curl -fsS http://127.0.0.1:3000/pokemon/pikachu
make run-cli ARGS='show pikachu'
make run-cli ARGS='types'
make run-tui
```

The root targets set `POKEDEX_URL` to the local API by default. If you
run the CLI or TUI from its own directory, both default to the deployed
API. Use `export POKEDEX_URL=http://127.0.0.1:3000` for local lookups.
The terminal clients and the desktop build of the mobile app share a
saved trainer. Registering a new trainer with the CLI replaces that
identity.

Press Ctrl+C in the first terminal to stop the servers. Postgres stays
up. The [Compose file](services/pokedex/compose.yaml) binds Postgres to
`127.0.0.1:15432` and stores its data on tmpfs. Stopping the container
discards its data, including trainers and battles. `make clean` removes
the container and both web apps' `dist/` directories.

### Start one server at a time

After setup, run `make run-api` in one terminal and `make run-web` or
`make run-htmx` in another. These targets keep the ports from `make run`.

To run directly from the service directories, start the API first.

```sh
cd services/pokedex
docker compose up -d --wait
export DATABASE_URL='postgres://postgres:test@127.0.0.1:15432/pokedex?sslmode=disable'
go run . seed
make run
```

Wait for `"msg":"started"` in the log. Each server defaults to port 3000
when started independently, so give the web app its own port in a second
terminal.

```sh
cd services/pokedex-web
POKEDEX_URL=http://127.0.0.1:3000 PORT=3001 INSECURE_COOKIES=1 make run
```

`INSECURE_COOKIES=1` lets the browser send cookies over local HTTP.
The root Makefile sets it for both front ends. Use HTTPS and secure
cookies in deployment.

### Troubleshooting

| Symptom | Fix |
| --- | --- |
| `address already in use` | Move the servers with `make run PORT_API=19000 PORT_WEB=19001 PORT_HTMX=19002`. Compose still needs port 15432. |
| `ERR_MODULE_NOT_FOUND` for the API client | Run `make deps` after pulling client changes. npm links the shared package by path, and the service Makefiles compile it. |
| `no moves in the database` or `no pokemon in the database` | Run `make seed` and restart the API. Repeat after restarting the Compose container. |
| The startup log says `state is in memory` | Set `DATABASE_URL` before starting the API. Without it, the API reads the embedded Pokédex and loses trainers and battles on restart. Look for `state is in postgres` to confirm the switch. |

## 3. Test the services

The CLI and mobile tests for stale trainer credentials can delete
your saved `pokedex/trainer.json`. Run the full suite with temporary
home and config directories. This keeps your usual Docker settings
and Go caches available to the build.

```sh
(
  set -e
  unset DATABASE_URL PGPORT POKEDEX_TEST_DSN
  test_home=$(mktemp -d)
  trap 'rm -rf "$test_home"' EXIT
  DOCKER_CONFIG="${DOCKER_CONFIG:-$HOME/.docker}" \
    GOPATH="$(go env GOPATH)" GOCACHE="$(go env GOCACHE)" \
    GOMODCACHE="$(go env GOMODCACHE)" \
    HOME="$test_home" XDG_CONFIG_HOME="$test_home/.config" make test
)
```

On Linux, the mobile tests also need Gio's desktop libraries. See the
[mobile workflow](.github/workflows/pokedex-mobile.yaml) for the Ubuntu
packages. Set `EGL_PLATFORM=surfaceless` on a headless Mesa runner.

The root `make test` starts Compose and passes `DATABASE_URL` as
`POKEDEX_TEST_DSN` to each service's test target. The API tests create
a separate schema for the run. One test plays through a whole battle
and reloads it from Postgres between turns. A past bug dropped stats
during JSON encoding, so attacks dealt just one point of damage after
a reload. The in-memory store skipped that step.

To test the API or either web app separately, run its own target.

```sh
make -C services/pokedex test
make -C services/pokedex-web test
make -C services/pokedex-htmx test
```

The API target starts Compose unless you supply `POKEDEX_TEST_DSN`.
Without that variable, plain `go test ./...` in the API directory skips
database tests locally and fails if `CI` is nonempty. Both web targets
rebuild the shared API client before typechecking and running tests.

### What CI covers

The service workflows run `make test` on matching pull requests and
pushes to `main`. The [HTMX browser test](services/pokedex-htmx/e2e/journey.js)
registers two trainers, plays a turn, leaves the battle and returns to
finish it. It checks that both boards show the winner and stop polling.

That job uses the API's in-memory store. It runs on changes to HTMX,
its workflow, the TypeScript client or the OpenAPI spec. Changing only the
API's Go code skips this browser test. The React tests use a fake API.

To check setup from a fresh clone of the current commit, run
`make quickstart-check` with port 15432 free. The
[script](scripts/quickstart-check.sh) looks for Pikachu in the API
response and on both front pages. CI skips this check.

## 4. The services

| Service guide | Role | Default port with root `make run` |
| --- | --- | --- |
| [pokedex](services/pokedex/README.md) | Go API, game rules and Postgres storage | 3000 |
| [pokedex-web](services/pokedex-web/README.md) | React front end, public and LAN | 3001 |
| [pokedex-htmx](services/pokedex-htmx/README.md) | Server-rendered HTML with HTMX, LAN only | 3002 |
| [pokedex-tui](services/pokedex-tui/README.md) | Full-screen terminal client | |
| [pokedex-cli](services/pokedex-cli/README.md) | Shell commands for lookups and battles | |
| [pokedex-mobile](services/pokedex-mobile/README.md) | Gio app for Android and desktop development | |

## 5. Change the API

Edit [openapi.yml](services/pokedex/openapi.yml) and bump
`info.version` for an API change. Regenerate the Go server interface
and clients, then rebuild the TypeScript package for both web apps.

```sh
make regen
make deps
```

`make regen` uses `homelabctl` from your path or downloads it to
`.bin/` on first use. It runs `homelabctl regen` in services with
`config.yaml` and `go mod tidy` in the remaining Go modules. In the
API service it also runs sqlc to regenerate the database package after
query or migration changes.
Commit the generated files with the spec. The Go clients import
`../pokedex` through a module replacement. The web apps link
`file:../pokedex/clients/ts`, so you can test all five clients before
publishing a release.

## 6. Deploy and release

The API and both front ends have a `config.yaml` and a `deploy/`
directory. On matching pushes to `main`, CI checks the rendered
manifests and pushes images to GHCR. Argo CD applies the manifests.
Image Updater tracks `:latest` and pins its digest on the live Argo CD
Application.

The [API guide](services/pokedex/README.md) covers client versions
and npm publishing. The CLI, TUI and mobile workflows publish separate
GitHub releases when the tip commit on `main` changes that service's
`VERSION` file and tests pass. The CLI and TUI ship macOS and Linux
archives for amd64 and arm64. The mobile release includes the Android
APK and its checksums.
