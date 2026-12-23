# pokedex

The API serves the Pokemon catalogue and runs battles for the React,
HTMX, TUI, CLI and Android clients. The server checks each turn,
calculates damage and records the winner. The `me-myself-and-i` team owns
this service.

## Run the API

Run these commands in `services/pokedex`. For a quick look, start with
`DATABASE_URL` unset. The API reads the embedded catalogue and keeps
trainers and battles in memory until the process stops.

```sh
make run
```

The default port is 3000. Set `PORT` to change it. In another terminal,
try a lookup or check the lobby.

```sh
curl localhost:3000/pokemon/pikachu
curl localhost:3000/types
curl localhost:3000/trainers/waiting
```

### Run with Postgres

```sh
docker compose up -d --wait
export DATABASE_URL='postgres://postgres:test@127.0.0.1:15432/pokedex?sslmode=disable'
go run . seed
make run
```

The seed command applies pending migrations, loads the embedded
`pokedex.json` into Postgres and exits. Normal startup runs migrations and
loads the catalogue into memory. It fails if the Pokemon or move table is
empty. The startup log identifies the store in use.

With `DATABASE_URL` set, trainers and battles survive API restarts. The
local Compose container stores Postgres data on tmpfs, so stopping that
container discards its data. Seed it again after restarting it.

`GET /healthz` checks whether the API responds. `GET /readyz` also pings
Postgres when configured and returns 503 if the ping fails.

## Battles

Register a name with `POST /trainers`. Save the token from the response
and send it as `X-Trainer-Token` on battle writes. Anyone with that token
can play as that trainer.

1. Open an invitation with `POST /battles`. The server checks for an
   existing invitation from that trainer. Postgres also enforces the
   limit of one when requests arrive together. If a waiting invitation
   is over 24 hours old, refresh `GET /trainers/waiting` to trigger
   cleanup before trying again.
2. Another trainer can find it at `GET /trainers/waiting` and join with
   `POST /battles/{id}/join`. Both players can name up to three Pokemon.
   The server fills empty slots at random.
3. The opener moves first. Send zero-based attacker, move and target
   indices to `POST /battles/{id}/turn`. Poll `GET /battles/{id}` and
   redraw the battle when `version` increases.

[openapi.yml](openapi.yml) lists the request bodies and responses.

## Test

```sh
make test
```

This target runs `go vet ./...` and `go test -race ./...` locally and in CI.
[Makefile.local](Makefile.local) starts Postgres with Compose and supplies
`POKEDEX_TEST_DSN` unless you set it yourself. Use a dedicated test
database if another checkout might restart the shared Compose container.

Without `POKEDEX_TEST_DSN`, plain `go test ./...` skips database tests
locally and fails when `CI` is set. In CI, `make test` also passes
`-count=1` to bypass the Go test cache. To run directly against the
running Compose instance, supply its DSN for that command.

```sh
POKEDEX_TEST_DSN='postgres://postgres:test@127.0.0.1:15432/pokedex?sslmode=disable' \
  go test -race ./...
```

Each run creates a schema and sets `search_path` before the tests drop
and recreate tables. Keep table names unqualified in migrations. A name
such as `public.battles` would bypass the test schema.
`TestMigrationsNameNoSchema` checks for common schema prefixes.

`TestAWholeGameOverPostgres` plays through to a winner, reloading the
battle between turns. The database stores battle state as JSON. A past
bug left the fields of `baseStats` unexported, so the JSON encoder
dropped them and damaging hits fell to one point after a reload. The
in-memory store skips serialization.

## Change the API

Edit [openapi.yml](openapi.yml), bump `info.version` for API changes and
run `homelabctl regen`. Keep the two spaces before `version:` and leave
the number unquoted so the tag job can read it with `awk`.
Implement new operations on `service` in
[server.go](server.go) or [battle_handlers.go](battle_handlers.go).
The compiler reports missing methods on `api.Handler`. CI reruns
generation and fails if tracked output changes.

