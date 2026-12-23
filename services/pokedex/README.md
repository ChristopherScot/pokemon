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

1. Open an invitation with `POST /battles`. Each trainer can have one
   waiting invitation at a time.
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
run `homelabctl regen`. Implement new operations on `service` in
[server.go](server.go) or [battle_handlers.go](battle_handlers.go).
The compiler reports missing methods on `api.Handler`. CI reruns
generation and fails if tracked output changes.

| Source | Generated output |
| --- | --- |
| `openapi.yml` | `api/oas_*_gen.go` contains the server interface, validation, Go types and client |
| oapi-gen templates | `api/client.go`, `api/paging.go` and `api/paging_ops.go` add transport defaults and cursor iteration |
| `openapi.yml` and oapi-gen | `clients/ts/` contains the TypeScript client, types and transport |

[generate_clients.go](generate_clients.go) pins oapi-gen. Its repository
contains the generated transport tests for retries, circuit breaking and
`Retry-After`. Edit the templates there to change the generated wrappers.

### The database layer

For schema changes, add a file named `<version>_<name>.sql` under
[migrations/](migrations/) with a new, higher number. The service records
applied versions in `schema_migrations`. Editing or reverting a file
cannot undo a migration on an existing database. Use a new migration and
keep previous numbers reserved.

After changing [queries/](queries/) or adding a migration, regenerate the
Go database package in `internal/dbgen/` with the version of sqlc recorded
in its file headers.

```sh
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
```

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
The web app's `build:client` npm script builds its browser assets.
Restart `npm run dev` after rebuilding the linked API client because the
Vite watcher can miss edits through the symlink.

The Vite server builds and Node startup scripts preserve symlinks, so
the linked client can resolve packages from the consumer's `node_modules`.
The API client uses `fetch` and has no runtime dependencies. If you add
one, check that both consumers install a compatible version.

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
raw Kubernetes resources.

```sh
homelabctl diff
homelabctl render
homelabctl check deploy
```

`diff` compares a fresh render against `deploy/`, ignoring comments and
masking image references. Commit the rendered manifests with their
sources. CI runs `render` and checks the tracked files in `deploy/`.

On a matching push to `main`, the [service workflow](../../.github/workflows/pokedex.yaml)
builds and pushes the image. Argo CD reads `deploy/pokedex/` from this
repository. Check the live Application's `spec.source.kustomize.images`
for the digest pinned by Image Updater.

After a successful build on a push to `main`, the tag job checks for a
repository tag named `v<info.version>` and pushes it if missing.
To release this nested Go module, [prefix its tag with the module directory](https://go.dev/ref/mod#vcs-version),
for example `services/pokedex/v0.10.0`.

[publish.yaml](../../.github/workflows/publish.yaml) accepts `v*` tag
pushes or a manual dispatch and skips client versions already on npm.
The tag job uses `GITHUB_TOKEN`, so [its push skips the publish workflow](https://docs.github.com/en/actions/concepts/security/github_token).
Run that workflow manually for a new npm version.
