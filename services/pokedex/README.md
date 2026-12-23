# pokedex

Owned by me-myself-and-i.

## Usage

The API, and the only service with a database. It owns the pokédex data
and every rule of a battle — damage, type effectiveness, whose turn it
is — so the five clients (two web front ends, a TUI, a CLI and an
Android app) never re-implement any of it.

```sh
curl localhost:3000/pokemon/pikachu
curl localhost:3000/types
curl localhost:3000/trainers/waiting
```

Battles are `POST /battles`, `POST /battles/{id}/join` and
`POST /battles/{id}/turn`, all authenticated with an
`X-Trainer-Token` from `POST /trainers`. `openapi.yml` is the full
list.

### The spec is the source of truth

`openapi.yml` describes this API. Everything else is generated from it:

| path | what | regenerate with |
|---|---|---|
| `api/` | server interface, types, validation, Go client | `homelabctl regen` |
| `clients/ts/` | TypeScript client: types, SDK, retries, paging (its `dist/` is build output, which a consumer's `make test` rebuilds) | `homelabctl regen` |

**Change the API in `openapi.yml`, never in Go.** Add a path, run
`homelabctl regen`, and the build will fail until you write the handler:

```
service does not implement api.Handler (missing method GetThing)
```

That is the point — the code cannot drift from the spec, because it will
not compile if it does. CI runs `homelabctl regen` and fails on a diff, so
a spec change committed without the code that matches it fails CI.

### Calling this service

```go
c, err := api.New(url, "your-service-name")
```

The second argument is YOUR service's name, not the one being called: it
goes out as `Client-Name`, so whoever operates this service can tell who
is calling.

With no options that gives a 5s timeout, one retry, `Retry-After` obeyed
up to 30s, and no breaker. One retry rather than five, because five can
mean five times the traffic to a dependency that is already struggling.

```go
c, err := api.New(url, "your-service-name",
    api.WithPolicy(api.ExponentialRetry{}),
    api.WithBreaker(),
)
```

`WithBreaker` opens the circuit when half the requests in a ten-second
window fail, once there have been twenty of them, and lets one through
every thirty seconds to see whether the dependency is back. A rate
rather than a run of failures, so a dependency failing two requests in
every three trips it. Change a figure with `WithBreakerPolicy`:

```go
p := api.DefaultBreakerPolicy()
p.FailPercent = 80
c, err := api.New(url, "your-service-name", api.WithBreakerPolicy(p))
```

### Tracing

`WithTransport` takes any `http.RoundTripper`, which is the seam
OpenTelemetry's instrumentation plugs into:

```go
api.WithTransport(otelhttp.NewTransport(http.DefaultTransport))
```

Retries live above the transport, so a retried request produces one
span per attempt rather than one span with a retry count.

## Build

```sh
docker compose up -d             # postgres, on :15432
make run                         # PORT=3000 by default
wgo run .                        # the same, restarted on every save
homelabctl regen                 # after editing openapi.yml or queries/, or adding a migration
homelabctl check deploy          # deploy manifests and spec problems
homelabctl diff                  # what rendering would change in deploy/, ignoring comments and image lines
```

Run it with `DATABASE_URL` set, or you get the in-memory store and the
pokédex compiled into the binary — which is not what production does.
The startup log says which one you got.

### Layout

```
openapi.yml          the API contract
main.go              process lifecycle: logging, timeouts, shutdown
server.go            handlers, metrics middleware, route mounting
api/                 generated: ogen's oas_*_gen.go, plus oapi-gen's
  client.go            timeouts, retries, circuit breaking
  paging.go            cursor iteration as a range loop
  paging_ops.go        a typed iterator per paged operation
clients/ts/          the TypeScript client
migrations/          numbered schema changes, each applied once at startup with DATABASE_URL
queries/             the SQL the service runs
internal/dbgen/      generated from migrations/ and queries/ by sqlc
deploy/              Kubernetes manifests, rendered from config.yaml
config.yaml          what this service is, for homelabctl
```

`server.go` is the seam: a service whose shape the spec cannot express - a
reverse proxy, say - replaces that one file with a hand-written
`handler()`, and everything else stays as generated. Its header lists what
a replacement has to keep.

`api/client.go`, `api/paging.go` and `api/paging_ops.go` come from
oapi-gen rather than ogen, and live in `api/` on purpose: a consumer
imports that package, and getting the protocol client without the
defaults would be worse than useless. Change them in oapi-gen's
templates — `make regen` rewrites them here.

### The database layer

`migrations/` is the schema and `queries/` is the SQL the service runs.
sqlc generates `internal/dbgen/` from both, so a query naming a column
the schema does not have fails at `homelabctl regen` instead of in the
cluster. After changing a query or adding a migration, run
`homelabctl regen`: it runs `go generate ./...`, and the sqlc directive
is in `generate.go`. CI fails on a diff here just as it does for `api/`.

Change the schema by adding a new file to `migrations/`, never by editing
one that has been applied. Give it a three-digit, zero-padded number
(`006_...`): sqlc reads the files in name order while `migrate.go` sorts
them by number, so `10_` would reach sqlc before `6_`. Make the number
higher than any `main` has used, counting migrations whose files a
revert deleted. This lists those:
`git log --diff-filter=D --name-only --format= -- migrations/`.

`migrate.go` records only each file's version, so an edited file never
runs again on a database that already has it, while sqlc and CI's fresh
test database both see the edit. For the same reason a revert does not
undo a migration that has run, and its number stays taken: undo it with
a new migration. If the reverted file is already gone, write that undo
with `IF EXISTS` (`DROP COLUMN IF EXISTS`, say): on a fresh database
nothing created what it drops, so without it the undo fails there.

### Changing the API and its consumers in one commit

Every consumer in this repo builds against the client in this directory,
not against a published one. So an API change is testable in every
consumer before it is committed, and lands as a single commit rather than
a spec PR, a publish, and a follow-up PR per consumer.

Two mechanisms, one per language:

| consumer | wiring | where |
|---|---|---|
| pokedex-cli, pokedex-tui, pokedex-mobile | `replace ... => ../pokedex` | their `go.mod` |
| pokedex-web, pokedex-htmx | `"@christopherscot/pokedex-client": "file:../pokedex/clients/ts"` | their `package.json` |

The loop:

```sh
cd services/pokedex
$EDITOR openapi.yml              # change the contract
homelabctl regen                 # rewrites api/ AND clients/ts/
go test ./...                    # server matches the new spec

cd ../pokedex-cli && go test ./...     # the Go consumers see it immediately
cd ../pokedex-tui && go test ./...
cd ../pokedex-mobile && go test ./...
cd ../pokedex-web && make test         # make, not npm: it rebuilds clients/ts/dist/
cd ../pokedex-htmx && make test
```

`npm test` alone runs against this directory's `clients/ts/dist/`, which
`homelabctl regen` does not rebuild, so after a regen it tests the
previous client and passes a change that breaks the consumer.
`make test` runs its `client` target first, which rebuilds that `dist/`.
That is not pokedex-web's `build:client` npm script, which bundles the
service's own browser code.

From the repo root, `make test` starts the Postgres the database tests
need and runs `make test` in every directory under `services/`, so it
covers a consumer added after this list was written.

Nothing is published in that loop, and CI does not publish the clients
either: releasing them is a step by hand — see
[Releasing the clients](#releasing-the-clients).

### Two things that make the web side work

`file:` symlinks the client into `node_modules`, and that has two
consequences worth knowing before you touch either file:

- **The consumer builds the client.** It ships TypeScript and compiles
  to `dist/`, which npm resolves `main` into - but npm does not run a
  `file:` dependency's own lifecycle scripts, so nothing builds it
  unless the consumer does. That is the `client` target in each
  Makefile and the matching step in each Dockerfile. Without it `tsc`
  reports the package as missing entirely, which sends you looking in
  the wrong place.
- **`resolve.preserveSymlinks: true` in both vite configs, and
  `--preserve-symlinks` on the `node` scripts.** Resolution follows the
  symlink to its REAL path, walks up from `services/pokedex/clients/ts/`
  looking for `node_modules`, finds none, and fails. This is true of
  Node and of the bundler alike - Node realpaths by default, which is
  exactly what the flag turns off. Miss the vite side and the container
  build fails; miss the node side and `npm start` and `dev:fast` fail
  while the tests still pass, because vitest resolves through vite.

### Where the transport tests live

`api/` and `clients/ts/` report no test files, and that is deliberate.

The retries, the breaker and the `Retry-After` handling are generated
from one template per language in oapi-gen, and its own CI renders a
client and runs a Go and a TypeScript suite against it, covering the
same edges in both. They used to ship here as `api/client_test.go`,
which meant every consumer ran a
byte-identical copy of tests for somebody else's template, and a
failure landed in a file that correctly says "do not edit" in front of
someone who could do nothing about it.

What protects this repo is the regen drift check in CI: it runs
`homelabctl regen` and fails on any diff, so a committed client that
has drifted from the generator that is tested fails CI.

### Restart `npm run dev` after regen

`vite build --watch` does not see edits made through the symlink, so a
`homelabctl regen` while the dev server is running leaves it serving the
previous client. Restart it. Editing pokedex-web's own files still
triggers a rebuild normally.

### If the client gains a dependency

It has none. The generated client is self-contained: its transport is
`fetch`, and the resilience around it is plain TypeScript.

That is worth keeping. npm does not install a symlinked package's own
dependencies, so any runtime dependency the client gained would have to
be declared in every consumer as well - and a MISSING one fails loudly
while a SKEWED one does not. Two independent version ranges with
nothing holding them in step is a silent wrong-version bug, which is
why having zero is better than having one well-documented one.

### The consumer's CI has to watch this directory

Both mechanisms above make `services/pokedex/` a build input to the
consumer, and a path filter that only lists the consumer's own directory
will skip the job that would have caught a breaking change.

So each consumer's workflow also triggers on this directory, in its
`push` and `pull_request` filters alike:

| wiring | also triggers on |
|---|---|
| `replace` | `services/pokedex/**` |
| `file:` | `services/pokedex/clients/ts/**` and `services/pokedex/openapi.yml` |

Any new consumer adds its wiring's row to both filters.

`replace` takes the whole directory because Go builds the packages a
consumer imports from here, and the packages those import, and reads this
module's `go.mod` as well. A list of the packages imported today would be
a copy of the import graph that nothing updates.

The `file:` side matters more than it sounds, because `vite build` does
not typecheck - a renamed field compiles fine and renders as a dash. The
typecheck that the workflow's `make test` runs is what catches it, so a
filter that skips that workflow lets the break ship.

### Versions, and what does not bump

Three separate things, and only the middle one is tied to the spec:

| | when it changes |
|---|---|
| deployed image | every merge to main that touches this service - image-updater watches the `:latest` digest |
| client version | only when `info.version` changes in `openapi.yml` |
| npm publish | when someone runs `publish.yaml`, which skips a version npm already has |

A deploy does not bump a client version. `file:` keeps the consumer on
whatever the spec currently says, so the dependency range never needs
editing - which is what previously let pokedex-web sit on `^0.6.0` while
the spec had moved to 0.7.0.

## Testing

```sh
make test                        # what CI runs; starts postgres first
```

### Why a real database matters here

Battle state round-trips through postgres as JSON, so a field the
encoder cannot see is lost there and nowhere else. That is not
hypothetical: `baseStats` had unexported fields, every reloaded
combatant fought with zero attack and defense, and every move in the
game dealt exactly 1 damage. The in-memory store never serialises
anything, so nothing caught it.

The tests that need a database skip without a DSN, **and a skip reads as
a pass**. `make test` gives them one: unless `POKEDEX_TEST_DSN` is
already set, it starts the postgres in `compose.yaml` (it needs docker)
and points the tests at it. To run them with plain `go test`:

```sh
docker compose up -d
POKEDEX_TEST_DSN=postgres://postgres:test@127.0.0.1:15432/pokedex?sslmode=disable \
  go test ./...
```

Each run gets its own schema, named for its process, and drops it on
the way out - so runs can overlap, and none of them touches the data
you have been developing against. It works by pointing `search_path`
at that schema, which only redirects a query that names no schema
itself: write `public.battles` in a migration and the suite goes back
to dropping whatever the DSN points at. `TestMigrationsNameNoSchema`
is what stops that happening quietly.

That includes `TestAWholeGameOverPostgres`, which plays a battle from
registration to a winner. CI runs `make test`, so it runs these tests
against the same `compose.yaml` container. In CI a missing
`POKEDEX_TEST_DSN` fails the run instead of letting them skip.

The same container also closes the gap between a local run and a
deployed one. `DATABASE_URL` switches BOTH halves together — the pokedex
is loaded from the database instead of the embedded JSON, and battles go
to the postgres store instead of memory — so this is what production
does, not an approximation of it:

```sh
docker compose up -d
DATABASE_URL=postgres://postgres:test@127.0.0.1:15432/pokedex?sslmode=disable go run . seed
DATABASE_URL=postgres://postgres:test@127.0.0.1:15432/pokedex?sslmode=disable go run .
```

Without `DATABASE_URL` the server still starts — embedded pokedex, state
in memory — which is fine for a quick look at an endpoint, and the log
line says which one you got. It is not where you confirm a battle works.

## Releasing the clients

Bump `info.version` in `openapi.yml` when the API changes, then
`homelabctl regen` — it syncs the version the clients report.

Once that is on main and the build passes, the `tag` job in
`.github/workflows/pokedex.yaml` tags the commit `v<version>`, unless that
tag already exists. That tag releases neither client; both are a step by
hand. Take both from that tag, so that one version is one commit. Neither
can be replaced once it succeeds: npm never accepts a version twice, and
Go's module proxy and checksum database keep what they first saw for a
version. Do npm first, because it is the one that can fail on the tag.

**npm.** `publish.yaml` publishes `@christopherscot/pokedex-client` from
`clients/ts`, skipping a version npm already has. It also starts on a
pushed `v*` tag, but not on CI's: the tag job pushes with `GITHUB_TOKEN`,
and a push made with that token starts no workflow. Run it on the tag — in
GitHub, Actions → publish → Run workflow, choosing the tag on the Tags tab
under "Use workflow from", or:

```sh
gh workflow run publish.yaml --ref v<version>
```

A run checks out the ref it runs on, so this builds the client from the
tagged commit. It also runs `publish.yaml` as it is on that tag: if it
fails because `tsc` is not found, the tag predates the step that installs
the client's build tools, so bump `info.version` and release the new
version instead.

Consumers then run:

```sh
npm install @christopherscot/pokedex-client
```

**Go.** This is the module `github.com/christopherscot/pokemon/services/pokedex`.
It sits in a subdirectory, so Go reads its versions only from tags named
`services/pokedex/v<version>` — a bare `v<version>` is not one. Once npm has
the version, put that tag on the commit CI tagged:

```sh
git fetch --tags origin
git tag services/pokedex/v<version> v<version>
git push origin services/pokedex/v<version>
```

Consumers then run:

```sh
go get github.com/christopherscot/pokemon/services/pokedex@latest
```

The path is all lowercase; spelled `ChristopherScot`, `go get` fails with
"module declares its path as". Until a `services/pokedex/v…` tag exists,
`@latest` resolves to a pseudo-version of main.

## Deploy

CI builds and pushes the image on each push to `main` that matches the
paths in `.github/workflows/pokedex.yaml`. argocd-image-updater sees
the new `:latest` digest and pins it on the live Argo Application, in
`spec.source.kustomize.images`, rather than committing it anywhere. Argo
syncs `deploy/pokedex/` from this repo with that digest. No homelab
credential lives in this repo.

So git does not record which image is running. This prints the digest
Argo has pinned:

```sh
kubectl -n argocd get application pokedex -o jsonpath='{.spec.source.kustomize.images}'
```

The pods run that digest once Argo has synced and the rollout has
finished; until then, or if either fails, they can still be running
the previous one. This prints what the pods run:

```sh
kubectl -n pokedex get pods -l app=pokedex -o jsonpath='{..imageID}'
```

Reverting a code change rolls the image back only once CI has passed
and pushed the reverted build. A reverted change to `deploy/` applies
at Argo's next sync.

`deploy/` is rendered from `config.yaml`. Adjust it with `patches` there,
keyed by resource kind, rather than editing the manifests — a patch merges
into what the tool generates, so later convention changes still reach this
service.