| Source | Generated output |
| --- | --- |
| `openapi.yml` | `api/oas_*_gen.go` contains the server interface, validation, Go types and client |
| oapi-gen templates | `api/client.go`, `api/paging.go` and `api/paging_ops.go` add transport defaults and cursor iteration |
| `openapi.yml` and oapi-gen | `clients/ts/` contains the TypeScript client, types and transport |
| `migrations/` and `queries/` | sqlc generates `internal/dbgen/` |

[generate_clients.go](generate_clients.go) pins oapi-gen. Its repository
contains the generated transport tests for retries, circuit breaking and
`Retry-After`. Edit the templates there to change the generated wrappers.

### The database layer

After changing [queries/](queries/) or adding a migration, run
`homelabctl regen`. It runs `go generate ./...`, including the sqlc
command pinned in [generate.go](generate.go). sqlc reads both directories
and writes `internal/dbgen/`. CI checks that the generated files match.

Add a file under [migrations/](migrations/) with a new, higher version.
Use three digits, such as `006_add_index.sql`. sqlc reads the files
in name order. [migrate.go](migrate.go) sorts them by number, so
`10_` and `6_` would run in different orders.

The service records applied versions in `schema_migrations`. Editing
or reverting a file leaves existing databases unchanged. Reserve the
numbers of deleted migrations too. To find them, run

```sh
git log --diff-filter=D --name-only --format= -- migrations/
```

Undo a change with a new migration. If the original file is gone,
handle a fresh database where that change never ran. For example,
use `DROP COLUMN IF EXISTS` to remove a column that may be absent.

### Test consumers before publishing

The Go clients use a `replace` directive in each `go.mod` to import
`../pokedex`. Both web front ends link `@christopherscot/pokedex-client`
to `file:../pokedex/clients/ts`. You can test an API change with all five
clients before publishing a package.

The [root test instructions](../../README.md) cover all six services.
Use a temporary home and config directory for the full suite. The CLI
and mobile tests can delete your saved trainer.

To test just the web client from this directory, run
`make -C ../pokedex-web test`.

Both web Makefiles rebuild `clients/ts/dist/` before typechecking and
running tests. Calling `npm test` alone can pick up a previous build.

After `homelabctl regen`, run `make client` in either front end to compile
the new TypeScript. Both servers import the compiled files from `dist/`.
Their `npm run dev` and `npm run dev:fast` watchers restart the server
after that build. [The watcher check](../../scripts/dev-watch-check.sh)
exercises both commands. The web app's separate `build:client` npm script
builds the browser assets.

The API client uses `fetch` and has no runtime dependencies. Node and Vite
resolve its imports from the client directory. If it needs a dependency,
add it to [homelabctl's package template](https://github.com/ChristopherScot/homelabctl/blob/main/internal/runtime/templates/go-service/clients_ts_package.json.tmpl).
Regeneration replaces the client's `package.json`. The Makefiles and
Dockerfiles run `npm ci` in `clients/ts/` to install its dependencies.

### CI paths for consumers

Include the API inputs in both `push` and `pull_request` path filters.
Go reads the module and its imported packages. The web workflows rebuild
the linked client and use TypeScript to catch incompatible field changes
that a Vite build can miss.

| Consumers | Additional paths |
| --- | --- |
| CLI, TUI and mobile | `services/pokedex/**` |
| Web and HTMX | `services/pokedex/clients/ts/**` and `services/pokedex/openapi.yml` |

## Call the API from Go

Import `github.com/christopherscot/pokemon/services/pokedex/api`. Pass
your application's name as the second argument. The client sends it in
`Client-Name` and reports the spec version in `Client-Version`.

```go
c, err := api.New(url, "your-service-name")
```

Each attempt has a five-second timeout. By default the client retries an
eligible request once, skips retries for POST and stops if `Retry-After`
exceeds 30 seconds. The circuit breaker starts disabled.

```go
c, err := api.New(url, "your-service-name",
    api.WithPolicy(api.ExponentialRetry{}),
    api.WithBreaker(),
)
```

`WithBreaker` opens the circuit when at least half of 20 or more counted
requests fail in a ten-second window. After 30 seconds it allows one
probe. Set a different threshold with `WithBreakerPolicy`.

```go
p := api.DefaultBreakerPolicy()
p.FailPercent = 80
c, err := api.New(url, "your-service-name", api.WithBreakerPolicy(p))
```

For OpenTelemetry tracing, pass
`api.WithTransport(otelhttp.NewTransport(http.DefaultTransport))` to
`api.New`. The client retries above the transport, so each attempt gets
its own span.

## Deploy

Edit [config.yaml](config.yaml) for service settings and patches, or
[db.yaml](db.yaml) and [networkpolicy.yaml](networkpolicy.yaml) for the
raw Kubernetes resources. Save any edits in `deploy/` before rendering.

```sh
homelabctl diff
homelabctl render
homelabctl check deploy
```

`diff` compares a fresh render against `deploy/`. It skips blank lines
and whole-line comments and masks `image:`, `digest:` and `newTag:`
lines. Check `git status --short` and `git diff -- deploy/` after rendering.
Commit the manifests with their sources. CI checks the tracked files
in `deploy/` against a fresh render.

On a matching push to `main`, the [service workflow](../../.github/workflows/pokedex.yaml)
builds and pushes the image. Argo CD reads `deploy/pokedex/` from this
repository. Compare the digest Image Updater pinned on the live Argo CD
Application with the images on the pods.

```sh
kubectl -n argocd get application pokedex -o jsonpath='{.spec.source.kustomize.images}'
kubectl -n pokedex get pods -l app=pokedex -o jsonpath='{..imageID}'
```

Pods may still run the previous image during a rollout or after a failed
sync. A code revert needs a successful build and push before Image Updater
can pick it up. A manifest revert takes effect on the next successful sync.

## Releasing the clients

After a successful build on `main`, the [API workflow](../../.github/workflows/pokedex.yaml)
pushes a repository tag named `v<info.version>` if it's missing.
Check that the tag points to the intended release commit. Older CLI,
TUI and mobile releases also used unprefixed version tags. If another
release owns the tag, choose a new version before publishing.

Use the same commit for both clients. Publish the npm package first so
you can catch a build failure before tagging the Go module. If you
need to change the tagged source, bump the spec version and regenerate
the clients. Keep published versions tied to their original commits.

### TypeScript

[publish.yaml](../../.github/workflows/publish.yaml) accepts `v*` tag
pushes and manual runs. The API workflow pushes with `GITHUB_TOKEN`,
so [its tag skips the publish workflow](https://docs.github.com/en/actions/concepts/security/github_token).
From `services/pokedex` on the release commit, read the spec version
and start the workflow on that tag.

```sh
version=$(awk '/^  version:/ {print $2; exit}' openapi.yml)
gh workflow run publish.yaml --ref "v$version"
```

Check the run in GitHub Actions. It uses the workflow from that tag
and skips versions already on npm. Older tags, including `v0.10.0`,
lack the install step that supplies `tsc` for the client's `prepack`
script. If the build fails there, release a new version with the fix.

Consumers can then run `npm install @christopherscot/pokedex-client`.

### Go

Go expects [a tag prefixed with the module directory](https://go.dev/ref/mod#vcs-version).
After confirming the npm release, use the same `version` in the same shell.

```sh
git fetch --tags origin
git tag "services/pokedex/v$version" "v$version"
git push origin "refs/tags/services/pokedex/v$version"
```

Consumers can run
`go get github.com/christopherscot/pokemon/services/pokedex@latest`.
Match the lowercase module path in [go.mod](go.mod). Until a matching
module tag exists, Go can resolve `@latest` to a pseudo-version.
